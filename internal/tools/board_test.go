package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestBoardQueueLifecycle(t *testing.T) {
	t.Setenv("SWARM_GATE_BOARD_DIR", t.TempDir())
	reg, _, _ := newTestRegistry(t)
	call := func(payload map[string]any) string {
		t.Helper()
		raw, _ := json.Marshal(payload)
		out, err := reg.Call(context.Background(), "board", raw)
		if err != nil {
			t.Fatalf("board %v failed: %v", payload["action"], err)
		}
		return out
	}

	call(map[string]any{"action": "enqueue", "task": "ui-foo", "area": "ui", "priority": 10})
	call(map[string]any{"action": "enqueue", "task": "rs-bar", "area": "rust", "priority": 20})

	// fe-1 auto-filters to area=ui.
	picked := call(map[string]any{"action": "next", "agent": "fe-1", "wait_sec": 0})
	if !strings.Contains(picked, "ui-foo") {
		t.Fatalf("expected fe-1 to pick ui-foo, got: %s", picked)
	}
	// fe-2 should see empty for ui while ui-foo is claimed.
	empty := call(map[string]any{"action": "next", "agent": "fe-2", "wait_sec": 0})
	if !strings.Contains(empty, `"empty"`) {
		t.Fatalf("expected empty for fe-2, got: %s", empty)
	}

	call(map[string]any{"action": "ping", "agent": "fe-1", "note": "running checks"})
	call(map[string]any{"action": "say", "agent": "fe-1", "room": "ui", "note": "PR ready"})
	call(map[string]any{"action": "done", "agent": "fe-1", "task": "ui-foo", "pr": "123", "note": "merged soon"})

	st := call(map[string]any{"action": "status"})
	if !strings.Contains(st, `"done": 1`) || !strings.Contains(st, `"pending": 1`) {
		t.Fatalf("unexpected board status: %s", st)
	}
}

func TestBoardJoinInboxWho(t *testing.T) {
	t.Setenv("SWARM_GATE_BOARD_DIR", t.TempDir())
	reg, _, _ := newTestRegistry(t)
	call := func(payload map[string]any) string {
		t.Helper()
		raw, _ := json.Marshal(payload)
		out, err := reg.Call(context.Background(), "board", raw)
		if err != nil {
			t.Fatalf("board %v failed: %v", payload["action"], err)
		}
		return out
	}

	call(map[string]any{"action": "enqueue", "task": "ui-header", "area": "ui", "priority": 10})
	call(map[string]any{"action": "next", "agent": "fe-1", "wait_sec": 0})
	call(map[string]any{"action": "say", "agent": "leader", "room": "rust", "to": "fe-1", "note": "sync with @fe-1"})
	call(map[string]any{"action": "say", "agent": "be-1", "room": "rust", "note": "cargo clippy green"})

	joined := call(map[string]any{"action": "join", "agent": "fe-1"})
	if !strings.Contains(joined, `"role": "fe"`) || !strings.Contains(joined, "ui-header") {
		t.Fatalf("unexpected join output: %s", joined)
	}

	who := call(map[string]any{"action": "who"})
	if !strings.Contains(who, "fe-1") || !strings.Contains(who, "ui-header") {
		t.Fatalf("unexpected who output: %s", who)
	}

	inbox := call(map[string]any{"action": "inbox", "agent": "fe-1"})
	if !strings.Contains(inbox, "sync with @fe-1") {
		t.Fatalf("expected DM in fe-1 inbox, got: %s", inbox)
	}
	if strings.Contains(inbox, "cargo clippy green") {
		t.Fatalf("did not expect unrelated rust room message in fe-1 inbox, got: %s", inbox)
	}
}

func TestBoardHealthSkillsArchiveAndBranchConflict(t *testing.T) {
	t.Setenv("SWARM_GATE_BOARD_DIR", t.TempDir())
	reg, _, _ := newTestRegistry(t)
	call := func(payload map[string]any) string {
		t.Helper()
		raw, _ := json.Marshal(payload)
		out, err := reg.Call(context.Background(), "board", raw)
		if err != nil {
			t.Fatalf("board %v failed: %v", payload["action"], err)
		}
		return out
	}

	// Branch conflict: fe-1 claims t1 on feat/shared; fe-2 must skip t2 on same branch.
	call(map[string]any{"action": "enqueue", "task": "t1", "area": "ui", "branch": "feat/shared", "priority": 1})
	call(map[string]any{"action": "enqueue", "task": "t2", "area": "ui", "branch": "feat/shared", "priority": 2})
	picked1 := call(map[string]any{"action": "next", "agent": "fe-1", "wait_sec": 0})
	if !strings.Contains(picked1, `"t1"`) {
		t.Fatalf("expected fe-1 to claim t1, got: %s", picked1)
	}
	picked2 := call(map[string]any{"action": "next", "agent": "fe-2", "wait_sec": 0})
	if !strings.Contains(picked2, `"empty"`) {
		t.Fatalf("expected fe-2 to skip conflicting branch and get empty, got: %s", picked2)
	}

	// Health & skills.
	health := call(map[string]any{"action": "health"})
	if !strings.Contains(health, `"claimed": 1`) || !strings.Contains(health, `"t1"`) {
		t.Fatalf("unexpected health output: %s", health)
	}
	if !strings.Contains(health, `"disk_free_bytes"`) || !strings.Contains(health, `"disk_free_gb"`) {
		t.Fatalf("expected disk free fields in health output: %s", health)
	}
	skills := call(map[string]any{"action": "skills", "topic": "rust"})
	if !strings.Contains(skills, "clippy") {
		t.Fatalf("unexpected skills output: %s", skills)
	}

	// Done + archive keeping 1.
	call(map[string]any{"action": "done", "agent": "fe-1", "task": "t1"})
	call(map[string]any{"action": "next", "agent": "fe-2", "wait_sec": 0})
	call(map[string]any{"action": "done", "agent": "fe-2", "task": "t2"})
	arch := call(map[string]any{"action": "archive", "keep": 1})
	if !strings.Contains(arch, `"archived":1`) {
		t.Fatalf("expected 1 archived task, got: %s", arch)
	}
}

