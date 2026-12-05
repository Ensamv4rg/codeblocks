import { useEffect, useRef, useState } from 'react';
import { useApp } from '../state/store';
import { PALETTES, THEMES, type EffectsSetting, type ModeSetting, type Mode } from '../theme/themes';
import { Icon, type IconName } from './Icons';

const MODES: { id: ModeSetting; label: string; icon: IconName }[] = [
  { id: 'light', label: 'Light', icon: 'sun' },
  { id: 'dark', label: 'Dark', icon: 'moon' },
  { id: 'system', label: 'System', icon: 'monitor' },
];

const EFFECTS: { id: EffectsSetting; label: string; hint: string }[] = [
  { id: 'auto', label: 'Auto', hint: 'Full effects, scaled down on big maps' },
  { id: 'full', label: 'Full', hint: 'Glow, flowing light, lightning, lasso' },
  { id: 'lite', label: 'Lite', hint: 'Glow only, no animated effects' },
  { id: 'off', label: 'Off', hint: 'Plain links (fastest)' },
];

export function AppearanceMenu({ mode }: { mode: Mode }) {
  const appearance = useApp((s) => s.appearance);
  const setAppearance = useApp((s) => s.setAppearance);
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent | KeyboardEvent) => {
      if (e instanceof KeyboardEvent ? e.key === 'Escape' : !ref.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener('mousedown', close);
    document.addEventListener('keydown', close);
    return () => {
      document.removeEventListener('mousedown', close);
      document.removeEventListener('keydown', close);
    };
  }, [open]);

  return (
    <div className="appearance" ref={ref}>
      <button className={`btn icon-btn ${open ? 'on' : ''}`} onClick={() => setOpen(!open)} title="Appearance" aria-expanded={open}>
        <Icon name="palette" />
      </button>
      {open && (
        <div className="popover" role="dialog" aria-label="Appearance">
          <div className="popover-label">Theme</div>
          <div className="theme-grid">
            {THEMES.map((t) => {
              const p = PALETTES[t.id][mode];
              return (
                <button
                  key={t.id}
                  className={`theme-card ${appearance.theme === t.id ? 'active' : ''}`}
                  onClick={() => setAppearance({ theme: t.id })}
                >
                  <span className="swatch" style={{ background: p.bg, borderColor: p.line }}>
                    <span style={{ background: p.bg2, borderColor: p.lineStrong }} />
                    <i style={{ background: p.ok }} />
                    <i style={{ background: p.accent }} />
                    <i style={{ background: p.accent2 }} />
                  </span>
                  <span className="theme-name">{t.name}</span>
                  <span className="theme-blurb">{t.blurb}</span>
                </button>
              );
            })}
          </div>

          <div className="popover-label">Mode</div>
          <div className="seg full">
            {MODES.map((m) => (
              <button key={m.id} className={appearance.mode === m.id ? 'active' : ''} onClick={() => setAppearance({ mode: m.id })}>
                <Icon name={m.icon} size={14} /> {m.label}
              </button>
            ))}
          </div>

          <div className="popover-label">Effects</div>
          <div className="seg full">
            {EFFECTS.map((f) => (
              <button
                key={f.id}
                title={f.hint}
                className={appearance.effects === f.id ? 'active' : ''}
                onClick={() => setAppearance({ effects: f.id })}
                disabled={appearance.theme === 'legacy'}
              >
                {f.label}
              </button>
            ))}
          </div>
          <div className="popover-hint">
            {appearance.theme === 'legacy'
              ? 'Legacy keeps the original plain look.'
              : EFFECTS.find((f) => f.id === appearance.effects)?.hint}
          </div>
        </div>
      )}
    </div>
  );
}
