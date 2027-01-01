package security

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// AuditChainEntry is a single tamper-evident hash-chained JSONL audit record.
type AuditChainEntry struct {
	Seq       int       `json:"seq"`
	Timestamp time.Time `json:"ts"`
	Actor     string    `json:"actor"`
	Action    string    `json:"action"`
	Target    string    `json:"target,omitempty"`
	Outcome   string    `json:"outcome"`
	PrevHash  string    `json:"prevHash"`
	Hash      string    `json:"hash"`
}

func computeEntryHash(e AuditChainEntry) string {
	h := sha256.New()
	fmt.Fprintf(h, "%d|%s|%s|%s|%s|%s|%s",
		e.Seq,
		e.Timestamp.UTC().Format(time.RFC3339Nano),
		e.Actor,
		e.Action,
		e.Target,
		e.Outcome,
		e.PrevHash,
	)
	return hex.EncodeToString(h.Sum(nil))
}

// AuditChain appends and verifies tamper-evident hash-chained JSONL audit entries.
type AuditChain struct {
	mu       sync.Mutex
	path     string
	seq      int
	lastHash string
	loaded   bool
}

// NewAuditChain creates an AuditChain backed by path.
func NewAuditChain(path string) *AuditChain {
	return &AuditChain{path: strings.TrimSpace(path)}
}

func (c *AuditChain) loadTailLocked() error {
	if c.loaded {
		return nil
	}
	c.loaded = true
	if c.path == "" {
		return nil
	}
	f, err := os.Open(c.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e AuditChainEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			return fmt.Errorf("corrupt audit log line: %w", err)
		}
		c.seq = e.Seq
		c.lastHash = e.Hash
	}
	return sc.Err()
}

// Append writes a new chained audit record linked to the previous entry's SHA-256 hash.
func (c *AuditChain) Append(actor, action, target, outcome string, now time.Time) (AuditChainEntry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.loadTailLocked(); err != nil {
		return AuditChainEntry{}, err
	}
	e := AuditChainEntry{
		Seq:       c.seq + 1,
		Timestamp: now.UTC(),
		Actor:     strings.TrimSpace(actor),
		Action:    strings.TrimSpace(action),
		Target:    strings.TrimSpace(target),
		Outcome:   strings.TrimSpace(outcome),
		PrevHash:  c.lastHash,
	}
	e.Hash = computeEntryHash(e)
	if c.path != "" {
		if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
			return AuditChainEntry{}, err
		}
		line, err := json.Marshal(e)
		if err != nil {
			return AuditChainEntry{}, err
		}
		f, err := os.OpenFile(c.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return AuditChainEntry{}, err
		}
		_, wErr := fmt.Fprintf(f, "%s\n", line)
		cErr := f.Close()
		if wErr != nil {
			return AuditChainEntry{}, wErr
		}
		if cErr != nil {
			return AuditChainEntry{}, cErr
		}
	}
	c.seq = e.Seq
	c.lastHash = e.Hash
	return e, nil
}

// VerifyAuditChainFile verifies sequence continuity and SHA-256 hash chaining
// across all records in path.
func VerifyAuditChainFile(path string) ([]AuditChainEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var entries []AuditChainEntry
	prevHash := ""
	expectedSeq := 1
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e AuditChainEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			return nil, fmt.Errorf("seq %d: invalid JSON: %w", expectedSeq, err)
		}
		if e.Seq != expectedSeq {
			return nil, fmt.Errorf("sequence mismatch: got %d, want %d", e.Seq, expectedSeq)
		}
		if e.PrevHash != prevHash {
			return nil, fmt.Errorf("seq %d: prevHash mismatch (tampered chain)", e.Seq)
		}
		want := computeEntryHash(e)
		if e.Hash != want {
			return nil, fmt.Errorf("seq %d: hash mismatch (tampered entry)", e.Seq)
		}
		prevHash = e.Hash
		expectedSeq++
		entries = append(entries, e)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return entries, nil
}
