// Package server is the codeblocks web server: it serves the viewer and an
// API that scans GitHub repositories into graph.json.
//
//	POST /api/scans            {"repo": "owner/name", "ref": "", "token": ""} -> job
//	GET  /api/scans/{id}       -> job status
//	GET  /api/scans/{id}/graph -> graph.json
//	GET  /api/health
//
// Public repositories are cached on disk by commit, so each commit is scanned
// once. Private repositories (scanned with the caller's token) are kept only
// in memory, are reachable only through their random job id, and expire.
// Tokens are used for the GitHub requests of one scan and never stored.
package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/analyze"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/discover"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/github"
)

type Options struct {
	StaticDir   string
	CacheDir    string
	Workers     int
	ScanTimeout time.Duration
	Limits      github.Limits
	ScansPerIP  int // per hour; cache hits don't count
	JobTTL      time.Duration
	TrustProxy  bool // take the client address from X-Forwarded-For when the peer is loopback
	Auth        *GitHubAuth
}

type Server struct {
	opt   Options
	gh    *github.Client
	mu    sync.Mutex
	jobs  map[string]*Job
	byKey map[string]*Job // running public scans, to share them
	queue chan *Job
	rate  *rateLimiter
	auth  *GitHubAuth
	sess  *sessions
}

type Job struct {
	ID       string    `json:"id"`
	Repo     string    `json:"repo"`
	Ref      string    `json:"ref"`
	SHA      string    `json:"sha"`
	Private  bool      `json:"private"`
	Status   string    `json:"status"` // queued, downloading, scanning, done, error
	Message  string    `json:"message,omitempty"`
	Error    string    `json:"error,omitempty"`
	Summary  string    `json:"summary,omitempty"`
	Created  time.Time `json:"created"`
	repo     *github.Repo
	token    string
	graph    []byte
	finished time.Time
	owner    string // session that started a private scan
}

func New(opt Options, gh *github.Client) *Server {
	s := &Server{
		opt: opt, gh: gh,
		jobs: map[string]*Job{}, byKey: map[string]*Job{},
		queue: make(chan *Job, 64),
		rate:  newRateLimiter(opt.ScansPerIP, time.Hour),
		auth:  opt.Auth,
		sess:  &sessions{m: map[string]*session{}},
	}
	if s.auth != nil {
		if s.auth.Web == "" {
			s.auth.Web = "https://github.com"
		}
		if s.auth.API == "" {
			s.auth.API = "https://api.github.com"
		}
	}
	for i := 0; i < max(1, opt.Workers); i++ {
		go s.worker()
	}
	go s.janitor()
	return s
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/scans", s.createScan)
	s.authRoutes(mux)
	mux.HandleFunc("GET /api/scans/{id}", s.getScan)
	mux.HandleFunc("GET /api/scans/{id}/graph", s.getGraph)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, 404, "no such endpoint")
	})
	if s.opt.StaticDir != "" {
		mux.Handle("/", staticHandler(s.opt.StaticDir))
	}
	return securityHeaders(mux)
}

func cacheKey(r *github.Repo) string {
	return strings.ToLower(r.Owner) + "/" + strings.ToLower(r.Name) + "@" + r.SHA
}

func (s *Server) cachePath(r *github.Repo) string {
	return filepath.Join(s.opt.CacheDir, strings.ToLower(r.Owner), strings.ToLower(r.Name), r.SHA+".json")
}

