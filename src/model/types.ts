// The graph.json format. A scanner (or a human) produces this; the viewer
// and the simulator only ever read this model.

export type NodeKind =
  | 'service'
  | 'module'
  | 'class'
  | 'function'
  | 'datastore'
  | 'external'
  | 'queue'
  | 'client';

/** What kind of work a node does on its own (not counting what it calls). */
export type IoClass = 'cpu' | 'cache' | 'db' | 'http' | 'queue' | 'disk';

export type EdgeKind = 'call' | 'http' | 'grpc' | 'db' | 'cache' | 'queue';

export interface Cost {
  /** Big-O in terms of n, e.g. "O(1)", "O(n log n)", "O(n^2)". "?" = could not be proven. */
  complexity: string;
  io?: IoClass;
  /** Fixed cost in ms. Defaults by io class. */
  baseMs?: number;
  /** Nanoseconds per abstract operation. Defaults to the global setting. */
  opNs?: number;
  /** Why the complexity is "?" (shown in the UI). */
  unknownReason?: string;
  /** Cost to assume in ms when complexity is "?". */
  assumedMs?: number;
}

export interface GraphNode {
  id: string;
  name: string;
  kind: NodeKind;
  /** Id of the containing node (service > module > class > function). */
  parent?: string;
  language?: string;
  description?: string;
  /** Source location, e.g. "orders/api.py:42". */
  src?: string;
  cost?: Cost;
  /**
   * How many requests this node can work on at once (thread pool, connection
   * pool...). Omit for in-process functions: they run on their caller's thread.
   */
  concurrency?: number;
}

export interface GraphEdge {
  id?: string;
  from: string;
  to: string;
  kind: EdgeKind;
  /** false = fire-and-forget / async delivery; the caller does not wait. */
  sync?: boolean;
  /** How many times `to` is called per request handled by `from`. */
  callsPerRequest?: number;
  /** Calls per request that grow with the input, e.g. "O(n)" for a call inside a loop. */
  callsComplexity?: string;
  timeoutMs?: number;
  retries?: number;
  /** Caller survives this call failing (degraded instead of erroring). */
  fallback?: boolean;
  /** "maybe" = the scanner could not resolve the call target with certainty. */
  confidence?: 'certain' | 'maybe';
  note?: string;
}

export interface Entrypoint {
  name: string;
  target: string;
  rps: number;
}

export interface NodeOverride {
  killed?: boolean;
  extraMs?: number;
  concurrency?: number;
}

export interface EdgeOverride {
  timeoutMs?: number;
  retries?: number;
  extraMs?: number;
  fallback?: boolean;
}

export interface SimParams {
  /** Multiplies every entrypoint's request rate. */
  rpsMultiplier: number;
  /** The input size used to evaluate complexities. */
  n: number;
  /** Default nanoseconds per operation. */
  opNs: number;
  /** Simulated seconds per real second. */
  speed: number;
}

export interface Scenario {
  name: string;
  description?: string;
  params?: Partial<SimParams>;
  nodeOverrides?: Record<string, NodeOverride>;
  edgeOverrides?: Record<string, EdgeOverride>;
}

export interface CodeGraph {
  version: 1;
  name: string;
  description?: string;
  nodes: GraphNode[];
  edges: GraphEdge[];
  entrypoints: Entrypoint[];
  scenarios?: Scenario[];
  /** Starting values for the simulation sliders. */
  defaults?: Partial<SimParams>;
}

// ---- simulation output ----

export interface NodeMetrics {
  arrival: number;
  /** Requests per second actually processed and passed on downstream. */
  served: number;
  capacity: number;
  util: number;
  serviceMs: number;
  waitMs: number;
  latencyMs: number;
  err: number;
  backlog: number;
  down: boolean;
  degraded: boolean;
  unknown: boolean;
}

export interface EdgeMetrics {
  rps: number;
  latencyMs: number;
  pTimeout: number;
  pFail: number;
  attempts: number;
}

export interface EntryMetrics {
  name: string;
  target: string;
  rps: number;
  latencyMs: number;
  success: number;
}

export interface Snapshot {
  t: number;
  nodes: Record<string, NodeMetrics>;
  edges: Record<string, EdgeMetrics>;
  entries: EntryMetrics[];
}