func TestBoardStrictRoutingPruneAndBranchLockCount(t *testing.T) {
	t.Setenv("SWARM_GATE_BOARD_DIR", t.TempDir())
	reg, _, _ := newTestRegistry(t)
	call := func(payload map[string]any) string {
		t.Helper()
		raw, _ := json.Marshal(payload)
		out, err := reg.Call(context.Background(), "board", raw)
		if err != nil {
			t.Fatalf("board %v failed: %v", payload["action"], err)
		}
		return out
	}

	call(map[string]any{"action": "enqueue", "task": "go-t1", "area": "go", "branch": "feat/API", "priority": 1})
	call(map[string]any{"action": "enqueue", "task": "go-t2", "area": "go", "branch": "feat/api", "priority": 2})
	call(map[string]any{"action": "enqueue", "task": "doc-t1", "area": "docs", "priority": 1})

	// Specialized fe-1 requesting area="all" must still route strictly to ui.
	if empty := call(map[string]any{"action": "next", "agent": "fe-1", "area": "all", "wait_sec": 0}); !strings.Contains(empty, `"area":"ui"`) {
		t.Fatalf("expected strict routing to ui for fe-1, got: %s", empty)
	}

	// go-1 claims go-t1; go-2 sees empty with branch_locked:1 due to case-insensitive match.
	if p := call(map[string]any{"action": "next", "agent": "go-1", "wait_sec": 0}); !strings.Contains(p, `"go-t1"`) {
		t.Fatalf("expected go-1 to claim go-t1, got: %s", p)
	}
	locked := call(map[string]any{"action": "next", "agent": "go-2", "wait_sec": 0})
	if !strings.Contains(locked, `"branch_locked":1`) {
		t.Fatalf("expected branch_locked:1 for go-2, got: %s", locked)
	}

	// docs-1 routes to docs.
	if p := call(map[string]any{"action": "next", "agent": "docs-1", "wait_sec": 0}); !strings.Contains(p, `"doc-t1"`) {
		t.Fatalf("expected docs-1 to claim doc-t1, got: %s", p)
	}

	// Done + prune-done (dry run then actual).
	call(map[string]any{"action": "done", "agent": "go-1", "task": "go-t1"})
	call(map[string]any{"action": "done", "agent": "docs-1", "task": "doc-t1"})
	dry := call(map[string]any{"action": "prune-done", "dry_run": true})
	if !strings.Contains(dry, `"pruned":2`) {
		t.Fatalf("expected dry_run pruned:2, got: %s", dry)
	}
	pruned := call(map[string]any{"action": "prune-done"})
	if !strings.Contains(pruned, `"pruned":2`) {
		t.Fatalf("expected pruned:2, got: %s", pruned)
	}
	st := call(map[string]any{"action": "status"})
	if !strings.Contains(st, `"done": 0`) {
		t.Fatalf("expected 0 done tasks after prune-done, got: %s", st)
	}
}

