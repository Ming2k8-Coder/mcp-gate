package routing

import (
	"testing"
	"time"
)

func TestSemanticCacheHitMissAndTTL(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	cache := NewSemanticCache(0.75, 5*time.Minute)

	cache.Put("Check open GitHub PR status for swarm-gate", "all green", now)

	// Near-duplicate prompt hits.
	resp, sim, ok := cache.Get("Check open GitHub PR status on swarm-gate!", now.Add(time.Minute))
	if !ok || resp != "all green" || sim < 0.75 {
		t.Fatalf("expected cache hit, got ok=%v sim=%.2f resp=%q", ok, sim, resp)
	}

	// Unrelated prompt misses.
	if _, _, ok := cache.Get("Delete production database cluster", now.Add(time.Minute)); ok {
		t.Fatal("expected cache miss for unrelated prompt")
	}

	// Expired entry misses.
	if _, _, ok := cache.Get("Check open GitHub PR status for swarm-gate", now.Add(6*time.Minute)); ok {
		t.Fatal("expected cache miss after TTL")
	}

	stats := cache.Stats(now.Add(6 * time.Minute))
	if stats.Hits != 1 || stats.Misses != 2 || stats.Entries != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}
