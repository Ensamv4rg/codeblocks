import type { CSSProperties, ReactNode } from 'react';

interface SliderProps {
  label: ReactNode;
  value: number;
  min: number;
  max: number;
  step?: number;
  log?: boolean;
  format?: (v: number) => string;
  onChange: (v: number) => void;
  modified?: boolean;
}

const LOG_STEPS = 1000;

export function Slider({ label, value, min, max, step = 1, log, format, onChange, modified }: SliderProps) {
  const pos = log
    ? (Math.log(Math.max(value, min) / min) / Math.log(max / min)) * LOG_STEPS
    : value;
  const lo = log ? 0 : min;
  const hi = log ? LOG_STEPS : max;
  const pct = hi > lo ? Math.min(100, Math.max(0, ((pos - lo) / (hi - lo)) * 100)) : 0;
  return (
    <label className={`slider ${modified ? 'modified' : ''}`} style={{ '--pct': `${pct}%` } as CSSProperties}>
      <span className="slider-top">
        <span>{label}</span>
        <span className="slider-value">{format ? format(value) : value}</span>
      </span>
      <input
        type="range"
        min={log ? 0 : min}
        max={log ? LOG_STEPS : max}
        step={log ? 1 : step}
        value={pos}
        onChange={(e) => {
          const raw = Number(e.target.value);
          if (!log) return onChange(raw);
          const v = min * Math.pow(max / min, raw / LOG_STEPS);
          onChange(v >= 10 ? Math.round(v) : Math.round(v * 100) / 100);
        }}
      />
    </label>
  );
}

export function Toggle({ label, checked, onChange, danger }: { label: ReactNode; checked: boolean; onChange: (v: boolean) => void; danger?: boolean }) {
  return (
    <label className={`toggle ${danger ? 'danger' : ''} ${checked ? 'on' : ''}`}>
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <span className="toggle-track"><span className="toggle-thumb" /></span>
      <span>{label}</span>
    </label>
  );
}

export function Sparkline({ values, max, color, height = 28 }: { values: number[]; max?: number; color: string; height?: number }) {
  const w = 120;
  if (values.length < 2) return <svg width={w} height={height} className="spark" />;
  const hi = max ?? Math.max(...values, 1e-9);
  const pts = values
    .map((v, i) => `${(i / (values.length - 1)) * w},${height - 2 - (Math.min(v, hi) / hi) * (height - 4)}`)
    .join(' ');
  return (
    <svg width={w} height={height} className="spark">
      <polyline points={pts} fill="none" stroke={color} strokeWidth={1.5} />
    </svg>
  );
}
