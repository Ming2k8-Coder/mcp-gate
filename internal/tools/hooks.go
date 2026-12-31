package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

// HookVerdict is the normalized verdict returned by a tool-call hook.
type HookVerdict string

const (
	HookAllow     HookVerdict = "allow"
	HookDeny      HookVerdict = "deny"
	HookTransform HookVerdict = "transform"
)

// DefaultHookTimeout bounds each hook execution so stalled hooks fail closed.
const DefaultHookTimeout = 5 * time.Second

// ToolCallEvent carries tool execution context across PreToolCall, PostToolCall, and OnError hooks.
type ToolCallEvent struct {
	Tool      string
	Workspace string
	Args      json.RawMessage
	Output    string
	Err       error
	Elapsed   time.Duration
}

// HookResult is the normalized output of a tool-call hook.
type HookResult struct {
	Verdict HookVerdict
	Reason  string
	Args    json.RawMessage
	Output  string
}

// ToolHook inspects, denies, or transforms a tool call event.
type ToolHook func(ctx context.Context, ev ToolCallEvent) (HookResult, error)

// HookChain manages concurrency-safe PreToolCall, PostToolCall, and OnError hooks.
type HookChain struct {
	mu      sync.RWMutex
	timeout time.Duration
	pre     []ToolHook
	post    []ToolHook
	onErr   []ToolHook
}

func (c *HookChain) setTimeout(d time.Duration) {
	c.mu.Lock()
	c.timeout = d
	c.mu.Unlock()
}

func (c *HookChain) addPre(h ToolHook) {
	if h == nil {
		return
	}
	c.mu.Lock()
	c.pre = append(c.pre, h)
	c.mu.Unlock()
}

func (c *HookChain) addPost(h ToolHook) {
	if h == nil {
		return
	}
	c.mu.Lock()
	c.post = append(c.post, h)
	c.mu.Unlock()
}

func (c *HookChain) addOnError(h ToolHook) {
	if h == nil {
		return
	}
	c.mu.Lock()
	c.onErr = append(c.onErr, h)
	c.mu.Unlock()
}

func (c *HookChain) snapshot() (timeout time.Duration, pre, post, onErr []ToolHook) {
	c.mu.RLock()
	timeout = c.timeout
	if timeout <= 0 {
		timeout = DefaultHookTimeout
	}
	if len(c.pre) > 0 {
		pre = make([]ToolHook, len(c.pre))
		copy(pre, c.pre)
	}
	if len(c.post) > 0 {
		post = make([]ToolHook, len(c.post))
		copy(post, c.post)
	}
	if len(c.onErr) > 0 {
		onErr = make([]ToolHook, len(c.onErr))
		copy(onErr, c.onErr)
	}
	c.mu.RUnlock()
	return
}

func runHookWithTimeout(ctx context.Context, timeout time.Duration, h ToolHook, ev ToolCallEvent) (HookResult, error) {
	hctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	type outcome struct {
		res HookResult
		err error
	}
	ch := make(chan outcome, 1)
	go func() {
		res, err := h(hctx, ev)
		ch <- outcome{res: res, err: err}
	}()

	select {
	case out := <-ch:
		return out.res, out.err
	case <-hctx.Done():
		return HookResult{}, fmt.Errorf("hook timed out: %w", hctx.Err())
	}
}

func hookDenyReason(reason string) string {
	if r := strings.TrimSpace(reason); r != "" {
		return r
	}
	return "denied by policy"
}

func (c *HookChain) runPre(ctx context.Context, ev ToolCallEvent) (json.RawMessage, error) {
	timeout, hooks, _, _ := c.snapshot()
	if len(hooks) == 0 {
		return ev.Args, nil
	}
	for _, h := range hooks {
		res, err := runHookWithTimeout(ctx, timeout, h, ev)
		if err != nil {
			return nil, fmt.Errorf("pre-tool-call hook failed for %s: %w", ev.Tool, err)
		}
		switch res.Verdict {
		case "", HookAllow:
		case HookDeny:
			return nil, fmt.Errorf("tool %s denied by hook: %s", ev.Tool, hookDenyReason(res.Reason))
		case HookTransform:
			if len(res.Args) > 0 {
				ev.Args = res.Args
			}
		default:
			return nil, fmt.Errorf("pre-tool-call hook returned unknown verdict %q for %s", res.Verdict, ev.Tool)
		}
	}
	return ev.Args, nil
}

func (c *HookChain) runPost(ctx context.Context, ev ToolCallEvent) (string, error) {
	timeout, _, hooks, _ := c.snapshot()
	if len(hooks) == 0 {
		return ev.Output, nil
	}
	for _, h := range hooks {
		res, err := runHookWithTimeout(ctx, timeout, h, ev)
		if err != nil {
			return "", fmt.Errorf("post-tool-call hook failed for %s: %w", ev.Tool, err)
		}
		switch res.Verdict {
		case "", HookAllow:
		case HookDeny:
			return "", fmt.Errorf("tool %s output denied by hook: %s", ev.Tool, hookDenyReason(res.Reason))
		case HookTransform:
			ev.Output = res.Output
		default:
			return "", fmt.Errorf("post-tool-call hook returned unknown verdict %q for %s", res.Verdict, ev.Tool)
		}
	}
	return ev.Output, nil
}

func (c *HookChain) runOnError(ctx context.Context, ev ToolCallEvent) {
	timeout, _, _, hooks := c.snapshot()
	for _, h := range hooks {
		_, _ = runHookWithTimeout(ctx, timeout, h, ev)
	}
}

// SetHookTimeout sets the per-hook execution timeout (defaults to DefaultHookTimeout).
func (r *Registry) SetHookTimeout(d time.Duration) {
	r.hooks.setTimeout(d)
}

// AddPreToolCallHook appends a hook executed before every tool call.
func (r *Registry) AddPreToolCallHook(h ToolHook) {
	r.hooks.addPre(h)
}

// AddPostToolCallHook appends a hook executed after every successful tool call.
func (r *Registry) AddPostToolCallHook(h ToolHook) {
	r.hooks.addPost(h)
}

// AddOnErrorHook appends a hook executed when a tool call returns an error.
func (r *Registry) AddOnErrorHook(h ToolHook) {
	r.hooks.addOnError(h)
}
