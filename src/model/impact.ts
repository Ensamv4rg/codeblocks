// What a change to a data model affects. Models carry no traffic, so this
// follows "model references" (who reads, writes, creates or uses a model)
// and then the call graph upwards to the entrypoints.

import { CLIENT_ID } from './graph';
import type { Tree } from './tree';
import type { ModelRef } from './types';

export type ImpactLevel = 'model' | 'direct' | 'possible' | 'upstream';

export interface Impact {
  model: string;
  fields: string[];
  /** Leaf (or group, for models) id -> how it is affected. */
  level: Map<string, ImpactLevel>;
  /** Functions that touch the changed fields (or the model, if no fields are picked). */
  direct: { id: string; how: string }[];
  /** Functions that pass the model around whole, and models that contain it. */
  possible: { id: string; how: string }[];
  upstream: string[];
  entrypoints: string[];
}

const KIND_TEXT: Record<ModelRef['kind'], string> = {
  reads: 'reads', writes: 'writes', creates: 'creates', uses: 'uses', has: 'contains',
};

export function computeImpact(tree: Tree, refs: ModelRef[], model: string, fields: string[]): Impact {
  const level = new Map<string, ImpactLevel>();
  const picked = new Set(fields);

  // The model, and (transitively) models that contain it.
  const models = new Set([model]);
  const containers: ModelRef[] = [];
  for (let changed = true; changed; ) {
    changed = false;
    for (const r of refs) {
      if (r.kind === 'has' && models.has(r.to) && !models.has(r.from)) {
        models.add(r.from);
        containers.push(r);
        changed = true;
      }
    }
  }
  for (const m of models) level.set(m, 'model');

  const direct = new Map<string, string[]>();
  const possible = new Map<string, string[]>();
  const note = (m: Map<string, string[]>, id: string, text: string) => {
    if (!m.has(id)) m.set(id, []);
    m.get(id)!.push(text);
  };
  for (const r of refs) {
    if (r.kind === 'has' || !models.has(r.to)) continue;
    const name = tree.byId.get(r.to)?.name ?? r.to;
    const touched = (r.fields ?? []).filter((f) => picked.has(f));
    const onSelected = r.to === model;
    if (onSelected && picked.size > 0) {
      if ((r.kind === 'reads' || r.kind === 'writes') && touched.length) {
        note(direct, r.from, `${KIND_TEXT[r.kind]} ${touched.join(', ')}`);
      } else if (r.kind === 'creates') {
        note(direct, r.from, `creates ${name}`);
      } else if (r.kind === 'uses') {
        note(possible, r.from, `uses ${name} whole`);
      }
    } else if (onSelected) {
      note(direct, r.from, r.fields?.length ? `${KIND_TEXT[r.kind]} ${r.fields.join(', ')}` : `${KIND_TEXT[r.kind]} ${name}`);
    } else {
      note(possible, r.from, `${KIND_TEXT[r.kind]} ${name} (contains ${tree.byId.get(model)?.name ?? model})`);
    }
  }
  for (const r of containers) note(possible, r.from, `contains it as ${(r.fields ?? []).join(', ')}`);
  for (const id of direct.keys()) possible.delete(id);
  for (const id of direct.keys()) level.set(id, 'direct');
  for (const id of possible.keys()) if (!level.has(id)) level.set(id, 'possible');

  // Everything that (transitively) calls an affected function.
  const callers = new Map<string, string[]>();
  for (const e of tree.edges) {
    if (!callers.has(e.to)) callers.set(e.to, []);
    callers.get(e.to)!.push(e.from);
  }
  const upstream = new Set<string>();
  const queue = [...direct.keys(), ...possible.keys()];
  while (queue.length) {
    const id = queue.pop()!;
    for (const c of callers.get(id) ?? []) {
      if (c === CLIENT_ID || level.has(c) || upstream.has(c)) continue;
      upstream.add(c);
      queue.push(c);
    }
  }
  for (const id of upstream) level.set(id, 'upstream');

  const affected = new Set([...direct.keys(), ...possible.keys(), ...upstream]);
  const entrypoints = tree.graph.entrypoints.filter((ep) => affected.has(ep.target)).map((ep) => ep.name);

  return {
    model,
    fields,
    level,
    direct: [...direct].map(([id, how]) => ({ id, how: how.join('; ') })),
    possible: [...possible].map(([id, how]) => ({ id, how: how.join('; ') })),
    upstream: [...upstream],
    entrypoints,
  };
}

const RANK: Record<ImpactLevel, number> = { model: 4, direct: 3, possible: 2, upstream: 1 };

/** The strongest impact level inside a visible card (a group shows its worst leaf). */
export function impactOf(tree: Tree, impact: Impact | null, id: string): ImpactLevel | undefined {
  if (!impact) return undefined;
  let best = impact.level.get(id);
  for (const leaf of tree.leavesUnder.get(id) ?? []) {
    const l = impact.level.get(leaf);
    if (l && (!best || RANK[l] > RANK[best])) best = l;
  }
  return best;
}
