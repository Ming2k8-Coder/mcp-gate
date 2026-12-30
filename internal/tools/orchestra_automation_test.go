package tools

import (
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestNormalizeRateLimitHeadersAndRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

	// OpenAI-style 429 with Retry-After seconds.
	hdr := http.Header{}
	hdr.Set("Retry-After", "12")
	hdr.Set("x-ratelimit-remaining-requests", "0")
	hdr.Set("x-ratelimit-remaining-tokens", "500")
	rl := NormalizeRateLimitHeaders("openai", http.StatusTooManyRequests, hdr, "", now)
	if !rl.Limited || rl.Reason != "http_429" || rl.RetryAfter != 12*time.Second || rl.RemainingReqs != 0 || rl.RemainingTokens != 500 {
		t.Fatalf("unexpected openai rate limit: %+v", rl)
	}

	// Google RESOURCE_EXHAUSTED body even on HTTP 500/200 wrapper.
	gRL := NormalizeRateLimitHeaders("google", http.StatusOK, nil, `{"error":{"status":"RESOURCE_EXHAUSTED"}}`, now)
	if !gRL.Limited || gRL.Reason != "resource_exhausted" || gRL.RetryAfter <= 0 {
		t.Fatalf("unexpected google RESOURCE_EXHAUSTED normalization: %+v", gRL)
	}

	// Anthropic remaining headers with HTTP-date Retry-After.
	aHdr := http.Header{}
	aHdr.Set("Retry-After", now.Add(45*time.Second).UTC().Format(http.TimeFormat))
	aHdr.Set("anthropic-ratelimit-requests-remaining", "5")
	aHdr.Set("anthropic-ratelimit-tokens-remaining", "1000")
	aRL := NormalizeRateLimitHeaders("anthropic", http.StatusOK, aHdr, "", now)
	if aRL.Limited || aRL.RemainingReqs != 5 || aRL.RemainingTokens != 1000 || aRL.RetryAfter != 45*time.Second {
		t.Fatalf("unexpected anthropic rate limit: %+v", aRL)
	}
}

func TestTokenBucketPredictiveCheck(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	tb := NewTokenBucket(1000, 100, now) // 1000 tokens, refills 100/sec

	if ok, _ := tb.Consume(800, now); !ok {
		t.Fatal("expected initial 800 token consume to succeed")
	}
	// Predictive check for 500 tokens should fail with ~3s wait (deficit 300 / 100).
	if ok, wait := tb.CanConsume(500, now); ok || wait < 3*time.Second {
		t.Fatalf("expected wait >= 3s for 500 tokens, got ok=%v wait=%s", ok, wait)
	}
	// After 4 seconds (400 refilled -> 600 available), consume succeeds.
	if ok, _ := tb.Consume(500, now.Add(4*time.Second)); !ok {
		t.Fatal("expected consume to succeed after refill")
	}
}

func TestFallbackChainAndRoutingAuditTrail(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	audit := NewRoutingAuditTrail(10)

	// Gemini Web fails (429), Gemini API fails (quota), local llama.cpp succeeds.
	res, err := ExecuteFallbackChain("trace-abc", nil, audit, func(tier ProviderTier) (string, error) {
		switch tier {
		case TierGeminiWeb:
			return "gem-1", errors.New("429")
		case TierGeminiAPI:
			return "api-1", errors.New("resource_exhausted")
		case TierLlamaCpp:
			return "local-llama", nil
		default:
			return "", errors.New("unknown")
		}
	}, now)
	if err != nil {
		t.Fatalf("expected fallback success on llama-cpp, got %v", err)
	}
	if res.Tier != TierLlamaCpp || res.AccountID != "local-llama" || res.FallbackDepth != 2 {
		t.Fatalf("unexpected fallback result: %+v", res)
	}
	entries := audit.Entries()
	if len(entries) != 3 {
		t.Fatalf("expected 3 audit entries, got %d: %+v", len(entries), entries)
	}
	if entries[2].TraceID != "trace-abc" || entries[2].ChosenAccount != "local-llama" || entries[2].FallbackDepth != 2 {
		t.Fatalf("unexpected final audit entry: %+v", entries[2])
	}
}
