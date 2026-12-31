# swarm-gate

**1 static Go binary (~9 MB), 0 external deps — multi-account swarm control plane.**
Turn local repositories, multiple AI accounts (Gemini Web, Gemini API, Claude, Cursor), and local `llama.cpp` fallback workers into one coordinated, security-hardened **agent orchestra**.

> Core binary & module (`mcp-gate`, `go.mod`) keep **zero external Go dependencies** (pure Go 1.24 stdlib). Optional companion modules with third-party libraries live in isolated submodules so removing them never breaks core. See [`docs/optional-deps.md`](docs/optional-deps.md).
>
> *Originally evolved from [`ngxccc/mcp-gate`](https://github.com/ngxccc/mcp-gate); re-architected into a standalone swarm control plane.*

---

## Why swarm-gate

Single-agent MCP bridges waste round-trips and stall whenever one account hits rate limits. **swarm-gate** pairs a low-round-trip, permissioned MCP tool surface with multi-account swarm coordination:

- **27 token-efficient MCP tools** *(14 KiB schema budget)*: batched reads/searches (`read_slices`, `batch_search`, `quick_outline`), atomic multi-file edits (`apply_edits` with `dryRun`/`diff`/`verify`), parallel checks (`run_checks`), RTK-style output compaction (`compactCommandOutput`), `git_commit`, `git_worktree`, `gh_pr`, `patch_rollback`, `board`, and `worker_pool`.
- **Two-tier NAT-style identity (`endpoint:agent`)**: multiplex multiple virtual agents (`fe-1`, `be-1`, `qa-1`, `rev-1`, `leader`) behind one public MCP link (`gem-1:fe-1`, `gem-2:be-1`) with scoped `swmag_...` tokens, `readOnly`/`allowShell` enforcement, and `EndpointNAT` concurrency caps.
- **Built-in atomic coordination (`board` + `worker_pool`)**: cross-process `flock` task queue stored outside the git tree, role inference, rooms/DMs, branch-conflict skipping, `reap` (`dry_run`), auto-archiving JSONL, least-used worker scheduling, and cooldown/pause tracking without requiring vendor quota APIs.
- **Material 3 Expressive (M3E) Orchestra Dashboard**: interactive live Overview diagram (click any node for status & quick actions), auto-discovered agent nodes, real-event packet animation, Scoped Agent Links generator/revoker, and internal `CallInternal` polling that never pollutes Recent Tool Calls.
- **Security by default**: project folder jail, allowlist-only shell (no `/bin/sh -c` unless explicitly enabled), subprocess env scrubbing, OAuth consent gate accepting master or scoped `swmag_...` tokens, `ProxyPool` rotation/cooldown (`SWARM_GATE_PROXIES`), SSRF-safe `fetch_url`, and local-only `git_commit` (never pushes).
- **Pure Go policy**: no external browser automation (Rod/CDP/Playwright) to act on Gemini Web — keep interactions pure Go HTTP/RPC.

### Efficiency & Comparison

| Metric | Raw single-op MCP | swarm-gate | Change |
|---|---|---|---|
| Payload bytes (batched reads/searches) | Baseline | Compacted + batched | **−82.6% bytes** |
| Multi-step workflow round-trips | 9 ops | 2 calls (`batch_search`/`read_slices` + `apply_edits`) | **9 ops → 2 calls** |
| Tool surface schema overhead | Varies | 27 tools | **14 KiB budget** |

| Tool | Runtime / Deps | Multi-Account Swarm | Built-in Task Board | Scoped Agent Tokens | Local Folder Jail |
|---|---|---|---|---|---|
| **swarm-gate** | 1 static Go binary (~9 MB), 0 deps | Yes (`endpoint:agent`, `ProxyPool`) | Yes (`flock`, `worker_pool`) | Yes (`readOnly`/`allowShell`) | Yes (default) |
| **mcp-gate** | Go binary, 0 deps | No (single-host bridge) | No | Master token | Yes |
| **OMA** | Node/Python stack | Partial | Prompt-based | No | Limited |
| **OpenHands** | Python + Docker | Single session | No | No | Container |
| **Aider** | Python CLI | Single user | No | No | Repo root |

---

## Architecture

```mermaid
flowchart LR
    subgraph Clients["AI Accounts & Hosts"]
        G1["Gemini Web Acc #1\n(leader, fe-1, be-1, qa-1)"]
        G2["Gemini Web Acc #2\n(rev-1, ops-1)"]
        IDEs["Local Hosts (stdio / cli)\nagy / omp / Claude / Cursor"]
    end

    G1 -->|"HTTPS + OAuth / swmag_*"| Edge["Cloudflare Tunnel / Tailscale Funnel / Nginx"]
    G2 -->|"HTTPS + OAuth / swmag_*"| Edge
    Edge --> Srv["internal/server\n(MCP JSON-RPC, Auth, OAuth, Admin API)"]
    IDEs -->|"stdio --profile fast"| Reg["internal/tools (27 Tools)"]
    Srv --> Sec["internal/security\n(Auth, Scoped Tokens, EndpointNAT, Jail, Allowlist, SSRF)"]
    Srv --> Reg
    Reg --> Board["board + worker_pool\n(flock, branch guard, patch_rollback, git_worktree)"]
    Srv --> UI["internal/dashboard\n(M3E Overview Diagram, Orchestra, Security)"]
    Srv --> Tel["~/.config/mcp-gate/telemetry.jsonl"]
```

---

## Quick Start

### Build from source

Requires Go `1.24+`. *(Go module and binary name remain `mcp-gate` for compatibility.)*

```bash
git clone https://github.com/Ming2k8-Coder/swarm-gate.git
cd swarm-gate
make build-static     # Static binary -> bin/mcp-gate (CGO_ENABLED=0)
make install-hooks    # Enable CI-parity pre-commit hook (gofmt, secrets, vet, build, test -race)
```

### Run

```bash
# Expose workspace with dashboard + Cloudflare Quick Tunnel
./bin/mcp-gate ./my-project

# Local-only mode (no tunnel, no auto-open browser)
./bin/mcp-gate --no-tunnel --no-open -p 8080 ./my-project

# Multi-workspace with allowlist-gated shell
./bin/mcp-gate --project api=./api --project web=./web --tunnel cloudflare --enable-shell

# Fixed HTTPS URL via Cloudflare Named Tunnel or Tailscale Funnel
./bin/mcp-gate start --cf-tunnel <name> --public-url https://mcp.example.com ./my-project
./bin/mcp-gate start --tunnel funnel ./my-project

# Local host modes (zero tunnel overhead)
./bin/mcp-gate stdio --profile fast ./my-project
./bin/mcp-gate snapshot --project ./my-project --format agy-hook
./bin/mcp-gate init --host agy   # or --host omp
```

### Daemon Lifecycle & Telemetry

```bash
mcp-gate start [options] [dir]   # Run detached (logs -> ~/.config/mcp-gate/mcp-gate.log)
mcp-gate status                  # PID, config, tunnel, workspaces
mcp-gate logs -f -n 100          # Follow recent logs
mcp-gate restart [options] [dir] # Restart cleanly
mcp-gate stop                    # Stop daemon
mcp-gate telemetry [--all --json]# Summarize ~/.config/mcp-gate/telemetry.jsonl
```

---

## Core Tool Surface (27 Tools)

- **Files & Navigation:** `list_directory`, `get_file_info`, `read_file`, `read_slices`, `quick_outline`, `batch_search`.
- **Editing & Refactoring:** `apply_edits`, `ast_edit` *(when `ast-grep` is installed)*, `move_file`, `delete_file`.
- **Git & GitHub:** `git_status`, `git_diff`, `git_commit_context`, `git_commit`, `git_worktree`, `gh_pr` *(plus `gh_comments.go` formatter/parser with trust tiers)*.
- **Swarm & Coordination:** `board` (`status`, `join`, `inbox`, `who`, `health`, `skills`, `archive`, `enqueue`, `next`, `done`, `fail`, `ping`, `say`, `reap`), `worker_pool` (`register`, `list`, `usage`, `pick`, `record`, `cooldown`, `pause`, `resume`, `remove`), `patch_rollback` (`snapshot`, `list`, `rollback`).
- **Execution & Diagnostics:** `execute_command` *(RTK-style `compactCommandOutput`)*, `run_checks`, `manage_job`, `probe_tools`.
- **Workspaces, Skills & Web:** `list_workspaces`, `set_project` *(requires jail disabled)*, `list_skills`, `read_skill`, `fetch_url`.

---

## Direction & Roadmap (13 Milestones, 260 Open Issues)

Track everything on [`Ming2k8-Coder/swarm-gate/issues`](https://github.com/Ming2k8-Coder/swarm-gate/issues) and [`milestones`](https://github.com/Ming2k8-Coder/swarm-gate/milestones) *(20 open issues per milestone)*:

| Milestone | Focus |
| :--- | :--- |
| **`v0.2`** | Scoped auth persistence, `readOnly`/`allowShell` UI, `EndpointNAT`, **Nginx** integration, durable approval gate |
| **`v0.3`** | Orchestra `board` routing/DAG/DLQ/budgets, `worker_pool status`, `gh_comments` wiring, `tunnel`/`dashboard` tests |
| **`v0.4`** | **Gemini Web** pure-Go RPC automation: `VxUbXb` quota, `otAQ7b` models, `ESY5D`, `CNgdBe`, `L5adhe`, `StreamGenerate`, checkpoint/resume |
| **`v0.5`** | Dashboard M3E split `<500L`, SSE stream, Task DAG + Approval Inbox, `Ctrl+K`, task composer, SVG telemetry charts |
| **`v1.0`** | Split oversized Go files (`>500L`), `mcp-gate doctor`, shell completions, refreshed benchmarks, static release workflow |
| **`v1.1`** | Host adapters (Claude, Cursor, Windsurf, Codex, Cline/Roo, Continue, Zed, Goose, OpenHands), cached snapshots, `agent`/`board` CLIs |
| **`v1.2`** | Tunnel watchdog, graceful shutdown, `/healthz` & `/readyz`, `systemd --user`, log rotation, jail deny-globs, Go fuzz tests |
| **`v1.3`** | **Gemini API / AI Studio Bridge**: `generateContent`, Structured Outputs, Interactions + Deep Research, Caching, Batch, Embeddings, Files |
| **`v1.4`** | **Local `llama.cpp` Active Caller** (router mode, `/slots`, `/metrics`, chores) + **Multi-Account Orchestration** (circuit breaker, handoff, fallback) |
| **`v1.5`** | **TUI Controller** (Claude Code / `agy-cli` style, multi-pane, slash commands, live tool/diff/quota panels, SSE) |
| **`v1.6`** | **Optional Companion Modules**: Bubble Tea, Glamour, Fuzzy, Tree-sitter, `modernc.org/sqlite` FTS5, Kooky, Prometheus, `go-gitdiff`, JSON Schema, Cobra |
| **`v1.7`** | **Kubernetes & Cloud-Native Scale**: distroless Dockerfile, Kustomize/Helm, PVC + HA `BoardStore`, `--leader-elect`, KEDA, NetworkPolicy, ServiceMonitor |
| **`v1.8`** | **Agent Harness Architecture & Verification**: hooks (`allow\|deny\|transform`), admission gate, loop guard, Initializer→Executor, Evaluator, ATIF replay, Landlock |

---

## Documentation

- [`docs/adr/0001-swarm-gate-architecture.md`](docs/adr/0001-swarm-gate-architecture.md) — Settled architecture decisions (hard-cut rename, SQLite FTS5 sidecar, scoped link defaults, smoke-swap gate, policies).
- [`docs/swarm-architecture.md`](docs/swarm-architecture.md) — NAT identity, `board`, `worker_pool`, scoped links, Orchestra dashboard, Gemini Web helpers.
- [`docs/research/gemini-web-re-notes.md`](docs/research/gemini-web-re-notes.md) — Verified Gemini Web RPC map (`VxUbXb`, `otAQ7b`, `MaZiqc`, `ESY5D`, `CNgdBe`, `L5adhe`) and DOM permission selectors.
- [`docs/optional-deps.md`](docs/optional-deps.md) — Isolation policy keeping root `go.mod` at zero external dependencies.
- [`docs/benchmarks/baseline.md`](docs/benchmarks/baseline.md) — Reproducible latency and byte-efficiency baselines.

---

## Development, Quality & CI

```bash
make test           # go test -race -count=1 ./...
make vet            # go vet ./...
make lint           # gofmt -l + go vet + golangci-lint (if installed)
make install-hooks  # Enforce CI checks on every local commit (.githooks/pre-commit)
make bench          # Run benchmarks with -benchmem
```

GitHub Actions workflows are **manual-dispatch (`workflow_dispatch`)** to save minutes — local `.githooks/pre-commit` enforces CI parity on every commit:
- **`.github/workflows/ci.yml`** — `Test & Vet`, optional `golangci-lint`, build, race tests, and non-blocking `Refactor Warnings` (`>500` lines).
- **`.github/workflows/codeql.yml`** — Go CodeQL security analysis.
- **`.github/workflows/pr-check.yml`** — PR template bot validating `## Summary`, `## Evidence`, and `## Checklist`.
- Blank issues are disabled via `.github/ISSUE_TEMPLATE/config.yml`; structured Bug & Feature forms are enforced.

---

## Repository Layout

- `cmd/mcp-gate/` — CLI, daemon lifecycle (Unix/Windows), `stdio`, `snapshot`, `init`, `telemetry`.
- `internal/server/` — HTTP/SSE/MCP JSON-RPC server, `auth_middleware.go`, `agent_links_api.go`, `swarm_api.go`, `gemini_api.go`.
- `internal/tools/` — 27 MCP tools (`board`, `workers`, `sandbox_patch`, `worktree`, `gh_pr`, `gh_comments`, `gemini_*`, `compact_output`, files/search/edit/git/shell/LSP/skills).
- `internal/security/` — Master & scoped `swmag_*` tokens, `EndpointNAT`, OAuth store, jail, shell allowlist, SSRF fetch.
- `internal/dashboard/` — Embedded M3E web UI (`index.html`, `style.css`, `app.js`, `app_overview.js`, `app_swarm.js`).
- `internal/config/`, `internal/tunnel/`, `internal/adapters/`, `internal/snapshot/`, `internal/bench/`.

## License

**Source-Available Non-Commercial License** for `swarm-gate` additions/modifications (`Copyright (c) 2026 Ming2k8-Coder`). Original upstream portions from `ngxccc/mcp-gate` remain under the **MIT License**. See [`LICENSE`](LICENSE).
