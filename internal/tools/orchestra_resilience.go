package tools

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"strings"
	"sync"
	"time"
)

// TaskRetryPolicy computes deterministic jittered exponential backoff for board tasks.
type TaskRetryPolicy struct {
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
	JitterPct   float64 // 0..0.5 deterministic hash jitter
}

// DefaultTaskRetryPolicy returns safe retry defaults for background board tasks.
func DefaultTaskRetryPolicy() TaskRetryPolicy {
	return TaskRetryPolicy{
		MaxAttempts: 4,
		BaseDelay:   5 * time.Second,
		MaxDelay:    2 * time.Minute,
		JitterPct:   0.2,
	}
}

// NextBackoff returns whether the task should retry and the delay before the next attempt.
func (p TaskRetryPolicy) NextBackoff(taskID string, attempt int) (retry bool, delay time.Duration) {
	if p.MaxAttempts <= 0 {
		p.MaxAttempts = 4
	}
	if attempt >= p.MaxAttempts {
		return false, 0
	}
	if attempt < 1 {
		attempt = 1
	}
	base := p.BaseDelay
	if base <= 0 {
		base = 5 * time.Second
	}
	maxD := p.MaxDelay
	if maxD <= 0 {
		maxD = 2 * time.Minute
	}
	mult := math.Pow(2, float64(attempt-1))
	d := time.Duration(float64(base) * mult)
	if d > maxD {
		d = maxD
	}
	if p.JitterPct > 0 {
		sum := sha256.Sum256([]byte(taskID + ":" + string(rune('0'+attempt))))
		frac := float64(sum[0]) / 255.0 // 0..1 deterministic
		delta := (frac*2 - 1) * p.JitterPct
		d = time.Duration(float64(d) * (1 + delta))
		if d < 0 {
			d = 0
		}
	}
	return true, d
}

// RequestCache caches exact chore LLM prompt responses with TTL and bounded eviction.
type RequestCache struct {
	mu      sync.Mutex
	maxSize int
	ttl     time.Duration
	order   []string
	items   map[string]cachedEntry
}

type cachedEntry struct {
	value     string
	expiresAt time.Time
}

// NewRequestCache creates a bounded TTL cache for deterministic prompt deduplication.
func NewRequestCache(maxSize int, ttl time.Duration) *RequestCache {
	if maxSize <= 0 {
		maxSize = 256
	}
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return &RequestCache{
		maxSize: maxSize,
		ttl:     ttl,
		items:   make(map[string]cachedEntry),
	}
}

// CacheKey returns a stable SHA-256 hex key for model + prompt.
func CacheKey(model, prompt string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(model) + "\x00" + strings.TrimSpace(prompt)))
	return hex.EncodeToString(sum[:])
}

// Get retrieves a non-expired cached response.
func (c *RequestCache) Get(key string, now time.Time) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ent, ok := c.items[key]
	if !ok {
		return "", false
	}
	if !ent.expiresAt.IsZero() && now.After(ent.expiresAt) {
		delete(c.items, key)
		return "", false
	}
	return ent.value, true
}

// Set stores value under key, evicting the oldest entry when full.
func (c *RequestCache) Set(key, value string, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.items[key]; !exists {
		c.order = append(c.order, key)
	}
	c.items[key] = cachedEntry{
		value:     value,
		expiresAt: now.Add(c.ttl),
	}
	for len(c.items) > c.maxSize && len(c.order) > 0 {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.items, oldest)
	}
}

// MultiLayerBreaker trips on HTTP 429/5xx bursts, TTFT spikes, or silent stalls.
type MultiLayerBreaker struct {
	mu               sync.Mutex
	maxFailures      int
	maxTTFTMs        float64
	maxSilentStall   time.Duration
	cooldown         time.Duration
	consecutiveFails int
	openUntil        time.Time
	lastReason       string
}

// NewMultiLayerBreaker configures a three-layer circuit breaker.
func NewMultiLayerBreaker(maxFailures int, maxTTFTMs float64, maxSilentStall, cooldown time.Duration) *MultiLayerBreaker {
	if maxFailures <= 0 {
		maxFailures = 3
	}
	if maxTTFTMs <= 0 {
		maxTTFTMs = 5000
	}
	if maxSilentStall <= 0 {
		maxSilentStall = 30 * time.Second
	}
	if cooldown <= 0 {
		cooldown = 2 * time.Minute
	}
	return &MultiLayerBreaker{
		maxFailures:    maxFailures,
		maxTTFTMs:      maxTTFTMs,
		maxSilentStall: maxSilentStall,
		cooldown:       cooldown,
	}
}

// Allow reports whether calls may proceed at time now.
func (b *MultiLayerBreaker) Allow(now time.Time) (bool, string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.openUntil.IsZero() && now.Before(b.openUntil) {
		return false, b.lastReason
	}
	return true, ""
}

// Record updates the breaker state from HTTP status, TTFT latency, and stream silence.
func (b *MultiLayerBreaker) Record(statusCode int, ttftMs float64, silentFor time.Duration, now time.Time) (tripped bool, reason string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	switch {
	case statusCode == 429 || statusCode >= 500:
		b.consecutiveFails++
		if b.consecutiveFails >= b.maxFailures {
			b.openUntil = now.Add(b.cooldown)
			b.lastReason = "http_429_5xx_burst"
			b.consecutiveFails = 0
			return true, b.lastReason
		}
		return false, ""
	case silentFor >= b.maxSilentStall:
		b.openUntil = now.Add(b.cooldown)
		b.lastReason = "silent_stall"
		b.consecutiveFails = 0
		return true, b.lastReason
	case ttftMs > b.maxTTFTMs:
		b.consecutiveFails++
		if b.consecutiveFails >= b.maxFailures {
			b.openUntil = now.Add(b.cooldown)
			b.lastReason = "ttft_spike"
			b.consecutiveFails = 0
			return true, b.lastReason
		}
		return false, ""
	default:
		b.consecutiveFails = 0
		return false, ""
	}
}
