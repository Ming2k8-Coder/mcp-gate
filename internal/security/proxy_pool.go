package security

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// ProxyPool rotates HTTP/HTTPS/SOCKS5 proxies with per-proxy cooldowns
// to reduce upstream rate limits (429) without adding external dependencies.
type ProxyPool struct {
	mu       sync.Mutex
	proxies  []string
	cooldown map[string]time.Time
	cursor   int
}

// NewProxyPool validates and stores proxy URLs.
func NewProxyPool(rawURLs []string) (*ProxyPool, error) {
	p := &ProxyPool{
		cooldown: make(map[string]time.Time),
	}
	for _, raw := range rawURLs {
		u := strings.TrimSpace(raw)
		if u == "" {
			continue
		}
		parsed, err := url.Parse(u)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return nil, fmt.Errorf("invalid proxy URL scheme or host")
		}
		p.proxies = append(p.proxies, u)
	}
	return p, nil
}

// NewProxyPoolFromEnv loads comma-separated proxy URLs from SWARM_GATE_PROXIES.
func NewProxyPoolFromEnv() (*ProxyPool, error) {
	raw := strings.TrimSpace(os.Getenv("SWARM_GATE_PROXIES"))
	if raw == "" {
		return NewProxyPool(nil)
	}
	return NewProxyPool(strings.Split(raw, ","))
}

// Next returns the next healthy proxy URL, or "" if none are configured or all are cooling down.
func (p *ProxyPool) Next() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.proxies) == 0 {
		return ""
	}
	now := time.Now()
	for i := 0; i < len(p.proxies); i++ {
		idx := (p.cursor + i) % len(p.proxies)
		cand := p.proxies[idx]
		if until, ok := p.cooldown[cand]; ok {
			if now.Before(until) {
				continue
			}
			delete(p.cooldown, cand)
		}
		p.cursor = (idx + 1) % len(p.proxies)
		return cand
	}
	return ""
}

// MarkCooldown temporarily removes a rate-limited proxy from rotation.
func (p *ProxyPool) MarkCooldown(proxyURL string, dur time.Duration) {
	if proxyURL == "" || dur <= 0 {
		return
	}
	p.mu.Lock()
	p.cooldown[proxyURL] = time.Now().Add(dur)
	p.mu.Unlock()
}

// NewProxiedHTTPClient returns an *http.Client routed through proxyURL
// (falling back to environment proxy settings when proxyURL is empty).
func NewProxiedHTTPClient(proxyURL string, timeout time.Duration) (*http.Client, error) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if strings.TrimSpace(proxyURL) == "" {
		tr.Proxy = http.ProxyFromEnvironment
	} else {
		parsed, err := url.Parse(strings.TrimSpace(proxyURL))
		if err != nil {
			return nil, fmt.Errorf("invalid proxy URL")
		}
		tr.Proxy = http.ProxyURL(parsed)
	}
	return &http.Client{Transport: tr, Timeout: timeout}, nil
}
