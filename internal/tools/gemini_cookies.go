package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var validProfileIDRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

var requiredGeminiCookies = []string{
	"__Secure-1PSID",
	"__Secure-1PSIDTS",
	"SAPISID",
}

// CookieHealthReport summarizes a Gemini cookie jar without ever exposing cookie values.
type CookieHealthReport struct {
	Path          string   `json:"path"`
	Exists        bool     `json:"exists"`
	Mode          string   `json:"mode,omitempty"`
	WorldReadable bool     `json:"worldReadable"`
	GroupReadable bool     `json:"groupReadable"`
	CookieCount   int      `json:"cookieCount"`
	Missing       []string `json:"missing,omitempty"`
	Expired       []string `json:"expired,omitempty"`
	InvalidDomain []string `json:"invalidDomain,omitempty"`
	Warnings      []string `json:"warnings,omitempty"`
	OK            bool     `json:"ok"`
}

type geminiHealthCookieEntry struct {
	Name           string  `json:"name"`
	Value          string  `json:"value"`
	Domain         string  `json:"domain"`
	ExpirationDate float64 `json:"expirationDate"`
	Expires        float64 `json:"expires"`
}

// DefaultGeminiCookiesDir returns ~/.config/swarm-gate/cookies.
func DefaultGeminiCookiesDir() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "swarm-gate", "cookies"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "swarm-gate", "cookies"), nil
}

// ResolveGeminiCookiePath maps an endpointId (e.g. "gem-1") to <baseDir>/<endpointId>.json
// while strictly rejecting path traversal and invalid profile identifiers.
func ResolveGeminiCookiePath(baseDir, endpointID string) (string, error) {
	endpointID = strings.TrimSpace(endpointID)
	if endpointID == "" {
		endpointID = "gem-1"
	}
	if strings.Contains(endpointID, "..") || !validProfileIDRe.MatchString(endpointID) {
		return "", fmt.Errorf("invalid gemini endpoint profile id %q", endpointID)
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	target := filepath.Join(absBase, endpointID+".json")
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	if filepath.Dir(absTarget) != absBase {
		return "", fmt.Errorf("cookie path escapes base directory for profile %q", endpointID)
	}
	return absTarget, nil
}

func isValidGeminiDomain(domain string) bool {
	d := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(domain), "."))
	return d == "google.com" || d == "gemini.google.com" || strings.HasSuffix(d, ".google.com")
}

// CheckGeminiCookieFile inspects permissions, required cookies, domain validity, and expiry
// without ever logging or returning cookie values.
func CheckGeminiCookieFile(path string, now time.Time) (CookieHealthReport, error) {
	rep := CookieHealthReport{Path: path}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			rep.Warnings = append(rep.Warnings, "cookie file does not exist")
			return rep, nil
		}
		return rep, err
	}
	if !info.Mode().IsRegular() {
		return rep, fmt.Errorf("cookie path is not a regular file")
	}
	rep.Exists = true
	perm := info.Mode().Perm()
	rep.Mode = fmt.Sprintf("%04o", perm)
	if perm&0o004 != 0 {
		rep.WorldReadable = true
		rep.Warnings = append(rep.Warnings, "cookie file is world-readable (recommend chmod 600)")
	}
	if perm&0o040 != 0 {
		rep.GroupReadable = true
		rep.Warnings = append(rep.Warnings, "cookie file is group-readable (recommend chmod 600)")
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return rep, err
	}
	cookies, err := parseCookieEntries(raw)
	if err != nil {
		return rep, err
	}
	rep.CookieCount = len(cookies)

	present := make(map[string]geminiHealthCookieEntry, len(cookies))
	for _, c := range cookies {
		if strings.TrimSpace(c.Name) == "" {
			continue
		}
		present[c.Name] = c
	}

	nowSec := float64(now.Unix())
	for _, req := range requiredGeminiCookies {
		c, ok := present[req]
		if !ok || strings.TrimSpace(c.Value) == "" {
			rep.Missing = append(rep.Missing, req)
			continue
		}
		if c.Domain != "" && !isValidGeminiDomain(c.Domain) {
			rep.InvalidDomain = append(rep.InvalidDomain, req)
		}
		exp := c.ExpirationDate
		if exp == 0 {
			exp = c.Expires
		}
		if exp > 0 && exp <= nowSec {
			rep.Expired = append(rep.Expired, req)
		}
	}

	rep.OK = !rep.WorldReadable && len(rep.Missing) == 0 && len(rep.Expired) == 0 && len(rep.InvalidDomain) == 0
	return rep, nil
}

func parseCookieEntries(raw []byte) ([]geminiHealthCookieEntry, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, errors.New("empty cookie jar json")
	}
	if strings.HasPrefix(trimmed, "[") {
		var list []geminiHealthCookieEntry
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, fmt.Errorf("parse cookie array: %w", err)
		}
		return list, nil
	}
	var obj struct {
		Cookies []geminiHealthCookieEntry `json:"cookies"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("parse cookie object: %w", err)
	}
	if len(obj.Cookies) > 0 {
		return obj.Cookies, nil
	}
	return nil, errors.New("unrecognized cookie jar format")
}
