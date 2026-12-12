import { useMemo, useRef, useState, type MouseEvent, type ReactNode } from 'react';
import { useApp, type ExplorerTab } from '../state/store';
import { flowIndex, flowLabel, shortName, type Flow } from '../model/flows';
import { COUNT_PERIODS, matchCounts, parseCounts, routeOf, totalRps } from '../model/traffic';
import { ENTRY_KINDS, kindLabel } from '../model/entries';
import type { EntryKind, EntryMetrics } from '../model/types';
import { Slider } from './Controls';
import { fmtMs, fmtPct, fmtRps } from './format';
import { Icon } from './Icons';

const TABS: { id: ExplorerTab; label: string; title: string }[] = [
  { id: 'flows', label: 'Flows', title: 'Every entrypoint and what one request costs it' },
  { id: 'hotspots', label: 'Hotspots', title: 'Where the database load comes from' },
  { id: 'traffic', label: 'Traffic', title: 'How requests are spread over the entrypoints' },
];

const NO_METRICS: EntryMetrics[] = [];

/** The flow index for the graph in use, at the current loop size. */
function useFlows() {
  const tree = useApp((s) => s.tree);
  const n = useApp((s) => s.params.n);
  return useMemo(() => flowIndex(tree, n), [tree, n]);
}

/** Shows one flow (or adds it to the flows shown with Shift/Ctrl). */
function useOpenFlow() {
  const navigate = useApp((s) => s.navigate);
  const focus = useApp((s) => s.focus);
  return (target: string, e?: MouseEvent) => {
    const term = `=${target}`;
    const add = e && (e.shiftKey || e.ctrlKey || e.metaKey);
    const terms = add ? (focus.includes(term) ? focus.filter((t) => t !== term) : [...focus, term]) : [term];
    navigate(terms, 'path', { type: 'node', id: target });
  };
}

export function Explorer() {
  const tab = useApp((s) => s.explorer);
  const setTab = useApp((s) => s.setExplorer);
  const hasEntries = useApp((s) => s.sourceGraph.entrypoints.length > 0 || Object.keys(s.entryEdits).length > 0);
  if (!tab || !hasEntries) return null;
  return (
    <aside className="explorer" aria-label="Explorer">
      <div className="explorer-tabs" role="tablist">
        {TABS.map((t) => (
          <button key={t.id} role="tab" aria-selected={tab === t.id} className={tab === t.id ? 'on' : ''} title={t.title} onClick={() => setTab(t.id)}>
            {t.label}
          </button>
        ))}
        <button className="icon-btn explorer-close" onClick={() => setTab(null)} title="Close the explorer" aria-label="Close the explorer">
          <Icon name="x" size={14} />
        </button>
      </div>
      <div className="explorer-body">
        {tab === 'flows' && <FlowsTab />}
        {tab === 'hotspots' && <HotspotsTab />}
        {tab === 'traffic' && <TrafficTab />}
      </div>
    </aside>
  );
}

// ---------------------------------------------------------------- flows

type SortKey = 'db' | 'slow' | 'errors' | 'name';
const SORTS: { id: SortKey; label: string }[] = [
  { id: 'db', label: 'Database calls' },
  { id: 'slow', label: 'Slowest now' },
  { id: 'errors', label: 'Failing now' },
  { id: 'name', label: 'Name' },
];
const PAGE = 150;

