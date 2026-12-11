// codeblocks-server serves the viewer and scans GitHub repositories on request.
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/github"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/server"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "listen address")
	static := flag.String("static", "", "directory with the built viewer (dist/); empty = API only")
	cache := flag.String("cache", "./cache", "directory for cached graphs of public repositories")
	workers := flag.Int("workers", 1, "scans run at the same time")
	timeout := flag.Duration("scan-timeout", 5*time.Minute, "maximum time for one scan")
	maxDL := flag.Int64("max-download-mb", 200, "maximum compressed repository size")
	maxTotal := flag.Int64("max-source-mb", 300, "maximum total size of extracted source files")
	maxFiles := flag.Int("max-files", 20000, "maximum number of source files")
	perIP := flag.Int("scans-per-ip", 20, "new scans per client address per hour (0 = unlimited)")
	trustProxy := flag.Bool("trust-proxy", true, "use X-Forwarded-For from a reverse proxy on localhost")
	flag.Parse()

	if err := os.MkdirAll(*cache, 0o755); err != nil {
		log.Fatalf("cache dir: %v", err)
	}
	// GITHUB_TOKEN raises GitHub's rate limit. Use a token that can only read
	// public repositories: anyone using this server can scan what it can read.
	gh := github.NewClient(os.Getenv("GITHUB_TOKEN"))
	srv := server.New(server.Options{
		StaticDir: *static, CacheDir: *cache, Workers: *workers, ScanTimeout: *timeout,
		Limits: github.Limits{
			MaxDownload: *maxDL << 20, MaxFile: 1 << 20, MaxTotal: *maxTotal << 20, MaxFiles: *maxFiles,
		},
		ScansPerIP: *perIP, JobTTL: time.Hour, TrustProxy: *trustProxy,
		// Sign in with GitHub (a GitHub App's OAuth credentials); off unless set.
		Auth: &server.GitHubAuth{
			ClientID: os.Getenv("GITHUB_CLIENT_ID"), ClientSecret: os.Getenv("GITHUB_CLIENT_SECRET"),
			AppSlug: os.Getenv("GITHUB_APP_SLUG"), PublicURL: os.Getenv("PUBLIC_URL"),
			// Optional: an OAuth App for "access to every repository I can read".
			OAuthClientID: os.Getenv("GITHUB_OAUTH_CLIENT_ID"), OAuthClientSecret: os.Getenv("GITHUB_OAUTH_CLIENT_SECRET"),
		},
	}, gh)

	hs := &http.Server{
		Addr: *addr, Handler: srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute,
	}
	go func() {
		log.Printf("codeblocks-server listening on %s (static: %q, cache: %q)", *addr, *static, *cache)
		if err := hs.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	hs.Shutdown(ctx)
}
