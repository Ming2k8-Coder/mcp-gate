# Research: MCP Tool Benchmark Harness & Payload/Round-Trip Telemetry Baseline (Issue #1)

> **Issue**: `#1` — `perf: add MCP tool benchmark harness and payload/round-trip telemetry baseline`
> **Date**: 2026-12-28
> **Constraints**: Pure Go 1.24 stdlib (`go.mod:3`), zero external Go dependencies, deterministic single-command execution, no `README.md` edits.

---

## 1. Objective & Grounding Summary

Issue `#1` establishes a reproducible benchmark and telemetry baseline before executing downstream optimization issues (`#2` round-trip/payload optimization, `#3` `apply_edits`/`edit_file` accuracy hardening, `#4` `tools/list` schema compaction).

This research investigates three primary sources:
1. **Current `mcp-gate` codebase and git history** (`a1a1097`..`5ed069c`).
2. **`INK-Q/agy-fast` primary documentation and production telemetry issues** (`docs/ANALYSIS_REPORT.md`, `README`, Issues `#59` and `#169`).
3. **Go 1.24 standard library `testing` benchmark capabilities** (`go.dev/doc/go1.24`, `pkg.go.dev/testing`).

---

## 2. Current `mcp-gate` Telemetry & Payload Architecture

### 2.1 Existing Call Telemetry (`internal/tools/registry.go`)

- `CallRecord` (`internal/tools/registry.go:50-58`) currently records:
  - `ts` (RFC3339 UTC), `tool`, `workspace`, `ok`, `ms`, `us`, `detail`.
- `StatsSnapshot` (`internal/tools/registry.go:60-64`) exposes:
  - `totalCalls`, `totalErrors`, and `recentCalls` (capped at the most recent 100 entries in `Registry.record`, `internal/tools/registry.go:364-367`).
- `Registry.Call` (`internal/tools/registry.go:220-273`) measures wall-clock execution time around `tool.Run(ctx, rawArgs)` (`registry.go:260-264`) and calls `r.record(...)` (`registry.go:271`).
  - **Gap 1 — Missing payload metrics**: Neither `len(rawArgs)` (request bytes) nor `len(res)` (response bytes returned to the LLM) is recorded in `CallRecord` or aggregated in `StatsSnapshot`.
  - **Gap 2 — Missing truncation / spill signals**: `Registry.Call` has no awareness of whether `tool.Run` truncated its output.
  - **Gap 3 — Missing per-tool aggregates**: `StatsSnapshot` only tracks global `totalCalls` and `totalErrors`; there is no per-tool breakdown (calls, errors, total/max bytes, truncations).
  - **Gap 4 — Early-rejection blind spots**: Calls rejected before workspace resolution (unknown tool, read-only mode, shell disabled at `registry.go:221-234`) return without calling `r.record(...)`, whereas workspace-resolution failures do call `r.record(...)` (`registry.go:245, 253`).
- **Dashboard compatibility**: `internal/server/server.go:338-360` passes `s.tools.Stats()` into `/api/dashboard`, and `internal/dashboard/app.js:432-440` reads `c.ts`, `c.workspace`, `c.tool`, `c.ok`, `c.ms`/`c.us`, and `c.detail`. Adding new `omitempty` fields to `CallRecord` and `StatsSnapshot` is backwards-compatible with the existing UI.

### 2.2 Current Truncation & Budget Inventory

Audit of all `truncateBytes`, `truncateRunes`, and `maxChars` sites across the repo:

