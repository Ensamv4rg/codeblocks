// Lays out the visible part of the tree with ELK: expanded groups become
// boxes that contain their children, everything else becomes a card.
//
// ELK is slow on deep, crowded maps (a flow through 40 modules took tens of
// seconds), so boxes that hold only cards (most modules and classes) are laid
// out here: their cards in columns by call order. ELK then sees each such box
// as one block of known size and only arranges services, folders and blocks.

import ELK, { type ElkExtendedEdge, type ElkNode } from 'elkjs/lib/elk-api.js';
import ElkWorker from 'elkjs/lib/elk-worker.min.js?worker';
import type { Edge, Node } from '@xyflow/react';
import type { Tree, VisEdge } from '../model/tree';

// In a web worker: a big layout doesn't freeze the page while it runs.
const elk = new ELK({ workerFactory: () => new ElkWorker() });

export const CARD_W = 230;
export const CARD_H = 112;

const ROOT = '__root__';
const PAD = { top: 46, left: 20, bottom: 20, right: 20 };
const GAP_X = 70;
const GAP_Y = 24;
/** Cards per column inside a block before it wraps into another column. */
const COLUMN_MAX = 6;

/** Few boxes and links: one joint ELK layout gives the nicest picture and is fast enough. */
const JOINT_MAX_BOXES = 14;
const JOINT_MAX_EDGES = 160;

type Pos = { id: string; x: number; y: number };

/** Cards of a box in columns: a card sits right of the cards in the box that call it. */
function blockLayout(kids: string[], inner: VisEdge[]): { w: number; h: number; pos: Pos[] } {
  const layer = new Map(kids.map((k) => [k, 0]));
  // Longest path from the box's entry cards; capped so a cycle can't spin.
  for (let round = 0; round < kids.length; round++) {
    let changed = false;
    for (const e of inner) {
      const next = layer.get(e.source)! + 1;
      if (next > layer.get(e.target)! && next < kids.length) {
        layer.set(e.target, next);
        changed = true;
      }
    }
    if (!changed) break;
  }
  const byLayer = new Map<number, string[]>();
  for (const k of kids) {
    const l = layer.get(k)!;
    if (!byLayer.has(l)) byLayer.set(l, []);
    byLayer.get(l)!.push(k);
  }
  // Each layer becomes one or more columns of at most COLUMN_MAX cards.
  const columns: string[][] = [];
  for (const l of [...byLayer.keys()].sort((a, b) => a - b)) {
    const cards = byLayer.get(l)!;
    for (let i = 0; i < cards.length; i += COLUMN_MAX) columns.push(cards.slice(i, i + COLUMN_MAX));
  }
  const pos: Pos[] = [];
  let rows = 0;
  columns.forEach((col, ci) => {
    rows = Math.max(rows, col.length);
    col.forEach((id, ri) => pos.push({ id, x: PAD.left + ci * (CARD_W + GAP_X), y: PAD.top + ri * (CARD_H + GAP_Y) }));
  });
  return {
    w: PAD.left + PAD.right + columns.length * CARD_W + (columns.length - 1) * GAP_X,
    h: PAD.top + PAD.bottom + rows * CARD_H + (rows - 1) * GAP_Y,
    pos,
  };
}

