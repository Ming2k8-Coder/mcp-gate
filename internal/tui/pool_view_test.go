package tui

import (
	"strings"
	"testing"
	"time"
)

func TestPoolViewCountdownAndKeys(t *testing.T) {
	now := time.Date(2026, 12, 31, 5, 0, 0, 0, time.UTC)
	view := NewPoolView([]PoolEntry{
		{ID: "gem-1", Role: "go", Status: "active", RemainingPct: 80, ResetAt: now.Add(12*time.Minute + 5*time.Second), Calls: 10, Errors: 1},
		{ID: "gem-2", Role: "ui", Status: "paused", RemainingPct: 0, ResetAt: now.Add(-time.Second), Calls: 4, Errors: 2},
	})

	if got := FormatCountdown(now.Add(65*time.Minute), now); got != "1h 05m" {
		t.Fatalf("expected 1h 05m, got %q", got)
	}
	if got := FormatCountdown(now.Add(-time.Second), now); got != "ready" {
		t.Fatalf("expected ready, got %q", got)
	}

	act, ok := view.HandleKey("p")
	if !ok || act.Kind != "pause" || act.ID != "gem-1" {
		t.Fatalf("expected pause on gem-1, got %+v ok=%v", act, ok)
	}
	view.HandleKey("j")
	resAct, ok := view.HandleKey("r")
	if !ok || resAct.Kind != "resume" || resAct.ID != "gem-2" {
		t.Fatalf("expected resume on gem-2, got %+v ok=%v", resAct, ok)
	}

	out := view.Render(now)
	if !strings.Contains(out, "12m 05s") || !strings.Contains(out, "ready") || !strings.Contains(out, "[p] pause") {
		t.Fatalf("unexpected pool render:\n%s", out)
	}
}
