// A small, explanatory flow model of the codebase. It is not a profiler:
// numbers are estimates from complexity + I/O class, meant to be tweaked.
//
// Each tick (all values from the previous tick, so effects travel one hop per
// step, which is what makes cascades visible):
//  1. Arrival rate of each node = entry traffic + Σ caller rate × calls × attempts.
//  2. Time a request holds the node = own service time + time waiting on
//     synchronous downstream calls (timeouts and retries included).
//  3. Capacity = concurrency / hold time. Above 100% utilization a backlog
//     builds; a full queue sheds load (errors).
//  4. Errors combine downstream failures (unless there is a fallback).
// Slow dependencies therefore exhaust their callers' concurrency, timeouts
// trigger retries, and retries add load: the classic cascade.

import { normalizeEdges, type NEdge } from '../model/graph';
import { opsFor } from '../model/complexity';
import { rateAt } from '../model/entries';
import type {
  BreakerState, CodeGraph, Entrypoint, EdgeMetrics, EdgeOverride, GraphEdge, GraphNode, SimEvent, IoClass, NodeKind, NodeMetrics,
  NodeOverride, SimParams, Snapshot,
} from '../model/types';

export const IO_BASE_MS: Record<IoClass, number> = {
  cpu: 0.05,
  cache: 0.8,
  db: 6,
  http: 80,
  queue: 2,
  disk: 3,
};

const DEFAULT_IO: Record<NodeKind, IoClass> = {
  service: 'cpu', folder: 'cpu', module: 'cpu', class: 'cpu', function: 'cpu', client: 'cpu',
  datastore: 'db', external: 'http', queue: 'queue', model: 'cpu',
};

const DEFAULT_CONCURRENCY: Partial<Record<NodeKind, number>> = {
  datastore: 20,
  external: 50,
  queue: 500,
};

/** Requests that can wait per unit of concurrency before the node sheds load. */
const QUEUE_PER_SLOT = 50;

export const DEFAULT_PARAMS: SimParams = {
  rpsMultiplier: 1, n: 200, opNs: 20, speed: 1,
  retryAfterOutage: 0.3, warmupSec: 15, coldCapacity: 0.3,
  userRetry: 0.5, stalePools: 1, breakerAll: false, breakerCooldownSec: 10,
};

/** How long pent-up requests take to come back after a restart (time constant, seconds). */
const HERD_RELEASE_SEC = 2;
/** Overloaded this long after a restart = stuck (retries keep it saturated). */
const STUCK_AFTER_SEC = 60;
/** Users and client apps try again after about this long (time constant, seconds). */
const USER_RETRY_SEC = 3;
/** A call on a dead connection with no timeout hangs about this long (driver/socket defaults). */
const STALE_HANG_MS = 20_000;
/** Pools drop idle connections after about this long (time constant, seconds). */
const POOL_IDLE_SEC = 120;
/** Largest connection pool a caller keeps to one dependency. */
const MAX_POOL = 64;
/** Link kinds that keep connections open (in-process calls don't). */
const POOLED = new Set(['http', 'grpc', 'db', 'cache', 'queue']);
/** A breaker opens when more than this share of calls fails for BREAKER_WINDOW_SEC. */
const BREAKER_TRIP = 0.5;
const BREAKER_WINDOW_SEC = 5;
/** Share of calls a half-open breaker lets through, and how long it watches them. */
const PROBE_SHARE = 0.1;
const PROBE_SEC = 2;
/** What a call refused by an open breaker costs. */
const FAST_FAIL_MS = 0.05;

interface Stale {
  n: number; // connections opened before the target restarted
  pool: number;
  target: string; // the outage that caused it
}

interface Breaker {
  state: BreakerState;
  badFor: number;
  since: number;
  probeFor: number;
  probeFail: number;
  trips: number;
  opened: number;
}

interface Life {
  deferred: number; // requests waiting to come back
  restoredAt: number | null;
  baseline: number; // normal arrival rate (EMA while healthy)
}

interface Outage {
  id: string; // the node that was taken down (may be a service or module)
  name: string;
  leaves: string[];
  downAt: number;
  restoredAt: number | null;
  deferredAtRestore: number;
  peakRatio: number; // max arrival / capacity across its leaves since the restore
  herdReported: boolean;
  stuckReported: boolean;
  done: boolean;
}

