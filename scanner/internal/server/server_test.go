package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/github"
)

const sha = "0123456789abcdef0123456789abcdef01234567"

type entry struct {
	name, body string
	typ        byte
	link       string
}

func tarball(t *testing.T, entries []entry) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		typ := e.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		h := &tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.body)), Typeflag: typ, Linkname: e.link}
		if typ != tar.TypeReg {
			h.Size = 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// fakeGitHub serves one repository; it records the Authorization headers it sees.
func fakeGitHub(t *testing.T, private bool, archive []byte, auth *[]string, downloads *int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*auth = append(*auth, r.Header.Get("Authorization"))
		switch {
		case r.URL.Path == "/repos/acme/shop":
			if private && r.Header.Get("Authorization") == "" {
				http.Error(w, "not found", 404)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{
				"full_name": "acme/shop", "name": "shop", "private": private, "default_branch": "main",
				"owner": map[string]string{"login": "acme"},
			})
		case r.URL.Path == "/repos/acme/shop/commits/main":
			w.Write([]byte(sha))
		case r.URL.Path == "/repos/acme/shop/tarball/"+sha:
			atomic.AddInt32(downloads, 1)
			w.Write(archive)
		default:
			http.Error(w, "not found", 404)
		}
	}))
}

func newTestServer(t *testing.T, gh *httptest.Server) (*Server, string) {
	cache := t.TempDir()
	c := github.NewClient("")
	c.API = gh.URL
	s := New(Options{
		CacheDir: cache, Workers: 1, ScanTimeout: time.Minute, ScansPerIP: 100, JobTTL: time.Hour,
		Limits: github.Limits{MaxDownload: 10 << 20, MaxFile: 1 << 20, MaxTotal: 50 << 20, MaxFiles: 1000},
	}, c)
	return s, cache
}

func post(t *testing.T, h http.Handler, body string) (int, Job) {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/scans", strings.NewReader(body)))
	var j Job
	json.Unmarshal(rec.Body.Bytes(), &j)
	return rec.Code, j
}

