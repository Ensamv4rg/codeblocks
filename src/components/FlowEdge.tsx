import { memo, useMemo } from 'react';
import { impactOf } from '../model/impact';
import { BaseEdge, EdgeLabelRenderer, getBezierPath, getSmoothStepPath, Position, type EdgeProps } from '@xyflow/react';
import { useApp } from '../state/store';
import { themeMeta } from '../theme/themes';
import { fmtMs, fmtRps } from './format';

type EdgeStatus = 'idle' | 'ok' | 'warn' | 'bad' | 'down';

/**
 * A data link, drawn in layers:
 *   halo      a wide, faint stroke (a cheap glow: no SVG filters)
 *   base      the link itself; colour = health, width = throughput
 *   flow      light running along the link (CSS dash animation), speed = latency
 *   lightning two jagged copies that flicker on failing links
 *   lasso     a golden ring of light on the selected link
 *   particles requests (SVG animateMotion), count = throughput
 * Which layers draw depends on the effects level, so big maps stay fast.
 */
export const FlowEdge = memo(function FlowEdge(props: EdgeProps) {
  const { id, sourceX, sourceY, targetX, targetY, sourcePosition, targetPosition, selected } = props;
  const m = useApp((s) => s.viewEdges[id]);
  const vis = useApp((s) => s.visEdgeById[id]);
  const showLabels = useApp((s) => s.showLabels);
  const theme = useApp((s) => s.appearance.theme);
  const fx = useApp((s) => s.fx);
  const tree = useApp((s) => s.tree);
  const impact = useApp((s) => s.impact);
  const onImpactPath = useMemo(
    () => !!impact && !!impactOf(tree, impact, props.source) && !!impactOf(tree, impact, props.target),
    [impact, tree, props.source, props.target],
  );
  // Fewer particles per link on big maps keeps the animation smooth.
  const maxParticles = useApp((s) => (s.visEdges.length > 300 ? 1 : s.visEdges.length > 120 ? 3 : 8));
  const meta = themeMeta(theme);

  const [path, labelX, labelY] =
    meta.edge === 'smoothstep'
      ? getSmoothStepPath({ sourceX, sourceY, targetX, targetY, sourcePosition, targetPosition, borderRadius: 14, offset: 22 })
      : getBezierPath({ sourceX, sourceY, targetX, targetY, sourcePosition, targetPosition });

  const rps = m?.rps ?? 0;
  const lat = m?.latencyMs ?? 0;
  let status: EdgeStatus = 'idle';
  if (m?.targetDown) status = 'down';
  else if ((m?.pFail ?? 0) > 0.1) status = 'bad';
  else if ((m?.pFail ?? 0) > 0.005 || (m?.pTimeout ?? 0) > 0.01 || lat > 1000) status = 'warn';
  else if (rps > 0) status = 'ok';
  const color = status === 'idle' ? 'var(--link)' : status === 'down' ? 'var(--bad)' : `var(--${status})`;

  const width = 1.2 + Math.min(5, Math.log10(rps + 1) * 1.3);
  // Quantize so animations only restart when the bucket changes.
  const dur = Math.round(Math.min(7, Math.max(0.7, 0.6 + Math.log10(lat + 1) * 1.1)) * 4) / 4;
  const count = rps <= 0.01 ? 0 : Math.min(maxParticles, Math.max(1, Math.round(Math.log10(rps + 1) * 2.2)));
  const inactive = !!m?.inactive;
  const dash = inactive ? '1 6' : vis?.async ? '7 5' : vis?.maybe ? '2 5' : undefined;

  const fancy = fx !== 'off';
  const failing = status === 'bad' || status === 'down';
  const lightning = useMemo(
    () =>
      fx === 'full' && failing && meta.edge === 'bezier'
        ? [0, 1].map((seed) => zigzag(sourceX, sourceY, targetX, targetY, sourcePosition, targetPosition, seed))
        : null,
    [fx, failing, meta.edge, sourceX, sourceY, targetX, targetY, sourcePosition, targetPosition],
  );

  const r = 2.2 + width * 0.35;
  const particle = (i: number) => {
    const motion = <animateMotion dur={`${dur}s`} repeatCount="indefinite" path={path} begin={`${(-i * dur) / count}s`} rotate="auto" />;
    switch (meta.particle) {
      case 'comet':
        return (
          <g key={`${i}-${dur}-${count}`} className="particle-comet">
            <circle r={r * 2.4} fill={color} opacity={0.22} />
            <circle r={r} fill={color} />
            <circle r={r * 0.45} className="comet-core" />
            {motion}
          </g>
        );
      case 'pulse':
        return (
          <g key={`${i}-${dur}-${count}`}>
            <rect x={-r * 2} y={-r * 0.7} width={r * 4} height={r * 1.4} rx={r * 0.7} fill={color} />
            {motion}
          </g>
        );
      case 'tick':
        return (
          <g key={`${i}-${dur}-${count}`}>
            <circle r={r + 0.5} fill="var(--bg)" stroke={color} strokeWidth={1.4} />
            {motion}
          </g>
        );
      default:
        return (
          <circle key={`${i}-${dur}-${count}`} r={r} fill={color} className="particle">
            <animateMotion dur={`${dur}s`} repeatCount="indefinite" path={path} begin={`${(-i * dur) / count}s`} />
          </circle>
        );
    }
  };

  return (
    <>
      {fancy && status !== 'idle' && <path d={path} className={`edge-halo s-${status}`} style={{ strokeWidth: width * 3.5 + 4 }} />}
      {fancy && selected && <path d={path} className="edge-lasso" style={{ strokeWidth: width + 7 }} />}
      <BaseEdge
        id={id}
        path={path}
        className={`${fancy ? `edge-base s-${status}` : ''} ${onImpactPath ? 'edge-impact' : ''} ${inactive ? 'edge-inactive' : ''}`}
        style={{
          stroke: color,
          strokeWidth: selected ? width + 1.5 : width,
          strokeDasharray: dash,
          opacity: inactive ? 0.3 : fancy ? undefined : vis?.maybe ? 0.6 : 0.85,
        }}
        interactionWidth={18}
      />
      {fx === 'full' && rps > 0 && status !== 'down' && !vis?.async && (
        <path d={path} className={`edge-flow s-${status}`} style={{ strokeWidth: Math.max(1.4, width * 0.7), animationDuration: `${dur * 0.8}s` }} />
      )}
      {lightning?.map((d, i) => <path key={i} d={d} className={`lightning l${i}`} />)}
      {Array.from({ length: count }, (_, i) => particle(i))}
      {showLabels && rps > 0 && (
        <EdgeLabelRenderer>
          <div
            className={`edge-label s-${status} ${selected ? 'selected' : ''}`}
            style={{ transform: `translate(-50%, -50%) translate(${labelX}px, ${labelY}px)`, borderColor: fancy ? undefined : color }}
          >
            {fmtRps(rps)} rps · {fmtMs(lat)}
            {(m?.pFail ?? 0) > 0.005 && <span className="err"> · {((m?.pFail ?? 0) * 100).toFixed(0)}% fail</span>}
          </div>
        </EdgeLabelRenderer>
      )}
    </>
  );
});

