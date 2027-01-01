package harness

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestWorkflowSpecLoadOrderAndCycleDetection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "playbook.json")
	raw := `{
		"name": "pr-ship",
		"version": "1",
		"steps": [
			{"id": "open-pr", "role": "be", "action": "gh_pr create", "dependsOn": ["verify"]},
			{"id": "edit", "role": "be", "action": "apply_edits"},
			{"id": "verify", "role": "qa", "action": "run_checks", "dependsOn": ["edit"], "required": true}
		]
	}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	spec, err := LoadWorkflowSpec(path)
	if err != nil {
		t.Fatalf("LoadWorkflowSpec failed: %v", err)
	}
	order, err := spec.TopologicalOrder()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"edit", "verify", "open-pr"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}

	// Cycle must fail validation.
	cyclic := `{"name":"bad","steps":[{"id":"a","action":"x","dependsOn":["b"]},{"id":"b","action":"y","dependsOn":["a"]}]}`
	if _, err := ParseWorkflowSpec([]byte(cyclic)); err == nil {
		t.Fatal("expected cycle error")
	}

	// Unknown dependency must fail validation.
	unknown := `{"name":"bad","steps":[{"id":"a","action":"x","dependsOn":["missing"]}]}`
	if _, err := ParseWorkflowSpec([]byte(unknown)); err == nil {
		t.Fatal("expected unknown dependency error")
	}
}
