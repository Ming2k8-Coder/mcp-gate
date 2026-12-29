package security

import (
	"context"
	"strings"
	"testing"
)

func TestAgentTokenLifecycleAndVerify(t *testing.T) {
	raw, entry, err := NewAgentToken("fe-1", "ui", false, false)
	if err != nil {
		t.Fatalf("NewAgentToken failed: %v", err)
	}
	if !strings.HasPrefix(raw, "swmag_") {
		t.Fatalf("unexpected token prefix: %q", raw)
	}
	if entry.TokenHash == raw {
		t.Fatalf("token must be hashed, not stored plaintext")
	}

	roRaw, roEntry, err := NewAgentToken("rev-1", "review", true, false)
	if err != nil {
		t.Fatalf("NewAgentToken rev-1 failed: %v", err)
	}
	entries := []AgentTokenEntry{entry, roEntry}

	got, ok := VerifyAgentToken(entries, raw)
	if !ok || got.ID != "fe-1" || got.Role != "ui" || got.ReadOnly {
		t.Fatalf("unexpected verify result for fe-1: ok=%v got=%+v", ok, got)
	}
	gotRO, ok := VerifyAgentToken(entries, roRaw)
	if !ok || gotRO.ID != "rev-1" || !gotRO.ReadOnly {
		t.Fatalf("unexpected verify result for rev-1: ok=%v got=%+v", ok, gotRO)
	}
	if _, ok := VerifyAgentToken(entries, "swmag_wrong"); ok {
		t.Fatalf("expected wrong token to fail")
	}
}

func TestAgentIdentityContext(t *testing.T) {
	if _, ok := AgentIdentityFromContext(context.Background()); ok {
		t.Fatalf("expected empty context to have no identity")
	}
	ctx := WithAgentIdentity(context.Background(), AgentIdentity{ID: "be-1", Role: "rust", AllowShell: true})
	got, ok := AgentIdentityFromContext(ctx)
	if !ok || got.ID != "be-1" || got.Role != "rust" || !got.AllowShell {
		t.Fatalf("unexpected identity from context: ok=%v got=%+v", ok, got)
	}
}
