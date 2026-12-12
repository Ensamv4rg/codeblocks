import { useMemo, useState } from 'react';
import { IMPACT_TERM, useApp } from '../state/store';
import { CLIENT_ID } from '../model/graph';
import { serviceTime } from '../sim/engine';
import { Slider, Sparkline, Toggle } from './Controls';
import { fmtMs, fmtPct, fmtRps, nodeStatus, statusColor } from './format';
import { tokens } from '../theme/themes';
import { KIND_LABEL } from './Nodes';
import { Icon } from './Icons';
import type { Entrypoint, EntryKind, EntryMetrics, GraphEdge, NodeOverride, Scenario, SimEvent, TrafficPattern } from '../model/types';
import { ENTRY_KINDS, kindLabel, PATTERNS } from '../model/entries';
import { flowIndex, flowLabel } from '../model/flows';

// Stable fallbacks so store selectors don't return a new object every time.
const NO_OVERRIDE: NodeOverride = {};
const NO_ENTRIES: EntryMetrics[] = [];
const NO_SCENARIOS: Scenario[] = [];
const NO_CHILDREN: string[] = [];
const NO_EVENTS: SimEvent[] = [];

export function SidePanel() {
  const selection = useApp((s) => s.selection);
  return (
    <aside className="panel">
      <SimulationSection />
      <EntrypointsSection />
      <EventsSection />
      <ScenariosSection />
      <ImplementationsSection />
      <ImpactSection />
      {selection?.type === 'node' && <NodeSection id={selection.id} />}
      {selection?.type === 'edge' && <EdgeSection id={selection.id} />}
      {!selection && <HelpSection />}
    </aside>
  );
}

function SimulationSection() {
  const params = useApp((s) => s.params);
  const base = useApp((s) => s.baseParams);
  const setParams = useApp((s) => s.setParams);
  const running = useApp((s) => s.running);
  const setRunning = useApp((s) => s.setRunning);
  const resetSim = useApp((s) => s.resetSim);
  const t = useApp((s) => s.snapshot?.t ?? 0);
  return (
    <section>
      <h3>
        Simulation <span className="muted small">t = {t.toFixed(1)}s</span>
      </h3>
      <div className="row">
        <button className="btn primary" onClick={() => setRunning(!running)}>
          {running ? 'Pause' : 'Play'}
        </button>
        <button className="btn" onClick={resetSim} title="Clear queues and start the clock again">
          Restart
        </button>
      </div>
      <Slider
        label="Traffic"
        value={params.rpsMultiplier}
        min={0.1}
        max={20}
        log
        format={(v) => `×${v}`}
        modified={params.rpsMultiplier !== base.rpsMultiplier}
        onChange={(v) => setParams({ rpsMultiplier: v })}
      />
      <Slider
        label={<>Input size <i>n</i></>}
        value={params.n}
        min={1}
        max={100000}
        log
        format={(v) => fmtRps(v)}
        modified={params.n !== base.n}
        onChange={(v) => setParams({ n: v })}
      />
      <Slider
        label="Cost per operation"
        value={params.opNs}
        min={1}
        max={1000}
        log
        format={(v) => `${v} ns`}
        onChange={(v) => setParams({ opNs: v })}
      />
      <details className="outage-settings">
        <summary>Outages and restarts</summary>
        <Slider
          label="Retry after outage"
          value={params.retryAfterOutage}
          min={0}
          max={1}
          step={0.05}
          format={(v) => `${Math.round(v * 100)}%`}
          modified={params.retryAfterOutage !== base.retryAfterOutage}
          onChange={(v) => setParams({ retryAfterOutage: v })}
        />
        <Slider
          label="Warm-up after restart"
          value={params.warmupSec}
          min={0}
          max={60}
          step={1}
          format={(v) => (v === 0 ? 'instant' : `${v} s`)}
          modified={params.warmupSec !== base.warmupSec}
          onChange={(v) => setParams({ warmupSec: v })}
        />
        <Slider
          label="Capacity when cold"
          value={params.coldCapacity}
          min={0.05}
          max={1}
          step={0.05}
          format={(v) => `${Math.round(v * 100)}%`}
          modified={params.coldCapacity !== base.coldCapacity}
          onChange={(v) => setParams({ coldCapacity: v })}
        />
        <Slider
          label="Users retry failures"
          value={params.userRetry}
          min={0}
          max={0.95}
          step={0.05}
          format={(v) => (v === 0 ? 'never' : `${Math.round(v * 100)}%`)}
          modified={params.userRetry !== base.userRetry}
          onChange={(v) => setParams({ userRetry: v })}
        />
        <Slider
          label="Stale pool connections"
          value={params.stalePools}
          min={0}
          max={1}
          step={0.05}
          format={(v) => (v === 0 ? 'validated' : `${Math.round(v * 100)}%`)}
          modified={params.stalePools !== base.stalePools}
          onChange={(v) => setParams({ stalePools: v })}
        />
        <Slider
          label="Breaker cool-down"
          value={params.breakerCooldownSec}
          min={1}
          max={60}
          step={1}
          format={(v) => `${v} s`}
          modified={params.breakerCooldownSec !== base.breakerCooldownSec}
          onChange={(v) => setParams({ breakerCooldownSec: v })}
        />
        <Toggle
          label="Circuit breakers on every link"
          checked={params.breakerAll}
          onChange={(v) => setParams({ breakerAll: v })}
        />
        <p className="muted small">
          Failed requests partly come back when a service restarts, and it starts cold: the thundering herd.
          Users also retry failures a few seconds later, and those retries can fail again.
          Callers' pools keep connections to the old process: each one fails (or hangs until the timeout) the first time it is used,
          so a link can stay damaged after its target is back. Breakers stop the retries, but also stop the traffic that would flush the pool.
        </p>
      </details>
      <Slider
        label="Sim speed"
        value={params.speed}
        min={0.1}
        max={10}
        log
        format={(v) => `×${v}`}
        onChange={(v) => setParams({ speed: v })}
      />
    </section>
  );
}

