package tools

import (
	"context"
	"strings"
	"time"
)

// OrphanedTask describes a claimed task evaluated by CrashRecoverySupervisor.
type OrphanedTask struct {
	Task        string
	Agent       string
	Attempts    int
	HeartbeatAt time.Time
}

// RecoveryAction describes the action chosen for an orphaned claimed task.
type RecoveryAction struct {
	Task   string `json:"task"`
	Agent  string `json:"agent,omitempty"`
	Action string `json:"action"` // "requeue" or "escalate"
	Reason string `json:"reason"`
}

// CrashRecoverySupervisor scans claimed tasks for stale heartbeats and either
// requeues them (up to MaxAttempts) or escalates them for human review.
type CrashRecoverySupervisor struct {
	StaleAfter  time.Duration
	MaxAttempts int
}

// EvaluateOrphans inspects tasks at now and returns deterministic recovery actions.
func (s CrashRecoverySupervisor) EvaluateOrphans(tasks []OrphanedTask, now time.Time) []RecoveryAction {
	staleAfter := s.StaleAfter
	if staleAfter <= 0 {
		staleAfter = 10 * time.Minute
	}
	maxAttempts := s.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	cutoff := now.Add(-staleAfter)
	var actions []RecoveryAction
	for _, t := range tasks {
		id := strings.TrimSpace(t.Task)
		if id == "" || t.HeartbeatAt.IsZero() || !t.HeartbeatAt.Before(cutoff) {
			continue
		}
		if t.Attempts >= maxAttempts {
			actions = append(actions, RecoveryAction{
				Task:   id,
				Agent:  t.Agent,
				Action: "escalate",
				Reason: "heartbeat stale and max recovery attempts exhausted",
			})
			continue
		}
		actions = append(actions, RecoveryAction{
			Task:   id,
			Agent:  t.Agent,
			Action: "requeue",
			Reason: "heartbeat stale; requeued by crash-recovery supervisor",
		})
	}
	return actions
}

// RunOnce lists claimed tasks via listFn, evaluates orphans, and applies each recovery action via applyFn.
func (s CrashRecoverySupervisor) RunOnce(
	ctx context.Context,
	now time.Time,
	listFn func(context.Context) ([]OrphanedTask, error),
	applyFn func(context.Context, RecoveryAction) error,
) ([]RecoveryAction, error) {
	if listFn == nil {
		return nil, nil
	}
	tasks, err := listFn(ctx)
	if err != nil {
		return nil, err
	}
	actions := s.EvaluateOrphans(tasks, now)
	if applyFn != nil {
		for _, act := range actions {
			if err := applyFn(ctx, act); err != nil {
				return actions, err
			}
		}
	}
	return actions, nil
}
