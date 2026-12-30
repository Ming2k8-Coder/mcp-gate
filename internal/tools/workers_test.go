package tools

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkerPoolLifecycle(t *testing.T) {
	t.Setenv("SWARM_GATE_BOARD_DIR", t.TempDir())
	reg, _, _ := newTestRegistry(t)
	call := func(payload map[string]any) string {
		t.Helper()
		raw, _ := json.Marshal(payload)
		out, err := reg.Call(context.Background(), "worker_pool", raw)
		if err != nil {
			t.Fatalf("worker_pool %v failed: %v", payload["action"], err)
		}
		return out
	}

	call(map[string]any{"action": "register", "worker": "fe-1", "role": "fe"})
	call(map[string]any{"action": "register", "worker": "fe-2", "role": "fe"})
	call(map[string]any{"action": "record", "worker": "fe-1", "ok": true, "resp_bytes": 1024})
	call(map[string]any{"action": "record", "worker": "fe-1", "ok": false})

	// Least-used picker should choose fe-2 (0 calls) over fe-1 (2 calls).
	picked := call(map[string]any{"action": "pick", "role": "fe", "task": "ui-nav"})
	if !strings.Contains(picked, `"fe-2"`) {
		t.Fatalf("expected fe-2 to be picked, got: %s", picked)
	}

	// Put fe-1 on cooldown; no idle fe workers left.
	call(map[string]any{"action": "cooldown", "worker": "fe-1", "cooldown_min": 15, "note": "quota hit"})
	none := call(map[string]any{"action": "pick", "role": "fe"})
	if !strings.Contains(none, `"none_available"`) {
		t.Fatalf("expected none_available, got: %s", none)
	}

	// Resume fe-1 and confirm it is idle again.
	resumed := call(map[string]any{"action": "resume", "worker": "fe-1"})
	if !strings.Contains(resumed, `"idle"`) {
		t.Fatalf("expected fe-1 idle after resume, got: %s", resumed)
	}

	// Status action should return total and per-status counts.
	st := call(map[string]any{"action": "status"})
	if !strings.Contains(st, `"total": 2`) || !strings.Contains(st, `"idle": 1`) || !strings.Contains(st, `"busy": 1`) {
		t.Fatalf("unexpected worker_pool status: %s", st)
	}
}

func TestPatchRollbackSnapshotAndApply(t *testing.T) {
	t.Setenv("SWARM_GATE_BOARD_DIR", t.TempDir())
	reg, _, wsPath := newTestRegistry(t)

	run := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = wsPath
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %v failed: %v\n%s", name, args, err, string(out))
		}
	}
	run("git", "init")
	run("git", "config", "user.email", "test@example.com")
	run("git", "config", "user.name", "Test")
	f := filepath.Join(wsPath, "hello.txt")
	if err := os.WriteFile(f, []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("git", "add", "hello.txt")
	run("git", "commit", "-m", "init")

	// Modify file, snapshot, then rollback.
	if err := os.WriteFile(f, []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	call := func(payload map[string]any) string {
		t.Helper()
		raw, _ := json.Marshal(payload)
		out, err := reg.Call(context.Background(), "patch_rollback", raw)
		if err != nil {
			t.Fatalf("patch_rollback %v failed: %v", payload["action"], err)
		}
		return out
	}

	snap := call(map[string]any{"action": "snapshot", "id": "chk-1"})
	if !strings.Contains(snap, `"saved"`) {
		t.Fatalf("expected saved snapshot, got: %s", snap)
	}
	list := call(map[string]any{"action": "list"})
	if !strings.Contains(list, `"chk-1"`) {
		t.Fatalf("expected chk-1 in list, got: %s", list)
	}
	dry := call(map[string]any{"action": "rollback", "id": "chk-1", "dry_run": true})
	if !strings.Contains(dry, `"check_ok"`) {
		t.Fatalf("expected check_ok on dry run, got: %s", dry)
	}
	call(map[string]any{"action": "rollback", "id": "chk-1"})
	got, _ := os.ReadFile(f)
	if string(got) != "v1\n" {
		t.Fatalf("expected file rolled back to v1, got %q", string(got))
	}
}
