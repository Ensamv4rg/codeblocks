// Lays out the visible part of the tree with ELK: expanded groups become
// boxes that contain their children, everything else becomes a card.

import ELK, { type ElkExtendedEdge, type ElkNode } from 'elkjs/lib/elk.bundled.js';
import type { Edge, Node } from '@xyflow/react';
import type { Tree, VisEdge } from '../model/tree';

const elk = new ELK();

export const CARD_W = 230;
export const CARD_H = 112;

const ROOT = '__root__';

export async function layout(
  tree: Tree,
  expanded: Set<string>,
  visEdges: VisEdge[],
  allowed: Set<string> | null = null,
): Promise<{ nodes: Node[]; edges: Edge[]; bounds: { x: number; y: number; width: number; height: number } }> {
  const containers = new Map<string, ElkNode>();

  const build = (id: string): ElkNode => {
    if (tree.isGroup(id) && expanded.has(id)) {
      const box: ElkNode = {
        id,
        layoutOptions: { 'elk.padding': '[top=46,left=20,bottom=20,right=20]' },
        children: tree.children.get(id)!.filter((c) => tree.shown(c, allowed)).map(build),
        edges: [],
      };
      containers.set(id, box);
      return box;
    }
    return { id, width: CARD_W, height: CARD_H };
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

  // ELK wants each edge in the lowest container that holds both ends.
  for (const e of visEdges) {
    const a = tree.ancestors.get(e.source) ?? [];
    const b = tree.ancestors.get(e.target) ?? [];
    let lca = ROOT;
    for (let i = 0; i < Math.min(a.length, b.length) && a[i] === b[i]; i++) lca = a[i];
    const edge: ElkExtendedEdge = { id: e.id, sources: [e.source], targets: [e.target] };
    containers.get(lca)!.edges!.push(edge);
  }

  const res = await elk.layout(root);

  const nodes: Node[] = [];
  const walk = (n: ElkNode, parent: string | undefined) => {
    for (const c of n.children ?? []) {
      const isBox = containers.has(c.id);
      nodes.push({
        id: c.id,
        type: isBox ? 'box' : 'card',
        position: { x: c.x ?? 0, y: c.y ?? 0 },
        parentId: parent,
        data: {},
        style: isBox ? { width: c.width, height: c.height } : undefined,
        zIndex: isBox ? (tree.depth.get(c.id) ?? 0) : 1000,
      });
      if (isBox) walk(c, c.id);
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