/** "every 5 min", "daily wave (every 2 min)"... */
function patternLabel(ep: Entrypoint): string {
  const p = ep.periodSec ?? 60;
  const per = p >= 3600 ? `${+(p / 3600).toFixed(1)} h` : p >= 60 ? `${+(p / 60).toFixed(1)} min` : `${p} s`;
  switch (ep.pattern) {
    case 'interval':
      return `every ${per}`;
    case 'wave':
      return `daily wave over ${per}`;
    case 'bursts':
      return `bursts every ${per}`;
    default:
      return '';
  }
}

function EntrypointsSection() {
  const all = useApp((s) => s.graph.entrypoints);
  const metrics = useApp((s) => s.snapshot?.entries ?? NO_ENTRIES);
  const history = useApp((s) => s.history);
  const edited = useApp((s) => Object.keys(s.entryEdits).length > 0);
  const resetEntries = useApp((s) => s.resetEntries);
  const select = useApp((s) => s.select);
  const [showAll, setShowAll] = useState(false);
  const [kind, setKind] = useState<EntryKind | null>(null);
  if (!all.length && !edited) return null;

  const counts = new Map<EntryKind, number>();
  for (const e of all) counts.set(e.kind ?? 'http', (counts.get(e.kind ?? 'http') ?? 0) + 1);
  const index = new Map(metrics.map((m, i) => [m.target, i]));
  // Running ones worst first (lowest success, then slowest), switched-off ones last.
  const rows = all
    .filter((e) => !kind || (e.kind ?? 'http') === kind)
    .map((e) => ({ e, i: index.get(e.target) }))
    .sort((a, b) => {
      const ma = a.i === undefined ? undefined : metrics[a.i];
      const mb = b.i === undefined ? undefined : metrics[b.i];
      if (!ma || !mb) return ma ? -1 : mb ? 1 : 0;
      return ma.success - mb.success || mb.latencyMs - ma.latencyMs;
    });
  const shown = showAll ? rows : rows.slice(0, ENTRY_LIMIT);

  return (
    <section>
      <h3>
        Entrypoints {rows.length > ENTRY_LIMIT && <span className="muted small">worst first</span>}
      </h3>
      {counts.size > 1 && (
        <div className="entry-kinds">
          <button className={`chip ${kind === null ? 'on' : ''}`} onClick={() => setKind(null)}>
            All {all.length}
          </button>
          {[...counts].map(([k, n]) => (
            <button key={k} className={`chip ${kind === k ? 'on' : ''}`} onClick={() => setKind(kind === k ? null : k)} title={ENTRY_KINDS.find((x) => x.id === k)?.hint}>
              {kindLabel(k)} {n}
            </button>
          ))}
        </div>
      )}
      {shown.map(({ e, i }) => {
        const m = i === undefined ? undefined : metrics[i];
        const tags = (
          <div className="tags">
            <span className="tag">{kindLabel(e.kind)}</span>
            {patternLabel(e) && <span className="tag">{patternLabel(e)}</span>}
            {e.disabled && <span className="tag warn">off</span>}
          </div>
        );
        if (!m) {
          return (
            <div className="entry off" key={e.target}>
              <div className="entry-head">
                <button className="link entry-name" onClick={() => select({ type: 'node', id: e.target })}>{e.name}</button>
              </div>
              {tags}
            </div>
          );
        }
        const lat = history.map((h) => h.entries[i!]?.latencyMs ?? 0);
        const ok = history.map((h) => h.entries[i!]?.success ?? 1);
        const color = m.success < 0.9 ? statusColor('bad') : m.success < 0.995 ? statusColor('warn') : statusColor('ok');
        return (
          <div className="entry" key={e.target}>
            <div className="entry-head">
              <button className="link entry-name" onClick={() => select({ type: 'node', id: e.target })} title="Select it to change its traffic">
                {e.name}
              </button>
              <span className="muted small">{e.pattern === 'interval' ? rateText(e.rps) : `${fmtRps(m.rps)} rps`}</span>
            </div>
            {tags}
            <div className="entry-stats">
              <div>
                <span className="muted small">latency</span>
                <span className="big">{fmtMs(m.latencyMs)}</span>
                <Sparkline values={lat} color={tokens().accent} />
              </div>
              <div>
                <span className="muted small">success</span>
                <span className="big" style={{ color }}>{fmtPct(m.success)}</span>
                <Sparkline values={ok} max={1} color={color} />
              </div>
            </div>
          </div>
        );
      })}
      {rows.length > ENTRY_LIMIT && (
        <button className="btn small-btn" onClick={() => setShowAll(!showAll)}>
          {showAll ? 'Show fewer' : `Show all ${rows.length}`}
        </button>
      )}
      <p className="muted small">
        Select any function and press <b>Make this an entrypoint</b> to add one; select an entrypoint to change its traffic.
        {edited && (
          <>
            {' '}
            <button className="link small" onClick={resetEntries}>Reset to scanned</button>
          </>
        )}
      </p>
    </section>
  );
}

/** "12 rps", or for slow rates "1 every 5 min". */
function rateText(v: number): string {
  if (v >= 0.1) return `${fmtRps(v)} rps`;
  const sec = 1 / Math.max(v, 1e-9);
  const every = sec >= 3600 ? `${+(sec / 3600).toFixed(1)} h` : sec >= 60 ? `${+(sec / 60).toFixed(1)} min` : `${Math.round(sec)} s`;
  return `1 every ${every}`;
}

