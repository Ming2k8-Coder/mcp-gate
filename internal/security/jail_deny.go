package security

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

// DefaultReadOnlyDenyGlobs lists sensitive file patterns blocked by default
// for read-only deny enforcement inside the project jail.
var DefaultReadOnlyDenyGlobs = []string{
	".env",
	".env.*",
	"*.pem",
	"*.key",
	"secrets/*",
	"secrets/**",
}

// MatchDenyGlob reports whether a project-relative path matches any deny glob.
// Patterns without "/" match against the file basename in any directory.
// Patterns ending in "/*" or "/**" match any descendant path under that prefix.
func MatchDenyGlob(relPath string, globs []string) (string, bool) {
	if len(globs) == 0 {
		globs = DefaultReadOnlyDenyGlobs
	}
	norm := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relPath)), "./"))
	norm = strings.TrimPrefix(norm, "/")
	if norm == "" || norm == "." {
		return "", false
	}
	base := path.Base(norm)

	for _, raw := range globs {
		pat := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(raw)), "./"))
		pat = strings.TrimPrefix(pat, "/")
		if pat == "" {
			continue
		}
		if prefix, ok := strings.CutSuffix(pat, "/**"); ok {
			if norm == prefix || strings.HasPrefix(norm, prefix+"/") {
				return raw, true
			}
			continue
		}
		if strings.Contains(pat, "/") {
			if matched, _ := path.Match(pat, norm); matched {
				return raw, true
			}
			if prefix, ok := strings.CutSuffix(pat, "/*"); ok && strings.HasPrefix(norm, prefix+"/") {
				return raw, true
			}
			continue
		}
		if matched, _ := path.Match(pat, norm); matched {
			return raw, true
		}
		if matched, _ := path.Match(pat, base); matched {
			return raw, true
		}
	}
	return "", false
}

// AssertNotReadOnlyDenied blocks access to paths inside projectRoot that match
// globs (or DefaultReadOnlyDenyGlobs when globs is empty). Symlinks are resolved
// so links targeting denied files cannot bypass the rule.
func AssertNotReadOnlyDenied(projectRoot, absPath string, globs []string) error {
	rootReal, err := canonicalizeOrAncestor(projectRoot)
	if err != nil {
		return err
	}
	targetReal, err := canonicalizeOrAncestor(absPath)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(rootReal, targetReal)
	if err != nil {
		return nil
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return nil
	}
	if pat, denied := MatchDenyGlob(rel, globs); denied {
		return fmt.Errorf("access denied for %s (matches deny rule %q)", filepath.ToSlash(rel), pat)
	}
	return nil
}
