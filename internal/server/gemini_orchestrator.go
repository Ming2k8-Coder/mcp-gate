package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"swarm-gate/internal/tools"
)

// geminiOrchestrator bundles the runtime multi-account routing, quota tracking,
// handoff checkpoints, token-bucket checks, caching, circuit breaker, and audit trail.
type geminiOrchestrator struct {
	mu      sync.Mutex
	pool    *tools.AccountPool
	router  *tools.WeightedRouter
	handoff *tools.HandoffManager
	audit   *tools.RoutingAuditTrail
	cache   *tools.RequestCache
	bucket  *tools.TokenBucket
	breaker *tools.MultiLayerBreaker
}

func (s *Server) orchestrator() *geminiOrchestrator {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.orch != nil {
		return s.orch
	}
	handoffPath := ""
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		handoffPath = filepath.Join(cfgDir, "swarm-gate", "handoffs.json")
	}
	if override := strings.TrimSpace(os.Getenv("SWARM_GATE_BOARD_DIR")); override != "" {
		handoffPath = filepath.Join(override, "handoffs.json")
	}
	hm, _ := tools.NewHandoffManager(handoffPath)
	s.orch = &geminiOrchestrator{
		pool:    tools.NewAccountPool(),
		router:  tools.NewWeightedRouter(tools.DefaultRouterConfig()),
		handoff: hm,
		audit:   tools.NewRoutingAuditTrail(200),
		cache:   tools.NewRequestCache(256, 5*time.Minute),
		bucket:  tools.NewTokenBucket(50000, 1000, time.Now().UTC()),
		breaker: tools.NewMultiLayerBreaker(3, 5000, 30*time.Second, 2*time.Minute),
	}
	return s.orch
}

func (o *geminiOrchestrator) syncProfilesFromDisk(now time.Time) {
	dir, err := tools.DefaultGeminiCookiesDir()
	if err != nil {
		return
	}
	ids, err := o.pool.DiscoverProfiles(dir, now)
	if err != nil {
		return
	}
	for _, id := range ids {
		o.router.RegisterAccount(tools.AccountProfile{EndpointID: id})
	}
}

