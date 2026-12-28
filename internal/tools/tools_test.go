package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mcp-gate/internal/config"
)

func newTestRegistry(t *testing.T) (*Registry, *config.State, string) {
	t.Helper()
	home := t.TempDir()
	proj := t.TempDir()
	cfg, err := config.NewState(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.SetProject(proj); err != nil {
		t.Fatal(err)
	}
	return NewRegistry(cfg), cfg, proj
}

func TestApplyEditsAndReadSlices(t *testing.T) {
	reg, _, proj := newTestRegistry(t)
	ctx := context.Background()

	// Create file via apply_edits
	raw := `{"edits":[{"path":"app.go","create":"package main\n\nfunc Hello() string {\n\treturn \"hi\"\n}\n"}]}`
	if _, err := reg.Call(ctx, "apply_edits", json.RawMessage(raw)); err != nil {
		t.Fatal(err)
	}
	// Dry-run edit should not modify file
	dry := `{"dryRun":true,"edits":[{"path":"app.go","hunks":[{"target":"\"hi\"","replacement":"\"bye\""}]}]}`
	out, err := reg.Call(ctx, "apply_edits", json.RawMessage(dry))
	if err != nil || !strings.Contains(out, "Dry run") {
		t.Fatalf("unexpected dry run result: %s err=%v", out, err)
	}
	data, _ := os.ReadFile(filepath.Join(proj, "app.go"))
	if !strings.Contains(string(data), `"hi"`) {
		t.Fatal("dryRun unexpectedly modified file")
	}
	// Real edit with diff output
	edit := `{"diff":true,"edits":[{"path":"app.go","hunks":[{"target":"\"hi\"","replacement":"\"world\""}]}]}`
	editOut, err := reg.Call(ctx, "apply_edits", json.RawMessage(edit))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(editOut, "-\treturn \"hi\"") || !strings.Contains(editOut, "+\treturn \"world\"") {
		t.Fatalf("expected compact diff in apply_edits output:\n%s", editOut)
	}
	// Read slices + outline
	sl, err := reg.Call(ctx, "read_slices", json.RawMessage(`{"outlines":["app.go"],"lineRanges":["app.go:3-5"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sl, "func Hello") || !strings.Contains(sl, `"world"`) {
		t.Fatalf("unexpected read_slices output:\n%s", sl)
	}
}

func TestBatchSearchGlobAndFuzzy(t *testing.T) {
	reg, _, proj := newTestRegistry(t)
	_ = os.WriteFile(filepath.Join(proj, "alpha.go"), []byte("package p\nconst Needle = 42\n"), 0o644)
	_ = os.WriteFile(filepath.Join(proj, "beta.ts"), []byte("export const val = 'Needle'\n"), 0o644)

	out, err := reg.Call(context.Background(), "batch_search", json.RawMessage(`{
		"queries":[
			{"type":"text","pattern":"Needle"},
			{"type":"glob","pattern":"*.ts"},
			{"type":"fuzzy","pattern":"alph"}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "alpha.go") || !strings.Contains(out, "beta.ts") {
		t.Fatalf("unexpected batch_search output:\n%s", out)
	}
}

func TestShellGatingAndAllowlist(t *testing.T) {
	reg, cfg, _ := newTestRegistry(t)
	ctx := context.Background()

	// Shell off by default
	if _, err := reg.Call(ctx, "execute_command", json.RawMessage(`{"command":"go version"}`)); err == nil {
		t.Fatal("expected shell command to fail when shell is disabled")
	}
	// probe_tools works even with shell OFF
	probe, err := reg.Call(ctx, "probe_tools", json.RawMessage(`{"names":["go"]}`))
	if err != nil || !strings.Contains(probe, `"found"`) {
		t.Fatalf("expected probe_tools to work with shell off: %s err=%v", probe, err)
	}
	// Turn shell ON (allowlist mode, rawShell OFF)
	on := true
	cfg.UpdateSettings(nil, &on, nil, nil, nil)
	res, err := reg.Call(ctx, "execute_command", json.RawMessage(`{"command":"go version"}`))
	if err != nil || !strings.Contains(res, "go version") {
		t.Fatalf("expected allowlisted go version to pass: %s err=%v", res, err)
	}
	// Metacharacters rejected in allowlist mode
	if _, err := reg.Call(ctx, "execute_command", json.RawMessage(`{"command":"echo hi | cat"}`)); err == nil {
		t.Fatal("expected pipeline to fail in allowlist mode")
	}
	// Non-allowlisted executable rejected
	if _, err := reg.Call(ctx, "execute_command", json.RawMessage(`{"command":"curl https://example.com"}`)); err == nil {
		t.Fatal("expected curl to fail in default allowlist")
	}
	// run_checks works in parallel
	checks, err := reg.Call(ctx, "run_checks", json.RawMessage(`{"commands":[{"name":"go-ver","command":"go version"},{"name":"echo","command":"echo ok"}]}`))
	if err != nil || !strings.Contains(checks, "PASS go-ver") || !strings.Contains(checks, "PASS echo") {
		t.Fatalf("unexpected run_checks output:\n%s err=%v", checks, err)
	}
}

func TestMoveDeleteAndAuditStats(t *testing.T) {
	reg, _, proj := newTestRegistry(t)
	ctx := context.Background()

	if _, err := reg.Call(ctx, "write_file", json.RawMessage(`{"path":"a.txt","content":"line1\nneedle\nline3\n"}`)); err != nil {
		t.Fatal(err)
	}
	// contextLines returns surrounding lines
	srch, err := reg.Call(ctx, "batch_search", json.RawMessage(`{"queries":[{"type":"text","pattern":"needle","contextLines":1}]}`))
	if err != nil || !strings.Contains(srch, "line1") || !strings.Contains(srch, "line3") {
		t.Fatalf("expected context lines in search output:\n%s err=%v", srch, err)
	}
	// move_file
	if _, err := reg.Call(ctx, "move_file", json.RawMessage(`{"from":"a.txt","to":"sub/b.txt"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(proj, "sub/b.txt")); err != nil {
		t.Fatalf("expected moved file sub/b.txt to exist: %v", err)
	}
	// delete_file refuses project root
	if _, err := reg.Call(ctx, "delete_file", json.RawMessage(`{"path":"."}`)); err == nil {
		t.Fatal("expected deleting project root to fail")
	}
	// delete_file removes file
	if _, err := reg.Call(ctx, "delete_file", json.RawMessage(`{"path":"sub/b.txt"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(proj, "sub/b.txt")); !os.IsNotExist(err) {
		t.Fatal("expected sub/b.txt to be deleted")
	}
	// Audit summary populated on OK call
	stats := reg.Stats()
	if len(stats.RecentCalls) == 0 || stats.RecentCalls[0].Detail != "sub/b.txt" {
		t.Fatalf("expected audit detail on recent call, got %+v", stats.RecentCalls)
	}
}

func TestMultiWorkspaceOptionBIsolation(t *testing.T) {
	home := t.TempDir()
	wsA := t.TempDir()
	wsB := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsA, "secret.txt"), []byte("alpha"), 0o644)
	_ = os.WriteFile(filepath.Join(wsB, "secret.txt"), []byte("beta"), 0o644)

	cfg, err := config.NewState(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.AddWorkspace("alpha", wsA, false); err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry(cfg)
	ctx := context.Background()

	// Single workspace: omitting workspace parameter succeeds automatically.
	outSingle, err := reg.Call(ctx, "read_file", json.RawMessage(`{"path":"secret.txt"}`))
	if err != nil || !strings.Contains(outSingle, "alpha") {
		t.Fatalf("single workspace auto-select failed: %s err=%v", outSingle, err)
	}
	// Single workspace: explicit unknown workspace still errors.
	if _, err := reg.Call(ctx, "read_file", json.RawMessage(`{"workspace":"missing","path":"secret.txt"}`)); err == nil {
		t.Fatal("expected unknown workspace error even in single-workspace mode")
	}
	// Schema in single-workspace mode keeps workspace optional.
	for _, tm := range reg.List() {
		if tm.Name == "read_file" {
			if req, ok := tm.InputSchema["required"].([]string); ok {
				for _, k := range req {
					if k == "workspace" {
						t.Fatal("workspace should be optional when only 1 workspace exists")
					}
				}
			}
		}
	}

	// Add second workspace: omitting workspace parameter MUST fail.
	if _, err := cfg.AddWorkspace("beta", wsB, false); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Call(ctx, "read_file", json.RawMessage(`{"path":"secret.txt"}`)); err == nil || !strings.Contains(err.Error(), "workspace parameter is required") {
		t.Fatalf("expected missing workspace error in multi-workspace mode, got %v", err)
	}
	// Schema in multi-workspace mode marks workspace required and lists names.
	foundRead := false
	for _, tm := range reg.List() {
		if tm.Name == "read_file" {
			foundRead = true
			hasReq := false
			if req, ok := tm.InputSchema["required"].([]string); ok {
				for _, k := range req {
					if k == "workspace" {
						hasReq = true
					}
				}
			}
			if !hasReq {
				t.Fatalf("expected workspace to be required in read_file schema: %+v", tm.InputSchema)
			}
		}
	}
	if !foundRead {
		t.Fatal("read_file not found in List()")
	}

	// list_workspaces works without workspace param.
	lw, err := reg.Call(ctx, "list_workspaces", json.RawMessage(`{}`))
	if err != nil || !strings.Contains(lw, `"alpha"`) || !strings.Contains(lw, `"beta"`) || !strings.Contains(lw, `"required": true`) {
		t.Fatalf("unexpected list_workspaces output: %s err=%v", lw, err)
	}

	// Explicit workspace routes cleanly to isolated directories.
	outA, err := reg.Call(ctx, "read_file", json.RawMessage(`{"workspace":"alpha","path":"secret.txt"}`))
	if err != nil || !strings.Contains(outA, "alpha") || strings.Contains(outA, "beta") {
		t.Fatalf("unexpected alpha read: %s err=%v", outA, err)
	}
	outB, err := reg.Call(ctx, "read_file", json.RawMessage(`{"workspace":"beta","path":"secret.txt"}`))
	if err != nil || !strings.Contains(outB, "beta") || strings.Contains(outB, "alpha") {
		t.Fatalf("unexpected beta read: %s err=%v", outB, err)
	}

	// Background job isolation across workspaces.
	on := true
	cfg.UpdateSettings(nil, &on, nil, nil, nil)
	started, err := reg.Call(ctx, "start_job", json.RawMessage(`{"workspace":"alpha","command":"echo alpha-job"}`))
	if err != nil || !strings.Contains(started, "job-1") {
		t.Fatalf("failed to start job: %s err=%v", started, err)
	}
	// beta cannot inspect or stop alpha's job.
	if _, err := reg.Call(ctx, "job_status", json.RawMessage(`{"workspace":"beta","id":"job-1"}`)); err == nil {
		t.Fatal("expected beta job_status on alpha job to fail")
	}
	if _, err := reg.Call(ctx, "stop_job", json.RawMessage(`{"workspace":"beta","id":"job-1"}`)); err == nil {
		t.Fatal("expected beta stop_job on alpha job to fail")
	}
	// list_jobs filtered to beta does not include alpha's job.
	betaJobs, err := reg.Call(ctx, "list_jobs", json.RawMessage(`{"workspace":"beta"}`))
	if err != nil || strings.Contains(betaJobs, "job-1") {
		t.Fatalf("expected beta list_jobs to exclude job-1, got: %s err=%v", betaJobs, err)
	}
	// alpha can inspect its own job.
	alphaStatus, err := reg.Call(ctx, "job_status", json.RawMessage(`{"workspace":"alpha","id":"job-1"}`))
	if err != nil || !strings.Contains(alphaStatus, "job-1 [alpha]") {
		t.Fatalf("expected alpha job_status to succeed, got: %s err=%v", alphaStatus, err)
	}

	// Removing workspace down to 1 re-enables auto-select; removing the last one fails.
	if err := cfg.RemoveWorkspace("beta"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.RemoveWorkspace("alpha"); err == nil {
		t.Fatal("expected removing the last workspace to fail")
	}
	outAfter, err := reg.Call(ctx, "read_file", json.RawMessage(`{"path":"secret.txt"}`))
	if err != nil || !strings.Contains(outAfter, "alpha") {
		t.Fatalf("expected auto-select after removing second workspace, got %s err=%v", outAfter, err)
	}
}
