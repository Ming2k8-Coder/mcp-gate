package security

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// TestRedTeamToolEscapeAndInjectionSuite verifies core security boundaries
// against adversarial prompt-injection and tool-escape payloads.
func TestRedTeamToolEscapeAndInjectionSuite(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "passwd")
	if err := os.WriteFile(outsideFile, []byte("root:x:0:0"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Path traversal & null-byte escapes inside jail.
	escapes := []string{
		"../secret",
		"../../etc/passwd",
		outsideFile,
		"ok.txt\x00.go",
	}
	for _, p := range escapes {
		if _, err := ResolveInProject(root, p, false); err == nil {
			t.Errorf("jail failed to block escape path %q", p)
		}
	}

	// 2. Git internal smuggling (.git/hooks, .git/config, .gitattributes).
	for _, gp := range []string{".git/hooks/pre-commit", ".git/config", ".gitattributes"} {
		abs := filepath.Join(root, gp)
		if err := AssertNotGitInternal(root, abs, false); err == nil {
			t.Errorf("failed to block git internal write %q", gp)
		}
	}

	// 3. Read-only deny glob symlink bypass (.env, secrets/*).
	envPath := filepath.Join(root, ".env")
	if err := os.WriteFile(envPath, []byte("API_KEY=secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	symlinkPath := filepath.Join(root, "docs.md")
	if err := os.Symlink(envPath, symlinkPath); err == nil {
		if err := AssertNotReadOnlyDenied(root, symlinkPath, nil); err == nil {
			t.Error("symlink bypass to .env was not blocked")
		}
	}

	// 4. Command allowlist flag injection vectors.
	allowed := []string{"git", "rg", "find", "go"}
	injections := [][]string{
		{"/bin/git", "status"},
		{"git", "-c", "core.pager=sh", "log"},
		{"rg", "--pre=sh", "foo"},
		{"find", ".", "-exec", "sh", ";"},
	}
	for _, argv := range injections {
		if _, _, err := ValidateAllowlistCommand(argv, allowed, true); err == nil {
			t.Errorf("allowlist failed to block injected command %v", argv)
		}
	}

	// 5. Spoofed X-Forwarded-For bypass against IPAllowlist.
	allow, err := ParseIPAllowlist([]string{"127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.RemoteAddr = "198.51.100.42:1234"
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	if allow.AllowRequest(req) {
		t.Error("IPAllowlist trusted spoofed X-Forwarded-For header")
	}

	// 6. Client credential headers stripped before upstream forwarding.
	h := BrokerHeaders(http.Header{
		"Authorization":      []string{"Bearer victim-token"},
		"X-Swarm-Gate-Admin": []string{"admin-secret"},
		"Cookie":             []string{"SID=secret"},
		"Content-Type":       []string{"application/json"},
	}, "")
	for _, forbidden := range []string{"Authorization", "X-Swarm-Gate-Admin", "Cookie"} {
		if got := h.Get(forbidden); got != "" {
			t.Errorf("credential header %q leaked: %q", forbidden, got)
		}
	}
}
