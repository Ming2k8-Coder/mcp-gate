package security

import "net/http"

// DefaultCSP is a conservative Content-Security-Policy for the embedded dashboard.
const DefaultCSP = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'"

// ApplySecurityHeaders sets standard HTTP security headers on w.
// HSTS is attached only when isHTTPS is true.
func ApplySecurityHeaders(w http.ResponseWriter, isHTTPS bool) {
	h := w.Header()
	h.Set("Content-Security-Policy", DefaultCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	if isHTTPS {
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	}
}

// SecurityHeadersMiddleware wraps next to emit standard security headers on every response.
func SecurityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isHTTPS := r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
		ApplySecurityHeaders(w, isHTTPS)
		next.ServeHTTP(w, r)
	})
}
