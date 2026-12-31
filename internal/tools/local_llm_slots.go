package tools

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// DefaultSlotLeaseTTL is the default lease duration before a llama.cpp slot is
// considered stuck and eligible for force-erase.
const DefaultSlotLeaseTTL = 2 * time.Minute

// SlotLease tracks an active generation lease on a local llama.cpp slot.
type SlotLease struct {
	SlotID    int       `json:"slotId"`
	Owner     string    `json:"owner"`
	LeasedAt  time.Time `json:"leasedAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// SlotLeaseManager tracks per-slot leases and triggers POST /slots/{id}?action=erase
// when a local llama.cpp slot generation becomes stuck.
type SlotLeaseManager struct {
	mu      sync.Mutex
	baseURL string
	client  *http.Client
	ttl     time.Duration
	leases  map[int]SlotLease
}

// NewSlotLeaseManager creates a lease manager targeting baseURL (e.g. http://127.0.0.1:8080).
func NewSlotLeaseManager(baseURL string, ttl time.Duration, client *http.Client) *SlotLeaseManager {
	if ttl <= 0 {
		ttl = DefaultSlotLeaseTTL
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &SlotLeaseManager{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		client:  client,
		ttl:     ttl,
		leases:  make(map[int]SlotLease),
	}
}

// Acquire grants owner a lease on slotID if unleased or already expired.
func (m *SlotLeaseManager) Acquire(slotID int, owner string, now time.Time) (SlotLease, error) {
	if slotID < 0 {
		return SlotLease{}, fmt.Errorf("invalid slot id %d", slotID)
	}
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return SlotLease{}, fmt.Errorf("lease owner is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.leases[slotID]; ok && cur.ExpiresAt.After(now) && cur.Owner != owner {
		return SlotLease{}, fmt.Errorf("slot %d is leased by %q until %s", slotID, cur.Owner, cur.ExpiresAt.Format(time.RFC3339))
	}
	lease := SlotLease{
		SlotID:    slotID,
		Owner:     owner,
		LeasedAt:  now,
		ExpiresAt: now.Add(m.ttl),
	}
	m.leases[slotID] = lease
	return lease, nil
}

// Release releases slotID if currently held by owner.
func (m *SlotLeaseManager) Release(slotID int, owner string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.leases[slotID]; ok && (owner == "" || cur.Owner == owner) {
		delete(m.leases, slotID)
	}
}

// ExpiredLeases returns all leases whose ExpiresAt is at or before now.
func (m *SlotLeaseManager) ExpiredLeases(now time.Time) []SlotLease {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []SlotLease
	for _, lease := range m.leases {
		if !lease.ExpiresAt.After(now) {
			out = append(out, lease)
		}
	}
	return out
}

// ForceEraseSlot calls POST {baseURL}/slots/{slotID}?action=erase and removes the local lease.
func (m *SlotLeaseManager) ForceEraseSlot(ctx context.Context, slotID int) error {
	if slotID < 0 {
		return fmt.Errorf("invalid slot id %d", slotID)
	}
	if m.baseURL == "" {
		return fmt.Errorf("local-llm baseURL is not configured")
	}
	url := fmt.Sprintf("%s/slots/%d?action=erase", m.baseURL, slotID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, http.NoBody)
	if err != nil {
		return fmt.Errorf("build erase request: %w", err)
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return fmt.Errorf("erase slot %d: %w", slotID, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("erase slot %d returned HTTP %d", slotID, resp.StatusCode)
	}
	m.mu.Lock()
	delete(m.leases, slotID)
	m.mu.Unlock()
	return nil
}

// ReapStuckSlots force-erases every slot whose lease has expired as of now.
func (m *SlotLeaseManager) ReapStuckSlots(ctx context.Context, now time.Time) ([]int, []error) {
	expired := m.ExpiredLeases(now)
	var erased []int
	var errs []error
	for _, lease := range expired {
		if err := m.ForceEraseSlot(ctx, lease.SlotID); err != nil {
			errs = append(errs, err)
			continue
		}
		erased = append(erased, lease.SlotID)
	}
	return erased, errs
}
