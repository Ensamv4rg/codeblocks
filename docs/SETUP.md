# Setup: running, building and deploying

codeblocks has three parts, and you can run any of them on its own:

| Part | What it is | Needs |
|---|---|---|
| **Viewer** | the web app (React + TypeScript, built with Vite) | Node.js 20.19+ or 22.12+ |
| **Scanner** | `codeblocks-scan`, a command-line tool that turns a repository into `graph.json` | Go 1.24+ and a C compiler |
| **Server** | `codeblocks-server`, which serves the viewer and scans GitHub repositories on request | the same as the scanner |

## The viewer

```bash
npm install
npm run dev        # http://localhost:5173, reloads as you edit
npm run build      # type-checks, then writes a static site to dist/
npm run preview    # serves dist/ to check the build
```

The built site in `dist/` works from any path, including GitHub Pages, without the server. Without the server, **Import from GitHub** isn't available, but everything else is.

### Opening graphs

- **Open** in the top bar loads a `graph.json` from your computer.
- `?graph=<url>` loads one from a URL. For example, `?graph=examples/polyglot-shop.graph.json` opens the graph the scanner makes from `scanner/testdata/polyglot-shop`.
- Graphs of private code can go in `public/local/`, which git ignores. Open them with `?graph=local/my-project.graph.json`.

In development builds the app's state is available in the browser console as `window.codeblocks` (a zustand store: `getState()`, `setState()`).

## The scanner

