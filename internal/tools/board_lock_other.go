//go:build windows

package tools

func withBoardLock(_ string, fn func() error) error {
	boardMu.Lock()
	defer boardMu.Unlock()
	return fn()
}
