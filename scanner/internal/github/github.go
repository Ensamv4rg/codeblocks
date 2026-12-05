// Package github resolves GitHub repositories and downloads their source,
// keeping only the files a scan reads.
package github

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/discover"
)

type Client struct {
	HTTP *http.Client
	API  string // https://api.github.com
	// ServerToken is used when a request brings no token of its own, to raise
	// GitHub's rate limit. It must only be able to read public repositories.
	ServerToken string
}

func NewClient(serverToken string) *Client {
	return &Client{HTTP: &http.Client{Timeout: 2 * time.Minute}, API: "https://api.github.com", ServerToken: serverToken}
}

type Repo struct {
	Owner, Name string
	FullName    string
	Private     bool
	Ref         string // what was asked for (branch, tag or commit), default branch if empty
	SHA         string // the commit that will be scanned
}

var (
	nameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)
	refRe  = regexp.MustCompile(`^[A-Za-z0-9_./@{}^~-]{1,200}$`)
	urlRe  = regexp.MustCompile(`^(?:https?://)?(?:www\.)?github\.com[/:]([^/\s]+)/([^/\s#?]+?)(?:\.git)?(?:/(?:tree|commit|blob)/([^\s#?]+))?/?(?:[#?].*)?$`)
	sshRe  = regexp.MustCompile(`^git@github\.com:([^/\s]+)/([^/\s]+?)(?:\.git)?$`)
)

// ParseRepo accepts owner/name, a github.com URL (optionally /tree/<ref>) or git@github.com:owner/name.git.
func ParseRepo(s string) (owner, name, ref string, err error) {
	s = strings.TrimSpace(s)
	switch {
	case urlRe.MatchString(s):
		m := urlRe.FindStringSubmatch(s)
		owner, name, ref = m[1], m[2], m[3]
	case sshRe.MatchString(s):
		m := sshRe.FindStringSubmatch(s)
		owner, name = m[1], m[2]
	default:
		parts := strings.Split(strings.Trim(s, "/"), "/")
		if len(parts) != 2 {
			return "", "", "", errors.New(`expected "owner/repository" or a github.com URL`)
		}
		owner, name = parts[0], parts[1]
	}
	name = strings.TrimSuffix(name, ".git")
	if !nameRe.MatchString(owner) || !nameRe.MatchString(name) || owner == ".." || name == ".." {
		return "", "", "", errors.New("that doesn't look like a GitHub owner/repository")
	}
	if ref != "" && !ValidRef(ref) {
		return "", "", "", errors.New("invalid branch, tag or commit")
	}
	return owner, name, ref, nil
}

func ValidRef(ref string) bool { return refRe.MatchString(ref) && !strings.Contains(ref, "..") }

// Error is a GitHub failure with a message fit to show to the user.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

func (c *Client) get(ctx context.Context, url, token, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "codeblocks-server")
	if token == "" {
		token = c.ServerToken
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, &Error{Status: 502, Message: "could not reach GitHub"}
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	switch {
	case resp.StatusCode == 404:
		return nil, &Error{Status: 404, Message: "repository or ref not found (if it is private, add a token that can read it)"}
	case resp.StatusCode == 401:
		return nil, &Error{Status: 401, Message: "GitHub rejected the token"}
	case resp.StatusCode == 403 || resp.StatusCode == 429:
		if resp.Header.Get("X-RateLimit-Remaining") == "0" {
			return nil, &Error{Status: 429, Message: "GitHub's API rate limit was reached; try again later or add a token"}
		}
		return nil, &Error{Status: 403, Message: "GitHub refused access to this repository"}
	case resp.StatusCode == 422:
		return nil, &Error{Status: 404, Message: "branch, tag or commit not found"}
	}
	return nil, &Error{Status: 502, Message: fmt.Sprintf("GitHub returned %d", resp.StatusCode)}
}

