package harness

import (
	"fmt"
	"sort"
	"strings"
)

// ToolTraceStep represents a single tool invocation captured during a harness run.
type ToolTraceStep struct {
	Tool       string `json:"tool"`
	Bytes      int64  `json:"bytes"`
	DurationMs int64  `json:"durationMs"`
	OK         bool   `json:"ok"`
}

// ReplayTrace summarizes a complete prompt/tool run for baseline vs candidate comparison.
type ReplayTrace struct {
	Label string          `json:"label"`
	Steps []ToolTraceStep `json:"steps"`
}

// ToolDelta compares call count, bytes, duration, and errors for one tool name.
type ToolDelta struct {
	Tool            string `json:"tool"`
	BaselineCalls   int    `json:"baselineCalls"`
	CandidateCalls  int    `json:"candidateCalls"`
	CallDelta       int    `json:"callDelta"`
	BaselineBytes   int64  `json:"baselineBytes"`
	CandidateBytes  int64  `json:"candidateBytes"`
	BytesDelta      int64  `json:"bytesDelta"`
	BaselineMs      int64  `json:"baselineMs"`
	CandidateMs     int64  `json:"candidateMs"`
	DurationMsDelta int64  `json:"durationMsDelta"`
	BaselineErrors  int    `json:"baselineErrors"`
	CandidateErrors int    `json:"candidateErrors"`
	ErrorDelta      int    `json:"errorDelta"`
}

// ReplayDiff captures aggregate and per-tool differences between two harness runs.
type ReplayDiff struct {
	BaselineLabel    string      `json:"baselineLabel"`
	CandidateLabel   string      `json:"candidateLabel"`
	BaselineCalls    int         `json:"baselineCalls"`
	CandidateCalls   int         `json:"candidateCalls"`
	CallDelta        int         `json:"callDelta"`
	BaselineBytes    int64       `json:"baselineBytes"`
	CandidateBytes   int64       `json:"candidateBytes"`
	BytesDelta       int64       `json:"bytesDelta"`
	BytesChangePct   float64     `json:"bytesChangePct"`
	BaselineMs       int64       `json:"baselineMs"`
	CandidateMs      int64       `json:"candidateMs"`
	DurationMsDelta  int64       `json:"durationMsDelta"`
	BaselineSuccess  float64     `json:"baselineSuccess"`
	CandidateSuccess float64     `json:"candidateSuccess"`
	Regressed        bool        `json:"regressed"`
	Reasons          []string    `json:"reasons,omitempty"`
	ByTool           []ToolDelta `json:"byTool,omitempty"`
}

type toolAgg struct {
	calls  int
	bytes  int64
	ms     int64
	errors int
}

func aggregateTrace(trace ReplayTrace) (totalCalls int, totalBytes, totalMs int64, totalErr int, byTool map[string]*toolAgg) {
	byTool = make(map[string]*toolAgg)
	for _, st := range trace.Steps {
		name := strings.TrimSpace(st.Tool)
		if name == "" {
			name = "unknown"
		}
		a := byTool[name]
		if a == nil {
			a = &toolAgg{}
			byTool[name] = a
		}
		a.calls++
		totalCalls++
		if st.Bytes > 0 {
			a.bytes += st.Bytes
			totalBytes += st.Bytes
		}
		if st.DurationMs > 0 {
			a.ms += st.DurationMs
			totalMs += st.DurationMs
		}
		if !st.OK {
			a.errors++
			totalErr++
		}
	}
	return totalCalls, totalBytes, totalMs, totalErr, byTool
}

func successRate(total, errs int) float64 {
	if total <= 0 {
		return 1
	}
	return float64(total-errs) / float64(total)
}

// CompareReplayTraces diffs candidate against baseline and flags regressions in
// success rate, bytes (+20% default), or latency (+25% default).
func CompareReplayTraces(baseline, candidate ReplayTrace) ReplayDiff {
	bCalls, bBytes, bMs, bErr, bMap := aggregateTrace(baseline)
	cCalls, cBytes, cMs, cErr, cMap := aggregateTrace(candidate)

	namesSet := make(map[string]struct{}, len(bMap)+len(cMap))
	for k := range bMap {
		namesSet[k] = struct{}{}
	}
	for k := range cMap {
		namesSet[k] = struct{}{}
	}
	names := make([]string, 0, len(namesSet))
	for k := range namesSet {
		names = append(names, k)
	}
	sort.Strings(names)

	byTool := make([]ToolDelta, 0, len(names))
	for _, name := range names {
		ba := bMap[name]
		if ba == nil {
			ba = &toolAgg{}
		}
		ca := cMap[name]
		if ca == nil {
			ca = &toolAgg{}
		}
		byTool = append(byTool, ToolDelta{
			Tool:            name,
			BaselineCalls:   ba.calls,
			CandidateCalls:  ca.calls,
			CallDelta:       ca.calls - ba.calls,
			BaselineBytes:   ba.bytes,
			CandidateBytes:  ca.bytes,
			BytesDelta:      ca.bytes - ba.bytes,
			BaselineMs:      ba.ms,
			CandidateMs:     ca.ms,
			DurationMsDelta: ca.ms - ba.ms,
			BaselineErrors:  ba.errors,
			CandidateErrors: ca.errors,
			ErrorDelta:      ca.errors - ba.errors,
		})
	}

	bSucc := successRate(bCalls, bErr)
	cSucc := successRate(cCalls, cErr)
	var bytesPct float64
	if bBytes > 0 {
		bytesPct = float64(cBytes-bBytes) * 100 / float64(bBytes)
	}

	var reasons []string
	if cSucc < bSucc {
		reasons = append(reasons, fmt.Sprintf("success_rate_dropped:%.2f->%.2f", bSucc, cSucc))
	}
	if bBytes > 0 && bytesPct > 20.0 {
		reasons = append(reasons, fmt.Sprintf("bytes_regressed:+%.1f%%", bytesPct))
	}
	if bMs > 0 && float64(cMs-bMs)/float64(bMs) > 0.25 {
		reasons = append(reasons, fmt.Sprintf("latency_regressed:%dms->%dms", bMs, cMs))
	}

	return ReplayDiff{
		BaselineLabel:    baseline.Label,
		CandidateLabel:   candidate.Label,
		BaselineCalls:    bCalls,
		CandidateCalls:   cCalls,
		CallDelta:        cCalls - bCalls,
		BaselineBytes:    bBytes,
		CandidateBytes:   cBytes,
		BytesDelta:       cBytes - bBytes,
		BytesChangePct:   bytesPct,
		BaselineMs:       bMs,
		CandidateMs:      cMs,
		DurationMsDelta:  cMs - bMs,
		BaselineSuccess:  bSucc,
		CandidateSuccess: cSucc,
		Regressed:        len(reasons) > 0,
		Reasons:          reasons,
		ByTool:           byTool,
	}
}
