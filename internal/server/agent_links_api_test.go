package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"swarm-gate/internal/security"
)

func TestAgentLinksBundleScopeDuplicateIDAndNoHashLeak(t *testing.T) {
	t.Setenv("SWARM_GATE_AGENT_LINKS_FILE", filepath.Join(t.TempDir(), "agent_links.json"))
	defaultAgentLinks.mu.Lock()
	defaultAgentLinks.loaded = false
	defaultAgentLinks.path = ""
	defaultAgentLinks.entries = nil
	defaultAgentLinks.mu.Unlock()

	srv, cfg := newTestServer(t)
	h := srv.Handler()

	gen := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/agent-links/generate", bytes.NewBufferString(body))
		req.Host = "127.0.0.1:9494"
		req.Header.Set("X-Swarm-Gate-Admin", cfg.AdminSecret)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	rec1 := gen(`{"id":"audit-ro","role":"rev","readOnly":true,"allowShell":false,"allowedBundles":["read"]}`)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 generating agent link, got %d: %s", rec1.Code, rec1.Body.String())
	}

	// Duplicate ID must be rejected with 409 Conflict.
	recDup := gen(`{"id":"audit-ro","role":"be","readOnly":false,"allowShell":true}`)
	if recDup.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate agent link id, got %d: %s", recDup.Code, recDup.Body.String())
	}

	// Listing agent links must omit tokenHash.
	listReq := httptest.NewRequest(http.MethodGet, "/api/agent-links", nil)
	listReq.Host = "127.0.0.1:9494"
	listReq.Header.Set("X-Swarm-Gate-Admin", cfg.AdminSecret)
	listRec := httptest.NewRecorder()
	h.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("expected 200 listing agent links, got %d", listRec.Code)
	}
	if strings.Contains(listRec.Body.String(), "tokenHash") {
		t.Fatalf("GET /api/agent-links leaked tokenHash: %s", listRec.Body.String())
	}
	var listed struct {
		Links []map[string]any `json:"links"`
	}
	_ = json.Unmarshal(listRec.Body.Bytes(), &listed)
	if len(listed.Links) != 1 {
		t.Fatalf("expected 1 link, got %+v", listed.Links)
	}

	// Registry.Call must enforce AllowedBundles.
	scopedCtx := security.WithAgentIdentity(context.Background(), security.AgentIdentity{
		ID:             "audit-ro",
		AllowedBundles: []string{"read"},
	})
	if _, err := srv.tools.Call(scopedCtx, "board", []byte(`{"action":"status"}`)); err == nil || !strings.Contains(err.Error(), "bundle scope") {
		t.Fatalf("expected bundle scope denial for board, got %v", err)
	}
	if _, err := srv.tools.Call(scopedCtx, "list_directory", []byte(`{"path":"."}`)); err != nil {
		t.Fatalf("expected read bundle to allow list_directory, got %v", err)
	}
}
