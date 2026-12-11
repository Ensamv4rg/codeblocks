package server

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/github"
)

func TestGitHubSignIn(t *testing.T) {
	archive := tarball(t, []entry{{name: "x/main.py", body: "def f():\n    return 1\n"}})
	const userToken = "ghu_user_token"
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authed := r.Header.Get("Authorization") == "Bearer "+userToken
		switch {
		case r.URL.Path == "/login/oauth/access_token":
			r.ParseForm()
			if r.Form.Get("code") != "good-code" || r.Form.Get("client_secret") != "secret" {
				json.NewEncoder(w).Encode(map[string]string{"error": "bad_verification_code"})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"access_token": userToken, "refresh_token": "r1", "expires_in": 28800})
		case r.URL.Path == "/user" && authed:
			json.NewEncoder(w).Encode(map[string]string{"login": "octo", "name": "Octo Cat", "avatar_url": "https://avatars.githubusercontent.com/u/1"})
		case r.URL.Path == "/user/installations" && authed:
			json.NewEncoder(w).Encode(map[string]any{"installations": []map[string]int{{"id": 7}}})
		case r.URL.Path == "/user/installations/7/repositories" && authed:
			json.NewEncoder(w).Encode(map[string]any{"repositories": []map[string]any{
				{"full_name": "octo/secret", "private": true, "default_branch": "main", "pushed_at": "2026-12-01T00:00:00Z"},
			}})
		case r.URL.Path == "/repos/octo/secret" && authed:
			json.NewEncoder(w).Encode(map[string]any{"full_name": "octo/secret", "name": "secret", "private": true, "default_branch": "main", "owner": map[string]string{"login": "octo"}})
		case r.URL.Path == "/repos/octo/secret/commits/main" && authed:
			w.Write([]byte(sha))
		case r.URL.Path == "/repos/octo/secret/tarball/"+sha && authed:
			w.Write(archive)
		default:
			http.Error(w, "not found", 404)
		}
	}))
	defer gh.Close()

	c := github.NewClient("")
	c.API = gh.URL
	srv := New(Options{
		CacheDir: t.TempDir(), Workers: 1, ScanTimeout: time.Minute, ScansPerIP: 100, JobTTL: time.Hour,
		Limits: github.Limits{MaxDownload: 10 << 20, MaxFile: 1 << 20, MaxTotal: 50 << 20, MaxFiles: 1000},
		Auth:   &GitHubAuth{ClientID: "cid", ClientSecret: "secret", AppSlug: "codeblocks-test", Web: gh.URL, API: gh.URL},
	}, c)
	site := httptest.NewServer(srv.Handler())
	defer site.Close()
	srv.auth.PublicURL = site.URL

	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	// Config advertises sign-in and the install link.
	var cfg map[string]any
	getJSON(t, browser, site.URL+"/api/config", &cfg)
	if cfg["githubLogin"] != true || !strings.Contains(cfg["installUrl"].(string), "/apps/codeblocks-test/installations/new") {
		t.Fatalf("config: %v", cfg)
	}

	// Login redirects to GitHub with a state, and an open redirect in "return" is neutralised.
	resp, _ := browser.Get(site.URL + "/auth/github/login?return=//evil.example.com")
	loc, _ := url.Parse(resp.Header.Get("Location"))
	if !strings.HasPrefix(loc.String(), gh.URL+"/login/oauth/authorize") || loc.Query().Get("client_id") != "cid" {
		t.Fatalf("login redirect: %s", loc)
	}
	state := loc.Query().Get("state")

	// A forged state is refused.
	resp, _ = browser.Get(site.URL + "/auth/github/callback?code=good-code&state=forged")
	if resp.StatusCode != 400 {
		t.Errorf("forged state: %d", resp.StatusCode)
	}
	// The state cookie was cleared by that attempt: start again.
	resp, _ = browser.Get(site.URL + "/auth/github/login?return=//evil.example.com")
	loc, _ = url.Parse(resp.Header.Get("Location"))
	state = loc.Query().Get("state")
	resp, _ = browser.Get(site.URL + "/auth/github/callback?code=good-code&state=" + state)
	if resp.StatusCode != 302 || resp.Header.Get("Location") != "/?import=1" {
		t.Fatalf("callback: %d -> %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	var me map[string]string
	getJSON(t, browser, site.URL+"/api/me", &me)
	if me["login"] != "octo" {
		t.Fatalf("me: %v", me)
	}
	var repos struct {
		Repos []repoItem `json:"repos"`
	}
	getJSON(t, browser, site.URL+"/api/github/repos", &repos)
	if len(repos.Repos) != 1 || repos.Repos[0].FullName != "octo/secret" || !repos.Repos[0].Private {
		t.Fatalf("repos: %+v", repos)
	}

	// A private scan with no token in the request uses the session's access.
	req, _ := http.NewRequest("POST", site.URL+"/api/scans", strings.NewReader(`{"repo":"octo/secret"}`))
	req.Header.Set("Origin", site.URL)
	resp, err := browser.Do(req)
	if err != nil || resp.StatusCode != 202 {
		t.Fatalf("scan: %v %d", err, resp.StatusCode)
	}
	var job Job
	json.NewDecoder(resp.Body).Decode(&job)
	for i := 0; i < 100 && job.Status != "done" && job.Status != "error"; i++ {
		time.Sleep(50 * time.Millisecond)
		getJSON(t, browser, site.URL+"/api/scans/"+job.ID, &job)
	}
	if job.Status != "done" {
		t.Fatalf("private scan: %+v", job)
	}
	// Someone else (no session) can't read it, even with the id.
	stranger := &http.Client{}
	if r, _ := stranger.Get(site.URL + "/api/scans/" + job.ID + "/graph"); r.StatusCode != 404 {
		t.Errorf("a stranger read a private scan: %d", r.StatusCode)
	}
	if r, _ := browser.Get(site.URL + "/api/scans/" + job.ID + "/graph"); r.StatusCode != 200 {
		t.Errorf("the owner can't read their scan: %d", r.StatusCode)
	}

	// A cross-site POST carrying the cookie is refused.
	req, _ = http.NewRequest("POST", site.URL+"/api/scans", strings.NewReader(`{"repo":"octo/secret"}`))
	req.Header.Set("Origin", "https://evil.example.com")
	if r, _ := browser.Do(req); r.StatusCode != 403 {
		t.Errorf("cross-site scan request: %d", r.StatusCode)
	}

	// Sign out.
	req, _ = http.NewRequest("POST", site.URL+"/auth/logout", nil)
	req.Header.Set("Origin", site.URL)
	browser.Do(req)
	if r, _ := browser.Get(site.URL + "/api/me"); r.StatusCode != 401 {
		t.Errorf("still signed in after logout: %d", r.StatusCode)
	}
}

func getJSON(t *testing.T, c *http.Client, u string, out any) {
	t.Helper()
	resp, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	json.NewDecoder(resp.Body).Decode(out)
}

// Full access: an OAuth App with the repo scope sees every repository the user
// can read, including ones they only collaborate on, where the GitHub App isn't installed.
func TestGitHubFullAccessSignIn(t *testing.T) {
	archive := tarball(t, []entry{{name: "x/main.py", body: "def f():\n    return 1\n"}})
	const fullToken = "gho_full_token"
	var exchangedWith string
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authed := r.Header.Get("Authorization") == "Bearer "+fullToken
		switch {
		case r.URL.Path == "/login/oauth/access_token":
			r.ParseForm()
			exchangedWith = r.Form.Get("client_id")
			if r.Form.Get("code") != "good-code" || r.Form.Get("client_id") != "oauth-id" || r.Form.Get("client_secret") != "oauth-secret" {
				json.NewEncoder(w).Encode(map[string]string{"error": "bad_verification_code"})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"access_token": fullToken}) // OAuth App tokens don't expire
		case r.URL.Path == "/user" && authed:
			json.NewEncoder(w).Encode(map[string]string{"login": "collab"})
		case r.URL.Path == "/user/repos" && authed:
			if !strings.Contains(r.URL.Query().Get("affiliation"), "collaborator") {
				t.Errorf("repositories listed without collaborator ones: %s", r.URL.RawQuery)
			}
			json.NewEncoder(w).Encode([]map[string]any{
				{"full_name": "acme/shop", "private": true, "default_branch": "main", "pushed_at": "2026-12-01T00:00:00Z"},
			})
		case r.URL.Path == "/repos/acme/shop" && authed:
			json.NewEncoder(w).Encode(map[string]any{"full_name": "acme/shop", "name": "shop", "private": true, "default_branch": "main", "owner": map[string]string{"login": "acme"}})
		case r.URL.Path == "/repos/acme/shop/commits/main" && authed:
			w.Write([]byte(sha))
		case r.URL.Path == "/repos/acme/shop/tarball/"+sha && authed:
			w.Write(archive)
		default:
			http.Error(w, "not found", 404)
		}
	}))
	defer gh.Close()

	c := github.NewClient("")
	c.API = gh.URL
	srv := New(Options{
		CacheDir: t.TempDir(), Workers: 1, ScanTimeout: time.Minute, ScansPerIP: 100, JobTTL: time.Hour,
		Limits: github.Limits{MaxDownload: 10 << 20, MaxFile: 1 << 20, MaxTotal: 50 << 20, MaxFiles: 1000},
		Auth: &GitHubAuth{ClientID: "cid", ClientSecret: "secret", AppSlug: "codeblocks-test",
			OAuthClientID: "oauth-id", OAuthClientSecret: "oauth-secret", Web: gh.URL, API: gh.URL},
	}, c)
	site := httptest.NewServer(srv.Handler())
	defer site.Close()
	srv.auth.PublicURL = site.URL
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	var cfg map[string]any
	getJSON(t, browser, site.URL+"/api/config", &cfg)
	if cfg["githubLogin"] != true || cfg["githubFullAccess"] != true {
		t.Fatalf("config should offer both sign-ins: %v", cfg)
	}

	resp, _ := browser.Get(site.URL + "/auth/github/login?access=full&return=/")
	loc, _ := url.Parse(resp.Header.Get("Location"))
	if loc.Query().Get("client_id") != "oauth-id" || !strings.Contains(loc.Query().Get("scope"), "repo") {
		t.Fatalf("full access should use the OAuth App with the repo scope: %s", loc)
	}
	resp, _ = browser.Get(site.URL + "/auth/github/callback?code=good-code&state=" + loc.Query().Get("state"))
	if resp.StatusCode != 302 || exchangedWith != "oauth-id" {
		t.Fatalf("callback: %d, exchanged with %q", resp.StatusCode, exchangedWith)
	}
	var me map[string]string
	getJSON(t, browser, site.URL+"/api/me", &me)
	if me["login"] != "collab" || me["access"] != "full" {
		t.Fatalf("me: %v", me)
	}
	var repos struct {
		Repos []repoItem `json:"repos"`
	}
	getJSON(t, browser, site.URL+"/api/github/repos", &repos)
	if len(repos.Repos) != 1 || repos.Repos[0].FullName != "acme/shop" {
		t.Fatalf("repos: %+v", repos)
	}
	req, _ := http.NewRequest("POST", site.URL+"/api/scans", strings.NewReader(`{"repo":"acme/shop"}`))
	req.Header.Set("Origin", site.URL)
	resp, err := browser.Do(req)
	if err != nil || resp.StatusCode != 202 {
		t.Fatalf("scan of a collaborator repository: %v %d", err, resp.StatusCode)
	}
	var job Job
	json.NewDecoder(resp.Body).Decode(&job)
	for i := 0; i < 100 && job.Status != "done" && job.Status != "error"; i++ {
		time.Sleep(50 * time.Millisecond)
		getJSON(t, browser, site.URL+"/api/scans/"+job.ID, &job)
	}
	if job.Status != "done" {
		t.Fatalf("scan: %+v", job)
	}
}
