package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"swarm-gate/internal/config"
	"swarm-gate/internal/tools"
)

func TestAgentLinksRevokePausesWorkerAndRequeuesTasks(t *testing.T) {
	home := t.TempDir()
	proj := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("SWARM_GATE_BOARD_DIR", filepath.Join(home, "board"))
	t.Setenv("SWARM_GATE_AGENT_LINKS_FILE", filepath.Join(home, "agent_links.json"))

	defaultAgentLinks.mu.Lock()
	defaultAgentLinks.loaded = false
	defaultAgentLinks.path = ""
	defaultAgentLinks.entries = nil
	defaultAgentLinks.mu.Unlock()

	cfg, err := config.NewState(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.SetProject(proj); err != nil {
		t.Fatal(err)
	}
	wsName := cfg.ListWorkspaces()[0].Name
	reg := tools.NewRegistry(cfg)
	srv := New(cfg, reg, nil, nil)

	// 1. Generate agent link.
	genBody, _ := json.Marshal(map[string]any{"id": "worker-rev", "role": "worker"})
	genRR := httptest.NewRecorder()
	srv.handleAgentLinksGenerate(genRR, httptest.NewRequest(http.MethodPost, "/api/agent-links/generate", bytes.NewReader(genBody)))
	if genRR.Code != http.StatusOK {
		t.Fatalf("generate failed: %d %s", genRR.Code, genRR.Body.String())
	}

	// 2. Register worker slot and claim a board task as worker-rev.
	regWorker, _ := json.Marshal(map[string]any{"workspace": wsName, "action": "register", "worker": "worker-rev", "role": "worker"})
	if _, err := reg.Call(context.Background(), "worker_pool", regWorker); err != nil {
		t.Fatalf("worker register failed: %v", err)
	}
	enq, _ := json.Marshal(map[string]any{"workspace": wsName, "action": "enqueue", "task": "t-rev", "area": "core"})
	if _, err := reg.Call(context.Background(), "board", enq); err != nil {
		t.Fatalf("board enqueue failed: %v", err)
	}
	claim, _ := json.Marshal(map[string]any{"workspace": wsName, "action": "claim", "task": "t-rev", "agent": "worker-rev"})
	if _, err := reg.Call(context.Background(), "board", claim); err != nil {
		t.Fatalf("board claim failed: %v", err)
	}

	// 3. Revoke agent link -> must pause slot and requeue task.
	revBody, _ := json.Marshal(map[string]any{"id": "worker-rev"})
	revRR := httptest.NewRecorder()
	srv.handleAgentLinksRevoke(revRR, httptest.NewRequest(http.MethodPost, "/api/agent-links/revoke", bytes.NewReader(revBody)))
	if revRR.Code != http.StatusOK {
		t.Fatalf("revoke failed: %d %s", revRR.Code, revRR.Body.String())
	}
	var resp struct {
		OK               bool     `json:"ok"`
		Removed          int      `json:"removed"`
		PausedWorkspaces []string `json:"pausedWorkspaces"`
		RequeuedTasks    []string `json:"requeuedTasks"`
	}
	if err := json.Unmarshal(revRR.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if resp.Removed != 1 || len(resp.PausedWorkspaces) != 1 || len(resp.RequeuedTasks) != 1 || resp.RequeuedTasks[0] != "t-rev" {
		t.Fatalf("unexpected revoke response: %+v", resp)
	}

	// 4. Verify worker slot is paused.
	wsStatus, _ := json.Marshal(map[string]any{"workspace": wsName, "action": "status", "worker": "worker-rev"})
	wOut, err := reg.Call(context.Background(), "worker_pool", wsStatus)
	if err != nil {
		t.Fatalf("worker status failed: %v", err)
	}
	if !bytes.Contains([]byte(wOut), []byte(`"status": "paused"`)) {
		t.Fatalf("expected worker-rev paused, got: %s", wOut)
	}
}
