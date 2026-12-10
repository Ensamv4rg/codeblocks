import type { CodeGraph, GraphEdge, GraphNode } from './types';

export type NEdge = GraphEdge & { id: string };

export const CLIENT_ID = '__clients__';

/** Gives every edge a stable unique id. */
export function normalizeEdges(edges: GraphEdge[]): NEdge[] {
  const seen = new Map<string, number>();
  return edges.map((e) => {
    let id = e.id ?? `${e.from}->${e.to}`;
    const count = seen.get(id) ?? 0;
    seen.set(id, count + 1);
    if (count > 0) id = `${id}#${count}`;
    return { ...e, id };
  });
}

/** Synthetic edges from the "Clients" node to each entrypoint. */
export function entryEdges(graph: CodeGraph): NEdge[] {
  return graph.entrypoints.filter((ep) => !ep.disabled).map((ep) => ({
    id: `entry:${ep.target}`,
    from: CLIENT_ID,
    to: ep.target,
    kind: 'http',
    sync: true,
  }));
}

export function clientNode(): GraphNode {
  return { id: CLIENT_ID, name: 'Clients', kind: 'client', description: 'Incoming traffic (entrypoints).' };
}

export function validateGraph(raw: unknown): { graph?: CodeGraph; errors: string[] } {
  const errors: string[] = [];
  const g = raw as Partial<CodeGraph>;
  if (!g || typeof g !== 'object') return { errors: ['Not a JSON object.'] };
  if (!Array.isArray(g.nodes)) errors.push('"nodes" must be an array.');
  if (!Array.isArray(g.edges)) errors.push('"edges" must be an array.');
  if (errors.length) return { errors };

  const ids = new Set<string>();
  for (const n of g.nodes!) {
    if (!n.id || !n.name || !n.kind) errors.push(`Node ${JSON.stringify(n).slice(0, 60)} needs id, name and kind.`);
    if (ids.has(n.id)) errors.push(`Duplicate node id "${n.id}".`);
    ids.add(n.id);
  }
  const parents = new Set<string>();
  for (const n of g.nodes!) {
    if (n.parent) {
      if (!ids.has(n.parent)) errors.push(`Node "${n.id}" has unknown parent "${n.parent}".`);
      parents.add(n.parent);
    }
  }
  for (const e of g.edges!) {
    if (!ids.has(e.from)) errors.push(`Edge from unknown node "${e.from}".`);
    if (!ids.has(e.to)) errors.push(`Edge to unknown node "${e.to}".`);
    if (parents.has(e.from) || parents.has(e.to))
      errors.push(`Edge ${e.from} -> ${e.to} must connect leaf nodes (nodes without children).`);
  }
  for (const ep of g.entrypoints ?? []) {
    if (!ids.has(ep.target)) errors.push(`Entrypoint "${ep.name}" targets unknown node "${ep.target}".`);
  }
  if (errors.length) return { errors };
  // Model references to unknown nodes are dropped rather than rejected.
  if (Array.isArray(g.refs)) g.refs = g.refs.filter((r) => ids.has(r.from) && ids.has(r.to));
  return {
    graph: { version: 1, name: g.name ?? 'Untitled', ...g, entrypoints: g.entrypoints ?? [] } as CodeGraph,
    errors,
  };
}
