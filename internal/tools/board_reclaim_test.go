package tools

import (
	"testing"
	"time"
)

func TestReclaimStaleBoardTasksRequeueThenEscalate(t *testing.T) {
	t.Setenv("SWARM_GATE_BOARD_DIR", t.TempDir())
	path, err := boardFilePath("ws")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	staleTS := now.Add(-20 * time.Minute).Format(time.RFC3339)
	st := boardState{
		Tasks: []boardTask{
			{
				Task:             "t-requeue",
				Area:             "backend",
				Status:           "claimed",
				Agent:            "worker-a",
				RecoveryAttempts: 0,
				CreatedAt:        staleTS,
				UpdatedAt:        staleTS,
				Heartbeat:        staleTS,
			},
			{
				Task:             "t-escalate",
				Area:             "backend",
				Status:           "claimed",
				Agent:            "worker-b",
				RecoveryAttempts: 3,
				CreatedAt:        staleTS,
				UpdatedAt:        staleTS,
				Heartbeat:        staleTS,
			},
		},
	}
	if err := saveBoardState(path, st); err != nil {
		t.Fatal(err)
	}

	actions, err := ReclaimStaleBoardTasks("ws", CrashRecoverySupervisor{StaleAfter: 10 * time.Minute, MaxAttempts: 3}, now)
	if err != nil {
		t.Fatalf("ReclaimStaleBoardTasks failed: %v", err)
	}
	if len(actions) != 2 {
		t.Fatalf("expected 2 actions, got %+v", actions)
	}

	updated, err := loadBoardState(path)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Tasks[0].Status != "pending" || updated.Tasks[0].Agent != "" || updated.Tasks[0].RecoveryAttempts != 1 {
		t.Fatalf("expected t-requeue reset to pending with attempts=1, got %+v", updated.Tasks[0])
	}
	if updated.Tasks[1].Status != "failed" || updated.Tasks[1].RecoveryAttempts != 4 {
		t.Fatalf("expected t-escalate escalated to failed with attempts=4, got %+v", updated.Tasks[1])
	}
}
