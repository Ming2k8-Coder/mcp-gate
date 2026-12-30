package snapshot

import (
	"os"
	"path"
	"path/filepath"
	"strings"
)

// IgnoreMatcher matches relative paths against patterns loaded from .mcpgateignore.
type IgnoreMatcher struct {
	patterns []string
}

// LoadIgnoreFile reads .mcpgateignore (or .swarmgateignore fallback) from root.
// Missing files return an empty matcher with no error.
func LoadIgnoreFile(root string) *IgnoreMatcher {
	for _, name := range []string{".mcpgateignore", ".swarmgateignore"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			continue
		}
		return ParseIgnorePatterns(string(data))
	}
	return &IgnoreMatcher{}
}

// ParseIgnorePatterns parses newline-delimited ignore globs, ignoring blanks and # comments.
func ParseIgnorePatterns(content string) *IgnoreMatcher {
	var pats []string
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		pats = append(pats, filepath.ToSlash(line))
	}
	return &IgnoreMatcher{patterns: pats}
}

// Match reports whether relPath (slash-separated or OS-native) matches any ignore pattern.
func (m *IgnoreMatcher) Match(relPath string) bool {
	if m == nil || len(m.patterns) == 0 {
		return false
	}
	rel := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relPath)), "./")
	if rel == "" {
		return false
	}
	base := path.Base(rel)
	for _, p := range m.patterns {
		if strings.HasSuffix(p, "/") {
			dir := strings.TrimSuffix(p, "/")
			if rel == dir || strings.HasPrefix(rel, dir+"/") || strings.Contains(rel, "/"+dir+"/") || base == dir {
				return true
			}
			continue
		}
		if ok, _ := path.Match(p, rel); ok {
			return true
		}
		if ok, _ := path.Match(p, base); ok {
			return true
		}
	}
	return false
}
