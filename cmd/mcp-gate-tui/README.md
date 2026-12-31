# mcp-gate-tui (optional companion submodule)

Isolated Go submodule that provides a rich terminal UI built with
`charmbracelet/bubbletea`, `charmbracelet/lipgloss`, and `charmbracelet/bubbles`
(`table`, `viewport`, `textarea`, `spinner`).

It talks to the core `swarm-gate` server solely over HTTP/JSON and SSE
(`/api/status`, `/api/swarm`, `/api/swarm/action`), keeping the root `go.mod`
at zero external dependencies per `docs/optional-deps.md`.

```bash
cd cmd/mcp-gate-tui
go run . -url http://127.0.0.1:8787
```

Removing `cmd/mcp-gate-tui/` leaves the core build and test suite unaffected.
