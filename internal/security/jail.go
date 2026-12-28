package security

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ResolveInProject validates that p stays inside projectRoot (unless skipJail is true),
// resolving symlinks through the nearest existing ancestor so new files cannot escape either.
func ResolveInProject(projectRoot, p string, skipJail bool) (string, error) {
	if strings.ContainsRune(p, 0) {
		return "", fmt.Errorf("invalid path containing null byte")
	}
	if p == "" {
		p = "."
	}
	var abs string
	if filepath.IsAbs(p) {
		abs = filepath.Clean(p)
	} else {
		abs = filepath.Join(projectRoot, p)
	}
	abs, err := filepath.Abs(abs)
	if err != nil {
		return "", err
	}
	if skipJail {
		return abs, nil
	}

	rootReal, err := canonicalizeOrAncestor(projectRoot)
	if err != nil {
		return "", err
	}
	if !isWithin(rootReal, abs) {
		return "", fmt.Errorf("path escapes project folder: %s", p)
	}
	realTarget, err := canonicalizeOrAncestor(abs)
	if err != nil {
		return "", err
	}
	if !isWithin(rootReal, realTarget) {
		return "", fmt.Errorf("path escapes project folder via symlink: %s", p)
	}
	return abs, nil
}

// AssertNotGitInternal blocks writes to git config/hooks/attributes when raw shell
// is disabled so a write cannot smuggle arbitrary command execution back in.
func AssertNotGitInternal(projectRoot, absPath string, rawShellAllowed bool) error {
	if rawShellAllowed {
		return nil
	}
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
	relSlash := strings.ToLower(filepath.ToSlash(rel))
	parts := strings.Split(relSlash, "/")
	for _, seg := range parts {
		if seg == ".gitmodules" || seg == ".gitattributes" {
			return fmt.Errorf("writing %s is blocked while raw shell is disabled", relSlash)
		}
	}
	if relSlash == ".git/config" ||
		relSlash == ".git/config.worktree" ||
		relSlash == ".git/info/attributes" ||
		strings.HasPrefix(relSlash, ".git/hooks/") ||
		strings.Contains(relSlash, "/.git/config") ||
		strings.Contains(relSlash, "/.git/hooks/") ||
		strings.Contains(relSlash, "/.git/info/attributes") {
		return fmt.Errorf("writing git internals (%s) is blocked while raw shell is disabled", relSlash)
	}
	return nil
}

// RelOf returns a slash-separated path relative to projectRoot when possible.
func RelOf(projectRoot, absPath string) string {
	rel, err := filepath.Rel(projectRoot, absPath)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return filepath.ToSlash(absPath)
	}
	if rel == "" {
		return "."
	}
	return filepath.ToSlash(rel)
}

func isWithin(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	return true
}

func canonicalizeOrAncestor(abs string) (string, error) {
	abs = filepath.Clean(abs)
	var suffix []string
	cur := abs
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			out := resolved
			for i := len(suffix) - 1; i >= 0; i-- {
				out = filepath.Join(out, suffix[i])
			}
			return filepath.Clean(out), nil
		}
		// If it's a symlink whose target doesn't exist yet, resolve the symlink target manually.
		if fi, err := os.Lstat(cur); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			linkTarget, lerr := os.Readlink(cur)
			if lerr == nil {
				if !filepath.IsAbs(linkTarget) {
					linkTarget = filepath.Join(filepath.Dir(cur), linkTarget)
				}
				next := linkTarget
				for i := len(suffix) - 1; i >= 0; i-- {
					next = filepath.Join(next, suffix[i])
				}
				return canonicalizeOrAncestor(next)
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			out := cur
			for i := len(suffix) - 1; i >= 0; i-- {
				out = filepath.Join(out, suffix[i])
			}
			return filepath.Clean(out), nil
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}
