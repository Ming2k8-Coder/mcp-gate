package security

import (
	"fmt"
	"os"
	"runtime"
)

// CheckStrictFilePerms verifies that a sensitive file (token, cookie jar, or config)
// is not group- or world-readable/writable (mode & 0o077 == 0) on Unix platforms.
// On Windows it is a no-op because POSIX permission bits do not map cleanly.
func CheckStrictFilePerms(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	perm := info.Mode().Perm()
	if perm&0o077 != 0 {
		return fmt.Errorf("insecure permissions %04o on %s (expected 0600 or stricter; run chmod 600)", perm, path)
	}
	return nil
}
