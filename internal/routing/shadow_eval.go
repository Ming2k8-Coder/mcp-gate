package routing

import "sync"

// ShadowComparison records a side-effect-free comparison between a primary
// routing policy decision and a candidate shadow policy decision.
type ShadowComparison struct {
	TraceID   string `json:"traceId"`
	Primary   string `json:"primary"`
	Candidate string `json:"candidate"`
	Agreed    bool   `json:"agreed"`
}

// ShadowReport summarizes accumulated shadow-mode comparisons.
type ShadowReport struct {
	Total         int                `json:"total"`
	Agreed        int                `json:"agreed"`
	Diverged      int                `json:"diverged"`
	AgreementRate float64            `json:"agreementRate"`
	Comparisons   []ShadowComparison `json:"comparisons,omitempty"`
}

// ShadowEvaluator compares a primary policy against a candidate policy without
// executing any side effects or altering the primary decision.
type ShadowEvaluator struct {
	mu          sync.Mutex
	primaryFn   func(input string) string
	candidateFn func(input string) string
	history     []ShadowComparison
	agreed      int
	diverged    int
}

// NewShadowEvaluator constructs a ShadowEvaluator for primaryFn vs candidateFn.
func NewShadowEvaluator(primaryFn, candidateFn func(input string) string) *ShadowEvaluator {
	return &ShadowEvaluator{
		primaryFn:   primaryFn,
		candidateFn: candidateFn,
	}
}

// Evaluate runs both policies, records the comparison, and returns ONLY the primary decision.
func (e *ShadowEvaluator) Evaluate(traceID, input string) (string, ShadowComparison) {
	primary := ""
	if e.primaryFn != nil {
		primary = e.primaryFn(input)
	}
	candidate := ""
	if e.candidateFn != nil {
		candidate = e.candidateFn(input)
	}
	comp := ShadowComparison{
		TraceID:   traceID,
		Primary:   primary,
		Candidate: candidate,
		Agreed:    primary == candidate,
	}
	e.mu.Lock()
	if comp.Agreed {
		e.agreed++
	} else {
		e.diverged++
	}
	e.history = append(e.history, comp)
	e.mu.Unlock()
	return primary, comp
}

// Report returns the aggregated agreement rate and comparison log.
func (e *ShadowEvaluator) Report() ShadowReport {
	e.mu.Lock()
	defer e.mu.Unlock()
	total := e.agreed + e.diverged
	rate := 0.0
	if total > 0 {
		rate = float64(e.agreed) / float64(total)
	}
	cp := make([]ShadowComparison, len(e.history))
	copy(cp, e.history)
	return ShadowReport{
		Total:         total,
		Agreed:        e.agreed,
		Diverged:      e.diverged,
		AgreementRate: rate,
		Comparisons:   cp,
	}
}
