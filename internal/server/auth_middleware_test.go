package server

import (
	"context"
	"strings"
	"testing"

	"swarm-gate/internal/security"
)

func TestScopedAgentTokenEnforcesReadOnlyAndAllowShell(t *testing.T) {
	srv, cfg := newTestServer(t)
	readOnly := false
	shellEnabled := true
	allowRaw := true
	cfg.UpdateSettings(&readOnly, &shellEnabled, &allowRaw, nil, nil)

	// Read-only agent token without shell cannot call write or shell tools.
	roCtx := security.WithAgentIdentity(context.Background(), security.AgentIdentity{
		ID:         "rev-1",
		Role:       "rev",
		ReadOnly:   true,
		AllowShell: false,
	})
	if _, err := srv.tools.Call(roCtx, "delete_file", []byte(`{"path":"x.txt"}`)); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("expected read-only agent token error, got: %v", err)
	}
	if _, err := srv.tools.Call(roCtx, "execute_command", []byte(`{"command":"echo hi"}`)); err == nil || !strings.Contains(err.Error(), "shell is disabled") {
		t.Fatalf("expected AllowShell=false error, got: %v", err)
	}
	if _, err := srv.tools.Call(roCtx, "list_directory", []byte(`{"path":"."}`)); err != nil {
		t.Fatalf("expected read-only agent token to be allowed read tool, got: %v", err)
	}

	// Non-read-only agent token with AllowShell=true is allowed shell tool.
	beCtx := security.WithAgentIdentity(context.Background(), security.AgentIdentity{
		ID:         "be-1",
		Role:       "be",
		ReadOnly:   false,
		AllowShell: true,
	})
	if _, err := srv.tools.Call(beCtx, "execute_command", []byte(`{"command":"echo ok"}`)); err != nil {
		t.Fatalf("expected agent token with AllowShell=true to run shell tool, got: %v", err)
	}
}
