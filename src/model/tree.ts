// The node hierarchy (service > module > class > function) and the "rollup"
// that turns leaf-level edges and metrics into what is visible at the current
// zoom level.

import { CLIENT_ID, clientNode, entryEdges, normalizeEdges, type NEdge } from './graph';
import type { CodeGraph, GraphNode, Snapshot } from './types';

/** What a focus shows: the matches, with their direct neighbours, or their whole data path. */
export type FocusScope = 'match' | 'neighbors' | 'path';

export class Tree {
  readonly byId = new Map<string, GraphNode>();
  readonly children = new Map<string, string[]>();
  readonly roots: string[] = [];
  /** Ancestors from the root down to (not including) the node. */
  readonly ancestors = new Map<string, string[]>();
  readonly depth = new Map<string, number>();
  readonly leavesUnder = new Map<string, string[]>();
  /** Leaf-level edges, including the synthetic entrypoint edges. */
  readonly edges: NEdge[];
  readonly maxDepth: number;
  /** Data-model leaves (no traffic; hidden unless asked for). */
  readonly modelLeaves = new Set<string>();
  readonly allLeaves = new Set<string>();

  constructor(readonly graph: CodeGraph) {
    const nodes = withFolders(graph.entrypoints.length ? [clientNode(), ...graph.nodes] : graph.nodes);
    for (const n of nodes) {
      this.byId.set(n.id, n);
      this.children.set(n.id, []);
    }
    for (const n of nodes) {
      if (n.parent && this.byId.has(n.parent)) this.children.get(n.parent)!.push(n.id);
      else this.roots.push(n.id);
    }
    let maxDepth = 0;
    const walk = (id: string, path: string[]) => {
      this.ancestors.set(id, path);
      this.depth.set(id, path.length);
      maxDepth = Math.max(maxDepth, path.length);
      const kids = this.children.get(id)!;
      const leaves: string[] = [];
      if (kids.length === 0) leaves.push(id);
      for (const k of kids) leaves.push(...walk(k, [...path, id]));
      this.leavesUnder.set(id, leaves);
      return leaves;
    };
    for (const r of this.roots) walk(r, []);
    this.maxDepth = maxDepth;
    this.edges = [...entryEdges(graph), ...normalizeEdges(graph.edges)];
    for (const [id, kids] of this.children) {
      if (kids.length) continue;
      this.allLeaves.add(id);
      if (this.byId.get(id)?.kind === 'model') this.modelLeaves.add(id);
    }
  }

  isGroup(id: string): boolean {
    return (this.children.get(id)?.length ?? 0) > 0;
  }

  /** The node that represents `leaf` on screen: its highest collapsed ancestor, or itself. */
  rep(leaf: string, expanded: Set<string>): string {
    for (const a of this.ancestors.get(leaf) ?? []) if (!expanded.has(a)) return a;
    return leaf;
  }

  /**
   * Set of groups to expand so that everything shallower than `level` is open,
   * and with `throughFolders` every folder too (so modules show).
   */
  expandedForLevel(level: number, throughFolders = false): Set<string> {
    const s = new Set<string>();
    for (const [id, d] of this.depth) {
      if (!this.isGroup(id)) continue;
      if (d < level || (throughFolders && this.byId.get(id)?.kind === 'folder')) {
        s.add(id);
        if (throughFolders) for (const a of this.ancestors.get(id) ?? []) s.add(a);
      }
    }
    return s;
  }

  /** Whether the viewer grouped modules into folders. */
  get hasFolders(): boolean {
    for (const n of this.byId.values()) if (n.kind === 'folder') return true;
    return false;
  }

  private boundaryCache = new Map<string, Set<string>>();

  /** Leaves under `id` that receive traffic from outside it (cached: depends only on the tree). */
  boundary(id: string): Set<string> {
    let b = this.boundaryCache.get(id);
    if (b) return b;
    const leafSet = new Set(this.leavesUnder.get(id) ?? [id]);
    b = new Set<string>();
    for (const e of this.edges) if (leafSet.has(e.to) && !leafSet.has(e.from)) b.add(e.to);
    this.boundaryCache.set(id, b);
    return b;
  }

