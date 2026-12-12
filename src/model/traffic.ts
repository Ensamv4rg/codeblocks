// Traffic mix: how requests are spread over the entrypoints. Real systems call
// some endpoints far more than others; counts from access logs, an APM tool or
// a gateway set each entrypoint's rate to match.

import type { Entrypoint } from './types';

export interface CountLine {
  method?: string;
  /** A path ("/api/v1/orders/42"), a route template, or an entrypoint or function name. */
  key: string;
  count: number;
}

const METHODS = /^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)$/i;
const NUM = /^\d+(?:[.,]\d+)?$/;

/**
 * Reads counts in the shapes people have to hand:
 *   GET /orders 1200            1200 GET /orders  (uniq -c)
 *   "GET /orders",1200          method,route,count (CSV or TSV, with or without a header)
 *   {"GET /orders": 1200}       [{"method":"GET","route":"/orders","count":1200}]
 */
export function parseCounts(text: string): { lines: CountLine[]; skipped: number } {
  const t = text.trim();
  if (!t) return { lines: [], skipped: 0 };
  if (t.startsWith('{') || t.startsWith('[')) {
    try {
      return fromJson(JSON.parse(t));
    } catch {
      // not JSON after all: read it as lines
    }
  }
  const lines: CountLine[] = [];
  let skipped = 0;
  for (const raw of t.split(/\r?\n/)) {
    const line = raw.trim();
    if (!line || line.startsWith('#')) continue;
    const cells = (line.includes('\t') ? line.split('\t') : line.includes(',') ? splitCsv(line) : line.split(/\s+/))
      .map((c) => c.trim().replace(/^"|"$/g, ''))
      .filter(Boolean);
    const nums = cells.filter((c) => NUM.test(c.replace(/_/g, '')));
    const words = cells.filter((c) => !NUM.test(c.replace(/_/g, '')));
    if (!nums.length || !words.length) {
      skipped++; // a header, or nothing usable
      continue;
    }
    let method: string | undefined;
    const rest: string[] = [];
    for (const w of words) {
      const parts = w.split(/\s+/);
      if (!method && METHODS.test(parts[0])) {
        method = parts[0].toUpperCase();
        if (parts.length > 1) rest.push(parts.slice(1).join(' '));
      } else rest.push(w);
    }
    const key = rest.find((w) => w.startsWith('/')) ?? rest[0];
    if (!key) {
      skipped++;
      continue;
    }
    // The count: the largest number (a status code or a latency column is usually smaller).
    const count = Math.max(...nums.map((n) => Number(n.replace(/_/g, '').replace(',', '.'))));
    lines.push({ method, key, count });
  }
  return { lines, skipped };
}

function splitCsv(line: string): string[] {
  const out: string[] = [];
  let cur = '';
  let q = false;
  for (const ch of line) {
    if (ch === '"') q = !q;
    else if (ch === ',' && !q) {
      out.push(cur);
      cur = '';
    } else cur += ch;
  }
  out.push(cur);
  return out;
}

function fromJson(v: unknown): { lines: CountLine[]; skipped: number } {
  const lines: CountLine[] = [];
  let skipped = 0;
  const add = (key: string, count: unknown, method?: unknown) => {
    const c = Number(count);
    if (!key || !Number.isFinite(c)) return void skipped++;
    let m = typeof method === 'string' ? method.toUpperCase() : undefined;
    let k = key.trim();
    const sp = k.split(/\s+/);
    if (!m && sp.length > 1 && METHODS.test(sp[0])) {
      m = sp[0].toUpperCase();
      k = sp.slice(1).join(' ');
    }
    lines.push({ method: m, key: k, count: c });
  };
  if (Array.isArray(v)) {
    for (const o of v) {
      if (!o || typeof o !== 'object') {
        skipped++;
        continue;
      }
      const r = o as Record<string, unknown>;
      const key = String(r.route ?? r.path ?? r.endpoint ?? r.url ?? r.name ?? r.operation ?? '');
      add(key, r.count ?? r.hits ?? r.requests ?? r.calls ?? r.total ?? r.value, r.method ?? r.verb);
    }
  } else if (v && typeof v === 'object') {
    for (const [k, c] of Object.entries(v as Record<string, unknown>)) add(k, c);
  }
  return { lines, skipped };
}

