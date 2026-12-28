# mcp-gate

Single static Go binary (pure stdlib, zero external Go dependencies) that bridges a local project folder to web AI clients (Gemini Web, Claude Web, ChatGPT) over MCP through a Cloudflare quick tunnel (or Tailscale Funnel), with a local web dashboard, batched file/search/edit tools, and allowlist-gated shell execution.

## Version

`v0.1.0`

## Layout

```
cmd/mcp-gate/               CLI parser, launcher, PID management, signal cleanup
internal/config/            Flags, persistent config (~/.mcp-gate/), atomic writes
internal/security/          Path jail, constant-time auth, OAuth consent gate, IP-pinned HTTPS fetch, shell allowlist
internal/tools/             Batched file/search/outline/edit/git/shell/probe/network MCP tools
internal/tunnel/            Cloudflare quick tunnel (PATH-first), Tailscale Funnel, local-only mode
internal/server/            HTTP server, Streamable HTTP /mcp, legacy SSE /sse+/messages, OAuth routes, admin API
internal/dashboard/         Embedded web dashboard (live call log, allowlist editor, OAuth revocation)
```

## Build

```sh
make build-static   # outputs bin/mcp-gate (CGO_ENABLED=0)
make test           # go test -race -count=1 ./...
make vet            # go vet ./...
```

Cross-compile:

```sh
make build-linux-amd64
make build-windows-amd64
```

## Run

```sh
# Cloudflare quick tunnel (uses system `cloudflared` on PATH)
./bin/mcp-gate /path/to/your/project

# Local only (or explicit tunnel mode: cloudflare | funnel | none)
./bin/mcp-gate --no-tunnel /path/to/your/project
./bin/mcp-gate --tunnel funnel /path/to/your/project

# Start with shell tools enabled in allowlist mode (no /bin/sh -c)
./bin/mcp-gate --enable-shell /path/to/your/project

# Rotate master token or print all CLI flags/env vars
./bin/mcp-gate --rotate-token /path/to/your/project
./bin/mcp-gate --help
```

The local dashboard opens at `http://127.0.0.1:9494/` without putting the master token in the browser URL. The master token is stored in `~/.mcp-gate/token` (`0600`).

## Tools

- **Files & batching:** `read_file` (`startLine`/`endLine`), `read_files`, `read_slices` (multi-file ranges + inline outlines), `write_file`, `write_files`, `edit_file`, `apply_edits` (multi-file hunks, `dryRun`, `bestEffort`, atomic write, optional `verify` gated by shell), `list_directory`, `get_file_info`
- **Search & outline:** `search_files`, `batch_search` (`text`, `regex`, `glob`, `fuzzy`, read-only `git`; uses `rg --no-config` when available with output byte budget), `quick_outline` (Go, JS/TS, Rust, Python, HTML, CSS, MD, JSON, YAML)
- **Git (read-only safe argv):** `git_status`, `git_diff` (`GIT_CEILING_DIRECTORIES` set when jailed)
- **Shell & diagnostics:** `probe_tools` (always available read-only check of OS/arch and tools on `PATH`; never leaks env vars), `execute_command`, `run_checks` (parallel checks with compact/full output), `start_job`, `job_status`, `stop_job`, `list_jobs`
- **Network & workspace:** `fetch_url` (HTTPS only, fail-closed DNS, IP-pinned dialing, max 5 hops, 300 KB cap), `get_current_project`, `set_project` (hidden while folder jail is enabled)

## Security model

1. **OAuth consent gate (fail-closed):** `GET /oauth/authorize` renders a consent form requiring the **Master Token** (`~/.mcp-gate/token`) before issuing a single-use PKCE (`S256`) authorization code. Refresh tokens rotate on use; registered clients can be revoked from the dashboard.
2. **Allowlist command execution (no `/bin/sh -c` by default):** Shell tools are OFF by default. When enabled, commands are parsed directly into argv and checked against base executable names on the dashboard allowlist (blocking shell metacharacters, explicit paths, `git -c`, `rg --pre`, `find -exec`). Interpreters (`python3`, `node`) and build tools (`go`, `make`, `cargo`) can execute repository code — only enable shell for trusted sessions/repos. Raw `/bin/sh -c` requires explicit `--allow-raw-shell` or the dashboard toggle.
3. **Path jail:** Resolves symlinks through the closest existing ancestor (blocking escapes even for files that do not exist yet). Blocks writes to `.git/config`, `.git/config.worktree`, `.git/hooks/*`, `.git/info/attributes`, `.gitmodules`, and `.gitattributes` while raw shell is disabled.
4. **IP-pinned HTTPS fetch:** DNS errors reject immediately (fail-closed), private/loopback/link-local/CGNAT/reserved IPv4 & IPv6 ranges are blocked, each redirect hop is re-validated, and the resolved IP is pinned in `DialContext`.
5. **Process safety:** PID file (`~/.mcp-gate/mcp-gate.pid`) with `/proc/<pid>/cmdline` check before stopping an older instance; kills full process groups (`Setpgid` / `kill(-pid)`) on timeout or job stop.
6. **Dashboard isolation:** Loopback `Host` check + proxy header rejection + per-process `X-MCP-Gate-Admin` secret + `Cache-Control: no-store`.

## Connecting Gemini Web

1. Run `./bin/mcp-gate /path/to/project`.
2. Open `http://127.0.0.1:9494/` and click **Copy Link** to copy `https://<random>.trycloudflare.com/mcp/<token>`.
3. Add it as a custom connector at `https://gemini.google.com/customize/connectors`.
   - If Gemini Web triggers OAuth discovery, it will open `/oauth/authorize` where you paste your **Master Token** (click **Copy Token** on the dashboard, or read `~/.mcp-gate/token`).
   - Note: Cloudflare quick tunnel URLs change on every restart and some AI providers intermittently hit Cloudflare bot protection.
