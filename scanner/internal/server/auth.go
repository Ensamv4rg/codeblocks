package server

// Sign in with GitHub, in one of two ways:
//   - through a GitHub App (the default): users pick which repositories the app
//     can read (contents: read-only), and the site lists exactly those. It only
//     sees repositories the app is installed on.
//   - through an OAuth App (?access=full), optional: it sees every repository the
//     user can read, collaborator ones included, but GitHub's only scope for
//     private repositories, "repo", also allows writing. codeblocks only reads.
//
//	GET  /auth/github/login?return=/path[&access=full] -> GitHub
//	GET  /auth/github/callback              -> back to return path
//	POST /auth/logout
//	GET  /api/config                        -> { githubLogin, githubFullAccess, installUrl }
//	GET  /api/me                            -> { login, name, avatar, access } | 401
//	GET  /api/github/repos                  -> repositories the user granted
//
// User tokens live in memory only (never on disk, never logged) and are
// refreshed when they expire. The session cookie is HttpOnly, Secure and
// SameSite=Lax; state-changing requests also check the Origin header.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

type GitHubAuth struct {
	ClientID     string // the GitHub App's OAuth credentials
	ClientSecret string
	// An OAuth App, for "access to every repository I can read" (optional).
	OAuthClientID     string
	OAuthClientSecret string
	AppSlug           string // for the "choose repositories" link
	PublicURL         string // https://codeblocks.example.com
	Web               string // https://github.com (overridable for tests)
	API               string // https://api.github.com
}

// Access kinds a session can have.
const (
	accessApp  = "app"  // GitHub App: repositories it's installed on, read-only
	accessFull = "full" // OAuth App with the repo scope: every repository the user can read
)

func (a *GitHubAuth) appEnabled() bool {
	return a != nil && a.ClientID != "" && a.ClientSecret != "" && a.PublicURL != ""
}

func (a *GitHubAuth) fullEnabled() bool {
	return a != nil && a.OAuthClientID != "" && a.OAuthClientSecret != "" && a.PublicURL != ""
}

func (a *GitHubAuth) enabled() bool { return a.appEnabled() || a.fullEnabled() }

// client returns the credentials for an access kind.
func (a *GitHubAuth) client(access string) (id, secret string) {
	if access == accessFull {
		return a.OAuthClientID, a.OAuthClientSecret
	}
	return a.ClientID, a.ClientSecret
}

type session struct {
	id, login, name, avatar string
	access                  string // accessApp or accessFull
	token, refresh          string
	expires                 time.Time // of the access token (zero = doesn't expire)
	created, seen           time.Time
	mu                      sync.Mutex
}

type sessions struct {
	mu sync.Mutex
	m  map[string]*session
}

const (
	sessionCookie = "cb_session"
	stateCookie   = "cb_oauth_state"
	sessionTTL    = 7 * 24 * time.Hour
)

func randomID(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Server) authRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		cfg := map[string]any{"githubLogin": s.auth.appEnabled(), "githubFullAccess": s.auth.fullEnabled()}
		if s.auth.appEnabled() && s.auth.AppSlug != "" {
			cfg["installUrl"] = fmt.Sprintf("%s/apps/%s/installations/new", s.auth.Web, url.PathEscape(s.auth.AppSlug))
		}
		writeJSON(w, 200, cfg)
	})
	mux.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
		sess := s.session(r)
		if sess == nil {
			writeErr(w, 401, "not signed in")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, map[string]string{"login": sess.login, "name": sess.name, "avatar": sess.avatar, "access": sess.access})
	})
	mux.HandleFunc("GET /auth/github/login", s.login)
	mux.HandleFunc("GET /auth/github/callback", s.callback)
	mux.HandleFunc("POST /auth/logout", func(w http.ResponseWriter, r *http.Request) {
		if !s.sameOrigin(r) {
			writeErr(w, 403, "cross-site request refused")
			return
		}
		if c, err := r.Cookie(sessionCookie); err == nil {
			s.sess.mu.Lock()
			delete(s.sess.m, c.Value)
			s.sess.mu.Unlock()
		}
		http.SetCookie(w, s.cookie(sessionCookie, "", -1))
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /api/github/repos", s.listRepos)
}

func (s *Server) cookie(name, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true,
		Secure: strings.HasPrefix(s.auth.PublicURL, "https://"), SameSite: http.SameSiteLaxMode,
	}
}

