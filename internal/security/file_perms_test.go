package security

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCheckStrictFilePerms(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission check skipped on windows")
	}
	dir := t.TempDir()
	okFile := filepath.Join(dir, "token_ok")
	if err := os.WriteFile(okFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CheckStrictFilePerms(okFile); err != nil {
		t.Fatalf("expected 0600 file allowed, got %v", err)
	}

	badFile := filepath.Join(dir, "token_bad")
	if err := os.WriteFile(badFile, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckStrictFilePerms(badFile); err == nil || !strings.Contains(err.Error(), "insecure permissions") {
		t.Fatalf("expected insecure permissions error for 0644 file, got %v", err)
	}
}