/** Calls per request along an edge; calls inside a loop grow with n. */
export function callsPer(e: GraphEdge, n: number): number {
  if (e.callsPerRequest !== undefined) return e.callsPerRequest;
  if (e.callsComplexity) return opsFor(e.callsComplexity, n) ?? 1;
  return 1;
}

export function serviceTime(node: GraphNode, params: SimParams, extraMs = 0) {
  const c = node.cost;
  const io = c?.io ?? DEFAULT_IO[node.kind];
  const base = c?.baseMs ?? IO_BASE_MS[io];
  const ops = c ? opsFor(c.complexity, params.n) : 1;
  const unknown = ops === null;
  const cpuMs = ops === null ? (c?.assumedMs ?? 5) : (ops * (c?.opNs ?? params.opNs)) / 1e6;
  return { ms: Math.max(0.001, base + cpuMs + extraMs), unknown };
}

export class Simulator {
  private leaves: GraphNode[];
  private edges: NEdge[];
  private out = new Map<string, NEdge[]>();
  private ancestors = new Map<string, string[]>();
  private entries: Entrypoint[] = [];
  private entryAvg = new Map<string, number>(); // average rate per target, for caps
  private nodes: Record<string, NodeMetrics> = {};
  private edgeM: Record<string, EdgeMetrics> = {};
  private t = 0;
  private life = new Map<string, Life>();
  private outages = new Map<string, Outage>();
  private events: SimEvent[] = [];
  private names = new Map<string, string>();
  private leavesUnder = new Map<string, string[]>();
  private steps = new Map<string, Map<string, { after: string[]; group?: string }>>();
  private into = new Map<string, NEdge[]>();
  private byId: Map<string, GraphNode>;
  private edgeById: Map<string, NEdge>;
  private userRetries = new Map<string, number>(); // failed requests users will send again
  private stale = new Map<string, Stale>(); // edge id -> pool still on the old process
  private breakers = new Map<string, Breaker>();

  params: SimParams;
  nodeOv: Record<string, NodeOverride> = {};
  edgeOv: Record<string, EdgeOverride> = {};

  constructor(graph: CodeGraph, params: SimParams) {
    this.params = { ...params };
    const parents = new Set(graph.nodes.map((n) => n.parent).filter(Boolean) as string[]);
    this.leaves = graph.nodes.filter((n) => !parents.has(n.id));
    this.edges = normalizeEdges(graph.edges);
    for (const e of this.edges) {
      if (!this.out.has(e.from)) this.out.set(e.from, []);
      this.out.get(e.from)!.push(e);
      if (!this.into.has(e.to)) this.into.set(e.to, []);
      this.into.get(e.to)!.push(e);
    }
    const byId = new Map(graph.nodes.map((n) => [n.id, n]));
    this.byId = byId;
    this.edgeById = new Map(this.edges.map((e) => [e.id, e]));
    for (const n of graph.nodes) {
      const chain: string[] = [];
      let p = n.parent;
      while (p && byId.has(p) && !chain.includes(p)) {
        chain.push(p);
        p = byId.get(p)!.parent;
      }
      this.ancestors.set(n.id, chain);
    }
    this.setEntries(graph.entrypoints);
    for (const n of graph.nodes) {
      this.names.set(n.id, n.name);
      if (n.steps?.length) {
        this.steps.set(n.id, new Map(n.steps.map((s) => [s.to, { after: s.after ?? [], group: s.group }])));
      }
    }
    for (const leaf of this.leaves) {
      for (const id of [leaf.id, ...(this.ancestors.get(leaf.id) ?? [])]) {
        if (!this.leavesUnder.has(id)) this.leavesUnder.set(id, []);
        this.leavesUnder.get(id)!.push(leaf.id);
      }
    }
    this.reset();
  }

  reset() {
    this.t = 0;
    this.nodes = {};
    this.edgeM = {};
    this.life.clear();
    this.events = [];
    this.outages.clear();
    this.userRetries.clear();
    this.stale.clear();
    this.breakers.clear();
    // Whatever is down now has been down since the start.
    for (const [id, ov] of Object.entries(this.nodeOv)) if (ov.killed) this.startOutage(id);
  }

  /** Replaces the entrypoints (the user added, removed or edited one). */
  setEntries(entries: Entrypoint[]) {
    this.entries = entries.filter((ep) => !ep.disabled && ep.rps > 0);
    this.entryAvg.clear();
    for (const ep of this.entries) this.entryAvg.set(ep.target, (this.entryAvg.get(ep.target) ?? 0) + ep.rps);
  }

