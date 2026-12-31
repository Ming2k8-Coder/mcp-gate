package tools

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRunBudgetTrackerCapsAndEvidenceSnapshot(t *testing.T) {
	now := time.Date(2026, 12, 31, 5, 0, 0, 0, time.UTC)
	tracker := NewRunBudgetTracker()
	tracker.SetCap("run-1", RunBudgetCap{
		MaxCostUSD: 0.50,
		MaxTokens:  1000,
		MaxCalls:   3,
	})

	snap, err := tracker.Record("run-1", 0.20, 400, 1, now)
	if err != nil || snap.Exceeded {
		t.Fatalf("expected within budget, got snap=%+v err=%v", snap, err)
	}
	snap, err = tracker.Record("run-1", 0.15, 700, 1, now.Add(time.Second))
	if !errors.Is(err, ErrRunBudgetExceeded) || !snap.Exceeded || !strings.Contains(snap.Reason, "tokens") {
		t.Fatalf("expected token cap exceeded, got snap=%+v err=%v", snap, err)
	}
	if snap.CapturedAt == "" || snap.Usage.Calls != 2 || snap.Usage.Tokens != 1100 {
		t.Fatalf("unexpected evidence snapshot: %+v", snap)
	}

	readSnap := tracker.Snapshot("run-1", now.Add(2*time.Second))
	if !readSnap.Exceeded || readSnap.Usage.Tokens != 1100 {
		t.Fatalf("expected read snapshot to preserve exceeded state, got %+v", readSnap)
	}
}
