package harness

import (
	"fmt"
	"strings"
)

// GoldenTask defines a deterministic SWE-bench-lite style regression task.
type GoldenTask struct {
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	ExpectExit     int      `json:"expectExit"`
	MustContain    []string `json:"mustContain,omitempty"`
	MustNotContain []string `json:"mustNotContain,omitempty"`
	MaxBytes       int64    `json:"maxBytes,omitempty"`
	MaxCalls       int      `json:"maxCalls,omitempty"`
}

// GoldenRunOutput captures the observed result for a single GoldenTask.
type GoldenRunOutput struct {
	ExitCode int    `json:"exitCode"`
	Output   string `json:"output"`
	Calls    int    `json:"calls"`
}

// GoldenTaskResult records pass/fail status and specific assertion failures.
type GoldenTaskResult struct {
	ID       string   `json:"id"`
	Passed   bool     `json:"passed"`
	Bytes    int64    `json:"bytes"`
	Calls    int      `json:"calls"`
	Failures []string `json:"failures,omitempty"`
}

// GoldenSuiteReport aggregates results across all golden tasks in a regression run.
type GoldenSuiteReport struct {
	Total    int                `json:"total"`
	Passed   int                `json:"passed"`
	Failed   int                `json:"failed"`
	PassRate float64            `json:"passRate"`
	Results  []GoldenTaskResult `json:"results"`
}

// EvaluateGoldenTask checks a single run output against declarative assertions.
func EvaluateGoldenTask(task GoldenTask, out GoldenRunOutput) GoldenTaskResult {
	var failures []string
	outBytes := int64(len(out.Output))

	if out.ExitCode != task.ExpectExit {
		failures = append(failures, fmt.Sprintf("exit_code:%d!=%d", out.ExitCode, task.ExpectExit))
	}
	for _, sub := range task.MustContain {
		if !strings.Contains(out.Output, sub) {
			failures = append(failures, fmt.Sprintf("missing_substring:%q", sub))
		}
	}
	for _, bad := range task.MustNotContain {
		if strings.Contains(out.Output, bad) {
			failures = append(failures, fmt.Sprintf("forbidden_substring:%q", bad))
		}
	}
	if task.MaxBytes > 0 && outBytes > task.MaxBytes {
		failures = append(failures, fmt.Sprintf("max_bytes_exceeded:%d>%d", outBytes, task.MaxBytes))
	}
	if task.MaxCalls > 0 && out.Calls > task.MaxCalls {
		failures = append(failures, fmt.Sprintf("max_calls_exceeded:%d>%d", out.Calls, task.MaxCalls))
	}

	return GoldenTaskResult{
		ID:       task.ID,
		Passed:   len(failures) == 0,
		Bytes:    outBytes,
		Calls:    out.Calls,
		Failures: failures,
	}
}

// RunGoldenSuite evaluates all tasks against outputs keyed by task ID.
func RunGoldenSuite(tasks []GoldenTask, outputs map[string]GoldenRunOutput) GoldenSuiteReport {
	report := GoldenSuiteReport{
		Total:   len(tasks),
		Results: make([]GoldenTaskResult, 0, len(tasks)),
	}
	for _, task := range tasks {
		out, ok := outputs[task.ID]
		if !ok {
			report.Failed++
			report.Results = append(report.Results, GoldenTaskResult{
				ID:       task.ID,
				Passed:   false,
				Failures: []string{"missing_run_output"},
			})
			continue
		}
		res := EvaluateGoldenTask(task, out)
		if res.Passed {
			report.Passed++
		} else {
			report.Failed++
		}
		report.Results = append(report.Results, res)
	}
	if report.Total > 0 {
		report.PassRate = float64(report.Passed) / float64(report.Total)
	}
	return report
}