| Tool / Path | Source (`file:line`) | Default Budget | Max / Hard Cap | Truncation Marker |
| :--- | :--- | :--- | :--- | :--- |
| `read_file` | `internal/tools/files.go:149` | `MaxSliceBytes` (`46080`) | `46080` (`files.go:21`) | `\n... [truncated]` |
| `read_files` | `internal/tools/files.go:187` | `MaxSliceBytes` (`46080`) | `46080` (`files.go:21`) | `\n... [truncated]` |
| `read_slices` | `internal/tools/files.go:226-232, 283` | `DefaultSliceBytes` (`8500`) | `20000` | `\n... [truncated]` |
| `batch_search` | `internal/tools/search.go:112-118, 138` | `DefaultSliceBytes` (`8500`) | `20000` (max 20 queries) | `\n... [truncated]` |
| `quick_outline` | `internal/tools/outline.go:145-151, 166` | `8500` | `20000` | `\n... [truncated]` |
| `run_checks` | `internal/tools/shell.go:387-390, 424, 428` | `8000` (per-cmd body `2500`) | **Unclamped** (`a.MaxChars` has no upper cap) | `\n... [truncated]` |
| `execute_command` | `internal/tools/shell.go:331` | `32000` | `32000` | `\n... [truncated]` |
| `apply_edits` verify | `internal/tools/files.go:808` | `4000` (head-only) | `4000` | `\n... [truncated]` |
| `git_status` | `internal/tools/git.go:79` | `16000` | `16000` | `\n... [truncated]` |
| `git_diff` | `internal/tools/git.go:123` | `24000` | `24000` | `\n... [truncated]` |
| `git_commit_context` | `internal/tools/commit.go:257, 790-808` | `24000` (`maxDiffBytes`) | `64000` | `... (truncated)` / `... (truncated; narrow diff or raise maxDiffBytes)` |
| `read_skill` | `internal/tools/skills.go:346-352, 365` | `20000` | `MaxSliceBytes` (`46080`) | `\n... [truncated]` |
| `resources/read` | `internal/server/server.go:912-918` | `MaxSliceBytes` (`46080`) | `46080` | `\n... [truncated]` |

**Key structural observations from this audit:**
1. `truncateBytes(s string, max int) string` (`internal/tools/registry.go:404-413`) returns only a `string` and does not report whether truncation occurred.
2. `git_commit_context` (`internal/tools/commit.go:790-808`) uses its own budgeter (`applyHunkBudget`) with a different truncation suffix (`... (truncated)`), and `search.go:329, 333` truncates individual matching lines via `truncateRunes(..., 200)` (`…`).
3. *Inference*: Relying on string-suffix detection in `Registry.Call` (e.g., `strings.HasSuffix(res, "[truncated]")`) would miss `git_commit_context` and could false-positive when reading source files that literally contain `[truncated]` (such as `registry.go` itself). An explicit signal—such as a per-call telemetry struct attached to `ctx` (updated by `truncateBytes` / `applyHunkBudget`) or a helper returning `(string, bool)`—avoids false positives and captures every truncation path cleanly.
4. `tools/list` (`internal/server/server.go:967-968`) and `tools/call` (`internal/server/server.go:969-990`) add JSON-RPC framing overhead on the wire. Measuring both `Registry.Call` payload bytes and full JSON-RPC wire bytes (`tools/list` + `tools/call`) establishes the baseline needed for both Issue `#2` and Issue `#4`.

### 2.3 Repo History Context

From `git log --oneline`:
- `a1a1097` (`feat: initial mcp-gate v0.1.0`): introduced the initial `agy-fast`-inspired batch tools (`read_slices`, `batch_search`, `quick_outline`, `apply_edits`, `run_checks`) alongside single-op tools (`read_file`, `search_files`, `edit_file`, `execute_command`).
- `1bf6be7`: added `list_skills` / `read_skill` and MCP `resources`/`prompts`.
- `13f60b8`: added `git_commit_context`, `git_commit`, `git_split_commit`.
- `5ed069c`: added explicit `Destructive` flag to `ToolDef`.
- **No benchmark files (`*_bench_test.go` or `Benchmark*` functions) exist anywhere in the repo yet.**

---

## 3. Primary-Source Findings from `INK-Q/agy-fast`

Primary sources inspected:
- `https://github.com/INK-Q/agy-fast` (README)
- `https://github.com/INK-Q/agy-fast/blob/main/docs/ANALYSIS_REPORT.md`
- `https://github.com/INK-Q/agy-fast/issues/59` (v0.3.0 production telemetry feedback)
- `https://github.com/INK-Q/agy-fast/issues/169` (v0.3.4 follow-up telemetry)

### 3.1 Metrics That Drive Real-World Agent Performance

