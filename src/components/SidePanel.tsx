import { useState } from 'react';
import { useApp } from '../state/store';
import { CLIENT_ID } from '../model/graph';
import { serviceTime } from '../sim/engine';
import { Slider, Sparkline, Toggle } from './Controls';
import { fmtMs, fmtPct, fmtRps, nodeStatus, statusColor } from './format';
import { tokens } from '../theme/themes';
import { KIND_LABEL } from './Nodes';
import type { EntryMetrics, NodeOverride, Scenario } from '../model/types';

// Stable fallbacks so store selectors don't return a new object every time.
const NO_OVERRIDE: NodeOverride = {};
const NO_ENTRIES: EntryMetrics[] = [];
const NO_SCENARIOS: Scenario[] = [];
const NO_CHILDREN: string[] = [];

export function SidePanel() {
  const selection = useApp((s) => s.selection);
  return (
    <aside className="panel">
      <SimulationSection />
      <EntrypointsSection />
      <ScenariosSection />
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

function EntrypointsSection() {
  const entries = useApp((s) => s.snapshot?.entries ?? NO_ENTRIES);
  const history = useApp((s) => s.history);
  const [showAll, setShowAll] = useState(false);
  if (!entries.length) return null;
  // Worst first: lowest success, then slowest. Large systems show the top few.
  const order = entries
    .map((e, i) => ({ e, i }))
    .sort((a, b) => a.e.success - b.e.success || b.e.latencyMs - a.e.latencyMs);
  const shown = showAll ? order : order.slice(0, ENTRY_LIMIT);
  return (
    <section>
      <h3>
        Entrypoints {entries.length > ENTRY_LIMIT && <span className="muted small">worst first</span>}
      </h3>
      {shown.map(({ e, i }) => {
        const lat = history.map((h) => h.entries[i]?.latencyMs ?? 0);
        const ok = history.map((h) => h.entries[i]?.success ?? 1);
        const color = e.success < 0.9 ? statusColor('bad') : e.success < 0.995 ? statusColor('warn') : statusColor('ok');
        return (
          <div className="entry" key={e.target}>
            <div className="entry-head">
              <b>{e.name}</b>
              <span className="muted small">{fmtRps(e.rps)} rps</span>
            </div>
            <div className="entry-stats">
              <div>
                <span className="muted small">latency</span>
                <span className="big">{fmtMs(e.latencyMs)}</span>
                <Sparkline values={lat} color={tokens().accent} />
              </div>
              <div>
                <span className="muted small">success</span>
                <span className="big" style={{ color }}>{fmtPct(e.success)}</span>
                <Sparkline values={ok} max={1} color={color} />
              </div>
            </div>
          </div>
        );
      })}
      {entries.length > ENTRY_LIMIT && (
        <button className="btn small-btn" onClick={() => setShowAll(!showAll)}>
          {showAll ? 'Show fewer' : `Show all ${entries.length}`}
        </button>
      )}
    </section>
  );
}

const ENTRY_LIMIT = 6;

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
  if (!node) return null;

  const status = nodeStatus(m);
  const est = !isGroup && id !== CLIENT_ID ? serviceTime(node, params) : null;

  return (
    <section className="selected-section">
      <h3>
        <span className={`kind-tag kind-${node.kind}`}>{KIND_LABEL[node.kind]}</span> {node.name}
      </h3>
      <div className="muted small mono">{node.id}</div>
      {node.src && <div className="muted small mono">{node.src}</div>}
      {node.description && <p className="desc">{node.description}</p>}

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

function EdgeSection({ id }: { id: string }) {
  const vis = useApp((s) => s.visEdges.find((e) => e.id === id));
  const edges = useApp((s) => s.tree.edges);
  const byId = useApp((s) => s.tree.byId);
  const metrics = useApp((s) => s.snapshot?.edges);
  const overrides = useApp((s) => s.edgeOverrides);
  const setOv = useApp((s) => s.setEdgeOverride);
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
            </div>
            {e.note && <p className="desc small">{e.note}</p>}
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
              </div>
            )}
          </div>
        );
      })}
    </section>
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
