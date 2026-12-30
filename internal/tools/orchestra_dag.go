package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DAGTaskNode represents a single task node in a runtime goal-to-DAG plan.
type DAGTaskNode struct {
	ID        string   `json:"id"`
	Area      string   `json:"area,omitempty"`
	DependsOn []string `json:"dependsOn,omitempty"`
}

// PlanDAG validates dependencies, detects cycles, and returns topological
// execution order (Kahn's algorithm) with deterministic lexicographical tie-breaking.
func PlanDAG(nodes []DAGTaskNode) ([]string, error) {
	if len(nodes) == 0 {
		return nil, nil
	}
	exists := make(map[string]bool, len(nodes))
	inDeg := make(map[string]int, len(nodes))
	adj := make(map[string][]string, len(nodes))

	for _, n := range nodes {
		id := strings.TrimSpace(n.ID)
		if id == "" {
			return nil, errors.New("DAG node id is required")
		}
		if exists[id] {
			return nil, fmt.Errorf("duplicate DAG node %q", id)
		}
		exists[id] = true
		inDeg[id] = 0
	}
	for _, n := range nodes {
		id := strings.TrimSpace(n.ID)
		for _, dep := range n.DependsOn {
			d := strings.TrimSpace(dep)
			if d == "" {
				continue
			}
			if !exists[d] {
				return nil, fmt.Errorf("node %q depends on unknown node %q", id, d)
			}
			adj[d] = append(adj[d], id)
			inDeg[id]++
		}
	}

	var queue []string
	for id, deg := range inDeg {
		if deg == 0 {
			queue = append(queue, id)
		}
	}
	sort.Strings(queue)

	order := make([]string, 0, len(nodes))
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		order = append(order, curr)
		for _, nxt := range adj[curr] {
			inDeg[nxt]--
			if inDeg[nxt] == 0 {
				queue = append(queue, nxt)
				sort.Strings(queue)
			}
		}
	}
	if len(order) != len(nodes) {
		return nil, errors.New("DAG contains a dependency cycle")
	}
	return order, nil
}

// RunStepState tracks the offline checkpoint state for one step in a workflow run.
type RunStepState struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"` // pending | running | done | failed
	Attempts  int       `json:"attempts"`
	LastError string    `json:"lastError,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// RunCheckpoint captures an entire workflow run so it can resume offline without
// any hosted control plane.
type RunCheckpoint struct {
	RunID     string                  `json:"runId"`
	Order     []string                `json:"order"`
	Steps     map[string]RunStepState `json:"steps"`
	UpdatedAt time.Time               `json:"updatedAt"`
}

// NewRunCheckpoint builds a checkpoint initialized from a validated DAG.
func NewRunCheckpoint(runID string, nodes []DAGTaskNode, now time.Time) (RunCheckpoint, error) {
	order, err := PlanDAG(nodes)
	if err != nil {
		return RunCheckpoint{}, err
	}
	steps := make(map[string]RunStepState, len(order))
	for _, id := range order {
		steps[id] = RunStepState{ID: id, Status: "pending", UpdatedAt: now.UTC()}
	}
	return RunCheckpoint{
		RunID:     strings.TrimSpace(runID),
		Order:     order,
		Steps:     steps,
		UpdatedAt: now.UTC(),
	}, nil
}

// NextPendingStep returns the first pending/failed step in topological order
// whose preceding steps are all marked done.
func (c *RunCheckpoint) NextPendingStep() (string, bool) {
	for _, id := range c.Order {
		st, ok := c.Steps[id]
		if !ok {
			continue
		}
		if st.Status == "pending" || st.Status == "failed" {
			return id, true
		}
		if st.Status == "running" {
			return "", false
		}
	}
	return "", false
}

// MarkStep updates a step's state and timestamp.
func (c *RunCheckpoint) MarkStep(id, status, errMsg string, now time.Time) error {
	st, ok := c.Steps[id]
	if !ok {
		return fmt.Errorf("unknown step %q", id)
	}
	st.Status = status
	st.Attempts++
	st.LastError = strings.TrimSpace(errMsg)
	st.UpdatedAt = now.UTC()
	c.Steps[id] = st
	c.UpdatedAt = now.UTC()
	return nil
}

// SaveRunCheckpoint atomically writes cp to path with 0600 permissions.
func SaveRunCheckpoint(path string, cp RunCheckpoint) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".run-*.tmp")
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
	return os.Rename(tmpName, path)
}

// LoadRunCheckpoint restores a previously persisted RunCheckpoint from path.
func LoadRunCheckpoint(path string) (RunCheckpoint, error) {
	var cp RunCheckpoint
	data, err := os.ReadFile(path)
	if err != nil {
		return cp, err
	}
	if err := json.Unmarshal(data, &cp); err != nil {
		return cp, err
	}
	return cp, nil
}