function FlowsTab() {
  const fi = useFlows();
  const metrics = useApp((s) => s.snapshot?.entries ?? NO_METRICS);
  const focus = useApp((s) => s.focus);
  const open = useOpenFlow();
  const [q, setQ] = useState('');
  const [kind, setKind] = useState<EntryKind | null>(null);
  const [sort, setSort] = useState<SortKey>('db');
  const [grouped, setGrouped] = useState(true);
  const [limit, setLimit] = useState(PAGE);
  const [openGroups, setOpenGroups] = useState<Set<string>>(new Set());

  const live = useMemo(() => new Map(metrics.map((m) => [m.target, m])), [metrics]);
  const kinds = useMemo(() => {
    const c = new Map<EntryKind, number>();
    for (const f of fi.flows) c.set(f.kind, (c.get(f.kind) ?? 0) + 1);
    return [...c];
  }, [fi]);

  const rows = useMemo(() => {
    const words = q.trim().toLowerCase().split(/\s+/).filter(Boolean);
    const out = fi.flows.filter((f) => {
      if (kind && f.kind !== kind) return false;
      const hay = `${f.name} ${f.target} ${f.group}`.toLowerCase();
      return words.every((w) => hay.includes(w));
    });
    const lat = (f: Flow) => live.get(f.target)?.latencyMs ?? -1;
    const ok = (f: Flow) => live.get(f.target)?.success ?? 2;
    out.sort((a, b) =>
      sort === 'db' ? b.db - a.db || b.loops - a.loops
      : sort === 'slow' ? lat(b) - lat(a)
      : sort === 'errors' ? ok(a) - ok(b) || lat(b) - lat(a)
      : a.name.localeCompare(b.name),
    );
    return out;
    // Live metrics only matter when sorting by them: don't re-sort a large list every snapshot.
  }, [fi, q, kind, sort, sort === 'slow' || sort === 'errors' ? live : null]); // eslint-disable-line react-hooks/exhaustive-deps

  const groups = useMemo(() => {
    if (!grouped) return null;
    const m = new Map<string, Flow[]>();
    for (const f of rows) {
      let l = m.get(f.group);
      if (!l) m.set(f.group, (l = []));
      l.push(f);
    }
    return [...m];
  }, [rows, grouped]);

  const row = (f: Flow) => {
    const m = live.get(f.target);
    const on = focus.includes(`=${f.target}`);
    return (
      <li key={f.target}>
        <button className={`flow-row ${on ? 'on' : ''} ${f.disabled ? 'off' : ''}`} onClick={(e) => open(f.target, e)} title={`${f.name}\nClick: show only this flow · Shift+click: add it to the map`}>
          <span className="flow-name">{flowLabel(f.name)}</span>
          <span className="flow-facts">
            {f.kind !== 'http' && <span className="tag">{kindLabel(f.kind)}</span>}
            <span className={`tag ${f.db >= 50 ? 'warn' : ''}`} title="Database round trips per request">
              {fmtCount(f.db)} db{f.grows ? ' ↗' : ''}
            </span>
            {f.loops > 0 && <span className="tag bad" title="Database calls inside loops on this path">N+1 ×{f.loops}</span>}
            {f.ext > 0 && <span className="tag" title="Calls to external services and queues per request">{fmtCount(f.ext)} ext</span>}
            {m && <span className="muted small">{fmtMs(m.latencyMs)}{m.success < 0.995 ? ` · ${fmtPct(m.success)} ok` : ''}</span>}
          </span>
        </button>
      </li>
    );
  };

  const toggleGroup = (g: string) => {
    const s = new Set(openGroups);
    if (s.has(g)) s.delete(g);
    else s.add(g);
    setOpenGroups(s);
  };
  // Searching opens every group that has a match.
  const isOpen = (g: string, count: number) => openGroups.has(g) !== (q.trim() !== '' || (groups?.length ?? 0) <= 6 || count === 1);

  return (
    <>
      <input className="explorer-search" value={q} onChange={(e) => { setQ(e.target.value); setLimit(PAGE); }} placeholder={`Search ${fi.flows.length} flows…`} spellCheck={false} aria-label="Search flows" />
      {kinds.length > 1 && (
        <div className="entry-kinds">
          <button className={`chip ${kind === null ? 'on' : ''}`} onClick={() => setKind(null)}>All</button>
          {kinds.map(([k, c]) => (
            <button key={k} className={`chip ${kind === k ? 'on' : ''}`} onClick={() => setKind(kind === k ? null : k)} title={ENTRY_KINDS.find((x) => x.id === k)?.hint}>
              {kindLabel(k)} {c}
            </button>
          ))}
        </div>
      )}
      <div className="explorer-tools">
        <label className="field">
          <span>Sort</span>
          <select value={sort} onChange={(e) => setSort(e.target.value as SortKey)}>
            {SORTS.map((s) => <option key={s.id} value={s.id}>{s.label}</option>)}
          </select>
        </label>
        <label className="check">
          <input type="checkbox" checked={grouped} onChange={(e) => setGrouped(e.target.checked)} /> By controller
        </label>
        <span className="muted small">{rows.length}</span>
      </div>
      {groups ? (
        <ul className="flow-list">
          {groups.map(([g, fs]) => {
            const opened = isOpen(g, fs.length);
            const db = fs.reduce((a, f) => a + f.db, 0);
            return (
              <li key={g} className="flow-group">
                <button className="flow-group-head" onClick={() => toggleGroup(g)} aria-expanded={opened}>
                  <span className="caret">{opened ? '▾' : '▸'}</span>
                  <span className="flow-name">{g}</span>
                  <span className="muted small">{fs.length} · {fmtCount(db)} db</span>
                </button>
                {opened && <ul>{fs.map(row)}</ul>}
              </li>
            );
          })}
        </ul>
      ) : (
        <>
          <ul className="flow-list">{rows.slice(0, limit).map(row)}</ul>
          {rows.length > limit && <button className="btn small-btn" onClick={() => setLimit(limit + PAGE * 2)}>Show more ({rows.length - limit} left)</button>}
        </>
      )}
      <p className="muted small">
        Click a flow to show only its path; Shift+click to add more. Database calls are per request, with loops counted at n = {fi.n} (change n in Simulation). ↗ grows with the input.
      </p>
    </>
  );
}

