package tools

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestPlanDAGAndOfflineCheckpoint(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

	nodes := []DAGTaskNode{
		{ID: "c", DependsOn: []string{"a", "b"}},
		{ID: "b", DependsOn: []string{"a"}},
		{ID: "a"},
	}
	order, err := PlanDAG(nodes)
	if err != nil {
		t.Fatalf("PlanDAG failed: %v", err)
	}
	want := []string{"a", "b", "c"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("order=%v, want %v", order, want)
	}

	// Cycle detection.
	if _, err := PlanDAG([]DAGTaskNode{
		{ID: "x", DependsOn: []string{"y"}},
		{ID: "y", DependsOn: []string{"x"}},
	}); err == nil {
		t.Fatal("expected cycle error")
	}

	// Save/load checkpoint offline.
	cp, err := NewRunCheckpoint("run-1", nodes, now)
	if err != nil {
		t.Fatalf("NewRunCheckpoint failed: %v", err)
	}
	if err := cp.MarkStep("a", "done", "", now); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "run.json")
	if err := SaveRunCheckpoint(path, cp); err != nil {
		t.Fatalf("SaveRunCheckpoint failed: %v", err)
	}
	loaded, err := LoadRunCheckpoint(path)
	if err != nil {
		t.Fatalf("LoadRunCheckpoint failed: %v", err)
	}
	nxt, ok := loaded.NextPendingStep()
	if !ok || nxt != "b" {
		t.Fatalf("expected next step b, got %q (ok=%v)", nxt, ok)
	}
}

func TestRetryCacheAndMultiLayerBreaker(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

	// Retry policy with jittered exponential backoff.
	pol := DefaultTaskRetryPolicy()
	retry1, d1 := pol.NextBackoff("t-1", 1)
	retry2, d2 := pol.NextBackoff("t-1", 2)
	retryMax, _ := pol.NextBackoff("t-1", 4)
	if !retry1 || !retry2 || retryMax || d1 <= 0 || d2 <= d1 {
		t.Fatalf("unexpected retry backoff: r1=%v d1=%s r2=%v d2=%s rMax=%v", retry1, d1, retry2, d2, retryMax)
	}

	// Exact request cache with TTL and bounded size.
	cache := NewRequestCache(2, 5*time.Minute)
	k1 := CacheKey("helium", "ping")
	k2 := CacheKey("helium", "pong")
	k3 := CacheKey("helium", "evict")
	cache.Set(k1, "v1", now)
	cache.Set(k2, "v2", now)
	if v, ok := cache.Get(k1, now.Add(time.Minute)); !ok || v != "v1" {
		t.Fatalf("expected cache hit v1, got %q ok=%v", v, ok)
	}
	cache.Set(k3, "v3", now) // evicts k1
	if _, ok := cache.Get(k1, now); ok {
		t.Fatal("expected k1 evicted")
	}
	if _, ok := cache.Get(k2, now.Add(10*time.Minute)); ok {
		t.Fatal("expected k2 expired")
	}

	// Multi-layer breaker trips on silent stall and 429 burst.
	br := NewMultiLayerBreaker(2, 2000, 10*time.Second, time.Minute)
	if tripped, _ := br.Record(429, 0, 0, now); tripped {
		t.Fatal("did not expect trip on first 429")
	}
	if tripped, reason := br.Record(503, 0, 0, now); !tripped || reason != "http_429_5xx_burst" {
		t.Fatalf("expected http_429_5xx_burst trip, got tripped=%v reason=%q", tripped, reason)
	}
	if ok, _ := br.Allow(now.Add(10 * time.Second)); ok {
		t.Fatal("expected breaker open during cooldown")
	}
	if ok, _ := br.Allow(now.Add(2 * time.Minute)); !ok {
		t.Fatal("expected breaker closed after cooldown")
	}
	if tripped, reason := br.Record(200, 0, 15*time.Second, now.Add(3*time.Minute)); !tripped || reason != "silent_stall" {
		t.Fatalf("expected silent_stall trip, got tripped=%v reason=%q", tripped, reason)
	}
}
