package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadRulesFileAndReinjection(t *testing.T) {
	dir := t.TempDir()
	rules := "# Core Rules\n- Never commit secrets.\n- Run go test -race before PR.\n"
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(rules), 0o644); err != nil {
		t.Fatal(err)
	}

	loaded := LoadRulesFile(dir, 1024)
	if !strings.Contains(loaded, "Never commit secrets.") {
		t.Fatalf("expected AGENTS.md rules, got: %q", loaded)
	}

	ctx := SessionContext{
		Workspace:  "swarm-gate",
		Worktree:   "/tmp/wt-260",
		Branch:     "feat/260-compaction-reinjection",
		ActiveTask: "issue-260",
		Agent:      "be-1",
		Role:       "go",
		Rules:      loaded,
	}

	out := CompactWithReinjection("Implemented middleware helper.", ctx)
	for _, want := range []string{
		"[SessionStart Context]",
		"workspace: swarm-gate",
		"agent: be-1 (go)",
		"active_task: issue-260",
		"branch: feat/260-compaction-reinjection",
		"worktree: /tmp/wt-260",
		"[Core Rules]",
		"Never commit secrets.",
		"[Compacted Summary]",
		"Implemented middleware helper.",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in compacted output:\n%s", want, out)
		}
	}

	// Idempotent if SessionStart block is already present.
	if second := CompactWithReinjection(out, ctx); second != out {
		t.Fatalf("expected idempotent reinjection")
	}
}

func TestLoadRulesFileTruncation(t *testing.T) {
	dir := t.TempDir()
	var sb strings.Builder
	for i := 0; i < 100; i++ {
		sb.WriteString("rule line that takes up space in the file\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	got := LoadRulesFile(dir, 120)
	if !strings.Contains(got, "[truncated]") {
		t.Fatalf("expected truncation marker, got: %q", got)
	}
}
