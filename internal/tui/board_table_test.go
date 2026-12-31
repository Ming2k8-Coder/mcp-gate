package tui

import (
	"strings"
	"testing"
)

func TestBoardTableFilterNavigationAndKeys(t *testing.T) {
	rows := []BoardRow{
		{Task: "gh-1", Area: "ui", Status: "pending", Priority: 1},
		{Task: "gh-2", Area: "go", Status: "claimed", Agent: "be-1", Priority: 2},
		{Task: "gh-3", Area: "ui", Status: "failed", Agent: "fe-1", Priority: 1},
	}
	tbl := NewBoardTable(rows)

	if len(tbl.Filtered()) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(tbl.Filtered()))
	}

	// Move down and trigger done action.
	tbl.HandleKey("j")
	act, ok := tbl.HandleKey("d")
	if !ok || act.Kind != "done" || act.Task != "gh-2" {
		t.Fatalf("expected done action for gh-2, got %+v ok=%v", act, ok)
	}

	// Reap works regardless of selection.
	reap, ok := tbl.HandleKey("x")
	if !ok || reap.Kind != "reap" {
		t.Fatalf("expected reap action, got %+v ok=%v", reap, ok)
	}

	// Filter by area=ui and status=failed, trigger requeue.
	tbl.SetAreaFilter("ui")
	tbl.SetStatusFilter("failed")
	if got := tbl.Filtered(); len(got) != 1 || got[0].Task != "gh-3" {
		t.Fatalf("expected [gh-3], got %+v", got)
	}
	reqAct, ok := tbl.HandleKey("r")
	if !ok || reqAct.Kind != "requeue" || reqAct.Task != "gh-3" {
		t.Fatalf("expected requeue for gh-3, got %+v ok=%v", reqAct, ok)
	}

	// Cycle status filter: failed -> all.
	if next := tbl.CycleStatusFilter(); next != "all" {
		t.Fatalf("expected cycled status all, got %q", next)
	}
	// Claim first ui task (gh-1).
	claimAct, ok := tbl.HandleKey("c")
	if !ok || claimAct.Kind != "claim" || claimAct.Task != "gh-1" {
		t.Fatalf("expected claim for gh-1, got %+v ok=%v", claimAct, ok)
	}

	rendered := tbl.Render()
	if !strings.Contains(rendered, "area=ui") || !strings.Contains(rendered, "gh-1") || !strings.Contains(rendered, "[x] reap") {
		t.Fatalf("unexpected render output:\n%s", rendered)
	}
}