/** A node's traffic as an entrypoint: kind, rate, and how it arrives over time. */
function EntryEditor({ id }: { id: string }) {
  const ep = useApp((s) => s.graph.entrypoints.find((e) => e.target === id));
  const scanned = useApp((s) => s.sourceGraph.entrypoints.some((e) => e.target === id));
  const edit = useApp((s) => s.entryEdits[id]);
  const setEntry = useApp((s) => s.setEntry);
  const addEntry = useApp((s) => s.addEntry);

  if (!ep) {
    return (
      <div className="entry-editor">
        <button className="btn small-btn" onClick={() => addEntry(id)} title="Send traffic straight to this, as if users, a schedule or another system started it">
          <Icon name="play" size={13} /> Make this an entrypoint
        </button>
      </div>
    );
  }
  const set = (patch: Partial<Entrypoint>) => setEntry(id, patch);
  const pattern = ep.pattern ?? 'steady';
  return (
    <div className="entry-editor">
      <h4>Entrypoint</h4>
      {ep.reason && <p className="muted small">Found by the scanner: {ep.reason}.</p>}
      <Toggle label="Sends traffic" checked={!ep.disabled} onChange={(v) => set({ disabled: !v || undefined })} />
      <label className="field">
        <span>Kind</span>
        <select value={ep.kind ?? 'http'} onChange={(e) => set({ kind: e.target.value as EntryKind })}>
          {ENTRY_KINDS.map((k) => (
            <option key={k.id} value={k.id} title={k.hint}>{k.label}</option>
          ))}
        </select>
      </label>
      <Slider
        label="Average rate"
        value={ep.rps}
        min={0.001}
        max={2000}
        log
        format={rateText}
        modified={edit?.rps !== undefined}
        onChange={(v) => set({ rps: v })}
      />
      <label className="field">
        <span>Arrives</span>
        <select value={pattern} onChange={(e) => set({ pattern: e.target.value as TrafficPattern })}>
          {PATTERNS.map((p) => (
            <option key={p.id} value={p.id} title={p.hint}>{p.label}</option>
          ))}
        </select>
      </label>
      <p className="muted small">{PATTERNS.find((p) => p.id === pattern)?.hint}</p>
      {pattern !== 'steady' && (
        <Slider
          label={pattern === 'interval' ? 'Runs every' : pattern === 'wave' ? 'Length of a "day"' : 'A burst every'}
          value={ep.periodSec ?? 60}
          min={2}
          max={86400}
          log
          format={(v) => (v >= 3600 ? `${(v / 3600).toFixed(1)} h` : v >= 60 ? `${(v / 60).toFixed(1)} min` : `${Math.round(v)} s`)}
          modified={edit?.periodSec !== undefined}
          onChange={(v) => set({ periodSec: Math.round(v) })}
        />
      )}
      {(pattern === 'wave' || pattern === 'bursts') && (
        <Slider
          label={pattern === 'wave' ? 'Busiest vs quietest' : 'Burst size'}
          value={ep.peak ?? 3}
          min={1}
          max={50}
          log
          format={(v) => `×${v.toFixed(1)}`}
          modified={edit?.peak !== undefined}
          onChange={(v) => set({ peak: v })}
        />
      )}
      {pattern === 'interval' && (
        <p className="muted small">{fmtRps(ep.rps * (ep.periodSec ?? 60))} requests arrive at once on each run.</p>
      )}
      <div className="row">
        {!scanned && (
          <button className="btn small-btn" onClick={() => setEntry(id, null)}>Remove entrypoint</button>
        )}
        {scanned && edit && (
          <button className="btn small-btn" onClick={() => setEntry(id, null)}>Back to what the scanner found</button>
        )}
      </div>
    </div>
  );
}

const ENTRY_LIMIT = 6;
const FLOWS_SHOWN = 5;
/** More flows than this on the map at once gets unreadable. */
const FLOWS_ON_MAP = 40;

/** The flows (entrypoints) whose requests reach this node, the costliest first. */
function FlowsThrough({ id }: { id: string }) {
  const tree = useApp((s) => s.tree);
  const n = useApp((s) => s.params.n);
  const focus = useApp((s) => s.focus);
  const navigate = useApp((s) => s.navigate);
  const [all, setAll] = useState(false);
  const flows = useMemo(() => {
    const fi = flowIndex(tree, n);
    return fi.flowsThrough(id).map((i) => fi.flows[i]).sort((a, b) => b.db - a.db || a.name.localeCompare(b.name));
  }, [tree, n, id]);
  if (!flows.length) return null;
  const isEntry = flows.length === 1 && flows[0].target === id;
  if (isEntry) return null;
  const shown = all ? flows : flows.slice(0, FLOWS_SHOWN);
  const onMap = flows.slice(0, FLOWS_ON_MAP).map((f) => `=${f.target}`);
  return (
    <div className="flows-through">
      <h4>
        Flows through here <span className="muted small">{flows.length}</span>
      </h4>
      <ul className="flow-list">
        {shown.map((f) => {
          const on = focus.includes(`=${f.target}`);
          return (
            <li key={f.target}>
              <button className={`flow-row ${on ? 'on' : ''}`} onClick={() => navigate([`=${f.target}`], 'path', { type: 'node', id: f.target })} title={`${f.name}\nShow this flow's path`}>
                <span className="flow-name">{flowLabel(f.name)}</span>
                <span className="flow-facts">
                  <span className="tag">{Math.round(f.db)} db</span>
                  {f.loops > 0 && <span className="tag bad">N+1 ×{f.loops}</span>}
                </span>
              </button>
            </li>
          );
        })}
      </ul>
      <div className="row wrap">
        {flows.length > FLOWS_SHOWN && (
          <button className="btn small-btn" onClick={() => setAll(!all)}>{all ? 'Show fewer' : `Show all ${flows.length}`}</button>
        )}
        {flows.length > 1 && (
          <button
            className="btn small-btn"
            onClick={() => navigate(onMap, 'path', { type: 'node', id })}
            title={flows.length > FLOWS_ON_MAP ? `The ${FLOWS_ON_MAP} costliest: more than that is hard to read` : 'Show every flow through here on the map'}
          >
            <Icon name="target" size={13} /> {flows.length > FLOWS_ON_MAP ? `Map the top ${FLOWS_ON_MAP}` : 'Map them all'}
          </button>
        )}
      </div>
    </div>
  );
}