// sameOrigin: for cookie-authenticated POSTs, the request must come from this site.
func (s *Server) sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" || s.auth == nil || s.auth.PublicURL == "" {
		return origin == "" // non-browser clients send no Origin
	}
	return strings.EqualFold(strings.TrimRight(origin, "/"), strings.TrimRight(s.auth.PublicURL, "/"))
}

func safeReturn(p string) string {
	if p == "" || !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.Contains(p, "\\") {
		return "/"
	}
	return p
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.auth.enabled() {
		writeErr(w, 404, "GitHub sign-in is not configured on this server")
		return
	}
	access := accessApp
	if r.URL.Query().Get("access") == accessFull || !s.auth.appEnabled() {
		access = accessFull
	}
	if (access == accessFull && !s.auth.fullEnabled()) || (access == accessApp && !s.auth.appEnabled()) {
		writeErr(w, 404, "this kind of GitHub sign-in is not configured on this server")
		return
	}
	state := randomID(16)
	ret := safeReturn(r.URL.Query().Get("return"))
	http.SetCookie(w, s.cookie(stateCookie, state+"|"+access+"|"+url.QueryEscape(ret), 600))
	id, _ := s.auth.client(access)
	q := url.Values{
		"client_id":    {id},
		"redirect_uri": {strings.TrimRight(s.auth.PublicURL, "/") + "/auth/github/callback"},
		"state":        {state},
	}
	if access == accessFull {
		// GitHub has no read-only scope for private repositories: "repo" it is.
		q.Set("scope", "repo read:user")
	}
	http.Redirect(w, r, s.auth.Web+"/login/oauth/authorize?"+q.Encode(), http.StatusFound)
}

func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	if !s.auth.enabled() {
		writeErr(w, 404, "GitHub sign-in is not configured on this server")
		return
	}
	c, err := r.Cookie(stateCookie)
	http.SetCookie(w, s.cookie(stateCookie, "", -1))
	parts := strings.SplitN(func() string {
		if err != nil {
			return ""
		}
		return c.Value
	}(), "|", 3)
	if len(parts) != 3 || parts[0] == "" || parts[0] != r.URL.Query().Get("state") || (parts[1] != accessApp && parts[1] != accessFull) {
		http.Error(w, "Sign-in expired or was started elsewhere. Please try again.", http.StatusBadRequest)
		return
	}
	access := parts[1]
	ret, _ := url.QueryUnescape(parts[2])
	ret = safeReturn(ret)
	code := r.URL.Query().Get("code")
	if code == "" {
		http.Redirect(w, r, ret, http.StatusFound) // the user declined
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	tok, err := s.exchange(ctx, access, url.Values{"code": {code}, "redirect_uri": {strings.TrimRight(s.auth.PublicURL, "/") + "/auth/github/callback"}})
	if err != nil {
		http.Error(w, "GitHub sign-in failed. Please try again.", http.StatusBadGateway)
		return
	}
	var user struct {
		Login     string `json:"login"`
		Name      string `json:"name"`
		AvatarURL string `json:"avatar_url"`
	}
	if err := s.githubJSON(ctx, tok.AccessToken, "/user", &user); err != nil || user.Login == "" {
		http.Error(w, "Could not read your GitHub profile.", http.StatusBadGateway)
		return
	}
	sess := &session{
		id: randomID(32), login: user.Login, name: user.Name, avatar: user.AvatarURL, access: access,
		token: tok.AccessToken, refresh: tok.RefreshToken, created: time.Now(), seen: time.Now(),
	}
	if tok.ExpiresIn > 0 {
		sess.expires = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	s.sess.mu.Lock()
	s.sess.m[sess.id] = sess
	s.sess.mu.Unlock()
	http.SetCookie(w, s.cookie(sessionCookie, sess.id, int(sessionTTL.Seconds())))
	sep := "?"
	if strings.Contains(ret, "?") {
		sep = "&"
	}
	http.Redirect(w, r, ret+sep+"import=1", http.StatusFound)
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	Error        string `json:"error"`
}

func (s *Server) exchange(ctx context.Context, access string, form url.Values) (*tokenResponse, error) {
	id, secret := s.auth.client(access)
	form.Set("client_id", id)
	form.Set("client_secret", secret)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.auth.Web+"/login/oauth/access_token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := s.gh.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var t tokenResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&t); err != nil || t.AccessToken == "" {
		return nil, fmt.Errorf("token exchange failed: %s", t.Error)
	}
	return &t, nil
}

