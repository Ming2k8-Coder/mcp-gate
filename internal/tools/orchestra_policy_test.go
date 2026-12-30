package tools

import (
	"testing"
	"time"
)

func TestCanaryShadowAndLocalFallbackRule(t *testing.T) {
	// Shadow mode serves primary while mirroring canary.
	shadow := PickCanary(CanaryConfig{
		PrimaryModel: "helium",
		CanaryModel:  "neon-v2",
		CanaryPct:    100,
		ShadowMode:   true,
	}, "req-1")
	if shadow.ServeModel != "helium" || shadow.ShadowModel != "neon-v2" || !shadow.IsCanary {
		t.Fatalf("unexpected shadow decision: %+v", shadow)
	}

	// Non-shadow canary routes 100% to canary model.
	canary := PickCanary(CanaryConfig{
		PrimaryModel: "helium",
		CanaryModel:  "neon-v2",
		CanaryPct:    100,
		ShadowMode:   false,
	}, "req-2")
	if canary.ServeModel != "neon-v2" || canary.ShadowModel != "" || !canary.IsCanary {
		t.Fatalf("unexpected canary decision: %+v", canary)
	}

	// Zero percent stays on primary.
	off := PickCanary(CanaryConfig{PrimaryModel: "helium", CanaryModel: "neon-v2", CanaryPct: 0}, "req-3")
	if off.ServeModel != "helium" || off.IsCanary {
		t.Fatalf("unexpected 0%% canary decision: %+v", off)
	}

	rule := DefaultLocalFallbackRule("")
	if ok, reason := rule.ShouldFallbackToLocal(429, 50, true, ""); !ok || reason != "http_429" {
		t.Fatalf("expected http_429 fallback, got ok=%v reason=%q", ok, reason)
	}
	if ok, reason := rule.ShouldFallbackToLocal(200, 0.5, true, ""); !ok || reason != "quota_exhausted" {
		t.Fatalf("expected quota_exhausted fallback, got ok=%v reason=%q", ok, reason)
	}
	if ok, _ := rule.ShouldFallbackToLocal(200, 80, true, ""); ok {
		t.Fatal("did not expect fallback when healthy")
	}
}

func TestLeaseLockElection(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	lock := NewLeaseLock(10 * time.Second)

	if !lock.TryAcquire("node-a", now) {
		t.Fatal("expected node-a to acquire lease")
	}
	if lock.TryAcquire("node-b", now.Add(5*time.Second)) {
		t.Fatal("did not expect node-b to steal active lease")
	}
	if got := lock.Leader(now.Add(5 * time.Second)); got != "node-a" {
		t.Fatalf("expected leader node-a, got %q", got)
	}
	// After expiration, node-b can take over.
	if !lock.TryAcquire("node-b", now.Add(11*time.Second)) {
		t.Fatal("expected node-b to acquire expired lease")
	}
	if lock.Release("node-a") {
		t.Fatal("node-a should not release node-b's lease")
	}
	if !lock.Release("node-b") {
		t.Fatal("expected node-b to release its own lease")
	}
	if got := lock.Leader(now.Add(12 * time.Second)); got != "" {
		t.Fatalf("expected no leader after release, got %q", got)
	}
}
