package harness

import "strings"

// PRState summarizes mergeability and CI status of an open pull request.
type PRState struct {
	Number       int
	HeadBranch   string
	Mergeable    string // "MERGEABLE", "CONFLICTING", "UNKNOWN"
	CIStatus     string // "passing", "failing", "pending"
	CIFailureLog string
	FlakeRetries int
}

// MaintenanceAction is the deterministic remediation chosen by the PR maintainer role.
type MaintenanceAction struct {
	PR     int    `json:"pr"`
	Action string `json:"action"` // "rebase", "retry_ci", "wait", "merge_ready", "escalate"
	Reason string `json:"reason"`
}

var knownFlakePatterns = []string{
	"timeout",
	"connection reset",
	"i/o timeout",
	"rate limit",
	"temporary failure",
	"503 service unavailable",
}

// IsFlakyCIFailure reports whether failureLog matches common transient CI flake signatures.
func IsFlakyCIFailure(failureLog string) bool {
	low := strings.ToLower(failureLog)
	for _, pat := range knownFlakePatterns {
		if strings.Contains(low, pat) {
			return true
		}
	}
	return false
}

// PlanPRMaintenance decides the next step for an open PR: rebase on conflicts,
// retry transient CI flakes up to maxFlakeRetries, wait on pending CI, or escalate.
func PlanPRMaintenance(pr PRState, maxFlakeRetries int) MaintenanceAction {
	if maxFlakeRetries <= 0 {
		maxFlakeRetries = 2
	}
	if strings.EqualFold(pr.Mergeable, "CONFLICTING") {
		return MaintenanceAction{PR: pr.Number, Action: "rebase", Reason: "PR has merge conflicts with base branch"}
	}
	switch strings.ToLower(strings.TrimSpace(pr.CIStatus)) {
	case "pending":
		return MaintenanceAction{PR: pr.Number, Action: "wait", Reason: "CI checks still running"}
	case "failing":
		if IsFlakyCIFailure(pr.CIFailureLog) && pr.FlakeRetries < maxFlakeRetries {
			return MaintenanceAction{PR: pr.Number, Action: "retry_ci", Reason: "transient CI flake detected"}
		}
		return MaintenanceAction{PR: pr.Number, Action: "escalate", Reason: "deterministic CI failure or flake retries exhausted"}
	case "passing":
		return MaintenanceAction{PR: pr.Number, Action: "merge_ready", Reason: "PR is clean and all checks pass"}
	default:
		return MaintenanceAction{PR: pr.Number, Action: "wait", Reason: "unknown CI state"}
	}
}