  /** Applies new overrides, noticing which nodes were taken down or brought back. */
  setOverrides(nodes: Record<string, NodeOverride>, edges: Record<string, EdgeOverride>) {
    const before = new Set(Object.keys(this.nodeOv).filter((id) => this.nodeOv[id]?.killed));
    const after = new Set(Object.keys(nodes).filter((id) => nodes[id]?.killed));
    this.nodeOv = nodes;
    this.edgeOv = edges;
    for (const id of after) if (!before.has(id)) this.startOutage(id);
    for (const id of before) if (!after.has(id)) this.restore(id);
  }

  private emit(kind: SimEvent['kind'], node: string, text: string) {
    this.events.push({ t: this.t, kind, node, text });
    if (this.events.length > 60) this.events.shift();
  }

  private lifeOf(id: string): Life {
    let l = this.life.get(id);
    if (!l) {
      l = { deferred: 0, restoredAt: null, baseline: 0 };
      this.life.set(id, l);
    }
    return l;
  }

  private startOutage(id: string) {
    const name = this.names.get(id) ?? id;
    this.outages.set(id, {
      id, name, leaves: this.leavesUnder.get(id) ?? [id], downAt: this.t, restoredAt: null,
      deferredAtRestore: 0, peakRatio: 0, herdReported: false, stuckReported: false, done: false,
    });
    this.emit('down', id, `${name} went down`);
  }

  private restore(id: string) {
    const o = this.outages.get(id);
    const name = this.names.get(id) ?? id;
    let deferred = 0;
    for (const leaf of o?.leaves ?? this.leavesUnder.get(id) ?? [id]) {
      const l = this.lifeOf(leaf);
      l.restoredAt = this.t;
      deferred += l.deferred;
    }
    if (o) {
      o.restoredAt = this.t;
      o.deferredAtRestore = deferred;
      o.peakRatio = 0;
    }
    const outageFor = o ? ` after ${fmtSec(this.t - o.downAt)}` : '';
    this.emit(
      'restored',
      id,
      `${name} restarted${outageFor}` + (deferred >= 1 ? `; ${Math.round(deferred).toLocaleString()} pent-up requests are coming back` : ''),
    );
    // Its own pools are new; its callers' pools still hold connections to the old process,
    // and each one fails (or hangs until a timeout) the first time it is used.
    const inside = new Set(o?.leaves ?? this.leavesUnder.get(id) ?? [id]);
    for (const leaf of inside) for (const e of this.out.get(leaf) ?? []) this.stale.delete(e.id);
    if (this.params.stalePools <= 0) return;
    let conns = 0;
    let callers = 0;
    for (const leaf of inside) {
      for (const e of this.into.get(leaf) ?? []) {
        if (inside.has(e.from) || !POOLED.has(e.kind) || e.sync === false || this.isDown(e.from)) continue;
        const pool = this.poolOf(e.from);
        const n = pool * this.params.stalePools;
        this.stale.set(e.id, { n, pool, target: id });
        conns += n;
        callers++;
      }
    }
    if (conns >= 1) {
      this.emit('stale', id, `${callers} caller${callers === 1 ? '' : 's'} of ${name} still hold ~${Math.round(conns)} connections to the old process: each fails on first use, and hangs until the timeout where there is none`);
    }
  }

  private poolOf(id: string): number {
    const node = this.byId.get(id);
    const conc = this.nodeOv[id]?.concurrency ?? node?.concurrency ?? (node ? DEFAULT_CONCURRENCY[node.kind] : undefined);
    return Math.max(1, Math.min(MAX_POOL, conc ?? 10));
  }

  /** Alternatives that aren't in use carry no traffic. */
  private active(e: NEdge): boolean {
    return this.edgeOv[e.id]?.active ?? (!e.alt || !!e.altDefault);
  }

  private breakerOn(e: NEdge): boolean {
    if (!POOLED.has(e.kind)) return false; // breakers guard network calls, not in-process ones
    return this.edgeOv[e.id]?.breaker ?? (!!e.breaker || this.params.breakerAll);
  }

  private edgeName(e: NEdge): string {
    return `${this.names.get(e.from) ?? e.from} → ${this.names.get(e.to) ?? e.to}`;
  }

