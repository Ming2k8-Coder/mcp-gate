package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

type ThinkingStep struct {
	Agent string `json:"agent"`
	Type  string `json:"type"` // e.g. THINKING | TOOL_CALL
	Text  string `json:"text"`
	TS    string `json:"ts"`
}

type thinkingStore struct {
	mu    sync.RWMutex
	steps []ThinkingStep
}

const maxThinkingSteps = 200

var defaultThinking thinkingStore

func (s *Server) handleGeminiThinkingGet(w http.ResponseWriter, r *http.Request) {
	agentFilter := strings.TrimSpace(r.URL.Query().Get("agent"))
	defaultThinking.mu.RLock()
	out := make([]ThinkingStep, 0, len(defaultThinking.steps))
	for _, st := range defaultThinking.steps {
		if agentFilter == "" || strings.EqualFold(st.Agent, agentFilter) {
			out = append(out, st)
		}
	}
	defaultThinking.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"steps": out})
}

func (s *Server) handleGeminiThinkingPost(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Agent string `json:"agent"`
		Steps []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"steps"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	agent := strings.TrimSpace(req.Agent)
	if agent == "" {
		agent = "agent"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	defaultThinking.mu.Lock()
	for _, st := range req.Steps {
		txt := strings.TrimSpace(st.Text)
		if txt == "" {
			continue
		}
		typ := strings.TrimSpace(st.Type)
		if typ == "" {
			typ = "THINKING"
		}
		defaultThinking.steps = append(defaultThinking.steps, ThinkingStep{
			Agent: agent,
			Type:  typ,
			Text:  txt,
			TS:    now,
		})
	}
	if len(defaultThinking.steps) > maxThinkingSteps {
		defaultThinking.steps = defaultThinking.steps[len(defaultThinking.steps)-maxThinkingSteps:]
	}
	total := len(defaultThinking.steps)
	defaultThinking.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "total": total})
}
