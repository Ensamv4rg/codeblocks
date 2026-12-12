import { useEffect, useMemo, useState } from 'react';
import { Panel } from '@xyflow/react';
import { IMPACT_TERM, useApp } from '../state/store';
import type { FocusScope } from '../model/tree';
import type { GraphNode } from '../model/types';
import { Icon } from './Icons';
import { flowLabel } from '../model/flows';

const KIND_ORDER: Record<string, number> = {
  flow: 0, service: 1, folder: 2, module: 3, class: 4, function: 5, external: 6, datastore: 7, queue: 8, client: 9, model: 10,
};
const MAX_SUGGESTIONS = 10;

/** What the search looks for. "flow" finds entrypoints by their route or name. */
type Find = 'all' | 'flow' | 'function' | 'class' | 'module' | 'folder' | 'service' | 'data' | 'model';
const FINDS: { id: Find; label: string; kinds?: string[] }[] = [
  { id: 'all', label: 'All' },
  { id: 'flow', label: 'Flows', kinds: ['flow'] },
  { id: 'function', label: 'Functions', kinds: ['function'] },
  { id: 'class', label: 'Classes', kinds: ['class'] },
  { id: 'module', label: 'Modules', kinds: ['module', 'folder'] },
  { id: 'service', label: 'Services', kinds: ['service'] },
  { id: 'data', label: 'Databases & APIs', kinds: ['datastore', 'external', 'queue'] },
  { id: 'model', label: 'Data models', kinds: ['model'] },
];

interface Hit {
  /** The node to show: for a flow, its entrypoint's target. */
  n: GraphNode;
  kind: string;
  label: string;
}

const SCOPES: { id: FocusScope; label: string; title: string }[] = [
  { id: 'match', label: 'Only these', title: 'Show only what matches' },
  { id: 'neighbors', label: '+ neighbours', title: 'Also what they call and what calls them directly' },
  { id: 'path', label: 'Data path', title: 'Everything that leads to them and everything they lead to' },
];

/**
 * Filters the map to a path, service, module or name. Typing suggests services,
 * modules, classes and functions; picking one shows its data path and opens it.
 */
