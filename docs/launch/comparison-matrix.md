# swarm-gate Comparison Matrix

| Capability | swarm-gate | Single-agent MCP servers | Heavy multi-agent frameworks |
| :--- | :--- | :--- | :--- |
| Root runtime dependencies | 0 external Go deps (optional submodules isolated) | Often Node/Python + many packages | Large dependency trees |
| Multi-agent coordination | Built-in `board` + `worker_pool` with flock locking | None | External broker or in-memory only |
| Local `llama.cpp` fallback | Pure-Go client, `/slots`, chore runner | Rare | Requires extra adapters |
| Security boundary | Jail, git-internal block, deny globs, IP/CIDR allowlist, credential brokering | Basic path checks | Varies |
| Pre-commit verification | Automated `go vet`, `go build`, `go test -race` | Manual | Manual |
| Deployment footprint | Single static binary + distroless Docker + K8s/Helm | Runtime + node_modules/venv | Multi-service stack |
