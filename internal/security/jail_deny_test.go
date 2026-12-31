package security

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMatchDenyGlob(t *testing.T) {
	tests := []struct {
		rel  string
		want bool
	}{
		{".env", true},
		{".env.local", true},
		{"services/api/.env.production", true},
		{"server.pem", true},
		{"certs/tls.key", true},
		{"secrets/token.txt", true},
		{"secrets/nested/db.json", true},
		{"README.md", false},
		{"cmd/main.go", false},
		{"docs/env-notes.md", false},
	}
	for _, tc := range tests {
		if pat, got := MatchDenyGlob(tc.rel, nil); got != tc.want {
			t.Errorf("MatchDenyGlob(%q) = (%q, %v), want %v", tc.rel, pat, got, tc.want)
		}
	}
}

func TestAssertNotReadOnlyDeniedWithSymlink(t *testing.T) {
	root := t.TempDir()
	envFile := filepath.Join(root, ".env")
	if err := os.WriteFile(envFile, []byte("SECRET=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	okFile := filepath.Join(root, "app.go")
	if err := os.WriteFile(okFile, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(root, "innocent.txt")
	if err := os.Symlink(envFile, linkPath); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	if err := AssertNotReadOnlyDenied(root, envFile, nil); err == nil || !strings.Contains(err.Error(), "matches deny rule") {
		t.Fatalf("expected deny error for .env, got %v", err)
	}
	if err := AssertNotReadOnlyDenied(root, linkPath, nil); err == nil || !strings.Contains(err.Error(), ".env") {
		t.Fatalf("expected symlink to .env to be denied, got %v", err)
	}
	if err := AssertNotReadOnlyDenied(root, okFile, nil); err != nil {
		t.Fatalf("expected app.go allowed, got %v", err)
	}
}
