package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// WorkflowStep defines a single step inside a declarative swarm playbook.
type WorkflowStep struct {
	ID        string   `json:"id"`
	Role      string   `json:"role,omitempty"`
	Action    string   `json:"action"`
	DependsOn []string `json:"dependsOn,omitempty"`
	Required  bool     `json:"required,omitempty"`
}

// WorkflowSpec describes a repeatable multi-step swarm playbook loaded from JSON.
type WorkflowSpec struct {
	Name        string         `json:"name"`
	Version     string         `json:"version,omitempty"`
	Description string         `json:"description,omitempty"`
	Steps       []WorkflowStep `json:"steps"`
}

// LoadWorkflowSpec reads, parses, and validates a WorkflowSpec JSON file.
func LoadWorkflowSpec(path string) (WorkflowSpec, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return WorkflowSpec{}, fmt.Errorf("read workflow spec: %w", err)
	}
	return ParseWorkflowSpec(raw)
}

// ParseWorkflowSpec decodes and validates a WorkflowSpec JSON payload.
func ParseWorkflowSpec(raw []byte) (WorkflowSpec, error) {
	var spec WorkflowSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return WorkflowSpec{}, fmt.Errorf("decode workflow spec: %w", err)
	}
	if err := spec.Validate(); err != nil {
		return WorkflowSpec{}, err
	}
	return spec, nil
}

// Validate checks required fields, unknown dependencies, duplicate IDs, and cycles.
func (s WorkflowSpec) Validate() error {
	if strings.TrimSpace(s.Name) == "" {
		return errors.New("workflow name is required")
	}
	if len(s.Steps) == 0 {
		return errors.New("workflow must define at least one step")
	}
	byID := make(map[string]WorkflowStep, len(s.Steps))
	for _, st := range s.Steps {
		id := strings.TrimSpace(st.ID)
		if id == "" {
			return errors.New("workflow step id is required")
		}
		if strings.TrimSpace(st.Action) == "" {
			return fmt.Errorf("workflow step %q action is required", id)
		}
		if _, dup := byID[id]; dup {
			return fmt.Errorf("duplicate workflow step id %q", id)
		}
		byID[id] = st
	}
	for _, st := range s.Steps {
		for _, dep := range st.DependsOn {
			if _, ok := byID[dep]; !ok {
				return fmt.Errorf("workflow step %q depends on unknown step %q", st.ID, dep)
			}
		}
	}
	_, err := s.TopologicalOrder()
	return err
}

// TopologicalOrder returns step IDs in a valid execution order or an error if cyclic.
func (s WorkflowSpec) TopologicalOrder() ([]string, error) {
	byID := make(map[string]WorkflowStep, len(s.Steps))
	for _, st := range s.Steps {
		byID[st.ID] = st
	}
	state := make(map[string]int, len(s.Steps)) // 0=unvisited, 1=visiting, 2=done
	order := make([]string, 0, len(s.Steps))

	var visit func(id string) error
	visit = func(id string) error {
		switch state[id] {
		case 1:
			return fmt.Errorf("cycle detected involving workflow step %q", id)
		case 2:
			return nil
		}
		state[id] = 1
		for _, dep := range byID[id].DependsOn {
			if err := visit(dep); err != nil {
				return err
			}
		}
		state[id] = 2
		order = append(order, id)
		return nil
	}
	for _, st := range s.Steps {
		if state[st.ID] == 0 {
			if err := visit(st.ID); err != nil {
				return nil, err
			}
		}
	}
	return order, nil
}