  /**
   * Leaves matching a focus filter: a term matches a node's id, name or source
   * path (case-insensitive), or "=id" for exactly that node; everything inside
   * a match is included, and with `neighbors` also what it talks to directly.
   * Returns null when there is no filter.
   */
  focusLeaves(terms: string[], scope: FocusScope): Set<string> | null {
    const t = terms.map((x) => x.trim()).filter(Boolean);
    if (!t.length) return null;
    const matched = new Set<string>();
    for (const [id, n] of this.byId) {
      const hay = `${id}\n${n.name}\n${n.src ?? ''}`.toLowerCase();
      if (t.some((term) => (term.startsWith('=') ? id === term.slice(1) : hay.includes(term.toLowerCase())))) {
        for (const leaf of this.leavesUnder.get(id) ?? [id]) matched.add(leaf);
      }
    }
    if (scope === 'path') {
      // The data path: everything that leads to it, and everything it leads to.
      if (!this.adj) {
        const out = new Map<string, string[]>();
        const inc = new Map<string, string[]>();
        for (const e of this.edges) {
          if (!out.has(e.from)) out.set(e.from, []);
          out.get(e.from)!.push(e.to);
          if (!inc.has(e.to)) inc.set(e.to, []);
          inc.get(e.to)!.push(e.from);
        }
        this.adj = { out, inc };
      }
      const seeds = [...matched];
      for (const dir of [this.adj.inc, this.adj.out]) {
        const stack = [...seeds];
        const seen = new Set(seeds);
        while (stack.length) {
          const id = stack.pop()!;
          for (const next of dir.get(id) ?? []) {
            if (seen.has(next) || !this.byId.has(next)) continue;
            seen.add(next);
            matched.add(next);
            stack.push(next);
          }
        }
      }
    } else if (scope === 'neighbors') {
      for (const e of this.edges) {
        if (matched.has(e.from) && !matched.has(e.to)) matched.add(e.to);
      }
      for (const e of this.edges) {
        if (matched.has(e.to) && !matched.has(e.from) && this.byId.get(e.from)) matched.add(e.from);
      }
    }
    return matched;
  }

  private adj?: { out: Map<string, string[]>; inc: Map<string, string[]> };

  /** Whether a node has anything inside it that passes the focus filter. */
  shown(id: string, allowed: Set<string> | null): boolean {
    if (!allowed) return true;
    return (this.leavesUnder.get(id) ?? [id]).some((l) => allowed.has(l));
  }

  isVisible(id: string, expanded: Set<string>): boolean {
    return (this.ancestors.get(id) ?? []).every((a) => expanded.has(a));
  }
}

/** More modules than this directly in one group: split them into folders by source directory. */
const FOLDER_MIN = 16;

/**
 * Groups the modules of a crowded service into folders by source directory
 * (Controllers/V1, Services...), so opening the service shows a handful of
 * folders instead of hundreds of cards. Only the view changes: nodes keep
 * their ids, and edges still join leaves.
 */
