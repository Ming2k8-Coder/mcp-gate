package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGeminiOrchestratorEndpointsEndToEnd(t *testing.T) {
	t.Setenv("SWARM_GATE_BOARD_DIR", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	srv := &Server{}

	post := func(path string, body map[string]any, handler http.HandlerFunc) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
		rr := httptest.NewRecorder()
		handler(rr, req)
		return rr
	}
	get := func(path string, handler http.HandlerFunc) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rr := httptest.NewRecorder()
		handler(rr, req)
		return rr
	}

	// 1. Register acc-a (exhausted) and acc-b (healthy 90%) via /api/gemini/usage.
	rr1 := post("/api/gemini/usage", map[string]any{
		"endpointId":   "acc-a",
		"roles":        []string{"go"},
		"remainingPct": 0,
		"resetAt":      time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
	}, srv.handleGeminiUsageUpdate)
	if rr1.Code != http.StatusOK || !bytes.Contains(rr1.Body.Bytes(), []byte(`"cooldown":true`)) {
		t.Fatalf("expected acc-a cooldown=true, got %d: %s", rr1.Code, rr1.Body.String())
	}

	rr2 := post("/api/gemini/usage", map[string]any{
		"endpointId":   "acc-b",
		"roles":        []string{"go"},
		"remainingPct": 90,
		"rpmHeadroom":  0.8,
		"tpmHeadroom":  0.9,
	}, srv.handleGeminiUsageUpdate)
	if rr2.Code != http.StatusOK {
		t.Fatalf("expected acc-b 200, got %d: %s", rr2.Code, rr2.Body.String())
	}

	// 2. Dispatch dryRun for role=go must select acc-b (skipping exhausted acc-a).
	rrDisp := post("/api/gemini/dispatch", map[string]any{
		"role":            "go",
		"prompt":          "check build",
		"traceId":         "tr-test-1",
		"estimatedTokens": 200,
		"dryRun":          true,
	}, srv.handleGeminiDispatch)
	if rrDisp.Code != http.StatusOK || !bytes.Contains(rrDisp.Body.Bytes(), []byte(`"endpointId":"acc-b"`)) {
		t.Fatalf("expected dispatch routed to acc-b, got %d: %s", rrDisp.Code, rrDisp.Body.String())
	}

	// 3. Create handoff from acc-a -> selects acc-b cleanly.
	rrH := post("/api/gemini/handoff", map[string]any{
		"taskId":      "t-e2e",
		"role":        "go",
		"fromAccount": "acc-a",
		"branch":      "feat/e2e",
		"reason":      "quota_exhausted",
	}, srv.handleGeminiHandoffPost)
	if rrH.Code != http.StatusOK || !bytes.Contains(rrH.Body.Bytes(), []byte(`"toAccount":"acc-b"`)) {
		t.Fatalf("expected handoff to acc-b, got %d: %s", rrH.Code, rrH.Body.String())
	}

	// 4. Claim handoff as acc-b.
	rrClaim := post("/api/gemini/handoff", map[string]any{
		"action":    "claim",
		"taskId":    "t-e2e",
		"toAccount": "acc-b",
	}, srv.handleGeminiHandoffPost)
	if rrClaim.Code != http.StatusOK || !bytes.Contains(rrClaim.Body.Bytes(), []byte(`"status":"claimed"`)) {
		t.Fatalf("expected claimed status, got %d: %s", rrClaim.Code, rrClaim.Body.String())
	}

	// 5. Inspect /api/gemini/audit for accounts, audit entries, and handoffs.
	rrAudit := get("/api/gemini/audit", srv.handleGeminiAudit)
	if rrAudit.Code != http.StatusOK ||
		!bytes.Contains(rrAudit.Body.Bytes(), []byte(`"tr-test-1"`)) ||
		!bytes.Contains(rrAudit.Body.Bytes(), []byte(`"t-e2e"`)) {
		t.Fatalf("unexpected audit response %d: %s", rrAudit.Code, rrAudit.Body.String())
	}
}
