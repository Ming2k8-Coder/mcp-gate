package tools

import (
	"crypto/sha256"
	"encoding/binary"
	"strings"
	"sync"
	"time"
)

// CanaryConfig configures shadow-mode / canary routing for evaluating new fallback models.
type CanaryConfig struct {
	PrimaryModel string
	CanaryModel  string
	CanaryPct    int  // 0..100
	ShadowMode   bool // when true, primary always serves user; canary mirrors async
}

// CanaryDecision specifies the primary model and optional canary/shadow target.
type CanaryDecision struct {
	ServeModel  string `json:"serveModel"`
	ShadowModel string `json:"shadowModel,omitempty"`
	IsCanary    bool   `json:"isCanary"`
}

// PickCanary deterministically routes requestKey to either primary or canary (or shadow).
func PickCanary(cfg CanaryConfig, requestKey string) CanaryDecision {
	pct := cfg.CanaryPct
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	if strings.TrimSpace(cfg.CanaryModel) == "" || pct == 0 {
		return CanaryDecision{ServeModel: cfg.PrimaryModel}
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(requestKey)))
	bucket := int(binary.BigEndian.Uint32(sum[:4]) % 100)
	if bucket >= pct {
		return CanaryDecision{ServeModel: cfg.PrimaryModel}
	}
	if cfg.ShadowMode {
		return CanaryDecision{
			ServeModel:  cfg.PrimaryModel,
			ShadowModel: cfg.CanaryModel,
			IsCanary:    true,
		}
	}
	return CanaryDecision{
		ServeModel: cfg.CanaryModel,
		IsCanary:   true,
	}
}

// LocalFallbackRule evaluates whether a failed Gemini Web/API call should
// automatically fall back to local llama.cpp.
type LocalFallbackRule struct {
	LocalEndpoint    string
	MinQuotaPct      float64
	FallbackOn429    bool
	FallbackOnQuota  bool
	FallbackOnErrors bool
}

// DefaultLocalFallbackRule returns safe automatic fallback defaults for local llama.cpp.
func DefaultLocalFallbackRule(localEndpoint string) LocalFallbackRule {
	if strings.TrimSpace(localEndpoint) == "" {
		localEndpoint = "http://127.0.0.1:8081"
	}
	return LocalFallbackRule{
		LocalEndpoint:    localEndpoint,
		MinQuotaPct:      1.0,
		FallbackOn429:    true,
		FallbackOnQuota:  true,
		FallbackOnErrors: false,
	}
}

// ShouldFallbackToLocal returns true and a short reason when traffic should shift to local-llm.
func (r LocalFallbackRule) ShouldFallbackToLocal(statusCode int, remainingPct float64, hasQuota bool, errBody string) (bool, string) {
	if r.FallbackOn429 && statusCode == 429 {
		return true, "http_429"
	}
	low := strings.ToLower(errBody)
	if r.FallbackOnQuota && (strings.Contains(low, "resource_exhausted") || (hasQuota && remainingPct <= r.MinQuotaPct)) {
		return true, "quota_exhausted"
	}
	if r.FallbackOnErrors && statusCode >= 500 {
		return true, "upstream_5xx"
	}
	return false, ""
}

// LeaseLock provides an in-process leader-election lease with TTL expiration
// for multi-replica control plane HA coordination.
type LeaseLock struct {
	mu       sync.Mutex
	holder   string
	expires  time.Time
	duration time.Duration
}

// NewLeaseLock creates a LeaseLock with the given lease duration.
func NewLeaseLock(duration time.Duration) *LeaseLock {
	if duration <= 0 {
		duration = 15 * time.Second
	}
	return &LeaseLock{duration: duration}
}

// TryAcquire grants or renews the lease for candidate if unheld, expired, or already owned by candidate.
func (l *LeaseLock) TryAcquire(candidate string, now time.Time) bool {
	id := strings.TrimSpace(candidate)
	if id == "" {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.holder == "" || l.holder == id || !now.Before(l.expires) {
		l.holder = id
		l.expires = now.Add(l.duration)
		return true
	}
	return false
}

// Release frees the lease if currently held by candidate.
func (l *LeaseLock) Release(candidate string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.holder != strings.TrimSpace(candidate) {
		return false
	}
	l.holder = ""
	l.expires = time.Time{}
	return true
}

// Leader returns the current lease holder (or empty string if expired/unheld).
func (l *LeaseLock) Leader(now time.Time) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.holder == "" || !now.Before(l.expires) {
		return ""
	}
	return l.holder
}
