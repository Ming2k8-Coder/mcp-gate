package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"swarm-gate/internal/tools"
)

func geminiBaseURL() string {
	if base := strings.TrimSpace(os.Getenv("SWARM_GATE_GEMINI_BASE_URL")); base != "" {
		return strings.TrimRight(base, "/")
	}
	return "https://gemini.google.com"
}

func resolveCookieForEndpoint(endpointID, explicitPath string) (string, int, string) {
	cookiePath := strings.TrimSpace(explicitPath)
	if cookiePath == "" {
		dir, err := tools.DefaultGeminiCookiesDir()
		if err != nil {
			return "", http.StatusInternalServerError, "cannot resolve cookies dir"
		}
		resolved, err := tools.ResolveGeminiCookiePath(dir, endpointID)
		if err != nil {
			return "", http.StatusBadRequest, err.Error()
		}
		cookiePath = resolved
	}
	if rep, err := tools.CheckGeminiCookieFile(cookiePath, time.Now()); err == nil && rep.Exists && rep.WorldReadable {
		return "", http.StatusForbidden, "cookie file is world-readable; run chmod 600"
	}
	return cookiePath, 0, ""
}

func (s *Server) handleGeminiSend(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Agent      string `json:"agent"`
		ConvID     string `json:"convId"`
		ResponseID string `json:"responseId"`
		ChoiceID   string `json:"choiceId"`
		Prompt     string `json:"prompt"`
		EndpointID string `json:"endpointId"`
		CookiePath string `json:"cookiePath"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	convID := strings.TrimSpace(req.ConvID)
	responseID := strings.TrimSpace(req.ResponseID)
	choiceID := strings.TrimSpace(req.ChoiceID)
	endpointID := strings.TrimSpace(req.EndpointID)
	var reg *tools.GeminiChatRegistry
	if req.Agent != "" {
		if path, err := tools.DefaultGeminiChatsPath(); err == nil {
			reg = tools.NewGeminiChatRegistry(path)
			if slot, ok, err := reg.Get(req.Agent); err == nil && ok {
				if convID == "" {
					convID = slot.ConvID
				}
				if responseID == "" {
					responseID = slot.ResponseID
				}
				if choiceID == "" {
					choiceID = slot.ChoiceID
				}
				if endpointID == "" {
					endpointID = slot.EndpointID
				}
			}
		}
	}
	cookiePath, errCode, errMsg := resolveCookieForEndpoint(endpointID, req.CookiePath)
	if errCode != 0 {
		writeJSON(w, errCode, map[string]any{"error": errMsg})
		return
	}
	body, err := tools.SendGeminiTurn(r.Context(), nil, geminiBaseURL(), cookiePath, convID, responseID, choiceID, req.Prompt)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	parsed := tools.ParseGeminiStreamGenerate([]byte(body))
	if reg != nil && req.Agent != "" {
		_ = reg.UpdateTurn(req.Agent, parsed.ConvID, parsed.ResponseID, parsed.ChoiceID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"bytes":      len(body),
		"convId":     parsed.ConvID,
		"responseId": parsed.ResponseID,
		"choiceId":   parsed.ChoiceID,
		"text":       parsed.Text,
	})
}

func (s *Server) handleGeminiBroadcast(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Agents      []string `json:"agents"`
		Prompt      string   `json:"prompt"`
		Concurrency int      `json:"concurrency"`
		TimeoutSec  int      `json:"timeoutSec"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	path, err := tools.DefaultGeminiChatsPath()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "cannot resolve chat registry path"})
		return
	}
	reg := tools.NewGeminiChatRegistry(path)
	all, err := reg.List()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	var slots []tools.GeminiChatSlot
	for _, a := range req.Agents {
		if slot, ok := all[strings.TrimSpace(a)]; ok {
			slots = append(slots, slot)
		}
	}
	timeout := time.Duration(req.TimeoutSec) * time.Second
	results := tools.BroadcastGeminiStandup(r.Context(), slots, req.Prompt, req.Concurrency, timeout,
		func(ctx context.Context, slot tools.GeminiChatSlot, prompt string) (int, error) {
			cp, code, msg := resolveCookieForEndpoint(slot.EndpointID, "")
			if code != 0 {
				return 0, errors.New(msg)
			}
			b, err := tools.SendGeminiTurn(ctx, nil, geminiBaseURL(), cp, slot.ConvID, slot.ResponseID, slot.ChoiceID, prompt)
			if err != nil {
				return 0, err
			}
			return len(b), nil
		},
	)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "results": results})
}

func (s *Server) handleGeminiPool(w http.ResponseWriter, r *http.Request) {
	dir, err := tools.DefaultGeminiCookiesDir()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "cannot resolve cookies dir"})
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "profiles": []any{}})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	type profileView struct {
		EndpointID    string   `json:"endpointId"`
		Mode          string   `json:"mode"`
		OK            bool     `json:"ok"`
		WorldReadable bool     `json:"worldReadable"`
		CookieCount   int      `json:"cookieCount"`
		Missing       []string `json:"missing,omitempty"`
		Expired       []string `json:"expired,omitempty"`
		Warnings      []string `json:"warnings,omitempty"`
		RemainingPct  *float64 `json:"remainingPct,omitempty"`
		ResetAt       string   `json:"resetAt,omitempty"`
		CooldownUntil string   `json:"cooldownUntil,omitempty"`
		OKCount       int      `json:"okCount,omitempty"`
		ErrCount      int      `json:"errCount,omitempty"`
	}
	poolByID := map[string]tools.AccountSlot{}
	for _, slot := range s.orchestrator().pool.Snapshot() {
		poolByID[slot.EndpointID] = slot
	}
	var out []profileView
	now := time.Now()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		p, err := tools.ResolveGeminiCookiePath(dir, id)
		if err != nil {
			continue
		}
		rep, err := tools.CheckGeminiCookieFile(filepath.Clean(p), now)
		if err != nil {
			out = append(out, profileView{EndpointID: id, OK: false, Warnings: []string{err.Error()}})
			continue
		}
		pv := profileView{
			EndpointID:    id,
			Mode:          rep.Mode,
			OK:            rep.OK,
			WorldReadable: rep.WorldReadable,
			CookieCount:   rep.CookieCount,
			Missing:       rep.Missing,
			Expired:       rep.Expired,
			Warnings:      rep.Warnings,
		}
		if slot, ok := poolByID[id]; ok {
			pct := slot.RemainingPct
			pv.RemainingPct = &pct
			if !slot.ResetAt.IsZero() {
				pv.ResetAt = slot.ResetAt.UTC().Format(time.RFC3339)
			}
			if !slot.CooldownUntil.IsZero() {
				pv.CooldownUntil = slot.CooldownUntil.UTC().Format(time.RFC3339)
			}
			pv.OKCount = slot.OKCount
			pv.ErrCount = slot.ErrCount
		}
		out = append(out, pv)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EndpointID < out[j].EndpointID })
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "profiles": out})
}
