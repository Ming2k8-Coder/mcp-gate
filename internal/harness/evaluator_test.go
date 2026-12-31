package harness

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestEvaluatorRunPassAndFail(t *testing.T) {
	ev := Evaluator{DefaultTimeout: 500 * time.Millisecond}

	// Required checks pass, optional check fails -> overall Passed=true.
	repOK := ev.Run(context.Background(), "gh-109", []EvalCheck{
		{Name: "go-vet", Required: true, Run: func(context.Context) error { return nil }},
		{Name: "lint-warn", Required: false, Run: func(context.Context) error { return errors.New("minor warning") }},
	})
	if !repOK.Passed || len(repOK.Results) != 2 {
		t.Fatalf("expected report passed with optional warning, got %+v", repOK)
	}

	// Required check fails -> overall Passed=false.
	repFail := ev.Run(context.Background(), "gh-109", []EvalCheck{
		{Name: "go-vet", Required: true, Run: func(context.Context) error { return nil }},
		{Name: "go-test", Required: true, Run: func(context.Context) error { return errors.New("test failed") }},
	})
	if repFail.Passed {
		t.Fatalf("expected report failed when required check fails: %+v", repFail)
	}
}

func TestEvaluatorPerCheckTimeout(t *testing.T) {
	ev := Evaluator{}
	rep := ev.Run(context.Background(), "gh-timeout", []EvalCheck{
		{
			Name:     "slow-check",
			Required: true,
			Timeout:  20 * time.Millisecond,
			Run: func(ctx context.Context) error {
				<-ctx.Done()
				return ctx.Err()
			},
		},
	})
	if rep.Passed || rep.Results[0].Error == "" {
		t.Fatalf("expected timeout failure, got %+v", rep)
	}
}
