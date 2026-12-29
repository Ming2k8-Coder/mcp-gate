package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"swarm-gate/internal/tools"
)

func (s *Server) handleGeminiSend(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ConvID     string `json:"convId"`
		Prompt     string `json:"prompt"`
		EndpointID string `json:"endpointId"`
		CookiePath string `json:"cookiePath"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	cookiePath := strings.TrimSpace(req.CookiePath)
	if cookiePath == "" {
		dir, err := tools.DefaultGeminiCookiesDir()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "cannot resolve cookies dir"})
			return
		}
		resolved, err := tools.ResolveGeminiCookiePath(dir, req.EndpointID)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		cookiePath = resolved
	}
	if rep, err := tools.CheckGeminiCookieFile(cookiePath, time.Now()); err == nil && rep.Exists && rep.WorldReadable {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "cookie file is world-readable; run chmod 600", "mode": rep.Mode})
		return
	}
	body, err := tools.SendGeminiMessage(r.Context(), nil, "https://gemini.google.com", cookiePath, req.ConvID, req.Prompt)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bytes": len(body)})
}