export async function layout(
  tree: Tree,
  expanded: Set<string>,
  visEdges: VisEdge[],
  allowed: Set<string> | null = null,
): Promise<{ nodes: Node[]; edges: Edge[]; bounds: { x: number; y: number; width: number; height: number } }> {
  const containers = new Map<string, ElkNode>();
  /** Boxes laid out here: their cards' positions inside them. */
  const blocks = new Map<string, Pos[]>();
  /** A card inside a block -> the block (what ELK sees in its place). */
  const inBlock = new Map<string, string>();
  const isBox = (id: string) => tree.isGroup(id) && expanded.has(id);

  const edgesWithin = (ids: Set<string>) => visEdges.filter((e) => ids.has(e.source) && ids.has(e.target));

  const build = (id: string): ElkNode => {
    if (!isBox(id)) return { id, width: CARD_W, height: CARD_H };
    const kids = tree.children.get(id)!.filter((c) => tree.shown(c, allowed));
    if (kids.length && kids.every((k) => !isBox(k))) {
      const b = blockLayout(kids, edgesWithin(new Set(kids)));
      blocks.set(id, b.pos);
      for (const k of kids) inBlock.set(k, id);
      return { id, width: b.w, height: b.h };
    }
    const box: ElkNode = {
      id,
      layoutOptions: { 'elk.padding': `[top=${PAD.top},left=${PAD.left},bottom=${PAD.bottom},right=${PAD.right}]` },
      children: kids.map(build),
      edges: [],
    };
    containers.set(id, box);
    return box;
  };

  const root: ElkNode = {
    id: ROOT,
    layoutOptions: {
      'elk.algorithm': 'layered',
      'elk.direction': 'RIGHT',
      'elk.hierarchyHandling': 'INCLUDE_CHILDREN',
      'elk.layered.spacing.nodeNodeBetweenLayers': '90',
      'elk.spacing.nodeNode': '36',
      'elk.layered.spacing.edgeNodeBetweenLayers': '30',
      'elk.layered.considerModelOrder.strategy': 'NODES_AND_EDGES',
    },
    children: tree.roots.filter((r) => tree.shown(r, allowed)).map(build),
    edges: [],
  };
  containers.set(ROOT, root);

  // What ELK sees for each end of a link: a card, or the block that holds it.
  const elkEnd = (id: string) => inBlock.get(id) ?? id;
  const links = new Map<string, { s: string; t: string }>();
  for (const e of visEdges) {
    const s = elkEnd(e.source);
    const t = elkEnd(e.target);
    if (s !== t) links.set(`${s}>${t}`, { s, t });
  }

  const joint = containers.size - 1 <= JOINT_MAX_BOXES && links.size <= JOINT_MAX_EDGES;
  if (!joint) {
    // Each box on its own; a link that crosses boxes becomes a link between the
    // two children of the common box that hold its ends.
    for (const c of containers.values()) {
      c.layoutOptions = { ...root.layoutOptions, ...c.layoutOptions, 'elk.hierarchyHandling': 'SEPARATE_CHILDREN' };
    }
  }
  const seen = new Set<string>();
  for (const { s, t } of links.values()) {
    const a = [...(tree.ancestors.get(s) ?? []), s];
    const b = [...(tree.ancestors.get(t) ?? []), t];
    let i = 0;
    while (i < Math.min(a.length, b.length) - 1 && a[i] === b[i]) i++;
    const container = containers.get(i === 0 ? ROOT : a[i - 1]) ?? root;
    const [from, to] = joint ? [s, t] : [a[i], b[i]];
    if (from === to || seen.has(`${from}>${to}`)) continue;
    seen.add(`${from}>${to}`);
    container.edges!.push({ id: `l:${from}>${to}`, sources: [from], targets: [to] } as ElkExtendedEdge);
  }

  const res = await elk.layout(root);

  const nodes: Node[] = [];
  const walk = (n: ElkNode, parent: string | undefined) => {
    for (const c of n.children ?? []) {
      const box = containers.has(c.id) || blocks.has(c.id);
      nodes.push({
        id: c.id,
        type: box ? 'box' : 'card',
        position: { x: c.x ?? 0, y: c.y ?? 0 },
        parentId: parent,
        data: {},
        style: box ? { width: c.width, height: c.height } : undefined,
        zIndex: box ? (tree.depth.get(c.id) ?? 0) : 1000,
      });
      if (containers.has(c.id)) walk(c, c.id);
      for (const p of blocks.get(c.id) ?? []) {
        nodes.push({ id: p.id, type: 'card', position: { x: p.x, y: p.y }, parentId: c.id, data: {}, zIndex: 1000 });
      }
    }
  };
  walk(res, undefined);

  const edges: Edge[] = visEdges.map((e) => ({
    id: e.id,
    source: e.source,
    target: e.target,
    type: 'flow',
    zIndex: 999,
  }));

  return { nodes, edges, bounds: { x: 0, y: 0, width: res.width ?? 0, height: res.height ?? 0 } };
}
