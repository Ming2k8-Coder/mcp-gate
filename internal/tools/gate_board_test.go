package tools

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestBuildGateBoardArgs(t *testing.T) {
	got, err := buildGateBoardArgs("/tmp/repo", "coder-1", false, []string{"task", "list", "--ready"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"--repo", "/tmp/repo", "--agent", "coder-1", "--json", "task", "list", "--ready"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	gotRaw, err := buildGateBoardArgs("/tmp/repo", "", true, []string{"status"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantRaw := []string{"--repo", "/tmp/repo", "status"}
	if !reflect.DeepEqual(gotRaw, wantRaw) {
		t.Fatalf("got %v, want %v", gotRaw, wantRaw)
	}

	if _, err := buildGateBoardArgs("/tmp/repo", "", false, nil); err == nil {
		t.Fatal("expected error for empty args")
	}
	if _, err := buildGateBoardArgs("/tmp/repo", "", false, []string{"ok\x00bad"}); err == nil {
		t.Fatal("expected error for NUL byte")
	}
}

func TestGateBoardErrorHint(t *testing.T) {
	h := gateBoardErrorHint([]string{"task", "create", "--priority", "1"}, "flag provided but not defined: -priority")
	if h == "" {
		t.Fatalf("expected hint for unknown flag, got empty string")
	}
	if got := gateBoardErrorHint([]string{"task", "done", "T-1"}, `error: unknown task subcommand "done"`); got == "" {
		t.Fatalf("expected hint for unknown task subcommand done")
	}
	if got := gateBoardErrorHint([]string{"task", "proof", "T-1"}, "error: usage: task proof [--no-cache] <task-id> -- <argv...>"); got == "" {
		t.Fatalf("expected hint for task proof usage")
	}
	if got := gateBoardErrorHint([]string{"task", "proof", "T-1"}, `error: run proof: exec: "--no-findings-verified": executable file not found in $PATH`); got == "" {
		t.Fatalf("expected hint for run proof exec error")
	}
	if got := gateBoardErrorHint([]string{"task", "create"}, "error: --agent or GATE_BOARD_AGENT is required"); got == "" {
		t.Fatalf("expected hint for missing agent error")
	}
	if got := gateBoardErrorHint([]string{"task", "create"}, "error: executable proof required for critical/high/perf/bug/security"); got == "" {
		t.Fatalf("expected hint for executable proof required")
	}
	if got := gateBoardErrorHint([]string{"tasks", "list"}, `error: unknown command "tasks"`); !strings.Contains(got, "task <create|split|lint|") || !strings.Contains(got, "finding <open|list|show|submit|resolve>") {
		t.Fatalf("expected updated command list hint for unknown command tasks, got %q", got)
	}
	if got := gateBoardErrorHint([]string{"task", "close", "T-1"}, "ERR_TASK_PROOF_REQUIRED"); got != "" {
		t.Fatalf("expected no flag hint for gate block error, got %q", got)
	}
}

func TestFormatGateBoardErrorIncludesStdoutDetails(t *testing.T) {
	err := formatGateBoardError(
		errors.New("exit status 2"),
		[]string{"task", "create"},
		`{"ok":false,"lint":{"issues":[{"code":"SCOPE_OVERLAP","message":"scope overlaps T-123"}]}}`,
		"error: task lint failed",
	)
	msg := err.Error()
	if !strings.Contains(msg, "error: task lint failed") || !strings.Contains(msg, "SCOPE_OVERLAP") {
		t.Fatalf("expected both stderr and stdout lint report in error, got:\n%s", msg)
	}
}