func waitDone(t *testing.T, h http.Handler, id string) Job {
	for i := 0; i < 200; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/scans/"+id, nil))
		var j Job
		json.Unmarshal(rec.Body.Bytes(), &j)
		if j.Status == "done" || j.Status == "error" {
			return j
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("scan did not finish")
	return Job{}
}

func TestScanPublicRepo(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "escaped.py")
	archive := tarball(t, []entry{
		{name: "acme-shop-0123456/requirements.txt", body: "fastapi\n"},
		{name: "acme-shop-0123456/app/main.py", body: "from fastapi import FastAPI\napp = FastAPI()\n\n@app.get('/items')\ndef items():\n    return sorted([3, 1, 2])\n"},
		{name: "acme-shop-0123456/../../escape.py", body: "x = 1\n"},
		{name: "/abs/evil.py", body: "x = 1\n"},
		{name: "acme-shop-0123456/link.py", typ: tar.TypeSymlink, link: outside},
		{name: "acme-shop-0123456/node_modules/lib/index.js", body: "module.exports = 1\n"},
		{name: "acme-shop-0123456/assets/logo.png", body: "PNG"},
		{name: "acme-shop-0123456/big.py", body: strings.Repeat("#", 2<<20)},
	})
	var auth []string
	var downloads int32
	gh := fakeGitHub(t, false, archive, &auth, &downloads)
	defer gh.Close()
	s, cache := newTestServer(t, gh)
	h := s.Handler()

	code, j := post(t, h, `{"repo":"https://github.com/acme/shop"}`)
	if code != 202 || j.ID == "" || j.SHA != sha {
		t.Fatalf("create: %d %+v", code, j)
	}
	j = waitDone(t, h, j.ID)
	if j.Status != "done" {
		t.Fatalf("scan failed: %+v", j)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/scans/"+j.ID+"/graph", nil))
	var g struct {
		Nodes []struct {
			ID   string `json:"id"`
			Src  string `json:"src"`
			Cost *struct {
				Complexity string `json:"complexity"`
			} `json:"cost"`
		} `json:"nodes"`
		Entrypoints []struct{ Name string } `json:"entrypoints"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &g); err != nil {
		t.Fatal(err)
	}
	var srcs []string
	for _, n := range g.Nodes {
		if n.Src != "" {
			srcs = append(srcs, n.Src)
		}
	}
	joined := strings.Join(srcs, " ")
	if !strings.Contains(joined, "app/main.py") {
		t.Errorf("app/main.py should be scanned: %v", srcs)
	}
	for _, bad := range []string{"escape", "evil", "node_modules", "big.py", "link.py"} {
		if strings.Contains(joined, bad) {
			t.Errorf("%s should not have been extracted: %v", bad, srcs)
		}
	}
	if _, err := os.Stat(outside); err == nil {
		t.Error("the symlink was followed")
	}
	for _, n := range g.Nodes {
		if strings.HasPrefix(n.ID, "codeblocks-scan-") {
			t.Errorf("a service is named after the temp folder: %s", n.ID)
		}
	}
	if len(g.Entrypoints) != 1 {
		t.Errorf("want the GET /items route as entrypoint, got %v", g.Entrypoints)
	}

	// Cached: a second request for the same commit doesn't download again.
	if _, err := os.Stat(filepath.Join(cache, "acme", "shop", sha+".json")); err != nil {
		t.Fatalf("graph not cached: %v", err)
	}
	code, j2 := post(t, h, `{"repo":"acme/shop"}`)
	if code != 200 || j2.Status != "done" || atomic.LoadInt32(&downloads) != 1 {
		t.Errorf("second scan should come from the cache: %d %+v downloads=%d", code, j2, downloads)
	}
}

func TestPrivateRepoTokenNotKept(t *testing.T) {
	archive := tarball(t, []entry{{name: "x/main.py", body: "def f():\n    return 1\n"}})
	var auth []string
	var downloads int32
	gh := fakeGitHub(t, true, archive, &auth, &downloads)
	defer gh.Close()
	s, cache := newTestServer(t, gh)
	h := s.Handler()

	if code, _ := post(t, h, `{"repo":"acme/shop"}`); code != 404 {
		t.Errorf("without a token a private repo is not found, got %d", code)
	}
	code, j := post(t, h, `{"repo":"acme/shop","token":"secret-token"}`)
	if code != 202 {
		t.Fatalf("create: %d", code)
	}
	j = waitDone(t, h, j.ID)
	if j.Status != "done" || !j.Private {
		t.Fatalf("scan: %+v", j)
	}
	used := false
	for _, a := range auth {
		if a == "Bearer secret-token" {
			used = true
		}
	}
	if !used {
		t.Error("the token was not sent to GitHub")
	}
	if s.lookup(j.ID).token != "" {
		t.Error("the token is still held after the scan")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/scans/"+j.ID, nil))
	if strings.Contains(rec.Body.String(), "secret-token") {
		t.Error("the token leaked into the job status")
	}
	filepath.Walk(cache, func(p string, info os.FileInfo, err error) error {
		if info != nil && !info.IsDir() {
			t.Errorf("a private graph was written to disk: %s", p)
		}
		return nil
	})
}

func TestBadInput(t *testing.T) {
	var auth []string
	var downloads int32
	gh := fakeGitHub(t, false, nil, &auth, &downloads)
	defer gh.Close()
	s, _ := newTestServer(t, gh)
	h := s.Handler()
	for _, body := range []string{`{"repo":"../../etc"}`, `{"repo":"acme/shop","ref":"a..b"}`, `not json`, `{"repo":"https://evil.com/a/b"}`} {
		if code, _ := post(t, h, body); code != 400 {
			t.Errorf("%s: want 400, got %d", body, code)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/scans/nope/graph", nil))
	if rec.Code != 404 {
		t.Errorf("unknown scan: %d", rec.Code)
	}
}

// A signed-in user's GitHub App token only reaches repositories the app is
// installed on. Another owner's public repository still imports (without the
// token); a private one explains that the owner must install the app.
func TestSignedInRepoWithoutInstall(t *testing.T) {
	archive := tarball(t, []entry{{name: "x/main.py", body: "def f():\n    return 1\n"}})
	for _, private := range []bool{false, true} {
		var auth []string
		var downloads int32
		gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a := r.Header.Get("Authorization")
			auth = append(auth, a)
			if strings.Contains(a, "app-token") || (private && a == "") {
				http.Error(w, "not found", 404) // the app isn't installed on acme
				return
			}
			switch r.URL.Path {
			case "/repos/acme/shop":
				json.NewEncoder(w).Encode(map[string]any{
					"full_name": "acme/shop", "name": "shop", "private": private, "default_branch": "main",
					"owner": map[string]string{"login": "acme"},
				})
			case "/repos/acme/shop/commits/main":
				w.Write([]byte(sha))
			case "/repos/acme/shop/tarball/" + sha:
				atomic.AddInt32(&downloads, 1)
				w.Write(archive)
			default:
				http.Error(w, "not found", 404)
			}
		}))
		s, _ := newTestServer(t, gh)
		s.auth = &GitHubAuth{ClientID: "id", ClientSecret: "secret", AppSlug: "codeblocks-test", PublicURL: "https://cb.example", Web: "https://github.com"}
		s.sess.m["sid"] = &session{id: "sid", login: "collaborator", token: "app-token", created: time.Now(), seen: time.Now()}
		h := s.Handler()

		req := httptest.NewRequest("POST", "/api/scans", strings.NewReader(`{"repo":"acme/shop"}`))
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "sid"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var body map[string]any
		json.Unmarshal(rec.Body.Bytes(), &body)

		if !private {
			if rec.Code != 200 && rec.Code != 202 {
				t.Fatalf("public repository: want it imported without the app token, got %d %v", rec.Code, body)
			}
			if j := waitDone(t, h, body["id"].(string)); j.Status != "done" {
				t.Errorf("public repository: scan %s: %s", j.Status, j.Error)
			}
			continue
		}
		if rec.Code != 404 || body["code"] != "app_not_installed" || body["owner"] != "acme" {
			t.Fatalf("private repository: want app_not_installed for acme, got %d %v", rec.Code, body)
		}
		if body["installUrl"] != "https://github.com/apps/codeblocks-test/installations/new" {
			t.Errorf("install link: %v", body["installUrl"])
		}
		if downloads != 0 {
			t.Errorf("nothing should be downloaded")
		}
		gh.Close()
	}
}
