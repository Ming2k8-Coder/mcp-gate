package genai

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func TestRollingBudgetGuardWindowAndLimit(t *testing.T) {
	base := time.Date(2026, 12, 31, 1, 0, 0, 0, time.UTC)
	guard := NewRollingBudgetGuard(1.00, 0) // defaults to 10m
	if guard.Window() != 10*time.Minute {
		t.Fatalf("expected default 10m window, got %s", guard.Window())
	}

	if err := guard.Reserve(base, 0.60, "req-1"); err != nil {
		t.Fatalf("unexpected reserve error: %v", err)
	}
	if err := guard.Reserve(base.Add(2*time.Minute), 0.35, "req-2"); err != nil {
		t.Fatalf("unexpected reserve error: %v", err)
	}

	// Exceeding limit inside the 10-minute window must fail.
	if err := guard.Reserve(base.Add(5*time.Minute), 0.10, "req-3"); !errors.Is(err, ErrBudgetExceeded) {
		t.Fatalf("expected ErrBudgetExceeded, got %v", err)
	}
	if ok, spend, err := guard.Allow(base.Add(5*time.Minute), 0.05); !ok || err != nil || spend < 0.94 || spend > 0.96 {
		t.Fatalf("expected Allow=true at spend~0.95, got ok=%v spend=%f err=%v", ok, spend, err)
	}

	// After 10m01s, req-1 expires and frees 0.60.
	afterExpiry := base.Add(10*time.Minute + time.Second)
	if err := guard.Reserve(afterExpiry, 0.50, "req-4"); err != nil {
		t.Fatalf("expected reserve to succeed after window expiry, got %v", err)
	}
	if got := guard.Spend(afterExpiry); got < 0.84 || got > 0.86 {
		t.Fatalf("expected rolling spend ~0.85, got %f", got)
	}
}

func TestRollingBudgetGuardConcurrentAndUnlimited(t *testing.T) {
	now := time.Now()
	unlimited := NewRollingBudgetGuard(0, time.Minute)
	if err := unlimited.Reserve(now, 999, "big"); err != nil {
		t.Fatalf("unlimited guard should allow all requests, got %v", err)
	}

	guard := NewRollingBudgetGuard(10.0, 10*time.Minute)
	var wg sync.WaitGroup
	var mu sync.Mutex
	accepted := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := guard.Reserve(now, 1.0, "worker"); err == nil {
				mu.Lock()
				accepted++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if accepted != 10 {
		t.Fatalf("expected exactly 10 accepted reservations, got %d", accepted)
	}
}
