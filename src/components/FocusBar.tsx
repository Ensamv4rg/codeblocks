import { useMemo, useState } from 'react';
import { Panel } from '@xyflow/react';
import { IMPACT_TERM, useApp } from '../state/store';
import type { FocusScope } from '../model/tree';
import type { GraphNode } from '../model/types';
import { Icon } from './Icons';

const KIND_ORDER: Record<string, number> = {
  service: 0, module: 1, class: 2, function: 3, external: 4, datastore: 5, queue: 6, client: 7, model: 8,
};
const MAX_SUGGESTIONS = 8;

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
  const setFocus = useApp((s) => s.setFocus);
  const select = useApp((s) => s.select);
  const tree = useApp((s) => s.tree);
  const byId = tree.byId;
  const total = useMemo(() => [...tree.byId.keys()].filter((id) => !tree.isGroup(id)).length, [tree]);
  const [draft, setDraft] = useState('');
  const [hi, setHi] = useState(0);
  const [open, setOpen] = useState(false);

  // Names indexed once per graph: searching stays fast on very large projects.
  const index = useMemo(
    () => [...tree.byId.values()].map((n) => ({ n, name: n.name.toLowerCase(), id: n.id.toLowerCase() })),
    [tree],
  );
  const suggestions = useMemo(() => {
    const q = draft.trim().toLowerCase();
    if (q.length < 2) return [];
    const scored: { n: GraphNode; score: number }[] = [];
    for (const x of index) {
      let score: number;
      if (x.name === q) score = 0;
      else if (x.name.startsWith(q)) score = 1;
      else if (x.name.includes(q)) score = 2;
      else if (x.id.includes(q)) score = 3;
      else continue;
      scored.push({ n: x.n, score: score * 10 + (KIND_ORDER[x.n.kind] ?? 9) });
    }
    scored.sort((a, b) => a.score - b.score || a.n.name.length - b.n.name.length);
    return scored.slice(0, MAX_SUGGESTIONS).map((s) => s.n);
  }, [draft, index]);

  const where = (n: GraphNode) => {
    const parts: string[] = [];
    let p = n.parent ? byId.get(n.parent) : undefined;
    while (p && parts.length < 3) {
      parts.unshift(p.name);
      p = p.parent ? byId.get(p.parent) : undefined;
    }
    return parts.join(' › ');
  };

  const pick = (n: GraphNode) => {
    const term = `=${n.id}`;
    setFocus(focus.includes(term) ? focus : [...focus, term], 'path');
    select({ type: 'node', id: n.id });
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
              if (showList && !e.ctrlKey && !e.metaKey) pick(suggestions[hi]);
              else addText();
            } else if (e.key === 'Backspace' && !draft && focus.length) setFocus(focus.slice(0, -1));
            else if (e.key === 'Escape') {
              setDraft('');
              setOpen(false);
            }
          }}
          placeholder={focus.length ? 'Add another…' : 'Find a service, module or function…'}
          spellCheck={false}
          aria-label="Find and focus"
          aria-expanded={showList}
          aria-autocomplete="list"
        />
      </div>
      {showList && (
        <ul className="focus-suggest" role="listbox">
          {suggestions.map((n, i) => (
            <li key={n.id} role="option" aria-selected={i === hi}>
              <button
                className={i === hi ? 'hi' : ''}
                onMouseEnter={() => setHi(i)}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => pick(n)}
              >
                <span className={`kind kind-${n.kind}`}>{n.kind}</span>
                <span className="s-name">{nameOf(n.id)}</span>
                <span className="s-where muted">{where(n)}</span>
              </button>
            </li>
          ))}
          <li className="s-hint muted small">Enter shows its data path · Ctrl+Enter filters by the text</li>
        </ul>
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
