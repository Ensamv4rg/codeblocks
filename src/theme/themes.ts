// Visual themes. Each theme has a dark and a light palette; tokens become CSS
// variables on <html>, and the decoration lives in themes.css under
// [data-theme=...]. "legacy" is the original look.

export type ThemeId = 'aurora' | 'blueprint' | 'circuit' | 'tva' | 'forest' | 'legacy';
export type ModeSetting = 'dark' | 'light' | 'system';
export type Mode = 'dark' | 'light';
export type EffectsSetting = 'auto' | 'full' | 'lite' | 'off';
export type Effects = 'full' | 'lite' | 'off';

export interface Tokens {
  bg: string;
  bg2: string;
  bg3: string;
  line: string;
  lineStrong: string;
  text: string;
  text2: string;
  muted: string;
  accent: string;
  accent2: string;
  ok: string;
  warn: string;
  bad: string;
  down: string;
  idle: string;
  link: string;
  halo: string;
  track: string;
  utilTrack: string;
  toggleThumb: string;
  primaryBg: string;
  primaryBorder: string;
  primaryText: string;
  labelBg: string;
  glass: string;
  shadow: string;
  grid: string;
  gridMajor: string;
  mask: string;
  backdrop: string;
  stripe: string;
  groupTint: string;
  groupTint2: string;
  killedTint: string;
  boxMini: string;
  service: string;
  module: string;
  function: string;
  datastore: string;
  external: string;
  queue: string;
  client: string;
}

export interface ThemeMeta {
  id: ThemeId;
  name: string;
  blurb: string;
  /** Link geometry. */
  edge: 'bezier' | 'smoothstep';
  /** Canvas backdrop. */
  background: 'dots' | 'grid' | 'cross';
  /** Particle look. */
  particle: 'dot' | 'comet' | 'pulse' | 'tick' | 'firefly';
  /** Links drawn as branches: bark, twigs, and leaves coloured by health. */
  branches?: boolean;
  /** Whether the theme draws glows, flowing light, lightning and the lasso. */
  fancy: boolean;
}

export const THEMES: ThemeMeta[] = [
  { id: 'aurora', name: 'Aurora', blurb: 'Glass, glow and flowing light', edge: 'bezier', background: 'dots', particle: 'comet', fancy: true },
  { id: 'blueprint', name: 'Blueprint', blurb: 'An engineering drawing', edge: 'bezier', background: 'grid', particle: 'tick', fancy: true },
  { id: 'circuit', name: 'Circuit', blurb: 'Chips, traces and electrons', edge: 'smoothstep', background: 'cross', particle: 'pulse', fancy: true },
  { id: 'tva', name: 'TVA', blurb: 'Sacred timelines, amber CRTs', edge: 'bezier', background: 'grid', particle: 'comet', fancy: true },
  { id: 'forest', name: 'Forest', blurb: 'Bark, branches and fireflies', edge: 'bezier', background: 'dots', particle: 'firefly', fancy: true, branches: true },
  { id: 'legacy', name: 'Legacy', blurb: 'The original look', edge: 'bezier', background: 'dots', particle: 'dot', fancy: false },
];

const kindsDark = {
  service: '#8b9dff', module: '#c08bff', function: '#5ce1e6', datastore: '#ffb86b',
  external: '#ff8fc7', queue: '#f5e36b', client: '#a7b3cc',
};
const kindsLight = {
  service: '#4255d4', module: '#8a3fd1', function: '#0b8f96', datastore: '#c46a0a',
  external: '#c4357b', queue: '#9a8200', client: '#58627a',
};