1. **Logical operations packed per call & turns per 10 logical ops**:
   - `agy-fast` found that per-turn TTFT (~6.1s median, 79% of a median turn) dominates wall-clock time, not local tool execution (`docs/ANALYSIS_REPORT.md`).
   - Packing an average of `4.89` logical actions per MCP call cut LLM turns per 10 logical ops by `-33.7%` to `-42.7%` (README; Issue `#59`).
   - **Implication for `mcp-gate`**: Scenario benchmarks must compare *naive single-op* sequences vs *batched* sequences on identical logical tasks and report **tool calls / logical op** (packing ratio) alongside raw latency.
2. **Response byte budget & spill/truncation rate**:
   - In `agy-fast`'s empirical dataset, `read_file` accounted for `81.9%` of tool-returned bytes (`docs/ANALYSIS_REPORT.md`).
   - Enforcing a strict inline UTF-8 cap (`≤8.8 KB`) drove host disk-spill rate to `0%` across 1,876 MCP calls vs `4.68%` baseline (Issue `#59`).
   - **Implication for `mcp-gate`**: Track exact `responseBytes`, `truncated` boolean, and `over8KB` / `overBudget` rate per call and per scenario. Notice `mcp-gate` already uses `DefaultSliceBytes = 8500` (`internal/tools/files.go:20`), closely aligned with `agy-fast`'s `8.8 KB` cap, while `read_file` (`46080`) and `execute_command` (`32000`) are 3.6×–5.4× larger.
3. **Anti-pattern / misuse telemetry**:
   - `agy-fast` Issues `#59` and `#169` tracked two concrete failure modes in real traffic:
     - `run_checks` `outputMode: "full"` overuse (74.7%–90.9% of calls), triggering 45% budget truncations.
     - Single-command wrapping (`len(commands) == 1` in `run_checks`, 22.7%–73.8% of calls).
   - **Implication for `mcp-gate`**: Recording lightweight call-shape counters (e.g., batch size / logical ops per call, `truncated`, `ok`) makes it easy to spot regressions in both synthetic benchmarks and live `/api/dashboard` telemetry.
4. **Tail latency (p50 / p95) and edit failure/retry rate**:
   - Long serial tool phases push inter-turn gaps past 60s, causing prompt-cache miss spikes (`1.4%` → `15.9%–93.8%`, `docs/ANALYSIS_REPORT.md`).
   - `edit_file` fragmentation (`52.5%` same-file splits) and edit retries compound serial turn wait.
   - **Implication for `mcp-gate`**: Report `p50` and `p95` latency (microseconds) plus edit success/failure rate per scenario, not just mean latency.

---

## 4. Go 1.24 Stdlib Benchmark Design

Primary sources:
- Go 1.24 Release Notes (`https://go.dev/doc/go1.24`): introduces `testing.B.Loop()` (`for b.Loop() { ... }`), which is faster, avoids timer reset mistakes, and prevents compiler dead-code elimination of benchmarked calls.
- Go `testing` package (`https://pkg.go.dev/testing`): `b.ReportMetric(n float64, unit string)` emits custom per-op metrics in standard Go benchmark output format, making A/B comparison directly compatible with `benchstat`.

### 4.1 Two Complementary Layers (Zero External Dependencies)

| Layer | Mechanism | What It Measures | Output Format |
| :--- | :--- | :--- | :--- |
| **Micro & Scenario Benchmarks** | `go test -bench=. -benchmem ./internal/tools ./internal/server` using `for b.Loop()` + `b.ReportMetric` | Per-tool and per-scenario `ns/op`, `B/op`, `allocs/op`, plus custom `resp-bytes/op`, `calls/op`, `trunc-rate` | Standard Go benchmark text (`benchstat`-ready) |
| **Deterministic Baseline Report Runner** | `go test -run TestBenchmarkBaseline ./internal/tools` (or `make bench-baseline`) running scripted scenarios N times against an in-memory/tempdir synthetic fixture | Tool calls / turns per task, total response bytes, truncation rate, latency `p50`/`p95` (µs), edit failure/retry rate, `tools/list` schema bytes | Machine-readable JSON + human-readable Markdown table |

*Why both layers?* `testing.B` excels at repeatable CPU/alloc profiling and `benchstat` A/B diffs, but does not natively output `p50`/`p95` percentile distributions or structured JSON/Markdown tables across multi-step scenarios. A small pure-Go scenario runner in `internal/tools` (reusing `Registry.Call` and `Server.Handler`) covers both without adding any third-party dependency.

