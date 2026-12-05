import { useEffect, useState } from 'react';
import { useApp } from '../state/store';
import { applyAppearance, themeMeta, type Effects, type Mode } from './themes';

function useMedia(query: string): boolean {
  const [matches, setMatches] = useState(() => window.matchMedia(query).matches);
  useEffect(() => {
    const mq = window.matchMedia(query);
    const on = () => setMatches(mq.matches);
    mq.addEventListener('change', on);
    return () => mq.removeEventListener('change', on);
  }, [query]);
  return matches;
}

/** Resolves system mode and automatic effects, and applies them to the page. */
export function useAppearance(): { mode: Mode; effects: Effects } {
  const { theme, mode, effects } = useApp((s) => s.appearance);
  const edgeCount = useApp((s) => s.visEdges.length);
  const prefersDark = useMedia('(prefers-color-scheme: dark)');
  const reducedMotion = useMedia('(prefers-reduced-motion: reduce)');

  const resolvedMode: Mode = mode === 'system' ? (prefersDark ? 'dark' : 'light') : mode;
  // Auto: everything on small maps, fewer animations on big ones.
  let resolvedFx: Effects =
    effects === 'auto' ? (edgeCount > 400 ? 'off' : edgeCount > 150 ? 'lite' : 'full') : effects;
  if (reducedMotion && resolvedFx === 'full') resolvedFx = 'lite';

  const fx: Effects = themeMeta(theme).fancy ? resolvedFx : 'off';
  const setFx = useApp((s) => s.setFx);
  useEffect(() => {
    applyAppearance(theme, resolvedMode, resolvedFx);
    setFx(fx);
  }, [theme, resolvedMode, resolvedFx, fx, setFx]);

  return { mode: resolvedMode, effects: fx };
}
