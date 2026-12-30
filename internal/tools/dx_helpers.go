package tools

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// BuildInfo holds verbose version and environment metadata (for version --verbose).
type BuildInfo struct {
	Version       string            `json:"version"`
	Commit        string            `json:"commit"`
	GoVersion     string            `json:"goVersion"`
	Platform      string            `json:"platform"`
	OptionalTools map[string]string `json:"optionalTools"`
}

// CollectBuildInfo gathers runtime Go/platform details and detects optional CLI helpers.
func CollectBuildInfo(version, commit string) BuildInfo {
	if strings.TrimSpace(version) == "" {
		version = "dev"
	}
	if strings.TrimSpace(commit) == "" {
		commit = "unknown"
	}
	tools := make(map[string]string)
	for _, name := range []string{"git", "gh", "rg", "fd", "ast-grep", "cloudflared", "tailscale"} {
		if p, err := exec.LookPath(name); err == nil {
			tools[name] = p
		} else {
			tools[name] = "missing"
		}
	}
	return BuildInfo{
		Version:       version,
		Commit:        commit,
		GoVersion:     runtime.Version(),
		Platform:      fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH),
		OptionalTools: tools,
	}
}

// SearchHit represents a single search match for deduplication and proximity ranking.
type SearchHit struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// DedupeAndRankHits removes duplicate file:line matches and sorts hits by
// shared directory prefix depth relative to anchorFile (closest files first).
func DedupeAndRankHits(hits []SearchHit, anchorFile string) []SearchHit {
	if len(hits) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(hits))
	out := make([]SearchHit, 0, len(hits))
	for _, h := range hits {
		f := filepath.ToSlash(strings.TrimSpace(h.File))
		key := fmt.Sprintf("%s:%d", f, h.Line)
		if seen[key] {
			continue
		}
		seen[key] = true
		h.File = f
		out = append(out, h)
	}
	anchorDir := filepath.ToSlash(filepath.Dir(strings.TrimSpace(anchorFile)))
	if anchorDir == "." {
		anchorDir = ""
	}
	sort.Slice(out, func(i, j int) bool {
		pi := dirProximity(out[i].File, anchorDir)
		pj := dirProximity(out[j].File, anchorDir)
		if pi != pj {
			return pi > pj
		}
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].Line < out[j].Line
	})
	return out
}

func dirProximity(file, anchorDir string) int {
	if anchorDir == "" {
		return 0
	}
	d := filepath.ToSlash(filepath.Dir(file))
	aParts := strings.Split(anchorDir, "/")
	dParts := strings.Split(d, "/")
	common := 0
	for i := 0; i < len(aParts) && i < len(dParts); i++ {
		if aParts[i] == dParts[i] {
			common++
		} else {
			break
		}
	}
	return common
}
