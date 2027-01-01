package adapters

import (
	"encoding/json"
	"os"
	"testing"
)

func TestSetupAllClientsIdempotentAndValidJSON(t *testing.T) {
	dir := t.TempDir()
	res, err := SetupAllClients(dir, "/usr/local/bin/swarm-gate", "fast", false)
	if err != nil {
		t.Fatalf("SetupAllClients failed: %v", err)
	}
	if len(res) != 5 {
		t.Fatalf("expected 5 clients, got %d", len(res))
	}
	for _, r := range res {
		if !r.Written || r.Skipped {
			t.Fatalf("expected written=true skipped=false for %s: %+v", r.Client, r)
		}
		raw, err := os.ReadFile(r.Path)
		if err != nil {
			t.Fatalf("read %s: %v", r.Path, err)
		}
		if !json.Valid(raw) {
			t.Fatalf("invalid JSON written to %s:\n%s", r.Path, string(raw))
		}
	}

	// Second call without force skips all 5 existing configs.
	res2, err := SetupAllClients(dir, "swarm-gate", "full", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res2 {
		if r.Written || !r.Skipped {
			t.Fatalf("expected skipped=true on second run for %s: %+v", r.Client, r)
		}
	}
}