const EVENT_ICON: Record<SimEvent['kind'], string> = {
  down: '●', restored: '↻', herd: '⚡', recovered: '✓', stuck: '⚠',
  stale: '⌁', refreshed: '✓', 'breaker-open': '⊘', 'breaker-closed': '◉',
};

function EventsSection() {
  const events = useApp((s) => s.snapshot?.events ?? NO_EVENTS);
  const select = useApp((s) => s.select);
  const byId = useApp((s) => s.tree.byId);
  if (!events.length) return null;
  return (
    <section>
      <h3>Events</h3>
      <ol className="events">
        {[...events].reverse().slice(0, 12).map((e, i) => (
          <li key={`${e.t}-${i}`} className={`event ev-${e.kind}`}>
            <span className="ev-icon" aria-hidden="true">{EVENT_ICON[e.kind]}</span>
            <span className="ev-body">
              <button className="link ev-text" onClick={() => byId.has(e.node) && select({ type: 'node', id: e.node })}>
                {e.text}
              </button>
              <span className="muted small">t = {e.t.toFixed(1)} s</span>
            </span>
          </li>
        ))}
      </ol>
    </section>
  );
}

function ScenariosSection() {
  const scenarios = useApp((s) => s.graph.scenarios ?? NO_SCENARIOS);
  const active = useApp((s) => s.activeScenario);
  const apply = useApp((s) => s.applyScenario);
  const dirty = useApp(
    (s) =>
      Object.keys(s.nodeOverrides).length + Object.keys(s.edgeOverrides).length > 0 ||
      s.params.rpsMultiplier !== s.baseParams.rpsMultiplier ||
      s.params.n !== s.baseParams.n,
  );
  return (
    <section>
      <h3>Experiments</h3>
      <div className="scenarios">
        {scenarios.map((s) => (
          <button
            key={s.name}
            className={`chip ${active === s.name ? 'active' : ''}`}
            title={s.description}
            onClick={() => apply(s)}
          >
            {s.name}
          </button>
        ))}
      </div>
      {dirty && (
        <button className="btn small-btn" onClick={() => apply(null)}>
          Clear all changes
        </button>
      )}
    </section>
  );
}

