package tools

import (
	"path/filepath"
	"testing"
	"time"
)

func TestCheckpointJournalIdempotencyAndResume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal.jsonl")
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

	j1 := NewCheckpointJournal(path)
	e, dup, err := j1.Record("gh-363", "step-1-commit", "git_commit", "sha=abc123", now)
	if err != nil || dup || e.Output != "sha=abc123" {
		t.Fatalf("unexpected first record: e=%+v dup=%v err=%v", e, dup, err)
	}

	// Duplicate key returns existing record without overwriting.
	eDup, dup, err := j1.Record("gh-363", "step-1-commit", "git_commit", "sha=other", now.Add(time.Minute))
	if err != nil || !dup || eDup.Output != "sha=abc123" {
		t.Fatalf("expected duplicate hit preserving original output, got e=%+v dup=%v err=%v", eDup, dup, err)
	}

	// Reload from disk in fresh instance simulates crash recovery resume.
	j2 := NewCheckpointJournal(path)
	found, ok, err := j2.Lookup("gh-363", "step-1-commit")
	if err != nil || !ok || found.Output != "sha=abc123" {
		t.Fatalf("expected persisted entry after reload, got found=%+v ok=%v err=%v", found, ok, err)
	}
	if _, ok, _ := j2.Lookup("gh-363", "step-2-pr"); ok {
		t.Fatal("expected unrecorded step to miss")
	}
}
