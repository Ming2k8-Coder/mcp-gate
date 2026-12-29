package security

import (
	"testing"
	"time"
)

func TestProxyPoolRotationAndCooldown(t *testing.T) {
	pool, err := NewProxyPool([]string{"http://p1:8080", "http://p2:8080"})
	if err != nil {
		t.Fatalf("NewProxyPool failed: %v", err)
	}

	got1 := pool.Next()
	got2 := pool.Next()
	if got1 != "http://p1:8080" || got2 != "http://p2:8080" {
		t.Fatalf("unexpected rotation: %q, %q", got1, got2)
	}

	pool.MarkCooldown("http://p1:8080", time.Minute)
	if got := pool.Next(); got != "http://p2:8080" {
		t.Fatalf("expected p2 while p1 cooling down, got %q", got)
	}

	pool.MarkCooldown("http://p2:8080", time.Minute)
	if got := pool.Next(); got != "" {
		t.Fatalf("expected empty when all proxies cooling down, got %q", got)
	}

	if _, err := NewProxiedHTTPClient("http://p1:8080", 5*time.Second); err != nil {
		t.Fatalf("NewProxiedHTTPClient failed: %v", err)
	}
}