### 4.2 Recommended Deterministic Scenario Matrix

All scenarios should run against a **self-contained synthetic fixture repo** created in `t.TempDir()` (fixed file tree, fixed file sizes, deterministic Go/TS/JSON files, no network calls, no dependency on the live repo's changing git history):

1. **S1 — Multi-file exploration (Naive vs Batched)**:
   - *Naive*: `list_directory` + 4× `search_files` + 4× `read_file` (9 calls).
   - *Batched*: `batch_search` (4 queries) + `quick_outline` (4 files) + `read_slices` (4 ranges) (3 calls).
   - *Measures*: call count reduction, total response bytes, truncation rate, p50/p95 latency.
2. **S2 — Cross-file multi-hunk refactor (Naive vs Batched)**:
   - *Naive*: 6× `edit_file` across 3 files + `execute_command` (`go test` or deterministic mock/allowlisted check).
   - *Batched*: 1× `apply_edits` (3 files, 6 hunks, `diff: true`).
   - *Measures*: call count, response bytes, edit failure/retry rate (including deliberate drift/mismatch case to baseline Issue `#3`).
3. **S3 — Large-file budget & truncation stress**:
   - Calls `read_file`, `read_slices`, `batch_search`, `quick_outline` against large synthetic files (>60 KB) to measure baseline truncation rates and byte sizes.
4. **S4 — Parallel check execution (Compact vs Full)**:
   - Compares `run_checks` (`outputMode: "compact"` vs `outputMode: "full"`) on deterministic commands (if shell enabled in test config).
5. **S5 — MCP Protocol & Schema Overhead (`internal/server`)**:
   - Calls JSON-RPC `tools/list` and `tools/call` through `Server.Handler()` to record total `tools/list` payload bytes, tool count, and per-tool schema byte sizes (directly feeding Issue `#4`).

---

## 5. Proposed Telemetry Extensions (`internal/tools/registry.go`)

Minimal, backwards-compatible additions to support both live observability and benchmark assertions:

- **`CallRecord` additions** (`internal/tools/registry.go:50-58`):
  - `RequestBytes int` (`json:"reqBytes,omitempty"`)
  - `ResponseBytes int` (`json:"respBytes,omitempty"`)
  - `Truncated bool` (`json:"truncated,omitempty"`)
- **`ToolStats` & `StatsSnapshot` additions** (`internal/tools/registry.go:60-64`):
  - `TotalResponseBytes int64` (`json:"totalRespBytes"`)
  - `TotalTruncated int64` (`json:"totalTruncated"`)
  - `ByTool map[string]ToolStats` (`json:"byTool,omitempty"`) — per-tool calls, errors, total/max response bytes, truncated count.
- **Explicit truncation tracking**:
  - Attach a small `*callMetrics` pointer to `ctx` in `Registry.Call` before invoking `tool.Run(ctx, rawArgs)`, or provide `truncateBytesCtx(ctx, s, max)` / mark truncation explicitly in `truncateBytes` callers + `applyHunkBudget` (`internal/tools/commit.go:790-808`).
  - *Note*: Using a context-attached `*callMetrics` struct lets `Registry.Call` also record `truncated` for `git_commit_context` and `run_checks` without fragile string scanning.

---

## 6. Open Questions (Not Answered by the Record — Resolve in `to-spec`)

1. **Baseline artifact storage**: Should the generated baseline report (`JSON` + `Markdown`) be committed into the repo (e.g., `docs/benchmarks/baseline.json` & `baseline.md`) via a `make bench-baseline` target, or written only to a gitignored/temp path?
2. **Dashboard UI scope**: Should Issue `#1` keep the new `respBytes`/`truncated` fields backend-only (JSON API + Go tests), or also display response size / truncation badges in the `Recent Calls` table in `internal/dashboard/app.js`?
3. **Shell-dependent scenarios in CI/sandbox**: Should `S4` (`run_checks`) use a portable stdlib-safe command (e.g., `go version` / `go test` on a tiny temp package) or be gated when `go` is unavailable?
4. **Early-rejection recording**: Should `Registry.Call` also record rejected calls (read-only mode, shell disabled, unknown tool) in `StatsSnapshot` so failure rates are complete?
