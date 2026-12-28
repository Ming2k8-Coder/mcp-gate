package security

import "testing"

func TestEndpointNAT(t *testing.T) {
	nat := NewEndpointNAT()
	if err := nat.SetPolicy(EndpointPolicy{ID: "gem-1", MaxAgents: 2}); err != nil {
		t.Fatalf("SetPolicy failed: %v", err)
	}

	addr1, err := nat.Admit("gem-1", "fe-1")
	if err != nil || addr1 != "gem-1:fe-1" {
		t.Fatalf("unexpected addr1=%q err=%v", addr1, err)
	}
	// Re-admitting an active agent should succeed even at capacity.
	addr2, err := nat.Admit("gem-1", "be-1")
	if err != nil || addr2 != "gem-1:be-1" {
		t.Fatalf("unexpected addr2=%q err=%v", addr2, err)
	}
	if _, err := nat.Admit("gem-1", "fe-1"); err != nil {
		t.Fatalf("re-admit existing agent should succeed, got: %v", err)
	}
	// A third distinct agent must be rejected.
	if _, err := nat.Admit("gem-1", "qa-1"); err == nil {
		t.Fatal("expected max_agents error for third agent")
	}

	nat.Release("gem-1", "fe-1")
	if nat.ActiveCount("gem-1") != 1 {
		t.Fatalf("expected active count 1, got %d", nat.ActiveCount("gem-1"))
	}
	if _, err := nat.Admit("gem-1", "qa-1"); err != nil {
		t.Fatalf("expected qa-1 admitted after release, got: %v", err)
	}

	ep, ag := SplitAgentAddr("gem-1:qa-1")
	if ep != "gem-1" || ag != "qa-1" {
		t.Fatalf("SplitAgentAddr mismatch: ep=%q ag=%q", ep, ag)
	}
}
