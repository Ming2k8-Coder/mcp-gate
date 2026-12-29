package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// GeminiChatSlot maps a logical agent id (e.g. "fe-1") to a pinned Gemini Web conversation.
type GeminiChatSlot struct {
	AgentID    string `json:"agentId"`
	EndpointID string `json:"endpointId"`
	ConvID     string `json:"convId"`
	Role       string `json:"role,omitempty"`
	Pinned     bool   `json:"pinned"`
	ResponseID string `json:"responseId,omitempty"`
	ChoiceID   string `json:"choiceId,omitempty"`
	UpdatedAt  string `json:"updatedAt"`
}

// GeminiChatRegistry manages persisted agentId -> GeminiChatSlot mappings outside git.
type GeminiChatRegistry struct {
	mu   sync.Mutex
	path string
}

// DefaultGeminiChatsPath returns ~/.config/swarm-gate/gemini_chats.json.
func DefaultGeminiChatsPath() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "swarm-gate", "gemini_chats.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "swarm-gate", "gemini_chats.json"), nil
}

// NewGeminiChatRegistry creates a registry backed by path.
func NewGeminiChatRegistry(path string) *GeminiChatRegistry {
	return &GeminiChatRegistry{path: path}
}

func (r *GeminiChatRegistry) loadLocked() (map[string]GeminiChatSlot, error) {
	out := make(map[string]GeminiChatSlot)
	data, err := os.ReadFile(r.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return out, nil
		}
		return nil, err
	}
	if strings.TrimSpace(string(data)) == "" {
		return out, nil
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("parse gemini chat registry: %w", err)
	}
	return out, nil
}

func (r *GeminiChatRegistry) saveLocked(slots map[string]GeminiChatSlot) error {
	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(slots, "", "  ")
	if err != nil {
		return err
	}
	tmp := r.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, r.path)
}

// Upsert registers or replaces a slot for slot.AgentID.
func (r *GeminiChatRegistry) Upsert(slot GeminiChatSlot) (GeminiChatSlot, error) {
	slot.AgentID = strings.TrimSpace(slot.AgentID)
	if slot.AgentID == "" {
		return GeminiChatSlot{}, errors.New("agentId is required")
	}
	if strings.TrimSpace(slot.EndpointID) == "" {
		slot.EndpointID = "gem-1"
	}
	slot.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	r.mu.Lock()
	defer r.mu.Unlock()
	slots, err := r.loadLocked()
	if err != nil {
		return GeminiChatSlot{}, err
	}
	slots[slot.AgentID] = slot
	if err := r.saveLocked(slots); err != nil {
		return GeminiChatSlot{}, err
	}
	return slot, nil
}

// Get retrieves the slot for agentID.
func (r *GeminiChatRegistry) Get(agentID string) (GeminiChatSlot, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	slots, err := r.loadLocked()
	if err != nil {
		return GeminiChatSlot{}, false, err
	}
	s, ok := slots[strings.TrimSpace(agentID)]
	return s, ok, nil
}

// List returns all registered slots.
func (r *GeminiChatRegistry) List() (map[string]GeminiChatSlot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.loadLocked()
}

// UpdateTurn updates the multi-turn metadata (convId/responseId/choiceId) for agentID.
func (r *GeminiChatRegistry) UpdateTurn(agentID, convID, responseID, choiceID string) error {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return errors.New("agentId is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	slots, err := r.loadLocked()
	if err != nil {
		return err
	}
	s, ok := slots[agentID]
	if !ok {
		return fmt.Errorf("agent %q not registered", agentID)
	}
	if convID != "" {
		s.ConvID = convID
	}
	if responseID != "" {
		s.ResponseID = responseID
	}
	if choiceID != "" {
		s.ChoiceID = choiceID
	}
	s.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	slots[agentID] = s
	return r.saveLocked(slots)
}
