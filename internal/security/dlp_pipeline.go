package security

import (
	"regexp"
	"strings"
)

// DLPResult summarizes the output of running a DLP redaction pipeline.
type DLPResult struct {
	Output  string   `json:"output"`
	Redacts int      `json:"redacts"`
	Rules   []string `json:"rules,omitempty"`
}

// DLPFilter transforms text and reports how many redactions occurred.
type DLPFilter interface {
	Name() string
	Apply(input string) (output string, count int)
}

type regexDLPFilter struct {
	name        string
	pattern     *regexp.Regexp
	replacement string
}

func (f regexDLPFilter) Name() string { return f.name }

func (f regexDLPFilter) Apply(input string) (string, int) {
	count := 0
	out := f.pattern.ReplaceAllStringFunc(input, func(_ string) string {
		count++
		return f.replacement
	})
	return out, count
}

// NewRegexDLPFilter creates a pluggable regex-based DLP redaction filter.
func NewRegexDLPFilter(name, expr, replacement string) (DLPFilter, error) {
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, err
	}
	if replacement == "" {
		replacement = "[REDACTED]"
	}
	return regexDLPFilter{name: name, pattern: re, replacement: replacement}, nil
}

// DefaultDLPFilters returns built-in secret-redaction filters for common credentials.
func DefaultDLPFilters() []DLPFilter {
	return []DLPFilter{
		regexDLPFilter{
			name:        "github_pat",
			pattern:     regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}\b`),
			replacement: "[REDACTED_GITHUB_TOKEN]",
		},
		regexDLPFilter{
			name:        "openai_or_sk_key",
			pattern:     regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}\b`),
			replacement: "[REDACTED_API_KEY]",
		},
		regexDLPFilter{
			name:        "aws_access_key",
			pattern:     regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
			replacement: "[REDACTED_AWS_KEY]",
		},
		regexDLPFilter{
			name:        "bearer_token",
			pattern:     regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._\-]{16,}`),
			replacement: "Bearer [REDACTED_TOKEN]",
		},
		regexDLPFilter{
			name:        "swarm_agent_token",
			pattern:     regexp.MustCompile(`\bswmag_[0-9a-f]{24,}\b`),
			replacement: "[REDACTED_AGENT_TOKEN]",
		},
		regexDLPFilter{
			name:        "private_key_block",
			pattern:     regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`),
			replacement: "[REDACTED_PRIVATE_KEY]",
		},
	}
}

// DLPPipeline chains pre- and post-filters to scrub sensitive data from tool inputs/outputs.
type DLPPipeline struct {
	pre  []DLPFilter
	post []DLPFilter
}

// NewDLPPipeline constructs a DLPPipeline with default secret-redaction post-filters.
func NewDLPPipeline(pre, post []DLPFilter) *DLPPipeline {
	if post == nil {
		post = DefaultDLPFilters()
	}
	return &DLPPipeline{pre: pre, post: post}
}

// ApplyPre executes all configured pre-filters sequentially.
func (p *DLPPipeline) ApplyPre(input string) DLPResult {
	return runDLPFilters(p.pre, input)
}

// ApplyPost executes all configured post-filters sequentially.
func (p *DLPPipeline) ApplyPost(input string) DLPResult {
	return runDLPFilters(p.post, input)
}

func runDLPFilters(filters []DLPFilter, input string) DLPResult {
	res := DLPResult{Output: input}
	if strings.TrimSpace(input) == "" || len(filters) == 0 {
		return res
	}
	for _, f := range filters {
		if f == nil {
			continue
		}
		out, n := f.Apply(res.Output)
		if n > 0 {
			res.Output = out
			res.Redacts += n
			res.Rules = append(res.Rules, f.Name())
		}
	}
	return res
}
