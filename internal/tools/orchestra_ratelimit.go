package tools

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// NormalizedRateLimit summarizes rate-limit state across Google, OpenAI, Anthropic,
// and llama.cpp HTTP headers into a single control-plane representation.
type NormalizedRateLimit struct {
	Provider        string        `json:"provider"`
	Limited         bool          `json:"limited"`
	Reason          string        `json:"reason,omitempty"`
	RemainingReqs   int           `json:"remainingReqs"` // -1 if unknown
	RemainingTokens int           `json:"remainingTokens"`
	RetryAfter      time.Duration `json:"retryAfter,omitempty"`
	ResetAt         time.Time     `json:"resetAt,omitempty"`
}

// ParseRetryAfter parses an HTTP Retry-After header (delta seconds or HTTP-date).
func ParseRetryAfter(val string, now time.Time) (time.Duration, bool) {
	v := strings.TrimSpace(val)
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs < 0 {
			secs = 0
		}
		return time.Duration(secs) * time.Second, true
	}
	if ts, err := http.ParseTime(v); err == nil {
		d := ts.Sub(now)
		if d < 0 {
			d = 0
		}
		return d, true
	}
	return 0, false
}

// NormalizeRateLimitHeaders converts provider-specific headers and error bodies
// (429 / Retry-After / RESOURCE_EXHAUSTED) into NormalizedRateLimit.
func NormalizeRateLimitHeaders(provider string, statusCode int, hdr http.Header, body string, now time.Time) NormalizedRateLimit {
	out := NormalizedRateLimit{
		Provider:        strings.ToLower(strings.TrimSpace(provider)),
		RemainingReqs:   -1,
		RemainingTokens: -1,
	}
	if hdr != nil {
		if d, ok := ParseRetryAfter(hdr.Get("Retry-After"), now); ok {
			out.RetryAfter = d
			out.ResetAt = now.Add(d)
		}
		parseIntHeader := func(keys ...string) int {
			for _, k := range keys {
				if raw := strings.TrimSpace(hdr.Get(k)); raw != "" {
					if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
						return n
					}
				}
			}
			return -1
		}
		// OpenAI, Anthropic, and generic rate-limit headers.
		out.RemainingReqs = parseIntHeader(
			"x-ratelimit-remaining-requests",
			"anthropic-ratelimit-requests-remaining",
			"x-llamacpp-slots-idle",
		)
		out.RemainingTokens = parseIntHeader(
			"x-ratelimit-remaining-tokens",
			"anthropic-ratelimit-tokens-remaining",
		)
		if out.ResetAt.IsZero() {
			for _, k := range []string{
				"x-ratelimit-reset-requests",
				"anthropic-ratelimit-requests-reset",
			} {
				if raw := strings.TrimSpace(hdr.Get(k)); raw != "" {
					if ts, err := time.Parse(time.RFC3339, raw); err == nil {
						out.ResetAt = ts
						if d := ts.Sub(now); d > 0 {
							out.RetryAfter = d
						}
						break
					}
					if d, err := time.ParseDuration(raw); err == nil && d > 0 {
						out.RetryAfter = d
						out.ResetAt = now.Add(d)
						break
					}
				}
			}
		}
	}

	lowBody := strings.ToLower(body)
	switch {
	case statusCode == http.StatusTooManyRequests:
		out.Limited = true
		out.Reason = "http_429"
	case strings.Contains(lowBody, "resource_exhausted"):
		out.Limited = true
		out.Reason = "resource_exhausted"
	case out.RemainingReqs == 0 || out.RemainingTokens == 0:
		out.Limited = true
		out.Reason = "header_remaining_zero"
	}
	if out.Limited && out.RetryAfter <= 0 {
		out.RetryAfter = 30 * time.Second
		out.ResetAt = now.Add(out.RetryAfter)
	}
	return out
}

// TokenBucket provides a deterministic predictive token-bucket check before
// dispatching large prompts to an account or provider.
type TokenBucket struct {
	mu           sync.Mutex
	capacity     float64
	tokens       float64
	refillPerSec float64
	lastRefill   time.Time
}

// NewTokenBucket creates a bucket with max capacity tokens refilling at refillPerSec.
func NewTokenBucket(capacity, refillPerSec float64, now time.Time) *TokenBucket {
	if capacity <= 0 {
		capacity = 10000
	}
	if refillPerSec <= 0 {
		refillPerSec = 500
	}
	return &TokenBucket{
		capacity:     capacity,
		tokens:       capacity,
		refillPerSec: refillPerSec,
		lastRefill:   now,
	}
}

func (tb *TokenBucket) refillLocked(now time.Time) {
	if now.After(tb.lastRefill) {
		elapsed := now.Sub(tb.lastRefill).Seconds()
		tb.tokens += elapsed * tb.refillPerSec
		if tb.tokens > tb.capacity {
			tb.tokens = tb.capacity
		}
		tb.lastRefill = now
	}
}

// CanConsume checks predictively whether cost tokens are available right now
// (and returns estimated wait duration if not) without mutating the bucket.
func (tb *TokenBucket) CanConsume(cost float64, now time.Time) (ok bool, wait time.Duration) {
	if cost <= 0 {
		return true, 0
	}
	tb.mu.Lock()
	defer tb.mu.Unlock()
	tb.refillLocked(now)
	if tb.tokens >= cost {
		return true, 0
	}
	deficit := cost - tb.tokens
	return false, time.Duration((deficit/tb.refillPerSec)*float64(time.Second)) + time.Millisecond
}

// Consume atomically deducts cost tokens if available, returning false otherwise.
func (tb *TokenBucket) Consume(cost float64, now time.Time) (bool, time.Duration) {
	if cost <= 0 {
		return true, 0
	}
	tb.mu.Lock()
	defer tb.mu.Unlock()
	tb.refillLocked(now)
	if tb.tokens >= cost {
		tb.tokens -= cost
		return true, 0
	}
	deficit := cost - tb.tokens
	return false, time.Duration((deficit/tb.refillPerSec)*float64(time.Second)) + time.Millisecond
}
