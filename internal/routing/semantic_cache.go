package routing

import (
	"strings"
	"sync"
	"time"
	"unicode"
)

// DefaultSemanticThreshold is the default Jaccard token similarity required for a cache hit.
const DefaultSemanticThreshold = 0.75

// CacheStats reports hit/miss counters and active entry count.
type CacheStats struct {
	Hits    int `json:"hits"`
	Misses  int `json:"misses"`
	Entries int `json:"entries"`
}

type semanticEntry struct {
	prompt    string
	tokens    map[string]struct{}
	response  string
	expiresAt time.Time
}

// SemanticCache caches prompt responses using zero-dependency token Jaccard similarity
// for repeated read/triage chores.
type SemanticCache struct {
	mu        sync.Mutex
	threshold float64
	ttl       time.Duration
	entries   []semanticEntry
	hits      int
	misses    int
}

// NewSemanticCache creates a SemanticCache with the given similarity threshold (0..1) and TTL.
func NewSemanticCache(threshold float64, ttl time.Duration) *SemanticCache {
	if threshold <= 0 || threshold > 1 {
		threshold = DefaultSemanticThreshold
	}
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	return &SemanticCache{
		threshold: threshold,
		ttl:       ttl,
	}
}

func tokenize(s string) map[string]struct{} {
	fields := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	set := make(map[string]struct{}, len(fields))
	for _, f := range fields {
		if f != "" {
			set[f] = struct{}{}
		}
	}
	return set
}

func jaccardSimilarity(a, b map[string]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if _, ok := b[k]; ok {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func (c *SemanticCache) pruneLocked(now time.Time) {
	kept := c.entries[:0]
	for _, e := range c.entries {
		if e.expiresAt.After(now) {
			kept = append(kept, e)
		}
	}
	c.entries = kept
}

// Put stores a prompt-response pair expiring after the cache TTL.
func (c *SemanticCache) Put(prompt, response string, now time.Time) {
	toks := tokenize(prompt)
	if len(toks) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked(now)
	c.entries = append(c.entries, semanticEntry{
		prompt:    prompt,
		tokens:    toks,
		response:  response,
		expiresAt: now.Add(c.ttl),
	})
}

// Get returns the best matching cached response if similarity >= threshold and unexpired.
func (c *SemanticCache) Get(prompt string, now time.Time) (string, float64, bool) {
	toks := tokenize(prompt)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked(now)
	bestSim := 0.0
	bestResp := ""
	for _, e := range c.entries {
		sim := jaccardSimilarity(toks, e.tokens)
		if sim > bestSim {
			bestSim = sim
			bestResp = e.response
		}
	}
	if bestSim >= c.threshold {
		c.hits++
		return bestResp, bestSim, true
	}
	c.misses++
	return "", bestSim, false
}

// Stats returns current hit/miss counters and active entry count.
func (c *SemanticCache) Stats(now time.Time) CacheStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked(now)
	return CacheStats{
		Hits:    c.hits,
		Misses:  c.misses,
		Entries: len(c.entries),
	}
}
