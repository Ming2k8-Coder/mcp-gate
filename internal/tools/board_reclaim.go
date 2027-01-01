package tools

import (
	"context"
	"strings"
	"time"
)

// ReclaimStaleBoardTasks evaluates claimed tasks in wsName's board using sup,
// requeueing stale tasks back to pending (up to MaxAttempts) or escalating them
// to failed for operator review.
func ReclaimStaleBoardTasks(wsName string, sup CrashRecoverySupervisor, now time.Time) ([]RecoveryAction, error) {
	path, err := boardFilePath(wsName)
	if err != nil {
		return nil, err
	}
	boardMu.Lock()
	defer boardMu.Unlock()

	st, err := loadBoardState(path)
	if err != nil {
		return nil, err
	}
	nowUTC := now.UTC()
	nowStr := nowUTC.Format(time.RFC3339)

	actions, err := sup.RunOnce(
		context.Background(),
		nowUTC,
		func(context.Context) ([]OrphanedTask, error) {
			var claimed []OrphanedTask
			for _, t := range st.Tasks {
				if t.Status != "claimed" {
					continue
				}
				hbStr := t.Heartbeat
				if hbStr == "" {
					hbStr = t.UpdatedAt
				}
				hb, parseErr := time.Parse(time.RFC3339, hbStr)
				if parseErr != nil {
					continue
				}
				claimed = append(claimed, OrphanedTask{
					Task:        t.Task,
					Agent:       t.Agent,
					Attempts:    t.RecoveryAttempts,
					HeartbeatAt: hb,
				})
			}
			return claimed, nil
		},
		func(_ context.Context, act RecoveryAction) error {
			for i := range st.Tasks {
				if st.Tasks[i].Task != act.Task || st.Tasks[i].Status != "claimed" {
					continue
				}
				prev := st.Tasks[i].Agent
				st.Tasks[i].UpdatedAt = nowStr
				st.Tasks[i].Heartbeat = ""
				st.Tasks[i].RecoveryAttempts++
				if act.Action == "escalate" {
					st.Tasks[i].Status = "failed"
					st.Tasks[i].Result = act.Reason
				} else {
					st.Tasks[i].Status = "pending"
					st.Tasks[i].Agent = ""
					st.Tasks[i].Result = "requeued by crash-recovery supervisor (stale lock from " + prev + ")"
				}
				st.Events = append(st.Events, boardEvent{
					TS:    nowStr,
					Agent: "supervisor",
					Room:  "general",
					Tag:   "recovery",
					Msg:   act.Action + " task " + act.Task + " from " + strings.TrimSpace(prev) + ": " + act.Reason,
				})
				break
			}
			return nil
		},
	)
	if err != nil {
		return actions, err
	}
	if len(actions) > 0 {
		if err := saveBoardState(path, st); err != nil {
			return actions, err
		}
	}
	return actions, nil
}
