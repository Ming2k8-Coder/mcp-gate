package harness

import (
	"strings"
	"testing"
	"time"
)

func TestStepBudgetEnforcementAndReset(t *testing.T) {
	b := NewStepBudget(StepBudgetPolicy{
		MaxCallBytes:    1000,
		MaxCallDuration: 500 * time.Millisecond,
		MaxTurnBytes:    1500,
		MaxTurnDuration: 800 * time.Millisecond,
		MaxTurnCalls:    2,
	})

	v1 := b.Record("read_file", 800, 300*time.Millisecond)
	if !v1.Allowed || len(v1.Violations) != 0 {
		t.Fatalf("expected v1 allowed, got: %+v", v1)
	}

	// Second call exceeds turn bytes (1600 > 1500) and call duration (600ms > 500ms) and turn duration (900ms > 800ms).
	v2 := b.Record("execute_command", 800, 600*time.Millisecond)
	if v2.Allowed {
		t.Fatalf("expected v2 blocked, got: %+v", v2)
	}
	joined := strings.Join(v2.Violations, ",")
	for _, want := range []string{"call_duration_exceeded", "turn_bytes_exceeded", "turn_duration_exceeded"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing violation %q in %q", want, joined)
		}
	}

	// Third call exceeds turn_calls_exceeded and call_bytes_exceeded.
	v3 := b.Record("batch_search", 1200, 10*time.Millisecond)
	joined3 := strings.Join(v3.Violations, ",")
	if !strings.Contains(joined3, "turn_calls_exceeded") || !strings.Contains(joined3, "call_bytes_exceeded") {
		t.Fatalf("unexpected v3 violations: %q", joined3)
	}

	calls, bytes, dur := b.Totals()
	if calls != 3 || bytes != 2800 || dur != 910*time.Millisecond {
		t.Fatalf("unexpected totals: calls=%d bytes=%d dur=%s", calls, bytes, dur)
	}

	b.Reset()
	if c, by, d := b.Totals(); c != 0 || by != 0 || d != 0 {
		t.Fatalf("expected zeroed totals after Reset, got calls=%d bytes=%d dur=%s", c, by, d)
	}
}
