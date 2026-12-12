import { create } from 'zustand';
import { DEFAULT_PARAMS } from '../sim/engine';
import type { SimCommand } from '../sim/protocol';
import { rollup, Tree, visibleEdges, type FocusScope, type ViewEdge, type ViewNode, type VisEdge } from '../model/tree';
import { computeImpact, type Impact } from '../model/impact';
import { effectiveEntries, loadEdits, saveEdits, type EntryEdits } from '../model/entries';
import type {
  CodeGraph, EdgeOverride, Entrypoint, NodeOverride, Scenario, SimParams, Snapshot,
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

/** Where the user was: what the map focused on and what was selected. */
export interface NavPoint {
  focus: string[];
  scope: FocusScope;
  selection: Selection;
}

export type ExplorerTab = 'flows' | 'hotspots' | 'traffic';

export interface HistoryPoint {
  t: number;
  entries: { latencyMs: number; success: number }[];
}

interface AppState {
  /** The graph in use: as loaded, with the user's entrypoint changes applied. */
  graph: CodeGraph;
  /** The graph as loaded. */
  sourceGraph: CodeGraph;
  /** The user's changes to the entrypoints, saved per graph in the browser. */
  entryEdits: EntryEdits;
  tree: Tree;
  /** DEFAULT_PARAMS with the graph's own defaults applied. */
  baseParams: SimParams;
  expanded: Set<string>;
  /** Focus filter terms (path, service, module or "=id"). */
  focus: string[];
  focusScope: FocusScope;
  /** Leaves passing the focus filter, null = everything. */
  allowed: Set<string> | null;
  /** What a change to a data model would affect (null = not showing). */
  impact: Impact | null;
  showModels: boolean;
  /** What the map shows: the focus filter, minus data models unless shown or involved. */
  viewAllowed: Set<string> | null;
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
  setLevel(level: number, throughFolders?: boolean): void;
  /** scope: a FocusScope, or true/false for with/without direct neighbours. */
  setFocus(terms: string[], scope?: FocusScope | boolean): void;
  setImpact(model: string | null, fields?: string[]): void;
  setShowModels(v: boolean): void;
  /** Makes the code a model change touches fail, to see what breaks. */
  simulateImpact(): void;
  select(sel: Selection): void;
  setParams(p: Partial<SimParams>): void;
  setNodeOverride(id: string, ov: Partial<NodeOverride>): void;
  setEdgeOverride(id: string, ov: Partial<EdgeOverride>): void;
  /** Several edge overrides in one update (switching an implementation everywhere). */
  setEdgeOverrides(changes: Record<string, Partial<EdgeOverride>>): void;
  /** Changes an entrypoint (null removes one the user added, or resets a scanned one). */
  setEntry(target: string, patch: (Partial<Entrypoint> & { added?: boolean }) | null): void;
  /** Makes a node an entrypoint. */
  addEntry(target: string): void;
  resetEntries(): void;
  applyScenario(s: Scenario | null): void;
  resetSim(): void;
  setRunning(v: boolean): void;
  setShowLabels(v: boolean): void;
  setAppearance(a: Partial<Appearance>): void;
  setFx(fx: 'full' | 'lite' | 'off'): void;
  applySnapshot(s: Snapshot): void;

  /** Back/forward through focus and selection. */
  navBack: NavPoint[];
  navForward: NavPoint[];
  /** Goes somewhere new, remembering where the user was. */
  navigate(focus: string[], scope?: FocusScope, selection?: Selection): void;
  goBack(): void;
  goForward(): void;
  /** The left-hand explorer: null = closed. */
  explorer: ExplorerTab | null;
  setExplorer(tab: ExplorerTab | null): void;
  /** Replaces several entrypoints' changes at once (traffic mix). */
  setEntries(patches: Record<string, (Partial<Entrypoint> & { added?: boolean }) | null>): void;
}

const NAV_LIMIT = 60;
const sameNav = (a: NavPoint, b: NavPoint) =>
  a.scope === b.scope && a.focus.join('\n') === b.focus.join('\n') && a.selection?.id === b.selection?.id && a.selection?.type === b.selection?.type;

const HISTORY_LEN = 150;
const EXPLORER_KEY = 'codeblocks.explorer';
function loadExplorer(): ExplorerTab | null {
  try {
    const v = localStorage.getItem(EXPLORER_KEY);
    if (v === 'flows' || v === 'hotspots' || v === 'traffic') return v;
    if (v === '') return null;
  } catch {
    /* no storage: fall through */
  }
  // First visit: open on wide screens, where it fits beside the map.
  return typeof window !== 'undefined' && window.innerWidth >= 1280 ? 'flows' : null;
}
export const IMPACT_TERM = '@impact';

const worker = new Worker(new URL('../sim/worker.ts', import.meta.url), { type: 'module' });
const send = (cmd: SimCommand) => worker.postMessage(cmd);

function clean<T extends object>(o: T): T {
  const r = { ...o } as Record<string, unknown>;
  for (const k of Object.keys(r)) if (r[k] === undefined) delete r[k];
  return r as T;
}

export const useApp = create<AppState>((set, get) => {
  // Data models have no traffic; they clutter the map unless asked for.
  const viewAllowedFor = (tree: Tree, allowed: Set<string> | null, showModels: boolean, impact: Impact | null) => {
    if (showModels || allowed || tree.modelLeaves.size === 0) return allowed;
    const out = new Set<string>();
    for (const l of tree.allLeaves) if (!tree.modelLeaves.has(l) || impact?.level.has(l)) out.add(l);
    return out;
  };

  const derive = (
    tree: Tree,
    expanded: Set<string>,
    snapshot: Snapshot | null,
    focusAllowed = get().allowed,
    showModels = get().showModels,
    impact = get().impact,
  ) => {
    const allowed = viewAllowedFor(tree, focusAllowed, showModels, impact);
    const visEdges = visibleEdges(tree, expanded, allowed);
    const visEdgeById = Object.fromEntries(visEdges.map((e) => [e.id, e]));
    const view = snapshot ? rollup(tree, expanded, visEdges, snapshot, allowed) : { nodes: {}, edges: {} };
    return { visEdges, visEdgeById, viewNodes: view.nodes, viewEdges: view.edges, viewAllowed: allowed };
  };

  // Entrypoints are links from the Clients node, so a change rebuilds the tree;
  // what's expanded, focused and selected stays as it is.
  const applyEntries = (edits: EntryEdits) => {
    const { sourceGraph, focus, focusScope } = get();
    const ids = new Set(sourceGraph.nodes.map((n) => n.id));
    const entrypoints = effectiveEntries(sourceGraph.entrypoints, edits, (id) => ids.has(id));
    const graph = { ...sourceGraph, entrypoints };
    const tree = new Tree(graph);
    saveEdits(sourceGraph.name, edits);
    set({ graph, tree, entryEdits: edits, history: [] });
    send({ type: 'entries', entries: entrypoints });
    get().setFocus(focus, focusScope);
  };

  const pushOverrides = () => {
    const { nodeOverrides, edgeOverrides } = get();
    send({ type: 'overrides', nodes: nodeOverrides, edges: edgeOverrides });
  };

  return {
    graph: null as unknown as CodeGraph,
    sourceGraph: null as unknown as CodeGraph,
    entryEdits: {},
    tree: null as unknown as Tree,
    baseParams: DEFAULT_PARAMS,
    expanded: new Set(),
    focus: [],
    focusScope: 'neighbors',
    allowed: null,
    impact: null,
    showModels: false,
    viewAllowed: null,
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

    loadGraph(source) {
      const entryEdits = loadEdits(source.name);
      const ids = new Set(source.nodes.map((n) => n.id));
      const graph = { ...source, entrypoints: effectiveEntries(source.entrypoints, entryEdits, (id) => ids.has(id)) };
      const tree = new Tree(graph);
      const expanded = tree.expandedForLevel(1);
      const baseParams = { ...DEFAULT_PARAMS, ...(graph.defaults ?? {}) };
      set({
        navBack: [], navForward: [],
        graph, sourceGraph: source, entryEdits, tree, expanded, selection: null, params: baseParams, baseParams, focus: [], allowed: null, impact: null,
        nodeOverrides: {}, edgeOverrides: {}, snapshot: null, history: [], activeScenario: null,
        ...derive(tree, expanded, null, null, get().showModels, null),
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

    setFocus(terms, scope) {
      const { tree, snapshot } = get();
      const focusScope: FocusScope = scope === undefined ? get().focusScope : scope === true ? 'neighbors' : scope === false ? 'match' : scope;
      let allowed = tree.focusLeaves(terms.filter((t) => t !== IMPACT_TERM), focusScope);
      // "@impact": everything a model change affects.
      const impact = get().impact;
      if (terms.includes(IMPACT_TERM) && impact) {
        allowed = new Set(allowed ?? []);
        for (const id of impact.level.keys()) for (const l of tree.leavesUnder.get(id) ?? [id]) allowed.add(l);
      }
      // Open the services and modules that hold what's in focus.
      const expanded = new Set(allowed ? tree.expandedForLevel(1) : get().expanded);
      if (allowed) {
        const direct = new Set(allowed);
        for (const leaf of direct) for (const a of tree.ancestors.get(leaf) ?? []) expanded.add(a);
      }
      set({ focus: terms, focusScope, allowed, expanded, ...derive(tree, expanded, snapshot, allowed) });
    },

    setShowModels(showModels) {
      const { tree, expanded, snapshot } = get();
      set({ showModels, ...derive(tree, expanded, snapshot, get().allowed, showModels) });
    },

    setLevel(level, throughFolders) {
      const { tree, snapshot } = get();
      const expanded = tree.expandedForLevel(level, throughFolders);
      set({ expanded, ...derive(tree, expanded, snapshot) });
    },

    select(selection) {
      set({ selection });
      // Selecting a data model shows what depends on it.
      const node = selection?.type === 'node' ? get().tree.byId.get(selection.id) : undefined;
      if (node?.kind === 'model' && get().impact?.model !== node.id) get().setImpact(node.id, []);
    },

    setImpact(model, fields = []) {
      const { tree, graph } = get();
      const impact = model ? computeImpact(tree, graph.refs ?? [], model, fields) : null;
      if (!impact && get().focus.includes(IMPACT_TERM)) {
        set({ impact: null });
        get().setFocus(get().focus.filter((t) => t !== IMPACT_TERM));
      }
      // Show the models involved (and open their modules) while the impact is on.
      const expanded = new Set(get().expanded);
      if (impact) for (const id of impact.level.keys()) if (tree.modelLeaves.has(id)) for (const a of tree.ancestors.get(id) ?? []) expanded.add(a);
      set({ impact, expanded, ...derive(tree, expanded, get().snapshot, get().allowed, get().showModels, impact) });
      if (impact && get().focus.includes(IMPACT_TERM)) get().setFocus(get().focus); // follow the new impact
    },

    simulateImpact() {
      const impact = get().impact;
      if (!impact) return;
      const nodeOverrides = { ...get().nodeOverrides };
      for (const d of impact.direct) nodeOverrides[d.id] = { ...nodeOverrides[d.id], errorRate: 1 };
      set({ nodeOverrides, activeScenario: null });
      pushOverrides();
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

    setEdgeOverrides(changes) {
      const edgeOverrides = { ...get().edgeOverrides };
      for (const [id, ov] of Object.entries(changes)) {
        const merged = clean({ ...edgeOverrides[id], ...ov });
        if (Object.keys(merged).length === 0) delete edgeOverrides[id];
        else edgeOverrides[id] = merged;
      }
      set({ edgeOverrides, activeScenario: null });
      pushOverrides();
    },

    setEntry(target, patch) {
      const edits = { ...get().entryEdits };
      if (patch === null) delete edits[target];
      else edits[target] = clean({ ...edits[target], ...patch });
      applyEntries(edits);
    },

    addEntry(target) {
      const node = get().tree.byId.get(target);
      if (!node) return;
      const p = node.parent ? get().tree.byId.get(node.parent) : undefined;
      const name = node.kind === 'function' && p && p.kind !== 'service' ? `${p.name}.${node.name}` : node.name;
      const existing = get().sourceGraph.entrypoints.some((e) => e.target === target);
      get().setEntry(target, existing ? { disabled: false } : { added: true, name, kind: 'custom', rps: 1, pattern: 'steady' });
    },

    resetEntries() {
      applyEntries({});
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

    navBack: [],
    navForward: [],
    navigate(focus, scope, selection) {
      const s = get();
      const here: NavPoint = { focus: s.focus, scope: s.focusScope, selection: s.selection };
      const next: NavPoint = { focus, scope: scope ?? s.focusScope, selection: selection === undefined ? s.selection : selection };
      if (sameNav(here, next)) return;
      set({ navBack: [...s.navBack, here].slice(-NAV_LIMIT), navForward: [] });
      s.setFocus(next.focus, next.scope);
      if (selection !== undefined) s.select(selection);
    },
    goBack() {
      const s = get();
      const prev = s.navBack[s.navBack.length - 1];
      if (!prev) return;
      set({ navBack: s.navBack.slice(0, -1), navForward: [...s.navForward, { focus: s.focus, scope: s.focusScope, selection: s.selection }] });
      s.setFocus(prev.focus, prev.scope);
      s.select(prev.selection);
    },
    goForward() {
      const s = get();
      const next = s.navForward[s.navForward.length - 1];
      if (!next) return;
      set({ navForward: s.navForward.slice(0, -1), navBack: [...s.navBack, { focus: s.focus, scope: s.focusScope, selection: s.selection }] });
      s.setFocus(next.focus, next.scope);
      s.select(next.selection);
    },

    explorer: loadExplorer(),
    setExplorer(explorer) {
      set({ explorer });
      try {
        localStorage.setItem(EXPLORER_KEY, explorer ?? '');
      } catch {
        /* keep it for this session */
      }
    },

    setEntries(patches) {
      const edits = { ...get().entryEdits };
      for (const [target, patch] of Object.entries(patches)) {
        if (patch === null) delete edits[target];
        else edits[target] = clean({ ...edits[target], ...patch });
      }
      applyEntries(edits);
    },

    applySnapshot(snapshot) {
      const { tree, expanded, visEdges, viewAllowed } = get();
      if (!tree) return;
      const view = rollup(tree, expanded, visEdges, snapshot, viewAllowed);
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
// paint, so large graphs don't fall behind the simulation. On a map so big that
// redrawing it takes longer than that, wait four redraws between snapshots:
// the numbers update less often, but the page never stops responding.
const MIN_APPLY_MS = 200;
let latest: Snapshot | null = null;
let scheduled = false;
let lastApply = 0;
let redrawMs = 0;
const flush = () => {
  scheduled = false;
  if (!latest) return;
  const wait = Math.max(MIN_APPLY_MS, redrawMs * 4) - (performance.now() - lastApply);
  if (wait > 0) {
    scheduled = true;
    setTimeout(() => requestAnimationFrame(flush), wait);
    return;
  }
  const snap = latest;
  latest = null;
  lastApply = performance.now();
  useApp.getState().applySnapshot(snap);
  // React renders the change before the next frame: the time until then is the redraw.
  const started = lastApply;
  requestAnimationFrame(() => {
    redrawMs = Math.min(5000, performance.now() - started);
  });
};
worker.onmessage = (ev: MessageEvent<Snapshot>) => {
  latest = ev.data;
  if (!scheduled) {
    scheduled = true;
    requestAnimationFrame(flush);
  }
};
