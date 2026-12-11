// codeblocks-scan reads a repository and writes graph.json for the codeblocks viewer.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime/pprof"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/analyze"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/discover"
)

func main() {
	out := flag.String("o", "graph.json", "output file (- for stdout)")
	name := flag.String("name", "", "graph name (default: the repository folder name)")
	rps := flag.Float64("rps", 10, "requests per second given to each HTTP route entrypoint")
	clientRps := flag.Float64("client-rps", 1, "requests per second given to each client-app action (a function that leads to another service's API)")
	conc := flag.Int("concurrency", 32, "concurrency given to each request handler")
	n := flag.Float64("n", 20, "default input size used to evaluate complexities")
	tests := flag.Bool("include-tests", false, "include test files and directories")
	maxKB := flag.Int64("max-file-kb", 1024, "skip source files larger than this")
	quiet := flag.Bool("q", false, "don't print the summary")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: codeblocks-scan [flags] <repository>\n\nScans Python, Java, C#, C++, JavaScript and TypeScript code and writes graph.json.\n\nFlags:\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	root := flag.Arg(0)
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		fmt.Fprintf(os.Stderr, "codeblocks-scan: %s is not a directory\n", root)
		os.Exit(1)
	}
	abs, _ := filepath.Abs(root)
	if *name == "" {
		*name = filepath.Base(abs)
	}

	// CODEBLOCKS_PROFILE=cpu.out writes a CPU profile, after CODEBLOCKS_PROFILE_SECS
	// seconds (default 60) or at the end, whichever comes first.
	if out := os.Getenv("CODEBLOCKS_PROFILE"); out != "" {
		if f, err := os.Create(out); err == nil {
			pprof.StartCPUProfile(f)
			secs, _ := strconv.Atoi(os.Getenv("CODEBLOCKS_PROFILE_SECS"))
			if secs <= 0 {
				secs = 60
			}
			var once sync.Once
			stop := func() { once.Do(func() { pprof.StopCPUProfile(); f.Close() }) }
			time.AfterFunc(time.Duration(secs)*time.Second, stop)
			defer stop()
		}
	}
	start := time.Now()
	var unreadable []string
	svcs, rootCfg, err := discover.Scan(root, discover.Options{IncludeTests: *tests, MaxFileBytes: *maxKB * 1024, Unreadable: &unreadable})
	if err != nil {
		fmt.Fprintln(os.Stderr, "codeblocks-scan:", err)
		os.Exit(1)
	}
	g, st := analyze.Build(svcs, rootCfg, analyze.Options{Name: *name, EntryRps: *rps, ClientRps: *clientRps, Concurrency: *conc, N: *n})

	data, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "codeblocks-scan:", err)
		os.Exit(1)
	}
	if *out == "-" {
		os.Stdout.Write(append(data, '\n'))
	} else if err := os.WriteFile(*out, append(data, '\n'), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "codeblocks-scan:", err)
		os.Exit(1)
	}
	if len(unreadable) > 0 {
		fmt.Fprintf(os.Stderr, "codeblocks-scan: %d source files could not be read and were left out, e.g. %s\n", len(unreadable), unreadable[0])
		fmt.Fprintln(os.Stderr, "  (OneDrive/iCloud online-only files must be downloaded first: \"Always keep on this device\", or check permissions)")
	}
	if *quiet {
		return
	}
	langs := map[string]int{}
	for _, s := range svcs {
		for _, f := range s.Files {
			langs[f.Lang.DisplayName()]++
		}
	}
	keys := make([]string, 0, len(langs))
	for k := range langs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Fprintf(os.Stderr, "Scanned %d files in %s:", st.Files, time.Since(start).Round(time.Millisecond))
	for _, k := range keys {
		fmt.Fprintf(os.Stderr, " %s %d", k, langs[k])
	}
	fmt.Fprintf(os.Stderr, "\n  %d services, %d functions, %d routes, %d entrypoints, %d links\n", st.Services, st.Functions, st.Routes, st.Entrypoints, st.Edges)
	fmt.Fprintf(os.Stderr, "  calls: %d resolved in the project (%d uncertain), %d to databases/caches/queues/APIs, %d left out (libraries)\n", st.CallsResolved, st.CallsMaybe, st.CallsExternal, st.CallsUnresolved)
	fmt.Fprintf(os.Stderr, "  %d data models, %d model references\n", st.Models, len(g.Refs))
	fmt.Fprintf(os.Stderr, "  %d HTTP wrapper functions found (their callers' URLs are followed)\n", st.Wrappers)
	fmt.Fprintf(os.Stderr, "  %d functions with complexity \"?\" (bound not provable)\n", st.Unknown)
	for _, d := range st.DroppedCycleEdges {
		fmt.Fprintf(os.Stderr, "  dropped %s (it closes a cycle)\n", d)
	}
	if *out != "-" {
		fmt.Fprintf(os.Stderr, "Wrote %s\n", *out)
	}
}
