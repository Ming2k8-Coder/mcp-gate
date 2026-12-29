//go:build live

package tools

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"
)

// TestGeminiLiveSmoke exercises real Gemini Web cookie health, usage fetch,
// and blocker detection when run explicitly with:
//
//	SWARM_GATE_GEMINI_COOKIE_FILE=/path/to/cookies.json go test -tags=live -v ./internal/tools -run TestGeminiLiveSmoke
//
// Only status, byte counts, and booleans are logged; cookie/token values are never printed.
func TestGeminiLiveSmoke(t *testing.T) {
	cookiePath := os.Getenv("SWARM_GATE_GEMINI_COOKIE_FILE")
	if cookiePath == "" {
		t.Skip("set SWARM_GATE_GEMINI_COOKIE_FILE to run live Gemini smoke tests")
	}

	report, err := CheckGeminiCookieFile(cookiePath, time.Now().UTC())
	if err != nil {
		t.Fatalf("CheckGeminiCookieFile failed: %v", err)
	}
	t.Logf("cookie_health ok=%v cookies=%d world_readable=%v group_readable=%v missing=%d expired=%d",
		report.OK, report.CookieCount, report.WorldReadable, report.GroupReadable, len(report.Missing), len(report.Expired))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 20 * time.Second}
	raw, err := fetchGeminiUsageViaCookies(ctx, client, "https://gemini.google.com", cookiePath)
	if err != nil {
		t.Fatalf("fetchGeminiUsageViaCookies failed: %v", err)
	}
	toolName, blocked := DetectGeminiBlocker(raw)
	t.Logf("usage_fetch ok=true bytes=%d blocker_detected=%v tool=%q", len(raw), blocked, toolName)
}
