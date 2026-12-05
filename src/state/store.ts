import { create } from 'zustand';
import { DEFAULT_PARAMS } from '../sim/engine';
import type { SimCommand } from '../sim/protocol';
import { rollup, Tree, visibleEdges, type ViewEdge, type ViewNode, type VisEdge } from '../model/tree';
import type {
  CodeGraph, EdgeOverride, NodeOverride, Scenario, SimParams, Snapshot,
} from '../model/types';
import type { EffectsSetting, ModeSetting, ThemeId } from '../theme/themes';

export interface Appearance {
  theme: ThemeId;
  mode: ModeSetting;
  effects: EffectsSetting;
}

const APPEARANCE_KEY = 'codeblocks.appearance';
const DEFAULT_APPEARANCE: Appearance = { theme: 'aurora', mode: 'system', effects: 'auto' };

function loadAppearance(): Appearance {
  try {
    const raw = JSON.parse(localStorage.getItem(APPEARANCE_KEY) ?? '{}');
    return { ...DEFAULT_APPEARANCE, ...raw };
  } catch {
    return DEFAULT_APPEARANCE;
  }
}

export type Selection = { type: 'node' | 'edge'; id: string } | null;

export interface HistoryPoint {
  t: number;
  entries: { latencyMs: number; success: number }[];
}

interface AppState {
  graph: CodeGraph;
  tree: Tree;
  /** DEFAULT_PARAMS with the graph's own defaults applied. */
  baseParams: SimParams;
  expanded: Set<string>;
  visEdges: VisEdge[];
  visEdgeById: Record<string, VisEdge>;
  selection: Selection;
  params: SimParams;
  nodeOverrides: Record<string, NodeOverride>;
  edgeOverrides: Record<string, EdgeOverride>;
  running: boolean;
  showLabels: boolean;
  appearance: Appearance;
  /** Effects level in use (resolved from appearance.effects and the map size). */
  fx: 'full' | 'lite' | 'off';
  activeScenario: string | null;
  snapshot: Snapshot | null;
  history: HistoryPoint[];
  viewNodes: Record<string, ViewNode>;
  viewEdges: Record<string, ViewEdge>;

  loadGraph(graph: CodeGraph): void;
  toggleExpand(id: string): void;
  setLevel(level: number): void;
  select(sel: Selection): void;
  setParams(p: Partial<SimParams>): void;
  setNodeOverride(id: string, ov: Partial<NodeOverride>): void;
  setEdgeOverride(id: string, ov: Partial<EdgeOverride>): void;
  applyScenario(s: Scenario | null): void;
  resetSim(): void;
  setRunning(v: boolean): void;
  setShowLabels(v: boolean): void;
  setAppearance(a: Partial<Appearance>): void;
  setFx(fx: 'full' | 'lite' | 'off'): void;
  applySnapshot(s: Snapshot): void;
}

const HISTORY_LEN = 150;

const worker = new Worker(new URL('../sim/worker.ts', import.meta.url), { type: 'module' });
const send = (cmd: SimCommand) => worker.postMessage(cmd);

function clean<T extends object>(o: T): T {
  const r = { ...o } as Record<string, unknown>;
  for (const k of Object.keys(r)) if (r[k] === undefined) delete r[k];
  return r as T;
}