export function withFolders(nodes: GraphNode[]): GraphNode[] {
  const kids = new Map<string, GraphNode[]>();
  for (const n of nodes) {
    if (n.kind !== 'module' || !n.parent) continue;
    let l = kids.get(n.parent);
    if (!l) kids.set(n.parent, (l = []));
    l.push(n);
  }
  const moved = new Map<string, string>(); // module id -> folder id
  const folders: GraphNode[] = [];
  type Item = { n: GraphNode; dirs: string[] };
  const split = (parent: string, items: Item[], path: string) => {
    if (items.length <= FOLDER_MIN) return;
    const buckets = new Map<string, Item[]>();
    for (const it of items) {
      if (!it.dirs.length) continue;
      let b = buckets.get(it.dirs[0]);
      if (!b) buckets.set(it.dirs[0], (b = []));
      b.push(it);
    }
    for (const [dir, b] of buckets) {
      if (b.length < 2) continue; // a folder of one module helps nobody
      // Folders with a single subfolder merge: Controllers/V1.
      const name = [dir];
      let rest = b.map((it) => ({ n: it.n, dirs: it.dirs.slice(1) }));
      while (rest.every((it) => it.dirs.length > 0 && it.dirs[0] === rest[0].dirs[0])) {
        name.push(rest[0].dirs[0]);
        rest = rest.map((it) => ({ n: it.n, dirs: it.dirs.slice(1) }));
      }
      const sub = path ? `${path}/${name.join('/')}` : name.join('/');
      const id = `${parent}/@dir:${sub}`;
      folders.push({ id, name: name.join('/'), kind: 'folder', parent, src: sub + '/', description: `Source folder ${sub}/` });
      for (const it of b) moved.set(it.n.id, id);
      split(id, rest, sub);
    }
  };
  for (const [parent, mods] of kids) {
    if (mods.length <= FOLDER_MIN) continue;
    split(
      parent,
      mods.map((n) => ({ n, dirs: (n.src ?? '').split(/[\\/]/).slice(0, -1).filter(Boolean) })),
      '',
    );
  }
  if (!folders.length) return nodes;
  // Each module goes in its deepest folder (split runs parents first, so the last write wins).
  return [...folders, ...nodes.map((n) => (moved.has(n.id) ? { ...n, parent: moved.get(n.id) } : n))];
}

export interface VisEdge {
  id: string;
  source: string;
  target: string;
  leafEdges: string[];
  async: boolean;
  maybe: boolean;
}

/** The edges visible at the current expansion, with the leaf edges each one stands for. */
export function visibleEdges(tree: Tree, expanded: Set<string>, allowed: Set<string> | null = null): VisEdge[] {
  const out = new Map<string, VisEdge>();
  for (const e of tree.edges) {
    if (allowed && (!allowed.has(e.from) || !allowed.has(e.to))) continue;
    const s = tree.rep(e.from, expanded);
    const t = tree.rep(e.to, expanded);
    if (s === t) continue;
    const id = `${s}=>${t}`;
    let v = out.get(id);
    if (!v) {
      v = { id, source: s, target: t, leafEdges: [], async: true, maybe: true };
      out.set(id, v);
    }
    v.leafEdges.push(e.id);
    if (e.sync !== false) v.async = false;
    if (e.confidence !== 'maybe') v.maybe = false;
  }
  return [...out.values()];
}

export interface ViewNode {
  rps: number;
  latencyMs: number;
  /** null = unbounded (runs on its caller's thread). */
  util: number | null;
  err: number;
  down: boolean;
  degraded: boolean;
  unknown: boolean;
  backlog: number;
  capacity: number;
  /** 0..1 while warming up after a restart. */
  warmup?: number;
}

export interface ViewEdge {
  rps: number;
  latencyMs: number;
  pFail: number;
  pTimeout: number;
  targetDown: boolean;
  /** Every call it stands for is a switched-off alternative. */
  inactive: boolean;
}

const edgeIndex = new WeakMap<Tree, Map<string, NEdge>>();

