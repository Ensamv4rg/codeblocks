// Package discover finds source files and the services they belong to, and
// parses them in parallel.
package discover

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"

	ts "github.com/tree-sitter/go-tree-sitter"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/extract"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/ir"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/lang"
)

// Service is a deployable unit: a directory with its own build manifest.
type Service struct {
	Name     string
	Dir      string // relative to the repo root ("" = root)
	Language lang.ID
	Files    []*ir.File
	// Manifest and config text, used to tell which database/cache/queue it talks to.
	ConfigText string
}

type Options struct {
	// If set, receives the paths of source files that could not be read
	// (permissions, OneDrive/iCloud online-only placeholders...).
	Unreadable *[]string
	// RootName names the service for files outside any manifest folder
	// (default: the folder's name).
	RootName     string
	IncludeTests bool
	MaxFileBytes int64
}

var skipDirs = map[string]bool{
	"node_modules": true, ".git": true, "dist": true, "build": true, "out": true, "bin": true, "obj": true,
	"target": true, "venv": true, ".venv": true, "env": true, "__pycache__": true, "vendor": true, ".next": true,
	"coverage": true, ".idea": true, ".vscode": true, ".gradle": true, "third_party": true, "external": true,
	"site-packages": true, ".tox": true, ".mypy_cache": true, ".pytest_cache": true, "Pods": true,
}

var flutterPlatforms = map[string]bool{"android": true, "ios": true, "linux": true, "macos": true, "windows": true, "web": true}

var testDirs = map[string]bool{"test": true, "tests": true, "__tests__": true, "spec": true, "testdata": true, "e2e": true, "fixtures": true}

var manifests = []string{
	"package.json", "requirements.txt", "pyproject.toml", "setup.py", "Pipfile", "pom.xml", "build.gradle",
	"build.gradle.kts", "CMakeLists.txt", "go.mod", "Cargo.toml", "meson.build", "pubspec.yaml",
}

var configFiles = []string{
	"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml", ".env.example", ".env.sample",
	"application.properties", "application.yml", "application.yaml", "appsettings.json", "appsettings.Development.json",
	"appsettings.Production.json", "settings.py", "config.py", ".env.local.example", "env.example",
}

// isGenerated: code written by tools, not people - EF Core migrations and model
// snapshots, designer files, *.g.cs. It doesn't run on requests, and a single
// migration snapshot can hold thousands of calls that would only slow the scan.
func isGenerated(rel string) bool {
	base := filepath.Base(rel)
	lower := strings.ToLower(base)
	for _, s := range []string{".designer.cs", ".g.cs", ".g.i.cs", ".generated.cs", "modelsnapshot.cs", ".pb.go", "_pb2.py", ".g.dart", ".freezed.dart"} {
		if strings.HasSuffix(lower, s) {
			return true
		}
	}
	// EF Core migrations: Migrations/20240101120000_AddOrders.cs
	return efMigrationRe.MatchString(base) && strings.Contains(strings.ToLower(filepath.ToSlash(rel)), "migrations/")
}

var efMigrationRe = regexp.MustCompile(`^\d{14}_\w+\.cs$`)

func isTestFile(rel string) bool {
	base := strings.ToLower(filepath.Base(rel))
	for _, p := range []string{"_test.", ".test.", ".spec.", "test_", "tests."} {
		if strings.Contains(base, p) {
			return true
		}
	}
	return strings.HasSuffix(strings.TrimSuffix(base, filepath.Ext(base)), "test") && !strings.HasSuffix(base, "latest")
}