/** An entrypoint's method and route, read from its name ("POST /orders/{id} (svc)"). */
export function routeOf(ep: Entrypoint): { method?: string; path?: string } {
  const name = ep.name.replace(/\s+\([^)]*\)$/, '').trim();
  const m = name.match(/^([A-Z]+)\s+(\/\S*)$/);
  if (m && METHODS.test(m[1])) return { method: m[1], path: m[2] };
  if (name.startsWith('/')) return { path: name };
  return {};
}

const norm = (p: string) =>
  p.split('?')[0].split('#')[0].replace(/\/+$/, '').toLowerCase() || '/';

/** A route template as a regex: {id}, :id and <id> match one segment; v{version} matches v1. */
function templateRe(path: string): RegExp {
  const body = norm(path)
    .split('/')
    .map((seg) => {
      if (/^[:*]/.test(seg) || /^<.*>$/.test(seg) || /^\{.*\}$/.test(seg)) return '[^/]+';
      return seg
        .split(/(\{[^}]*\})/)
        .map((part) => (part.startsWith('{') ? '[^/]+' : part.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')))
        .join('');
    })
    .join('/');
  return new RegExp(`^${body}$`, 'i');
}

export interface MatchResult {
  /** Entrypoint target -> requests counted. */
  counts: Map<string, number>;
  /** Count lines that matched no entrypoint. */
  unmatched: CountLine[];
}

/**
 * Matches count lines to entrypoints: an HTTP route by method and path (concrete
 * paths match templates), anything else by its name or its function's name.
 * Several lines can add to one entrypoint (/orders/1, /orders/2...).
 */
export function matchCounts(entries: Entrypoint[], lines: CountLine[]): MatchResult {
  const routes = entries
    .map((ep) => ({ ep, ...routeOf(ep) }))
    .filter((r) => r.path)
    .map((r) => ({ ...r, re: templateRe(r.path!), exact: norm(r.path!) }));
  const byName = new Map<string, Entrypoint>();
  for (const ep of entries) {
    byName.set(ep.name.replace(/\s+\([^)]*\)$/, '').toLowerCase(), ep);
    const fn = ep.target.split(/[./]/).slice(-2).join('.').toLowerCase();
    if (!byName.has(fn)) byName.set(fn, ep);
  }
  const counts = new Map<string, number>();
  const unmatched: CountLine[] = [];
  for (const line of lines) {
    let hit: Entrypoint | undefined;
    if (line.key.startsWith('/')) {
      const p = norm(line.key);
      const cands = routes.filter((r) => (!line.method || !r.method || r.method === line.method) && (r.exact === p || r.re.test(p)));
      // A literal route beats a template: /orders/export before /orders/{id}. When versions
      // share a template (v{version}/orders), /v2/ prefers the code in a V2 folder.
      const ver = p.match(/\/v(\d+)\//)?.[1];
      const inVer = (t: string) => (ver && new RegExp(`[/.]v${ver}[/.]`, 'i').test(t) ? 1 : 0);
      const holes = (x: string) => x.match(/[{:<*]/g)?.length ?? 0;
      cands.sort((a, b) => Number(b.exact === p) - Number(a.exact === p) || holes(a.path!) - holes(b.path!) || inVer(b.ep.target) - inVer(a.ep.target));
      hit = cands[0]?.ep;
    } else {
      const k = line.key.replace(/\s+\([^)]*\)$/, '').toLowerCase();
      hit = byName.get(k) ?? byName.get(k.split(/[./]/).slice(-2).join('.'));
    }
    if (hit) counts.set(hit.target, (counts.get(hit.target) ?? 0) + line.count);
    else unmatched.push(line);
  }
  return { counts, unmatched };
}

/** The total average rate of the entrypoints that send traffic. */
export function totalRps(entries: Entrypoint[]): number {
  return entries.reduce((a, e) => a + (e.disabled ? 0 : e.rps), 0);
}

export const COUNT_PERIODS: { sec: number; label: string }[] = [
  { sec: 60, label: 'a minute' },
  { sec: 3600, label: 'an hour' },
  { sec: 86400, label: 'a day' },
  { sec: 7 * 86400, label: 'a week' },
  { sec: 30 * 86400, label: 'a month' },
];
