package security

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

// DefaultApprovalTTL is the default lifetime for a pending human approval request.
const DefaultApprovalTTL = 15 * time.Minute

const (
	ApprovalPending  = "pending"
	ApprovalApproved = "approved"
	ApprovalDenied   = "denied"
	ApprovalExpired  = "expired"
)

var (
	ErrApprovalNotFound = errors.New("approval request not found")
	ErrApprovalExpired  = errors.New("approval request expired")
	ErrApprovalDecided  = errors.New("approval request already decided")
)

// ApprovalRequest represents one durable human approval gate entry.
type ApprovalRequest struct {
	ID         string    `json:"id"`
	Action     string    `json:"action"`
	Agent      string    `json:"agent,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	Status     string    `json:"status"`
	DecisionBy string    `json:"decisionBy,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	ExpiresAt  time.Time `json:"expiresAt"`
	DecidedAt  time.Time `json:"decidedAt,omitempty"`
}

// ApprovalGate manages a persistent queue of human approval requests with TTL expiry.
type ApprovalGate struct {
	mu        sync.Mutex
	storePath string
	ttl       time.Duration
	items     map[string]ApprovalRequest
	loaded    bool
}

// NewApprovalGate creates an ApprovalGate backed by storePath (optional; in-memory if empty).
func NewApprovalGate(storePath string, ttl time.Duration) *ApprovalGate {
	if ttl <= 0 {
		ttl = DefaultApprovalTTL
	}
	return &ApprovalGate{
		storePath: strings.TrimSpace(storePath),
		ttl:       ttl,
		items:     make(map[string]ApprovalRequest),
	}
}

func (g *ApprovalGate) loadLocked() error {
	if g.loaded {
		return nil
	}
	g.loaded = true
	if g.storePath == "" {
		return nil
	}
	raw, err := os.ReadFile(g.storePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var list []ApprovalRequest
	if err := json.Unmarshal(raw, &list); err != nil {
		return fmt.Errorf("parse approval queue: %w", err)
	}
	for _, req := range list {
		if req.ID != "" {
			g.items[req.ID] = req
		}
	}
	return nil
}

func (g *ApprovalGate) saveLocked() error {
	if g.storePath == "" {
		return nil
	}
	list := make([]ApprovalRequest, 0, len(g.items))
	for _, req := range g.items {
		list = append(list, req)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.Before(list[j].CreatedAt) })
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(g.storePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := g.storePath + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, g.storePath)
}

func (g *ApprovalGate) expireLocked(now time.Time) bool {
	changed := false
	for id, req := range g.items {
		if req.Status == ApprovalPending && !req.ExpiresAt.After(now) {
			req.Status = ApprovalExpired
			g.items[id] = req
			changed = true
		}
	}
	return changed
}

// Request enqueues a new pending approval request with the configured TTL.
func (g *ApprovalGate) Request(action, agent, reason string, now time.Time) (ApprovalRequest, error) {
	action = strings.TrimSpace(action)
	if action == "" {
		return ApprovalRequest{}, errors.New("approval action is required")
	}
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return ApprovalRequest{}, err
	}
	req := ApprovalRequest{
		ID:        "apr_" + hex.EncodeToString(buf[:]),
		Action:    action,
		Agent:     strings.TrimSpace(agent),
		Reason:    strings.TrimSpace(reason),
		Status:    ApprovalPending,
		CreatedAt: now.UTC(),
		ExpiresAt: now.UTC().Add(g.ttl),
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.loadLocked(); err != nil {
		return ApprovalRequest{}, err
	}
	g.expireLocked(now)
	g.items[req.ID] = req
	if err := g.saveLocked(); err != nil {
		return ApprovalRequest{}, err
	}
	return req, nil
}

// Decide records a human approve/deny decision on a pending, non-expired request.
func (g *ApprovalGate) Decide(id string, approve bool, decidedBy string, now time.Time) (ApprovalRequest, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.loadLocked(); err != nil {
		return ApprovalRequest{}, err
	}
	req, ok := g.items[strings.TrimSpace(id)]
	if !ok {
		return ApprovalRequest{}, ErrApprovalNotFound
	}
	if req.Status == ApprovalPending && !req.ExpiresAt.After(now) {
		req.Status = ApprovalExpired
		g.items[req.ID] = req
		_ = g.saveLocked()
		return req, ErrApprovalExpired
	}
	if req.Status != ApprovalPending {
		return req, ErrApprovalDecided
	}
	if approve {
		req.Status = ApprovalApproved
	} else {
		req.Status = ApprovalDenied
	}
	req.DecisionBy = strings.TrimSpace(decidedBy)
	req.DecidedAt = now.UTC()
	g.items[req.ID] = req
	if err := g.saveLocked(); err != nil {
		return ApprovalRequest{}, err
	}
	return req, nil
}

// List returns all approval requests, lazily expiring any past TTL.
func (g *ApprovalGate) List(now time.Time) ([]ApprovalRequest, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.loadLocked(); err != nil {
		return nil, err
	}
	if g.expireLocked(now) {
		_ = g.saveLocked()
	}
	out := make([]ApprovalRequest, 0, len(g.items))
	for _, req := range g.items {
		out = append(out, req)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}
