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
import type {
  CodeGraph, EdgeMetrics, EdgeOverride, GraphEdge, GraphNode, SimEvent, IoClass, NodeKind, NodeMetrics,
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
  service: 'cpu', module: 'cpu', class: 'cpu', function: 'cpu', client: 'cpu',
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
};

/** How long pent-up requests take to come back after a restart (time constant, seconds). */
const HERD_RELEASE_SEC = 2;
/** Overloaded this long after a restart = stuck (retries keep it saturated). */
const STUCK_AFTER_SEC = 60;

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
  private entryRps = new Map<string, number>();
  private nodes: Record<string, NodeMetrics> = {};
  private edgeM: Record<string, EdgeMetrics> = {};
  private t = 0;
  private life = new Map<string, Life>();
  private outages = new Map<string, Outage>();
  private events: SimEvent[] = [];
  private names = new Map<string, string>();
  private leavesUnder = new Map<string, string[]>();
  private steps = new Map<string, Map<string, { after: string[]; group?: string }>>();

  params: SimParams;
  nodeOv: Record<string, NodeOverride> = {};
  edgeOv: Record<string, EdgeOverride> = {};

  constructor(private graph: CodeGraph, params: SimParams) {
    this.params = { ...params };
    const parents = new Set(graph.nodes.map((n) => n.parent).filter(Boolean) as string[]);
    this.leaves = graph.nodes.filter((n) => !parents.has(n.id));
    this.edges = normalizeEdges(graph.edges);
    for (const e of this.edges) {
      if (!this.out.has(e.from)) this.out.set(e.from, []);
      this.out.get(e.from)!.push(e);
    }
    const byId = new Map(graph.nodes.map((n) => [n.id, n]));
    for (const n of graph.nodes) {
      const chain: string[] = [];
      let p = n.parent;
      while (p && byId.has(p) && !chain.includes(p)) {
        chain.push(p);
        p = byId.get(p)!.parent;
      }
      this.ancestors.set(n.id, chain);
    }
    for (const ep of graph.entrypoints) {
      this.entryRps.set(ep.target, (this.entryRps.get(ep.target) ?? 0) + ep.rps);
    }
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
    // Whatever is down now has been down since the start.
    for (const [id, ov] of Object.entries(this.nodeOv)) if (ov.killed) this.startOutage(id);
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
      deferredAtRestore: 0, peakRatio: 0, herdReported: false, done: false,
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
      const warm = since >= p.warmupSec;
      if (warm && worst < 0.9 && backlog < 1 && err < 0.01 && deferred < 1) {
        o.done = true;
        this.emit('recovered', o.id, `${o.name} recovered ${fmtSec(since)} after restarting` +
          (o.peakRatio > 1 ? ` (peak load ${o.peakRatio.toFixed(1)}× capacity)` : ''));
      } else if (since > Math.max(STUCK_AFTER_SEC, p.warmupSec * 3)) {
        o.done = true;
        this.emit('stuck', o.id, `${o.name} is still overloaded ${fmtSec(since)} after restarting: retries and timeouts keep it saturated (a metastable failure). Reduce traffic, retries or timeouts to let it drain.`);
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
    for (const n of this.leaves) arr[n.id] = (this.entryRps.get(n.id) ?? 0) * params.rpsMultiplier;
    for (const e of this.edges) {
      const calls = callsPer(e, params.n);
      const attempts = PE[e.id]?.attempts ?? 1;
      const runP = PE[e.id]?.runP ?? 1;
      arr[e.to] = Math.min(1e7, (arr[e.to] ?? 0) + (P[e.from]?.served ?? 0) * calls * attempts * runP);
    }

    const N: Record<string, NodeMetrics> = {};
    const E: Record<string, EdgeMetrics> = {};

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
        pFinal: number; perAttempt: number; sync: boolean; fallback: boolean; childErr: number;
      }[] = [];
      for (const e of this.out.get(id) ?? []) {
        const child = P[e.to];
        const eo = this.edgeOv[e.id] ?? {};
        const nCalls = callsPer(e, params.n);
        const callLat = (child?.latencyMs ?? 0) + (eo.extraMs ?? 0);
        const timeout = eo.timeoutMs ?? e.timeoutMs ?? 0;
        // Assume roughly exponential latency: P(call takes longer than the timeout).
        const pTimeout = timeout > 0 ? Math.exp(-timeout / Math.max(callLat, 1e-6)) : 0;
        const pFailAttempt = 1 - (1 - (child?.err ?? 0)) * (1 - pTimeout);
        const retries = eo.retries ?? e.retries ?? 0;
        const sync = e.sync !== false;

        let attempts = 0;
        let pk = 1;
        for (let k = 0; k <= (sync ? retries : 0); k++) {
          attempts += pk;
          pk *= pFailAttempt;
        }
        const pFinal = pk;
        const perAttempt = timeout > 0 ? (1 - pTimeout) * Math.min(callLat, timeout) + pTimeout * timeout : callLat;
        calls.push({
          e, calls: nCalls, callLat, pTimeout, attempts, pFinal, perAttempt, sync,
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
          const lat = runP * c.calls * c.perAttempt * c.attempts;
          if (step?.group) groups.set(step.group, Math.max(groups.get(step.group) ?? 0, lat));
          else downstreamMs += lat;
          if (c.fallback) {
            if (runP * c.pFinal > 0.01) degraded = true;
          } else {
            success *= Math.pow(1 - runP * c.pFinal, c.calls);
          }
        }
        E[c.e.id] = {
          rps: (down ? 0 : (P[id]?.served ?? lambda)) * c.calls * c.attempts * runP,
          latencyMs: c.callLat,
          pTimeout: c.pTimeout,
          pFail: c.sync ? c.pFinal : c.childErr,
          attempts: c.attempts,
          runP,
        };
      }
      for (const g of groups.values()) downstreamMs += g;

      if (down) {
        // Requests failing now; some will be retried when it comes back.
        const l = this.lifeOf(id);
        l.restoredAt = null;
        l.deferred = Math.min(l.deferred + lambda * dt * params.retryAfterOutage, Math.max(l.baseline, lambda) * 120);
        N[id] = {
          arrival: lambda, served: 0, capacity: 0, util: 0, serviceMs: S, waitMs: 0,
          latencyMs: 1, err: 1, backlog: 0, down: true, degraded: false, unknown,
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
      };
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

  snapshot(): Snapshot {
    return {
      t: this.t,
      nodes: this.nodes,
      edges: this.edgeM,
      entries: this.graph.entrypoints.map((ep) => {
        const m = this.nodes[ep.target];
        return {
          name: ep.name,
          target: ep.target,
          rps: ep.rps * this.params.rpsMultiplier,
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
