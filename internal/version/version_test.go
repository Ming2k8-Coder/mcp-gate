package version

import (
	"regexp"
	"strings"
	"testing"
)

var semverPattern = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

func TestVersionSSOT(t *testing.T) {
	if !semverPattern.MatchString(Version) {
		t.Fatalf("internal/version/VERSION must be strict semver X.Y.Z, got %q", Version)
	}
	if got := BuildVersion(); !strings.HasPrefix(got, Version) {
		t.Fatalf("BuildVersion() = %q, expected prefix %q", got, Version)
	}
}