  /**
   * Moves a breaker through closed → open → half-open → closed. pFail is the share of
   * calls that fail on the link as it is now (retries included).
   */
  private stepBreaker(e: NEdge, pFail: number, dt: number): Breaker {
    let b = this.breakers.get(e.id);
    if (!b) {
      b = { state: 'closed', badFor: 0, since: this.t, probeFor: 0, probeFail: 0, trips: 0, opened: this.t };
      this.breakers.set(e.id, b);
    }
    if (b.state === 'closed') {
      b.badFor = pFail > BREAKER_TRIP ? b.badFor + dt : 0;
      if (b.badFor >= BREAKER_WINDOW_SEC) {
        b.state = 'open';
        b.since = this.t;
        b.opened = this.t;
        b.trips++;
        if (b.trips === 1) {
          this.emit('breaker-open', e.to, `Circuit breaker on ${this.edgeName(e)} opened: ${Math.round(pFail * 100)}% of calls were failing`);
        }
      }
    } else if (b.state === 'open') {
      if (this.t - b.since >= this.params.breakerCooldownSec) {
        b.state = 'half-open';
        b.probeFor = 0;
        b.probeFail = 0;
      }
    } else {
      b.probeFor += dt;
      b.probeFail = b.probeFail === 0 ? pFail : b.probeFail * 0.7 + pFail * 0.3;
      if (b.probeFor >= PROBE_SEC) {
        if (b.probeFail > BREAKER_TRIP) {
          b.state = 'open';
          b.since = this.t;
          b.trips++;
          if (b.trips === 4) {
            this.emit('breaker-open', e.to, `Circuit breaker on ${this.edgeName(e)} is still failing its probes (opened ${b.trips} times)`);
          }
        } else {
          b.state = 'closed';
          b.badFor = 0;
          this.emit('breaker-closed', e.to, `Circuit breaker on ${this.edgeName(e)} closed again after ${fmtSec(this.t - b.opened)}` +
            (b.trips > 1 ? ` (it reopened ${b.trips === 2 ? 'once' : `${b.trips - 1} times`})` : ''));
          b.trips = 0;
        }
      }
    }
    return b;
  }

  /** Watches restarted nodes for a thundering herd, recovery, or a stuck overload. */
  private watchOutages() {
    const p = this.params;
    for (const o of this.outages.values()) {
      if (o.done || o.restoredAt === null) continue;
      const since = this.t - o.restoredAt;
      let worst = 0, backlog = 0, err = 0, deferred = 0;
      for (const leaf of o.leaves) {
        const m = this.nodes[leaf];
        if (!m) continue;
        if (Number.isFinite(m.capacity) && m.capacity > 0) worst = Math.max(worst, m.arrival / m.capacity);
        backlog += m.backlog;
        err = Math.max(err, m.err);
        deferred += this.life.get(leaf)?.deferred ?? 0;
      }
      o.peakRatio = Math.max(o.peakRatio, worst);
      if (!o.herdReported && worst > 1 && since < Math.max(p.warmupSec, HERD_RELEASE_SEC * 3)) {
        o.herdReported = true;
        this.emit('herd', o.id, `Thundering herd on ${o.name}: load reached ${worst.toFixed(1)}× its capacity while warming up` +
          (o.deferredAtRestore >= 1 ? ` (${Math.round(o.deferredAtRestore).toLocaleString()} retried requests at once)` : ''));
      }
      // Callers whose links into it still fail (stale pools, open breakers).
      let linkFail = 0;
      let staleConns = 0;
      for (const leaf of o.leaves) {
        for (const e of this.into.get(leaf) ?? []) {
          linkFail = Math.max(linkFail, this.edgeM[e.id]?.pFail ?? 0);
          staleConns += this.stale.get(e.id)?.n ?? 0;
        }
      }
      const warm = since >= p.warmupSec;
      if (warm && worst < 0.9 && backlog < 1 && err < 0.01 && deferred < 1 && linkFail < 0.01 && staleConns < 1) {
        o.done = true;
        this.emit('recovered', o.id, `${o.name} recovered ${fmtSec(since)} after restarting` +
          (o.peakRatio > 1 ? ` (peak load ${o.peakRatio.toFixed(1)}× capacity)` : ''));
      } else if (!o.stuckReported && since > Math.max(STUCK_AFTER_SEC, p.warmupSec * 3)) {
        o.stuckReported = true; // keep watching: it may still recover
        this.emit('stuck', o.id, worst >= 0.9 || backlog >= 1
          ? `${o.name} is still overloaded ${fmtSec(since)} after restarting: retries and timeouts keep it saturated (a metastable failure). Reduce traffic, retries or timeouts to let it drain.`
          : `${o.name} is back, but ${fmtSec(since)} after restarting calls to it still fail (${Math.round(linkFail * 100)}% on the worst link)` +
            (staleConns >= 1 ? `: ~${Math.round(staleConns)} stale connections are left in callers' pools` : '') +
            '. Retries keep hitting the damaged links; open breakers or idle pools drain them slowly.');
      }
    }
  }

