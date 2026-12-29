package tools

import (
	"context"
	"sync"
	"time"
)

// BroadcastResult reports per-agent outcome of a concurrent standup broadcast.
type BroadcastResult struct {
	AgentID string `json:"agentId"`
	ConvID  string `json:"convId,omitempty"`
	OK      bool   `json:"ok"`
	Bytes   int    `json:"bytes,omitempty"`
	Error   string `json:"error,omitempty"`
}

// BroadcastSender abstracts sending a prompt to one agent slot (for offline unit tests).
type BroadcastSender func(ctx context.Context, slot GeminiChatSlot, prompt string) (int, error)

// BroadcastGeminiStandup sends prompt to all given slots concurrently with bounded concurrency
// and per-slot timeout, isolating partial failures.
func BroadcastGeminiStandup(
	ctx context.Context,
	slots []GeminiChatSlot,
	prompt string,
	maxConcurrency int,
	perSlotTimeout time.Duration,
	send BroadcastSender,
) []BroadcastResult {
	if len(slots) == 0 {
		return nil
	}
	if maxConcurrency <= 0 {
		maxConcurrency = 3
	}
	if perSlotTimeout <= 0 {
		perSlotTimeout = 15 * time.Second
	}

	results := make([]BroadcastResult, len(slots))
	sem := make(chan struct{}, maxConcurrency)
	var wg sync.WaitGroup

	for i, slot := range slots {
		wg.Add(1)
		go func(idx int, s GeminiChatSlot) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[idx] = BroadcastResult{AgentID: s.AgentID, ConvID: s.ConvID, OK: false, Error: ctx.Err().Error()}
				return
			}

			sctx, cancel := context.WithTimeout(ctx, perSlotTimeout)
			defer cancel()
			n, err := send(sctx, s, prompt)
			if err != nil {
				results[idx] = BroadcastResult{AgentID: s.AgentID, ConvID: s.ConvID, OK: false, Error: err.Error()}
				return
			}
			results[idx] = BroadcastResult{AgentID: s.AgentID, ConvID: s.ConvID, OK: true, Bytes: n}
		}(i, slot)
	}
	wg.Wait()
	return results
}
