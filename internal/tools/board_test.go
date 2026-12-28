package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestBoardQueueLifecycle(t *testing.T) {
	t.Setenv("MCP_GATE_BOARD_DIR", t.TempDir())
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
