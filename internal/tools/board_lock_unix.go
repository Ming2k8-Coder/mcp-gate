//go:build !windows

package tools

import (
	"os"
	"path/filepath"
	"syscall"
)

func withBoardLock(boardPath string, fn func() error) error {
	boardMu.Lock()
	defer boardMu.Unlock()

	lockPath := boardPath + ".lock"
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()

	return fn()
}
