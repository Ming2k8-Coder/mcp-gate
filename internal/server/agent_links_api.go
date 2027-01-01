package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"swarm-gate/internal/security"
	"swarm-gate/internal/tools"
)

type agentLinkStore struct {
	mu      sync.RWMutex
	path    string
	loaded  bool
	entries []security.AgentTokenEntry
}

var defaultAgentLinks agentLinkStore

func agentLinksFilePath() (string, error) {
	if override := strings.TrimSpace(os.Getenv("SWARM_GATE_AGENT_LINKS_FILE")); override != "" {
		return override, nil
	}
	base := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "swarm-gate", "agent_links.json"), nil
}

func (st *agentLinkStore) ensureLoadedLocked() {
	if st.loaded {
		return
	}
	st.loaded = true
	if st.path == "" {
		if p, err := agentLinksFilePath(); err == nil {
			st.path = p
		}
	}
	if st.path == "" {
		return
	}
	data, err := os.ReadFile(st.path)
	if err != nil || len(strings.TrimSpace(string(data))) == 0 {
		return
	}
	var entries []security.AgentTokenEntry
	if json.Unmarshal(data, &entries) == nil {
		st.entries = entries
	}
}

func (st *agentLinkStore) saveLocked() error {
	if st.path == "" {
		p, err := agentLinksFilePath()
		if err != nil {
			return err
		}
		st.path = p
	}
	dir := filepath.Dir(st.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st.entries, "", "  ")
	if err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(dir, ".agent-links-*.tmp")
	if err != nil {
		return err
	}
	tmp := tmpFile.Name()
	cleanup := func() { _ = os.Remove(tmp) }
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		cleanup()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmp, st.path); err != nil {
		cleanup()
		return err
	}
	return nil
}

func (s *Server) handleAgentLinksList(w http.ResponseWriter, r *http.Request) {
	defaultAgentLinks.mu.Lock()
	defaultAgentLinks.ensureLoadedLocked()
	type agentLinkView struct {
		ID             string   `json:"id"`
		Role           string   `json:"role,omitempty"`
		ReadOnly       bool     `json:"readOnly,omitempty"`
		AllowShell     bool     `json:"allowShell,omitempty"`
		AllowedBundles []string `json:"allowedBundles,omitempty"`
		CreatedAt      string   `json:"createdAt"`
	}
	items := make([]agentLinkView, 0, len(defaultAgentLinks.entries))
	for _, e := range defaultAgentLinks.entries {
		items = append(items, agentLinkView{
			ID:             e.ID,
			Role:           e.Role,
			ReadOnly:       e.ReadOnly,
			AllowShell:     e.AllowShell,
			AllowedBundles: append([]string(nil), e.AllowedBundles...),
			CreatedAt:      e.CreatedAt,
		})
	}
	defaultAgentLinks.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"links": items})
}

func (s *Server) handleAgentLinksGenerate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID             string   `json:"id"`
		Role           string   `json:"role"`
		ReadOnly       *bool    `json:"readOnly"`
		AllowShell     *bool    `json:"allowShell"`
		AllowedBundles []string `json:"allowedBundles"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	// Per ADR 0001: default new scoped links to readOnly=false, allowShell=true
	// (still allowlist-only unless explicitly escalated).
	readOnly := false
	if req.ReadOnly != nil {
		readOnly = *req.ReadOnly
	}
	allowShell := true
	if req.AllowShell != nil {
		allowShell = *req.AllowShell
	}

	id := strings.TrimSpace(req.ID)
	if id == "" {
		var buf [4]byte
		_, _ = rand.Read(buf[:])
		id = "agent-" + hex.EncodeToString(buf[:])
	}
	rawToken, entry, err := security.NewAgentToken(id, req.Role, readOnly, allowShell)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	for _, b := range req.AllowedBundles {
		if clean := strings.TrimSpace(b); clean != "" {
			entry.AllowedBundles = append(entry.AllowedBundles, clean)
		}
	}
	defaultAgentLinks.mu.Lock()
	defaultAgentLinks.ensureLoadedLocked()
	for _, existing := range defaultAgentLinks.entries {
		if existing.ID == id {
			defaultAgentLinks.mu.Unlock()
			writeJSON(w, http.StatusConflict, map[string]any{"error": "agent link id already exists"})
			return
		}
	}
	defaultAgentLinks.entries = append(defaultAgentLinks.entries, entry)
	saveErr := defaultAgentLinks.saveLocked()
	defaultAgentLinks.mu.Unlock()

	if saveErr != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to persist agent link"})
		return
	}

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
	defaultAgentLinks.ensureLoadedLocked()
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
	saveErr := defaultAgentLinks.saveLocked()
	defaultAgentLinks.mu.Unlock()

	if saveErr != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to persist revocation"})
		return
	}

	var pausedWorkspaces []string
	var requeuedTasks []string
	if removed > 0 && s.cfg != nil {
		now := time.Now().UTC()
		reason := "agent token revoked"
		for _, ws := range s.cfg.ListWorkspaces() {
			if paused, err := tools.PauseWorkerSlot(ws.Name, id, reason); err == nil && paused {
				pausedWorkspaces = append(pausedWorkspaces, ws.Name)
			}
			if reqTasks, err := tools.RequeueAgentBoardTasks(ws.Name, id, reason, now); err == nil && len(reqTasks) > 0 {
				requeuedTasks = append(requeuedTasks, reqTasks...)
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"removed":          removed,
		"pausedWorkspaces": pausedWorkspaces,
		"requeuedTasks":    requeuedTasks,
	})
}

func verifyAgentLink(candidate string) (security.AgentIdentity, bool) {
	defaultAgentLinks.mu.Lock()
	defaultAgentLinks.ensureLoadedLocked()
	entries := make([]security.AgentTokenEntry, len(defaultAgentLinks.entries))
	copy(entries, defaultAgentLinks.entries)
	defaultAgentLinks.mu.Unlock()
	return security.VerifyAgentToken(entries, candidate)
}
