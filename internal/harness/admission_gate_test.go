package harness

import "testing"

func TestAdmitDestructiveToolFailClosed(t *testing.T) {
	// Non-destructive tool passes.
	if dec := AdmitDestructiveTool(AdmissionRequest{Tool: "read_file", Destructive: false}); !dec.Allowed {
		t.Fatalf("expected non-destructive tool allowed, got %+v", dec)
	}
	// Empty tool name fails closed.
	if dec := AdmitDestructiveTool(AdmissionRequest{}); dec.Allowed {
		t.Fatalf("expected empty tool denied, got %+v", dec)
	}
	// Destructive in read-only mode fails closed.
	if dec := AdmitDestructiveTool(AdmissionRequest{Tool: "delete_file", Destructive: true, ReadOnlyMode: true, Approved: true, ApprovalID: "apr_1"}); dec.Allowed {
		t.Fatalf("expected read-only mode to block destructive tool, got %+v", dec)
	}
	// Destructive without approval fails closed with RequiresApproval=true.
	if dec := AdmitDestructiveTool(AdmissionRequest{Tool: "delete_file", Destructive: true}); dec.Allowed || !dec.RequiresApproval {
		t.Fatalf("expected approval required, got %+v", dec)
	}
	// Destructive with Approved=true but blank ApprovalID still fails closed.
	if dec := AdmitDestructiveTool(AdmissionRequest{Tool: "delete_file", Destructive: true, Approved: true}); dec.Allowed || !dec.RequiresApproval {
		t.Fatalf("expected blank approval ID denied, got %+v", dec)
	}
	// Destructive with approval ID succeeds.
	if dec := AdmitDestructiveTool(AdmissionRequest{Tool: "delete_file", Destructive: true, Approved: true, ApprovalID: "apr_ok"}); !dec.Allowed {
		t.Fatalf("expected approved destructive tool allowed, got %+v", dec)
	}
}

func TestAdmitDestructiveToolWithAuditEmitsOnBlockOnly(t *testing.T) {
	var events []AdmissionAuditEvent
	sink := func(ev AdmissionAuditEvent) {
		events = append(events, ev)
	}

	// Allowed call emits no audit event.
	if dec := AdmitDestructiveToolWithAudit(AdmissionRequest{Tool: "delete_file", Agent: "be-1", Destructive: true, Approved: true, ApprovalID: "apr_99"}, sink); !dec.Allowed {
		t.Fatalf("expected allowed, got %+v", dec)
	}
	if len(events) != 0 {
		t.Fatalf("expected 0 audit events for allowed call, got %d", len(events))
	}

	// Blocked call emits structured audit event.
	dec := AdmitDestructiveToolWithAudit(AdmissionRequest{Tool: "delete_file", Agent: "fe-1", Destructive: true}, sink)
	if dec.Allowed || !dec.RequiresApproval {
		t.Fatalf("expected blocked requiring approval, got %+v", dec)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 audit event, got %d", len(events))
	}
	ev := events[0]
	if ev.EventType != "admission_blocked" || ev.Tool != "delete_file" || ev.Agent != "fe-1" || !ev.RequiresApproval || ev.Allowed || ev.Timestamp == "" {
		t.Fatalf("unexpected audit event: %+v", ev)
	}
}
