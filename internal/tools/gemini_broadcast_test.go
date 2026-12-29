package tools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBroadcastGeminiStandupPartialFailureAndTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte("pong"))
		case "/fail":
			http.Error(w, "boom", http.StatusBadGateway)
		case "/slow":
			select {
			case <-time.After(300 * time.Millisecond):
				_, _ = w.Write([]byte("late"))
			case <-r.Context().Done():
			}
		}
	}))
	defer srv.Close()

	slots := []GeminiChatSlot{
		{AgentID: "fe-1", ConvID: "ok"},
		{AgentID: "be-1", ConvID: "fail"},
		{AgentID: "qa-1", ConvID: "slow"},
	}

	send := func(ctx context.Context, s GeminiChatSlot, _ string) (int, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/"+s.ConvID, nil)
		if err != nil {
			return 0, err
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return 0, http.ErrNotSupported
		}
		return 4, nil
	}

	results := BroadcastGeminiStandup(context.Background(), slots, "standup", 2, 80*time.Millisecond, send)
	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
	if !results[0].OK || results[0].Bytes != 4 {
		t.Fatalf("expected fe-1 OK, got %+v", results[0])
	}
	if results[1].OK || results[1].Error == "" {
		t.Fatalf("expected be-1 failure, got %+v", results[1])
	}
	if results[2].OK || !strings.Contains(strings.ToLower(results[2].Error), "deadline") {
		t.Fatalf("expected qa-1 timeout, got %+v", results[2])
	}
}