export const useApp = create<AppState>((set, get) => {
  const derive = (tree: Tree, expanded: Set<string>, snapshot: Snapshot | null) => {
    const visEdges = visibleEdges(tree, expanded);
    const visEdgeById = Object.fromEntries(visEdges.map((e) => [e.id, e]));
    const view = snapshot ? rollup(tree, expanded, visEdges, snapshot) : { nodes: {}, edges: {} };
    return { visEdges, visEdgeById, viewNodes: view.nodes, viewEdges: view.edges };
  };

  const pushOverrides = () => {
    const { nodeOverrides, edgeOverrides } = get();
    send({ type: 'overrides', nodes: nodeOverrides, edges: edgeOverrides });
  };

  return {
    graph: null as unknown as CodeGraph,
    tree: null as unknown as Tree,
    baseParams: DEFAULT_PARAMS,
    expanded: new Set(),
    visEdges: [],
    visEdgeById: {},
    selection: null,
    params: DEFAULT_PARAMS,
    nodeOverrides: {},
    edgeOverrides: {},
    running: true,
    showLabels: true,
    appearance: loadAppearance(),
    fx: 'lite',
    activeScenario: null,
    snapshot: null,
    history: [],
    viewNodes: {},
    viewEdges: {},

    loadGraph(graph) {
      const tree = new Tree(graph);
      const expanded = tree.expandedForLevel(1);
      const baseParams = { ...DEFAULT_PARAMS, ...(graph.defaults ?? {}) };
      set({
        graph, tree, expanded, selection: null, params: baseParams, baseParams,
        nodeOverrides: {}, edgeOverrides: {}, snapshot: null, history: [], activeScenario: null,
        ...derive(tree, expanded, null),
      });
      send({ type: 'load', graph, params: baseParams });
      send({ type: 'running', value: get().running });
    },

    toggleExpand(id) {
      const { tree, snapshot } = get();
      if (!tree.isGroup(id)) return;
      const expanded = new Set(get().expanded);
      if (expanded.has(id)) {
        // Collapsing a group also collapses everything inside it.
        for (const [d, anc] of tree.ancestors) if (anc.includes(id)) expanded.delete(d);
        expanded.delete(id);
      } else {
        for (const a of tree.ancestors.get(id) ?? []) expanded.add(a);
        expanded.add(id);
      }
      set({ expanded, ...derive(tree, expanded, snapshot) });
    },

    setLevel(level) {
      const { tree, snapshot } = get();
      const expanded = tree.expandedForLevel(level);
      set({ expanded, ...derive(tree, expanded, snapshot) });
    },

    select(selection) {
      set({ selection });
    },

    setParams(p) {
      const params = { ...get().params, ...p };
      set({ params, activeScenario: null });
      send({ type: 'params', params });
    },

    setNodeOverride(id, ov) {
      const merged = clean({ ...get().nodeOverrides[id], ...ov });
      const nodeOverrides = { ...get().nodeOverrides, [id]: merged };
      if (Object.keys(merged).length === 0) delete nodeOverrides[id];
      set({ nodeOverrides, activeScenario: null });
      pushOverrides();
    },

    setEdgeOverride(id, ov) {
      const merged = clean({ ...get().edgeOverrides[id], ...ov });
      const edgeOverrides = { ...get().edgeOverrides, [id]: merged };
      if (Object.keys(merged).length === 0) delete edgeOverrides[id];
      set({ edgeOverrides, activeScenario: null });
      pushOverrides();
    },

    applyScenario(s) {
      const params = { ...get().baseParams, ...(s?.params ?? {}) };
      set({
        params,
        nodeOverrides: { ...(s?.nodeOverrides ?? {}) },
        edgeOverrides: { ...(s?.edgeOverrides ?? {}) },
        activeScenario: s?.name ?? null,
      });
      send({ type: 'params', params });
      pushOverrides();
    },

    resetSim() {
      set({ history: [] });
      send({ type: 'reset' });
    },

    setRunning(running) {
      set({ running });
      send({ type: 'running', value: running });
    },

    setShowLabels(showLabels) {
      set({ showLabels });
    },

    setFx(fx) {
      if (get().fx !== fx) set({ fx });
    },

    setAppearance(a) {
      const appearance = { ...get().appearance, ...a };
      set({ appearance });
      try {
        localStorage.setItem(APPEARANCE_KEY, JSON.stringify(appearance));
      } catch {
        /* private mode: keep it for this session */
      }
    },

    applySnapshot(snapshot) {
      const { tree, expanded, visEdges } = get();
      if (!tree) return;
      const view = rollup(tree, expanded, visEdges, snapshot);
      const point: HistoryPoint = {
        t: snapshot.t,
        entries: snapshot.entries.map((e) => ({ latencyMs: e.latencyMs, success: e.success })),
      };
      const history = [...get().history, point].slice(-HISTORY_LEN);
      set({ snapshot, history, viewNodes: view.nodes, viewEdges: view.edges });
    },
  };
});

// Apply at most one snapshot per ~200ms and only when the browser is ready to
// paint, so large graphs don't fall behind the simulation.
const MIN_APPLY_MS = 200;
let latest: Snapshot | null = null;
let scheduled = false;
let lastApply = 0;
const flush = () => {
  scheduled = false;
  if (!latest) return;
  const wait = MIN_APPLY_MS - (performance.now() - lastApply);
  if (wait > 0) {
    scheduled = true;
    setTimeout(() => requestAnimationFrame(flush), wait);
    return;
  }
  const snap = latest;
  latest = null;
  lastApply = performance.now();
  useApp.getState().applySnapshot(snap);
};
worker.onmessage = (ev: MessageEvent<Snapshot>) => {
  latest = ev.data;
  if (!scheduled) {
    scheduled = true;
    requestAnimationFrame(flush);
  }
};