The tree-sitter grammars are C code compiled through cgo, so the Go toolchain needs a C compiler:
- **Linux:** `build-essential` or `gcc`
- **macOS:** the Xcode command-line tools
- **Windows:** MinGW-w64, for example from [MSYS2](https://www.msys2.org/) (`pacman -S mingw-w64-ucrt-x86_64-gcc`), with its `bin` folder on `PATH`

The first build compiles the nine grammars and takes a few minutes. Later builds are cached. Go deletes build-cache entries it hasn't used for five days, so a build after a break can take that long again.

The Dart grammar comes from [UserNobody14/tree-sitter-dart](https://github.com/UserNobody14/tree-sitter-dart). Its module file names itself `github.com/tree-sitter/tree-sitter-dart`, so `go.mod` maps that path to the repository with a `replace` line. Use `go mod tidy -e` rather than plain `go mod tidy`: the grammar's own test file imports the repository path, which plain `tidy` rejects.

```bash
cd scanner
go build -o codeblocks-scan ./cmd/codeblocks-scan
./codeblocks-scan -o graph.json /path/to/repo
```

| Flag | Default | Meaning |
|---|---|---|
| `-o` | `graph.json` | output file (`-` for standard output) |
| `-name` | folder name | the graph's name |
| `-rps` | 10 | requests per second given to each HTTP route that nothing in the repository calls |
| `-client-rps` | 1 | requests per second given to each client-app action |
| `-concurrency` | 32 | concurrency given to each request handler |
| `-n` | 20 | default input size for evaluating complexities |
| `-include-tests` | off | include test files and folders |
| `-max-file-kb` | 1024 | skip source files larger than this |
| `-q` | off | don't print the summary |

The summary says how many files were read, how many calls were resolved, and what was left out. It also warns about files it couldn't read. OneDrive and iCloud "online-only" files can't be read until they are downloaded ("Always keep on this device").

Set `CODEBLOCKS_TRACE_URLS=1` to print every step of resolving an HTTP call's URL. To find out where a slow scan spends its time, set `CODEBLOCKS_PROFILE=cpu.out` (and optionally `CODEBLOCKS_PROFILE_SECS`, default 60). The profile is written after that many seconds, or at the end; read it with `go tool pprof -top -cum codeblocks-scan cpu.out`.

Generated code is skipped:
- EF Core migrations (`Migrations/20240101120000_X.cs`) and model snapshots
- `*.Designer.cs`, `*.g.cs`, `*.pb.go`, `*.g.dart`, `*.freezed.dart`

It doesn't run on requests, and one migration snapshot can hold thousands of calls.

### Development tools

```bash
go run ./cmd/tsdump  path/to/file.py   # the tree-sitter syntax tree of a file
go run ./cmd/irdump  path/to/repo      # what the extractor records, file by file
go test ./...                          # the scanner and server tests
```

`scanner/testdata/` holds the example systems the tests scan. See [SCANNER.md](SCANNER.md) for what each one covers.

## The server

```bash
npm run build
cd scanner
go run ./cmd/codeblocks-server -static ../dist   # http://127.0.0.1:8090
```

For development, run `npm run dev` alongside it: Vite proxies `/api` and `/auth` to port 8090.

| Flag | Default | Meaning |
|---|---|---|
| `-addr` | `127.0.0.1:8090` | listen address |
| `-static` | none | the built viewer (`dist/`); without it the server only answers the API |
| `-cache` | `./cache` | where graphs of public repositories are cached, per commit |
| `-workers` | 1 | scans that run at the same time |
| `-scan-timeout` | 5m | maximum time for one scan |
| `-max-download-mb` | 200 | maximum compressed repository size |
| `-max-source-mb` | 300 | maximum total size of the source files kept |
| `-max-files` | 20000 | maximum number of source files |
| `-scans-per-ip` | 20 | new scans per client address per hour (0 = unlimited) |
| `-trust-proxy` | true | read the client address from `X-Forwarded-For` set by a reverse proxy on localhost |

| Environment variable | Meaning |
|---|---|
| `GITHUB_TOKEN` | raises GitHub's rate limit for downloads. Give it access to **public repositories only**: anyone using the site can scan whatever it can read. |
| `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET`, `GITHUB_APP_SLUG` | turn on **Sign in with GitHub** (see below) |
| `GITHUB_OAUTH_CLIENT_ID`, `GITHUB_OAUTH_CLIENT_SECRET` | optional: turn on **Sign in with access to all your repositories** (see below) |
| `PUBLIC_URL` | the site's public address, used for the sign-in callback |

The server downloads only source, manifest and config files from GitHub's tarball, and never runs anything from the repository. Graphs of public repositories are cached per commit. Private scans stay in memory for an hour and can only be read by the session that started them.

### Sign in with GitHub

People can sign in and pick from their repositories, private ones included, without creating tokens. This works through a GitHub App, which only sees the repositories each person chooses, with read-only access.

1. Create a GitHub App at https://github.com/settings/apps/new:
   - **Homepage URL:** your site, for example `https://codeblocks.example.com`
   - **Callback URL:** `https://codeblocks.example.com/auth/github/callback`
   - **Request user authorization (OAuth) during installation:** on
   - **Webhook:** off
   - **Repository permissions:** Contents: Read-only (Metadata: Read-only is added automatically)
   - **Where can this GitHub App be installed:** any account
2. On the app's page, copy the **Client ID**, generate a **client secret**, and note the app's URL name (the slug, from `github.com/apps/<slug>`).
3. Give them to the server as environment variables. With the deploy scripts below, put them in `/etc/codeblocks.env` and run `sudo systemctl restart codeblocks`:
   ```
   GITHUB_CLIENT_ID=...
   GITHUB_CLIENT_SECRET=...
   GITHUB_APP_SLUG=...
   ```

User tokens are kept in server memory only, never written to disk or logs, and refreshed when they expire.

A GitHub App's user token only reaches repositories where the app is installed. A collaborator with read access to someone else's private repository can't import it until an owner installs the app there, with that repository selected. The server then answers with an `app_not_installed` error and the install link, and the dialog offers the token route instead:
- **Fine-grained token:** works for your own repositories and for organisations that allow them.
- **Classic token with the `repo` scope:** needed for another person's personal repository.

Public repositories that the app token can't see are fetched without it.

### Sign in with access to all your repositories (optional)

A second sign-in button can reach every repository a person can read, including ones they only collaborate on, with no installs. It goes through a GitHub **OAuth App** instead of the GitHub App.

**The trade-off:** GitHub's only OAuth permission covering private repositories is `repo`, which also allows writing. The consent screen says so, and so does the button's description. codeblocks only reads, and keeps the token in memory. If the trade-off is acceptable:

1. Create an OAuth App at https://github.com/settings/applications/new:
   - **Homepage URL:** your site
   - **Authorization callback URL:** `https://<your site>/auth/github/callback` (the same callback as the GitHub App)
2. Copy its **Client ID**, and generate a **client secret**.
3. Add them to `/etc/codeblocks.env`, then run `sudo systemctl restart codeblocks`:
   ```
   GITHUB_OAUTH_CLIENT_ID=...
   GITHUB_OAUTH_CLIENT_SECRET=...
   ```

Both sign-ins can be on at once. Each session remembers which one it used. Full-access sessions list repositories from `/user/repos` (owned, collaborator and organisation ones) instead of the GitHub App's installations.

## Deploying

`deploy/deploy.sh` deploys to an Ubuntu server over SSH. It works from Linux, macOS, and from Windows through Git Bash.

```bash
cp deploy/.env.example deploy/.env   # set DEPLOY_HOST and DEPLOY_KEY (git ignores this file)
bash deploy/deploy.sh
```

| Setting in `deploy/.env` | Meaning |
|---|---|
| `DEPLOY_HOST` | `user@host` to connect to |
| `DEPLOY_KEY` | path to the SSH private key |
| `DEPLOY_DOMAIN` | optional domain for the site. Without it the site is `codeblocks.<ip-with-dashes>.sslip.io`, which needs no DNS setup. |
| `DEPLOY_PORT` | optional local port for the service (default 8090) |

The script builds the viewer locally, uploads it with the server source, and runs `deploy/install.sh` on the server with sudo. The installer:
- installs Go if it is missing, checking the download against go.dev's published checksum
- builds the server on the machine itself, so ARM and x86 both work
- installs the `codeblocks` systemd service, running as an unprivileged user on `127.0.0.1:8090` (`deploy/codeblocks.service`)
- sets `PUBLIC_URL` in `/etc/codeblocks.env`. Other settings, such as the GitHub ones, go in the same file.
- if Caddy is installed, adds a site with automatic HTTPS in `/etc/caddy/codeblocks.caddy`. It validates the Caddy configuration first and rolls back if it doesn't validate.

After a deploy that changes the scanner, clear the cache so public repositories are scanned again:

```bash
ssh -i <key> <host> 'sudo find /var/lib/codeblocks/cache -name "*.json" -delete'
```

Logs: `journalctl -u codeblocks -f`.
