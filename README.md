# mcp-gate

Single static Go MCP bridge with batched file/search/edit tools, OAuth consent gate, allowlist-gated shell, HTTPS tunnel integration, and a built-in web dashboard — built with **zero external Go dependencies** (pure Go 1.24 stdlib).

## Why mcp-gate

Remote AI assistants talking to a local codebase usually burn round-trips and context tokens on dozens of tiny file reads, sequential edits, and raw command logs. `mcp-gate` exposes a compact, permissioned tool surface over HTTPS (`cloudflare`, `funnel`, or local-only `none`) designed for low call counts and tight wire budgets:

- **Batched exploration & editing:** `read_slices`, `batch_search`, `quick_outline`, `apply_edits` (atomic multi-file hunks with `dryRun`, `diff`, and `verify`), and `run_checks` (parallel checks with head-tail failure folding).
- **Measured efficiency** *(from `docs/benchmarks/baseline.md`, Go `1.27.5` `linux/amd64`)*:
  - `S1_explore_symbol`: **9 logical ops → 2 calls** (`2.76 KB` response vs `15.82 KB` naive, **−82.6% bytes**).
  - `S2_refactor_batched`: **6 edits → 1 atomic call** (`1.67` calls / 10 ops vs `10.00` naive).
  - `S5` schema budget: **22 tools** exposed in `10.51 KB` (`10,761 B`) total `tools/list` payload.
- **Security by default:** project folder jail (opt-out only with `--dangerously-skip-jail`), master token & OAuth consent gate, read-only mode, allowlist-only shell execution (no `/bin/sh -c` unless `--allow-raw-shell`), subprocess env scrubbing, and SSRF-safe `fetch_url`.
- **Built-in observability & ops:** local web dashboard with sidebar tabs and chip allowlist editor, daemon lifecycle commands (`start`/`stop`/`restart`/`status`/`logs`), JSONL tool-call telemetry summarizer, optional LSP diagnostics, read-only global skills directories, and graceful cancellation via `notifications/cancelled`.

## Architecture

```mermaid
flowchart LR
    Client["MCP Client (Gemini / Claude / etc.)"] -->|HTTPS| Tunnel["Cloudflare Tunnel / Tailscale Funnel / Local"]
    Tunnel --> Server["internal/server (MCP JSON-RPC + OAuth Gate)"]
    Server --> Security["internal/security (Auth, Jail, Allowlist, SSRF Fetch)"]
    Server --> Tools["internal/tools (Files, Search, Edit, Git, Shell, LSP, Skills)"]
    Server --> Dash["internal/dashboard (Local Web UI)"]
    Server --> Tel["~/.config/mcp-gate/telemetry.jsonl"]
```

## Quick Start

### Build from source

Requires Go `1.24+`.

```bash
git clone https://github.com/ngxccc/mcp-gate.git
cd mcp-gate
make build
```

Cross-platform static builds:

```bash
make build-static        # Static binary -> bin/mcp-gate
make build-linux-amd64   # -> dist/mcp-gate-linux-amd64
make build-windows-amd64 # -> dist/mcp-gate-windows-amd64.exe
```

### Run

```bash
# Expose the current project directory with default dashboard + tunnel
./bin/mcp-gate ./my-project

# Local-only mode (no tunnel, no browser auto-open)
./bin/mcp-gate --no-tunnel --no-open -p 8080 ./my-project

# Multi-workspace setup with allowlist-gated shell
./bin/mcp-gate --project api=./api --project web=./web --tunnel cloudflare --enable-shell

# Strict read-only mode
./bin/mcp-gate --read-only --tunnel none ./my-project

# Rotate persisted master token (~/.config/mcp-gate/token)
./bin/mcp-gate --rotate-token ./my-project
```

### Daemon Lifecycle & Telemetry

