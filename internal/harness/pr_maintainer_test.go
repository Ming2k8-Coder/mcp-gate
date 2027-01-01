package harness

import "testing"

func TestPlanPRMaintenanceConflictAndFlakeRetry(t *testing.T) {
	// Conflicting PR triggers rebase.
	if a := PlanPRMaintenance(PRState{Number: 1, Mergeable: "CONFLICTING", CIStatus: "passing"}, 2); a.Action != "rebase" {
		t.Fatalf("expected rebase, got %+v", a)
	}
	// Transient flake within retry budget triggers retry_ci.
	if a := PlanPRMaintenance(PRState{Number: 2, Mergeable: "MERGEABLE", CIStatus: "failing", CIFailureLog: "dial tcp: i/o timeout", FlakeRetries: 0}, 2); a.Action != "retry_ci" {
		t.Fatalf("expected retry_ci, got %+v", a)
	}
	// Exhausted flake retries escalate.
	if a := PlanPRMaintenance(PRState{Number: 3, Mergeable: "MERGEABLE", CIStatus: "failing", CIFailureLog: "i/o timeout", FlakeRetries: 2}, 2); a.Action != "escalate" {
		t.Fatalf("expected escalate after retries exhausted, got %+v", a)
	}
	// Deterministic failure escalates immediately.
	if a := PlanPRMaintenance(PRState{Number: 4, Mergeable: "MERGEABLE", CIStatus: "failing", CIFailureLog: "FAIL TestFoo: expected 2 got 3"}, 2); a.Action != "escalate" {
		t.Fatalf("expected escalate for deterministic failure, got %+v", a)
	}
	// Passing and mergeable PR is merge_ready.
	if a := PlanPRMaintenance(PRState{Number: 5, Mergeable: "MERGEABLE", CIStatus: "passing"}, 2); a.Action != "merge_ready" {
		t.Fatalf("expected merge_ready, got %+v", a)
	}
}
