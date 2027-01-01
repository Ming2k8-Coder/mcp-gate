package security

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuditChainAppendVerifyAndTamperDetection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	now := time.Date(2027, 1, 1, 4, 0, 0, 0, time.UTC)

	chain := NewAuditChain(path)
	if _, err := chain.Append("admin", "revoke_token", "fe-1", "ok", now); err != nil {
		t.Fatal(err)
	}
	if _, err := chain.Append("be-1", "delete_file", "tmp.txt", "denied", now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	entries, err := VerifyAuditChainFile(path)
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected valid 2-entry chain, got len=%d err=%v", len(entries), err)
	}

	// Tamper with one byte in the file; verification must fail.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(raw), `"denied"`, `"allowed"`, 1)
	if err := os.WriteFile(path, []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyAuditChainFile(path); err == nil {
		t.Fatal("expected tamper detection error")
	}
}