function NodeSection({ id }: { id: string }) {
  const node = useApp((s) => s.tree.byId.get(id));
  const isGroup = useApp((s) => s.tree.isGroup(id));
  const expanded = useApp((s) => s.expanded.has(id));
  const m = useApp((s) => s.viewNodes[id]);
  const leaf = useApp((s) => s.snapshot?.nodes[id]);
  const ov = useApp((s) => s.nodeOverrides[id] ?? NO_OVERRIDE);
  const params = useApp((s) => s.params);
  const setOv = useApp((s) => s.setNodeOverride);
  const toggle = useApp((s) => s.toggleExpand);
  const select = useApp((s) => s.select);
  const children = useApp((s) => s.tree.children.get(id) ?? NO_CHILDREN);
  const byId = useApp((s) => s.tree.byId);
  const focus = useApp((s) => s.focus);
  const navigate = useApp((s) => s.navigate);
  if (!node) return null;

  const status = nodeStatus(m);
  const focused = focus.includes('=' + id);
  const est = !isGroup && id !== CLIENT_ID ? serviceTime(node, params) : null;

  return (
    <section className="selected-section">
      <h3>
        <span className={`kind-tag kind-${node.kind}`}>{KIND_LABEL[node.kind]}</span> {node.name}
      </h3>
      <div className="muted small mono">{node.id}</div>
      {node.src && <div className="muted small mono">{node.src}</div>}
      {node.description && <p className="desc">{node.description}</p>}
      <div className="row">
        <button
          className={`btn small-btn ${focused ? 'on' : ''}`}
          onClick={() => navigate(focused ? focus.filter((t) => t !== '=' + id) : [...focus, '=' + id])}
          title="Show only this and what it talks to"
        >
          <Icon name="target" size={14} /> {focused ? 'Unfocus' : 'Focus here'}
        </button>
      </div>
      {id !== CLIENT_ID && node.kind !== 'model' && <FlowsThrough id={id} />}
      {!isGroup && id !== CLIENT_ID && node.kind !== 'model' && <EntryEditor id={id} />}

      {node.cost && (
        <div className="kv">
          <span>Complexity</span>
          <span className={node.cost.complexity.includes('?') ? 'cx cx-unknown' : 'cx'}>{node.cost.complexity}</span>
          {node.cost.unknownReason && (
            <>
              <span>Why unknown</span>
              <span className="small">{node.cost.unknownReason}</span>
            </>
          )}
          {node.cost.io && (
            <>
              <span>Own I/O</span>
              <span>{node.cost.io}</span>
            </>
          )}
        </div>
      )}

      {m && (
        <div className="kv">
          <span>Status</span>
          <span className={`status-pill status-${status}`}>{status}</span>
          <span>Traffic in</span>
          <span>{fmtRps(m.rps)} rps</span>
          {est && (
            <>
              <span>Own work</span>
              <span>{fmtMs(est.ms + (ov.extraMs ?? 0))}</span>
            </>
          )}
          {leaf && leaf.waitMs > 0.05 && (
            <>
              <span>Queue wait</span>
              <span>{fmtMs(leaf.waitMs)}</span>
            </>
          )}
          <span>Latency</span>
          <span>{fmtMs(m.latencyMs)}</span>
          <span>Capacity</span>
          <span>{Number.isFinite(m.capacity) ? `${fmtRps(m.capacity)} rps` : "caller's thread"}</span>
          <span>Utilization</span>
          <span>{m.util == null ? '—' : fmtPct(m.util)}</span>
          {m.backlog > 0.5 && (
            <>
              <span>Backlog</span>
              <span className="err">{fmtRps(m.backlog)} queued</span>
            </>
          )}
          <span>Errors</span>
          <span className={m.err > 0.005 ? 'err' : ''}>{fmtPct(m.err)}</span>
        </div>
      )}

      {id !== CLIENT_ID && (
        <div className="controls">
          <Toggle label={isGroup ? 'Take everything inside down' : 'Take down'} danger checked={!!ov.killed} onChange={(v) => setOv(id, { killed: v || undefined })} />
          {!isGroup && (
            <>
              <Slider
                label="Added latency"
                value={ov.extraMs ?? 0}
                min={0}
                max={3000}
                step={10}
                format={fmtMs}
                modified={!!ov.extraMs}
                onChange={(v) => setOv(id, { extraMs: v || undefined })}
              />
              <Slider
                label="Concurrency"
                value={ov.concurrency ?? node.concurrency ?? 0}
                min={0}
                max={256}
                format={(v) => (v === 0 ? 'unbounded' : String(v))}
                modified={ov.concurrency !== undefined}
                onChange={(v) => setOv(id, { concurrency: v === 0 ? undefined : v })}
              />
            </>
          )}
          {isGroup && (
            <button className="btn" onClick={() => toggle(id)}>
              {expanded ? 'Collapse' : 'Expand'}
            </button>
          )}
        </div>
      )}

      <StepsList id={id} />
      <ModelRefsList id={id} />
      {isGroup && (
        <div className="children">
          <div className="muted small">Inside</div>
          {children.map((c) => (
            <button key={c} className="link" onClick={() => select({ type: 'node', id: c })}>
              {byId.get(c)?.name}
            </button>
          ))}
        </div>
      )}
    </section>
  );
}

const REF_WORD: Record<string, string> = { reads: 'reads', writes: 'writes', creates: 'creates', uses: 'uses', has: 'contains' };

/** For a function: its calls in order, what each one waits on, and how often it runs now. */
function StepsList({ id }: { id: string }) {
  const node = useApp((s) => s.tree.byId.get(id));
  const byId = useApp((s) => s.tree.byId);
  const edges = useApp((s) => s.snapshot?.edges);
  const select = useApp((s) => s.select);
  const edgeIdOf = useMemo(() => {
    const m = new Map<string, string>();
    for (const e of useApp.getState().tree.edges) if (e.from === id) m.set(e.to, e.id);
    return m;
  }, [id]);
  const steps = node?.steps;
  if (!steps?.length) return null;
  const nameOf = (to: string) => byId.get(to)?.name ?? to;
  const groups = new Map<string, number>();
  for (const s of steps) if (s.group) groups.set(s.group, (groups.get(s.group) ?? 0) + 1);
  const groupNo = new Map([...groups.keys()].map((g, i) => [g, i + 1]));
  return (
    <div className="steps">
      <div className="muted small">Steps</div>
      <ol>
        {steps.map((s) => {
          const runP = edges?.[edgeIdOf.get(s.to) ?? '']?.runP;
          return (
            <li key={s.to} className={runP !== undefined && runP < 0.99 ? 'skipped' : ''}>
              <button className="link" onClick={() => select({ type: 'node', id: s.to })}>{nameOf(s.to)}</button>
              <span className="step-tags">
                {s.group && (groups.get(s.group) ?? 0) > 1 && <span className="tag">parallel {groupNo.get(s.group)}</span>}
                {s.conditional && <span className="tag">only sometimes</span>}
                {runP !== undefined && runP < 0.99 && <span className="tag warn">runs {Math.round(runP * 100)}%</span>}
              </span>
              {s.after?.length ? (
                <div className="muted small">needs the result of {s.after.map(nameOf).join(', ')}</div>
              ) : null}
            </li>
          );
        })}
      </ol>
    </div>
  );
}

/** For a function: the data models it touches. */
function ModelRefsList({ id }: { id: string }) {
  const refs = useApp((s) => s.graph.refs);
  const byId = useApp((s) => s.tree.byId);
  const select = useApp((s) => s.select);
  const mine = useMemo(() => (refs ?? []).filter((r) => r.from === id), [refs, id]);
  if (!mine.length || byId.get(id)?.kind === 'model') return null;
  return (
    <div className="model-refs">
      <div className="muted small">Data models</div>
      {mine.map((r) => (
        <div key={r.to + r.kind} className="model-ref">
          <button className="link" onClick={() => select({ type: 'node', id: r.to })}>{byId.get(r.to)?.name}</button>
          <span className="muted small">
            {REF_WORD[r.kind]}
            {r.fields?.length ? ` ${r.fields.join(', ')}` : ''}
          </span>
        </div>
      ))}
    </div>
  );
}

