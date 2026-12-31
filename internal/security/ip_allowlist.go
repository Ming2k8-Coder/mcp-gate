package security

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// IPAllowlist holds parsed IP addresses and CIDR prefixes permitted to access
// protected admin endpoints (/api/*). An empty allowlist permits all callers.
type IPAllowlist struct {
	prefixes []netip.Prefix
}

// ParseIPAllowlist parses bare IP addresses (converted to /32 or /128) and
// CIDR blocks. Blank entries are ignored.
func ParseIPAllowlist(entries []string) (*IPAllowlist, error) {
	if len(entries) == 0 {
		return &IPAllowlist{}, nil
	}
	prefixes := make([]netip.Prefix, 0, len(entries))
	for _, raw := range entries {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			p, err := netip.ParsePrefix(entry)
			if err != nil {
				return nil, fmt.Errorf("invalid CIDR %q: %w", entry, err)
			}
			prefixes = append(prefixes, p.Masked())
			continue
		}
		addr, err := netip.ParseAddr(entry)
		if err != nil {
			return nil, fmt.Errorf("invalid IP address %q: %w", entry, err)
		}
		addr = addr.Unmap()
		prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return &IPAllowlist{prefixes: prefixes}, nil
}

// IsEmpty reports whether any IP or CIDR rules are configured.
func (a *IPAllowlist) IsEmpty() bool {
	return a == nil || len(a.prefixes) == 0
}

// Allow reports whether remoteAddr (either "ip:port" or a bare IP) matches the
// allowlist. If the allowlist is empty, Allow returns true.
func (a *IPAllowlist) Allow(remoteAddr string) bool {
	if a.IsEmpty() {
		return true
	}
	ipStr := strings.TrimSpace(remoteAddr)
	if host, _, err := net.SplitHostPort(ipStr); err == nil {
		ipStr = host
	}
	addr, err := netip.ParseAddr(ipStr)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, p := range a.prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// AllowRequest checks r.RemoteAddr against the allowlist without trusting
// spoofable proxy headers such as X-Forwarded-For.
func (a *IPAllowlist) AllowRequest(r *http.Request) bool {
	if a.IsEmpty() {
		return true
	}
	if r == nil {
		return false
	}
	return a.Allow(r.RemoteAddr)
}

// IPAllowlistMiddleware enforces allow on /api/* requests and responds with
// 403 Forbidden for disallowed client IPs.
func IPAllowlistMiddleware(allow *IPAllowlist, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && !allow.AllowRequest(r) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"IP not allowed"}` + "\n"))
			return
		}
		next.ServeHTTP(w, r)
	})
}
