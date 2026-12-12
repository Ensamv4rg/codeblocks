// The graph.json format. A scanner (or a human) produces this; the viewer
// and the simulator only ever read this model.

export type NodeKind =
  | 'service'
  | 'module'
  /** A source directory: added by the viewer to group many modules, never in graph.json. */
  | 'folder'
  | 'class'
  | 'function'
  | 'datastore'
  | 'external'
  | 'queue'
  | 'client'
  | 'model';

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
  /** Data models: their fields. */
  fields?: { name: string; type?: string }[];
  /** A function's calls in order; `after` = steps whose result it needs, `group` = started together. */
  steps?: Step[];
}

export interface Step {
  to: string;
  after?: string[];
  group?: string;
  conditional?: boolean;
}

/** A dependency on a data model (no traffic): reads/writes fields, creates it, uses it, or (model) has it. */
export interface ModelRef {
  from: string;
  to: string;
  kind: 'reads' | 'writes' | 'creates' | 'uses' | 'has';
  fields?: string[];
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
  /** A circuit breaker guards the call (found in the code). */
  breaker?: boolean;
  /**
   * Alternatives: of the edges sharing this id only one runs (a call through an
   * interface with several implementations). altDefault marks the one assumed.
   */
  alt?: string;
  altDefault?: boolean;
  /** The environment this alternative is registered for: "Development", "!Development" (all others), or unset. */
  altWhen?: string;
  /** "maybe" = the scanner could not resolve the call target with certainty. */
  confidence?: 'certain' | 'maybe';
  note?: string;
}

export type EntryKind = 'http' | 'ui' | 'schedule' | 'queue' | 'realtime' | 'rpc' | 'background' | 'cli' | 'custom';
export type TrafficPattern = 'steady' | 'wave' | 'bursts' | 'interval';

export interface Entrypoint {
  name: string;
  target: string;
  /** Average requests per second. */
  rps: number;
  /** What starts it (default http). */
  kind?: EntryKind;
  /** Why the scanner picked it. */
  reason?: string;
  /** How traffic arrives over time (default steady). */
  pattern?: TrafficPattern;
  /** Seconds per cycle: the wave's "day", the time between bursts or between runs. */
  periodSec?: number;
  /** Wave and bursts: the peak as a multiple of the quiet rate. */
  peak?: number;
  /** Switched off by the user: no traffic. */
  disabled?: boolean;
}

export interface NodeOverride {
  killed?: boolean;
  /** Share of requests that fail (0..1), e.g. code broken by a model change. */
  errorRate?: number;
  extraMs?: number;
  concurrency?: number;
}

export interface EdgeOverride {
  timeoutMs?: number;
  retries?: number;
  extraMs?: number;
  fallback?: boolean;
  breaker?: boolean;
  /** Whether this alternative runs (default: the one the scanner picked). */
  active?: boolean;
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
  /** Share of requests that failed during an outage and come back when it recovers (0..1). */
  retryAfterOutage: number;
  /** Seconds a restarted node takes to reach full capacity. */
  warmupSec: number;
  /** Capacity right after a restart, as a share of normal (0..1). */
  coldCapacity: number;
  /** Share of failed requests that users and client apps send again a few seconds later (0..1). */
  userRetry: number;
  /** Share of each caller's connection pool still pointing at the old process after a restart (0..1). */
  stalePools: number;
  /** Put a circuit breaker on every link, not only the ones found in the code. */
  breakerAll: boolean;
  /** Seconds an open breaker waits before letting a few probe calls through. */
  breakerCooldownSec: number;
}

export type SimEventKind = 'down' | 'restored' | 'herd' | 'recovered' | 'stuck' | 'stale' | 'refreshed' | 'breaker-open' | 'breaker-closed';

export interface SimEvent {
  t: number;
  kind: SimEventKind;
  node: string;
  text: string;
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
  refs?: ModelRef[];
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
  /** 0..1 while warming up after a restart. */
  warmup?: number;
  /** Requests per second that are users and clients trying again after a failure. */
  retryRps?: number;
}

export interface EdgeMetrics {
  rps: number;
  latencyMs: number;
  pTimeout: number;
  pFail: number;
  attempts: number;
  /** Probability the call runs at all (its prerequisite steps succeeded). */
  runP?: number;
  /** Share of the caller's pool still connected to a process that restarted (0..1). */
  stale?: number;
  breaker?: BreakerState;
  /** An alternative implementation that is switched off: no traffic. */
  inactive?: boolean;
}

export type BreakerState = 'closed' | 'open' | 'half-open';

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
  events: SimEvent[];
}
