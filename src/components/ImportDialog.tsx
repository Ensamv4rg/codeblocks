import { useEffect, useMemo, useRef, useState } from 'react';
import {
  getConfig, getMe, importRepo, listRepos, logout, signInUrl,
  type Me, type RepoItem, type ScanJob, type ServerConfig,
} from '../api';
import { Icon } from './Icons';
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
  // The app isn't installed where the repository lives: where to install or request it.
  const [installHint, setInstallHint] = useState<{ owner?: string; url?: string; full?: boolean } | null>(null);
  const [busy, setBusy] = useState(false);
  const abort = useRef<AbortController | null>(null);
  const [config, setConfig] = useState<ServerConfig | null>(null);
  const [me, setMe] = useState<Me | null>(null);
  const [repos, setRepos] = useState<RepoItem[] | null>(null);
  const [repoError, setRepoError] = useState<string | null>(null);
  const [filter, setFilter] = useState('');

  useEffect(() => {
    getConfig().then(async (cfg) => {
      setConfig(cfg);
      if (!cfg.githubLogin) return;
      const who = await getMe();
      setMe(who);
      if (who) listRepos().then(setRepos, (e) => setRepoError((e as Error).message));
    });
  }, []);

  const shown = useMemo(() => {
    const q = filter.trim().toLowerCase();
    return (repos ?? []).filter((r) => !q || r.fullName.toLowerCase().includes(q)).slice(0, 200);
  }, [repos, filter]);

  const run = async (r = repo, f = ref, t = token) => {
    if (!r.trim()) return;
    abort.current?.abort();
    const ac = new AbortController();
    abort.current = ac;
    setBusy(true);
    setError(null);
    setInstallHint(null);
    setJob(null);
    try {
      const { graph, job: done } = await importRepo({ repo: r, ref: f, token: t }, setJob, ac.signal);
      setToken('');
      loadGraph(graph);
      shareURL(done);
      onClose();
    } catch (e) {
      if (!ac.signal.aborted) {
        const err = e as Error & { code?: string; owner?: string; installUrl?: string; fullAccess?: boolean };
        setError(err.message);
        if (err.code === 'app_not_installed') {
          setInstallHint({ owner: err.owner, url: err.installUrl, full: err.fullAccess });
          setShowToken(true);
        }
      }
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

        {(config?.githubLogin || config?.githubFullAccess) && !me && (
          <div className="gh-signin">
            {config.githubLogin && (
              <>
                <a className="btn primary gh-btn" href={signInUrl()}>
                  <Icon name="github" /> Sign in with GitHub
                </a>
                <span className="muted small">Pick from your repositories, private ones included. No tokens to copy: you choose which repositories codeblocks can read, read-only.</span>
              </>
            )}
            {config.githubFullAccess && (
              <>
                <a className={`btn ${config.githubLogin ? '' : 'primary'} gh-btn`} href={signInUrl(true)}>
                  <Icon name="github" /> Sign in with access to all your repositories
                </a>
                <span className="muted small">
                  Also reaches repositories you only collaborate on, with no installs. GitHub has no read-only permission for
                  private repositories here, so it will ask for <b>read and write</b> access to all of them. codeblocks only
                  reads, and keeps the token in server memory only.
                </span>
              </>
            )}
          </div>
        )}
        {me && (
          <div className="gh-account">
            <div className="gh-who">
              {me.avatar && <img src={me.avatar} alt="" width={22} height={22} />}
              <span>Signed in as <b>{me.login}</b></span>
              <span className="muted small">{me.access === 'full' ? '· all your repositories' : '· chosen repositories'}</span>
              <span className="spacer" />
              {me.access !== 'full' && config?.githubFullAccess && (
                <a className="link small" href={signInUrl(true)} title="Sign in again through the OAuth App, which sees every repository you can read">
                  Full access
                </a>
              )}
              <button type="button" className="link small" onClick={() => logout().then(() => { setMe(null); setRepos(null); })}>Sign out</button>
            </div>
            <input
              className="gh-filter"
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              placeholder={repos ? `Search ${repos.length} repositories…` : 'Loading your repositories…'}
              disabled={busy}
              spellCheck={false}
            />
            <ul className="gh-repos">
              {shown.map((r) => (
                <li key={r.fullName}>
                  <button type="button" disabled={busy} onClick={() => { setRepo(r.fullName); run(r.fullName, '', ''); }}>
                    <span className="gh-name">{r.fullName}</span>
                    {r.private && <span className="tag">private</span>}
                    {r.language && <span className="muted small">{r.language}</span>}
                    {r.pushedAt && <span className="muted small gh-date">{new Date(r.pushedAt).toLocaleDateString()}</span>}
                  </button>
                </li>
              ))}
              {repos && repos.length === 0 && (
                <li className="muted small gh-empty">No repositories shared with codeblocks yet.</li>
              )}
            </ul>
            {repoError && <div className="form-error">{repoError}</div>}
            {config?.installUrl && me.access !== 'full' && (
              <a className="link small" href={config.installUrl} target="_blank" rel="noreferrer">
                Choose which repositories codeblocks can read ↗
              </a>
            )}
          </div>
        )}
        {me && <div className="muted small or-line">or enter any repository</div>}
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
              For your own or an organisation's repository, use a fine-grained token with read-only access to its contents.
              For someone else's personal repository that you're a collaborator on, fine-grained tokens can't reach it: use a
              classic token with the <code>repo</code> scope. The token is sent once to this server for the download and
              not stored; the result is kept in memory for an hour and isn't cached.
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
        {installHint?.url && (
          <a className="btn small-btn install-hint" href={installHint.url} target="_blank" rel="noreferrer">
            Install codeblocks on {installHint.owner ?? 'the owner'}'s account, or request it ↗
          </a>
        )}
        {installHint?.full && (
          <a className="btn small-btn install-hint" href={signInUrl(true)}>
            Or sign in with access to all your repositories (no install needed)
          </a>
        )}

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