function fmtCount(v: number): string {
  if (v >= 1e6) return `${(v / 1e6).toFixed(1)}M`;
  if (v >= 1e4) return `${Math.round(v / 1e3)}k`;
  if (v >= 1e3) return `${(v / 1e3).toFixed(1)}k`;
  return v >= 10 || Number.isInteger(v) ? String(Math.round(v)) : v.toFixed(1);
}

// ---------------------------------------------------------------- hotspots

function HotspotsTab() {
  const fi = useFlows();
  const tree = useApp((s) => s.tree);
  const metrics = useApp((s) => s.snapshot?.entries ?? NO_METRICS);
  const navigate = useApp((s) => s.navigate);
  const open = useOpenFlow();
  const [more, setMore] = useState<Record<string, boolean>>({});
  const heavy = useMemo(() => [...fi.flows].sort((a, b) => b.db - a.db).filter((f) => f.db > 0), [fi]);
  const loops = fi.loopSites();
  const shared = useMemo(() => fi.sharedQueries().filter((s) => s.flows > 1), [fi]);
  const slow = [...metrics].filter((m) => m.rps > 0).sort((a, b) => b.latencyMs - a.latencyMs).slice(0, 5);
  const failing = metrics.filter((m) => m.rps > 0 && m.success < 0.99).sort((a, b) => a.success - b.success).slice(0, 5);
  const byTarget = useMemo(() => new Map(fi.flows.map((f) => [f.target, f])), [fi]);

  const showFn = (id: string) => navigate([`=${id}`], 'path', { type: 'node', id });
  const list = <T,>(key: string, items: T[], render: (x: T) => ReactNode, first = 8) => (
    <>
      <ul className="flow-list">{items.slice(0, more[key] ? items.length : first).map(render)}</ul>
      {items.length > first && (
        <button className="btn small-btn" onClick={() => setMore({ ...more, [key]: !more[key] })}>
          {more[key] ? 'Show fewer' : `Show all ${items.length}`}
        </button>
      )}
    </>
  );

  return (
    <>
      <p className="muted small">
        From the code, before any traffic: estimates with loops counted at n = {fi.n}. They point at where to look, not at measured cost.
      </p>
      <h4>Most database calls per request</h4>
      {list('heavy', heavy, (f) => (
        <li key={f.target}>
          <button className="flow-row" onClick={(e) => open(f.target, e)} title={f.name}>
            <span className="flow-name">{flowLabel(f.name)}</span>
            <span className="flow-facts">
              <span className="tag warn">{fmtCount(f.db)} db{f.grows ? ' ↗' : ''}</span>
              {f.loops > 0 && <span className="tag bad">N+1 ×{f.loops}</span>}
              {f.maybe > 0.3 && <span className="tag" title="Much of this goes through calls the scanner matched by name only">{Math.round(f.maybe * 100)}% uncertain</span>}
            </span>
          </button>
        </li>
      ))}
      <h4>Database calls inside loops</h4>
      {loops.length === 0 ? <p className="muted small">None found.</p> : list('loops', loops, (l) => (
        <li key={l.edge}>
          <button className="flow-row" onClick={() => showFn(l.from)} title={tree.byId.get(l.from)?.src}>
            <span className="flow-name">{shortName(tree, l.from)}</span>
            <span className="flow-facts">
              <span className="tag bad">{l.complexity} queries</span>
              <span className="muted small">{l.flows} flow{l.flows === 1 ? '' : 's'}</span>
            </span>
          </button>
        </li>
      ))}
      <h4>Queries the most flows depend on</h4>
      {shared.length === 0 ? <p className="muted small">None shared.</p> : list('shared', shared, (s) => (
        <li key={s.fn}>
          <button className="flow-row" onClick={() => showFn(s.fn)} title={tree.byId.get(s.fn)?.src}>
            <span className="flow-name">{shortName(tree, s.fn)}</span>
            <span className="flow-facts">
              <span className="tag">{s.flows} flows</span>
              {s.queries > 1 && <span className="muted small">{s.queries} queries</span>}
            </span>
          </button>
        </li>
      ))}
      {(slow.length > 0 || failing.length > 0) && <h4>Right now, in the simulation</h4>}
      <ul className="flow-list">
        {failing.map((m) => (
          <li key={'f' + m.target}>
            <button className="flow-row" onClick={(e) => open(m.target, e)}>
              <span className="flow-name">{flowLabel(byTarget.get(m.target)?.name ?? m.name)}</span>
              <span className="flow-facts"><span className="tag bad">{fmtPct(m.success)} ok</span></span>
            </button>
          </li>
        ))}
        {slow.filter((m) => !failing.includes(m)).map((m) => (
          <li key={'s' + m.target}>
            <button className="flow-row" onClick={(e) => open(m.target, e)}>
              <span className="flow-name">{flowLabel(byTarget.get(m.target)?.name ?? m.name)}</span>
              <span className="flow-facts"><span className="tag warn">{fmtMs(m.latencyMs)}</span></span>
            </button>
          </li>
        ))}
      </ul>
    </>
  );
}

