package tools

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestGitWorktreeCreateListRemoveWithSymlink(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	reg, _, root := newTestRegistry(t)
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	run(root, "init")
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "node_modules", "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(root, "add", "README.md")
	run(root, "commit", "-m", "init")

	wtDir := filepath.Join(t.TempDir(), "wt-feat")

	createArgs, _ := json.Marshal(map[string]any{
		"action":       "create",
		"path":         wtDir,
		"branch":       "feat/wt-test",
		"symlink_dirs": []string{"node_modules"},
	})
	out, err := reg.Call(context.Background(), "git_worktree", createArgs)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if info, err := os.Lstat(filepath.Join(wtDir, "node_modules")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected node_modules symlink in worktree, err=%v", err)
	}
	if out == "" {
		t.Fatalf("expected create JSON output")
	}

	listArgs, _ := json.Marshal(map[string]any{"action": "list"})
	listOut, err := reg.Call(context.Background(), "git_worktree", listArgs)
	if err != nil || listOut == "" {
		t.Fatalf("list failed: %v", err)
	}

	rmArgs, _ := json.Marshal(map[string]any{
		"action":       "remove",
		"path":         wtDir,
		"symlink_dirs": []string{"node_modules"},
	})
	if _, err := reg.Call(context.Background(), "git_worktree", rmArgs); err != nil {
		t.Fatalf("remove failed: %v", err)
	}
	// Original node_modules must remain intact.
	if _, err := os.Stat(filepath.Join(root, "node_modules", "keep.txt")); err != nil {
		t.Fatalf("original node_modules damaged: %v", err)
	}
}