func (s *Server) createScan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Repo  string `json:"repo"`
		Ref   string `json:"ref"`
		Token string `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	owner, name, urlRef, err := github.ParseRepo(req.Repo)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ref := strings.TrimSpace(req.Ref)
	if ref == "" {
		ref = urlRef
	}
	if ref != "" && !github.ValidRef(ref) {
		writeErr(w, 400, "invalid branch, tag or commit")
		return
	}
	token := strings.TrimSpace(req.Token)
	// Signed in with GitHub: use that access (repositories the user granted).
	sess := s.session(r)
	if sess != nil && !s.sameOrigin(r) {
		writeErr(w, 403, "cross-site request refused")
		return
	}
	viaApp := false
	if token == "" && sess != nil {
		token = sess.currentToken()
		viaApp = sess.access != accessFull
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	repo, err := s.gh.Resolve(ctx, owner, name, ref, token)
	if err != nil && viaApp && notVisible(err) {
		// The signed-in token only reaches repositories where the codeblocks app is
		// installed. A public repository is still readable without it.
		if pub, perr := s.gh.Resolve(ctx, owner, name, ref, ""); perr == nil {
			repo, err, token = pub, nil, ""
		} else if notVisible(perr) {
			s.writeNotInstalled(w, owner, name)
			return
		}
	}
	if err != nil {
		writeGitHubErr(w, err)
		return
	}

	// Public repositories: cached by commit, and one scan per commit at a time.
	if !repo.Private {
		if data, err := os.ReadFile(s.cachePath(repo)); err == nil {
			job := s.newJob(repo, "", "done")
			job.graph = data
			job.Message = "Loaded from cache"
			job.finished = time.Now()
			writeJSON(w, 200, job.public())
			return
		}
		s.mu.Lock()
		if running := s.byKey[cacheKey(repo)]; running != nil {
			s.mu.Unlock()
			writeJSON(w, 202, running.public())
			return
		}
		s.mu.Unlock()
	}

	if !s.rate.allow(clientIP(r, s.opt.TrustProxy)) {
		writeErr(w, 429, "too many scans from your address; try again later")
		return
	}
	job := s.newJob(repo, token, "queued")
	if repo.Private && sess != nil {
		job.owner = sess.id
	}
	job.Message = "Waiting for a scanner"
	if !repo.Private {
		s.mu.Lock()
		s.byKey[cacheKey(repo)] = job
		s.mu.Unlock()
	}
	select {
	case s.queue <- job:
	default:
		s.finish(job, nil, errors.New("the server is busy; try again in a minute"))
	}
	writeJSON(w, 202, job.public())
}

func (s *Server) newJob(repo *github.Repo, token, status string) *Job {
	b := make([]byte, 16)
	rand.Read(b)
	j := &Job{
		ID: hex.EncodeToString(b), Repo: repo.FullName, Ref: repo.Ref, SHA: repo.SHA, Private: repo.Private,
		Status: status, Created: time.Now(), repo: repo, token: token,
	}
	s.mu.Lock()
	s.jobs[j.ID] = j
	s.mu.Unlock()
	return j
}

// public returns a copy safe to send: no token, no graph.
func (j *Job) public() Job {
	c := *j
	c.token, c.graph, c.repo = "", nil, nil
	return c
}

func (s *Server) lookup(id string) *Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.jobs[id]
}

// visible: a private scan started by a signed-in user is only theirs to read.
func (s *Server) visible(r *http.Request, j *Job) bool {
	if j.owner == "" {
		return true
	}
	sess := s.session(r)
	return sess != nil && sess.id == j.owner
}

func (s *Server) getScan(w http.ResponseWriter, r *http.Request) {
	j := s.lookup(r.PathValue("id"))
	if j == nil || !s.visible(r, j) {
		writeErr(w, 404, "scan not found (it may have expired)")
		return
	}
	s.mu.Lock()
	out := j.public()
	s.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, out)
}

func (s *Server) getGraph(w http.ResponseWriter, r *http.Request) {
	j := s.lookup(r.PathValue("id"))
	if j == nil || !s.visible(r, j) {
		writeErr(w, 404, "scan not found (it may have expired)")
		return
	}
	s.mu.Lock()
	data, status := j.graph, j.Status
	s.mu.Unlock()
	if status != "done" || data == nil {
		writeErr(w, 409, "the scan has not finished")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if j.Private {
		w.Header().Set("Cache-Control", "no-store")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
	w.Write(data)
}

func (s *Server) setStatus(j *Job, status, msg string) {
	s.mu.Lock()
	j.Status, j.Message = status, msg
	s.mu.Unlock()
}

func (s *Server) finish(j *Job, graph []byte, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j.token = "" // never kept beyond the scan
	j.finished = time.Now()
	if !j.Private {
		delete(s.byKey, cacheKey(j.repo))
	}
	if err != nil {
		j.Status, j.Error, j.Message = "error", err.Error(), ""
		return
	}
	j.Status, j.graph, j.Message = "done", graph, ""
}

func (s *Server) worker() {
	for j := range s.queue {
		graph, err := s.run(j)
		if err != nil {
			log.Printf("scan %s@%.7s failed: %v", j.Repo, j.SHA, err)
		}
		s.finish(j, graph, err)
	}
}

func (s *Server) run(j *Job) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), s.opt.ScanTimeout)
	defer cancel()
	dir, err := os.MkdirTemp("", "codeblocks-scan-")
	if err != nil {
		return nil, errors.New("server error: no temp space")
	}
	defer os.RemoveAll(dir)

	s.setStatus(j, "downloading", "Downloading "+j.Repo)
	start := time.Now()
	ex, err := s.gh.Download(ctx, j.repo, j.token, dir, s.opt.Limits)
	if err != nil {
		var ge *github.Error
		if errors.As(err, &ge) {
			return nil, ge
		}
		if ctx.Err() != nil {
			return nil, errors.New("the download took too long")
		}
		return nil, errors.New("download failed")
	}
	if ex.Files == 0 {
		return nil, errors.New("no Python, Java, C#, C++, JavaScript or TypeScript source files found")
	}

	s.setStatus(j, "scanning", fmt.Sprintf("Scanning %d files", ex.Files))
	type result struct {
		data []byte
		sum  string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		svcs, rootCfg, err := discover.Scan(dir, discover.Options{MaxFileBytes: s.opt.Limits.MaxFile, RootName: j.repo.Name})
		if err != nil {
			done <- result{err: err}
			return
		}
		g, st := analyze.Build(svcs, rootCfg, analyze.Options{
			Name: j.Repo, EntryRps: 10, ClientRps: 1, Concurrency: 32, N: 20,
		})
		g.Description = fmt.Sprintf("Scanned from github.com/%s at %.7s (%s). Complexities and links are static estimates.", j.Repo, j.SHA, j.Ref)
		data, err := json.Marshal(g)
		done <- result{data: data, err: err, sum: fmt.Sprintf("%d files, %d services, %d functions, %d links, in %s",
			st.Files, st.Services, st.Functions, st.Edges, time.Since(start).Round(100*time.Millisecond))}
	}()
	var res result
	select {
	case res = <-done:
	case <-ctx.Done():
		return nil, errors.New("the scan took too long")
	}
	if res.err != nil {
		return nil, errors.New("scan failed")
	}
	s.mu.Lock()
	j.Summary = res.sum
	s.mu.Unlock()
	if !j.Private {
		p := s.cachePath(j.repo)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err == nil {
			tmp := p + ".tmp"
			if os.WriteFile(tmp, res.data, 0o644) == nil {
				os.Rename(tmp, p)
			}
		}
	}
	log.Printf("scanned %s@%.7s: %s", j.Repo, j.SHA, res.sum)
	return res.data, nil
}

// janitor forgets finished jobs after JobTTL (private graphs live only here).
func (s *Server) janitor() {
	for range time.Tick(time.Minute) {
		s.mu.Lock()
		for id, j := range s.jobs {
			if !j.finished.IsZero() && time.Since(j.finished) > s.opt.JobTTL {
				delete(s.jobs, id)
			}
		}
		s.mu.Unlock()
		s.rate.sweep()
		s.sess.mu.Lock()
		for id, ss := range s.sess.m {
			if time.Since(ss.seen) > sessionTTL {
				delete(s.sess.m, id)
			}
		}
		s.sess.mu.Unlock()
	}
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// notVisible: GitHub answered "not found" or "forbidden" - what it says for a
// private repository the token can't read.
func notVisible(err error) bool {
	var ge *github.Error
	return errors.As(err, &ge) && (ge.Status == 404 || ge.Status == 403)
}

// writeNotInstalled explains why a signed-in user can't import a repository they
// may well be able to read: a GitHub App only sees repositories it's installed on.
func (s *Server) writeNotInstalled(w http.ResponseWriter, owner, name string) {
	body := map[string]any{
		"error": fmt.Sprintf("codeblocks can't see %s/%s. Even if you can read it, the codeblocks GitHub app only sees repositories it's installed on, "+
			"and it isn't installed on %s's account with this repository. Ask an owner to install it (organisation members can request it), "+
			"or import with an access token.", owner, name, owner),
		"code":       "app_not_installed",
		"owner":      owner,
		"fullAccess": s.auth.fullEnabled(), // signing in with full access would reach it
	}
	if s.auth.appEnabled() && s.auth.AppSlug != "" {
		body["installUrl"] = fmt.Sprintf("%s/apps/%s/installations/new", s.auth.Web, url.PathEscape(s.auth.AppSlug))
	}
	writeJSON(w, 404, body)
}

func writeGitHubErr(w http.ResponseWriter, err error) {
	var ge *github.Error
	if errors.As(err, &ge) {
		writeErr(w, ge.Status, ge.Message)
		return
	}
	writeErr(w, 502, "could not reach GitHub")
}

func clientIP(r *http.Request, trustProxy bool) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if trustProxy && net.ParseIP(host).IsLoopback() {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	return host
}

type rateLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	hits   map[string][]time.Time
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{limit: limit, window: window, hits: map[string][]time.Time{}}
}

func (l *rateLimiter) allow(key string) bool {
	if l.limit <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	recent := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			recent = append(recent, t)
		}
	}
	if len(recent) >= l.limit {
		l.hits[key] = recent
		return false
	}
	l.hits[key] = append(recent, now)
	return true
}

func (l *rateLimiter) sweep() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, ts := range l.hits {
		if len(ts) == 0 || time.Since(ts[len(ts)-1]) > l.window {
			delete(l.hits, k)
		}
	}
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: https://avatars.githubusercontent.com; style-src 'self' 'unsafe-inline'; connect-src 'self' https:; worker-src 'self' blob:; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

// staticHandler serves the built viewer; hashed assets are cached for a year.
func staticHandler(dir string) http.Handler {
	fs := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		if r.URL.Path != "/" {
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(filepath.Clean(r.URL.Path)))); err != nil {
				r.URL.Path = "/" // unknown paths get the app
			}
		}
		fs.ServeHTTP(w, r)
	})
}
