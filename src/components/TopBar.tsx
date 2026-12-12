import { useEffect, useMemo, useRef, useState } from 'react';
import { useApp } from '../state/store';
import { validateGraph } from '../model/graph';
import { GuidePage } from './GuidePage';
import { ImportDialog } from './ImportDialog';
import { AppearanceMenu } from './AppearanceMenu';
import { Icon, Logo } from './Icons';
import type { Mode } from '../theme/themes';

const params = new URLSearchParams(location.search);
const linkedRepo = params.get('repo') ?? undefined;
const linkedRef = params.get('ref') ?? undefined;
// Back from "Sign in with GitHub": reopen the import dialog.
const backFromSignIn = params.get('import') === '1';
if (backFromSignIn) {
  params.delete('import');
  history.replaceState(null, '', location.pathname + (params.toString() ? `?${params}` : ''));
}

const LEVELS = ['Services', 'Modules', 'Functions'];
/** With folders: what each button shows, and how to open the map for it. */
const FOLDER_LEVELS: { label: string; level: number; through?: boolean }[] = [
  { label: 'Services', level: 0 },
  { label: 'Folders', level: 1 },
  { label: 'Modules', level: 1, through: true },
  { label: 'Functions', level: Infinity },
];

export function TopBar({ mode }: { mode: Mode }) {
  const graph = useApp((s) => s.graph);
  const tree = useApp((s) => s.tree);
  const expanded = useApp((s) => s.expanded);
  const setLevel = useApp((s) => s.setLevel);
  const loadGraph = useApp((s) => s.loadGraph);
  const showLabels = useApp((s) => s.showLabels);
  const showModels = useApp((s) => s.showModels);
  const setShowModels = useApp((s) => s.setShowModels);
  const modelCount = useApp((s) => s.tree.modelLeaves.size);
  const setShowLabels = useApp((s) => s.setShowLabels);
  const fileRef = useRef<HTMLInputElement>(null);
  const [error, setError] = useState<string | null>(null);
  const [importOpen, setImportOpen] = useState(!!linkedRepo || backFromSignIn);
  // The guide opens from its button or a #guide link, and keeps the hash in step so it can be shared.
  const [guideOpen, setGuideOpen] = useState(() => window.location.hash === '#guide');
  const setGuide = (open: boolean) => {
    setGuideOpen(open);
    const url = window.location.pathname + window.location.search + (open ? '#guide' : '');
    window.history.replaceState(window.history.state, '', url);
  };
  useEffect(() => {
    const onHash = () => setGuideOpen(window.location.hash === '#guide');
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  // The zoom buttons, and which one matches the current expansion, if any.
  const levelSpecs = useMemo(() => {
    if (tree.hasFolders) return FOLDER_LEVELS;
    const n = Math.min(LEVELS.length, tree.maxDepth + 1);
    return LEVELS.slice(0, n).map((label, i) => ({ label, level: i === n - 1 ? Infinity : i, through: false }));
  }, [tree]);
  const activeLevel = levelSpecs.findIndex((l) => {
    const want = tree.expandedForLevel(l.level, l.through);
    return want.size === expanded.size && [...want].every((x) => expanded.has(x));
  });
  const explorer = useApp((s) => s.explorer);
  const setExplorer = useApp((s) => s.setExplorer);
  const hasEntries = graph.entrypoints.length > 0;

  const onFile = async (f: File) => {
    try {
      const { graph: g, errors } = validateGraph(JSON.parse(await f.text()));
      if (!g) throw new Error(errors.slice(0, 3).join(' '));
      setError(null);
      loadGraph(g);
    } catch (e) {
      setError(`Could not load ${f.name}: ${(e as Error).message}`);
    }
  };

  // The map in use, with the user's entrypoint changes, so they travel with the file.
  const download = () => {
    const g = useApp.getState().graph;
    const blob = new Blob([JSON.stringify(g, null, 2)], { type: 'application/json' });
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = `${(g.name || 'codeblocks').replace(/[^\w.-]+/g, '-')}.graph.json`;
    a.click();
    URL.revokeObjectURL(a.href);
  };

  return (
    <header className="topbar">
      <div className="brand">
        <Logo />
        <span>codeblocks</span>
      </div>
      <div className="graph-name" title={graph.description}>
        <span className="graph-title">{graph.name}</span>
        {graph.description && <span className="graph-sub">{graph.description}</span>}
      </div>
      <div className="seg" role="group" aria-label="Zoom level">
        {levelSpecs.map((l, i) => (
          <button key={l.label} className={activeLevel === i ? 'active' : ''} onClick={() => setLevel(l.level, l.through)}>
            {l.label}
          </button>
        ))}
      </div>
      {hasEntries && (
        <button
          className={`btn ${explorer ? 'on' : ''}`}
          onClick={() => setExplorer(explorer ? null : 'flows')}
          title="Flows, hotspots and the traffic mix"
        >
          <Icon name="layers" size={15} /> Explore
        </button>
      )}
      <button
        className={`btn icon-btn ${showLabels ? 'on' : ''}`}
        onClick={() => setShowLabels(!showLabels)}
        title={showLabels ? 'Hide link labels' : 'Show link labels'}
        aria-pressed={showLabels}
      >
        <Icon name="tag" />
      </button>
      {modelCount > 0 && (
        <button
          className={`btn icon-btn models-btn ${showModels ? 'on' : ''}`}
          onClick={() => setShowModels(!showModels)}
          title={showModels ? 'Hide data models' : `Show the ${modelCount} data models (no traffic; select one to see what a change affects)`}
          aria-pressed={showModels}
        >
          <Icon name="layers" /> <span className="count">{modelCount}</span>
        </button>
      )}
      <div className="spacer" />
      {error && <div className="load-error" onClick={() => setError(null)}>{error}</div>}
      <button className="btn primary" onClick={() => setImportOpen(true)}>
        <Icon name="github" /> Import from GitHub
      </button>
      <button className="btn" onClick={() => fileRef.current?.click()} title="Open a graph.json file">
        <Icon name="upload" /> Open
      </button>
      <button className="btn icon-btn" onClick={download} title="Download this map as graph.json (with your entrypoint changes)">
        <Icon name="download" />
      </button>
      <button className="btn" onClick={() => setGuide(true)} title="How to use codeblocks">
        <Icon name="book" /> Guide
      </button>
      <AppearanceMenu mode={mode} />
      {guideOpen && <GuidePage onClose={() => setGuide(false)} />}
      {importOpen && <ImportDialog initialRepo={linkedRepo} initialRef={linkedRef} onClose={() => setImportOpen(false)} />}
      <input
        ref={fileRef}
        type="file"
        accept=".json,application/json"
        hidden
        onChange={(e) => {
          const f = e.target.files?.[0];
          if (f) onFile(f);
          e.target.value = '';
        }}
      />
    </header>
  );
}