// Resolve finds the repository and the commit a ref points to.
func (c *Client) Resolve(ctx context.Context, owner, name, ref, token string) (*Repo, error) {
	resp, err := c.get(ctx, fmt.Sprintf("%s/repos/%s/%s", c.API, owner, name), token, "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	var meta struct {
		FullName      string `json:"full_name"`
		Private       bool   `json:"private"`
		DefaultBranch string `json:"default_branch"`
		Owner         struct {
			Login string `json:"login"`
		} `json:"owner"`
		Name string `json:"name"`
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&meta)
	resp.Body.Close()
	if err != nil {
		return nil, &Error{Status: 502, Message: "unexpected answer from GitHub"}
	}
	r := &Repo{Owner: meta.Owner.Login, Name: meta.Name, FullName: meta.FullName, Private: meta.Private, Ref: ref}
	if r.Ref == "" {
		r.Ref = meta.DefaultBranch
	}
	resp, err = c.get(ctx, fmt.Sprintf("%s/repos/%s/%s/commits/%s", c.API, r.Owner, r.Name, r.Ref), token, "application/vnd.github.sha")
	if err != nil {
		return nil, err
	}
	sha, _ := io.ReadAll(io.LimitReader(resp.Body, 100))
	resp.Body.Close()
	r.SHA = strings.TrimSpace(string(sha))
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(r.SHA) {
		return nil, &Error{Status: 502, Message: "could not resolve the commit"}
	}
	return r, nil
}

type Limits struct {
	MaxDownload int64 // compressed tarball bytes
	MaxFile     int64 // per extracted file
	MaxTotal    int64 // all extracted files
	MaxFiles    int
}

type Extracted struct {
	Files int
	Bytes int64
}

// Download fetches the repository at r.SHA and writes the files a scan needs
// under dest. Nothing from the archive is executed; symlinks and other
// special entries are ignored, and paths are confined to dest.
func (c *Client) Download(ctx context.Context, r *Repo, token, dest string, lim Limits) (Extracted, error) {
	var out Extracted
	resp, err := c.get(ctx, fmt.Sprintf("%s/repos/%s/%s/tarball/%s", c.API, r.Owner, r.Name, r.SHA), token, "application/vnd.github+json")
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	body := &limitedReader{r: resp.Body, left: lim.MaxDownload}
	gz, err := gzip.NewReader(body)
	if err != nil {
		return out, &Error{Status: 502, Message: "the download was not a valid archive"}
	}
	tr := tar.NewReader(gz)
	root, _ := filepath.Abs(dest)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			if body.exceeded {
				return out, &Error{Status: 413, Message: fmt.Sprintf("repository is larger than the %d MB limit", lim.MaxDownload>>20)}
			}
			return out, &Error{Status: 502, Message: "the download was cut short"}
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		// GitHub tarballs have one top-level folder: owner-repo-sha/.
		name := path.Clean(h.Name)
		if i := strings.IndexByte(name, '/'); i >= 0 {
			name = name[i+1:]
		} else {
			continue
		}
		if name == "" || strings.HasPrefix(name, "/") || name == ".." || strings.HasPrefix(name, "../") || strings.Contains(name, "/../") {
			continue
		}
		if !discover.Keep(name, h.Size, lim.MaxFile, false) {
			continue
		}
		if out.Files >= lim.MaxFiles {
			return out, &Error{Status: 413, Message: fmt.Sprintf("repository has more than %d source files", lim.MaxFiles)}
		}
		if out.Bytes+h.Size > lim.MaxTotal {
			return out, &Error{Status: 413, Message: fmt.Sprintf("repository has more than %d MB of source", lim.MaxTotal>>20)}
		}
		target := filepath.Join(root, filepath.FromSlash(name))
		if rel, err := filepath.Rel(root, target); err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return out, err
		}
		f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return out, err
		}
		n, err := io.Copy(f, io.LimitReader(tr, lim.MaxFile))
		f.Close()
		if err != nil {
			return out, &Error{Status: 502, Message: "the download was cut short"}
		}
		out.Files++
		out.Bytes += n
	}
	return out, nil
}

type limitedReader struct {
	r        io.Reader
	left     int64
	exceeded bool
}

func (l *limitedReader) Read(p []byte) (int, error) {
	if l.left <= 0 {
		l.exceeded = true
		return 0, errors.New("download limit exceeded")
	}
	if int64(len(p)) > l.left {
		p = p[:l.left]
	}
	n, err := l.r.Read(p)
	l.left -= int64(n)
	return n, err
}
