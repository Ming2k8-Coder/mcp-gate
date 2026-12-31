package tools

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

func TestSafeCallAndCallbackRecoverPanics(t *testing.T) {
	if err := SafeCall("ok", func() error { return nil }); err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	sentinel := errors.New("boom")
	if err := SafeCall("err", func() error { return sentinel }); !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
	err := SafeCall("panicky-board", func() error {
		panic("nil pointer dereference")
	})
	if err == nil || !strings.Contains(err.Error(), "panic in panicky-board") || !strings.Contains(err.Error(), "nil pointer dereference") {
		t.Fatalf("expected formatted panic error, got %v", err)
	}
	if cbErr := SafeCallback("cb", func() { panic("cb boom") }); cbErr == nil || !strings.Contains(cbErr.Error(), "cb boom") {
		t.Fatalf("expected callback panic error, got %v", cbErr)
	}
}

func TestSafeGoReportsRecoveredPanic(t *testing.T) {
	var wg sync.WaitGroup
	wg.Add(1)
	var gotErr error
	SafeGo("bg-worker", func() {
		panic("worker crash")
	}, func(err error) {
		gotErr = err
		wg.Done()
	})
	wg.Wait()
	if gotErr == nil || !strings.Contains(gotErr.Error(), "panic in bg-worker") || !strings.Contains(gotErr.Error(), "worker crash") {
		t.Fatalf("expected recovered goroutine error, got %v", gotErr)
	}
}
