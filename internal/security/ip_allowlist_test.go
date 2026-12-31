package security

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseAndMatchIPAllowlist(t *testing.T) {
	empty, err := ParseIPAllowlist(nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !empty.Allow("203.0.113.5:1234") {
		t.Fatal("empty allowlist should allow all")
	}

	allow, err := ParseIPAllowlist([]string{"127.0.0.1", "10.0.0.0/8", "::1", "  "})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	tests := []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:9494", true},
		{"127.0.0.1", true},
		{"[::ffff:127.0.0.1]:9494", true},
		{"::ffff:127.0.0.1", true},
		{"10.20.30.40:5555", true},
		{"[::1]:9494", true},
		{"127.0.0.2:9494", false},
		{"192.168.1.10:9494", false},
		{"not-an-ip", false},
	}
	for _, tc := range tests {
		if got := allow.Allow(tc.addr); got != tc.want {
			t.Errorf("Allow(%q) = %v, want %v", tc.addr, got, tc.want)
		}
	}

	if _, err := ParseIPAllowlist([]string{"999.0.0.1"}); err == nil {
		t.Fatal("expected error for invalid IP")
	}
	if _, err := ParseIPAllowlist([]string{"10.0.0.0/99"}); err == nil {
		t.Fatal("expected error for invalid CIDR")
	}
}

func TestIPAllowlistMiddleware(t *testing.T) {
	allow, err := ParseIPAllowlist([]string{"127.0.0.1", "10.0.0.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	handler := IPAllowlistMiddleware(allow, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Disallowed IP on /api/* returns 403 even with spoofed X-Forwarded-For.
	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.RemoteAddr = "203.0.113.9:4321"
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed IP on /api/status, got %d", rec.Code)
	}

	// Allowed CIDR on /api/* passes through.
	reqOK := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	reqOK.RemoteAddr = "10.0.0.42:4321"
	recOK := httptest.NewRecorder()
	handler.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 for allowed IP on /api/status, got %d", recOK.Code)
	}

	// Non-/api/* route is unaffected.
	reqPub := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	reqPub.RemoteAddr = "203.0.113.9:4321"
	recPub := httptest.NewRecorder()
	handler.ServeHTTP(recPub, reqPub)
	if recPub.Code != http.StatusOK {
		t.Fatalf("expected 200 for /healthz, got %d", recPub.Code)
	}
}
