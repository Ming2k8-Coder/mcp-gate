package memory

import (
	"testing"
	"time"
)

func TestLessonIndexDedupMatchAndTop(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	idx := NewLessonIndex()

	l1, err := idx.Record("gh-10", "gh pr create targets upstream repo", "pass -R Ming2k8-Coder/swarm-gate", []string{"git", "gh"}, now)
	if err != nil || l1.Count != 1 {
		t.Fatalf("unexpected first record: l=%+v err=%v", l1, err)
	}
	l2, err := idx.Record("gh-22", "  GH PR CREATE   targets upstream repo ", "always pass -R origin repo", []string{"gh", "ci"}, now.Add(time.Minute))
	if err != nil || l2.ID != l1.ID || l2.Count != 2 {
		t.Fatalf("expected deduped count=2 same ID, got l2=%+v err=%v", l2, err)
	}
	if _, err := idx.Record("gh-25", "missing filepath import after split", "run go vet before commit", []string{"go"}, now); err != nil {
		t.Fatal(err)
	}

	top := idx.Top(1)
	if len(top) != 1 || top[0].ID != l1.ID || top[0].Count != 2 {
		t.Fatalf("expected top lesson to be gh pr issue, got %+v", top)
	}
	hits := idx.Match("go")
	if len(hits) != 1 || hits[0].LastTask != "gh-25" {
		t.Fatalf("expected go tag match gh-25, got %+v", hits)
	}
}
