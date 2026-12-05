import { useEffect, useRef, useState } from 'react';
import { importRepo, type ScanJob } from '../api';
import { useApp } from '../state/store';

const STEPS: Record<ScanJob['status'], string> = {
  queued: 'Waiting for a scanner',
  downloading: 'Downloading source',
  scanning: 'Scanning',
  done: 'Done',
  error: 'Failed',
};

/** Sets ?repo=owner/name&ref=sha for public repos, so the view can be shared. */
function shareURL(job: ScanJob) {
  const u = new URL(location.href);
  u.searchParams.delete('graph');
  if (job.private) {
    u.searchParams.delete('repo');
    u.searchParams.delete('ref');
  } else {
    u.searchParams.set('repo', job.repo);
    u.searchParams.set('ref', job.sha.slice(0, 12));
  }
  history.replaceState(null, '', u);
}

export function ImportDialog({ initialRepo, initialRef, onClose }: { initialRepo?: string; initialRef?: string; onClose: () => void }) {
  const loadGraph = useApp((s) => s.loadGraph);
  const [repo, setRepo] = useState(initialRepo ?? '');
  const [ref, setRef] = useState(initialRef ?? '');
  const [token, setToken] = useState('');
  const [showToken, setShowToken] = useState(false);
  const [job, setJob] = useState<ScanJob | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const abort = useRef<AbortController | null>(null);

  const run = async (r = repo, f = ref, t = token) => {
    if (!r.trim()) return;
    abort.current?.abort();
    const ac = new AbortController();
    abort.current = ac;
    setBusy(true);
    setError(null);
    setJob(null);
    try {
      const { graph, job: done } = await importRepo({ repo: r, ref: f, token: t }, setJob, ac.signal);
      setToken('');
      loadGraph(graph);
      shareURL(done);
      onClose();
    } catch (e) {
      if (!ac.signal.aborted) setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  // Opened from a ?repo= link: start right away. (In development React mounts
  // twice; the first run is aborted and the server de-duplicates the scan.)
  useEffect(() => {
    if (initialRepo) run(initialRepo, initialRef ?? '', '');
    return () => abort.current?.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return (
    <div className="modal-backdrop" onMouseDown={(e) => e.target === e.currentTarget && !busy && onClose()}>
      <form
        className="modal"
        onSubmit={(e) => {
          e.preventDefault();
          run();
        }}
      >
        <h2>Import from GitHub</h2>
        <p className="muted small">
          The server downloads the repository's source, maps it and estimates the data flow. Nothing in it is run.
          Public repositories are cached per commit.
        </p>
        <label className="field">
          <span>Repository</span>
          <input
            autoFocus
            value={repo}
            onChange={(e) => setRepo(e.target.value)}
            placeholder="owner/name or https://github.com/owner/name"
            disabled={busy}
            spellCheck={false}
          />
        </label>
        <label className="field">
          <span>Branch, tag or commit <span className="muted">(optional)</span></span>
          <input value={ref} onChange={(e) => setRef(e.target.value)} placeholder="default branch" disabled={busy} spellCheck={false} />
        </label>
        {showToken ? (
          <label className="field">
            <span>Access token <span className="muted">(private repositories)</span></span>
            <input
              type="password"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              placeholder="github_pat_…"
              autoComplete="off"
              disabled={busy}
            />
            <span className="muted small">
              Use a fine-grained token with read-only access to this repository's contents. It is sent once to this
              server for the download and not stored; the result is kept in memory for an hour and isn't cached.
            </span>
          </label>
        ) : (
          <button type="button" className="link" onClick={() => setShowToken(true)} disabled={busy}>
            Private repository? Add an access token
          </button>
        )}

        {job && busy && (
          <div className="progress">
            <span className="spinner" />
            <span>
              {STEPS[job.status]}
              {job.message && job.status !== 'queued' ? ` · ${job.message}` : ''}
              {job.sha ? <span className="muted"> · {job.repo}@{job.sha.slice(0, 7)}</span> : null}
            </span>
          </div>
        )}
        {error && <div className="form-error">{error}</div>}

        <div className="row end">
          <button type="button" className="btn" onClick={() => (busy ? abort.current?.abort() : onClose())}>
            {busy ? 'Cancel' : 'Close'}
          </button>
          <button type="submit" className="btn primary" disabled={busy || !repo.trim()}>
            {busy ? 'Importing…' : 'Import'}
          </button>
        </div>
      </form>
    </div>
  );
}
