package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"swarm-gate/internal/harness"
	"swarm-gate/internal/security"
)

func TestRegistryDefaultDLPRedactsSecretsFromToolOutput(t *testing.T) {
	reg, _, dir := newTestRegistry(t)
	wsName := filepath.Base(dir)
	secretFile := filepath.Join(dir, "leak.txt")
	fakePAT := "ghp_" + strings.Repeat("a", 36)
	if err := os.WriteFile(secretFile, []byte("token="+fakePAT+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"workspace": wsName, "path": "leak.txt"})
	out, err := reg.Call(context.Background(), "read_file", raw)
	if err != nil {
		t.Fatalf("read_file failed: %v", err)
	}
	if strings.Contains(out, fakePAT) {
		t.Fatalf("expected fake GitHub PAT to be redacted, got: %s", out)
	}
	if !strings.Contains(out, "[REDACTED_GITHUB_TOKEN]") {
		t.Fatalf("expected [REDACTED_GITHUB_TOKEN] marker, got: %s", out)
	}
}

func TestRegistryDestructiveAdmissionPolicyBlocksAndAudits(t *testing.T) {
	reg, _, dir := newTestRegistry(t)
	wsName := filepath.Base(dir)
	target := filepath.Join(dir, "temp.txt")
	if err := os.WriteFile(target, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}

	var events []harness.AdmissionAuditEvent
	reg.SetDestructiveAdmissionPolicy(true, func(ev harness.AdmissionAuditEvent) {
		events = append(events, ev)
	})

	ctx := security.WithAgentIdentity(context.Background(), security.AgentIdentity{ID: "worker-1", Role: "worker"})
	rawNoApproval, _ := json.Marshal(map[string]any{"workspace": wsName, "path": "temp.txt"})
	if _, err := reg.Call(ctx, "delete_file", rawNoApproval); err == nil {
		t.Fatalf("expected delete_file without approvalId to be blocked")
	}
	if len(events) != 1 || events[0].Agent != "worker-1" || events[0].Tool != "delete_file" || !events[0].RequiresApproval {
		t.Fatalf("unexpected admission audit events: %+v", events)
	}

	// File must still exist.
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("expected file to remain after blocked delete: %v", err)
	}

	// Providing an explicit approvalId allows execution.
	rawApproved, _ := json.Marshal(map[string]any{"workspace": wsName, "path": "temp.txt", "approvalId": "apr-123"})
	if _, err := reg.Call(ctx, "delete_file", rawApproved); err != nil {
		t.Fatalf("expected delete_file with approvalId to succeed, got: %v", err)
	}
}
