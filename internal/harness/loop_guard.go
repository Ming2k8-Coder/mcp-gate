package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
)

// DefaultMaxRepeatedFailures is the threshold before LoopGuard trips on identical failing calls.
const DefaultMaxRepeatedFailures = 3

// ErrLoopDetected is returned when the same failing tool call repeats past the threshold.
var ErrLoopDetected = errors.New("repeated failing tool call loop detected")

// LoopGuard tracks consecutive identical failing tool calls deterministically
// using a SHA-256 signature of tool name, arguments, and error text.
type LoopGuard struct {
	mu      sync.Mutex
	maxFail int
	counts  map[string]int
}

// NewLoopGuard creates a LoopGuard tripping after maxRepeatedFailures identical failures.
func NewLoopGuard(maxRepeatedFailures int) *LoopGuard {
	if maxRepeatedFailures <= 0 {
		maxRepeatedFailures = DefaultMaxRepeatedFailures
	}
	return &LoopGuard{
		maxFail: maxRepeatedFailures,
		counts:  make(map[string]int),
	}
}

// Signature returns a short deterministic SHA-256 hash identifying a call+error pattern.
func CallFailureSignature(toolName string, args []byte, errMsg string) string {
	h := sha256.New()
	h.Write([]byte(strings.ToLower(strings.TrimSpace(toolName))))
	h.Write([]byte{0})
	h.Write(args)
	h.Write([]byte{0})
	h.Write([]byte(strings.TrimSpace(errMsg)))
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// Record records a tool call outcome. A nil error clears the tool's failure streak.
// Returns (tripped, count, signature).
func (g *LoopGuard) Record(toolName string, args []byte, err error) (bool, int, string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err == nil {
		sig := CallFailureSignature(toolName, args, "")
		delete(g.counts, sig)
		// Clear matching tool streaks on success.
		prefix := strings.ToLower(strings.TrimSpace(toolName)) + ":"
		for k := range g.counts {
			if strings.HasPrefix(k, prefix) {
				delete(g.counts, k)
			}
		}
		return false, 0, ""
	}
	sig := CallFailureSignature(toolName, args, err.Error())
	key := strings.ToLower(strings.TrimSpace(toolName)) + ":" + sig
	g.counts[key]++
	count := g.counts[key]
	return count >= g.maxFail, count, sig
}

// Reset clears all tracked failure counts.
func (g *LoopGuard) Reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.counts = make(map[string]int)
}
