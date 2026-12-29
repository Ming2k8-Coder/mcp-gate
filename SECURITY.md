# Security Policy

## Reporting a Vulnerability

Please **do not** open a public issue for security vulnerabilities.

Use **GitHub Private Vulnerability Reporting** (`Security` tab → `Report a vulnerability`) on [`Ming2k8-Coder/swarm-gate`](https://github.com/Ming2k8-Coder/swarm-gate/security).

Include:
- Affected component/file (e.g., `internal/security/jail.go`, `internal/server/auth_middleware.go`)
- Minimal reproduction steps
- Expected vs actual security impact

## Supported Versions

Only the latest commit on `main` receives security fixes.

## Scope & Hygiene

- Never commit `.env`, `cookies*.json`, `session.json`, `*.pem`, `*.key`, or `mcpag_*` tokens.
- Root `go.mod` maintains zero external Go dependencies; optional dependencies live in isolated submodules (`docs/optional-deps.md`).