export function rollup(
  tree: Tree,
  expanded: Set<string>,
  visEdges: VisEdge[],
  snap: Snapshot,
  allowed: Set<string> | null = null,
): { nodes: Record<string, ViewNode>; edges: Record<string, ViewEdge> } {
  let edgeById = edgeIndex.get(tree);
  if (!edgeById) {
    edgeById = new Map(tree.edges.map((e) => [e.id, e]));
    edgeIndex.set(tree, edgeById);
  }
  const entryByTarget = new Map(snap.entries.map((x) => [x.target, x]));
  const edges: Record<string, ViewEdge> = {};
  for (const v of visEdges) {
    let rps = 0, lat = 0, pFail = 0, pTimeout = 0, targetDown = false, live = 0, off = 0;
    for (const id of v.leafEdges) {
      const m = snap.edges[id];
      const le = edgeById.get(id)!;
      if (le.from === CLIENT_ID) {
        const entry = entryByTarget.get(le.to);
        const tm = snap.nodes[le.to];
        rps += entry?.rps ?? 0;
        lat = Math.max(lat, tm?.latencyMs ?? 0);
        pFail = Math.max(pFail, tm?.err ?? 0);
        if (tm?.down) targetDown = true;
        continue;
      }
      if (!m) continue;
      if (m.inactive) {
        off++;
        continue;
      }
      live++;
      rps += m.rps;
      lat = Math.max(lat, m.latencyMs);
      pFail = Math.max(pFail, m.pFail);
      pTimeout = Math.max(pTimeout, m.pTimeout);
      if (snap.nodes[le.to]?.down) targetDown = true;
    }
    edges[v.id] = { rps, latencyMs: lat, pFail, pTimeout, targetDown, inactive: off > 0 && live === 0 };
  }

  // Visible cards: any visible node that is a leaf or a collapsed group.
  const nodes: Record<string, ViewNode> = {};
  const incoming = new Map<string, number>();
  for (const v of visEdges) incoming.set(v.target, (incoming.get(v.target) ?? 0) + (edges[v.id]?.rps ?? 0));

  for (const [id] of tree.byId) {
    if (!tree.isVisible(id, expanded)) continue;
    if (tree.isGroup(id) && expanded.has(id)) continue;
    if (!tree.shown(id, allowed)) continue;

    if (id === CLIENT_ID) {
      const rps = snap.entries.reduce((a, e) => a + e.rps, 0);
      const ok = snap.entries.reduce((a, e) => a + e.rps * e.success, 0);
      const lat = snap.entries.reduce((a, e) => a + e.rps * e.latencyMs, 0);
      nodes[id] = {
        rps, latencyMs: rps ? lat / rps : 0, util: null, err: rps ? 1 - ok / rps : 0,
        down: false, degraded: false, unknown: false, backlog: 0, capacity: Infinity,
      };
      continue;
    }

    const allLeaves = tree.leavesUnder.get(id) ?? [id];
    const leaves = allowed ? allLeaves.filter((l) => allowed.has(l)) : allLeaves;
    // Leaves that receive traffic from outside this group: they define its latency/errors.
    const boundary = tree.boundary(id);

    let lat = 0, err = 0, util: number | null = null, backlog = 0, capacity = Infinity;
    let downCount = 0, degraded = false, unknown = false, wSum = 0;
    let warmup: number | undefined;
    for (const l of leaves) {
      const m = snap.nodes[l];
      if (!m) continue;
      if (m.down) downCount++;
      if (m.warmup !== undefined) warmup = Math.min(warmup ?? 1, m.warmup);
      if (m.degraded) degraded = true;
      if (m.unknown) unknown = true;
      backlog += m.backlog;
      if (Number.isFinite(m.capacity)) {
        util = Math.max(util ?? 0, m.util);
        capacity = Math.min(capacity, m.capacity);
      }
      if (boundary.has(l) || leaves.length === 1) {
        // Weight by traffic so one failing endpoint doesn't hide a healthy busy one.
        const w = Math.max(m.arrival, 1e-9);
        wSum += w;
        lat += w * m.latencyMs;
        err += w * m.err;
      }
    }
    if (wSum > 0) {
      lat /= wSum;
      err /= wSum;
    }
    nodes[id] = {
      rps: incoming.get(id) ?? 0,
      latencyMs: lat,
      util,
      err,
      down: downCount > 0 && downCount === leaves.length,
      degraded,
      unknown,
      backlog,
      capacity,
      warmup,
    };
  }
  return { nodes, edges };
}
