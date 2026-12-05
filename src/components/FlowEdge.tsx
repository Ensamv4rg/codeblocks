import { memo } from 'react';
import { BaseEdge, EdgeLabelRenderer, getBezierPath, type EdgeProps } from '@xyflow/react';
import { useApp } from '../state/store';
import { fmtMs, fmtRps } from './format';

/**
 * A data link. Particle count follows throughput, particle speed follows
 * latency, colour follows health. Particles move with SVG animateMotion, so
 * React does no work per frame.
 */
export const FlowEdge = memo(function FlowEdge(props: EdgeProps) {
  const { id, sourceX, sourceY, targetX, targetY, sourcePosition, targetPosition, selected } = props;
  const m = useApp((s) => s.viewEdges[id]);
  const vis = useApp((s) => s.visEdgeById[id]);
  const showLabels = useApp((s) => s.showLabels);
  // Fewer particles per link on big maps keeps the animation smooth.
  const maxParticles = useApp((s) => (s.visEdges.length > 300 ? 1 : s.visEdges.length > 120 ? 3 : 8));

  const [path, labelX, labelY] = getBezierPath({ sourceX, sourceY, targetX, targetY, sourcePosition, targetPosition });

  const rps = m?.rps ?? 0;
  const lat = m?.latencyMs ?? 0;
  let color = 'var(--link)';
  if (m?.targetDown || (m?.pFail ?? 0) > 0.1) color = 'var(--bad)';
  else if ((m?.pFail ?? 0) > 0.005 || (m?.pTimeout ?? 0) > 0.01 || lat > 1000) color = 'var(--warn)';
  else if (rps > 0) color = 'var(--ok)';

  const width = 1.2 + Math.min(5, Math.log10(rps + 1) * 1.3);
  // Quantize so the animation only restarts when the bucket changes.
  const dur = Math.round(Math.min(7, Math.max(0.7, 0.6 + Math.log10(lat + 1) * 1.1)) * 4) / 4;
  const count = rps <= 0.01 ? 0 : Math.min(maxParticles, Math.max(1, Math.round(Math.log10(rps + 1) * 2.2)));

  const dash = vis?.async ? '7 5' : vis?.maybe ? '2 5' : undefined;

  return (
    <>
      <BaseEdge
        id={id}
        path={path}
        style={{
          stroke: color,
          strokeWidth: selected ? width + 1.5 : width,
          strokeDasharray: dash,
          opacity: vis?.maybe ? 0.6 : 0.85,
        }}
        interactionWidth={18}
      />
      {Array.from({ length: count }, (_, i) => (
        <circle key={`${i}-${dur}-${count}`} r={2.2 + width * 0.35} fill={color} className="particle">
          <animateMotion dur={`${dur}s`} repeatCount="indefinite" path={path} begin={`${(-i * dur) / count}s`} />
        </circle>
      ))}
      {showLabels && rps > 0 && (
        <EdgeLabelRenderer>
          <div
            className={`edge-label ${selected ? 'selected' : ''}`}
            style={{ transform: `translate(-50%, -50%) translate(${labelX}px, ${labelY}px)`, borderColor: color }}
          >
            {fmtRps(rps)} rps · {fmtMs(lat)}
            {(m?.pFail ?? 0) > 0.005 && <span className="err"> · {((m?.pFail ?? 0) * 100).toFixed(0)}% fail</span>}
          </div>
        </EdgeLabelRenderer>
      )}
    </>
  );
});
