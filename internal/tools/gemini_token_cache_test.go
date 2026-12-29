package tools

import (
	"testing"
	"time"
)

func TestGeminiTokenCacheTTLAndInvalidate(t *testing.T) {
	c := NewGeminiTokenCache(10 * time.Minute)
	now := time.Unix(1700000000, 0)

	if _, ok := c.Get("gem-1", now); ok {
		t.Fatalf("expected cache miss initially")
	}
	c.Set("gem-1", "at_abc", "bl_xyz", now)

	got, ok := c.Get("gem-1", now.Add(5*time.Minute))
	if !ok || got.AT != "at_abc" || got.BL != "bl_xyz" {
		t.Fatalf("expected cache hit, got ok=%v e=%+v", ok, got)
	}
	if _, ok := c.Get("gem-1", now.Add(10*time.Minute)); ok {
		t.Fatalf("expected expiry at TTL boundary")
	}

	c.Set("gem-2", "at_2", "bl_2", now)
	if !ShouldInvalidateStatus(401) || !ShouldInvalidateStatus(403) || ShouldInvalidateStatus(200) {
		t.Fatalf("unexpected ShouldInvalidateStatus behavior")
	}
	c.Invalidate("gem-2")
	if _, ok := c.Get("gem-2", now.Add(time.Second)); ok {
		t.Fatalf("expected invalidated entry to miss")
	}
}