func (s *Server) handleGeminiUsageUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EndpointID   string            `json:"endpointId"`
		Roles        []string          `json:"roles"`
		RemainingPct float64           `json:"remainingPct"`
		ResetAt      string            `json:"resetAt"`
		RPMHeadroom  float64           `json:"rpmHeadroom"`
		TPMHeadroom  float64           `json:"tpmHeadroom"`
		StatusCode   int               `json:"statusCode"`
		ErrorBody    string            `json:"errorBody"`
		Headers      map[string]string `json:"headers"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	id := strings.TrimSpace(req.EndpointID)
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "endpointId is required"})
		return
	}
	now := time.Now().UTC()
	var resetAt time.Time
	if strings.TrimSpace(req.ResetAt) != "" {
		if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(req.ResetAt)); err == nil {
			resetAt = ts
		}
	}
	upstreamHdr := make(http.Header, len(req.Headers))
	for k, v := range req.Headers {
		if strings.TrimSpace(k) != "" {
			upstreamHdr.Set(k, v)
		}
	}
	o := s.orchestrator()
	o.mu.Lock()
	o.pool.Register(id, "")
	o.router.RegisterAccount(tools.AccountProfile{EndpointID: id, Roles: req.Roles})
	rpm := req.RPMHeadroom
	if rpm == 0 {
		rpm = -1
	}
	tpm := req.TPMHeadroom
	if tpm == 0 {
		tpm = -1
	}
	o.pool.ReportQuota(id, req.RemainingPct, resetAt, now)
	o.router.UpdateQuota(id, req.RemainingPct, resetAt, rpm, tpm, now)
	rl := tools.NormalizeRateLimitHeaders("google", req.StatusCode, upstreamHdr, req.ErrorBody, now)
	if rl.Limited {
		o.pool.ReportFailure(id, rl.RetryAfter, rl.Reason, now)
		o.router.ReportCallOutcome(id, false, 0, 0, now)
	}
	o.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"endpointId":   id,
		"remainingPct": req.RemainingPct,
		"cooldown":     req.RemainingPct <= 0 || rl.Limited,
		"rateLimit":    rl,
	})
}

func (s *Server) handleGeminiDispatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Role            string `json:"role"`
		Prompt          string `json:"prompt"`
		TraceID         string `json:"traceId"`
		Model           string `json:"model"`
		UseCache        bool   `json:"useCache"`
		EstimatedTokens int    `json:"estimatedTokens"`
		DryRun          bool   `json:"dryRun"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	now := time.Now().UTC()
	traceID := strings.TrimSpace(req.TraceID)
	if traceID == "" {
		traceID = fmt.Sprintf("tr-%d", now.UnixNano())
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = "auto"
	}

	o := s.orchestrator()
	if req.UseCache && strings.TrimSpace(req.Prompt) != "" {
		key := tools.CacheKey(model, req.Prompt)
		if val, ok := o.cache.Get(key, now); ok {
			o.audit.Record(tools.RoutingAuditEntry{
				TraceID:       traceID,
				ChosenAccount: "cache",
				Tier:          tools.TierGeminiWeb,
				Reason:        "request_cache_hit",
				FallbackDepth: 0,
				Timestamp:     now,
			})
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":            true,
				"cached":        true,
				"traceId":       traceID,
				"endpointId":    "cache",
				"text":          val,
				"fallbackDepth": 0,
			})
			return
		}
	}

	if req.EstimatedTokens > 0 {
		o.mu.Lock()
		ok, wait := o.bucket.CanConsume(float64(req.EstimatedTokens), now)
		o.mu.Unlock()
		if !ok {
			writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"ok":      false,
				"error":   "token_bucket_exhausted",
				"waitMs":  wait.Milliseconds(),
				"traceId": traceID,
			})
			return
		}
	}

	o.mu.Lock()
	allowed, reason := o.breaker.Allow(now)
	o.mu.Unlock()
	if !allowed {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"ok":      false,
			"error":   "circuit_breaker_open",
			"reason":  reason,
			"traceId": traceID,
		})
		return
	}

	o.mu.Lock()
	o.syncProfilesFromDisk(now)
	var score float64
	res, err := tools.ExecuteFallbackChain(traceID, tools.DefaultFallbackChain, o.audit, func(tier tools.ProviderTier) (string, error) {
		switch tier {
		case tools.TierGeminiWeb:
			dec, rerr := o.router.Route(req.Role, now)
			if rerr != nil {
				return "", rerr
			}
			score = dec.Score
			return dec.EndpointID, nil
		case tools.TierGeminiAPI:
			if strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) == "" && strings.TrimSpace(os.Getenv("SWARM_GATE_GEMINI_API_KEY")) == "" {
				return "", fmt.Errorf("api_tier_unconfigured")
			}
			return "gemini-api", nil
		case tools.TierLlamaCpp:
			return tools.LocalLLMFallbackEndpoint, nil
		default:
			return "", fmt.Errorf("unsupported_tier")
		}
	}, now)
	o.mu.Unlock()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": err.Error(), "traceId": traceID})
		return
	}

	if req.DryRun {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"dryRun":        true,
			"traceId":       traceID,
			"tier":          res.Tier,
			"endpointId":    res.AccountID,
			"fallbackDepth": res.FallbackDepth,
			"score":         score,
			"errors":        res.Errors,
		})
		return
	}
	if res.Tier == tools.TierGeminiAPI {
		writeJSON(w, http.StatusNotImplemented, map[string]any{
			"ok":            false,
			"error":         "api_tier_execution_not_implemented",
			"traceId":       traceID,
			"tier":          res.Tier,
			"endpointId":    res.AccountID,
			"fallbackDepth": res.FallbackDepth,
			"errors":        res.Errors,
		})
		return
	}
	if res.Tier == tools.TierLlamaCpp {
		status := http.StatusServiceUnavailable
		errCode := "local_llm_unconfigured"
		if strings.TrimSpace(os.Getenv("SWARM_GATE_LLAMA_CPP_URL")) != "" {
			status = http.StatusNotImplemented
			errCode = "local_llm_execution_not_implemented"
		}
		writeJSON(w, status, map[string]any{
			"ok":            false,
			"error":         errCode,
			"traceId":       traceID,
			"tier":          res.Tier,
			"endpointId":    res.AccountID,
			"fallbackDepth": res.FallbackDepth,
			"errors":        res.Errors,
		})
		return
	}

	if req.EstimatedTokens > 0 {
		o.mu.Lock()
		o.bucket.Consume(float64(req.EstimatedTokens), now)
		o.mu.Unlock()
	}

	cookiePath, code, msg := resolveCookieForEndpoint(res.AccountID, "")
	if code != 0 {
		o.mu.Lock()
		o.router.ReportCallOutcome(res.AccountID, false, 0, 0, now)
		o.mu.Unlock()
		writeJSON(w, code, map[string]any{"ok": false, "error": msg, "traceId": traceID, "endpointId": res.AccountID})
		return
	}
	start := time.Now()
	body, sendErr := tools.SendGeminiTurn(r.Context(), nil, geminiBaseURL(), cookiePath, "", "", "", req.Prompt)
	elapsedMs := float64(time.Since(start).Milliseconds())
	if sendErr != nil {
		o.mu.Lock()
		o.pool.ReportFailure(res.AccountID, 0, sendErr.Error(), now)
		o.router.ReportCallOutcome(res.AccountID, false, elapsedMs, elapsedMs, now)
		o.breaker.Record(http.StatusBadGateway, elapsedMs, 0, now)
		o.mu.Unlock()
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": sendErr.Error(), "traceId": traceID, "endpointId": res.AccountID})
		return
	}
	parsed := tools.ParseGeminiStreamGenerate([]byte(body))
	o.mu.Lock()
	o.pool.ReportSuccess(res.AccountID, now)
	o.router.ReportCallOutcome(res.AccountID, true, elapsedMs, elapsedMs, now)
	o.breaker.Record(http.StatusOK, elapsedMs, 0, now)
	o.mu.Unlock()
	if req.UseCache && strings.TrimSpace(req.Prompt) != "" && parsed.Text != "" {
		o.cache.Set(tools.CacheKey(model, req.Prompt), parsed.Text, now)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"traceId":       traceID,
		"tier":          res.Tier,
		"endpointId":    res.AccountID,
		"fallbackDepth": res.FallbackDepth,
		"score":         score,
		"bytes":         len(body),
		"convId":        parsed.ConvID,
		"text":          parsed.Text,
	})
}

