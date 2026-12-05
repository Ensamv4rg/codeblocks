# codeblocks-scan and codeblocks-server

The Go half of codeblocks:
- **`codeblocks-scan`** reads a repository and writes the `graph.json` the viewer opens.
- **`codeblocks-server`** serves the viewer and scans GitHub repositories on request.

```bash
go build -o codeblocks-scan ./cmd/codeblocks-scan    # needs Go 1.24+ and a C compiler
./codeblocks-scan -o graph.json /path/to/repo
go test ./...
```

- [docs/SETUP.md](../docs/SETUP.md): building, flags, running the server, deployment
- [docs/SCANNER.md](../docs/SCANNER.md): how the analysis works, stage by stage and function by function
