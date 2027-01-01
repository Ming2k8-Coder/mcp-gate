package tools

import (
	"context"
	"strings"
	"testing"

	"swarm-gate/internal/config"
	"swarm-gate/internal/security"
)

func TestScopedAgentTokenCannotImpersonateInBoardOrWorkerPool(t *testing.T) {
	t.Setenv("SWARM_GATE_BOARD_DIR", t.TempDir())
	cfg, err := config.NewState(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.SetProject(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry(cfg)

	feCtx := security.WithAgentIdentity(context.Background(), security.AgentIdentity{
		ID:   "fe-1",
		Role: "ui",
	})
	if _, err := reg.Call(feCtx, "board", []byte(`{"action":"claim","task":"t1","agent":"leader"}`)); err == nil || !strings.Contains(err.Error(), "cannot impersonate") {
		t.Fatalf("expected board impersonation error, got %v", err)
	}
	if _, err := reg.Call(feCtx, "worker_pool", []byte(`{"action":"pause","worker":"be-1"}`)); err == nil || !strings.Contains(err.Error(), "cannot impersonate") {
		t.Fatalf("expected worker_pool impersonation error, got %v", err)
	}

	// Leader role may manage other agents/workers.
	leaderCtx := security.WithAgentIdentity(context.Background(), security.AgentIdentity{
		ID:   "lead-1",
		Role: "leader",
	})
	if _, err := reg.Call(leaderCtx, "worker_pool", []byte(`{"action":"register","worker":"be-1","role":"go"}`)); err != nil {
		t.Fatalf("expected leader allowed to register be-1, got %v", err)
	}
}
