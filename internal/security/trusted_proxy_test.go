package security

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTrustedProxyHeadersAndRateKey(t *testing.T) {
	tp, err := NewTrustedProxy([]string{"127.0.0.1", "10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}

	// Trusted nginx peer: honors X-Real-IP and X-Forwarded-Proto.
	reqTrusted := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	reqTrusted.RemoteAddr = "127.0.0.1:51234"
	reqTrusted.Header.Set("X-Real-IP", "203.0.113.42")
	reqTrusted.Header.Set("X-Forwarded-Proto", "https")
	if got := tp.RealClientIP(reqTrusted); got != "203.0.113.42" {
		t.Fatalf("expected 203.0.113.42, got %q", got)
	}
	if got := tp.EffectiveProto(reqTrusted); got != "https" {
		t.Fatalf("expected https, got %q", got)
	}

	// Trusted peer without X-Real-IP falls back to first X-Forwarded-For IP.
	reqXFF := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	reqXFF.RemoteAddr = "10.0.0.5:4444"
	reqXFF.Header.Set("X-Forwarded-For", "198.51.100.9, 10.0.0.5")
	if got := tp.RealClientIP(reqXFF); got != "198.51.100.9" {
		t.Fatalf("expected 198.51.100.9, got %q", got)
	}

	// Untrusted peer: spoofed headers are ignored.
	reqUntrusted := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	reqUntrusted.RemoteAddr = "198.51.100.77:9999"
	reqUntrusted.Header.Set("X-Real-IP", "127.0.0.1")
	reqUntrusted.Header.Set("X-Forwarded-For", "127.0.0.1")
	reqUntrusted.Header.Set("X-Forwarded-Proto", "https")
	if got := tp.RealClientIP(reqUntrusted); got != "198.51.100.77" {
		t.Fatalf("untrusted peer spoofed IP: got %q", got)
	}
	if got := tp.EffectiveProto(reqUntrusted); got != "http" {
		t.Fatalf("untrusted peer spoofed proto: got %q", got)
	}

	// Empty trusted proxy list trusts nobody.
	none, err := NewTrustedProxy(nil)
	if err != nil {
		t.Fatal(err)
	}
	if none.IsTrusted(reqTrusted) {
		t.Fatal("empty trusted proxy list must not trust any peer")
	}
}