export const PALETTES: Record<ThemeId, Record<Mode, Tokens>> = {
  forest: {
    dark: {
      bg: '#0d140e', bg2: '#141e15', bg3: '#1b281c', line: 'rgba(160, 200, 130, 0.14)', lineStrong: 'rgba(160, 200, 130, 0.3)',
      text: '#e6eed8', text2: '#c6d4b2', muted: '#8fa27c', accent: '#8fd16a', accent2: '#e9b949',
      ok: '#8fd16a', warn: '#e9b949', bad: '#e2624b', down: '#6e5a48', idle: '#4d5a43', link: '#5a4632',
      halo: '#d9f27a', track: 'rgba(160, 200, 130, 0.16)', utilTrack: 'rgba(160, 200, 130, 0.1)', toggleThumb: '#e6eed8',
      primaryBg: 'linear-gradient(135deg, #5c9c45, #3b6e2e)', primaryBorder: 'rgba(143, 209, 106, 0.45)', primaryText: '#f3f8ea',
      labelBg: 'rgba(20, 30, 21, 0.9)', glass: 'rgba(20, 30, 21, 0.93)', shadow: 'rgba(0, 0, 0, 0.6)',
      grid: 'rgba(160, 200, 130, 0.09)', gridMajor: 'rgba(160, 200, 130, 0.14)', mask: 'rgba(13, 20, 14, 0.75)',
      backdrop: 'rgba(5, 9, 5, 0.6)', stripe: 'rgba(226, 98, 75, 0.09)',
      groupTint: 'rgba(143, 209, 106, 0.035)', groupTint2: 'rgba(233, 185, 73, 0.025)',
      killedTint: 'rgba(226, 98, 75, 0.08)', boxMini: 'rgba(143, 209, 106, 0.14)',
      service: '#9bd66f', module: '#5fb38a', function: '#c9e27a', datastore: '#e0a85a',
      external: '#e88a9a', queue: '#c9a77c', client: '#b8a78a',
    },
    light: {
      bg: '#eef2e3', bg2: '#fbfcf5', bg3: '#e3ead2', line: 'rgba(52, 80, 36, 0.16)', lineStrong: 'rgba(52, 80, 36, 0.34)',
      text: '#1f2b1a', text2: '#384a2e', muted: '#617356', accent: '#3f7d3a', accent2: '#b07a1f',
      ok: '#3f8f2f', warn: '#b7791f', bad: '#b8432f', down: '#a08672', idle: '#a8b59a', link: '#8b6b4a',
      halo: '#7fae1f', track: 'rgba(52, 80, 36, 0.16)', utilTrack: 'rgba(52, 80, 36, 0.09)', toggleThumb: '#fbfcf5',
      primaryBg: 'linear-gradient(135deg, #4f8f3f, #346b2b)', primaryBorder: 'transparent', primaryText: '#fbfcf5',
      labelBg: 'rgba(251, 252, 245, 0.94)', glass: 'rgba(251, 252, 245, 0.95)', shadow: 'rgba(40, 55, 25, 0.16)',
      grid: 'rgba(52, 80, 36, 0.12)', gridMajor: 'rgba(52, 80, 36, 0.18)', mask: 'rgba(238, 242, 227, 0.75)',
      backdrop: 'rgba(30, 45, 20, 0.3)', stripe: 'rgba(184, 67, 47, 0.07)',
      groupTint: 'rgba(63, 125, 58, 0.035)', groupTint2: 'rgba(176, 122, 31, 0.03)',
      killedTint: 'rgba(184, 67, 47, 0.06)', boxMini: 'rgba(63, 125, 58, 0.14)',
      service: '#3f7d3a', module: '#2f7a5e', function: '#6b8a14', datastore: '#a8661a',
      external: '#b0465a', queue: '#8a6b3c', client: '#7a6a52',
    },
  },
  tva: {
    dark: {
      bg: '#120c07', bg2: '#1d140c', bg3: '#271b10', line: 'rgba(242, 170, 76, 0.16)', lineStrong: 'rgba(242, 170, 76, 0.36)',
      text: '#f6e3c4', text2: '#e2c79c', muted: '#b08d5f', accent: '#ff8a1f', accent2: '#ffc34d',
      ok: '#a6d45f', warn: '#ffb000', bad: '#ff4f3a', down: '#7a3b2b', idle: '#6b5236', link: '#6a4a29',
      halo: '#ffd27a', track: 'rgba(242, 170, 76, 0.18)', utilTrack: 'rgba(242, 170, 76, 0.12)', toggleThumb: '#f6e3c4',
      primaryBg: 'linear-gradient(135deg, #ff8a1f, #c4581a)', primaryBorder: 'transparent', primaryText: '#1a0f06',
      labelBg: 'rgba(29, 20, 12, 0.92)', glass: 'rgba(29, 20, 12, 0.94)', shadow: 'rgba(0, 0, 0, 0.6)',
      grid: 'rgba(242, 170, 76, 0.05)', gridMajor: 'rgba(242, 170, 76, 0.11)', mask: 'rgba(18, 12, 7, 0.75)',
      backdrop: 'rgba(10, 6, 3, 0.6)', stripe: 'rgba(255, 79, 58, 0.1)',
      groupTint: 'rgba(255, 138, 31, 0.04)', groupTint2: 'rgba(255, 195, 77, 0.03)',
      killedTint: 'rgba(255, 79, 58, 0.08)', boxMini: 'rgba(255, 138, 31, 0.14)',
      service: '#ffb347', module: '#e2a76f', function: '#ffd27a', datastore: '#a6d45f',
      external: '#ff7b5c', queue: '#f2d06b', client: '#c9a77c',
    },
    light: {
      bg: '#efe2c6', bg2: '#f8efdc', bg3: '#e8d7b4', line: 'rgba(92, 52, 18, 0.2)', lineStrong: 'rgba(92, 52, 18, 0.42)',
      text: '#3a2412', text2: '#5a3a1e', muted: '#80603e', accent: '#d9631a', accent2: '#b8860b',
      ok: '#5f8a2a', warn: '#b8740a', bad: '#c4321e', down: '#a6756a', idle: '#b09a7a', link: '#c4a57c',
      halo: '#e08a00', track: 'rgba(92, 52, 18, 0.16)', utilTrack: 'rgba(92, 52, 18, 0.1)', toggleThumb: '#fff8ea',
      primaryBg: 'linear-gradient(135deg, #e0701f, #b8501a)', primaryBorder: 'transparent', primaryText: '#fff8ea',
      labelBg: 'rgba(248, 239, 220, 0.95)', glass: 'rgba(248, 239, 220, 0.96)', shadow: 'rgba(60, 35, 10, 0.18)',
      grid: 'rgba(92, 52, 18, 0.07)', gridMajor: 'rgba(92, 52, 18, 0.14)', mask: 'rgba(239, 226, 198, 0.75)',
      backdrop: 'rgba(40, 24, 8, 0.3)', stripe: 'rgba(196, 50, 30, 0.08)',
      groupTint: 'rgba(217, 99, 26, 0.04)', groupTint2: 'rgba(184, 134, 11, 0.04)',
      killedTint: 'rgba(196, 50, 30, 0.07)', boxMini: 'rgba(217, 99, 26, 0.14)',
      service: '#b8501a', module: '#8a5a2b', function: '#9a6b00', datastore: '#5f8a2a',
      external: '#c4321e', queue: '#8a7300', client: '#80603e',
    },
  },
  legacy: {
    dark: {
      bg: '#0b0e14', bg2: '#11151e', bg3: '#171c27', line: '#242b3a', lineStrong: '#39425a',
      text: '#e3e8f2', text2: '#c3cad8', muted: '#8b95a8', accent: '#7aa7ff', accent2: '#7aa7ff',
      ok: '#3ccf91', warn: '#f2b23a', bad: '#ff5d5d', down: '#8a3b46', idle: '#5b6578', link: '#4a5568',
      halo: '#7aa7ff', track: '#2a3142', utilTrack: '#1f2533', toggleThumb: '#cfd6e4',
      primaryBg: '#23345a', primaryBorder: '#2e4577', primaryText: '#e3e8f2',
      labelBg: 'rgba(11, 14, 20, 0.88)', glass: '#11151e', shadow: 'rgba(0, 0, 0, 0.5)',
      grid: '#2a3242', gridMajor: '#2a3242', mask: 'rgba(10, 13, 20, 0.7)', backdrop: 'rgba(5, 7, 12, 0.6)',
      stripe: '#1a1218', groupTint: 'rgba(122, 167, 255, 0.035)', groupTint2: 'rgba(180, 140, 255, 0.04)',
      killedTint: 'rgba(255, 93, 93, 0.07)', boxMini: 'rgba(120, 140, 180, 0.12)',
      service: '#7aa7ff', module: '#b48cff', function: '#5fd4d4', datastore: '#f2a65a',
      external: '#ff8fb1', queue: '#e6d36a', client: '#9aa5b8',
    },
    light: {
      bg: '#f4f6fa', bg2: '#ffffff', bg3: '#eef1f6', line: '#d8dee8', lineStrong: '#b9c2d2',
      text: '#1b2230', text2: '#3b4558', muted: '#5f697b', accent: '#3b6fe0', accent2: '#3b6fe0',
      ok: '#1d9c6a', warn: '#c98a12', bad: '#d93f3f', down: '#b06a75', idle: '#9aa3b2', link: '#aab3c3',
      halo: '#3b6fe0', track: '#d3d9e4', utilTrack: '#e4e8ef', toggleThumb: '#ffffff',
      primaryBg: '#dfe8fb', primaryBorder: '#a9c0f0', primaryText: '#1b2230',
      labelBg: 'rgba(255, 255, 255, 0.92)', glass: '#ffffff', shadow: 'rgba(20, 30, 50, 0.15)',
      grid: '#cfd6e2', gridMajor: '#cfd6e2', mask: 'rgba(240, 243, 248, 0.7)', backdrop: 'rgba(30, 40, 60, 0.35)',
      stripe: '#f6e4e6', groupTint: 'rgba(59, 111, 224, 0.04)', groupTint2: 'rgba(138, 63, 209, 0.04)',
      killedTint: 'rgba(217, 63, 63, 0.07)', boxMini: 'rgba(60, 80, 120, 0.1)',
      ...kindsLight,
    },
  },
  aurora: {
    dark: {
      bg: '#06080f', bg2: '#0d1220', bg3: '#151c30', line: 'rgba(148, 163, 209, 0.14)', lineStrong: 'rgba(148, 163, 209, 0.3)',
      text: '#e8ecf6', text2: '#c4cbe0', muted: '#8e98b3', accent: '#8b7bff', accent2: '#3fd6ff',
      ok: '#34e3a4', warn: '#ffbf47', bad: '#ff5c7a', down: '#8d4a5e', idle: '#4c5672', link: '#2b3456',
      halo: '#ffd66b', track: 'rgba(148, 163, 209, 0.18)', utilTrack: 'rgba(148, 163, 209, 0.12)', toggleThumb: '#ffffff',
      primaryBg: 'linear-gradient(135deg, #6d5dfc, #2fb8ff)', primaryBorder: 'transparent', primaryText: '#ffffff',
      labelBg: 'rgba(13, 18, 32, 0.78)', glass: 'rgba(13, 18, 32, 0.72)', shadow: 'rgba(0, 0, 0, 0.55)',
      grid: 'rgba(148, 163, 209, 0.16)', gridMajor: 'rgba(148, 163, 209, 0.16)', mask: 'rgba(6, 8, 15, 0.72)',
      backdrop: 'rgba(3, 5, 10, 0.55)', stripe: 'rgba(255, 92, 122, 0.08)',
      groupTint: 'rgba(139, 123, 255, 0.045)', groupTint2: 'rgba(63, 214, 255, 0.035)',
      killedTint: 'rgba(255, 92, 122, 0.08)', boxMini: 'rgba(139, 123, 255, 0.14)',
      ...kindsDark,
    },
    light: {
      bg: '#f3f5fb', bg2: '#ffffff', bg3: '#eef1f9', line: 'rgba(40, 52, 90, 0.11)', lineStrong: 'rgba(40, 52, 90, 0.24)',
      text: '#141a2b', text2: '#36405a', muted: '#5b6480', accent: '#6a5cff', accent2: '#0aa8d9',
      ok: '#10a874', warn: '#d48a00', bad: '#e2445f', down: '#b57a88', idle: '#a2aac0', link: '#c9cfe2',
      halo: '#e0a400', track: 'rgba(40, 52, 90, 0.14)', utilTrack: 'rgba(40, 52, 90, 0.08)', toggleThumb: '#ffffff',
      primaryBg: 'linear-gradient(135deg, #6a5cff, #0aa8d9)', primaryBorder: 'transparent', primaryText: '#ffffff',
      labelBg: 'rgba(255, 255, 255, 0.85)', glass: 'rgba(255, 255, 255, 0.78)', shadow: 'rgba(40, 52, 90, 0.16)',
      grid: 'rgba(40, 52, 90, 0.16)', gridMajor: 'rgba(40, 52, 90, 0.16)', mask: 'rgba(243, 245, 251, 0.72)',
      backdrop: 'rgba(30, 36, 60, 0.3)', stripe: 'rgba(226, 68, 95, 0.07)',
      groupTint: 'rgba(106, 92, 255, 0.045)', groupTint2: 'rgba(10, 168, 217, 0.04)',
      killedTint: 'rgba(226, 68, 95, 0.07)', boxMini: 'rgba(106, 92, 255, 0.12)',
      ...kindsLight,
    },
  },
  blueprint: {
    dark: {
      bg: '#0a2342', bg2: '#0d2a4d', bg3: '#123461', line: 'rgba(173, 216, 255, 0.24)', lineStrong: 'rgba(173, 216, 255, 0.45)',
      text: '#e8f2ff', text2: '#c2d8f2', muted: '#8fb1d6', accent: '#7fd3ff', accent2: '#ffffff',
      ok: '#7cf5c8', warn: '#ffd479', bad: '#ff8080', down: '#9a6b7c', idle: '#5f82a8', link: '#4a77a6',
      halo: '#fff3a0', track: 'rgba(173, 216, 255, 0.22)', utilTrack: 'rgba(173, 216, 255, 0.14)', toggleThumb: '#e8f2ff',
      primaryBg: 'rgba(127, 211, 255, 0.16)', primaryBorder: 'rgba(127, 211, 255, 0.7)', primaryText: '#e8f2ff',
      labelBg: 'rgba(10, 35, 66, 0.9)', glass: 'rgba(13, 42, 77, 0.92)', shadow: 'rgba(0, 10, 25, 0.45)',
      grid: 'rgba(173, 216, 255, 0.07)', gridMajor: 'rgba(173, 216, 255, 0.14)', mask: 'rgba(10, 35, 66, 0.75)',
      backdrop: 'rgba(5, 18, 35, 0.6)', stripe: 'rgba(255, 128, 128, 0.1)',
      groupTint: 'rgba(127, 211, 255, 0.03)', groupTint2: 'rgba(127, 211, 255, 0.02)',
      killedTint: 'rgba(255, 128, 128, 0.08)', boxMini: 'rgba(173, 216, 255, 0.12)',
      service: '#a8dcff', module: '#d4c2ff', function: '#9ff5f0', datastore: '#ffd8a0',
      external: '#ffb8d6', queue: '#fff0a0', client: '#c2d8f2',
    },
    light: {
      bg: '#f4f6f1', bg2: '#fbfcf8', bg3: '#eef2ea', line: 'rgba(31, 84, 160, 0.26)', lineStrong: 'rgba(31, 84, 160, 0.5)',
      text: '#0f2f5c', text2: '#2c4d7a', muted: '#4f6d93', accent: '#1f5fbf', accent2: '#0f2f5c',
      ok: '#1d8f5a', warn: '#b7791f', bad: '#c53030', down: '#a57580', idle: '#8ea5c2', link: '#8fadd3',
      halo: '#d69e2e', track: 'rgba(31, 84, 160, 0.18)', utilTrack: 'rgba(31, 84, 160, 0.1)', toggleThumb: '#ffffff',
      primaryBg: 'rgba(31, 95, 191, 0.08)', primaryBorder: 'rgba(31, 95, 191, 0.7)', primaryText: '#0f2f5c',
      labelBg: 'rgba(251, 252, 248, 0.94)', glass: 'rgba(251, 252, 248, 0.95)', shadow: 'rgba(15, 47, 92, 0.12)',
      grid: 'rgba(31, 84, 160, 0.07)', gridMajor: 'rgba(31, 84, 160, 0.14)', mask: 'rgba(244, 246, 241, 0.75)',
      backdrop: 'rgba(15, 47, 92, 0.25)', stripe: 'rgba(197, 48, 48, 0.07)',
      groupTint: 'rgba(31, 95, 191, 0.03)', groupTint2: 'rgba(31, 95, 191, 0.02)',
      killedTint: 'rgba(197, 48, 48, 0.06)', boxMini: 'rgba(31, 84, 160, 0.12)',
      service: '#1f5fbf', module: '#6b46c1', function: '#0f7f86', datastore: '#b05f0a',
      external: '#b83280', queue: '#8a7300', client: '#4f6d93',
    },
  },
  circuit: {
    dark: {
      bg: '#050907', bg2: '#0b1411', bg3: '#111d19', line: 'rgba(120, 255, 200, 0.12)', lineStrong: 'rgba(120, 255, 200, 0.26)',
      text: '#e2f5ec', text2: '#bcd9cb', muted: '#7fa595', accent: '#2dffb0', accent2: '#ff9d3c',
      ok: '#2dffb0', warn: '#ffb347', bad: '#ff3d6e', down: '#7a3a4a', idle: '#355247', link: '#7a5a2c',
      halo: '#b6ff3c', track: 'rgba(120, 255, 200, 0.16)', utilTrack: 'rgba(120, 255, 200, 0.1)', toggleThumb: '#e2f5ec',
      primaryBg: 'linear-gradient(135deg, #12b884, #0c7f5c)', primaryBorder: 'rgba(45, 255, 176, 0.5)', primaryText: '#03130d',
      labelBg: 'rgba(5, 12, 9, 0.88)', glass: 'rgba(11, 20, 17, 0.9)', shadow: 'rgba(0, 0, 0, 0.6)',
      grid: 'rgba(120, 255, 200, 0.09)', gridMajor: 'rgba(120, 255, 200, 0.09)', mask: 'rgba(5, 9, 7, 0.75)',
      backdrop: 'rgba(2, 5, 4, 0.6)', stripe: 'rgba(255, 61, 110, 0.08)',
      groupTint: 'rgba(45, 255, 176, 0.025)', groupTint2: 'rgba(255, 157, 60, 0.025)',
      killedTint: 'rgba(255, 61, 110, 0.08)', boxMini: 'rgba(45, 255, 176, 0.12)',
      service: '#6dffc4', module: '#c3a6ff', function: '#5ce1e6', datastore: '#ffb35c',
      external: '#ff8fc7', queue: '#f5e36b', client: '#a7c7b8',
    },
    light: {
      bg: '#eef3ef', bg2: '#ffffff', bg3: '#e5ece7', line: 'rgba(10, 80, 50, 0.15)', lineStrong: 'rgba(10, 80, 50, 0.3)',
      text: '#0c2219', text2: '#2c4a3d', muted: '#4d6b5e', accent: '#0a9c6a', accent2: '#c66a10',
      ok: '#0a9c6a', warn: '#c27400', bad: '#d6204e', down: '#b37d8a', idle: '#9bb3a8', link: '#c9a06a',
      halo: '#6f9c00', track: 'rgba(10, 80, 50, 0.16)', utilTrack: 'rgba(10, 80, 50, 0.08)', toggleThumb: '#ffffff',
      primaryBg: 'linear-gradient(135deg, #0fae78, #0a8a5f)', primaryBorder: 'transparent', primaryText: '#ffffff',
      labelBg: 'rgba(255, 255, 255, 0.92)', glass: 'rgba(255, 255, 255, 0.92)', shadow: 'rgba(10, 50, 30, 0.14)',
      grid: 'rgba(10, 80, 50, 0.12)', gridMajor: 'rgba(10, 80, 50, 0.12)', mask: 'rgba(238, 243, 239, 0.75)',
      backdrop: 'rgba(10, 40, 25, 0.3)', stripe: 'rgba(214, 32, 78, 0.06)',
      groupTint: 'rgba(10, 156, 106, 0.03)', groupTint2: 'rgba(198, 106, 16, 0.03)',
      killedTint: 'rgba(214, 32, 78, 0.06)', boxMini: 'rgba(10, 156, 106, 0.12)',
      ...kindsLight,
    },
  },
};

let current: Tokens = PALETTES.aurora.dark;

/** The palette in use (for canvas/SVG colours that can't be CSS variables). */
export function tokens(): Tokens {
  return current;
}

export function themeMeta(id: ThemeId): ThemeMeta {
  return THEMES.find((t) => t.id === id) ?? THEMES[0];
}

const kebab = (k: string) => '--' + k.replace(/[A-Z0-9]/g, (c) => '-' + c.toLowerCase());

/** Writes the palette to CSS variables and the theme/mode/effects to <html> attributes. */
export function applyAppearance(theme: ThemeId, mode: Mode, effects: Effects) {
  current = PALETTES[theme][mode];
  const root = document.documentElement;
  for (const [k, v] of Object.entries(current)) root.style.setProperty(kebab(k), v);
  // Older names used throughout the stylesheet.
  root.style.setProperty('--bg-2', current.bg2);
  root.style.setProperty('--bg-3', current.bg3);
  root.dataset.theme = theme;
  root.dataset.mode = mode;
  root.dataset.fx = themeMeta(theme).fancy ? effects : 'off';
  root.style.colorScheme = mode;
}
