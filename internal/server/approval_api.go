package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"swarm-gate/internal/security"
)

var (
	approvalGateMu   sync.Mutex
	approvalGateInst *security.ApprovalGate
)

func defaultApprovalGatePath() string {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "swarm-gate", "approvals.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "swarm-gate", "approvals.json")
}

func (s *Server) approvalGate() *security.ApprovalGate {
	approvalGateMu.Lock()
	defer approvalGateMu.Unlock()
	if approvalGateInst == nil {
		approvalGateInst = security.NewApprovalGate(defaultApprovalGatePath(), security.DefaultApprovalTTL)
	}
	return approvalGateInst
}

func (s *Server) handleApprovalsList(w http.ResponseWriter, r *http.Request) {
	items, err := s.approvalGate().List(time.Now().UTC())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "approvals": items})
}

func (s *Server) handleApprovalsDecide(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID      string `json:"id"`
		Approve bool   `json:"approve"`
		By      string `json:"by"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	by := strings.TrimSpace(req.By)
	if by == "" {
		by = "dashboard"
	}
	item, err := s.approvalGate().Decide(strings.TrimSpace(req.ID), req.Approve, by, time.Now().UTC())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "approval": item})
}
