package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResolveGeminiCookiePath(t *testing.T) {
	base := t.TempDir()
	got, err := ResolveGeminiCookiePath(base, "gem-2")
	if err != nil {
		t.Fatalf("expected valid profile path, got err: %v", err)
	}
	if got != filepath.Join(base, "gem-2.json") {
		t.Fatalf("unexpected path: %s", got)
	}

	def, err := ResolveGeminiCookiePath(base, "")
	if err != nil || def != filepath.Join(base, "gem-1.json") {
		t.Fatalf("expected default gem-1.json, got %q err=%v", def, err)
	}

	bad := []string{"../secret", "a/b", "a\\b", ".hidden", "gem..1", "bad space"}
	for _, id := range bad {
		if _, err := ResolveGeminiCookiePath(base, id); err == nil {
			t.Errorf("expected profile id %q to be rejected", id)
		}
	}
}

func TestCheckGeminiCookieFileSecurityAndNoLeak(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1700000000, 0)
	secretVal := "SUPER_SECRET_PSID_VALUE_12345"

	writeJar := func(name string, mode os.FileMode, entries []geminiHealthCookieEntry) string {
		t.Helper()
		p := filepath.Join(dir, name)
		data, err := json.Marshal(entries)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// Healthy 0600 file.
	okPath := writeJar("gem-1.json", 0o600, []geminiHealthCookieEntry{
		{Name: "__Secure-1PSID", Value: secretVal, Domain: ".google.com", ExpirationDate: float64(now.Add(24 * time.Hour).Unix())},
		{Name: "__Secure-1PSIDTS", Value: secretVal, Domain: ".google.com", ExpirationDate: float64(now.Add(24 * time.Hour).Unix())},
		{Name: "SAPISID", Value: secretVal, Domain: "gemini.google.com", ExpirationDate: float64(now.Add(24 * time.Hour).Unix())},
	})
	rep, err := CheckGeminiCookieFile(okPath, now)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !rep.OK || rep.WorldReadable || len(rep.Missing) != 0 || len(rep.Expired) != 0 {
		t.Fatalf("expected healthy report, got %+v", rep)
	}
	rawRep, _ := json.Marshal(rep)
	if strings.Contains(string(rawRep), secretVal) {
		t.Fatalf("cookie value leaked in health report!")
	}

	// World-readable file must fail OK check.
	worldPath := writeJar("gem-world.json", 0o644, []geminiHealthCookieEntry{
		{Name: "__Secure-1PSID", Value: secretVal, Domain: ".google.com"},
		{Name: "__Secure-1PSIDTS", Value: secretVal, Domain: ".google.com"},
		{Name: "SAPISID", Value: secretVal, Domain: ".google.com"},
	})
	repW, err := CheckGeminiCookieFile(worldPath, now)
	if err != nil {
		t.Fatal(err)
	}
	if repW.OK || !repW.WorldReadable {
		t.Fatalf("expected world-readable file to be flagged, got %+v", repW)
	}

	// Missing/expired/bad domain.
	badPath := writeJar("gem-bad.json", 0o600, []geminiHealthCookieEntry{
		{Name: "__Secure-1PSID", Value: secretVal, Domain: ".evil.com", ExpirationDate: float64(now.Add(-time.Hour).Unix())},
	})
	repB, err := CheckGeminiCookieFile(badPath, now)
	if err != nil {
		t.Fatal(err)
	}
	if repB.OK || len(repB.Expired) != 1 || len(repB.InvalidDomain) != 1 || len(repB.Missing) != 2 {
		t.Fatalf("unexpected bad cookie report: %+v", repB)
	}
}
