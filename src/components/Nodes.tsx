import { memo } from 'react';
import { Handle, Position, type NodeProps } from '@xyflow/react';
import { useApp } from '../state/store';
import { fmtMs, fmtPct, fmtRps, nodeStatus } from './format';
import type { NodeKind } from '../model/types';

export const KIND_LABEL: Record<NodeKind, string> = {
  service: 'service',
  module: 'module',
  class: 'class',
  function: 'fn',
  datastore: 'datastore',
  external: 'external',
  queue: 'queue',
  client: 'traffic',
};

/** A leaf, or a collapsed group. */
export const CardNode = memo(function CardNode({ id, selected }: NodeProps) {
  const node = useApp((s) => s.tree.byId.get(id));
  const m = useApp((s) => s.viewNodes[id]);
  const isGroup = useApp((s) => s.tree.isGroup(id));
  const inside = useApp((s) => s.tree.leavesUnder.get(id)?.length ?? 0);
  const killed = useApp((s) => !!s.nodeOverrides[id]?.killed);
  const toggle = useApp((s) => s.toggleExpand);
  if (!node) return null;

  const status = nodeStatus(m);
  const complexity = node.cost?.complexity;
  const unknown = !!complexity?.includes('?');

  return (
    <div className={`card status-${status} kind-${node.kind} ${selected ? 'selected' : ''} ${isGroup ? 'collapsed-group' : ''}`}>
      <Handle type="target" position={Position.Left} />
      <span className="pins" aria-hidden="true" />
      {selected && <span className="lasso" aria-hidden="true" />}
      <div className="card-head">
        <span className={`orb status-${status}`} aria-hidden="true" />
        <span className={`kind-tag kind-${node.kind}`}>{KIND_LABEL[node.kind]}</span>
        <span className="card-name" title={node.id}>{node.name}</span>
        {isGroup && (
          <button
            className="expand-btn nodrag"
            title="Expand (or double-click)"
            onClick={(e) => {
              e.stopPropagation();
              toggle(id);
            }}
          >
            +
          </button>
        )}
      </div>
      <div className="card-sub">
        {isGroup && <span className="muted">{inside} inside</span>}
        {complexity && (
          <span className={`cx ${unknown ? 'cx-unknown' : ''}`} title={node.cost?.unknownReason ?? 'Estimated complexity'}>
            {complexity}
          </span>
        )}
        {m?.unknown && isGroup && <span className="cx cx-unknown" title="Contains code with unproven complexity">?</span>}
        {killed && <span className="badge-down">DOWN</span>}
        {!killed && m?.down && <span className="badge-down">DOWN</span>}
        {m?.degraded && !m.down && <span className="badge-degraded">degraded</span>}
      </div>
      <div className="metrics">
        <span title="Requests per second">
          <b>{fmtRps(m?.rps ?? 0)}</b> rps
        </span>
        <span title="Latency seen by callers">
          <b>{fmtMs(m?.latencyMs ?? 0)}</b>
        </span>
        <span title="Error rate" className={m && m.err > 0.005 ? 'err' : ''}>
          <b>{fmtPct(m?.err ?? 0)}</b> err
        </span>
      </div>
      <div className="util" title={m?.util == null ? 'Runs on its caller\'s thread' : `Utilization ${fmtPct(m.util)}`}>
        <div
          className="util-fill"
          style={{ width: `${Math.min(100, (m?.util ?? 0) * 100)}%` }}
        />
      </div>
      <Handle type="source" position={Position.Right} />
    </div>
  );
});

/** An expanded group: a box around its children. */
export const GroupBox = memo(function GroupBox({ id, selected }: NodeProps) {
  const node = useApp((s) => s.tree.byId.get(id));
  const toggle = useApp((s) => s.toggleExpand);
  const killed = useApp((s) => !!s.nodeOverrides[id]?.killed);
  if (!node) return null;
  return (
    <div className={`group-box kind-${node.kind} ${selected ? 'selected' : ''} ${killed ? 'killed' : ''}`}>
      <span className="screws" aria-hidden="true" />
      <div className="group-head">
        <button
          className="expand-btn nodrag"
          title="Collapse"
          onClick={(e) => {
            e.stopPropagation();
            toggle(id);
          }}
        >
          −
        </button>
        <span className={`kind-tag kind-${node.kind}`}>{KIND_LABEL[node.kind]}</span>
        <span className="group-name">{node.name}</span>
        {node.language && <span className="muted lang">{node.language}</span>}
        {killed && <span className="badge-down">DOWN</span>}
      </div>
    </div>
  );
});
