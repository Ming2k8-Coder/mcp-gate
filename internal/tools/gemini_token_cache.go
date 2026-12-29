package tools

import (
	"sync"
	"time"
)

// GeminiWizTokens stores the short-lived SNlM0e (at) and cfb2h (bl) values per profile.
type GeminiWizTokens struct {
	AT        string
	BL        string
	FetchedAt time.Time
	ExpiresAt time.Time
}

// GeminiTokenCache is a thread-safe per-profile TTL cache for SNlM0e/cfb2h tokens.
type GeminiTokenCache struct {
	mu      sync.Mutex
	ttl     time.Duration
	entries map[string]GeminiWizTokens
}

// NewGeminiTokenCache creates a cache with the given TTL (defaults to 20m if <= 0).
func NewGeminiTokenCache(ttl time.Duration) *GeminiTokenCache {
	if ttl <= 0 {
		ttl = 20 * time.Minute
	}
	return &GeminiTokenCache{
		ttl:     ttl,
		entries: make(map[string]GeminiWizTokens),
	}
}

// Get returns cached tokens for profile if present and unexpired at now.
func (c *GeminiTokenCache) Get(profile string, now time.Time) (GeminiWizTokens, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[profile]
	if !ok || now.After(e.ExpiresAt) || now.Equal(e.ExpiresAt) {
		return GeminiWizTokens{}, false
	}
	return e, true
}

// Set stores fresh tokens for profile with the configured TTL.
func (c *GeminiTokenCache) Set(profile, atToken, blParam string, now time.Time) GeminiWizTokens {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := GeminiWizTokens{
		AT:        atToken,
		BL:        blParam,
		FetchedAt: now,
		ExpiresAt: now.Add(c.ttl),
	}
	c.entries[profile] = e
	return e
}

// Invalidate removes cached tokens for profile (e.g. on HTTP 401/403).
func (c *GeminiTokenCache) Invalidate(profile string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, profile)
}

// ShouldInvalidateStatus reports whether an HTTP status requires token refresh.
func ShouldInvalidateStatus(statusCode int) bool {
	return statusCode == 401 || statusCode == 403
}
