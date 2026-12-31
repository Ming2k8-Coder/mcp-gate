package genai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestInteractionsClientDeepResearchAndState(t *testing.T) {
	var gotKey, gotPath, gotMethod string
	var gotReq InteractionRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-goog-api-key")
		gotPath = r.URL.Path
		gotMethod = r.Method
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&gotReq)
			_ = json.NewEncoder(w).Encode(InteractionResponse{ID: "int_123", Status: "in_progress"})
			return
		}
		_ = json.NewEncoder(w).Encode(InteractionResponse{ID: "int_123", Status: "completed", Output: "report ready"})
	}))
	defer srv.Close()

	client := NewInteractionsClient(srv.URL, "test-key", srv.Client())
	created, err := client.CreateDeepResearch(context.Background(), "Compare MCP gateways", "int_prev")
	if err != nil {
		t.Fatalf("CreateDeepResearch failed: %v", err)
	}
	if created.ID != "int_123" || created.Status != "in_progress" {
		t.Fatalf("unexpected create response: %+v", created)
	}
	if gotKey != "test-key" || gotMethod != http.MethodPost || gotPath != "/v1beta/interactions" {
		t.Fatalf("unexpected request metadata: key=%q method=%q path=%q", gotKey, gotMethod, gotPath)
	}
	if gotReq.Agent != DefaultDeepResearchAgent || gotReq.PreviousInteractionID != "int_prev" || !gotReq.Store || !gotReq.Background {
		t.Fatalf("unexpected Deep Research payload: %+v", gotReq)
	}

	fetched, err := client.Get(context.Background(), "int_123")
	if err != nil || fetched.Status != "completed" || fetched.Output != "report ready" {
		t.Fatalf("unexpected Get response: fetched=%+v err=%v", fetched, err)
	}
}
