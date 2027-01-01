package memory

import (
	"path/filepath"
	"testing"
	"time"
)

func TestBlackboardPersistenceTTLAndDecisions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "blackboard.json")
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

	bb := NewBlackboard(path)
	if err := bb.Set("release.branch", "main", "leader", 5*time.Minute, now); err != nil {
		t.Fatal(err)
	}
	if err := bb.Set("ci.status", "green", "qa-1", 0, now); err != nil {
		t.Fatal(err)
	}
	dec, err := bb.RecordDecision("deps", "keep root go.mod zero-deps", "minimal attack surface", "leader", now)
	if err != nil || dec.ID == "" {
		t.Fatalf("RecordDecision failed: dec=%+v err=%v", dec, err)
	}

	// Reload from disk.
	bb2 := NewBlackboard(path)
	e, ok, err := bb2.Get("release.branch", now.Add(time.Minute))
	if err != nil || !ok || e.Value != "main" {
		t.Fatalf("expected persisted release.branch=main, got e=%+v ok=%v err=%v", e, ok, err)
	}
	// After TTL expires, release.branch is pruned while ci.status remains.
	if _, ok, _ := bb2.Get("release.branch", now.Add(6*time.Minute)); ok {
		t.Fatal("expected release.branch to expire after 5m TTL")
	}
	if e2, ok, _ := bb2.Get("ci.status", now.Add(24*time.Hour)); !ok || e2.Value != "green" {
		t.Fatalf("expected non-expiring ci.status=green, got e=%+v ok=%v", e2, ok)
	}

	decs, err := bb2.ListDecisions()
	if err != nil || len(decs) != 1 || decs[0].Topic != "deps" {
		t.Fatalf("expected 1 persisted decision, got decs=%+v err=%v", decs, err)
	}
}