  private isDown(id: string): boolean {
    if (this.nodeOv[id]?.killed) return true;
    return (this.ancestors.get(id) ?? []).some((a) => this.nodeOv[a]?.killed);
  }

  step(dt: number) {
    const P = this.nodes;
    const PE = this.edgeM;
    const { params } = this;

    // 1. arrivals
    const arr: Record<string, number> = {};
    for (const n of this.leaves) arr[n.id] = 0;
    for (const ep of this.entries) arr[ep.target] = (arr[ep.target] ?? 0) + rateAt(ep, this.t) * params.rpsMultiplier;
    for (const e of this.edges) {
      if (!this.active(e)) continue;
      const calls = callsPer(e, params.n);
      const attempts = PE[e.id]?.attempts ?? 1;
      const runP = PE[e.id]?.runP ?? 1;
      arr[e.to] = Math.min(1e7, (arr[e.to] ?? 0) + (P[e.from]?.served ?? 0) * calls * attempts * runP);
    }

    const N: Record<string, NodeMetrics> = {};
    const E: Record<string, EdgeMetrics> = {};

    // Users and client apps try failed requests again.
    const retryIn: Record<string, number> = {};
    for (const [id, pending] of this.userRetries) {
      const release = pending * Math.min(1, dt / USER_RETRY_SEC);
      const left = pending - release;
      if (left < 0.01) this.userRetries.delete(id);
      else this.userRetries.set(id, left);
      retryIn[id] = release / dt;
      arr[id] = (arr[id] ?? 0) + release / dt;
    }

    // Pent-up requests come back after a restart.
    for (const [id, l] of this.life) {
      if (l.deferred > 0 && l.restoredAt !== null && !this.isDown(id)) {
        const release = l.deferred * Math.min(1, dt / HERD_RELEASE_SEC);
        l.deferred -= release;
        if (l.deferred < 0.5) l.deferred = 0;
        arr[id] = (arr[id] ?? 0) + release / dt;
      }
    }

    for (const node of this.leaves) {
      const id = node.id;
      const ov = this.nodeOv[id] ?? {};
      const lambda = arr[id] ?? 0;
      const down = this.isDown(id);
      const life = this.life.get(id);
      // Warm-up after a restart: less capacity and slower, recovering linearly.
      let warmup: number | undefined;
      if (!down && life?.restoredAt != null && params.warmupSec > 0) {
        const w = Math.min(1, (this.t - life.restoredAt) / params.warmupSec);
        if (w < 1) warmup = w;
      }
      const capMul = warmup === undefined ? 1 : params.coldCapacity + (1 - params.coldCapacity) * warmup;
      const slow = warmup === undefined ? 1 : 1 + (1 - warmup) * 1.5;
      const base = serviceTime(node, params, ov.extraMs ?? 0);
      const S = base.ms * slow;
      const unknown = base.unknown;

      // 2. downstream
      let downstreamMs = 0;
      let success = 1;
      let degraded = false;
      const calls: {
        e: NEdge; calls: number; callLat: number; pTimeout: number; attempts: number;
        pFinal: number; lat: number; sync: boolean; fallback: boolean; childErr: number;
        pStale: number; state?: BreakerState;
      }[] = [];
      for (const e of this.out.get(id) ?? []) {
        if (!this.active(e)) {
          E[e.id] = { rps: 0, latencyMs: 0, pTimeout: 0, pFail: 0, attempts: 0, inactive: true };
          continue;
        }
        const child = P[e.to];
        const eo = this.edgeOv[e.id] ?? {};
        const nCalls = callsPer(e, params.n);
        const callLat = (child?.latencyMs ?? 0) + (eo.extraMs ?? 0);
        const timeout = eo.timeoutMs ?? e.timeoutMs ?? 0;
        // Assume roughly exponential latency: P(call takes longer than the timeout).
        const pTimeout = timeout > 0 ? Math.exp(-timeout / Math.max(callLat, 1e-6)) : 0;
        // A connection left over from before the target restarted fails when used,
        // after hanging until the timeout (or the socket's own limit).
        const st = this.stale.get(e.id);
        const pStale = st && !child?.down ? Math.min(1, st.n / st.pool) : 0;
        const pFailAttempt = 1 - (1 - (child?.err ?? 0)) * (1 - pTimeout) * (1 - pStale);
        const retries = eo.retries ?? e.retries ?? 0;
        const sync = e.sync !== false;

        let attempts = 0;
        let pk = 1;
        for (let k = 0; k <= (sync ? retries : 0); k++) {
          attempts += pk;
          pk *= pFailAttempt;
        }
        let pFinal = pk;
        const healthy = timeout > 0 ? (1 - pTimeout) * Math.min(callLat, timeout) + pTimeout * timeout : callLat;
        const perAttempt = (1 - pStale) * healthy + pStale * (timeout > 0 ? timeout : STALE_HANG_MS);
        let lat = perAttempt * attempts;
        let load = attempts;
        let state: BreakerState | undefined;
        if (sync && this.breakerOn(e)) {
          const b = this.stepBreaker(e, PE[e.id]?.breaker === 'open' ? 1 : pFinal, dt);
          state = b.state;
          if (b.state === 'open') {
            lat = FAST_FAIL_MS;
            load = 0;
            pFinal = 1;
          } else if (b.state === 'half-open') {
            lat = PROBE_SHARE * lat + (1 - PROBE_SHARE) * FAST_FAIL_MS;
            load = PROBE_SHARE * attempts;
            pFinal = PROBE_SHARE * pFinal + (1 - PROBE_SHARE);
          }
        } else {
          this.breakers.delete(e.id);
        }
        calls.push({
          e, calls: nCalls, callLat, pTimeout, attempts: load, pFinal, lat, sync, pStale, state,
          fallback: !!(eo.fallback ?? e.fallback), childErr: child?.err ?? 0,
        });
      }

      // Steps: a call runs only if the calls it needs a result from succeeded,
      // and calls started together overlap (their group costs its slowest call).
      const info = this.steps.get(id);
      const failOf = new Map<string, number>();
      for (const c of calls) if (c.sync && !c.fallback) failOf.set(c.e.to, Math.max(failOf.get(c.e.to) ?? 0, c.pFinal));
      const groups = new Map<string, number>();
      for (const c of calls) {
        const step = info?.get(c.e.to);
        const runP = step ? step.after.reduce((acc, a) => acc * (1 - (failOf.get(a) ?? 0)), 1) : 1;
        if (c.sync) {
          const lat = runP * c.calls * c.lat;
          if (step?.group) groups.set(step.group, Math.max(groups.get(step.group) ?? 0, lat));
          else downstreamMs += lat;
          if (c.fallback) {
            if (runP * c.pFinal > 0.01) degraded = true;
          } else {
            success *= Math.pow(1 - runP * c.pFinal, c.calls);
          }
        }
        const rps = (down ? 0 : (P[id]?.served ?? lambda)) * c.calls * c.attempts * runP;
        // Each stale connection that gets used is thrown away; idle ones are dropped slowly.
        const st = this.stale.get(c.e.id);
        if (st) {
          st.n -= (rps * c.pStale + st.n / POOL_IDLE_SEC) * dt;
          if (st.n < 0.5) {
            this.stale.delete(c.e.id);
            this.noteRefreshed(st.target);
          }
        }
        E[c.e.id] = {
          rps,
          latencyMs: c.callLat,
          pTimeout: c.pTimeout,
          pFail: c.sync ? c.pFinal : c.childErr,
          attempts: c.attempts,
          runP,
          stale: st && st.n >= 0.5 ? st.n / st.pool : undefined,
          breaker: c.state,
        };
      }
      for (const g of groups.values()) downstreamMs += g;

      if (down) {
        this.queueUserRetries(id, lambda, 1, dt);
        // Requests failing now; some will be retried when it comes back.
        const l = this.lifeOf(id);
        l.restoredAt = null;
        l.deferred = Math.min(l.deferred + lambda * dt * params.retryAfterOutage, Math.max(l.baseline, lambda) * 120);
        N[id] = {
          arrival: lambda, served: 0, capacity: 0, util: 0, serviceMs: S, waitMs: 0,
          latencyMs: 1, err: 1, backlog: 0, down: true, degraded: false, unknown, retryRps: retryIn[id],
        };
        continue;
      }

      // 3. capacity and queueing
      const conc = ov.concurrency ?? node.concurrency ?? DEFAULT_CONCURRENCY[node.kind] ?? Infinity;
      const hold = S + downstreamMs;
      const bounded = Number.isFinite(conc);
      const capacity = bounded ? (conc * capMul) / (hold / 1000) : Infinity;
      let backlog = 0;
      let shed = 0;
      let waitMs = 0;
      let util = 0;
      if (bounded) {
        util = lambda / capacity;
        backlog = Math.max(0, (P[id]?.backlog ?? 0) + (lambda - capacity) * dt);
        const maxQueue = conc * QUEUE_PER_SLOT;
        if (backlog >= maxQueue) {
          backlog = maxQueue;
          shed = lambda > 0 ? Math.max(0, (lambda - capacity) / lambda) : 0;
        }
        // Sakasegawa's M/M/c approximation for the steady-state wait, plus the backlog drain time.
        const rho = Math.min(util, 0.98);
        const c = Math.max(1, conc * capMul);
        waitMs = (hold * Math.pow(rho, Math.sqrt(2 * (c + 1)) - 1)) / (c * (1 - rho));
        waitMs += (backlog / capacity) * 1000;
      }

      N[id] = {
        arrival: lambda,
        served: Math.min(lambda, capacity) * (1 - shed),
        capacity,
        util,
        serviceMs: S,
        waitMs,
        latencyMs: hold + waitMs,
        err: 1 - (1 - shed) * success * (1 - Math.min(1, Math.max(0, ov.errorRate ?? 0))),
        backlog,
        down: false,
        degraded,
        unknown,
        warmup,
        retryRps: retryIn[id],
      };
      this.queueUserRetries(id, lambda, N[id].err, dt);
      // Normal load, learned while healthy (used to cap pent-up demand).
      if (warmup === undefined) {
        const l = this.lifeOf(id);
        l.baseline = l.baseline === 0 ? lambda : l.baseline * 0.98 + lambda * 0.02;
        if (l.deferred === 0) l.restoredAt = null;
      }
    }

    this.nodes = N;
    this.edgeM = E;
    this.t += dt;
    this.watchOutages();
  }

