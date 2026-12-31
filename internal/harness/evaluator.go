package harness

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// EvalCheck defines one independent verification check executed by Evaluator
// in a fresh context before closing a task.
type EvalCheck struct {
	Name     string
	Required bool
	Timeout  time.Duration
	Run      func(ctx context.Context) error
}

// EvalCheckResult records the outcome of a single EvalCheck.
type EvalCheckResult struct {
	Name       string `json:"name"`
	Required   bool   `json:"required"`
	Passed     bool   `json:"passed"`
	Error      string `json:"error,omitempty"`
	DurationMS int64  `json:"durationMs"`
}

// EvalReport summarizes an Evaluator verification run for a task.
type EvalReport struct {
	TaskID  string            `json:"taskId"`
	Passed  bool              `json:"passed"`
	Results []EvalCheckResult `json:"results"`
	Summary string            `json:"summary"`
}

// Evaluator runs isolated, fresh-context verification checks before task closure.
type Evaluator struct {
	DefaultTimeout time.Duration
}

// Run executes each check with an isolated timeout context derived from ctx.
// Passed is true only when every Required check succeeds.
func (e Evaluator) Run(ctx context.Context, taskID string, checks []EvalCheck) EvalReport {
	if ctx == nil {
		ctx = context.Background()
	}
	report := EvalReport{
		TaskID:  strings.TrimSpace(taskID),
		Passed:  true,
		Results: make([]EvalCheckResult, 0, len(checks)),
	}
	passedCount := 0
	reqFailed := 0

	for _, chk := range checks {
		timeout := chk.Timeout
		if timeout <= 0 {
			timeout = e.DefaultTimeout
		}
		if timeout <= 0 {
			timeout = 30 * time.Second
		}
		chkCtx, cancel := context.WithTimeout(ctx, timeout)
		start := time.Now()
		var err error
		if chk.Run != nil {
			err = chk.Run(chkCtx)
		}
		cancel()
		dur := time.Since(start).Milliseconds()

		res := EvalCheckResult{
			Name:       chk.Name,
			Required:   chk.Required,
			Passed:     err == nil,
			DurationMS: dur,
		}
		if err != nil {
			res.Error = err.Error()
			if chk.Required {
				report.Passed = false
				reqFailed++
			}
		} else {
			passedCount++
		}
		report.Results = append(report.Results, res)
	}

	report.Summary = fmt.Sprintf("%d/%d checks passed (%d required failed)", passedCount, len(checks), reqFailed)
	return report
}