// session returns the signed-in session for a request, refreshing its token if needed.
func (s *Server) session(r *http.Request) *session {
	if !s.auth.enabled() {
		return nil
	}
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil
	}
	s.sess.mu.Lock()
	sess := s.sess.m[c.Value]
	s.sess.mu.Unlock()
	if sess == nil || time.Since(sess.seen) > sessionTTL {
		return nil
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	sess.seen = time.Now()
	if !sess.expires.IsZero() && time.Until(sess.expires) < time.Minute {
		if sess.refresh == "" {
			return nil
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		tok, err := s.exchange(ctx, sess.access, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {sess.refresh}})
		if err != nil {
			return nil
		}
		sess.token, sess.refresh = tok.AccessToken, tok.RefreshToken
		sess.expires = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	return sess
}

func (sess *session) currentToken() string {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return sess.token
}

func (s *Server) githubJSON(ctx context.Context, token, path string, out any) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.auth.API+path, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "codeblocks-server")
	resp, err := s.gh.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return fmt.Errorf("GitHub %s: %d", path, resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}

type repoItem struct {
	FullName      string `json:"fullName"`
	Private       bool   `json:"private"`
	Description   string `json:"description,omitempty"`
	DefaultBranch string `json:"defaultBranch"`
	Language      string `json:"language,omitempty"`
	PushedAt      string `json:"pushedAt,omitempty"`
}

type ghRepo struct {
	FullName      string `json:"full_name"`
	Private       bool   `json:"private"`
	Description   string `json:"description"`
	DefaultBranch string `json:"default_branch"`
	Language      string `json:"language"`
	PushedAt      string `json:"pushed_at"`
}

// listRepos: the repositories the user granted the app (across installations).
func (s *Server) listRepos(w http.ResponseWriter, r *http.Request) {
	sess := s.session(r)
	if sess == nil {
		writeErr(w, 401, "not signed in")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	token := sess.currentToken()
	var inst struct {
		Installations []struct {
			ID int64 `json:"id"`
		} `json:"installations"`
	}
	seen := map[string]bool{}
	var out []repoItem
	add := func(rs []ghRepo) {
		for _, g := range rs {
			if seen[g.FullName] {
				continue
			}
			seen[g.FullName] = true
			out = append(out, repoItem{g.FullName, g.Private, g.Description, g.DefaultBranch, g.Language, g.PushedAt})
		}
	}
	if sess.access == accessFull {
		// Everything the user can read: their own, collaborator and organisation repositories.
		for page := 1; page <= 10; page++ {
			var rs []ghRepo
			if err := s.githubJSON(ctx, token, fmt.Sprintf("/user/repos?affiliation=owner,collaborator,organization_member&sort=pushed&per_page=100&page=%d", page), &rs); err != nil {
				if page == 1 {
					writeErr(w, 502, "could not list your repositories")
					return
				}
				break
			}
			add(rs)
			if len(rs) < 100 {
				break
			}
		}
	} else if err := s.githubJSON(ctx, token, "/user/installations?per_page=100", &inst); err == nil {
		for _, in := range inst.Installations {
			for page := 1; page <= 5; page++ {
				var res struct {
					Repositories []ghRepo `json:"repositories"`
				}
				if err := s.githubJSON(ctx, token, fmt.Sprintf("/user/installations/%d/repositories?per_page=100&page=%d", in.ID, page), &res); err != nil {
					break
				}
				add(res.Repositories)
				if len(res.Repositories) < 100 {
					break
				}
			}
		}
	} else {
		// A classic OAuth app: the user's own repositories.
		var rs []ghRepo
		if err := s.githubJSON(ctx, token, "/user/repos?per_page=100&sort=pushed", &rs); err != nil {
			writeErr(w, 502, "could not list your repositories")
			return
		}
		add(rs)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PushedAt > out[j].PushedAt })
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"repos": out})
}
