package memory

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// Lesson captures a recurring failure pattern and the verified fix extracted across tasks.
type Lesson struct {
	ID        string    `json:"id"`
	Pattern   string    `json:"pattern"`
	Fix       string    `json:"fix"`
	Tags      []string  `json:"tags,omitempty"`
	Count     int       `json:"count"`
	LastTask  string    `json:"lastTask,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// LessonIndex deduplicates failure patterns across tasks and ranks them by frequency.
type LessonIndex struct {
	mu   sync.Mutex
	byID map[string]*Lesson
}

// NewLessonIndex constructs an empty LessonIndex.
func NewLessonIndex() *LessonIndex {
	return &LessonIndex{byID: make(map[string]*Lesson)}
}

func lessonID(pattern string) string {
	norm := strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(pattern))), " ")
	sum := sha256.Sum256([]byte(norm))
	return "lsn_" + hex.EncodeToString(sum[:6])
}

// Record inserts a new lesson or increments/updates the matching failure pattern.
func (idx *LessonIndex) Record(taskID, pattern, fix string, tags []string, now time.Time) (Lesson, error) {
	pattern = strings.TrimSpace(pattern)
	fix = strings.TrimSpace(fix)
	if pattern == "" || fix == "" {
		return Lesson{}, errors.New("pattern and fix are required")
	}
	id := lessonID(pattern)
	idx.mu.Lock()
	defer idx.mu.Unlock()
	l, ok := idx.byID[id]
	if !ok {
		l = &Lesson{
			ID:      id,
			Pattern: pattern,
		}
		idx.byID[id] = l
	}
	l.Fix = fix
	l.Count++
	l.LastTask = strings.TrimSpace(taskID)
	l.UpdatedAt = now.UTC()
	for _, t := range tags {
		norm := strings.ToLower(strings.TrimSpace(t))
		if norm != "" && !slices.Contains(l.Tags, norm) {
			l.Tags = append(l.Tags, norm)
		}
	}
	cp := *l
	cp.Tags = slices.Clone(l.Tags)
	return cp, nil
}

// Match returns lessons whose pattern, fix, or tags contain query (case-insensitive).
func (idx *LessonIndex) Match(query string) []Lesson {
	q := strings.ToLower(strings.TrimSpace(query))
	idx.mu.Lock()
	defer idx.mu.Unlock()
	var out []Lesson
	for _, l := range idx.byID {
		if q == "" ||
			strings.Contains(strings.ToLower(l.Pattern), q) ||
			strings.Contains(strings.ToLower(l.Fix), q) ||
			slices.Contains(l.Tags, q) {
			cp := *l
			cp.Tags = slices.Clone(l.Tags)
			out = append(out, cp)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

// Top returns up to limit lessons ordered by occurrence count descending.
func (idx *LessonIndex) Top(limit int) []Lesson {
	all := idx.Match("")
	if limit > 0 && len(all) > limit {
		return all[:limit]
	}
	return all
}