func TestBoardEvidenceLinkingContract(t *testing.T) {
	t.Setenv("SWARM_GATE_BOARD_DIR", t.TempDir())
	reg, _, _ := newTestRegistry(t)
	callErr := func(payload map[string]any) (string, error) {
		t.Helper()
		raw, _ := json.Marshal(payload)
		return reg.Call(context.Background(), "board", raw)
	}
	call := func(payload map[string]any) string {
		t.Helper()
		out, err := callErr(payload)
		if err != nil {
			t.Fatalf("board %v failed: %v", payload["action"], err)
		}
		return out
	}

	call(map[string]any{"action": "enqueue", "task": "ev-1", "area": "ui", "priority": 1})
	call(map[string]any{"action": "next", "agent": "fe-1", "wait_sec": 0})

	// Strict mode rejects missing evidence.
	if _, err := callErr(map[string]any{"action": "done", "agent": "fe-1", "task": "ev-1", "require_evidence": true}); err == nil {
		t.Fatal("expected error when require_evidence=true without evidence")
	}
	// Rejects non-zero exit code.
	if _, err := callErr(map[string]any{
		"action": "done", "agent": "fe-1", "task": "ev-1",
		"commit_sha": "abc1234", "check_name": "go-test", "exit_code": 1, "output_hash": "deadbeef1234",
	}); err == nil {
		t.Fatal("expected error for non-zero exit code")
	}
	// Rejects invalid commit SHA.
	if _, err := callErr(map[string]any{
		"action": "done", "agent": "fe-1", "task": "ev-1", "require_evidence": true,
		"commit_sha": "not-a-sha", "check_name": "go-test", "exit_code": 0, "output_hash": "deadbeef1234",
	}); err == nil {
		t.Fatal("expected error for invalid commit SHA")
	}

	// Succeeds with valid evidence under SWARM_GATE_STRICT_EVIDENCE=1.
	t.Setenv("SWARM_GATE_STRICT_EVIDENCE", "1")
	out := call(map[string]any{
		"action": "done", "agent": "fe-1", "task": "ev-1", "note": "verified",
		"evidence": map[string]any{
			"commitSha":   "6e5846f",
			"checkName":   "go-test-race",
			"exitCode":    0,
			"outputHash":  "sha256:abcdef1234567890",
			"outputBytes": 512,
			"diffStats":   "3 files changed, 80 insertions(+)",
		},
	})
	if !strings.Contains(out, `"commitSha":"6e5846f"`) || !strings.Contains(out, `"checkName":"go-test-race"`) {
		t.Fatalf("expected persisted evidence in done output, got: %s", out)
	}
	st := call(map[string]any{"action": "status"})
	if !strings.Contains(st, `"outputBytes": 512`) {
		t.Fatalf("expected outputBytes in status output, got: %s", st)
	}
}

func TestBoardCriteriaDefaultFailContract(t *testing.T) {
	t.Setenv("SWARM_GATE_BOARD_DIR", t.TempDir())
	reg, _, _ := newTestRegistry(t)
	callErr := func(payload map[string]any) (string, error) {
		t.Helper()
		raw, _ := json.Marshal(payload)
		return reg.Call(context.Background(), "board", raw)
	}
	call := func(payload map[string]any) string {
		t.Helper()
		out, err := callErr(payload)
		if err != nil {
			t.Fatalf("board %v failed: %v", payload["action"], err)
		}
		return out
	}

	// Enqueue with pass=true must be forced to pass=false (default-FAIL contract).
	enq := call(map[string]any{
		"action": "enqueue", "task": "crit-1", "area": "general", "priority": 1,
		"criteria": []map[string]any{
			{"text": "go vet passes", "pass": true, "evidence": "premature"},
			{"text": "unit tests pass"},
		},
	})
	if strings.Contains(enq, `"pass":true`) || strings.Contains(enq, `"premature"`) {
		t.Fatalf("expected enqueue to force default-FAIL criteria, got: %s", enq)
	}
	call(map[string]any{"action": "next", "agent": "worker-2", "wait_sec": 0})

	validEv := map[string]any{
		"commitSha":  "6e5846f",
		"checkName":  "go-test-race",
		"exitCode":   0,
		"outputHash": "sha256:abcdef1234567890",
	}

	// Strict mode blocks done when criteria are still pass=false.
	if _, err := callErr(map[string]any{
		"action": "done", "agent": "worker-2", "task": "crit-1",
		"require_evidence": true, "evidence": validEv,
	}); err == nil {
		t.Fatal("expected done to fail when criteria are pass=false")
	}

	// Strict mode blocks done when pass=true but evidence is missing on a criterion.
	if _, err := callErr(map[string]any{
		"action": "done", "agent": "worker-2", "task": "crit-1",
		"require_evidence": true, "evidence": validEv,
		"criteria": []map[string]any{
			{"text": "go vet passes", "pass": true, "evidence": "go vet exit 0"},
			{"text": "unit tests pass", "pass": true, "evidence": ""},
		},
	}); err == nil {
		t.Fatal("expected done to fail when criterion evidence is missing")
	}

	// Strict mode succeeds when all criteria pass with evidence.
	doneOut := call(map[string]any{
		"action": "done", "agent": "worker-2", "task": "crit-1",
		"require_evidence": true, "evidence": validEv,
		"criteria": []map[string]any{
			{"text": "go vet passes", "pass": true, "evidence": "go vet exit 0"},
			{"text": "unit tests pass", "pass": true, "evidence": "go test -race exit 0"},
		},
	})
	if !strings.Contains(doneOut, `"pass":true`) || !strings.Contains(doneOut, `"go vet exit 0"`) {
		t.Fatalf("expected updated criteria in done output, got: %s", doneOut)
	}

	// Backward compatible: legacy task without criteria succeeds in strict mode with valid top-level evidence.
	call(map[string]any{"action": "enqueue", "task": "legacy-1", "area": "general", "priority": 2})
	call(map[string]any{"action": "next", "agent": "worker-2", "wait_sec": 0})
	call(map[string]any{
		"action": "done", "agent": "worker-2", "task": "legacy-1",
		"require_evidence": true, "evidence": validEv,
	})
}
