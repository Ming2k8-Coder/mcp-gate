package tools

import (
	"fmt"
	"runtime/debug"
	"strings"
)

// formatRecoveredPanic converts a recovered panic value into a structured error
// including a bounded stack trace for diagnostics.
func formatRecoveredPanic(name string, rec any) error {
	label := strings.TrimSpace(name)
	if label == "" {
		label = "anonymous"
	}
	stack := string(debug.Stack())
	const maxStackBytes = 4096
	if len(stack) > maxStackBytes {
		stack = stack[:maxStackBytes] + "\n... (truncated)"
	}
	return fmt.Errorf("panic in %s: %v\n%s", label, rec, stack)
}

// SafeCall executes fn and converts any panic into a returned error so board
// handlers and callbacks cannot crash the daemon process.
func SafeCall(name string, fn func() error) (err error) {
	if fn == nil {
		return nil
	}
	defer func() {
		if rec := recover(); rec != nil {
			err = formatRecoveredPanic(name, rec)
		}
	}()
	return fn()
}

// SafeCallback executes a void board callback with panic recovery.
func SafeCallback(name string, fn func()) (err error) {
	if fn == nil {
		return nil
	}
	return SafeCall(name, func() error {
		fn()
		return nil
	})
}

// SafeGo runs fn in a background goroutine with panic recovery. When fn panics,
// onPanic is invoked with the formatted error (if non-nil).
func SafeGo(name string, fn func(), onPanic func(error)) {
	if fn == nil {
		return
	}
	go func() {
		if err := SafeCallback(name, fn); err != nil && onPanic != nil {
			_ = SafeCallback(name+":onPanic", func() {
				onPanic(err)
			})
		}
	}()
}
