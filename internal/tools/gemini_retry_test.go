package tools

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestDoWithGeminiRetryAnd429Cooldown(t *testing.T) {
	pool := NewAccountPool()
	pool.Register("gem-1", "/tmp/gem-1.json")

	policy := GeminiRetryPolicy{
		MaxAttempts:    3,
		AttemptTimeout: time.Second,
		BaseBackoff:    5 * time.Millisecond,
		MaxBackoff:     20 * time.Millisecond,
		RateLimitCool:  5 * time.Minute,
	}

	calls := 0
	got, err := DoWithGeminiRetry(context.Background(), policy, pool, "gem-1", func(_ context.Context) (string, error) {
		calls++
		if calls == 1 {
			return "", &HTTPStatusError{StatusCode: http.StatusTooManyRequests, Msg: "rate limit"}
		}
		return "ok", nil
	})
	if err != nil || got != "ok" || calls != 2 {
		t.Fatalf("unexpected retry result: got=%q calls=%d err=%v", got, calls, err)
	}
	snap := pool.Snapshot()
	if len(snap) != 1 || snap[0].ErrCount != 1 || snap[0].OKCount != 1 || snap[0].CooldownUntil.IsZero() {
		t.Fatalf("expected pool cooldown & ok count recorded, got %+v", snap)
	}

	// Non-retryable 400 stops immediately.
	calls = 0
	_, err = DoWithGeminiRetry(context.Background(), policy, nil, "", func(_ context.Context) (string, error) {
		calls++
		return "", &HTTPStatusError{StatusCode: http.StatusBadRequest, Msg: "bad"}
	})
	if err == nil || calls != 1 {
		t.Fatalf("expected single attempt on HTTP 400, calls=%d err=%v", calls, err)
	}
}
