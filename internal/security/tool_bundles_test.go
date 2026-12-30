package security

import (
	"strings"
	"testing"
)

func TestToolBundleScopingDenyByDefault(t *testing.T) {
	// Empty bundles deny everything.
	if IsToolAllowedInBundles(nil, "read_file") {
		t.Fatal("empty bundle scope must deny read_file")
	}
	// Unknown bundles grant nothing.
	if IsToolAllowedInBundles([]string{"nonexistent"}, "read_file") {
		t.Fatal("unknown bundle must deny read_file")
	}
	// Named bundle allows members only.
	if !IsToolAllowedInBundles([]string{"read"}, "read_file") {
		t.Fatal("read bundle must allow read_file")
	}
	if IsToolAllowedInBundles([]string{"read"}, "delete_file") {
		t.Fatal("read bundle must deny delete_file")
	}
	if IsToolAllowedInBundles([]string{"read"}, "execute_command") {
		t.Fatal("read bundle must deny execute_command")
	}
	// Combined bundles work as union.
	if !IsToolAllowedInBundles([]string{"git", "board"}, "gh_pr") ||
		!IsToolAllowedInBundles([]string{"git", "board"}, "board") {
		t.Fatal("expected git+board bundles to allow gh_pr and board")
	}
	if err := AssertToolAllowedForAgent(AgentIdentity{ID: "rev-1", AllowedBundles: []string{"read"}}, "delete_file"); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("expected deny error, got %v", err)
	}
}

func TestVerifyAgentTokenPreservesBundles(t *testing.T) {
	raw, entry, err := NewAgentToken("fe-1", "ui", true, false)
	if err != nil {
		t.Fatal(err)
	}
	entry.AllowedBundles = []string{"read", "board"}
	id, ok := VerifyAgentToken([]AgentTokenEntry{entry}, raw)
	if !ok {
		t.Fatal("expected token verification to succeed")
	}
	if len(id.AllowedBundles) != 2 || id.AllowedBundles[0] != "read" || id.AllowedBundles[1] != "board" {
		t.Fatalf("expected AllowedBundles preserved, got %+v", id.AllowedBundles)
	}
}
