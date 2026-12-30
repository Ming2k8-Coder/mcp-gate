package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRefreshPoolQuotasAndPollerLifecycle(t *testing.T) {
	t.Setenv("SWARM_GATE_BOARD_DIR", t.TempDir())
	cookieDir := t.TempDir()

	// Write a valid 0600 cookie profile (fake non-secret test values).
	futureExp := float64(time.Now().Add(24 * time.Hour).Unix())
	cookieJSON := `[
		{"name":"__Secure-1PSID","value":"fake1","domain":".google.com","expirationDate":` + jsonNum(futureExp) + `},
		{"name":"__Secure-1PSIDTS","value":"fake2","domain":".google.com","expirationDate":` + jsonNum(futureExp) + `},
		{"name":"SAPISID","value":"fake3","domain":".google.com","expirationDate":` + jsonNum(futureExp) + `}
	]`
	cookiePath := filepath.Join(cookieDir, "gem-test.json")
	if err := os.WriteFile(cookiePath, []byte(cookieJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	// Fake Gemini Web server serving SNlM0e token page + VxUbXb exhausted response.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`"SNlM0e":"test_snlm0e_token","cfb2h":"test_bl"`))
			return
		}
		_, _ = w.Write([]byte(`)]}'` + "\n" + `[["wrb.fr","VxUbXb","[[[8,null,\"msg\",null,[1798514904,488719000]]]]"]]`))
	}))
	defer ts.Close()

	srv := &Server{}
	p := srv.quotaPoller()
	p.mu.Lock()
	p.baseURL = ts.URL
	p.client = ts.Client()
	p.mu.Unlock()

	now := time.Now().UTC()
	results := srv.RefreshPoolQuotas(context.Background(), cookieDir, "", now)
	if len(results) != 1 || results[0].EndpointID != "gem-test" || !results[0].OK {
		t.Fatalf("unexpected refresh results: %+v", results)
	}
	if !results[0].Exhausted || results[0].RefillUnix != 1798514904 {
		t.Fatalf("expected exhausted with refillUnix=1798514904, got %+v", results[0])
	}

	// Router must have received remainingPct=0 and cooldown.
	accs := srv.orchestrator().router.Snapshot()
	if len(accs) != 1 || accs[0].EndpointID != "gem-test" || accs[0].RemainingPct != 0 || accs[0].LastTripReason != "quota_exhausted" {
		t.Fatalf("expected router updated with exhausted quota, got %+v", accs)
	}

	// Verify poller starts and stops cleanly without leaking.
	srv.StartQuotaPoller(context.Background(), 50*time.Millisecond)
	time.Sleep(80 * time.Millisecond)
	srv.StopQuotaPoller()
	p.mu.Lock()
	stillRunning := p.running
	p.mu.Unlock()
	if stillRunning {
		t.Fatal("expected quota poller stopped after StopQuotaPoller")
	}

	// Verify handleGeminiPoolRefresh endpoint returns 200 JSON.
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/gemini/pool/refresh", strings.NewReader(`{}`))
	srv.handleGeminiPoolRefresh(rr, req)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"ok":true`) {
		t.Fatalf("unexpected handleGeminiPoolRefresh response %d: %s", rr.Code, rr.Body.String())
	}
}

func jsonNum(v float64) string {
	return strings.TrimRight(strings.TrimRight(time.Unix(int64(v), 0).UTC().Format("2006"), ""), "") + "000000"
}
