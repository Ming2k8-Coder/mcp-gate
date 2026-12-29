//go:build windows

package main

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

func setDetachedProcAttr(cmd *exec.Cmd) {
	const (
		createNewProcessGroup = 0x00000200
		detachedProcess       = 0x00000008
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNewProcessGroup | detachedProcess,
	}
}

func isMCPGateProcess(pid int) bool {
	return processAlive(pid)
}

func processAlive(pid int) bool {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	// On Windows FindProcess always succeeds; treat as best-effort alive.
	return proc != nil
}

func terminatePID(pid int, pidFile string, _ time.Duration) error {
	if proc, err := os.FindProcess(pid); err == nil {
		_ = proc.Kill()
	}
	_ = os.Remove(pidFile)
	return nil
}
