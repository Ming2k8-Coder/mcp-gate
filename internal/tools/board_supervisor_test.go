package tools

import (
	"context"
	"testing"
	"time"
)

func TestCrashRecoverySupervisorEvaluateAndRunOnce(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	sup := CrashRecoverySupervisor{
		StaleAfter:  5 * time.Minute,
		MaxAttempts: 2,
	}
	tasks := []OrphanedTask{
		{Task: "fresh-1", Agent: "a", Attempts: 0, HeartbeatAt: now.Add(-2 * time.Minute)},
		{Task: "stale-requeue", Agent: "b", Attempts: 1, HeartbeatAt: now.Add(-10 * time.Minute)},
		{Task: "stale-escalate", Agent: "c", Attempts: 2, HeartbeatAt: now.Add(-15 * time.Minute)},
	}

	var applied []RecoveryAction
	actions, err := sup.RunOnce(
		context.Background(),
		now,
		func(context.Context) ([]OrphanedTask, error) { return tasks, nil },
		func(_ context.Context, act RecoveryAction) error {
			applied = append(applied, act)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("RunOnce failed: %v", err)
	}
	if len(actions) != 2 || len(applied) != 2 {
		t.Fatalf("expected 2 recovery actions, got actions=%+v applied=%+v", actions, applied)
	}
	if actions[0].Task != "stale-requeue" || actions[0].Action != "requeue" {
		t.Fatalf("unexpected action[0]: %+v", actions[0])
	}
	if actions[1].Task != "stale-escalate" || actions[1].Action != "escalate" {
		t.Fatalf("unexpected action[1]: %+v", actions[1])
	}
}
