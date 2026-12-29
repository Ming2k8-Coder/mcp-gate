# Optional External Dependencies Policy

The core `mcp-gate` module (`go.mod` at repository root) **must remain zero external Go dependencies** (pure Go stdlib).

Optional features that benefit from third-party libraries (such as a rich Bubble Tea TUI or browser cookie extractors) **must live in isolated submodules** with their own `go.mod`:

```text
mcp-gate/
├── go.mod                 # Core: 0 external dependencies (always builds standalone)
├── cmd/mcp-gate/          # Core CLI/daemon/stdio binary
├── internal/              # Core server, tools, security, board, dashboard
└── cmd/mcp-gate-tui/      # Optional submodule (own go.mod; safe to remove entirely)
    ├── go.mod
    └── main.go
```

## Rules

1. **Core never imports optional submodules.** All integration happens over existing HTTP/JSON (`POST /api/*`, `/api/swarm`, `/mcp`) or CLI interfaces.
2. **Deletion-safe:** Removing any optional submodule directory must leave `go vet ./...`, `go build ./cmd/mcp-gate`, and `go test -race -count=1 ./...` green.
3. **Graceful degradation:** If an optional companion binary (e.g. `mcp-gate-tui` or `ast-grep`) is not installed, core features continue working without error.
