package tools

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAccountPoolQuotaRoutingAndCooldown(t *testing.T) {
	pool := NewAccountPool()
	now := time.Unix(1700000000, 0)
	pool.Register("gem-1", "/tmp/gem-1.json")
	pool.Register("gem-2", "/tmp/gem-2.json")
	pool.Register("gem-3", "/tmp/gem-3.json")

	pool.ReportQuota("gem-1", 20, now.Add(time.Hour), now)
	pool.ReportQuota("gem-2", 85, now.Add(time.Hour), now)
	pool.ReportQuota("gem-3", 50, now.Add(time.Hour), now)

	// Picks highest remaining quota first (gem-2).
	got, err := pool.Pick(now, 10)
	if err != nil || got.EndpointID != "gem-2" {
		t.Fatalf("expected gem-2, got %+v err=%v", got, err)
	}

	// Put gem-2 on cooldown -> should failover to gem-3 (50%).
	pool.ReportFailure("gem-2", 15*time.Minute, "429 rate limit", now)
	got, err = pool.Pick(now.Add(time.Second), 10)
	if err != nil || got.EndpointID != "gem-3" {
		t.Fatalf("expected failover to gem-3, got %+v err=%v", got, err)
	}

	// Exhaust gem-3 -> should fall back to gem-1 (20%).
	pool.ReportQuota("gem-3", 0, now.Add(30*time.Minute), now.Add(time.Second))
	got, err = pool.Pick(now.Add(2*time.Second), 10)
	if err != nil || got.EndpointID != "gem-1" {
		t.Fatalf("expected failover to gem-1, got %+v err=%v", got, err)
	}

	// Above gem-1's remaining% -> ErrNoAvailableAccount.
	if _, err := pool.Pick(now.Add(3*time.Second), 25); !errors.Is(err, ErrNoAvailableAccount) {
		t.Fatalf("expected ErrNoAvailableAccount, got %v", err)
	}

	// After gem-2 cooldown expires -> gem-2 is eligible again.
	got, err = pool.Pick(now.Add(16*time.Minute), 10)
	if err != nil || got.EndpointID != "gem-2" {
		t.Fatalf("expected gem-2 after cooldown, got %+v err=%v", got, err)
	}
}

func TestAccountPoolDiscoverProfilesSkipsWorldReadable(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1700000000, 0)
	valid, _ := json.Marshal([]geminiHealthCookieEntry{
		{Name: "__Secure-1PSID", Value: "x", Domain: ".google.com"},
		{Name: "__Secure-1PSIDTS", Value: "y", Domain: ".google.com"},
		{Name: "SAPISID", Value: "z", Domain: ".google.com"},
	})
	okFile := filepath.Join(dir, "gem-ok.json")
	badFile := filepath.Join(dir, "gem-open.json")
	if err := os.WriteFile(okFile, valid, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badFile, valid, 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(okFile, 0o600)
	_ = os.Chmod(badFile, 0o644)

	pool := NewAccountPool()
	added, err := pool.DiscoverProfiles(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 1 || added[0] != "gem-ok" {
		t.Fatalf("expected only [gem-ok], got %v", added)
	}
}
