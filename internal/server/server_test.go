package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"mcp-gate/internal/config"
	"mcp-gate/internal/security"
	"mcp-gate/internal/tools"
	"mcp-gate/internal/tunnel"
)

func newTestServer(t *testing.T) (*Server, *config.State) {
	t.Helper()
	cfg, err := config.NewState(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Port = 9494
	if _, err := cfg.SetProject(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.LoadOrCreateToken("0123456789abcdef0123456789abcdef", false); err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry(cfg)
	oauth := security.NewOAuthStore("")
	tun := tunnel.NewManager(cfg)
	return New(cfg, reg, oauth, tun), cfg
}

func TestMCPAuthAndRPC(t *testing.T) {
	srv, cfg := newTestServer(t)
	h := srv.Handler()

	// Unauthenticated /mcp must fail with 401
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Host = "127.0.0.1:9494"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// Token-in-path /mcp/<token> works
	req2 := httptest.NewRequest(http.MethodPost, "/mcp/"+cfg.GetToken(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req2.Host = "127.0.0.1:9494"
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec2.Code, rec2.Body.String())
	}
	if !strings.Contains(rec2.Body.String(), "batch_search") || !strings.Contains(rec2.Body.String(), "apply_edits") {
		t.Fatalf("expected agy-fast tools in tools/list: %s", rec2.Body.String())
	}
	if strings.Contains(rec2.Body.String(), `"set_project"`) {
		t.Fatal("set_project must be hidden while folder jail is enabled")
	}
}

func TestOAuthConsentGateBlocksAutoApprove(t *testing.T) {
	srv, cfg := newTestServer(t)
	h := srv.Handler()

	// Register public client
	regBody := `{"client_name":"Gemini","redirect_uris":["https://example.com/cb"],"token_endpoint_auth_method":"none"}`
	req := httptest.NewRequest(http.MethodPost, "/oauth/register", strings.NewReader(regBody))
	req.Host = "127.0.0.1:9494"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register failed: %d %s", rec.Code, rec.Body.String())
	}
	var regResp struct {
		ClientID string `json:"client_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &regResp)

	// GET /oauth/authorize must NOT redirect with code (must show consent form)
	authURL := "/oauth/authorize?response_type=code&client_id=" + url.QueryEscape(regResp.ClientID) +
		"&redirect_uri=" + url.QueryEscape("https://example.com/cb") +
		"&code_challenge=E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM&code_challenge_method=S256&state=abc"
	req2 := httptest.NewRequest(http.MethodGet, authURL, nil)
	req2.Host = "127.0.0.1:9494"
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), "Master Token") {
		t.Fatalf("expected consent page (200), got %d loc=%s", rec2.Code, rec2.Header().Get("Location"))
	}

	// Extract hidden request_id
	bodyStr := rec2.Body.String()
	marker := `name="request_id" value="`
	i := strings.Index(bodyStr, marker)
	if i < 0 {
		t.Fatal("missing request_id input in consent page")
	}
	rest := bodyStr[i+len(marker):]
	reqID := rest[:strings.IndexByte(rest, '"')]

	// POST wrong master token -> 401
	formBad := url.Values{"request_id": {reqID}, "action": {"approve"}, "master_token": {"wrong"}}
	reqBad := httptest.NewRequest(http.MethodPost, "/oauth/authorize", strings.NewReader(formBad.Encode()))
	reqBad.Host = "127.0.0.1:9494"
	reqBad.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong master token, got %d", recBad.Code)
	}

	// POST correct master token -> 302 with code
	formOK := url.Values{"request_id": {reqID}, "action": {"approve"}, "master_token": {cfg.GetToken()}}
	reqOK := httptest.NewRequest(http.MethodPost, "/oauth/authorize", strings.NewReader(formOK.Encode()))
	reqOK.Host = "127.0.0.1:9494"
	reqOK.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recOK := httptest.NewRecorder()
	h.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusFound || !strings.Contains(recOK.Header().Get("Location"), "code=") {
		t.Fatalf("expected 302 with code, got %d loc=%s", recOK.Code, recOK.Header().Get("Location"))
	}
}

func TestDashboardLocalAdminIsolation(t *testing.T) {
	srv, cfg := newTestServer(t)
	h := srv.Handler()

	// Blocked when proxied through tunnel header
	req := httptest.NewRequest(http.MethodGet, "/api/dashboard", nil)
	req.Host = "127.0.0.1:9494"
	req.Header.Set("X-MCP-Gate-Admin", cfg.AdminSecret)
	req.Header.Set("Cf-Ray", "abc")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for tunneled admin request, got %d", rec.Code)
	}

	// Blocked without admin secret
	req2 := httptest.NewRequest(http.MethodGet, "/api/dashboard", nil)
	req2.Host = "127.0.0.1:9494"
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without admin secret, got %d", rec2.Code)
	}

	// Allowed locally with admin secret
	req3 := httptest.NewRequest(http.MethodGet, "/api/dashboard", nil)
	req3.Host = "127.0.0.1:9494"
	req3.Header.Set("X-MCP-Gate-Admin", cfg.AdminSecret)
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK || !bytes.Contains(rec3.Body.Bytes(), []byte(`"recentCalls"`)) {
		t.Fatalf("expected 200 dashboard JSON, got %d", rec3.Code)
	}
}
