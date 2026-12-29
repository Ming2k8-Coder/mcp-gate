## Summary
- What changed and why?

Relates to: #

## Evidence
- `go vet ./...`:
- `go test -race -count=1 ./...`:

## Checklist
- [ ] Root `go.mod` remains 0 external dependencies (optional deps live in isolated submodules).
- [ ] No secrets, tokens, or cookies committed.
- [ ] Pre-commit checks passed locally.
- [ ] Docs updated if user-facing behavior changed.
