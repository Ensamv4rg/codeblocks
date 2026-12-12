// Flows: what each entrypoint reaches and what one request costs it, worked out
// from the graph alone (no simulation). Large codebases are navigated by flow:
// "what does checkout touch?", "which flows go through this query?".

import { CLIENT_ID, type NEdge } from './graph';
import { opsFor } from './complexity';
import type { Tree } from './tree';
import type { EntryKind } from './types';

export interface Flow {
  /** Index in graph.entrypoints. */
  idx: number;
  name: string;
  target: string;
  kind: EntryKind;
  disabled: boolean;
  /** Database round trips one request makes (loops evaluated at n). */
  db: number;
  /** Calls to external services and queues per request. */
  ext: number;
  /** Functions it reaches. */
  fns: number;
  /** Database calls inside loops on its path. */
  loops: number;
  /** The database count grows with the input size. */
  grows: boolean;
  /** Share of `db` that goes through links the scanner wasn't sure of. */
  maybe: number;
  /** Where it lives: the class or module of its target, for grouping. */
  group: string;
  /** The node `group` names (two controllers can share a name in different folders). */
  groupId: string;
}

export interface LoopSite {
  /** The function making the call. */
  from: string;
  edge: string;
  complexity: string;
  flows: number;
}

export interface SharedQuery {
  fn: string;
  queries: number;
  flows: number;
}

const index = new WeakMap<Tree, Map<number, FlowIndex>>();

/** The flow index of a tree at a loop size, built once. */
export function flowIndex(tree: Tree, n: number): FlowIndex {
  let byN = index.get(tree);
  if (!byN) index.set(tree, (byN = new Map()));
  let fi = byN.get(n);
  if (!fi) byN.set(n, (fi = new FlowIndex(tree, n)));
  return fi;
}

/** An edge that never runs: a switched-off alternative implementation. */
const inactive = (e: NEdge) => !!e.alt && !e.altDefault;

export class FlowIndex {
  readonly flows: Flow[] = [];
  /** Leaf -> indexes (into flows) of the flows that reach it. */
  private through = new Map<string, number[]>();
  private groupCache = new Map<string, number[]>();
  private out = new Map<string, NEdge[]>();

  constructor(
    readonly tree: Tree,
    readonly n: number,
  ) {
    for (const e of tree.edges) {
      if (e.from === CLIENT_ID || inactive(e)) continue;
      let l = this.out.get(e.from);
      if (!l) this.out.set(e.from, (l = []));
      l.push(e);
    }
    const kindOf = (id: string) => tree.byId.get(id)?.kind;
    const times = (e: NEdge, at: number) =>
      e.callsComplexity ? (opsFor(e.callsComplexity, at) ?? at) : (e.callsPerRequest ?? 1);

    // Per function: database and external calls per call, with how much is uncertain.
    type Cost = { db: number; dbBig: number; ext: number; maybe: number };
    const memo = new Map<string, Cost>();
    const onStack = new Set<string>();
    const cost = (id: string): Cost => {
      const hit = memo.get(id);
      if (hit) return hit;
      const c: Cost = { db: 0, dbBig: 0, ext: 0, maybe: 0 };
      if (onStack.has(id)) return c; // a cycle the scanner didn't break
      onStack.add(id);
      for (const e of this.out.get(id) ?? []) {
        if (e.sync === false) continue; // runs off the request
        const k = times(e, n);
        const kBig = times(e, n * 10);
        const to = kindOf(e.to);
        if (e.kind === 'db' || to === 'datastore') {
          c.db += k;
          c.dbBig += kBig;
          if (e.confidence === 'maybe') c.maybe += k;
        } else if (to === 'external' || to === 'queue') {
          c.ext += k;
        } else {
          const sub = cost(e.to);
          c.db += k * sub.db;
          c.dbBig += kBig * sub.dbBig;
          c.ext += k * sub.ext;
          c.maybe += k * (e.confidence === 'maybe' ? sub.db : sub.maybe);
        }
      }
      onStack.delete(id);
      memo.set(id, c);
      return c;
    };

    const loopEdgesFrom = new Map<string, number>();
    for (const e of tree.edges) {
      if ((e.kind === 'db' || kindOf(e.to) === 'datastore') && e.callsComplexity && !inactive(e)) {
        loopEdgesFrom.set(e.from, (loopEdgesFrom.get(e.from) ?? 0) + 1);
      }
    }

    tree.graph.entrypoints.forEach((ep, idx) => {
      if (!tree.byId.has(ep.target)) return;
      // Everything it reaches, async work included (it still runs because of this flow).
      const seen = new Set<string>([ep.target]);
      const stack = [ep.target];
      while (stack.length) {
        const id = stack.pop()!;
        for (const e of this.out.get(id) ?? []) {
          if (!seen.has(e.to)) {
            seen.add(e.to);
            stack.push(e.to);
          }
        }
      }
      const fi = this.flows.length;
      let fns = 0;
      let loops = 0;
      for (const id of seen) {
        let l = this.through.get(id);
        if (!l) this.through.set(id, (l = []));
        l.push(fi);
        if (kindOf(id) === 'function') fns++;
        loops += loopEdgesFrom.get(id) ?? 0;
      }
      const c = cost(ep.target);
      const node = tree.byId.get(ep.target)!;
      const parent = node.parent ? tree.byId.get(node.parent) : undefined;
      this.flows.push({
        idx,
        name: ep.name,
        target: ep.target,
        kind: ep.kind ?? 'http',
        disabled: !!ep.disabled,
        db: c.db,
        ext: c.ext,
        fns,
        loops,
        grows: c.dbBig > c.db * 1.5,
        maybe: c.db ? c.maybe / c.db : 0,
        group: parent && parent.kind !== 'service' ? parent.name : node.name,
        groupId: parent && parent.kind !== 'service' ? parent.id : node.id,
      });
    });
    // Controllers/V1/OrdersController and Controllers/V2/OrdersController: say which.
    const ids = new Map<string, Set<string>>();
    for (const f of this.flows) {
      if (!ids.has(f.group)) ids.set(f.group, new Set());
      ids.get(f.group)!.add(f.groupId);
    }
    for (const f of this.flows) {
      if (ids.get(f.group)!.size < 2) continue;
      const dir = (tree.byId.get(f.groupId)?.src ?? f.groupId).split(/[\\/]/).slice(-2, -1)[0];
      if (dir) f.group = `${f.group} (${dir})`;
    }
  }

