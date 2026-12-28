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
	// Real edit
	edit := `{"edits":[{"path":"app.go","hunks":[{"target":"\"hi\"","replacement":"\"world\""}]}]}`
	if _, err := reg.Call(ctx, "apply_edits", json.RawMessage(edit)); err != nil {
		t.Fatal(err)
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
