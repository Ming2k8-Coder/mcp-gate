package security

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// TrustedProxy extracts real client IP and scheme from reverse-proxy headers
// (X-Real-IP, X-Forwarded-For, X-Forwarded-Proto) strictly when the direct
// peer (r.RemoteAddr) matches a configured trusted proxy allowlist.
type TrustedProxy struct {
	allow *IPAllowlist
}

// NewTrustedProxy parses trusted proxy IPs/CIDRs. An empty list trusts no proxy.
func NewTrustedProxy(cidrs []string) (*TrustedProxy, error) {
	allow, err := ParseIPAllowlist(cidrs)
	if err != nil {
		return nil, err
	}
	return &TrustedProxy{allow: allow}, nil
}

// IsTrusted reports whether r arrived directly from a configured trusted proxy.
func (p *TrustedProxy) IsTrusted(r *http.Request) bool {
	if p == nil || p.allow == nil || p.allow.IsEmpty() || r == nil {
		return false
	}
	return p.allow.AllowRequest(r)
}

// RealClientIP returns the client IP for rate-limit bucketing and logging.
// Proxy headers are honored only when r comes from a trusted proxy.
func (p *TrustedProxy) RealClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	if p.IsTrusted(r) {
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			if addr, err := netip.ParseAddr(xri); err == nil {
				return addr.Unmap().String()
			}
		}
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			first := xff
			if idx := strings.IndexByte(xff, ','); idx >= 0 {
				first = strings.TrimSpace(xff[:idx])
			}
			if addr, err := netip.ParseAddr(first); err == nil {
				return addr.Unmap().String()
			}
		}
	}
	host := strings.TrimSpace(r.RemoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Unmap().String()
	}
	return host
}

// EffectiveProto returns "https" or "http". X-Forwarded-Proto is honored only
// when r comes from a trusted proxy.
func (p *TrustedProxy) EffectiveProto(r *http.Request) string {
	if r == nil {
		return "http"
	}
	if p.IsTrusted(r) {
		switch strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))) {
		case "https":
			return "https"
		case "http":
			return "http"
		}
	}
	if r.TLS != nil {
		return "https"
	}
	return "http"
}