// Scan walks root, groups files into services and parses them.
func Scan(root string, opt Options) ([]*Service, string, error) {
	root, _ = filepath.Abs(root)
	var paths []string
	manifestDirs := map[string]bool{}
	var rootConfig strings.Builder

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			name := d.Name()
			if p != root && (skipDirs[name] || strings.HasPrefix(name, ".") || (!opt.IncludeTests && testDirs[strings.ToLower(name)])) {
				return filepath.SkipDir
			}
			// A Flutter app's platform folders hold generated runner code, not the app.
			if flutterPlatforms[name] {
				if _, err := os.Stat(filepath.Join(filepath.Dir(p), "pubspec.yaml")); err == nil {
					return filepath.SkipDir
				}
			}
			return nil
		}
		name := d.Name()
		for _, m := range manifests {
			if name == m || strings.HasSuffix(name, ".csproj") || strings.HasSuffix(name, ".fsproj") {
				dir := filepath.ToSlash(filepath.Dir(rel))
				if dir == "." {
					dir = ""
				}
				manifestDirs[dir] = true
				break
			}
		}
		for _, c := range configFiles {
			if name == c {
				if b, err := os.ReadFile(p); err == nil && len(b) < 1<<20 {
					rootConfig.Write(b)
					rootConfig.WriteByte('\n')
				}
			}
		}
		if lang.ForPath(p) == "" {
			return nil
		}
		if isGenerated(rel) {
			return nil
		}
		if !opt.IncludeTests && isTestFile(rel) {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Size() > opt.MaxFileBytes {
			return nil
		}
		paths = append(paths, p)
		return nil
	})
	if err != nil {
		return nil, "", err
	}

	// Each file belongs to its nearest manifest directory. The repo root only
	// counts as a service when there is no deeper one.
	dirs := make([]string, 0, len(manifestDirs))
	for d := range manifestDirs {
		if d != "" {
			dirs = append(dirs, d)
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	repoName := filepath.Base(root)
	if opt.RootName != "" {
		repoName = opt.RootName
	}

	files, failed := parseAll(root, paths)
	if opt.Unreadable != nil {
		*opt.Unreadable = failed
	}

	services := map[string]*Service{}
	for _, f := range files {
		dir := ""
		for _, d := range dirs {
			if strings.HasPrefix(f.Rel, d+"/") {
				dir = d
				break
			}
		}
		svc := services[dir]
		if svc == nil {
			name := filepath.Base(dir)
			if dir == "" {
				name = repoName
			}
			svc = &Service{Name: name, Dir: dir}
			services[dir] = svc
		}
		svc.Files = append(svc.Files, f)
	}

	out := make([]*Service, 0, len(services))
	for _, s := range services {
		s.Language = dominantLanguage(s.Files)
		s.ConfigText = readConfig(root, s.Dir)
		sort.Slice(s.Files, func(i, j int) bool { return s.Files[i].Rel < s.Files[j].Rel })
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dir < out[j].Dir })
	return out, rootConfig.String(), nil
}

func dominantLanguage(files []*ir.File) lang.ID {
	count := map[lang.ID]int{}
	best := lang.ID("")
	for _, f := range files {
		count[f.Lang]++
		if count[f.Lang] > count[best] {
			best = f.Lang
		}
	}
	return best
}

func readConfig(root, dir string) string {
	var b strings.Builder
	entries, _ := os.ReadDir(filepath.Join(root, dir))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		keep := strings.HasSuffix(name, ".csproj")
		for _, m := range append(append([]string{}, manifests...), configFiles...) {
			if name == m {
				keep = true
			}
		}
		if keep {
			if data, err := os.ReadFile(filepath.Join(root, dir, name)); err == nil && len(data) < 1<<20 {
				b.Write(data)
				b.WriteByte('\n')
			}
		}
	}
	return b.String()
}

func parseAll(root string, paths []string) ([]*ir.File, []string) {
	jobs := make(chan string)
	results := make(chan *ir.File)
	var mu sync.Mutex
	var failed []string
	var wg sync.WaitGroup
	for i := 0; i < runtime.NumCPU(); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := ts.NewParser()
			defer p.Close()
			for path := range jobs {
				if f := parseOne(p, root, path); f != nil {
					results <- f
				} else {
					mu.Lock()
					failed = append(failed, path)
					mu.Unlock()
				}
			}
		}()
	}
	go func() {
		for _, p := range paths {
			jobs <- p
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()
	var files []*ir.File
	for f := range results {
		files = append(files, f)
	}
	sort.Strings(failed)
	return files, failed
}

func parseOne(p *ts.Parser, root, path string) *ir.File {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	id := lang.ForPath(path)
	if err := p.SetLanguage(lang.Grammar(id, path)); err != nil {
		return nil
	}
	rel, _ := filepath.Rel(root, path)
	f := &ir.File{Path: path, Rel: filepath.ToSlash(rel), Lang: id, Text: string(src)}
	if err := extract.File(p, f, src); err != nil {
		return nil
	}
	return f
}

// Keep reports whether a file at rel (relative, forward slashes) is something
// a scan reads: a source file in a supported language, a build manifest or a
// config file, outside vendored, generated and (unless includeTests) test folders.
func Keep(rel string, size, maxBytes int64, includeTests bool) bool {
	parts := strings.Split(rel, "/")
	for _, d := range parts[:len(parts)-1] {
		if skipDirs[d] || strings.HasPrefix(d, ".") || (!includeTests && testDirs[strings.ToLower(d)]) {
			return false
		}
	}
	name := parts[len(parts)-1]
	if strings.HasSuffix(name, ".csproj") || strings.HasSuffix(name, ".fsproj") {
		return size <= maxBytes
	}
	for _, m := range manifests {
		if name == m {
			return size <= maxBytes
		}
	}
	for _, c := range configFiles {
		if name == c {
			return size <= maxBytes
		}
	}
	if lang.ForPath(name) == "" || size > maxBytes || isGenerated(rel) {
		return false
	}
	return includeTests || !isTestFile(rel)
}
