// Client for codeblocks-server's scan API (same origin; proxied in dev).

import { validateGraph } from './model/graph';
import type { CodeGraph } from './model/types';

export interface ScanJob {
  id: string;
  repo: string;
  ref: string;
  sha: string;
  private: boolean;
  status: 'queued' | 'downloading' | 'scanning' | 'done' | 'error';
  message?: string;
  error?: string;
  summary?: string;
}

async function call<T>(url: string, init?: RequestInit): Promise<T> {
  let res: Response;
  try {
    res = await fetch(url, init);
  } catch {
    throw new Error('Could not reach the scan server.');
  }
  const text = await res.text();
  let body: unknown;
  try {
    body = JSON.parse(text);
  } catch {
    // A static host without the server answers API calls with HTML.
    throw new Error('This deployment has no scan server. Run codeblocks-server to import from GitHub.');
  }
  if (!res.ok) throw new Error((body as { error?: string }).error ?? `HTTP ${res.status}`);
  return body as T;
}

export interface ImportRequest {
  repo: string;
  ref?: string;
  token?: string;
}

/** Starts (or reuses) a scan and polls it until the graph is ready. */
export async function importRepo(
  req: ImportRequest,
  onProgress: (job: ScanJob) => void,
  signal?: AbortSignal,
): Promise<{ graph: CodeGraph; job: ScanJob }> {
  let job = await call<ScanJob>('api/scans', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ repo: req.repo, ref: req.ref || '', token: req.token || '' }),
    signal,
  });
  onProgress(job);
  while (job.status !== 'done' && job.status !== 'error') {
    await new Promise((r) => setTimeout(r, 800));
    if (signal?.aborted) throw new Error('Cancelled.');
    job = await call<ScanJob>(`api/scans/${job.id}`, { signal });
    onProgress(job);
  }
  if (job.status === 'error') throw new Error(job.error || 'The scan failed.');
  const raw = await call<unknown>(`api/scans/${job.id}/graph`, { signal });
  const { graph, errors } = validateGraph(raw);
  if (!graph) throw new Error(`The server returned an invalid graph: ${errors.slice(0, 2).join(' ')}`);
  return { graph, job };
}
