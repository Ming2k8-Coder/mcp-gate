package harness

import (
	"errors"
	"testing"
)

func TestLoopGuardDetectsRepeatedFailuresAndResetsOnSuccess(t *testing.T) {
	guard := NewLoopGuard(3)
	args := []byte(`{"command":"go test"}`)
	failErr := errors.New("exit 1")

	if tripped, n, _ := guard.Record("run_checks", args, failErr); tripped || n != 1 {
		t.Fatalf("call 1: got tripped=%v n=%d", tripped, n)
	}
	if tripped, n, _ := guard.Record("run_checks", args, failErr); tripped || n != 2 {
		t.Fatalf("call 2: got tripped=%v n=%d", tripped, n)
	}
	if tripped, n, sig := guard.Record("run_checks", args, failErr); !tripped || n != 3 || sig == "" {
		t.Fatalf("call 3 should trip: got tripped=%v n=%d sig=%q", tripped, n, sig)
	}

	// Success clears streak for that tool.
	guard.Record("run_checks", args, nil)
	if tripped, n, _ := guard.Record("run_checks", args, failErr); tripped || n != 1 {
		t.Fatalf("after reset expected n=1, got tripped=%v n=%d", tripped, n)
	}
}
