# Swarm & Multi-Agent Architecture

`mcp-gate` supports coordinating multiple AI agents (including multiple Gemini Web accounts and multiple chat sessions sharing one MCP link) with zero external Go dependencies.

## 1. Two-Tier NAT-Style Identity (`endpoint:agent`)

Implemented in `internal/security/endpoint_nat.go`:

- **Public endpoint (`EndpointPolicy`)**: each MCP link/account (e.g. `gem-1`, `gem-2`) defines its own `ReadOnly`, `AllowShell`, `AllowedRoles`, and `MaxAgents` cap (`0` = unlimited).
- **Private virtual agent**: multiple virtual agents (`fe-1`, `be-1`, `qa-1`, `rev-1`) can share one endpoint link using canonical addresses like `gem-1:fe-1` and `gem-1:be-1`.
- **Safe multiplexing**: `EndpointNAT.Admit` enforces `MaxAgents` for new distinct agents while allowing already-active agents to continue seamlessly.

## 2. Atomic Task Queue & Messageboard (`board`)

Implemented in `internal/tools/board.go`, `board_state.go`, `board_extra.go`, and `board_lock_*.go`:

- Stored outside the git tree (`$MCP_GATE_BOARD_DIR` or `~/.config/mcp-gate/board/<workspace>.json`).
- Protected by both an in-process mutex and cross-process `flock` (`.lock` file) + atomic temp-file writes.
- Automatic role inference from agent prefixes (`leader`/`lead-`, `fe-`/`ui-`, `be-`/`rs-`/`rust-`, `qa-`/`ci-`, `rev-`/`review-`, `feat-`, `perf-`/`bench-`, `ops-`).
- Supported actions: `status`, `join`, `inbox`, `who`, `health`, `skills`, `archive`, `enqueue`, `next`, `done`, `fail` (`requeue`), `ping`, `say`, `reap` (`dry_run`).
- `findBranchConflict` skips pending tasks whose `branch` is already claimed by another agent.

## 3. Worker Pool without Quota Polling (`worker_pool`)

Implemented in `internal/tools/workers.go`:

- Tracks per-worker usage from the server side (`calls`, `errors`, `respBytes`, `lastSeenAt`).
- Supports `idle`, `busy`, `cooldown` (TTL auto-expiry), and `paused` states.
- `pick` selects the least-used available worker for a role/area.

## 4. Safe Checkpoints & Isolation

- **`git_worktree`** (`internal/tools/worktree.go`): isolated worktree creation/removal with safe symlink handling and rejection of flag-like refs (`-...`).
- **`patch_rollback`** (`internal/tools/sandbox_patch.go`): saves `git diff --no-ext-diff HEAD` outside the repo and reverse-applies safely via `git apply -R --check` (supports `dry_run: true`).
- **`compactCommandOutput`** (`internal/tools/compact_output.go`): RTK-style ANSI stripping, `\r` frame collapsing, duplicate line folding `(xN)`, and head-tail omission wired into `execute_command`.
- **Optional dependencies policy**: see [`docs/optional-deps.md`](optional-deps.md) — core `go.mod` stays zero external deps; optional tooling lives in isolated submodules.

## 5. Quality Gates & CI

- **`.golangci.yml`** + **`make lint`**: `gofmt -l`, `go vet ./...`, and `golangci-lint` (when installed).
- **`.githooks/pre-commit`** + **`make install-hooks`**: staged `gofmt` check, secret filename guard, and `go vet ./...`.
- **`.github/workflows/ci.yml`**: `Test & Vet` (`go vet`, `golangci-lint` new issues, `go build`, `go test -race -count=1 ./...`) and non-blocking `Refactor Warnings` for non-test `.go` files over 500 lines.

## 6. Scoped Agent Links (`mcpag_...`)

Implemented in `internal/server/agent_links_api.go` and `internal/server/server.go`:

- Per-agent scoped tokens with prefix `mcpag_...` can be generated, copied, and revoked from the Orchestra dashboard without exposing the master token.
- Bound to `security.AgentIdentity` (ID, role, `readOnly`, `allowShell`) across both direct MCP auth and `/oauth/authorize` consent approval.
- Management endpoints:
  - `GET /api/agent-links` — list active scoped agent token entries.
  - `POST /api/agent-links/generate` — create a token (`{ id, role, readOnly, allowShell }`; returns `{ ok, entry, token }`).
  - `POST /api/agent-links/revoke` — revoke by `{ id }` (`{ ok, removed }`).

## 7. Orchestra Dashboard & Gemini Web Helpers

- **Orchestra view (`internal/dashboard/`)**: auto-discovers agent nodes, displays live event packet animation, keeps the discovered agent count on Overview, and uses `CallInternal` (`internal/tools/registry.go`) for `/api/swarm` polling so background refreshes do not pollute Recent Tool Calls.
- **Direct Gemini Web send (`POST /api/gemini/send`)**: implemented in `internal/server/gemini_api.go` and `internal/tools/gemini_send.go` (accepts `{ convId, prompt, cookiePath }`, defaulting to `~/.config/mcp-gate/cookies/gem-1.json`, and exposes a quick Resume control in the dashboard).
- **Tool-permission blocker detection (`internal/tools/gemini_allow.go`)**: provides `DetectGeminiBlocker(text)` (Vietnamese and English prompts) and `GeminiAutoAllowJS` for clicking `"Luôn cho phép"` / `"Always allow"` prompts.

## 8. Gemini Web Quota Notes (`/usage`)

Verified via Firefox DevTools MCP on `https://gemini.google.com/usage` (full findings in [`docs/research/gemini-web-re-notes.md`](research/gemini-web-re-notes.md)):

- Gemini Web renders both the **5-hour rolling limit** (`Mức sử dụng hiện tại`) and the **7-day weekly limit** (`Hạn mức hằng tuần`) along with reset times.
- **`VxUbXb`** is the live quota & refill-timestamp RPC (`[unixSeconds, nanos]` per bucket); **`MaZiqc`** is the unpinned chat-list RPC (alongside `otAQ7b` model catalog, `ESY5D` feature flags, and `CNgdBe` custom Gems).
- Standalone CLI tools using only `__Secure-1PSID` + `__Secure-1PSIDTS` hit `HTTP 401`; scoping cookies to `.google.com` / `gemini.google.com` with `SNlM0e` (`at`) and `X-Same-Domain: 1` returns `HTTP 200`.
- `internal/tools/gemini_usage.go` provides a pure-Go, zero-dependency `parseGeminiUsageText` helper to parse rendered `/usage` text (Vietnamese & English) into structured `GeminiQuota` values, which can be fed into `worker_pool` (`cooldown` / `resume` / `usage`).
