package tools

import (
	"strings"
	"time"
)

// PauseWorkerSlot marks workerID as paused in wsName's worker pool, clearing any
// active task/cooldown. Returns true if a matching slot was updated.
func PauseWorkerSlot(wsName, workerID, reason string) (bool, error) {
	wid := strings.TrimSpace(workerID)
	if wid == "" {
		return false, nil
	}
	path, err := workerPoolFilePath(wsName)
	if err != nil {
		return false, err
	}
	boardMu.Lock()
	defer boardMu.Unlock()

	st, err := loadWorkerPool(path)
	if err != nil {
		return false, err
	}
	idx := -1
	for i := range st.Workers {
		if st.Workers[i].ID == wid {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false, nil
	}
	st.Workers[idx].Status = "paused"
	st.Workers[idx].CurrentTask = ""
	st.Workers[idx].CooldownUntil = ""
	if r := strings.TrimSpace(reason); r != "" {
		st.Workers[idx].Note = r
	}
	if err := saveWorkerPool(path, st); err != nil {
		return false, err
	}
	return true, nil
}

// RequeueAgentBoardTasks resets all claimed board tasks currently owned by agentID
// in wsName back to pending and emits a board event summarizing the requeued tasks.
func RequeueAgentBoardTasks(wsName, agentID, reason string, now time.Time) ([]string, error) {
	aid := strings.TrimSpace(agentID)
	if aid == "" {
		return nil, nil
	}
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
	nowStr := now.UTC().Format(time.RFC3339)
	msg := strings.TrimSpace(reason)
	if msg == "" {
		msg = "requeued after agent token revoked"
	}
	var requeued []string
	for i := range st.Tasks {
		if st.Tasks[i].Status != "claimed" || st.Tasks[i].Agent != aid {
			continue
		}
		st.Tasks[i].Status = "pending"
		st.Tasks[i].Agent = ""
		st.Tasks[i].Heartbeat = ""
		st.Tasks[i].UpdatedAt = nowStr
		st.Tasks[i].Result = msg
		requeued = append(requeued, st.Tasks[i].Task)
	}
	if len(requeued) > 0 {
		st.Events = append(st.Events, boardEvent{
			TS:    nowStr,
			Agent: "control-plane",
			Room:  "general",
			Tag:   "revoke",
			Msg:   "Requeued tasks from revoked agent " + aid + ": " + strings.Join(requeued, ", "),
		})
		if err := saveBoardState(path, st); err != nil {
			return requeued, err
		}
	}
	return requeued, nil
}
