package routing

import "testing"

func TestRouteTaskCostAndLatency(t *testing.T) {
	// Light chore with idle local slot -> local-llm.
	if d := RouteTask(RouteRequest{TaskKind: "chore", LocalAvailable: true, GeminiQuotaPct: 80}); d.Tier != TierLocal {
		t.Fatalf("expected local-llm for chore, got %+v", d)
	}
	// Low Gemini quota (<15%) with local available -> local-llm.
	if d := RouteTask(RouteRequest{TaskKind: "code", LocalAvailable: true, GeminiQuotaPct: 10}); d.Tier != TierLocal {
		t.Fatalf("expected local-llm on low quota, got %+v", d)
	}
	// Normal coding task with healthy Gemini quota -> gemini-web.
	if d := RouteTask(RouteRequest{TaskKind: "code", EstimatedToks: 4000, LocalAvailable: true, GeminiQuotaPct: 60}); d.Tier != TierGeminiWeb {
		t.Fatalf("expected gemini-web for code, got %+v", d)
	}
	// Tight latency budget with Paid API allowed -> paid-api.
	if d := RouteTask(RouteRequest{TaskKind: "code", EstimatedToks: 4000, MaxLatencyMS: 1000, GeminiQuotaPct: 60, AllowPaidAPI: true}); d.Tier != TierPaidAPI {
		t.Fatalf("expected paid-api on tight latency, got %+v", d)
	}
	// Strict SLA with Paid API allowed -> paid-api.
	if d := RouteTask(RouteRequest{TaskKind: "code", RequireStrict: true, AllowPaidAPI: true, GeminiQuotaPct: 90}); d.Tier != TierPaidAPI {
		t.Fatalf("expected paid-api for strict SLA, got %+v", d)
	}
}
