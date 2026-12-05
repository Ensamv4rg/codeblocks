import { useRef, useState } from 'react';
import { useApp } from '../state/store';
import { validateGraph } from '../model/graph';
import sample from '../samples/shop.graph.json';
import { ImportDialog } from './ImportDialog';

const params = new URLSearchParams(location.search);
const linkedRepo = params.get('repo') ?? undefined;
const linkedRef = params.get('ref') ?? undefined;

const LEVELS = ['Services', 'Modules', 'Functions'];

export function TopBar() {
  const graph = useApp((s) => s.graph);
  const tree = useApp((s) => s.tree);
  const expanded = useApp((s) => s.expanded);
  const setLevel = useApp((s) => s.setLevel);
  const loadGraph = useApp((s) => s.loadGraph);
  const showLabels = useApp((s) => s.showLabels);
  const setShowLabels = useApp((s) => s.setShowLabels);
  const fileRef = useRef<HTMLInputElement>(null);
  const [error, setError] = useState<string | null>(null);
  const [importOpen, setImportOpen] = useState(!!linkedRepo);

  // Which level button matches the current expansion, if any.
  const levels = Math.min(LEVELS.length, tree.maxDepth + 1);
  const activeLevel = Array.from({ length: levels }, (_, i) => i).find((l) => {
    const want = tree.expandedForLevel(l === levels - 1 ? Infinity : l);
    return want.size === expanded.size && [...want].every((x) => expanded.has(x));
  });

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

  const download = () => {
    const blob = new Blob([JSON.stringify(sample, null, 2)], { type: 'application/json' });
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = 'example.graph.json';
    a.click();
    URL.revokeObjectURL(a.href);
  };

  return (
    <header className="topbar">
      <div className="brand">
        <span className="logo">▦</span> codeblocks
      </div>
      <div className="graph-name" title={graph.description}>{graph.name}</div>
      <div className="seg" role="group" aria-label="Zoom level">
        {Array.from({ length: levels }, (_, i) => (
          <button
            key={i}
            className={activeLevel === i ? 'active' : ''}
            onClick={() => setLevel(i === levels - 1 ? Infinity : i)}
          >
            {LEVELS[i]}
          </button>
        ))}
      </div>
      <label className="check">
        <input type="checkbox" checked={showLabels} onChange={(e) => setShowLabels(e.target.checked)} /> Link labels
      </label>
      <div className="spacer" />
      {error && <div className="load-error" onClick={() => setError(null)}>{error}</div>}
      <button className="btn primary" onClick={() => setImportOpen(true)}>
        Import from GitHub
      </button>
      <button className="btn" onClick={download} title="Download the example graph.json to see the format">
        Example JSON
      </button>
      <button className="btn" onClick={() => fileRef.current?.click()}>
        Open graph.json
      </button>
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