// ---- lightning: a jagged line following the link's curve ----

// React Flow's bezier control points (curvature 0.25), so the bolt follows the drawn link.
function controlOffset(distance: number) {
  return distance >= 0 ? 0.5 * distance : 0.25 * 25 * Math.sqrt(-distance);
}

function control(pos: Position, x1: number, y1: number, x2: number, y2: number): [number, number] {
  switch (pos) {
    case Position.Left:
      return [x1 - controlOffset(x1 - x2), y1];
    case Position.Right:
      return [x1 + controlOffset(x2 - x1), y1];
    case Position.Top:
      return [x1, y1 - controlOffset(y1 - y2)];
    default:
      return [x1, y1 + controlOffset(y2 - y1)];
  }
}

function zigzag(sx: number, sy: number, tx: number, ty: number, sp: Position, tp: Position, seed: number): string {
  const [c1x, c1y] = control(sp, sx, sy, tx, ty);
  const [c2x, c2y] = control(tp, tx, ty, sx, sy);
  const at = (t: number, a: number, b: number, c: number, d: number) => {
    const u = 1 - t;
    return u * u * u * a + 3 * u * u * t * b + 3 * u * t * t * c + t * t * t * d;
  };
  const length = Math.hypot(tx - sx, ty - sy) + Math.hypot(c1x - sx, c1y - sy) * 0.5;
  const n = Math.max(6, Math.min(40, Math.round(length / 26)));
  let d = '';
  for (let i = 0; i <= n; i++) {
    const t = i / n;
    let x = at(t, sx, c1x, c2x, tx);
    let y = at(t, sy, c1y, c2y, ty);
    if (i > 0 && i < n) {
      // Offset perpendicular to the curve by a deterministic pseudo-random amount.
      const dx = at(Math.min(1, t + 0.01), sx, c1x, c2x, tx) - x;
      const dy = at(Math.min(1, t + 0.01), sy, c1y, c2y, ty) - y;
      const len = Math.hypot(dx, dy) || 1;
      const rnd = Math.sin((i + 1) * 12.9898 + seed * 78.233) * 43758.5453;
      const amp = ((rnd - Math.floor(rnd)) - 0.5) * 14;
      x += (-dy / len) * amp;
      y += (dx / len) * amp;
    }
    d += `${i ? 'L' : 'M'}${x.toFixed(1)} ${y.toFixed(1)}`;
  }
  return d;
}
