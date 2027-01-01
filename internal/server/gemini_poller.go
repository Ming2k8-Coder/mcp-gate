package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"swarm-gate/internal/tools"
)

// QuotaPollResult summarizes one profile's quota refresh outcome.
// Cookie values and SNlM0e tokens are never included.
type QuotaPollResult struct {
	EndpointID string `json:"endpointId"`
	OK         bool   `json:"ok"`
	Exhausted  bool   `json:"exhausted"`
	RefillUnix int64  `json:"refillUnix,omitempty"`
	Error      string `json:"error,omitempty"`
}

// quotaPollerState holds background ticker lifecycle state per Server instance.
type quotaPollerState struct {
	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	baseURL string
	client  *http.Client
	lastRun time.Time
	running bool
}

func (s *Server) quotaPoller() *quotaPollerState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.poller != nil {
		return s.poller
	}
	base := strings.TrimSpace(os.Getenv("SWARM_GATE_GEMINI_BASE_URL"))
	if base == "" {
		base = "https://gemini.google.com"
	}
	s.poller = &quotaPollerState{
		baseURL: base,
		client:  &http.Client{Timeout: 20 * time.Second},
	}
	return s.poller
}

// RefreshPoolQuotas discovers healthy cookie profiles from dir (defaulting to
// DefaultGeminiCookiesDir) and polls VxUbXb quota for either one targetEndpoint
// or every healthy profile. Results are pushed into both AccountPool and WeightedRouter.
func (s *Server) RefreshPoolQuotas(ctx context.Context, cookiesDir, targetEndpoint string, now time.Time) []QuotaPollResult {
	if strings.TrimSpace(cookiesDir) == "" {
		dir, err := tools.DefaultGeminiCookiesDir()
		if err != nil {
			return []QuotaPollResult{{OK: false, Error: "cannot resolve cookies dir"}}
		}
		cookiesDir = dir
	}

	o := s.orchestrator()
	p := s.quotaPoller()
	p.mu.Lock()
	baseURL := p.baseURL
	client := p.client
	p.mu.Unlock()

	o.mu.Lock()
	o.pool.DiscoverProfiles(cookiesDir, now)
	target := strings.TrimSpace(targetEndpoint)
	snap := o.pool.Snapshot()
	o.mu.Unlock()

	var results []QuotaPollResult
	for _, slot := range snap {
		if target != "" && slot.EndpointID != target {
			continue
		}
		if slot.CookiePath == "" {
			continue
		}
		// Never read world-readable cookie jars.
		if rep, err := tools.CheckGeminiCookieFile(slot.CookiePath, now); err == nil && rep.Exists && rep.WorldReadable {
			results = append(results, QuotaPollResult{
				EndpointID: slot.EndpointID,
				OK:         false,
				Error:      "cookie file is world-readable; run chmod 600",
			})
			continue
		}
		refillUnix, exhausted, err := tools.FetchAndReportGeminiQuota(ctx, client, baseURL, o.pool, slot.EndpointID, slot.CookiePath, now)
		if err != nil {
			o.mu.Lock()
			o.router.ReportCallOutcome(slot.EndpointID, false, 0, 0, now)
			o.mu.Unlock()
			results = append(results, QuotaPollResult{
				EndpointID: slot.EndpointID,
				OK:         false,
				Error:      err.Error(),
			})
			continue
		}
		var resetAt time.Time
		if refillUnix > 0 {
			resetAt = time.Unix(refillUnix, 0).UTC()
		}
		remaining := 100.0
		if exhausted {
			remaining = 0
		}
		o.mu.Lock()
		o.router.RegisterAccount(tools.AccountProfile{EndpointID: slot.EndpointID})
		o.router.UpdateQuota(slot.EndpointID, remaining, resetAt, -1, -1, now)
		o.mu.Unlock()
		results = append(results, QuotaPollResult{
			EndpointID: slot.EndpointID,
			OK:         true,
			Exhausted:  exhausted,
			RefillUnix: refillUnix,
		})
	}

	p.mu.Lock()
	p.lastRun = now.UTC()
	p.mu.Unlock()
	return results
}

// StartQuotaPoller launches a cancellable background goroutine that periodically
// refreshes quota for all healthy cookie profiles. Calling it while already running is a no-op.
func (s *Server) StartQuotaPoller(parent context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	p := s.quotaPoller()
	p.mu.Lock()
	if p.running {
		p.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	p.cancel = cancel
	p.done = done
	p.running = true
	p.mu.Unlock()

	go func() {
		defer close(done)
		defer func() {
			p.mu.Lock()
			p.running = false
			p.cancel = nil
			p.mu.Unlock()
		}()
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				s.RefreshPoolQuotas(ctx, "", "", now.UTC())
			}
		}
	}()
}

// StopQuotaPoller cancels the background quota poller and waits for it to exit.
func (s *Server) StopQuotaPoller() {
	p := s.quotaPoller()
	p.mu.Lock()
	cancel := p.cancel
	done := p.done
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

func (s *Server) handleGeminiPoolRefresh(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EndpointID string `json:"endpointId"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req)
	}
	results := s.RefreshPoolQuotas(r.Context(), "", req.EndpointID, time.Now().UTC())
	p := s.quotaPoller()
	p.mu.Lock()
	running := p.running
	lastRun := p.lastRun
	p.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"running": running,
		"lastRun": lastRun,
		"results": results,
	})
}