// ---------------------------------------------------------------- traffic

const TABLE_PAGE = 40;
/** Kinds that appear in request counts; scheduled jobs and background loops don't. */
const COUNTED: EntryKind[] = ['http', 'rpc', 'realtime', 'ui'];

function TrafficTab() {
  const entries = useApp((s) => s.graph.entrypoints);
  const scanned = useApp((s) => s.sourceGraph.entrypoints);
  const mult = useApp((s) => s.params.rpsMultiplier);
  const setParams = useApp((s) => s.setParams);
  const setEntries = useApp((s) => s.setEntries);
  const resetEntries = useApp((s) => s.resetEntries);
  const edited = useApp((s) => Object.keys(s.entryEdits).length > 0);
  const select = useApp((s) => s.select);
  const [text, setText] = useState('');
  const [period, setPeriod] = useState(3600);
  const [others, setOthers] = useState<'off' | 'keep'>('off');
  const [result, setResult] = useState<string | null>(null);
  const [unmatched, setUnmatched] = useState<string[]>([]);
  const [q, setQ] = useState('');
  const [limit, setLimit] = useState(TABLE_PAGE);
  const fileRef = useRef<HTMLInputElement>(null);

  const total = totalRps(entries);
  const sorted = useMemo(() => {
    const words = q.trim().toLowerCase().split(/\s+/).filter(Boolean);
    return entries
      .filter((e) => words.every((w) => e.name.toLowerCase().includes(w)))
      .sort((a, b) => Number(!!a.disabled) - Number(!!b.disabled) || b.rps - a.rps);
  }, [entries, q]);

  const applyCounts = () => {
    const { lines, skipped } = parseCounts(text);
    if (!lines.length) {
      setResult('No counts found. Use one line per route: "GET /orders 1200", or a CSV with method, route and count.');
      setUnmatched([]);
      return;
    }
    const { counts, unmatched } = matchCounts(entries, lines);
    const patches: Parameters<typeof setEntries>[0] = {};
    for (const ep of entries) {
      const c = counts.get(ep.target);
      if (c !== undefined) patches[ep.target] = { rps: Math.max(c / period, 1e-6), disabled: c > 0 ? undefined : true };
      else if (others === 'off' && COUNTED.includes(ep.kind ?? 'http')) patches[ep.target] = { disabled: true };
    }
    setEntries(patches);
    const sum = [...counts.values()].reduce((a, b) => a + b, 0);
    setResult(
      `${counts.size} entrypoint${counts.size === 1 ? '' : 's'} set from ${lines.length} line${lines.length === 1 ? '' : 's'}: ` +
        `${fmtRps(sum / period)} rps in all.` +
        (others === 'off' ? ' Routes not in the counts are switched off.' : '') +
        (skipped ? ` ${skipped} line${skipped === 1 ? '' : 's'} skipped (headers or no count).` : ''),
    );
    setUnmatched(unmatched.slice(0, 12).map((l) => `${l.method ? l.method + ' ' : ''}${l.key} (${l.count})`).concat(unmatched.length > 12 ? [`…and ${unmatched.length - 12} more`] : []));
  };

  const even = () => {
    const on = entries.filter((e) => !e.disabled && COUNTED.includes(e.kind ?? 'http'));
    if (!on.length) return;
    const avg = totalRps(on) / on.length;
    setEntries(Object.fromEntries(on.map((e) => [e.target, { rps: avg }])));
  };
  const reads = () => {
    // Most traffic is reads: GETs four times as often as writes, same total.
    const on = entries.filter((e) => !e.disabled && COUNTED.includes(e.kind ?? 'http'));
    const w = (e: (typeof on)[number]) => ((routeOf(e).method ?? 'GET') === 'GET' ? 4 : 1);
    const sumW = on.reduce((a, e) => a + w(e), 0);
    const t = totalRps(on);
    if (!sumW) return;
    setEntries(Object.fromEntries(on.map((e) => [e.target, { rps: (t * w(e)) / sumW }])));
  };

  const setRate = (target: string, v: string) => {
    const r = Number(v);
    if (Number.isFinite(r) && r >= 0) setEntries({ [target]: r === 0 ? { disabled: true } : { rps: r, disabled: undefined } });
  };

  return (
    <>
      <h4>Total</h4>
      <Slider
        label={`All traffic: ${fmtRps(total * mult)} rps`}
        value={mult}
        min={0.01}
        max={100}
        log
        format={(v) => `×${v < 1 ? v.toFixed(2) : v.toFixed(1)}`}
        modified={mult !== 1}
        onChange={(v) => setParams({ rpsMultiplier: v })}
      />
      <p className="muted small">Scales every entrypoint at once and keeps the mix. {entries.filter((e) => !e.disabled).length} of {entries.length} entrypoints send traffic; {fmtRps(total)} rps before scaling.</p>

      <h4>Mix</h4>
      <div className="row wrap">
        <button className="btn small-btn" onClick={even} title="Give every route the same share">Same for every route</button>
        <button className="btn small-btn" onClick={reads} title="GETs four times as often as writes, same total">Mostly reads</button>
        {edited && <button className="btn small-btn" onClick={() => { resetEntries(); setResult(null); setUnmatched([]); }}>Back to scanned</button>}
      </div>

      <h4>From real counts</h4>
      <p className="muted small">
        Paste request counts per route from access logs, an APM tool or your gateway, one per line (<span className="mono">GET /orders 1200</span>), as CSV, or as JSON. Concrete paths match their routes: <span className="mono">/orders/42</span> counts for <span className="mono">/orders/{'{id}'}</span>.
      </p>
      <textarea className="counts" value={text} onChange={(e) => setText(e.target.value)} rows={6} spellCheck={false} placeholder={'GET /api/orders 18234\nPOST /api/orders 2310\nGET /api/orders/42 990'} aria-label="Request counts" />
      <div className="row wrap">
        <button className="btn small-btn" onClick={() => fileRef.current?.click()}><Icon name="upload" size={13} /> Open a file</button>
        <input
          ref={fileRef}
          type="file"
          accept=".csv,.tsv,.txt,.json,.log"
          hidden
          onChange={async (e) => {
            const f = e.target.files?.[0];
            if (f) setText(await f.text());
            e.target.value = '';
          }}
        />
      </div>
      <label className="field">
        <span>The counts cover</span>
        <select value={period} onChange={(e) => setPeriod(Number(e.target.value))}>
          {COUNT_PERIODS.map((p) => <option key={p.sec} value={p.sec}>{p.label}</option>)}
        </select>
      </label>
      <label className="field">
        <span>Routes not in the counts</span>
        <select value={others} onChange={(e) => setOthers(e.target.value as 'off' | 'keep')}>
          <option value="off">switch off</option>
          <option value="keep">keep their rate</option>
        </select>
      </label>
      <button className="btn primary small-btn" onClick={applyCounts} disabled={!text.trim()}>Set rates from counts</button>
      {result && <p className="small">{result}</p>}
      {unmatched.length > 0 && (
        <details className="small">
          <summary className="muted">Lines that matched no entrypoint</summary>
          <ul className="mono unmatched">{unmatched.map((u) => <li key={u}>{u}</li>)}</ul>
        </details>
      )}

      <h4>Each entrypoint</h4>
      <input className="explorer-search" value={q} onChange={(e) => { setQ(e.target.value); setLimit(TABLE_PAGE); }} placeholder="Filter…" spellCheck={false} aria-label="Filter entrypoints" />
      <table className="rates">
        <thead>
          <tr><th>Entrypoint</th><th title="Share of all traffic">Share</th><th title="Average requests per second; 0 switches it off">rps</th></tr>
        </thead>
        <tbody>
          {sorted.slice(0, limit).map((e) => {
            const share = total && !e.disabled ? e.rps / total : 0;
            const changed = scanned.find((s) => s.target === e.target)?.rps !== e.rps;
            return (
              <tr key={e.target} className={e.disabled ? 'off' : ''}>
                <td>
                  <button className="link" onClick={() => select({ type: 'node', id: e.target })} title={e.name}>{flowLabel(e.name)}</button>
                </td>
                <td className="share"><span className="bar" style={{ width: `${Math.max(share * 100, share ? 2 : 0)}%` }} /><span>{share ? fmtPct(share) : 'off'}</span></td>
                <td>
                  <input
                    key={`${e.target}:${e.rps}:${e.disabled}`}
                    className={`rate ${changed ? 'modified' : ''}`}
                    defaultValue={e.disabled ? 0 : +e.rps.toPrecision(3)}
                    inputMode="decimal"
                    aria-label={`Requests per second for ${e.name}`}
                    onBlur={(ev) => setRate(e.target, ev.target.value)}
                    onKeyDown={(ev) => ev.key === 'Enter' && (ev.target as HTMLInputElement).blur()}
                  />
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
      {sorted.length > limit && <button className="btn small-btn" onClick={() => setLimit(limit + TABLE_PAGE * 3)}>Show more ({sorted.length - limit} left)</button>}
      <p className="muted small">Rates and on/off are saved in this browser for this map. Select an entrypoint on the map to change how its traffic arrives (steady, waves, bursts).</p>
    </>
  );
}