/** What a change to the selected data model affects. */
function ImpactSection() {
  const impact = useApp((s) => s.impact);
  const byId = useApp((s) => s.tree.byId);
  const setImpact = useApp((s) => s.setImpact);
  const simulate = useApp((s) => s.simulateImpact);
  const focus = useApp((s) => s.focus);
  const setFocus = useApp((s) => s.setFocus);
  const focused = focus.includes(IMPACT_TERM);
  const select = useApp((s) => s.select);
  const [showAll, setShowAll] = useState(false);
  if (!impact) return null;
  const model = byId.get(impact.model);
  const fields = model?.fields ?? [];
  const picked = new Set(impact.fields);
  const togglePick = (f: string) =>
    setImpact(impact.model, picked.has(f) ? impact.fields.filter((x) => x !== f) : [...impact.fields, f]);
  const list = (items: { id: string; how: string }[]) =>
    (showAll ? items : items.slice(0, 8)).map((d) => (
      <li key={d.id}>
        <button className="link" onClick={() => select({ type: 'node', id: d.id })}>{byId.get(d.id)?.name ?? d.id}</button>
        <span className="muted small"> {d.how}</span>
      </li>
    ));

  return (
    <section className="impact-section">
      <h3>
        Change impact
        <button className="link small" onClick={() => setImpact(null)}>Clear</button>
      </h3>
      <div className="impact-model">
        <span className="kind-tag kind-model">model</span>
        <button className="link" onClick={() => select({ type: 'node', id: impact.model })}><b>{model?.name}</b></button>
      </div>
      {fields.length > 0 && (
        <>
          <div className="muted small">Pick the fields you're changing (none = the whole model):</div>
          <div className="field-picks">
            {fields.map((f) => (
              <button key={f.name} className={`field-chip ${picked.has(f.name) ? 'picked' : ''}`} onClick={() => togglePick(f.name)} title={f.type}>
                {f.name}
                {f.type && <span className="muted"> {f.type}</span>}
              </button>
            ))}
          </div>
        </>
      )}
      <div className="impact-counts">
        <span className="imp imp-direct"><b>{impact.direct.length}</b> touch it</span>
        <span className="imp imp-possible"><b>{impact.possible.length}</b> may be affected</span>
        <span className="imp imp-upstream"><b>{impact.upstream.length}</b> upstream</span>
      </div>
      {impact.direct.length > 0 && (
        <>
          <div className="muted small">Directly affected</div>
          <ul className="impact-list">{list(impact.direct)}</ul>
        </>
      )}
      {impact.possible.length > 0 && (
        <>
          <div className="muted small">Possibly affected</div>
          <ul className="impact-list">{list(impact.possible)}</ul>
        </>
      )}
      {(impact.direct.length > 8 || impact.possible.length > 8) && (
        <button className="link small" onClick={() => setShowAll(!showAll)}>{showAll ? 'Show fewer' : 'Show all'}</button>
      )}
      {impact.entrypoints.length > 0 && (
        <>
          <div className="muted small">Entrypoints that can reach it</div>
          <div className="tags">{impact.entrypoints.slice(0, 12).map((e) => <span key={e} className="tag">{e}</span>)}</div>
        </>
      )}
      <div className="row">
        <button
          className={`btn small-btn ${focused ? 'on' : ''}`}
          onClick={() => setFocus(focused ? focus.filter((t) => t !== IMPACT_TERM) : [...focus, IMPACT_TERM], false)}
        >
          <Icon name="target" size={14} /> {focused ? 'Show everything' : 'Show only affected'}
        </button>
        {impact.direct.length > 0 && (
          <button className="btn small-btn danger-btn" onClick={simulate} title="Make the directly affected code fail, and watch what breaks">
            Simulate as broken
          </button>
        )}
      </div>
    </section>
  );
}

