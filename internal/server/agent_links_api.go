package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"swarm-gate/internal/security"
)

type agentLinkStore struct {
	mu      sync.RWMutex
	entries []security.AgentTokenEntry
}

var defaultAgentLinks agentLinkStore

func (s *Server) handleAgentLinksList(w http.ResponseWriter, r *http.Request) {
	defaultAgentLinks.mu.RLock()
	items := make([]security.AgentTokenEntry, len(defaultAgentLinks.entries))
	copy(items, defaultAgentLinks.entries)
	defaultAgentLinks.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"links": items})
}

func (s *Server) handleAgentLinksGenerate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID         string `json:"id"`
		Role       string `json:"role"`
		ReadOnly   bool   `json:"readOnly"`
		AllowShell bool   `json:"allowShell"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		var buf [4]byte
		_, _ = rand.Read(buf[:])
		id = "agent-" + hex.EncodeToString(buf[:])
	}
	rawToken, entry, err := security.NewAgentToken(id, req.Role, req.ReadOnly, req.AllowShell)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	defaultAgentLinks.mu.Lock()
	defaultAgentLinks.entries = append(defaultAgentLinks.entries, entry)
	defaultAgentLinks.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"entry": entry,
		"token": rawToken,
	})
}

func (s *Server) handleAgentLinksRevoke(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "id is required"})
		return
	}
	defaultAgentLinks.mu.Lock()
	kept := defaultAgentLinks.entries[:0]
	removed := 0
	for _, e := range defaultAgentLinks.entries {
		if e.ID == id {
			removed++
			continue
		}
		kept = append(kept, e)
	}
	defaultAgentLinks.entries = kept
	defaultAgentLinks.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
}

func verifyAgentLink(candidate string) (security.AgentIdentity, bool) {
	defaultAgentLinks.mu.RLock()
	entries := make([]security.AgentTokenEntry, len(defaultAgentLinks.entries))
	copy(entries, defaultAgentLinks.entries)
	defaultAgentLinks.mu.RUnlock()
	return security.VerifyAgentToken(entries, candidate)
}
