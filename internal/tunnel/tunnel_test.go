package tunnel

import (
	"strings"
	"testing"

	"swarm-gate/internal/config"
)

func TestCloudflareURLPattern(t *testing.T) {
	line := "2026-12-30T00:00:00Z INF |  https://demo-swarm-123.trycloudflare.com  |"
	if got := cfURLPattern.FindString(line); got != "https://demo-swarm-123.trycloudflare.com" {
		t.Fatalf("unexpected match: %q", got)
	}
	if got := cfURLPattern.FindString("no url here"); got != "" {
		t.Fatalf("expected empty match, got %q", got)
	}
}

func TestManagerStartModes(t *testing.T) {
	cfg, err := config.NewState(t.TempDir())
	if err != nil {
		t.Fatalf("NewState failed: %v", err)
	}
	cfg.StaticPublicURL = "https://static.example.com"
	m := NewManager(cfg)
	defer m.Stop()

	if err := m.Start("none"); err != nil {
		t.Fatalf("Start(none) failed: %v", err)
	}
	if got := cfg.Snapshot().TunnelMode; got != "none" {
		t.Fatalf("expected mode=none, got %q", got)
	}
	if got := cfg.GetPublicURL(); got != "https://static.example.com" {
		t.Fatalf("expected static URL preserved, got %q", got)
	}

	// Cloudflare with static URL and no named tunnel reuses static URL without spawning binary.
	if err := m.Start("cloudflare"); err != nil {
		t.Fatalf("Start(cloudflare static) failed: %v", err)
	}
	if got := cfg.GetPublicURL(); got != "https://static.example.com" {
		t.Fatalf("expected static URL preserved for cloudflare, got %q", got)
	}

	if err := m.Start("invalid-mode"); err == nil || !strings.Contains(err.Error(), "unknown tunnel mode") {
		t.Fatalf("expected unknown tunnel mode error, got %v", err)
	}
}