```bash
mcp-gate start [options] [dir]   # Run detached (logs -> ~/.config/mcp-gate/mcp-gate.log)
mcp-gate status                  # Show daemon status, PID, config, and workspaces
mcp-gate logs -f -n 100          # Follow recent logs
mcp-gate restart [options] [dir] # Restart daemon cleanly
mcp-gate stop                    # Stop background process

mcp-gate telemetry               # Summarize ~/.config/mcp-gate/telemetry.jsonl
mcp-gate telemetry --all --json  # Full machine-readable telemetry summary
```

## CLI Options & Environment Variables

| Flag | Environment Variable | Description |
| :--- | :--- | :--- |
| `-p, --port <port>` | — | Local listen port on `127.0.0.1` (default: `9494`) |
| `--project <spec>` | — | Register workspace (repeatable): `name=/path` or `/path` |
| `--skills-dir <dir>` | — | Add global read-only skills directory (repeatable) |
| `--tunnel <mode>` | `MCP_GATE_TUNNEL` | Tunnel mode: `cloudflare` \| `funnel` \| `none` |
| `--no-tunnel` | — | Local only (shortcut for `--tunnel none`) |
| `--public-url <url>` | `MCP_GATE_PUBLIC_URL` | Fixed HTTPS origin for named tunnels / reverse proxies |
| `--cf-tunnel <name>` | `MCP_GATE_CF_TUNNEL` | Cloudflare Named Tunnel name/ID (requires `--public-url`) |
| — | `MCP_GATE_FUNNEL_HOST` | Override Tailscale Funnel DNS hostname |
| `--no-open` | — | Do not open the dashboard automatically |
| `--telemetry-file <path>` | `MCP_GATE_TELEMETRY_FILE` | JSONL telemetry path (default: `~/.config/mcp-gate/telemetry.jsonl`) |
| `--no-telemetry` | `MCP_GATE_NO_TELEMETRY=1` | Disable JSONL telemetry logging |
| `-t, --token <token>` | `MCP_GATE_TOKEN` | Explicit master token (min 16 chars) |
| `--rotate-token` | — | Generate and persist a new master token |
| `--read-only` | `MCP_GATE_READ_ONLY=1` | Block all file writes and edits |
| `--enable-shell` | `MCP_GATE_ENABLE_SHELL=1` | Enable shell tools in allowlist mode (no `/bin/sh -c`) |
| `--allow-raw-shell` | `MCP_GATE_ALLOW_RAW_SHELL=1` | Allow arbitrary `/bin/sh -c` (requires `--enable-shell`) |
| `--dangerously-skip-jail` | `MCP_GATE_SKIP_JAIL=1` | Disable project folder jail (full filesystem access) |

## Tool Overview

`mcp-gate` exposes **22 tools** organized around low-round-trip workflows:

- **Files & Navigation:** `list_directory`, `get_file_info`, `read_file`, `read_slices` (batched outlines, symbol lookups, and line ranges with next-range hints), `quick_outline`, `batch_search`.
- **Editing & Refactoring:** `apply_edits` (atomic multi-file create/overwrite/hunk edits with `dryRun`, `diff`, and `verify`), `ast_edit`, `move_file`, `delete_file`.
- **Git:** `git_status`, `git_diff`, `git_commit_context`, `git_commit` (single Conventional Commit or dependency-ordered split plan via `commits[]`; never pushes).
- **Execution & Diagnostics:** `execute_command`, `run_checks` (parallel non-interactive checks with compact head-tail failure folding), `manage_job` (background jobs), `probe_tools`.
- **Multi-Agent Coordination:** built-in `board` tool (atomic task queue with cross-process `flock`, role inference, rooms/DMs, `who`, `health`, `skills`, `archive`, branch conflict detection, and `reap` dry-run), `worker_pool` (least-used scheduling + `cooldown`/`pause`), `patch_rollback` (git diff checkpoints & reverse-apply), `git_worktree`, NAT-style `EndpointNAT` (`endpoint:agent`) identity multiplexing, scoped agent link tokens (`mcpag_...`) with generate/copy/revoke endpoints (`/api/agent-links*`), the Orchestra live-flow dashboard (`CallInternal` polling), and Gemini Web helpers (`POST /api/gemini/send`, `DetectGeminiBlocker`, `GeminiAutoAllowJS`). See [`docs/swarm-architecture.md`](docs/swarm-architecture.md).
- **Local Host Modes:** `stdio` (`--profile fast`), direct `cli` invocation, `snapshot` (250 ms fail-open project summary), and `init` with embedded `agy` / `omp` adapter templates.
- **Workspaces, Skills & Web:** `list_workspaces`, `set_project` (requires jail disabled), `list_skills`, `read_skill`, `fetch_url` (SSRF-safe public `https://`, max 300 KB).

