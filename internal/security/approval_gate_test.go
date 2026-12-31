package security

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestApprovalGatePersistenceAndTTL(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "approvals.json")
	now := time.Date(2026, 12, 31, 5, 0, 0, 0, time.UTC)

	g1 := NewApprovalGate(storePath, 5*time.Minute)
	req, err := g1.Request("delete_file secrets.txt", "be-1", "cleanup", now)
	if err != nil || req.Status != ApprovalPending {
		t.Fatalf("unexpected request result: req=%+v err=%v", req, err)
	}

	// Reload from disk in a fresh ApprovalGate instance.
	g2 := NewApprovalGate(storePath, 5*time.Minute)
	list, err := g2.List(now.Add(time.Minute))
	if err != nil || len(list) != 1 || list[0].ID != req.ID {
		t.Fatalf("expected persisted request after reload, got list=%+v err=%v", list, err)
	}

	// Approve before expiry.
	approved, err := g2.Decide(req.ID, true, "admin", now.Add(2*time.Minute))
	if err != nil || approved.Status != ApprovalApproved || approved.DecisionBy != "admin" {
		t.Fatalf("expected approved, got %+v err=%v", approved, err)
	}
	if _, err := g2.Decide(req.ID, false, "admin", now.Add(3*time.Minute)); !errors.Is(err, ErrApprovalDecided) {
		t.Fatalf("expected ErrApprovalDecided, got %v", err)
	}

	// Second request expires after TTL.
	expReq, err := g2.Request("raw_shell", "be-2", "debug", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g2.Decide(expReq.ID, true, "admin", now.Add(6*time.Minute)); !errors.Is(err, ErrApprovalExpired) {
		t.Fatalf("expected ErrApprovalExpired, got %v", err)
	}
}
