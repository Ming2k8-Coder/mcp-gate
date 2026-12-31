package tools

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// ErrRunBudgetExceeded is returned when a run exceeds its configured cost, token, or call cap.
var ErrRunBudgetExceeded = errors.New("run budget cap exceeded")

// RunBudgetCap configures optional upper bounds for a single board run (0 = unlimited).
type RunBudgetCap struct {
	MaxCostUSD float64 `json:"maxCostUsd,omitempty"`
	MaxTokens  int     `json:"maxTokens,omitempty"`
	MaxCalls   int     `json:"maxCalls,omitempty"`
}

// RunBudgetUsage tracks accumulated usage for a single board run.
type RunBudgetUsage struct {
	CostUSD float64 `json:"costUsd"`
	Tokens  int     `json:"tokens"`
	Calls   int     `json:"calls"`
}

// RunBudgetSnapshot is an immutable evidence record of a run's budget consumption.
type RunBudgetSnapshot struct {
	RunID      string         `json:"runId"`
	Cap        RunBudgetCap   `json:"cap"`
	Usage      RunBudgetUsage `json:"usage"`
	Exceeded   bool           `json:"exceeded"`
	Reason     string         `json:"reason,omitempty"`
	CapturedAt string         `json:"capturedAt"`
}

type runBudgetState struct {
	cap   RunBudgetCap
	usage RunBudgetUsage
}

// RunBudgetTracker enforces per-run cost, token, and tool-call caps and emits
// evidence snapshots for auditability.
type RunBudgetTracker struct {
	mu   sync.Mutex
	runs map[string]*runBudgetState
}

// NewRunBudgetTracker creates an empty RunBudgetTracker.
func NewRunBudgetTracker() *RunBudgetTracker {
	return &RunBudgetTracker{runs: make(map[string]*runBudgetState)}
}

// SetCap configures the budget cap for runID.
func (t *RunBudgetTracker) SetCap(runID string, cap RunBudgetCap) {
	id := strings.TrimSpace(runID)
	if id == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	st, ok := t.runs[id]
	if !ok {
		st = &runBudgetState{}
		t.runs[id] = st
	}
	st.cap = cap
}

// Record adds usage to runID, returns the updated evidence snapshot, and returns
// ErrRunBudgetExceeded if any positive cap has been exceeded.
func (t *RunBudgetTracker) Record(runID string, costUSD float64, tokens, calls int, now time.Time) (RunBudgetSnapshot, error) {
	id := strings.TrimSpace(runID)
	if id == "" {
		return RunBudgetSnapshot{}, errors.New("runId is required")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	st, ok := t.runs[id]
	if !ok {
		st = &runBudgetState{}
		t.runs[id] = st
	}
	if costUSD > 0 {
		st.usage.CostUSD += costUSD
	}
	if tokens > 0 {
		st.usage.Tokens += tokens
	}
	if calls > 0 {
		st.usage.Calls += calls
	}
	snap := buildRunBudgetSnapshot(id, st, now)
	if snap.Exceeded {
		return snap, fmt.Errorf("%w: %s", ErrRunBudgetExceeded, snap.Reason)
	}
	return snap, nil
}

// Snapshot returns the current evidence snapshot for runID without modifying usage.
func (t *RunBudgetTracker) Snapshot(runID string, now time.Time) RunBudgetSnapshot {
	id := strings.TrimSpace(runID)
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.runs[id]
	if st == nil {
		st = &runBudgetState{}
	}
	return buildRunBudgetSnapshot(id, st, now)
}

func buildRunBudgetSnapshot(id string, st *runBudgetState, now time.Time) RunBudgetSnapshot {
	snap := RunBudgetSnapshot{
		RunID:      id,
		Cap:        st.cap,
		Usage:      st.usage,
		CapturedAt: now.UTC().Format(time.RFC3339),
	}
	switch {
	case st.cap.MaxCostUSD > 0 && st.usage.CostUSD > st.cap.MaxCostUSD:
		snap.Exceeded = true
		snap.Reason = fmt.Sprintf("cost %.4f > %.4f", st.usage.CostUSD, st.cap.MaxCostUSD)
	case st.cap.MaxTokens > 0 && st.usage.Tokens > st.cap.MaxTokens:
		snap.Exceeded = true
		snap.Reason = fmt.Sprintf("tokens %d > %d", st.usage.Tokens, st.cap.MaxTokens)
	case st.cap.MaxCalls > 0 && st.usage.Calls > st.cap.MaxCalls:
		snap.Exceeded = true
		snap.Reason = fmt.Sprintf("calls %d > %d", st.usage.Calls, st.cap.MaxCalls)
	}
	return snap
}
