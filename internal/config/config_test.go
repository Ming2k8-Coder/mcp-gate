package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultHomeDirXDG(t *testing.T) {
	got := DefaultHomeDirWithEnv(func(k string) string {
		if k == "XDG_CONFIG_HOME" {
			return "/tmp/xdg-cfg"
		}
		return ""
	})
	want := filepath.Join("/tmp/xdg-cfg", "swarm-gate")
	if got != want {
		t.Fatalf("DefaultHomeDirWithEnv(XDG) = %q, want %q", got, want)
	}

	gotDefault := DefaultHomeDirWithEnv(func(string) string { return "" })
	suffix := filepath.Join(".config", "swarm-gate")
	if !strings.HasSuffix(gotDefault, suffix) {
		t.Fatalf("DefaultHomeDirWithEnv(empty) = %q, expected suffix %q", gotDefault, suffix)
	}
}
