package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"swarm-gate/internal/tools"
)

func defaultGeminiCookiePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "swarm-gate", "cookies", "gem-1.json")
}

func (s *Server) handleGeminiSend(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ConvID     string `json:"convId"`
		Prompt     string `json:"prompt"`
		CookiePath string `json:"cookiePath"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	cookiePath := strings.TrimSpace(req.CookiePath)
	if cookiePath == "" {
		cookiePath = defaultGeminiCookiePath()
	}
	body, err := tools.SendGeminiMessage(r.Context(), nil, "https://gemini.google.com", cookiePath, req.ConvID, req.Prompt)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bytes": len(body)})
}
