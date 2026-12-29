# ADR 0001: swarm-gate Core Architecture & Operating Rules

- **Status:** Accepted (`2026-12-29`)
- **Source:** `/grill-me` design interview

## Context

`swarm-gate` (formerly `mcp-gate`, forked from `ngxccc/mcp-gate`) is actively dogfooded to build and coordinate both `alolite` and `swarm-gate` itself. Decisions below eliminate ambiguity across naming, storage, permissions, optional dependencies, and safe self-hosting upgrades.

## Decisions

### 1. Audience & Delivery Priority
- Primary focus for the near term is **personal / small-team power-user workflows** used daily on `alolite` and `swarm-gate`.
- Public launch polish (GIF demo, comparison matrix, `demo` sandbox mode, `install.sh`, `CONTRIBUTING.md`, case study) is deferred to the end of pre-v1 (`#264`–`#269`).

### 2. Hard-Cut Rename to `swarm-gate` (No Runtime Fallback)
- Rename repository (done: `Ming2k8-Coder/swarm-gate`), Go module (`module swarm-gate`), entrypoint (`cmd/swarm-gate`), binary (`swarm-gate`), config directory (`~/.config/swarm-gate/`), and environment variables (`SWARM_GATE_*`) in a single hard-cut without runtime fallback aliases.
- Hard-cut token prefix to **`swmag_...`** and GitHub comment marker to **`<!-- swarm-gate-agent:{...} -->`** (dropping legacy `mcpag_`, `alolite-agent`, and `mcp-gate-agent` parsing).
- Provide a **one-shot migration script** to move existing `~/.config/mcp-gate/` data to `~/.config/swarm-gate/` and update `agy`/`omp` adapters and daemon config.

### 3. Storage & Optional SQLite Sidecar (`cmd/swarm-gate-index`)
- **Core source-of-truth:** JSON files + cross-process `flock` (`board`, `worker_pool`, `agent_links.json`), keeping root `go.mod` at **zero external Go dependencies**.
- **Optional SQLite sidecar (`cmd/swarm-gate-index/go.mod`, `modernc.org/sqlite`, zero CGO):** indexes `board` history/DAG/DLQ, telemetry queries, and **codebase search (`FTS5`)**.
- **Integration contract:** core invokes `swarm-gate-index` via **subprocess JSON** when the binary is present, and **fails open** to `ripgrep` / pure-Go search if missing or errored.

### 4. Scoped Agent Link Defaults & Shell Guardrail
- Newly generated scoped agent links (`swmag_...`) default to **`readOnly = false`, `allowShell = true`** for fast daily workflows (operators tighten per link as needed).
- **Hard shell boundary:** scoped links remain **allowlist-only** by default (no `/bin/sh -c`). Only the **master token** or a link explicitly flagged **`rawShell = true`** may bypass the allowlist.

### 5. Dogfooding Prod Upgrade Gate (`bin/swarm-gate-next`)
Because `swarm-gate` builds the binary that powers its own development:
1. Build candidate binary to **`bin/swarm-gate-next`**.
2. Run mandatory smoke gates:
   - `go vet ./...`
   - `go test -race -count=1 ./...`
   - Live smoke checks against `bin/swarm-gate-next`: `stdio`, `cli board status`, `snapshot`, and `/healthz`.
3. Only after all gates pass: back up the existing binary (`*.prev`) and **atomically swap** into production.

### 6. Standing Policy Constraints
- **Zero external deps in root `go.mod`** (see [`docs/optional-deps.md`](../optional-deps.md)).
- **No external browser automation** (`Rod`/`CDP`/`Playwright`/scripts) to act on Gemini Web — use pure Go HTTP/RPC only.
- **Never push/contribute to `upstream`** (`ngxccc/mcp-gate`).
- **Manual-dispatch GitHub Actions** (`workflow_dispatch`) paired with CI-parity local `.githooks/pre-commit`.

## Planned Execution Order

1. Hard-cut rename (`swarm-gate`, `SWARM_GATE_*`, `swmag_`, `swarm-gate-agent`) + one-shot migration script.
2. Persist `agent_links.json` (`#1`), add `readOnly`/`allowShell`/`rawShell` UI toggles (`#2`), add `/healthz` (`#58`), and add `scripts/swap-prod.sh`.
3. Scaffold isolated `cmd/swarm-gate-index` SQLite FTS5 sidecar (`#87`) for board + codebase search.
4. Proceed through `v0.2` → `v0.3` → `v0.4` → pre-v1 launch polish (`#264`–`#269`).
