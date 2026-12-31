package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestSetupDemoSandboxSeedsBoardAndCleansUp(t *testing.T) {
	sb, err := setupDemoSandbox(context.Background())
	if err != nil {
		t.Fatalf("setupDemoSandbox: %v", err)
	}
	root := sb.RootDir
	if _, err := os.Stat(sb.WSDir); err != nil {
		t.Fatalf("expected temp workspace %s to exist: %v", sb.WSDir, err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/swarm", nil)
	req.Host = "127.0.0.1:8787"
	req.RemoteAddr = "127.0.0.1:12345"
	sb.Config.Port = 8787
	req.Header.Set("X-Swarm-Gate-Admin", sb.Config.AdminSecret)
	rec := httptest.NewRecorder()
	sb.Server.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/swarm status = %d body=%s", rec.Code, rec.Body.String())
	}

	var payload struct {
		Board struct {
			Counts map[string]int `json:"counts"`
			Events []any          `json:"events"`
		} `json:"board"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode /api/swarm: %v", err)
	}
	if payload.Board.Counts["pending"] < 4 {
		t.Fatalf("expected >=4 pending tasks, got counts=%v", payload.Board.Counts)
	}
	if len(payload.Board.Events) < 2 {
		t.Fatalf("expected seeded inbox events, got %d", len(payload.Board.Events))
	}

	sb.Cleanup()
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("expected temp sandbox %s to be deleted, stat err=%v", root, err)
	}
}

func TestRunDemoSubcommandAutoExit(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := runDemoSubcommand([]string{"-port", "0", "-duration", "120ms"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("runDemoSubcommand exit=%d stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "demo sandbox running") {
		t.Fatalf("unexpected stdout: %s", out.String())
	}
}
