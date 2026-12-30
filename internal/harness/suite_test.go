package harness

import (
	"context"
	"strings"
	"testing"
)

func TestCompareReplayTraces(t *testing.T) {
	base := ReplayTrace{
		Label: "v1",
		Steps: []ToolTraceStep{
			{Tool: "batch_search", Bytes: 1000, DurationMs: 100, OK: true},
			{Tool: "apply_edits", Bytes: 500, DurationMs: 200, OK: true},
		},
	}
	cand := ReplayTrace{
		Label: "v2",
		Steps: []ToolTraceStep{
			{Tool: "batch_search", Bytes: 1800, DurationMs: 250, OK: true},
			{Tool: "apply_edits", Bytes: 500, DurationMs: 200, OK: false},
		},
	}
	diff := CompareReplayTraces(base, cand)
	if !diff.Regressed {
		t.Fatalf("expected regression flagged, got: %+v", diff)
	}
	joined := strings.Join(diff.Reasons, ",")
	for _, want := range []string{"success_rate_dropped", "bytes_regressed", "latency_regressed"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing reason %q in %q", want, joined)
		}
	}
	if len(diff.ByTool) != 2 {
		t.Fatalf("expected 2 per-tool entries, got %d", len(diff.ByTool))
	}
}

func TestRunDualModelReview(t *testing.T) {
	// Approves on round 2 after addressing critic feedback.
	res, err := RunDualModelReview(
		context.Background(),
		"implement foo",
		ReviewLoopConfig{MaxRounds: 3, MinScore: 85},
		func(_ context.Context, _ string, feedback string, round int) (string, error) {
			if round == 2 && !strings.Contains(feedback, "add test") {
				t.Fatalf("expected critic feedback forwarded to round 2, got %q", feedback)
			}
			if round == 1 {
				return "draft-v1", nil
			}
			return "draft-v2-with-test", nil
		},
		func(_ context.Context, _ string, draft string, _ int) (CriticVerdict, error) {
			if !strings.Contains(draft, "with-test") {
				return CriticVerdict{Approved: false, Score: 60, Feedback: "needs coverage", Issues: []string{"add test"}}, nil
			}
			return CriticVerdict{Approved: true, Score: 92}, nil
		},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Status != ReviewApproved || len(res.Rounds) != 2 || res.FinalDraft != "draft-v2-with-test" {
		t.Fatalf("unexpected review result: %+v", res)
	}

	// Escalates when max rounds are exhausted without approval.
	esc, err := RunDualModelReview(
		context.Background(),
		"hard task",
		ReviewLoopConfig{MaxRounds: 2, MinScore: 90},
		func(_ context.Context, _ string, _ string, _ int) (string, error) { return "still-weak", nil },
		func(_ context.Context, _ string, _ string, _ int) (CriticVerdict, error) {
			return CriticVerdict{Approved: false, Score: 50, Feedback: "incomplete"}, nil
		},
	)
	if err != nil {
		t.Fatalf("unexpected escalation error: %v", err)
	}
	if esc.Status != ReviewEscalated || len(esc.Rounds) != 2 {
		t.Fatalf("expected escalated after 2 rounds, got: %+v", esc)
	}
}

func TestRunGoldenSuite(t *testing.T) {
	tasks := []GoldenTask{
		{ID: "gt-1", Title: "search", ExpectExit: 0, MustContain: []string{"ok"}, MustNotContain: []string{"PANIC"}, MaxBytes: 100, MaxCalls: 3},
		{ID: "gt-2", Title: "edit", ExpectExit: 0, MustContain: []string{"applied"}, MaxBytes: 50, MaxCalls: 2},
		{ID: "gt-3", Title: "missing", ExpectExit: 0},
	}
	outputs := map[string]GoldenRunOutput{
		"gt-1": {ExitCode: 0, Output: "all ok", Calls: 2},
		"gt-2": {ExitCode: 1, Output: "failed PANIC", Calls: 4},
	}
	report := RunGoldenSuite(tasks, outputs)
	if report.Total != 3 || report.Passed != 1 || report.Failed != 2 {
		t.Fatalf("unexpected report counts: %+v", report)
	}
	if !report.Results[0].Passed {
		t.Fatalf("expected gt-1 passed, got %+v", report.Results[0])
	}
	if len(report.Results[1].Failures) < 3 {
		t.Fatalf("expected multiple failures on gt-2, got %+v", report.Results[1].Failures)
	}
	if len(report.Results[2].Failures) != 1 || report.Results[2].Failures[0] != "missing_run_output" {
		t.Fatalf("expected missing_run_output on gt-3, got %+v", report.Results[2].Failures)
	}
}
