import type { ViewNode } from '../model/tree';
import { tokens } from '../theme/themes';

export function fmtRps(v: number): string {
  if (!Number.isFinite(v)) return '∞';
  if (v >= 1e6) return `${(v / 1e6).toFixed(1)}M`;
  if (v >= 1e3) return `${(v / 1e3).toFixed(1)}k`;
  if (v >= 10) return v.toFixed(0);
  if (v > 0) return v.toFixed(1);
  return '0';
}

export function fmtMs(v: number): string {
  if (!Number.isFinite(v)) return '∞';
  if (v >= 60000) return `${(v / 60000).toFixed(1)}m`;
  if (v >= 1000) return `${(v / 1000).toFixed(2)}s`;
  if (v >= 10) return `${v.toFixed(0)}ms`;
  if (v >= 1) return `${v.toFixed(1)}ms`;
  if (v <= 0) return '0ms';
  return `${v.toFixed(2)}ms`;
}

export function fmtPct(v: number): string {
  const p = v * 100;
  if (p >= 10 || p === 0) return `${p.toFixed(0)}%`;
  if (p >= 0.1) return `${p.toFixed(1)}%`;
  return '<0.1%';
}

export type Status = 'idle' | 'ok' | 'warn' | 'bad' | 'down';

export function nodeStatus(m: ViewNode | undefined): Status {
  if (!m) return 'idle';
  if (m.down) return 'down';
  if (m.err > 0.1) return 'bad';
  if (m.err > 0.005 || m.degraded || (m.util ?? 0) > 0.85 || m.backlog > 1) return 'warn';
  if (m.rps <= 0) return 'idle';
  return 'ok';
}

/** The current theme's colour for a status (for SVG/canvas, where CSS variables don't apply). */
export function statusColor(s: Status): string {
  return tokens()[s];
}