function EdgeSection({ id }: { id: string }) {
  const vis = useApp((s) => s.visEdges.find((e) => e.id === id));
  const edges = useApp((s) => s.tree.edges);
  const byId = useApp((s) => s.tree.byId);
  const metrics = useApp((s) => s.snapshot?.edges);
  const overrides = useApp((s) => s.edgeOverrides);
  const setOv = useApp((s) => s.setEdgeOverride);
  const params = useApp((s) => s.params);
  if (!vis) return null;
  const leafEdges = vis.leafEdges.map((lid) => edges.find((e) => e.id === lid)!).filter(Boolean);

  return (
    <section className="selected-section">
      <h3>
        {byId.get(vis.source)?.name} → {byId.get(vis.target)?.name}
      </h3>
      <div className="muted small">
        {leafEdges.length} underlying call{leafEdges.length === 1 ? '' : 's'}
      </div>
      {leafEdges.map((e) => {
        if (e.from === CLIENT_ID) {
          return (
            <div key={e.id} className="leaf-edge">
              <div className="mono small">incoming traffic → {byId.get(e.to)?.name}</div>
              <div className="muted small">Change it with the Traffic slider.</div>
            </div>
          );
        }
        const m = metrics?.[e.id];
        const ov = overrides[e.id] ?? {};
        return (
          <div key={e.id} className="leaf-edge">
            <div className="mono small">
              {byId.get(e.from)?.name} → {byId.get(e.to)?.name}
            </div>
            <div className="tags">
              <span className="tag">{e.kind}</span>
              <span className="tag">{e.sync === false ? 'async' : 'sync'}</span>
              {(e.callsPerRequest ?? 1) !== 1 && <span className="tag">×{e.callsPerRequest} per request</span>}
              {e.callsComplexity && <span className="tag warn">{e.callsComplexity} calls per request</span>}
              {e.confidence === 'maybe' && <span className="tag warn">maybe</span>}
              {e.breaker && <span className="tag">circuit breaker</span>}
              {e.alt && (ov.active ?? !!e.altDefault
                ? <span className="tag">alternative · in use</span>
                : <span className="tag warn">alternative · not in use</span>)}
              {m?.breaker && m.breaker !== 'closed' && <span className={`tag ${m.breaker === 'open' ? 'bad' : 'warn'}`}>breaker {m.breaker}</span>}
            </div>
            {e.note && <p className="desc small">{e.note}</p>}
            {e.alt && (
              <AltChooser edge={e} siblings={edges.filter((x) => x.alt === e.alt)} />
            )}
            {m && (
              <div className="kv">
                <span>Throughput</span>
                <span>{fmtRps(m.rps)} rps</span>
                <span>Call latency</span>
                <span>{fmtMs(m.latencyMs)}</span>
                <span>Timed out</span>
                <span className={m.pTimeout > 0.01 ? 'err' : ''}>{fmtPct(m.pTimeout)}</span>
                <span>Attempts / call</span>
                <span>{m.attempts.toFixed(2)}</span>
                <span>Fails after retries</span>
                <span className={m.pFail > 0.005 ? 'err' : ''}>{fmtPct(m.pFail)}</span>
                {m.stale !== undefined && (
                  <>
                    <span>Stale connections</span>
                    <span className="err" title="Share of the caller's pool still connected to the process that restarted">{fmtPct(m.stale)} of the pool</span>
                  </>
                )}
              </div>
            )}
            {e.sync !== false && (
              <div className="controls">
                <Slider
                  label="Timeout"
                  value={ov.timeoutMs ?? e.timeoutMs ?? 0}
                  min={0}
                  max={10000}
                  step={50}
                  format={(v) => (v === 0 ? 'none' : fmtMs(v))}
                  modified={ov.timeoutMs !== undefined}
                  onChange={(v) => setOv(e.id, { timeoutMs: v })}
                />
                <Slider
                  label="Retries"
                  value={ov.retries ?? e.retries ?? 0}
                  min={0}
                  max={5}
                  modified={ov.retries !== undefined}
                  onChange={(v) => setOv(e.id, { retries: v })}
                />
                <Slider
                  label="Added link latency"
                  value={ov.extraMs ?? 0}
                  min={0}
                  max={3000}
                  step={10}
                  format={fmtMs}
                  modified={!!ov.extraMs}
                  onChange={(v) => setOv(e.id, { extraMs: v || undefined })}
                />
                <Toggle
                  label="Fallback if it fails"
                  checked={ov.fallback ?? e.fallback ?? false}
                  onChange={(v) => setOv(e.id, { fallback: v })}
                />
                {e.kind !== 'call' && <Toggle
                  label="Circuit breaker"
                  checked={ov.breaker ?? (!!e.breaker || params.breakerAll)}
                  onChange={(v) => setOv(e.id, { breaker: v })}
                />}
              </div>
            )}
          </div>
        );
      })}
    </section>
  );
}

/** "Development", "!Development" -> "not Development", unset -> "" */
export function whenLabel(when?: string): string {
  if (!when) return '';
  return when.startsWith('!') ? `not ${when.slice(1)}` : when;
}

interface ImplRow {
  cls: string; // the implementing class (or function's owner)
  when?: string;
  isDefault: boolean;
  edges: string[];
}

interface ImplGroup {
  iface: string; // interface, or "" for calls matched by name
  method: string;
  impls: Map<string, ImplRow>;
  callers: Set<string>;
}

/**
 * Every call through an interface with several implementations, grouped by
 * interface: switch an implementation on or off for all calls through it.
 */
