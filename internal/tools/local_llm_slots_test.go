package tools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSlotLeaseAndForceErase(t *testing.T) {
	var gotMethod, gotPath, gotAction string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotAction = r.URL.Query().Get("action")
		if r.URL.Path == "/slots/9" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	mgr := NewSlotLeaseManager(srv.URL, time.Minute, srv.Client())
	now := time.Date(2026, 12, 31, 1, 0, 0, 0, time.UTC)

	if _, err := mgr.Acquire(2, "worker-a", now); err != nil {
		t.Fatalf("acquire failed: %v", err)
	}
	if _, err := mgr.Acquire(2, "worker-b", now.Add(10*time.Second)); err == nil {
		t.Fatal("expected conflict while slot 2 lease is active")
	}

	// Lease on slot 2 expires at +1m; slot 5 stays active.
	if _, err := mgr.Acquire(5, "worker-b", now.Add(30*time.Second)); err != nil {
		t.Fatalf("acquire slot 5 failed: %v", err)
	}
	erased, errs := mgr.ReapStuckSlots(context.Background(), now.Add(65*time.Second))
	if len(errs) != 0 || len(erased) != 1 || erased[0] != 2 {
		t.Fatalf("expected slot 2 erased with no errors, got erased=%v errs=%v", erased, errs)
	}
	if gotMethod != http.MethodPost || gotPath != "/slots/2" || gotAction != "erase" {
		t.Fatalf("unexpected erase request: %s %s?action=%s", gotMethod, gotPath, gotAction)
	}

	// Non-2xx returns error.
	if err := mgr.ForceEraseSlot(context.Background(), 9); err == nil {
		t.Fatal("expected error for HTTP 500 erase response")
	}

	// Release clears lease immediately.
	mgr.Release(5, "worker-b")
	if _, err := mgr.Acquire(5, "worker-c", now.Add(70*time.Second)); err != nil {
		t.Fatalf("expected slot 5 available after release, got %v", err)
	}
}