  /** The flows that reach a node, or anything inside it. */
  flowsThrough(id: string): number[] {
    if (!this.tree.isGroup(id)) return this.through.get(id) ?? [];
    let hit = this.groupCache.get(id);
    if (hit) return hit;
    const s = new Set<number>();
    for (const leaf of this.tree.leavesUnder.get(id) ?? []) for (const f of this.through.get(leaf) ?? []) s.add(f);
    hit = [...s];
    this.groupCache.set(id, hit);
    return hit;
  }

  private _loops?: LoopSite[];
  /** Database calls made inside loops (N+1 candidates), the most widely reached first. */
  loopSites(): LoopSite[] {
    if (this._loops) return this._loops;
    const out: LoopSite[] = [];
    for (const e of this.tree.edges) {
      if (inactive(e) || !e.callsComplexity) continue;
      if (e.kind !== 'db' && this.tree.byId.get(e.to)?.kind !== 'datastore') continue;
      out.push({ from: e.from, edge: e.id, complexity: e.callsComplexity, flows: this.flowsThrough(e.from).length });
    }
    out.sort((a, b) => (opsFor(b.complexity, this.n) ?? 0) * Math.max(1, b.flows) - (opsFor(a.complexity, this.n) ?? 0) * Math.max(1, a.flows));
    return (this._loops = out);
  }

  private _shared?: SharedQuery[];
  /** Functions that query the database themselves, by how many flows depend on them. */
  sharedQueries(): SharedQuery[] {
    if (this._shared) return this._shared;
    const q = new Map<string, number>();
    for (const e of this.tree.edges) {
      if (inactive(e) || (e.kind !== 'db' && this.tree.byId.get(e.to)?.kind !== 'datastore')) continue;
      q.set(e.from, (q.get(e.from) ?? 0) + (e.callsPerRequest ?? 1));
    }
    const out = [...q].map(([fn, queries]) => ({ fn, queries, flows: this.flowsThrough(fn).length }));
    out.sort((a, b) => b.flows - a.flows || b.queries - a.queries);
    return (this._shared = out);
  }
}

/** "Class.method" for a function in a class or module, else its name. */
export function shortName(tree: Tree, id: string): string {
  const n = tree.byId.get(id);
  if (!n) return id;
  const p = n.parent ? tree.byId.get(n.parent) : undefined;
  return n.kind === 'function' && p && p.kind !== 'service' && p.kind !== 'folder' ? `${p.name.split('/').pop()}.${n.name}` : n.name;
}

/** "POST /orders/create" without the service suffix the scanner adds to entrypoint names. */
export function flowLabel(name: string): string {
  return name.replace(/\s+\([^)]*\)$/, '').replace(/\/api\/v\{[^}]*\}/i, '/api');
}
