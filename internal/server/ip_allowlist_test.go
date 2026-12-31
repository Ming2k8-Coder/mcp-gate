package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAdminAPIAllowlistEnforcement(t *testing.T) {
	srv, cfg := newTestServer(t)
	cfg.SetAdminIPAllowlist([]string{"127.0.0.1", "10.0.0.0/8"})
	h := srv.Handler()

	// Disallowed remote IP gets 403 even with valid admin secret.
	reqDeny := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	reqDeny.Host = "127.0.0.1:9494"
	reqDeny.RemoteAddr = "198.51.100.7:54321"
	reqDeny.Header.Set("X-Swarm-Gate-Admin", cfg.AdminSecret)
	recDeny := httptest.NewRecorder()
	h.ServeHTTP(recDeny, reqDeny)
	if recDeny.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed IP, got %d: %s", recDeny.Code, recDeny.Body.String())
	}

	// Allowed IP gets 200 with valid admin secret.
	reqAllow := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	reqAllow.Host = "127.0.0.1:9494"
	reqAllow.RemoteAddr = "10.1.2.3:54321"
	reqAllow.Header.Set("X-Swarm-Gate-Admin", cfg.AdminSecret)
	recAllow := httptest.NewRecorder()
	h.ServeHTTP(recAllow, reqAllow)
	if recAllow.Code != http.StatusOK {
		t.Fatalf("expected 200 for allowed IP, got %d: %s", recAllow.Code, recAllow.Body.String())
	}

	// Invalid configured allowlist fails closed with 403.
	cfg.SetAdminIPAllowlist([]string{"not-a-valid-cidr"})
	reqBadCfg := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	reqBadCfg.Host = "127.0.0.1:9494"
	reqBadCfg.RemoteAddr = "127.0.0.1:54321"
	reqBadCfg.Header.Set("X-Swarm-Gate-Admin", cfg.AdminSecret)
	recBadCfg := httptest.NewRecorder()
	h.ServeHTTP(recBadCfg, reqBadCfg)
	if recBadCfg.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on invalid allowlist config (fail-closed), got %d", recBadCfg.Code)
	}
}
