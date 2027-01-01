package server

import (
	"encoding/json"
	"net/http"
)

func (s *Server) handleSwarmGet(w http.ResponseWriter, r *http.Request) {
	boardRaw, _ := s.tools.CallInternal(r.Context(), "board", json.RawMessage(`{"action":"status"}`))
	poolRaw, _ := s.tools.CallInternal(r.Context(), "worker_pool", json.RawMessage(`{"action":"usage"}`))

	var boardData, poolData any
	if boardRaw != "" {
		_ = json.Unmarshal([]byte(boardRaw), &boardData)
	}
	if poolRaw != "" {
		_ = json.Unmarshal([]byte(poolRaw), &poolData)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"board":  boardData,
		"worker": poolData,
	})
}

func (s *Server) handleSwarmAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target  string         `json:"target"` // "board" | "worker_pool"
		Payload map[string]any `json:"payload"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	if req.Target != "board" && req.Target != "worker_pool" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "target must be board or worker_pool"})
		return
	}
	raw, err := json.Marshal(req.Payload)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	out, err := s.tools.CallInternal(r.Context(), req.Target, raw)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	var parsed any
	if json.Unmarshal([]byte(out), &parsed) == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": parsed})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": out})
}