func (s *Server) handleGeminiHandoffGet(w http.ResponseWriter, _ *http.Request) {
	o := s.orchestrator()
	if o.handoff == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "handoffs": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "handoffs": o.handoff.ListHandoffs()})
}

func (s *Server) handleGeminiHandoffPost(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action             string `json:"action"` // create | claim
		TaskID             string `json:"taskId"`
		Role               string `json:"role"`
		FromAccount        string `json:"fromAccount"`
		ToAccount          string `json:"toAccount"`
		Branch             string `json:"branch"`
		Worktree           string `json:"worktree"`
		LastPingNote       string `json:"lastPingNote"`
		RollbackSnapshotID string `json:"rollbackSnapshotId"`
		PendingSummary     string `json:"pendingSummary"`
		Reason             string `json:"reason"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	o := s.orchestrator()
	if o.handoff == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "handoff manager unavailable"})
		return
	}
	now := time.Now().UTC()
	if strings.EqualFold(strings.TrimSpace(req.Action), "claim") {
		cp, err := o.handoff.ClaimHandoff(req.TaskID, req.ToAccount, now)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "handoff": cp})
		return
	}
	o.mu.Lock()
	cp, err := o.handoff.CreateHandoff(o.router, tools.HandoffRequest{
		TaskID:             req.TaskID,
		Role:               req.Role,
		FromAccount:        req.FromAccount,
		Branch:             req.Branch,
		Worktree:           req.Worktree,
		LastPingNote:       req.LastPingNote,
		RollbackSnapshotID: req.RollbackSnapshotID,
		PendingSummary:     req.PendingSummary,
		Reason:             req.Reason,
	}, now)
	o.mu.Unlock()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "handoff": cp})
}

func (s *Server) handleGeminiAudit(w http.ResponseWriter, _ *http.Request) {
	o := s.orchestrator()
	var handoffs []tools.TaskHandoffCheckpoint
	if o.handoff != nil {
		handoffs = o.handoff.ListHandoffs()
	}
	o.mu.Lock()
	accounts := o.router.Snapshot()
	pool := o.pool.Snapshot()
	auditEntries := o.audit.Entries()
	o.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"accounts": accounts,
		"pool":     pool,
		"audit":    auditEntries,
		"handoffs": handoffs,
	})
}
