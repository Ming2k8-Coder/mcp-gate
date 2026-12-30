package tools

import (
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

// ErrNoRoutableAccount indicates no healthy account matches the requested role and thresholds.
var ErrNoRoutableAccount = errors.New("no healthy routable account available")

// AccountProfile captures quota, capability, latency, and TTFT circuit-breaker state
// for one account in the swarm farmer pool. Cookie/token values are never stored here.
type AccountProfile struct {
	EndpointID       string    `json:"endpointId"`
	Roles            []string  `json:"roles,omitempty"` // empty means any role
	RemainingPct     float64   `json:"remainingPct"`    // 0..100 (from VxUbXb / quota tracker)
	ResetAt          time.Time `json:"resetAt,omitempty"`
	RPMHeadroom      float64   `json:"rpmHeadroom"` // 0..1 fraction remaining
	TPMHeadroom      float64   `json:"tpmHeadroom"` // 0..1 fraction remaining
	AvgLatencyMs     float64   `json:"avgLatencyMs"`
	TTFTEwmaMs       float64   `json:"ttftEwmaMs"`
	TTFTAnomalyCount int       `json:"ttftAnomalyCount"`
	OKCount          int       `json:"okCount"`
	ErrCount         int       `json:"errCount"`
	CooldownUntil    time.Time `json:"cooldownUntil,omitempty"`
	LastTripReason   string    `json:"lastTripReason,omitempty"`
	LastUsedAt       time.Time `json:"lastUsedAt,omitempty"`
}

// RouteDecision describes the chosen account and its computed selection score.
type RouteDecision struct {
	EndpointID string  `json:"endpointId"`
	Role       string  `json:"role"`
	Score      float64 `json:"score"`
	Fallback   bool    `json:"fallback,omitempty"`
}

// RouterConfig tunes quota thresholds and the TTFT anomaly tripwire circuit breaker.
type RouterConfig struct {
	MinRemainingPct      float64
	BaselineTTFTMs       float64
	TTFTMultiplier       float64
	TTFTAnomalyThreshold int
	TripCooldown         time.Duration
}

// DefaultRouterConfig returns conservative defaults for multi-account orchestra routing.
func DefaultRouterConfig() RouterConfig {
	return RouterConfig{
		MinRemainingPct:      5.0,
		BaselineTTFTMs:       1500.0,
		TTFTMultiplier:       3.0,
		TTFTAnomalyThreshold: 3,
		TripCooldown:         5 * time.Minute,
	}
}

// WeightedRouter selects accounts by role capability, quota remaining%, RPM/TPM headroom,
// error rate, and latency, with an integrated TTFT anomaly tripwire circuit breaker.
type WeightedRouter struct {
	mu       sync.Mutex
	cfg      RouterConfig
	accounts map[string]*AccountProfile
}

// NewWeightedRouter constructs a WeightedRouter with cfg defaults applied for zero fields.
func NewWeightedRouter(cfg RouterConfig) *WeightedRouter {
	def := DefaultRouterConfig()
	if cfg.MinRemainingPct <= 0 {
		cfg.MinRemainingPct = def.MinRemainingPct
	}
	if cfg.BaselineTTFTMs <= 0 {
		cfg.BaselineTTFTMs = def.BaselineTTFTMs
	}
	if cfg.TTFTMultiplier <= 1 {
		cfg.TTFTMultiplier = def.TTFTMultiplier
	}
	if cfg.TTFTAnomalyThreshold <= 0 {
		cfg.TTFTAnomalyThreshold = def.TTFTAnomalyThreshold
	}
	if cfg.TripCooldown <= 0 {
		cfg.TripCooldown = def.TripCooldown
	}
	return &WeightedRouter{
		cfg:      cfg,
		accounts: make(map[string]*AccountProfile),
	}
}

// RegisterAccount inserts or updates an account profile without wiping live telemetry.
func (r *WeightedRouter) RegisterAccount(p AccountProfile) {
	id := strings.TrimSpace(p.EndpointID)
	if id == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if existing, ok := r.accounts[id]; ok {
		if len(p.Roles) > 0 {
			existing.Roles = append([]string(nil), p.Roles...)
		}
		if p.RPMHeadroom > 0 {
			existing.RPMHeadroom = clamp01(p.RPMHeadroom)
		}
		if p.TPMHeadroom > 0 {
			existing.TPMHeadroom = clamp01(p.TPMHeadroom)
		}
		return
	}
	if p.RemainingPct == 0 && p.ResetAt.IsZero() {
		p.RemainingPct = 100
	}
	if p.RPMHeadroom == 0 {
		p.RPMHeadroom = 1
	}
	if p.TPMHeadroom == 0 {
		p.TPMHeadroom = 1
	}
	p.EndpointID = id
	p.RPMHeadroom = clamp01(p.RPMHeadroom)
	p.TPMHeadroom = clamp01(p.TPMHeadroom)
	p.Roles = append([]string(nil), p.Roles...)
	r.accounts[id] = &p
}

// UpdateQuota refreshes quota remaining%, refill time, and optional RPM/TPM headroom.
// If remainingPct hits 0 with a future resetAt, the account automatically enters cooldown.
func (r *WeightedRouter) UpdateQuota(endpointID string, remainingPct float64, resetAt time.Time, rpmHeadroom, tpmHeadroom float64, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	acc, ok := r.accounts[endpointID]
	if !ok {
		return
	}
	acc.RemainingPct = clampPct(remainingPct)
	acc.ResetAt = resetAt
	if rpmHeadroom >= 0 {
		acc.RPMHeadroom = clamp01(rpmHeadroom)
	}
	if tpmHeadroom >= 0 {
		acc.TPMHeadroom = clamp01(tpmHeadroom)
	}
	if acc.RemainingPct <= 0 {
		if !resetAt.IsZero() && resetAt.After(now) {
			acc.CooldownUntil = resetAt
		} else {
			acc.CooldownUntil = now.Add(r.cfg.TripCooldown)
		}
		acc.LastTripReason = "quota_exhausted"
	}
}

// ReportCallOutcome updates latency, error stats, and the TTFT anomaly tripwire.
// Returning tripped=true signals that the circuit breaker opened cooldown on this account.
func (r *WeightedRouter) ReportCallOutcome(endpointID string, ok bool, latencyMs, ttftMs float64, now time.Time) (tripped bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	acc, exists := r.accounts[endpointID]
	if !exists {
		return false
	}
	acc.LastUsedAt = now
	if ok {
		acc.OKCount++
	} else {
		acc.ErrCount++
	}
	if latencyMs > 0 {
		if acc.AvgLatencyMs == 0 {
			acc.AvgLatencyMs = latencyMs
		} else {
			acc.AvgLatencyMs = 0.7*acc.AvgLatencyMs + 0.3*latencyMs
		}
	}
	if ttftMs > 0 {
		if acc.TTFTEwmaMs == 0 {
			acc.TTFTEwmaMs = ttftMs
		} else {
			acc.TTFTEwmaMs = 0.7*acc.TTFTEwmaMs + 0.3*ttftMs
		}
		limit := r.cfg.BaselineTTFTMs * r.cfg.TTFTMultiplier
		if ttftMs > limit {
			acc.TTFTAnomalyCount++
			if acc.TTFTAnomalyCount >= r.cfg.TTFTAnomalyThreshold {
				acc.CooldownUntil = now.Add(r.cfg.TripCooldown)
				acc.LastTripReason = "ttft_anomaly_tripwire"
				acc.TTFTAnomalyCount = 0
				return true
			}
		} else {
			acc.TTFTAnomalyCount = 0
		}
	}
	return false
}

// Route picks the highest-scoring eligible account for role at time now.
func (r *WeightedRouter) Route(role string, now time.Time) (RouteDecision, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	var best *AccountProfile
	bestScore := math.Inf(-1)

	for _, acc := range r.accounts {
		if !acc.CooldownUntil.IsZero() && now.Before(acc.CooldownUntil) {
			continue
		}
		if acc.RemainingPct < r.cfg.MinRemainingPct {
			continue
		}
		if !supportsRole(acc.Roles, role) {
			continue
		}
		score := scoreAccount(acc)
		if best == nil || score > bestScore || (score == bestScore && acc.LastUsedAt.Before(best.LastUsedAt)) {
			best = acc
			bestScore = score
		}
	}
	if best == nil {
		return RouteDecision{}, ErrNoRoutableAccount
	}
	best.LastUsedAt = now
	return RouteDecision{
		EndpointID: best.EndpointID,
		Role:       strings.TrimSpace(role),
		Score:      math.Round(bestScore*100) / 100,
	}, nil
}

// Snapshot returns a sorted copy of all profiles for Orchestra dashboard inspection.
func (r *WeightedRouter) Snapshot() []AccountProfile {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]AccountProfile, 0, len(r.accounts))
	for _, acc := range r.accounts {
		cp := *acc
		cp.Roles = append([]string(nil), acc.Roles...)
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EndpointID < out[j].EndpointID })
	return out
}

func scoreAccount(acc *AccountProfile) float64 {
	quotaScore := acc.RemainingPct * 0.50 // max 50
	headroomScore := ((acc.RPMHeadroom + acc.TPMHeadroom) / 2.0) * 30.0
	total := acc.OKCount + acc.ErrCount
	errPenalty := 0.0
	if total > 0 {
		errPenalty = (float64(acc.ErrCount) / float64(total)) * 20.0
	}
	latPenalty := math.Min(acc.AvgLatencyMs/500.0, 10.0)
	return quotaScore + headroomScore - errPenalty - latPenalty
}

func supportsRole(roles []string, target string) bool {
	want := strings.ToLower(strings.TrimSpace(target))
	if want == "" || want == "all" || len(roles) == 0 {
		return true
	}
	for _, role := range roles {
		r := strings.ToLower(strings.TrimSpace(role))
		if r == "all" || r == want {
			return true
		}
	}
	return false
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampPct(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}
