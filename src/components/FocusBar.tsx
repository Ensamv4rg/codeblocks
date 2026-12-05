import { useMemo, useState } from 'react';
import { Panel } from '@xyflow/react';
import { IMPACT_TERM, useApp } from '../state/store';
import { Icon } from './Icons';

/** Filters the map to a path, service, module or name, to investigate one area. */
export function FocusBar() {
  const focus = useApp((s) => s.focus);
  const neighbors = useApp((s) => s.focusNeighbors);
  const allowed = useApp((s) => s.allowed);
  const setFocus = useApp((s) => s.setFocus);
  const byId = useApp((s) => s.tree.byId);
  const tree = useApp((s) => s.tree);
  const total = useMemo(() => [...tree.byId.keys()].filter((id) => !tree.isGroup(id)).length, [tree]);
  const [draft, setDraft] = useState('');

  const add = () => {
    const t = draft.trim();
    if (t && !focus.includes(t)) setFocus([...focus, t]);
    setDraft('');
  };
  const impactModel = useApp((s) => (s.impact ? s.tree.byId.get(s.impact.model)?.name : undefined));
  const label = (term: string) =>
    term === IMPACT_TERM
      ? `affected by ${impactModel ?? 'model change'}`
      : term.startsWith('=')
        ? byId.get(term.slice(1))?.name ?? term.slice(1)
        : term;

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
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') add();
            if (e.key === 'Backspace' && !draft && focus.length) setFocus(focus.slice(0, -1));
            if (e.key === 'Escape') setDraft('');
          }}
          placeholder={focus.length ? 'Add another…' : 'Focus on a path, service or module…'}
          spellCheck={false}
          aria-label="Focus filter"
        />
      </div>
      {focus.length > 0 && (
        <div className="focus-meta">
          <label className="focus-toggle">
            <input type="checkbox" checked={neighbors} onChange={(e) => setFocus(focus, e.target.checked)} />
            with direct neighbours
          </label>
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
