package tools

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// ProviderTier identifies a tier in the deterministic fallback chain.
type ProviderTier string

const (
	TierGeminiWeb ProviderTier = "gemini-web"
	TierGeminiAPI ProviderTier = "gemini-api"
	TierLlamaCpp  ProviderTier = "llama-cpp"
)

// DefaultFallbackChain is the deterministic provider order:
// Gemini Web -> Gemini API -> local llama.cpp.
var DefaultFallbackChain = []ProviderTier{
	TierGeminiWeb,
	TierGeminiAPI,
	TierLlamaCpp,
}

// RoutingAuditEntry records a single routing decision for observability and debugging.
type RoutingAuditEntry struct {
	TraceID       string       `json:"traceId"`
	ChosenAccount string       `json:"chosenAccount"`
	Tier          ProviderTier `json:"tier"`
	Reason        string       `json:"reason"`
	FallbackDepth int          `json:"fallbackDepth"`
	Timestamp     time.Time    `json:"timestamp"`
}

// RoutingAuditTrail stores a bounded ring buffer of recent routing decisions.
type RoutingAuditTrail struct {
	mu      sync.Mutex
	maxSize int
	entries []RoutingAuditEntry
}

// NewRoutingAuditTrail creates a bounded audit trail (defaults to 200 entries).
func NewRoutingAuditTrail(maxSize int) *RoutingAuditTrail {
	if maxSize <= 0 {
		maxSize = 200
	}
	return &RoutingAuditTrail{maxSize: maxSize}
}

// Record appends a routing decision, evicting the oldest entry if full.
func (a *RoutingAuditTrail) Record(entry RoutingAuditEntry) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now().UTC()
	}
	a.entries = append(a.entries, entry)
	if len(a.entries) > a.maxSize {
		a.entries = a.entries[len(a.entries)-a.maxSize:]
	}
}

// Entries returns a copy of stored audit entries ordered oldest -> newest.
func (a *RoutingAuditTrail) Entries() []RoutingAuditEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]RoutingAuditEntry, len(a.entries))
	copy(out, a.entries)
	return out
}

// TierAttemptFn executes a request against one provider tier.
type TierAttemptFn func(tier ProviderTier) (accountID string, err error)

// FallbackChainResult summarizes the winning tier/account and full audit trail.
type FallbackChainResult struct {
	Tier          ProviderTier `json:"tier"`
	AccountID     string       `json:"accountId"`
	FallbackDepth int          `json:"fallbackDepth"`
	Errors        []string     `json:"errors,omitempty"`
}

// ExecuteFallbackChain runs tiers in deterministic order (defaulting to
// Gemini Web -> Gemini API -> llama.cpp), recording every decision into audit.
func ExecuteFallbackChain(traceID string, chain []ProviderTier, audit *RoutingAuditTrail, attempt TierAttemptFn, now time.Time) (FallbackChainResult, error) {
	if len(chain) == 0 {
		chain = DefaultFallbackChain
	}
	var errs []string
	for depth, tier := range chain {
		accID, err := attempt(tier)
		if err == nil {
			reason := "primary_ok"
			if depth > 0 {
				reason = "fallback_after_" + string(chain[depth-1])
			}
			if audit != nil {
				audit.Record(RoutingAuditEntry{
					TraceID:       strings.TrimSpace(traceID),
					ChosenAccount: accID,
					Tier:          tier,
					Reason:        reason,
					FallbackDepth: depth,
					Timestamp:     now.UTC(),
				})
			}
			return FallbackChainResult{
				Tier:          tier,
				AccountID:     accID,
				FallbackDepth: depth,
				Errors:        errs,
			}, nil
		}
		errs = append(errs, fmt.Sprintf("%s:%s", tier, err.Error()))
		if audit != nil {
			audit.Record(RoutingAuditEntry{
				TraceID:       strings.TrimSpace(traceID),
				ChosenAccount: accID,
				Tier:          tier,
				Reason:        "failed:" + err.Error(),
				FallbackDepth: depth,
				Timestamp:     now.UTC(),
			})
		}
	}
	return FallbackChainResult{Errors: errs}, fmt.Errorf("all fallback tiers failed: %s", strings.Join(errs, "; "))
}
