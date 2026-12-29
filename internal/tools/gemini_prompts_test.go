package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderRoleOnboardPromptAllRoles(t *testing.T) {
	roles := []string{"leader", "fe", "be", "qa", "rev", "feat", "perf", "ops", "worker"}
	for _, role := range roles {
		got := RenderRoleOnboardPrompt(role, role+"-1", "swarm-gate", nil)
		if !strings.Contains(got, role+"-1") || !strings.Contains(got, "swarm-gate") {
			t.Errorf("role %q prompt missing agent/workspace: %q", role, got)
		}
		if len(got) > 320 {
			t.Errorf("role %q prompt too long (%d bytes); keep token-compact", role, len(got))
		}
	}

	// Unknown role falls back to worker.
	fb := RenderRoleOnboardPrompt("unknown-role", "x-1", "alolite", nil)
	if !strings.Contains(fb, "x-1") || !strings.Contains(fb, "alolite") {
		t.Errorf("expected fallback prompt with agent/workspace, got %q", fb)
	}
}

func TestLoadRolePromptOverrides(t *testing.T) {
	p := filepath.Join(t.TempDir(), "prompts.json")
	if err := os.WriteFile(p, []byte(`{"fe":"Custom FE {agent} in {workspace}"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ov, err := LoadRolePromptOverrides(p)
	if err != nil {
		t.Fatalf("LoadRolePromptOverrides failed: %v", err)
	}
	got := RenderRoleOnboardPrompt("fe", "fe-9", "alolite", ov)
	if got != "Custom FE fe-9 in alolite" {
		t.Fatalf("unexpected overridden prompt: %q", got)
	}
}
