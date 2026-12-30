package security

import (
	"net/http"
	"net/url"
)

// DefaultClientCredentialHeaders lists incoming client/gateway authentication
// headers that must be stripped before forwarding requests upstream.
var DefaultClientCredentialHeaders = []string{
	"Authorization",
	"Proxy-Authorization",
	"Cookie",
	"X-Swarm-Gate-Token",
	"X-Swarm-Gate-Admin",
	"X-Api-Key",
	"X-Auth-Token",
}

// StripClientCredentials removes client-supplied authentication headers from h
// in place.
func StripClientCredentials(h http.Header, extraHeaders ...string) {
	if h == nil {
		return
	}
	for _, name := range DefaultClientCredentialHeaders {
		h.Del(name)
	}
	for _, name := range extraHeaders {
		if name != "" {
			h.Del(name)
		}
	}
}

// StripClientTokenQuery returns a clone of u with common client token query
// parameters removed so gateway tokens do not leak to upstream URLs.
func StripClientTokenQuery(u *url.URL) *url.URL {
	if u == nil {
		return nil
	}
	clone := *u
	if clone.RawQuery == "" {
		return &clone
	}
	q := clone.Query()
	changed := false
	for _, key := range []string{"token", "access_token", "api_key"} {
		if q.Has(key) {
			q.Del(key)
			changed = true
		}
	}
	if changed {
		clone.RawQuery = q.Encode()
	}
	return &clone
}

// BrokerHeaders clones src, strips client credentials, and optionally attaches
// the broker-owned upstream Authorization header value.
func BrokerHeaders(src http.Header, upstreamAuth string, extraStripHeaders ...string) http.Header {
	var dst http.Header
	if src != nil {
		dst = src.Clone()
	} else {
		dst = make(http.Header)
	}
	StripClientCredentials(dst, extraStripHeaders...)
	if upstreamAuth != "" {
		dst.Set("Authorization", upstreamAuth)
	}
	return dst
}

// CredentialBrokerTransport is an http.RoundTripper that strips client tokens
// and credentials before sending requests to upstream services, optionally
// substituting a broker-owned Authorization header.
type CredentialBrokerTransport struct {
	Base              http.RoundTripper
	UpstreamAuth      string
	ExtraStripHeaders []string
}

func (t *CredentialBrokerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}
	clone := req.Clone(req.Context())
	clone.Header = BrokerHeaders(req.Header, t.UpstreamAuth, t.ExtraStripHeaders...)
	clone.URL = StripClientTokenQuery(req.URL)
	return base.RoundTrip(clone)
}
