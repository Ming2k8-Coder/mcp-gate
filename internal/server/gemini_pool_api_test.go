package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGeminiPoolIncludesLiveQuotaAndResetAt(t *testing.T) {
	cfgHome := t.TempDir()
	cookiesDir := filepath.Join(cfgHome, "swarm-gate", "cookies")
	if err := os.MkdirAll(cookiesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cookieFile := filepath.Join(cookiesDir, "gem-1.json")
	if err := os.WriteFile(cookieFile, []byte(`[{"name":"SID","value":"s","domain":".google.com"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", cfgHome)

	srv, cfg := newTestServer(t)
	now := time.Now().UTC()
	resetAt := now.Add(15 * time.Minute).Truncate(time.Second)
	srv.orchestrator().pool.Register("gem-1", cookieFile)
	srv.orchestrator().pool.ReportQuota("gem-1", 42, resetAt, now)

	req := httptest.NewRequest(http.MethodGet, "/api/gemini/pool", nil)
	req.Host = "127.0.0.1:9494"
	req.Header.Set("X-Swarm-Gate-Admin", cfg.AdminSecret)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /api/gemini/pool, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		OK       bool `json:"ok"`
		Profiles []struct {
			EndpointID   string   `json:"endpointId"`
			RemainingPct *float64 `json:"remainingPct"`
			ResetAt      string   `json:"resetAt"`
		} `json:"profiles"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Profiles) != 1 || resp.Profiles[0].RemainingPct == nil || *resp.Profiles[0].RemainingPct != 42 {
		t.Fatalf("expected remainingPct=42 merged into pool profile, got %+v", resp.Profiles)
	}
	if resp.Profiles[0].ResetAt != resetAt.Format(time.RFC3339) {
		t.Fatalf("expected resetAt=%q, got %q", resetAt.Format(time.RFC3339), resp.Profiles[0].ResetAt)
	}
}
