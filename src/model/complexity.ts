// Evaluates a Big-O string for a concrete n, e.g. "O(n log n)" at n=1000.
// Supports products of: constants, n, n^k, log n, 2^n. Returns null for "?".

const TERM = /2\^n|n\^(\d+(?:\.\d+)?)|log\(?n\)?|n|\d+(?:\.\d+)?/g;

export function opsFor(complexity: string | undefined, n: number): number | null {
  if (!complexity) return 1;
  const body = complexity
    .trim()
    .replace(/^O\s*\(/i, '')
    .replace(/\)\s*$/, '')
    .replace(/\s+/g, '')
    .toLowerCase();
  if (body === '' || body.includes('?')) return null;

  let ops = 1;
  for (const m of body.matchAll(TERM)) {
    const t = m[0];
    if (t === '2^n') ops *= Math.pow(2, Math.min(n, 60));
    else if (m[1] !== undefined) ops *= Math.pow(n, Number(m[1]));
    else if (t.startsWith('log')) ops *= Math.max(1, Math.log2(Math.max(n, 2)));
    else if (t === 'n') ops *= n;
    else ops *= Number(t);
  }
  return Math.min(ops, 1e15);
}

export function isUnknownComplexity(c: string | undefined): boolean {
  return !!c && c.includes('?');
}
