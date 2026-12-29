package harness

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// StepBudgetPolicy defines deterministic per-call and per-turn byte/latency limits.
type StepBudgetPolicy struct {
	MaxCallBytes    int64         `json:"maxCallBytes"`
	MaxCallDuration time.Duration `json:"maxCallDuration"`
	MaxTurnBytes    int64         `json:"maxTurnBytes"`
	MaxTurnDuration time.Duration `json:"maxTurnDuration"`
	MaxTurnCalls    int           `json:"maxTurnCalls"`
}

// DefaultStepBudgetPolicy returns conservative defaults to catch runaway reads or hangs.
func DefaultStepBudgetPolicy() StepBudgetPolicy {
	return StepBudgetPolicy{
		MaxCallBytes:    128 * 1024,
		MaxCallDuration: 30 * time.Second,
		MaxTurnBytes:    512 * 1024,
		MaxTurnDuration: 2 * time.Minute,
		MaxTurnCalls:    40,
	}
}

// BudgetVerdict captures the outcome of recording a single tool call against a StepBudget.
type BudgetVerdict struct {
	Tool       string        `json:"tool"`
	Bytes      int64         `json:"bytes"`
	Duration   time.Duration `json:"duration"`
	Allowed    bool          `json:"allowed"`
	Violations []string      `json:"violations,omitempty"`
}

// StepBudget tracks cumulative tool calls, bytes, and latency for a single agent turn.
type StepBudget struct {
	mu       sync.Mutex
	policy   StepBudgetPolicy
	calls    int
	bytes    int64
	duration time.Duration
}

// NewStepBudget creates a StepBudget tracker using policy (falling back to defaults for zero fields).
func NewStepBudget(policy StepBudgetPolicy) *StepBudget {
	def := DefaultStepBudgetPolicy()
	if policy.MaxCallBytes <= 0 {
		policy.MaxCallBytes = def.MaxCallBytes
	}
	if policy.MaxCallDuration <= 0 {
		policy.MaxCallDuration = def.MaxCallDuration
	}
	if policy.MaxTurnBytes <= 0 {
		policy.MaxTurnBytes = def.MaxTurnBytes
	}
	if policy.MaxTurnDuration <= 0 {
		policy.MaxTurnDuration = def.MaxTurnDuration
	}
	if policy.MaxTurnCalls <= 0 {
		policy.MaxTurnCalls = def.MaxTurnCalls
	}
	return &StepBudget{policy: policy}
}

// Record logs one tool call and returns any per-call or per-turn budget violations.
func (b *StepBudget) Record(tool string, respBytes int64, dur time.Duration) BudgetVerdict {
	if respBytes < 0 {
		respBytes = 0
	}
	if dur < 0 {
		dur = 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	b.calls++
	b.bytes += respBytes
	b.duration += dur

	var v []string
	if respBytes > b.policy.MaxCallBytes {
		v = append(v, fmt.Sprintf("call_bytes_exceeded:%d>%d", respBytes, b.policy.MaxCallBytes))
	}
	if dur > b.policy.MaxCallDuration {
		v = append(v, fmt.Sprintf("call_duration_exceeded:%s>%s", dur, b.policy.MaxCallDuration))
	}
	if b.calls > b.policy.MaxTurnCalls {
		v = append(v, fmt.Sprintf("turn_calls_exceeded:%d>%d", b.calls, b.policy.MaxTurnCalls))
	}
	if b.bytes > b.policy.MaxTurnBytes {
		v = append(v, fmt.Sprintf("turn_bytes_exceeded:%d>%d", b.bytes, b.policy.MaxTurnBytes))
	}
	if b.duration > b.policy.MaxTurnDuration {
		v = append(v, fmt.Sprintf("turn_duration_exceeded:%s>%s", b.duration, b.policy.MaxTurnDuration))
	}

	return BudgetVerdict{
		Tool:       strings.TrimSpace(tool),
		Bytes:      respBytes,
		Duration:   dur,
		Allowed:    len(v) == 0,
		Violations: v,
	}
}

// Totals returns the cumulative calls, bytes, and duration recorded in this turn.
func (b *StepBudget) Totals() (calls int, bytes int64, duration time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.calls, b.bytes, b.duration
}

// Reset clears cumulative turn counters for the next step.
func (b *StepBudget) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = 0
	b.bytes = 0
	b.duration = 0
}
