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
  CodeGraph, EdgeMetrics, EdgeOverride, GraphEdge, GraphNode, IoClass, NodeKind, NodeMetrics,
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
  datastore: 'db', external: 'http', queue: 'queue',
};

const DEFAULT_CONCURRENCY: Partial<Record<NodeKind, number>> = {
  datastore: 20,
  external: 50,
  queue: 500,
};

/** Requests that can wait per unit of concurrency before the node sheds load. */
const QUEUE_PER_SLOT = 50;

export const DEFAULT_PARAMS: SimParams = { rpsMultiplier: 1, n: 200, opNs: 20, speed: 1 };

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
    this.reset();
  }

  reset() {
    this.t = 0;
    this.nodes = {};
    this.edgeM = {};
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
      arr[e.to] = Math.min(1e7, (arr[e.to] ?? 0) + (P[e.from]?.served ?? 0) * calls * attempts);
    }

    const N: Record<string, NodeMetrics> = {};
    const E: Record<string, EdgeMetrics> = {};

    for (const node of this.leaves) {
      const id = node.id;
      const ov = this.nodeOv[id] ?? {};
      const lambda = arr[id] ?? 0;
      const { ms: S, unknown } = serviceTime(node, params, ov.extraMs ?? 0);
      const down = this.isDown(id);

      // 2. downstream
      let downstreamMs = 0;
      let success = 1;
      let degraded = false;
      for (const e of this.out.get(id) ?? []) {
        const child = P[e.to];
        const eo = this.edgeOv[e.id] ?? {};
        const calls = callsPer(e, params.n);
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

        if (sync) {
          const perAttempt = timeout > 0 ? (1 - pTimeout) * Math.min(callLat, timeout) + pTimeout * timeout : callLat;
          downstreamMs += calls * perAttempt * attempts;
          if (eo.fallback ?? e.fallback) {
            if (pFinal > 0.01) degraded = true;
          } else {
            success *= Math.pow(1 - pFinal, calls);
          }
        }
        E[e.id] = {
          rps: (down ? 0 : (P[id]?.served ?? lambda)) * calls * attempts,
          latencyMs: callLat,
          pTimeout,
          pFail: sync ? pFinal : child?.err ?? 0,
          attempts,
        };
      }

      if (down) {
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
      const capacity = bounded ? conc / (hold / 1000) : Infinity;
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
        waitMs = (hold * Math.pow(rho, Math.sqrt(2 * (conc + 1)) - 1)) / (conc * (1 - rho));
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
        err: 1 - (1 - shed) * success,
        backlog,
        down: false,
        degraded,
        unknown,
      };
    }

    this.nodes = N;
    this.edgeM = E;
    this.t += dt;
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
    };
  }
}
