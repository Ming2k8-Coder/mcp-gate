package memory

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// BlackboardEntry holds a single key-value fact shared across swarm agents with optional TTL.
type BlackboardEntry struct {
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	Author    string    `json:"author,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
	ExpiresAt time.Time `json:"expiresAt,omitempty"`
}

// DecisionEntry records an architectural or coordination decision in the append-only log.
type DecisionEntry struct {
	ID        string    `json:"id"`
	Topic     string    `json:"topic"`
	Decision  string    `json:"decision"`
	Reason    string    `json:"reason,omitempty"`
	Author    string    `json:"author,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

type blackboardFile struct {
	Entries   map[string]BlackboardEntry `json:"entries"`
	Decisions []DecisionEntry            `json:"decisions"`
}

// Blackboard is a pure-Go, thread-safe, JSON-persisted swarm shared state store
// and decision log supporting per-key TTL expiry.
type Blackboard struct {
	mu        sync.Mutex
	storePath string
	entries   map[string]BlackboardEntry
	decisions []DecisionEntry
	loaded    bool
}

// NewBlackboard constructs a Blackboard persisted at storePath (in-memory if empty).
func NewBlackboard(storePath string) *Blackboard {
	return &Blackboard{
		storePath: strings.TrimSpace(storePath),
		entries:   make(map[string]BlackboardEntry),
	}
}

func (b *Blackboard) loadLocked() error {
	if b.loaded {
		return nil
	}
	b.loaded = true
	if b.storePath == "" {
		return nil
	}
	raw, err := os.ReadFile(b.storePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var data blackboardFile
	if err := json.Unmarshal(raw, &data); err != nil {
		return fmt.Errorf("parse blackboard: %w", err)
	}
	if data.Entries != nil {
		b.entries = data.Entries
	}
	b.decisions = data.Decisions
	return nil
}

func (b *Blackboard) saveLocked() error {
	if b.storePath == "" {
		return nil
	}
	payload := blackboardFile{
		Entries:   b.entries,
		Decisions: b.decisions,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(b.storePath), 0o700); err != nil {
		return err
	}
	tmp := b.storePath + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, b.storePath)
}

func (b *Blackboard) pruneExpiredLocked(now time.Time) bool {
	changed := false
	for k, e := range b.entries {
		if !e.ExpiresAt.IsZero() && !e.ExpiresAt.After(now) {
			delete(b.entries, k)
			changed = true
		}
	}
	return changed
}

// Set stores key=value with an optional TTL (0 means no expiry).
func (b *Blackboard) Set(key, value, author string, ttl time.Duration, now time.Time) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("blackboard key is required")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.loadLocked(); err != nil {
		return err
	}
	b.pruneExpiredLocked(now)
	entry := BlackboardEntry{
		Key:       key,
		Value:     value,
		Author:    strings.TrimSpace(author),
		UpdatedAt: now.UTC(),
	}
	if ttl > 0 {
		entry.ExpiresAt = now.UTC().Add(ttl)
	}
	b.entries[key] = entry
	return b.saveLocked()
}

// Get retrieves key if present and not expired as of now.
func (b *Blackboard) Get(key string, now time.Time) (BlackboardEntry, bool, error) {
	key = strings.TrimSpace(key)
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.loadLocked(); err != nil {
		return BlackboardEntry{}, false, err
	}
	if b.pruneExpiredLocked(now) {
		_ = b.saveLocked()
	}
	e, ok := b.entries[key]
	return e, ok, nil
}

// List returns all non-expired entries sorted by key.
func (b *Blackboard) List(now time.Time) ([]BlackboardEntry, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.loadLocked(); err != nil {
		return nil, err
	}
	if b.pruneExpiredLocked(now) {
		_ = b.saveLocked()
	}
	out := make([]BlackboardEntry, 0, len(b.entries))
	for _, e := range b.entries {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// RecordDecision appends a coordination decision to the durable decision log.
func (b *Blackboard) RecordDecision(topic, decision, reason, author string, now time.Time) (DecisionEntry, error) {
	topic = strings.TrimSpace(topic)
	decision = strings.TrimSpace(decision)
	if topic == "" || decision == "" {
		return DecisionEntry{}, errors.New("topic and decision are required")
	}
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return DecisionEntry{}, err
	}
	entry := DecisionEntry{
		ID:        "dec_" + hex.EncodeToString(buf[:]),
		Topic:     topic,
		Decision:  decision,
		Reason:    strings.TrimSpace(reason),
		Author:    strings.TrimSpace(author),
		CreatedAt: now.UTC(),
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.loadLocked(); err != nil {
		return DecisionEntry{}, err
	}
	b.decisions = append(b.decisions, entry)
	if err := b.saveLocked(); err != nil {
		return DecisionEntry{}, err
	}
	return entry, nil
}

// ListDecisions returns a copy of all recorded decisions in chronological order.
func (b *Blackboard) ListDecisions() ([]DecisionEntry, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.loadLocked(); err != nil {
		return nil, err
	}
	out := make([]DecisionEntry, len(b.decisions))
	copy(out, b.decisions)
	return out, nil
}
