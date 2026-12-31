package tools

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// JournalEntry records a single completed step protected by an idempotency key.
type JournalEntry struct {
	TaskID         string    `json:"taskId"`
	IdempotencyKey string    `json:"idempotencyKey"`
	Step           string    `json:"step"`
	Output         string    `json:"output,omitempty"`
	CompletedAt    time.Time `json:"completedAt"`
}

// CheckpointJournal persists completed task steps to an append-only JSONL file
// so restarted tasks can skip already-executed idempotent steps.
type CheckpointJournal struct {
	mu     sync.Mutex
	path   string
	loaded bool
	byKey  map[string]JournalEntry
}

// NewCheckpointJournal constructs a CheckpointJournal backed by path (in-memory if empty).
func NewCheckpointJournal(path string) *CheckpointJournal {
	return &CheckpointJournal{
		path:  strings.TrimSpace(path),
		byKey: make(map[string]JournalEntry),
	}
}

func journalMapKey(taskID, idempotencyKey string) string {
	return strings.TrimSpace(taskID) + "\x00" + strings.TrimSpace(idempotencyKey)
}

func (j *CheckpointJournal) loadLocked() error {
	if j.loaded {
		return nil
	}
	j.loaded = true
	if j.path == "" {
		return nil
	}
	f, err := os.Open(j.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e JournalEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			continue
		}
		if e.TaskID != "" && e.IdempotencyKey != "" {
			j.byKey[journalMapKey(e.TaskID, e.IdempotencyKey)] = e
		}
	}
	return sc.Err()
}

// Lookup returns the recorded entry if (taskID, idempotencyKey) already completed.
func (j *CheckpointJournal) Lookup(taskID, idempotencyKey string) (JournalEntry, bool, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := j.loadLocked(); err != nil {
		return JournalEntry{}, false, err
	}
	e, ok := j.byKey[journalMapKey(taskID, idempotencyKey)]
	return e, ok, nil
}

// Record appends a completed step entry idempotently. Returns (entry, duplicate, err).
func (j *CheckpointJournal) Record(taskID, idempotencyKey, step, output string, now time.Time) (JournalEntry, bool, error) {
	taskID = strings.TrimSpace(taskID)
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if taskID == "" || idempotencyKey == "" {
		return JournalEntry{}, false, errors.New("taskId and idempotencyKey are required")
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := j.loadLocked(); err != nil {
		return JournalEntry{}, false, err
	}
	mk := journalMapKey(taskID, idempotencyKey)
	if existing, ok := j.byKey[mk]; ok {
		return existing, true, nil
	}
	entry := JournalEntry{
		TaskID:         taskID,
		IdempotencyKey: idempotencyKey,
		Step:           strings.TrimSpace(step),
		Output:         output,
		CompletedAt:    now.UTC(),
	}
	if j.path != "" {
		if err := os.MkdirAll(filepath.Dir(j.path), 0o700); err != nil {
			return JournalEntry{}, false, err
		}
		line, err := json.Marshal(entry)
		if err != nil {
			return JournalEntry{}, false, err
		}
		f, err := os.OpenFile(j.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return JournalEntry{}, false, err
		}
		_, writeErr := fmt.Fprintf(f, "%s\n", line)
		closeErr := f.Close()
		if writeErr != nil {
			return JournalEntry{}, false, writeErr
		}
		if closeErr != nil {
			return JournalEntry{}, false, closeErr
		}
	}
	j.byKey[mk] = entry
	return entry, false, nil
}
