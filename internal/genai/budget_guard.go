package genai

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// DefaultRollingBudgetWindow is the default sliding window for Paid tier spend enforcement.
const DefaultRollingBudgetWindow = 10 * time.Minute

// ErrBudgetExceeded is returned when a request would exceed the rolling spend limit.
var ErrBudgetExceeded = errors.New("rolling budget limit exceeded")

type spendEvent struct {
	at     time.Time
	amount float64
	label  string
}

// RollingBudgetGuard enforces a spend-based rolling-window limit (default 10 minutes)
// for Paid tier GenAI worker calls.
type RollingBudgetGuard struct {
	mu       sync.Mutex
	limitUSD float64
	window   time.Duration
	events   []spendEvent
}

// NewRollingBudgetGuard creates a thread-safe guard capping spend at limitUSD
// per sliding window. If window <= 0, DefaultRollingBudgetWindow (10m) is used.
// If limitUSD <= 0, the guard allows all requests.
func NewRollingBudgetGuard(limitUSD float64, window time.Duration) *RollingBudgetGuard {
	if window <= 0 {
		window = DefaultRollingBudgetWindow
	}
	return &RollingBudgetGuard{
		limitUSD: limitUSD,
		window:   window,
	}
}

func (g *RollingBudgetGuard) pruneLocked(now time.Time) float64 {
	cutoff := now.Add(-g.window)
	kept := g.events[:0]
	var total float64
	for _, ev := range g.events {
		if !ev.at.Before(cutoff) {
			kept = append(kept, ev)
			total += ev.amount
		}
	}
	g.events = kept
	return total
}

// Limit returns the configured USD cap per rolling window.
func (g *RollingBudgetGuard) Limit() float64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.limitUSD
}

// Window returns the configured rolling window duration.
func (g *RollingBudgetGuard) Window() time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.window
}

// Spend returns total recorded spend within the active window as of now.
func (g *RollingBudgetGuard) Spend(now time.Time) float64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.pruneLocked(now)
}

// Allow reports whether an estimated spend can proceed within the rolling window.
func (g *RollingBudgetGuard) Allow(now time.Time, estimatedUSD float64) (bool, float64, error) {
	if estimatedUSD < 0 {
		return false, 0, fmt.Errorf("estimated spend cannot be negative: %f", estimatedUSD)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	current := g.pruneLocked(now)
	if g.limitUSD > 0 && current+estimatedUSD > g.limitUSD {
		return false, current, ErrBudgetExceeded
	}
	return true, current, nil
}

// Record appends a completed spend event and returns the updated rolling spend.
func (g *RollingBudgetGuard) Record(now time.Time, amountUSD float64, label string) float64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	current := g.pruneLocked(now)
	if amountUSD <= 0 {
		return current
	}
	g.events = append(g.events, spendEvent{
		at:     now,
		amount: amountUSD,
		label:  label,
	})
	return current + amountUSD
}

// Reserve atomically checks and records a spend reservation against the window limit.
func (g *RollingBudgetGuard) Reserve(now time.Time, amountUSD float64, label string) error {
	if amountUSD < 0 {
		return fmt.Errorf("spend amount cannot be negative: %f", amountUSD)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	current := g.pruneLocked(now)
	if g.limitUSD > 0 && current+amountUSD > g.limitUSD {
		return fmt.Errorf("%w: current=%.6f requested=%.6f limit=%.6f window=%s", ErrBudgetExceeded, current, amountUSD, g.limitUSD, g.window)
	}
	if amountUSD > 0 {
		g.events = append(g.events, spendEvent{
			at:     now,
			amount: amountUSD,
			label:  label,
		})
	}
	return nil
}

// Reset clears all recorded spend events.
func (g *RollingBudgetGuard) Reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.events = nil
}
