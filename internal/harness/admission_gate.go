package harness

import (
	"fmt"
	"strings"
)

// AdmissionRequest describes a tool invocation evaluated by the fail-closed admission gate.
type AdmissionRequest struct {
	Tool         string
	Destructive  bool
	ReadOnlyMode bool
	Approved     bool
	ApprovalID   string
}

// AdmissionDecision is the outcome of evaluating an AdmissionRequest.
type AdmissionDecision struct {
	Allowed          bool   `json:"allowed"`
	RequiresApproval bool   `json:"requiresApproval,omitempty"`
	Reason           string `json:"reason,omitempty"`
}

// AdmitDestructiveTool enforces a fail-closed policy for destructive tools:
// they are denied in read-only mode and require an explicit approval ID otherwise.
func AdmitDestructiveTool(req AdmissionRequest) AdmissionDecision {
	tool := strings.TrimSpace(req.Tool)
	if tool == "" {
		return AdmissionDecision{
			Allowed: false,
			Reason:  "tool name is required",
		}
	}
	if !req.Destructive {
		return AdmissionDecision{Allowed: true}
	}
	if req.ReadOnlyMode {
		return AdmissionDecision{
			Allowed: false,
			Reason:  fmt.Sprintf("destructive tool %q blocked in read-only mode", tool),
		}
	}
	if !req.Approved || strings.TrimSpace(req.ApprovalID) == "" {
		return AdmissionDecision{
			Allowed:          false,
			RequiresApproval: true,
			Reason:           fmt.Sprintf("destructive tool %q requires explicit approval ID", tool),
		}
	}
	return AdmissionDecision{
		Allowed: true,
		Reason:  fmt.Sprintf("admitted with approval %s", strings.TrimSpace(req.ApprovalID)),
	}
}