## Benchmarks

```bash
make bench           # Run benchmarks with -benchmem
make bench-baseline  # Regenerate docs/benchmarks/baseline.{md,json}
```

| Scenario | Calls | Logical Ops | Calls / 10 Ops | Resp Bytes | P50 (µs) |
| :--- | ---: | ---: | ---: | ---: | ---: |
| `S1_explore_naive` | 9 | 9 | 10.00 | 15,819 | 66 |
| `S1_explore_batched` | 3 | 9 | 3.33 | 10,690 | 248 |
| `S1_explore_symbol` | 2 | 9 | 2.22 | 2,755 | 444 |
| `S2_refactor_naive` | 6 | 6 | 10.00 | 190 | 206 |
| `S2_refactor_batched` | 1 | 6 | 1.67 | 1,134 | 511 |
| `S4_checks_compact` | 1 | 2 | 5.00 | 43 | 214,084 |
| `S4_checks_full` | 1 | 2 | 5.00 | 157 | 221,229 |

Full report: [`docs/benchmarks/baseline.md`](docs/benchmarks/baseline.md).

## Security Model

- **Master token + OAuth consent gate** (`internal/security/auth.go`, `oauth.go`).
- **Workspace jail** (`internal/security/jail.go`) confines file access to registered project roots unless `--dangerously-skip-jail` is explicitly passed.
- **Allowlist shell gate** (`internal/security/shell.go`) restricts `execute_command` to configured executables without invoking a shell interpreter unless `--allow-raw-shell` is enabled; subprocess environments are scrubbed before execution.
- **SSRF-safe fetch** (`internal/security/fetch.go`) permits only public `https://` targets and caps response size at 300 KB.
- **No remote push:** `git_commit` creates local commits only and never runs `git push`.

## Development & CI

```bash
make test   # go test -race -count=1 ./...
make vet    # go vet ./...
```

GitHub Actions (`.github/workflows/ci.yml`) runs on every `push` and `pull_request` to `main`:
- **`Test & Vet`:** `gofmt` check (warning), `go vet ./...`, `go build ./cmd/mcp-gate`, and `go test -race -count=1 ./...`.
- **`Refactor Warnings`:** non-blocking warning annotations and a step summary table for non-test `.go` files exceeding 500 lines.

Repository layout:

- `cmd/mcp-gate/` — CLI, daemon lifecycle (Unix/Windows), and telemetry summary command.
- `internal/server/` — MCP JSON-RPC HTTP server, cancellation, and dashboard integration.
- `internal/tools/` — Batched file, search, outline, AST, edit, git, shell, LSP, and skills tools.
- `internal/security/` — Auth, OAuth consent flow, folder jail, shell allowlist, SSRF fetch.
- `internal/dashboard/` — Embedded web dashboard (`index.html`, `style.css`, `app.js`, icons).
- `internal/config/` — Persisted config, allowlist, workspace, and token management.
- `internal/tunnel/` — Cloudflare Tunnel and Tailscale Funnel integration.
- `internal/bench/` — Reproducible benchmark harness and baseline report generator.

## License

See [`LICENSE`](LICENSE).
