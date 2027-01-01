package routing

// TargetTier identifies the execution backend selected by the cost/latency-aware router.
type TargetTier string

const (
	TierLocal     TargetTier = "local-llm"
	TierGeminiWeb TargetTier = "gemini-web"
	TierPaidAPI   TargetTier = "paid-api"
)

// RouteRequest captures task signals used to pick between local, Gemini Web, and Paid API.
type RouteRequest struct {
	TaskKind       string  // "chore", "triage", "summary", "code", "deep_research"
	EstimatedToks  int     // approximate input+output token count
	MaxLatencyMS   int     // 0 means no strict latency cap
	LocalAvailable bool    // whether llama-server has an idle healthy slot
	GeminiQuotaPct float64 // remaining Gemini Web quota percentage (0..100)
	AllowPaidAPI   bool    // whether Paid API fallback is permitted
	RequireStrict  bool    // requires guaranteed SLA/structured output
}

// RouteDecision explains which backend tier was selected and why.
type RouteDecision struct {
	Tier   TargetTier `json:"tier"`
	Reason string     `json:"reason"`
}

// RouteTask chooses the cheapest backend that satisfies task complexity, latency,
// and availability constraints.
func RouteTask(req RouteRequest) RouteDecision {
	if req.RequireStrict && req.AllowPaidAPI {
		return RouteDecision{Tier: TierPaidAPI, Reason: "strict SLA/schema requested"}
	}
	isLight := req.TaskKind == "chore" || req.TaskKind == "triage" || req.TaskKind == "summary" || (req.EstimatedToks > 0 && req.EstimatedToks <= 1500)
	if isLight && req.LocalAvailable {
		return RouteDecision{Tier: TierLocal, Reason: "light task routed to idle local-llm"}
	}
	if req.LocalAvailable && req.GeminiQuotaPct < 15 {
		return RouteDecision{Tier: TierLocal, Reason: "gemini quota below 15%, offloaded to local-llm"}
	}
	if req.GeminiQuotaPct >= 15 && (req.MaxLatencyMS == 0 || req.MaxLatencyMS >= 3000) {
		return RouteDecision{Tier: TierGeminiWeb, Reason: "sufficient gemini quota for task"}
	}
	if req.AllowPaidAPI {
		return RouteDecision{Tier: TierPaidAPI, Reason: "escalated to paid-api due to quota or latency constraint"}
	}
	if req.LocalAvailable {
		return RouteDecision{Tier: TierLocal, Reason: "fallback to local-llm (paid-api disabled)"}
	}
	return RouteDecision{Tier: TierGeminiWeb, Reason: "best-effort fallback to gemini-web"}
}
