## Summary
- What changed and why?

Relates to: #

## Evidence
- `go vet ./...`:
- `go test -race -count=1 ./...`:

## Checklist
- [ ] Any new external dependency in root `go.mod` complies with `docs/standards/security-and-cryptography.md` (actively maintained by the Go team or major ecosystem, minimal transitive footprint, justified over stdlib).
- [ ] No secrets, tokens, or cookies committed.
- [ ] Pre-commit checks passed locally.
- [ ] Docs updated if user-facing behavior changed.
