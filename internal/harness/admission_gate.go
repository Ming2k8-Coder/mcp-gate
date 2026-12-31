package harness

import (
	"fmt"
	"strings"
	"time"
)

// AdmissionRequest describes a tool invocation evaluated by the fail-closed admission gate.
type AdmissionRequest struct {
	Tool         string
	Agent        string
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

// AdmissionAuditEvent captures a structured audit record emitted when the
// admission gate blocks a destructive or invalid tool invocation.
type AdmissionAuditEvent struct {
	Timestamp        string `json:"ts"`
	EventType        string `json:"eventType"`
	Tool             string `json:"tool"`
	Agent            string `json:"agent,omitempty"`
	Destructive      bool   `json:"destructive"`
	ReadOnlyMode     bool   `json:"readOnlyMode,omitempty"`
	Approved         bool   `json:"approved,omitempty"`
	ApprovalID       string `json:"approvalId,omitempty"`
	Allowed          bool   `json:"allowed"`
	RequiresApproval bool   `json:"requiresApproval,omitempty"`
	Reason           string `json:"reason"`
}

// AdmissionAuditSink receives structured audit events emitted on blocked calls.
type AdmissionAuditSink func(AdmissionAuditEvent)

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

// AdmitDestructiveToolWithAudit evaluates req via AdmitDestructiveTool and emits
// a structured AdmissionAuditEvent to sink whenever the call is blocked.
func AdmitDestructiveToolWithAudit(req AdmissionRequest, sink AdmissionAuditSink) AdmissionDecision {
	dec := AdmitDestructiveTool(req)
	if !dec.Allowed && sink != nil {
		sink(AdmissionAuditEvent{
			Timestamp:        time.Now().UTC().Format(time.RFC3339),
			EventType:        "admission_blocked",
			Tool:             strings.TrimSpace(req.Tool),
			Agent:            strings.TrimSpace(req.Agent),
			Destructive:      req.Destructive,
			ReadOnlyMode:     req.ReadOnlyMode,
			Approved:         req.Approved,
			ApprovalID:       strings.TrimSpace(req.ApprovalID),
			Allowed:          false,
			RequiresApproval: dec.RequiresApproval,
			Reason:           dec.Reason,
		})
	}
	return dec
}
