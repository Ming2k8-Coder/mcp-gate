package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// LocalLLMFallbackEndpoint is assigned when all cloud accounts are exhausted during handoff.
const LocalLLMFallbackEndpoint = "local-llm"

// TaskHandoffCheckpoint packages minimal context so account B (or local-llm)
// can resume an interrupted task cleanly without losing branch or edit state.
type TaskHandoffCheckpoint struct {
	TaskID             string    `json:"taskId"`
	Role               string    `json:"role,omitempty"`
	FromAccount        string    `json:"fromAccount"`
	ToAccount          string    `json:"toAccount"`
	FallbackLocalLLM   bool      `json:"fallbackLocalLlm,omitempty"`
	Branch             string    `json:"branch,omitempty"`
	Worktree           string    `json:"worktree,omitempty"`
	LastPingNote       string    `json:"lastPingNote,omitempty"`
	RollbackSnapshotID string    `json:"rollbackSnapshotId,omitempty"`
	PendingSummary     string    `json:"pendingSummary,omitempty"`
	Reason             string    `json:"reason,omitempty"`
	Status             string    `json:"status"` // pending | claimed
	CreatedAt          time.Time `json:"createdAt"`
	ClaimedAt          time.Time `json:"claimedAt,omitempty"`
}

// HandoffRequest supplies context for creating a seamless task handoff checkpoint.
type HandoffRequest struct {
	TaskID             string
	Role               string
	FromAccount        string
	Branch             string
	Worktree           string
	LastPingNote       string
	RollbackSnapshotID string
	PendingSummary     string
	Reason             string
}

// HandoffManager coordinates cross-account task handoffs with optional 0600 JSON persistence.
type HandoffManager struct {
	mu        sync.Mutex
	storePath string
	items     map[string]TaskHandoffCheckpoint
}

// NewHandoffManager creates a HandoffManager; pass empty storePath for in-memory only.
func NewHandoffManager(storePath string) (*HandoffManager, error) {
	m := &HandoffManager{
		storePath: strings.TrimSpace(storePath),
		items:     make(map[string]TaskHandoffCheckpoint),
	}
	if m.storePath != "" {
		if err := m.loadLocked(); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// CreateHandoff selects the best replacement account via router (falling back to local-llm
// when every cloud account is exhausted/cooling down) and persists the checkpoint.
func (m *HandoffManager) CreateHandoff(router *WeightedRouter, req HandoffRequest, now time.Time) (TaskHandoffCheckpoint, error) {
	tid := strings.TrimSpace(req.TaskID)
	if tid == "" {
		return TaskHandoffCheckpoint{}, errors.New("taskId is required for handoff")
	}
	toAcc := LocalLLMFallbackEndpoint
	fallback := true
	if router != nil {
		if dec, err := router.Route(req.Role, now); err == nil && dec.EndpointID != "" && dec.EndpointID != req.FromAccount {
			toAcc = dec.EndpointID
			fallback = false
		}
	}
	cp := TaskHandoffCheckpoint{
		TaskID:             tid,
		Role:               strings.TrimSpace(req.Role),
		FromAccount:        strings.TrimSpace(req.FromAccount),
		ToAccount:          toAcc,
		FallbackLocalLLM:   fallback,
		Branch:             strings.TrimSpace(req.Branch),
		Worktree:           strings.TrimSpace(req.Worktree),
		LastPingNote:       strings.TrimSpace(req.LastPingNote),
		RollbackSnapshotID: strings.TrimSpace(req.RollbackSnapshotID),
		PendingSummary:     strings.TrimSpace(req.PendingSummary),
		Reason:             strings.TrimSpace(req.Reason),
		Status:             "pending",
		CreatedAt:          now.UTC(),
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[tid] = cp
	if err := m.saveLocked(); err != nil {
		return TaskHandoffCheckpoint{}, err
	}
	return cp, nil
}

// ClaimHandoff transitions a pending checkpoint to claimed by toAccount.
func (m *HandoffManager) ClaimHandoff(taskID, toAccount string, now time.Time) (TaskHandoffCheckpoint, error) {
	tid := strings.TrimSpace(taskID)
	acc := strings.TrimSpace(toAccount)
	m.mu.Lock()
	defer m.mu.Unlock()
	cp, ok := m.items[tid]
	if !ok {
		return TaskHandoffCheckpoint{}, fmt.Errorf("handoff checkpoint %q not found", tid)
	}
	if cp.ToAccount != "" && acc != "" && cp.ToAccount != acc {
		return TaskHandoffCheckpoint{}, fmt.Errorf("handoff %q assigned to %q, not %q", tid, cp.ToAccount, acc)
	}
	cp.Status = "claimed"
	cp.ClaimedAt = now.UTC()
	m.items[tid] = cp
	if err := m.saveLocked(); err != nil {
		return TaskHandoffCheckpoint{}, err
	}
	return cp, nil
}

// ListHandoffs returns all checkpoints ordered by TaskID.
func (m *HandoffManager) ListHandoffs() []TaskHandoffCheckpoint {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]TaskHandoffCheckpoint, 0, len(m.items))
	for _, cp := range m.items {
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TaskID < out[j].TaskID })
	return out
}

func (m *HandoffManager) loadLocked() error {
	data, err := os.ReadFile(m.storePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	var list []TaskHandoffCheckpoint
	if err := json.Unmarshal(data, &list); err != nil {
		return err
	}
	for _, cp := range list {
		if cp.TaskID != "" {
			m.items[cp.TaskID] = cp
		}
	}
	return nil
}

func (m *HandoffManager) saveLocked() error {
	if m.storePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(m.storePath), 0o700); err != nil {
		return err
	}
	list := make([]TaskHandoffCheckpoint, 0, len(m.items))
	for _, cp := range m.items {
		list = append(list, cp)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].TaskID < list[j].TaskID })
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(m.storePath), ".handoffs-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, m.storePath)
}
