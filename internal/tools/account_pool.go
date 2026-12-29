package tools

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ErrNoAvailableAccount indicates every registered account is cooling down or below quota threshold.
var ErrNoAvailableAccount = errors.New("no available gemini account in pool")

// AccountSlot tracks live quota and cooldown state for one cookie profile.
type AccountSlot struct {
	EndpointID    string    `json:"endpointId"`
	CookiePath    string    `json:"cookiePath,omitempty"`
	RemainingPct  float64   `json:"remainingPct"`
	HasQuota      bool      `json:"hasQuota"`
	ResetAt       time.Time `json:"resetAt,omitempty"`
	CooldownUntil time.Time `json:"cooldownUntil,omitempty"`
	LastUsedAt    time.Time `json:"lastUsedAt,omitempty"`
	OKCount       int       `json:"okCount"`
	ErrCount      int       `json:"errCount"`
	LastError     string    `json:"lastError,omitempty"`
}

// AccountPool is a thread-safe quota-aware scheduler across user-owned Gemini profiles.
type AccountPool struct {
	mu    sync.Mutex
	slots map[string]*AccountSlot
}

// NewAccountPool creates an empty AccountPool.
func NewAccountPool() *AccountPool {
	return &AccountPool{slots: make(map[string]*AccountSlot)}
}

// Register adds or updates a profile in the pool without resetting quota/cooldown state.
func (p *AccountPool) Register(endpointID, cookiePath string) {
	id := strings.TrimSpace(endpointID)
	if id == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.slots[id]; ok {
		if cookiePath != "" {
			s.CookiePath = cookiePath
		}
		return
	}
	p.slots[id] = &AccountSlot{
		EndpointID:   id,
		CookiePath:   cookiePath,
		RemainingPct: 100,
	}
}

// DiscoverProfiles registers every healthy *.json cookie profile found in dir.
// Cookie values are never read into logs or returned.
func (p *AccountPool) DiscoverProfiles(dir string, now time.Time) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var added []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		resolved, err := ResolveGeminiCookiePath(dir, id)
		if err != nil {
			continue
		}
		rep, err := CheckGeminiCookieFile(resolved, now)
		if err != nil || !rep.OK {
			continue
		}
		p.Register(id, filepath.Clean(resolved))
		added = append(added, id)
	}
	sort.Strings(added)
	return added, nil
}

// Pick selects the best eligible account: not in cooldown, remainingPct >= minRemainingPct,
// highest remainingPct first, then least recently used.
func (p *AccountPool) Pick(now time.Time, minRemainingPct float64) (AccountSlot, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	var best *AccountSlot
	for _, s := range p.slots {
		if !s.CooldownUntil.IsZero() && now.Before(s.CooldownUntil) {
			continue
		}
		if s.HasQuota && s.RemainingPct < minRemainingPct {
			continue
		}
		if best == nil || isBetterSlot(s, best) {
			best = s
		}
	}
	if best == nil {
		return AccountSlot{}, ErrNoAvailableAccount
	}
	best.LastUsedAt = now
	return *best, nil
}

func isBetterSlot(a, b *AccountSlot) bool {
	if a.RemainingPct != b.RemainingPct {
		return a.RemainingPct > b.RemainingPct
	}
	if !a.LastUsedAt.Equal(b.LastUsedAt) {
		return a.LastUsedAt.Before(b.LastUsedAt)
	}
	return a.EndpointID < b.EndpointID
}

// ReportSuccess marks a successful call for endpointID.
func (p *AccountPool) ReportSuccess(endpointID string, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.slots[endpointID]
	if !ok {
		return
	}
	s.OKCount++
	s.LastUsedAt = now
	s.LastError = ""
}

// ReportQuota updates quota remaining% and reset time; auto-cools down if exhausted.
func (p *AccountPool) ReportQuota(endpointID string, remainingPct float64, resetAt, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.slots[endpointID]
	if !ok {
		return
	}
	if remainingPct < 0 {
		remainingPct = 0
	}
	if remainingPct > 100 {
		remainingPct = 100
	}
	s.RemainingPct = remainingPct
	s.HasQuota = true
	s.ResetAt = resetAt
	if remainingPct <= 0 && !resetAt.IsZero() && resetAt.After(now) {
		s.CooldownUntil = resetAt
	}
}

// ReportFailure records an error and places the account into cooldown.
func (p *AccountPool) ReportFailure(endpointID string, cooldown time.Duration, errMsg string, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.slots[endpointID]
	if !ok {
		return
	}
	s.ErrCount++
	s.LastError = errMsg
	if cooldown > 0 {
		s.CooldownUntil = now.Add(cooldown)
	}
}

// Snapshot returns a sorted copy of all slots for observability APIs/dashboards.
func (p *AccountPool) Snapshot() []AccountSlot {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]AccountSlot, 0, len(p.slots))
	for _, s := range p.slots {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EndpointID < out[j].EndpointID })
	return out
}