  /** Failed requests at an entrypoint: some come back a few seconds later, and can fail again. */
  private queueUserRetries(id: string, lambda: number, err: number, dt: number) {
    const share = this.params.userRetry;
    if (share <= 0 || !this.entryAvg.has(id) || err <= 0.001) return;
    const cap = Math.max(this.lifeOf(id).baseline, this.entryAvg.get(id)! * this.params.rpsMultiplier) * 60;
    this.userRetries.set(id, Math.min(cap, (this.userRetries.get(id) ?? 0) + lambda * err * share * dt));
  }

  private noteRefreshed(target: string) {
    const o = this.outages.get(target);
    const leaves = new Set(o?.leaves ?? this.leavesUnder.get(target) ?? [target]);
    for (const [eid, st] of this.stale) {
      if (st.target === target || leaves.has(this.edgeById.get(eid)?.to ?? '')) return;
    }
    const since = o?.restoredAt != null ? ` ${fmtSec(this.t - o.restoredAt)} after the restart` : '';
    this.emit('refreshed', target, `Callers' connections to ${this.names.get(target) ?? target} are all fresh again${since}`);
  }

  snapshot(): Snapshot {
    return {
      t: this.t,
      nodes: this.nodes,
      edges: this.edgeM,
      entries: this.entries.map((ep) => {
        const m = this.nodes[ep.target];
        return {
          name: ep.name,
          target: ep.target,
          rps: rateAt(ep, this.t) * this.params.rpsMultiplier,
          latencyMs: m?.latencyMs ?? 0,
          success: 1 - (m?.err ?? 0),
        };
      }),
      events: this.events,
    };
  }
}

function fmtSec(s: number): string {
  return s >= 90 ? `${(s / 60).toFixed(1)} min` : `${s.toFixed(1)} s`;
}
