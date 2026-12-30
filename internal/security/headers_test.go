package security

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSecurityHeadersMiddleware(t *testing.T) {
	h := SecurityHeadersMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Plain HTTP: sets CSP, nosniff, DENY, no-referrer, omits HSTS.
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	h.ServeHTTP(rr, req)
	if rr.Header().Get("Content-Security-Policy") == "" ||
		rr.Header().Get("X-Content-Type-Options") != "nosniff" ||
		rr.Header().Get("X-Frame-Options") != "DENY" ||
		rr.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("missing required security headers: %v", rr.Header())
	}
	if rr.Header().Get("Strict-Transport-Security") != "" {
		t.Fatal("did not expect HSTS on plain HTTP request")
	}

	// HTTPS via proxy header: adds HSTS.
	rrHTTPS := httptest.NewRecorder()
	reqHTTPS := httptest.NewRequest(http.MethodGet, "/", nil)
	reqHTTPS.Header.Set("X-Forwarded-Proto", "https")
	h.ServeHTTP(rrHTTPS, reqHTTPS)
	if rrHTTPS.Header().Get("Strict-Transport-Security") == "" {
		t.Fatal("expected HSTS on HTTPS request")
	}
}
