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