export function FocusBar() {
  const focus = useApp((s) => s.focus);
  const scope = useApp((s) => s.focusScope);
  const allowed = useApp((s) => s.allowed);
  const navigate = useApp((s) => s.navigate);
  const goBack = useApp((s) => s.goBack);
  const goForward = useApp((s) => s.goForward);
  const canBack = useApp((s) => s.navBack.length > 0);
  const canForward = useApp((s) => s.navForward.length > 0);
  const entrypoints = useApp((s) => s.graph.entrypoints);
  const [find, setFind] = useState<Find>('all');
  const setFocus = (terms: string[], sc?: FocusScope) => navigate(terms, sc);

  // Alt+Left / Alt+Right: back and forward, like a browser.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!e.altKey || (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight')) return;
      e.preventDefault();
      if (e.key === 'ArrowLeft') goBack();
      else goForward();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [goBack, goForward]);
  const tree = useApp((s) => s.tree);
  const byId = tree.byId;
  const total = useMemo(() => [...tree.byId.keys()].filter((id) => !tree.isGroup(id)).length, [tree]);
  const [draft, setDraft] = useState('');
  const [hi, setHi] = useState(0);
  const [open, setOpen] = useState(false);

  // Names indexed once per graph: searching stays fast on very large projects.
  const index = useMemo(() => {
    const out: (Hit & { name: string; id: string })[] = [];
    for (const n of tree.byId.values()) out.push({ n, kind: n.kind, label: n.name, name: n.name.toLowerCase(), id: n.id.toLowerCase() });
    // Flows: found by route ("orders create", "/orders/{id}") or name.
    for (const ep of entrypoints) {
      const n = tree.byId.get(ep.target);
      if (!n) continue;
      const label = flowLabel(ep.name);
      out.push({ n, kind: 'flow', label, name: label.toLowerCase(), id: ep.name.toLowerCase() });
    }
    return out;
  }, [tree, entrypoints]);
  const suggestions = useMemo(() => {
    const q = draft.trim().toLowerCase();
    if (q.length < 2) return [];
    const kinds = FINDS.find((f) => f.id === find)?.kinds;
    // Every word must appear: "orders create" finds POST /api/orders/Create.
    const words = q.split(/\s+/);
    const scored: { h: Hit; score: number }[] = [];
    for (const x of index) {
      if (kinds && !kinds.includes(x.kind)) continue;
      let score: number;
      if (x.name === q) score = 0;
      else if (x.name.startsWith(q)) score = 1;
      else if (x.name.includes(q)) score = 2;
      else if (x.id.includes(q)) score = 3;
      else if (words.length > 1 && words.every((w) => x.name.includes(w) || x.id.includes(w))) score = 4;
      else continue;
      scored.push({ h: x, score: score * 20 + (KIND_ORDER[x.kind] ?? 19) });
    }
    scored.sort((a, b) => a.score - b.score || a.h.label.length - b.h.label.length);
    return scored.slice(0, MAX_SUGGESTIONS).map((s) => s.h);
  }, [draft, index, find]);

  const where = (n: GraphNode) => {
    const parts: string[] = [];
    let p = n.parent ? byId.get(n.parent) : undefined;
    while (p && parts.length < 3) {
      parts.unshift(p.name);
      p = p.parent ? byId.get(p.parent) : undefined;
    }
    return parts.join(' › ');
  };

  const pick = (h: Hit, add = false) => {
    const n = h.n;
    const term = `=${n.id}`;
    // A new search replaces what's shown; Shift adds to it.
    navigate(add ? (focus.includes(term) ? focus : [...focus, term]) : [term], 'path', { type: 'node', id: n.id });
    // Bring its details into view in the side panel.
    requestAnimationFrame(() => document.querySelector('.selected-section')?.scrollIntoView({ block: 'start', behavior: 'smooth' }));
    setDraft('');
    setOpen(false);
    setHi(0);
  };
  const addText = () => {
    const t = draft.trim();
    if (t && !focus.includes(t)) setFocus([...focus, t]);
    setDraft('');
  };

  const impactModel = useApp((s) => (s.impact ? s.tree.byId.get(s.impact.model)?.name : undefined));
  // Class.method for functions in a class: several classes often share a method name.
  const nameOf = (id: string) => {
    const n = byId.get(id);
    if (!n) return id;
    const p = n.parent ? byId.get(n.parent) : undefined;
    return n.kind === 'function' && p && p.kind !== 'service' ? `${p.name.split('/').pop()}.${n.name}` : n.name;
  };
  const label = (term: string) =>
    term === IMPACT_TERM ? `affected by ${impactModel ?? 'model change'}` : term.startsWith('=') ? nameOf(term.slice(1)) : term;
  const showList = open && suggestions.length > 0;

  return (
    <Panel position="top-left" className="focus-bar">
      <div className={`focus-input ${focus.length ? 'active' : ''}`}>
        <button className="nav-btn" onClick={goBack} disabled={!canBack} title="Back (Alt+←)" aria-label="Back">‹</button>
        <button className="nav-btn" onClick={goForward} disabled={!canForward} title="Forward (Alt+→)" aria-label="Forward">›</button>
        <Icon name="filter" size={15} />
        {focus.map((t) => (
          <span key={t} className="focus-chip" title={t.startsWith('=') ? t.slice(1) : `matches "${t}"`}>
            {label(t)}
            <button onClick={() => setFocus(focus.filter((x) => x !== t))} aria-label={`Remove ${label(t)}`}>
              <Icon name="x" size={11} />
            </button>
          </span>
        ))}
        <input
          value={draft}
          onChange={(e) => {
            setDraft(e.target.value);
            setOpen(true);
            setHi(0);
          }}
          onFocus={() => setOpen(true)}
          onBlur={() => setTimeout(() => setOpen(false), 150)}
          onKeyDown={(e) => {
            if (e.key === 'ArrowDown' && showList) {
              e.preventDefault();
              setHi((hi + 1) % suggestions.length);
            } else if (e.key === 'ArrowUp' && showList) {
              e.preventDefault();
              setHi((hi - 1 + suggestions.length) % suggestions.length);
            } else if (e.key === 'Enter') {
              // Enter picks the highlighted suggestion; Ctrl/Cmd+Enter keeps the text as a filter.
              if (showList && !e.ctrlKey && !e.metaKey) pick(suggestions[hi], e.shiftKey);
              else addText();
            } else if (e.key === 'Backspace' && !draft && focus.length) setFocus(focus.slice(0, -1));
            else if (e.key === 'Escape') {
              setDraft('');
              setOpen(false);
            }
          }}
          placeholder={focus.length ? 'Find something else…' : 'Find a route, function, module or table…'}
          spellCheck={false}
          aria-label="Find and focus"
          aria-expanded={showList}
          aria-autocomplete="list"
        />
      </div>
      {open && draft.trim().length >= 2 && (
        <div className="focus-suggest" role="listbox">
          <div className="find-kinds" onMouseDown={(e) => e.preventDefault()}>
            {FINDS.map((f) => (
              <button key={f.id} className={`chip ${find === f.id ? 'on' : ''}`} onClick={() => { setFind(f.id); setHi(0); }}>
                {f.label}
              </button>
            ))}
          </div>
          {suggestions.length === 0 && <div className="s-hint muted small">Nothing matches{find !== 'all' ? ' in ' + FINDS.find((f) => f.id === find)!.label.toLowerCase() : ''}.</div>}
          <ul>
            {suggestions.map((h, i) => (
              <li key={h.kind + h.n.id + h.label} role="option" aria-selected={i === hi}>
                <button
                  className={i === hi ? 'hi' : ''}
                  onMouseEnter={() => setHi(i)}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={(e) => pick(h, e.shiftKey)}
                >
                  <span className={`kind kind-${h.kind}`}>{h.kind}</span>
                  <span className="s-name">{h.kind === 'flow' ? h.label : nameOf(h.n.id)}</span>
                  <span className="s-where muted">{where(h.n)}</span>
                </button>
              </li>
            ))}
          </ul>
          <div className="s-hint muted small">Enter shows its data path · Shift adds it to the map · Ctrl+Enter filters by the text</div>
        </div>
      )}
      {focus.length > 0 && (
        <div className="focus-meta">
          <div className="seg" role="group" aria-label="What to show">
            {SCOPES.map((s) => (
              <button key={s.id} className={scope === s.id ? 'on' : ''} title={s.title} onClick={() => setFocus(focus, s.id)}>
                {s.label}
              </button>
            ))}
          </div>
          <span className="muted">
            {allowed?.size ?? 0} of {total} shown
          </span>
          <button className="link" onClick={() => setFocus([])}>
            Clear
          </button>
        </div>
      )}
    </Panel>
  );
}