function ImplementationsSection() {
  const edges = useApp((s) => s.tree.edges);
  const byId = useApp((s) => s.tree.byId);
  const overrides = useApp((s) => s.edgeOverrides);
  const setMany = useApp((s) => s.setEdgeOverrides);
  const setFocus = useApp((s) => s.setFocus);
  const [query, setQuery] = useState('');

  const groups = useMemo(() => {
    const ownerOf = (id: string) => {
      const n = byId.get(id);
      const p = n?.parent ? byId.get(n.parent) : undefined;
      return p && p.kind === 'class' ? p.name : (id.split('/').pop() ?? id).split('.')[0];
    };
    const out = new Map<string, ImplGroup>();
    for (const e of edges) {
      if (!e.alt) continue;
      const key = e.alt.slice(e.alt.lastIndexOf('#') + 1); // IPaystackService.FetchBanks
      const dot = key.lastIndexOf('.');
      const iface = key.slice(0, dot);
      const method = key.slice(dot + 1);
      const gk = iface || `.${method}`;
      let g = out.get(gk);
      if (!g) {
        g = { iface, method, impls: new Map(), callers: new Set() };
        out.set(gk, g);
      }
      if (!iface) g.method = method;
      g.callers.add(e.from);
      const cls = ownerOf(e.to);
      let row = g.impls.get(cls);
      if (!row) {
        row = { cls, when: e.altWhen, isDefault: false, edges: [] };
        g.impls.set(cls, row);
      }
      row.isDefault = row.isDefault || !!e.altDefault;
      row.edges.push(e.id);
    }
    return [...out.values()].sort((a, b) => (a.iface ? 0 : 1) - (b.iface ? 0 : 1) || (a.iface || a.method).localeCompare(b.iface || b.method));
  }, [edges, byId]);

  if (!groups.length) return null;
  const q = query.trim().toLowerCase();
  const shown = q
    ? groups.filter((g) => `${g.iface} ${g.method} ${[...g.impls.keys()].join(' ')}`.toLowerCase().includes(q))
    : groups;
  const edgeById = new Map(edges.map((e) => [e.id, e]));
  const isOn = (id: string) => overrides[id]?.active ?? !!edgeById.get(id)?.altDefault;
  const switched = groups.some((g) => [...g.impls.values()].some((r) => r.edges.some((id) => overrides[id]?.active !== undefined)));

  return (
    <section>
      <details className="impls">
        <summary>
          <h3>Implementations</h3>
          <span className="muted small">{groups.filter((g) => g.iface).length} interfaces · {groups.filter((g) => !g.iface).length} name matches</span>
        </summary>
        <p className="muted small">
          Calls that reach one of several implementations. One is in use by default (from the DI registrations); switch them to see the
          map as it runs in another environment.
        </p>
        <div className="impl-tools">
          {groups.length > 5 && (
            <input className="impl-filter" value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Filter interfaces or classes…" spellCheck={false} />
          )}
          {switched && (
            <button
              className="link small"
              onClick={() => {
                const changes: Record<string, { active: undefined }> = {};
                for (const g of groups) for (const r of g.impls.values()) for (const id of r.edges) changes[id] = { active: undefined };
                setMany(changes);
              }}
            >
              Back to defaults
            </button>
          )}
        </div>
        {shown.map((g) => (
          <div key={g.iface || `.${g.method}`} className="impl-group">
            <div className="impl-head">
              <span className="mono">{g.iface || `${g.method}()`}</span>
              <span className="muted small">{g.iface ? '' : 'matched by name · '}{g.callers.size} call{g.callers.size === 1 ? '' : 's'}</span>
            </div>
            {[...g.impls.values()].map((r) => {
              const on = r.edges.filter(isOn).length;
              return (
                <Toggle
                  key={r.cls}
                  checked={on > 0}
                  onChange={(v) => setMany(Object.fromEntries(r.edges.map((id) => [id, { active: v }])))}
                  label={
                    <span className="impl-row">
                      <span className="mono">{r.cls}</span>
                      {r.when && <span className="tag">{whenLabel(r.when)}</span>}
                      {r.isDefault && <span className="tag">default</span>}
                      {on > 0 && on < r.edges.length && <span className="tag warn">{on} of {r.edges.length} calls</span>}
                    </span>
                  }
                />
              );
            })}
            <details className="impl-callers">
              <summary className="muted small">Where it's called</summary>
              {[...g.callers].map((c) => (
                <button key={c} className="link small mono" onClick={() => setFocus([`=${c}`])}>
                  {byId.get(c)?.name ?? c}
                </button>
              ))}
            </details>
          </div>
        ))}
      </details>
    </section>
  );
}

/** Calls through an interface: pick which implementations run (one per environment, or several). */
function AltChooser({ edge, siblings }: { edge: GraphEdge & { id: string }; siblings: (GraphEdge & { id: string })[] }) {
  const overrides = useApp((s) => s.edgeOverrides);
  const setOv = useApp((s) => s.setEdgeOverride);
  const byId = useApp((s) => s.tree.byId);
  const on = (x: GraphEdge & { id: string }) => overrides[x.id]?.active ?? !!x.altDefault;
  // Class.method: the implementations usually share the method name.
  const label = (to: string) => {
    const n = byId.get(to);
    const parent = n?.parent ? byId.get(n.parent) : undefined;
    return parent && parent.kind === 'class' ? `${parent.name}.${n!.name}` : (to.split('/').pop() ?? to).replace(/^[^#]*#/, '');
  };
  const only = () => {
    for (const x of siblings) setOv(x.id, { active: x.id === edge.id ? true : false });
  };
  return (
    <div className="alt-chooser">
      <div className="muted small">
        Only one of these implementations runs for this call. The scanner assumed {label(siblings.find((x) => x.altDefault)?.to ?? '')} (from the DI
        registrations and names); switch them to see another environment.
      </div>
      {siblings.map((x) => (
        <Toggle
          key={x.id}
          label={<span className={x.id === edge.id ? 'mono' : 'mono muted'}>{label(x.to)}{x.altWhen ? ` · ${whenLabel(x.altWhen)}` : ''}</span>}
          checked={on(x)}
          onChange={(v) => setOv(x.id, { active: v })}
        />
      ))}
      {siblings.length > 1 && (
        <button className="btn small-btn" onClick={only} disabled={on(edge) && siblings.every((x) => x.id === edge.id || !on(x))}>
          Use only this one
        </button>
      )}
    </div>
  );
}

function HelpSection() {
  return (
    <section className="help">
      <h3>How to read this</h3>
      <ul>
        <li><b>Double-click</b> a service or module to open it; use the level buttons to zoom the whole map.</li>
        <li><b>Dots</b> on a link are requests: more dots = more traffic, slower dots = higher latency.</li>
        <li><span className="dot" style={{ background: 'var(--ok)' }} /> healthy <span className="dot" style={{ background: 'var(--warn)' }} /> saturated, slow or degraded <span className="dot" style={{ background: 'var(--bad)' }} /> failing</li>
        <li>Dashed links are async (queues). Dotted links are calls the scanner couldn't resolve for certain.</li>
        <li><span className="cx cx-unknown">?</span> marks code whose complexity couldn't be proven. It uses an assumed cost.</li>
        <li><b>Click</b> a node or link to change its latency, concurrency, timeout or retries, or take it down.</li>
      </ul>
      <p className="muted small">
        Numbers are estimates from complexity and I/O type, meant for what-if experiments rather than measurement.
      </p>
    </section>
  );
}
