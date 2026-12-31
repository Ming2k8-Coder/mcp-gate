package harness

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestEndToEndInitializerExecutorEvaluatorLoop(t *testing.T) {
	// 1. Initializer: define default-FAIL criteria for the task.
	criteria := map[string]bool{
		"go-vet":     false,
		"go-test":    false,
		"diff-clean": false,
	}
	ev := Evaluator{DefaultTimeout: 500 * time.Millisecond}

	// Closing before Executor finishes must fail Evaluator verification.
	initialChecks := []EvalCheck{
		{Name: "go-vet", Required: true, Run: func(context.Context) error {
			if !criteria["go-vet"] {
				return errors.New("criterion not met")
			}
			return nil
		}},
		{Name: "go-test", Required: true, Run: func(context.Context) error {
			if !criteria["go-test"] {
				return errors.New("criterion not met")
			}
			return nil
		}},
		{Name: "diff-clean", Required: true, Run: func(context.Context) error {
			if !criteria["diff-clean"] {
				return errors.New("criterion not met")
			}
			return nil
		}},
	}
	if rep := ev.Run(context.Background(), "gh-349", initialChecks); rep.Passed {
		t.Fatalf("expected Initializer default-FAIL report to fail, got %+v", rep)
	}

	// 2. Executor: destructive call blocked without approval, admitted with approval.
	if dec := AdmitDestructiveTool(AdmissionRequest{Tool: "delete_file", Destructive: true}); dec.Allowed || !dec.RequiresApproval {
		t.Fatalf("expected destructive call blocked without approval, got %+v", dec)
	}
	if dec := AdmitDestructiveTool(AdmissionRequest{Tool: "delete_file", Destructive: true, Approved: true, ApprovalID: "apr_e2e"}); !dec.Allowed {
		t.Fatalf("expected destructive call admitted with approval, got %+v", dec)
	}

	// Executor hits repeated failure caught by LoopGuard, then fixes and succeeds.
	lg := NewLoopGuard(2)
	callArgs := []byte(`{"command":"go test ./..."}`)
	if tripped, _, _ := lg.Record("run_checks", callArgs, errors.New("exit 1")); tripped {
		t.Fatal("first failure must not trip threshold=2")
	}
	if tripped, n, _ := lg.Record("run_checks", callArgs, errors.New("exit 1")); !tripped || n != 2 {
		t.Fatalf("second failure must trip loop guard, got tripped=%v n=%d", tripped, n)
	}
	// Fix succeeds and clears streak.
	lg.Record("run_checks", callArgs, nil)
	criteria["go-vet"] = true
	criteria["go-test"] = true
	criteria["diff-clean"] = true

	// 3. Evaluator: fresh-context verification now passes all required criteria.
	finalRep := ev.Run(context.Background(), "gh-349", initialChecks)
	if !finalRep.Passed || len(finalRep.Results) != 3 {
		t.Fatalf("expected final Evaluator report to pass, got %+v", finalRep)
	}
}
