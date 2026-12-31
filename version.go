package mcpgate

import (
	_ "embed"
	"runtime/debug"
	"strings"
)

//go:embed VERSION
var embeddedVersion string

// Version is the semantic version read from the root VERSION file (SSOT).
// Override at link time with -ldflags "-X mcp-gate.Version=x.y.z" if needed.
var Version = strings.TrimSpace(embeddedVersion)

// BuildVersion returns Version enriched with the VCS short commit SHA (and
// -dirty when the worktree had uncommitted edits) from Go build info, e.g.
// "0.2.0+13c6aba".
func BuildVersion() string {
	base := strings.TrimSpace(Version)
	if base == "" {
		base = strings.TrimSpace(embeddedVersion)
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return base
	}
	var rev string
	var dirty bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if rev == "" {
		return base
	}
	if dirty {
		return base + "+" + rev + "-dirty"
	}
	return base + "+" + rev
}
