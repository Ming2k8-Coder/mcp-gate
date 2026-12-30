# Kubernetes Deployment

`deployment.yaml` configures zero-downtime rolling updates for `swarm-gate`:

- `strategy.rollingUpdate`: `maxUnavailable: 0`, `maxSurge: 1`
- `lifecycle.preStop`: sleeps `5s` so Service/EndpointSlice removal propagates before `SIGTERM`
- `terminationGracePeriodSeconds: 30`: leaves room for `preStop` (5s) plus `srv.Shutdown(15s)` so active SSE/MCP calls drain cleanly before `SIGKILL`
- Probes: `/readyz` (readiness) and `/healthz` (liveness)
- Security: non-root (`65532`), read-only root filesystem, `ALL` capabilities dropped
