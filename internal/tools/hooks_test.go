package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHookMiddlewareVerdicts(t *testing.T) {
	reg, _, _ := newTestRegistry(t)
	var onErrCalls atomic.Int32

	reg.AddOnErrorHook(func(ctx context.Context, ev ToolCallEvent) (HookResult, error) {
		onErrCalls.Add(1)
		return HookResult{Verdict: HookAllow}, nil
	})

	// allow verdict passes through
	reg.AddPreToolCallHook(func(ctx context.Context, ev ToolCallEvent) (HookResult, error) {
		return HookResult{Verdict: HookAllow}, nil
	})
	out, err := reg.Call(context.Background(), "list_workspaces", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("expected allow to succeed, got: %v", err)
	}
	if !strings.Contains(out, `"workspaces"`) {
		t.Fatalf("unexpected output: %s", out)
	}

	// transform verdict modifies output (redact)
	reg.AddPostToolCallHook(func(ctx context.Context, ev ToolCallEvent) (HookResult, error) {
		return HookResult{Verdict: HookTransform, Output: "[REDACTED]"}, nil
	})
	out, err = reg.Call(context.Background(), "list_workspaces", json.RawMessage(`{}`))
	if err != nil || out != "[REDACTED]" {
		t.Fatalf("expected redacted output, got out=%q err=%v", out, err)
	}

	// deny verdict blocks tool call with reason and triggers OnError
	reg.AddPreToolCallHook(func(ctx context.Context, ev ToolCallEvent) (HookResult, error) {
		if ev.Tool == "list_workspaces" {
			return HookResult{Verdict: HookDeny, Reason: "blocked by test policy"}, nil
		}
		return HookResult{Verdict: HookAllow}, nil
	})
	_, err = reg.Call(context.Background(), "list_workspaces", json.RawMessage(`{}`))
	if err == nil || !strings.Contains(err.Error(), "blocked by test policy") {
		t.Fatalf("expected deny error with reason, got: %v", err)
	}
	if onErrCalls.Load() != 1 {
		t.Fatalf("expected OnError called once, got %d", onErrCalls.Load())
	}
}

func TestHookMiddlewareTransformArgs(t *testing.T) {
	reg, _, _ := newTestRegistry(t)
	reg.AddPreToolCallHook(func(ctx context.Context, ev ToolCallEvent) (HookResult, error) {
		return HookResult{
			Verdict: HookTransform,
			Args:    json.RawMessage(`{"action":"status"}`),
		}, nil
	})
	t.Setenv("SWARM_GATE_BOARD_DIR", t.TempDir())
	// Original args have invalid action; transformed args rewrite it to "status".
	out, err := reg.Call(context.Background(), "board", json.RawMessage(`{"action":"invalid"}`))
	if err != nil {
		t.Fatalf("expected transformed args to succeed, got: %v", err)
	}
	if !strings.Contains(out, `"counts"`) {
		t.Fatalf("expected board status output, got: %s", out)
	}
}

func TestHookMiddlewareFailClosedOnErrorAndTimeout(t *testing.T) {
	t.Run("error", func(t *testing.T) {
		reg, _, _ := newTestRegistry(t)
		reg.AddPreToolCallHook(func(ctx context.Context, ev ToolCallEvent) (HookResult, error) {
			return HookResult{}, errors.New("hook crashed")
		})
		_, err := reg.Call(context.Background(), "list_workspaces", json.RawMessage(`{}`))
		if err == nil || !strings.Contains(err.Error(), "hook crashed") {
			t.Fatalf("expected fail-closed error, got: %v", err)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		reg, _, _ := newTestRegistry(t)
		reg.SetHookTimeout(30 * time.Millisecond)
		reg.AddPreToolCallHook(func(ctx context.Context, ev ToolCallEvent) (HookResult, error) {
			<-ctx.Done()
			return HookResult{}, ctx.Err()
		})
		_, err := reg.Call(context.Background(), "list_workspaces", json.RawMessage(`{}`))
		if err == nil || !strings.Contains(err.Error(), "timed out") && !strings.Contains(err.Error(), "deadline exceeded") {
			t.Fatalf("expected fail-closed timeout error, got: %v", err)
		}
	})

	t.Run("post_error", func(t *testing.T) {
		reg, _, _ := newTestRegistry(t)
		reg.AddPostToolCallHook(func(ctx context.Context, ev ToolCallEvent) (HookResult, error) {
			return HookResult{}, errors.New("redact failed")
		})
		_, err := reg.Call(context.Background(), "list_workspaces", json.RawMessage(`{}`))
		if err == nil || !strings.Contains(err.Error(), "redact failed") {
			t.Fatalf("expected fail-closed post hook error, got: %v", err)
		}
	})

	t.Run("unknown_verdict", func(t *testing.T) {
		reg, _, _ := newTestRegistry(t)
		reg.AddPreToolCallHook(func(ctx context.Context, ev ToolCallEvent) (HookResult, error) {
			return HookResult{Verdict: HookVerdict("maybe")}, nil
		})
		_, err := reg.Call(context.Background(), "list_workspaces", json.RawMessage(`{}`))
		if err == nil || !strings.Contains(err.Error(), "unknown verdict") {
			t.Fatalf("expected fail-closed unknown verdict error, got: %v", err)
		}
	})
}
