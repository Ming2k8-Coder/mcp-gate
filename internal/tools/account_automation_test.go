package tools

import (
	"path/filepath"
	"testing"
	"time"
)

func TestWeightedRouterQuotaAndRoleSelection(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	r := NewWeightedRouter(DefaultRouterConfig())

	r.RegisterAccount(AccountProfile{EndpointID: "acc-exhausted", Roles: []string{"go"}, RemainingPct: 100})
	r.UpdateQuota("acc-exhausted", 0, now.Add(time.Hour), 0, 0, now)

	r.RegisterAccount(AccountProfile{EndpointID: "acc-low", Roles: []string{"go"}, RemainingPct: 100})
	r.UpdateQuota("acc-low", 10, now.Add(time.Hour), 0.2, 0.2, now)

	r.RegisterAccount(AccountProfile{EndpointID: "acc-healthy", Roles: []string{"go"}, RemainingPct: 100})
	r.UpdateQuota("acc-healthy", 90, now.Add(time.Hour), 0.9, 0.9, now)

	r.RegisterAccount(AccountProfile{EndpointID: "acc-ui-only", Roles: []string{"ui"}, RemainingPct: 100})

	dec, err := r.Route("go", now)
	if err != nil {
		t.Fatalf("Route(go) failed: %v", err)
	}
	if dec.EndpointID != "acc-healthy" {
		t.Fatalf("expected acc-healthy, got %+v", dec)
	}

	uiDec, err := r.Route("ui", now)
	if err != nil {
		t.Fatalf("Route(ui) failed: %v", err)
	}
	if uiDec.EndpointID != "acc-ui-only" {
		t.Fatalf("expected acc-ui-only, got %+v", uiDec)
	}
}

func TestWeightedRouterTTFTAnomalyTripwire(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	r := NewWeightedRouter(RouterConfig{
		BaselineTTFTMs:       1000,
		TTFTMultiplier:       2.5,
		TTFTAnomalyThreshold: 2,
		TripCooldown:         5 * time.Minute,
	})
	r.RegisterAccount(AccountProfile{EndpointID: "acc-slow", Roles: []string{"go"}})
	r.RegisterAccount(AccountProfile{EndpointID: "acc-fast", Roles: []string{"go"}})

	// First slow TTFT does not trip yet.
	if r.ReportCallOutcome("acc-slow", true, 3000, 3000, now) {
		t.Fatal("did not expect trip on first anomaly")
	}
	// Second consecutive slow TTFT trips circuit breaker into cooldown.
	if !r.ReportCallOutcome("acc-slow", true, 4000, 3500, now) {
		t.Fatal("expected TTFT anomaly tripwire to open cooldown on second anomaly")
	}

	dec, err := r.Route("go", now.Add(time.Second))
	if err != nil {
		t.Fatalf("Route(go) failed after tripwire: %v", err)
	}
	if dec.EndpointID != "acc-fast" {
		t.Fatalf("expected traffic routed to acc-fast, got %+v", dec)
	}
}

func TestSeamlessTaskHandoffAndLocalFallback(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	router := NewWeightedRouter(DefaultRouterConfig())
	router.RegisterAccount(AccountProfile{EndpointID: "acc-a", Roles: []string{"go"}})
	router.RegisterAccount(AccountProfile{EndpointID: "acc-b", Roles: []string{"go"}})

	storePath := filepath.Join(t.TempDir(), "handoffs.json")
	mgr, err := NewHandoffManager(storePath)
	if err != nil {
		t.Fatalf("NewHandoffManager failed: %v", err)
	}

	// Exhaust acc-a mid-task; handoff should pick acc-b and preserve full checkpoint state.
	router.UpdateQuota("acc-a", 0, now.Add(time.Hour), 0, 0, now)
	cp, err := mgr.CreateHandoff(router, HandoffRequest{
		TaskID:             "task-77",
		Role:               "go",
		FromAccount:        "acc-a",
		Branch:             "feat/77-handoff",
		Worktree:           "/tmp/wt-77",
		LastPingNote:       "tests 90% green",
		RollbackSnapshotID: "snap-123",
		PendingSummary:     "run final go test -race",
		Reason:             "quota_exhausted",
	}, now)
	if err != nil {
		t.Fatalf("CreateHandoff failed: %v", err)
	}
	if cp.ToAccount != "acc-b" || cp.FallbackLocalLLM || cp.Branch != "feat/77-handoff" || cp.RollbackSnapshotID != "snap-123" {
		t.Fatalf("unexpected handoff checkpoint: %+v", cp)
	}

	// Reload from disk and verify persistence + ClaimHandoff.
	reloaded, err := NewHandoffManager(storePath)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	claimed, err := reloaded.ClaimHandoff("task-77", "acc-b", now.Add(time.Minute))
	if err != nil {
		t.Fatalf("ClaimHandoff failed: %v", err)
	}
	if claimed.Status != "claimed" || claimed.LastPingNote != "tests 90% green" {
		t.Fatalf("unexpected claimed checkpoint: %+v", claimed)
	}

	// Exhaust acc-b too; next handoff must fall back to local-llm.
	router.UpdateQuota("acc-b", 0, now.Add(time.Hour), 0, 0, now)
	fb, err := reloaded.CreateHandoff(router, HandoffRequest{
		TaskID:      "task-78",
		Role:        "go",
		FromAccount: "acc-b",
		Branch:      "feat/78-fallback",
	}, now.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("fallback handoff failed: %v", err)
	}
	if !fb.FallbackLocalLLM || fb.ToAccount != LocalLLMFallbackEndpoint {
		t.Fatalf("expected local-llm fallback, got %+v", fb)
	}
}
