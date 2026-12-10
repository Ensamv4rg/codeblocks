// Entrypoints: where traffic comes from, what kind of thing starts it, and how
// it arrives over time.

import type { Entrypoint, EntryKind, TrafficPattern } from './types';

export const ENTRY_KINDS: { id: EntryKind; label: string; hint: string }[] = [
  { id: 'http', label: 'HTTP route', hint: 'requests from browsers, apps or other services' },
  { id: 'ui', label: 'User action', hint: 'taps, clicks and screens opening in a mobile, desktop or web app' },
  { id: 'schedule', label: 'Scheduled job', hint: 'runs on a timer or cron' },
  { id: 'queue', label: 'Incoming messages', hint: 'messages published from outside this code' },
  { id: 'realtime', label: 'Real-time', hint: 'WebSocket, SignalR or Socket.IO messages from clients' },
  { id: 'rpc', label: 'RPC / GraphQL', hint: 'gRPC calls or GraphQL queries' },
  { id: 'background', label: 'Background service', hint: 'a loop that runs for as long as the process does' },
  { id: 'cli', label: 'Command line', hint: 'someone running a command or script' },
  { id: 'custom', label: 'Custom', hint: 'anything else' },
];

export const PATTERNS: { id: TrafficPattern; label: string; hint: string }[] = [
  { id: 'steady', label: 'Steady', hint: 'the same rate all the time' },
  { id: 'wave', label: 'Daily wave', hint: 'quiet, then busy, then quiet again: a day squeezed into the period' },
  { id: 'bursts', label: 'Bursts', hint: 'short spikes at the peak rate, once per period' },
  { id: 'interval', label: 'Every period', hint: 'a batch at once, then nothing until the next run (scheduled jobs)' },
];

export function kindLabel(kind?: EntryKind): string {
  return ENTRY_KINDS.find((k) => k.id === (kind ?? 'http'))?.label ?? 'Entrypoint';
}

const BURST_SEC = 5;

/**
 * The request rate of an entrypoint at time t (seconds). Every pattern keeps
 * `rps` as its average, so changing the pattern changes the shape, not the volume.
 */
export function rateAt(ep: Entrypoint, t: number): number {
  const r = Math.max(0, ep.rps);
  const period = Math.max(2, ep.periodSec ?? 60);
  const peak = Math.max(1, ep.peak ?? 3);
  switch (ep.pattern) {
    case 'wave': {
      // From a quiet low to peak × low and back, averaging r.
      const x = 0.5 - 0.5 * Math.cos((2 * Math.PI * t) / period);
      const low = (2 * r) / (1 + peak);
      return low * (1 + (peak - 1) * x);
    }
    case 'bursts': {
      // A short spike at peak × the base rate once per period, averaging r.
      const burst = Math.min(period / 2, BURST_SEC);
      const base = (r * period) / (period - burst + burst * peak);
      return t % period < burst ? base * peak : base;
    }
    case 'interval':
      // The whole period's worth of work arrives within one second.
      return t % period < 1 ? r * period : 0;
    default:
      return r;
  }
}

/** A user's changes to the scanner's entrypoints, kept per graph in the browser. */
export type EntryEdits = Record<string, Partial<Entrypoint> & { added?: boolean }>;

/** The scanner's entrypoints with the user's changes applied, and their own additions. */
export function effectiveEntries(original: Entrypoint[], edits: EntryEdits, exists: (id: string) => boolean): Entrypoint[] {
  const out: Entrypoint[] = [];
  const seen = new Set<string>();
  for (const ep of original) {
    const { added: _, ...e } = edits[ep.target] ?? {};
    out.push({ ...ep, ...e });
    seen.add(ep.target);
  }
  for (const [target, { added, ...e }] of Object.entries(edits)) {
    if (!added || seen.has(target) || !exists(target)) continue;
    out.push({ name: e.name ?? target, target, rps: e.rps ?? 1, kind: e.kind ?? 'custom', ...e });
  }
  return out;
}

const KEY = 'codeblocks.entries.v1:';

export function loadEdits(graphName: string): EntryEdits {
  try {
    return JSON.parse(localStorage.getItem(KEY + graphName) ?? '{}') as EntryEdits;
  } catch {
    return {};
  }
}

export function saveEdits(graphName: string, edits: EntryEdits) {
  try {
    if (Object.keys(edits).length) localStorage.setItem(KEY + graphName, JSON.stringify(edits));
    else localStorage.removeItem(KEY + graphName);
  } catch {
    // storage full or blocked: the edits still apply for this session
  }
}
