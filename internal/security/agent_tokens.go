package security

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

// AgentIdentity identifies an authenticated agent caller for scoped policy & audit attribution.
type AgentIdentity struct {
	ID             string   `json:"id"`
	Role           string   `json:"role,omitempty"`
	ReadOnly       bool     `json:"readOnly,omitempty"`
	AllowShell     bool     `json:"allowShell,omitempty"`
	AllowedBundles []string `json:"allowedBundles,omitempty"`
}

// AgentTokenEntry stores a hashed per-agent token. Plaintext tokens are never persisted.
type AgentTokenEntry struct {
	ID             string   `json:"id"`
	Role           string   `json:"role,omitempty"`
	TokenHash      string   `json:"tokenHash"`
	ReadOnly       bool     `json:"readOnly,omitempty"`
	AllowShell     bool     `json:"allowShell,omitempty"`
	AllowedBundles []string `json:"allowedBundles,omitempty"`
	CreatedAt      string   `json:"createdAt"`
}

type agentCtxKey struct{}

// WithAgentIdentity attaches an authenticated AgentIdentity to ctx.
func WithAgentIdentity(ctx context.Context, id AgentIdentity) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, agentCtxKey{}, id)
}

// AgentIdentityFromContext retrieves the AgentIdentity attached to ctx, if any.
func AgentIdentityFromContext(ctx context.Context) (AgentIdentity, bool) {
	if ctx == nil {
		return AgentIdentity{}, false
	}
	id, ok := ctx.Value(agentCtxKey{}).(AgentIdentity)
	if !ok || strings.TrimSpace(id.ID) == "" {
		return AgentIdentity{}, false
	}
	return id, true
}

// NewAgentToken generates a random per-agent bearer token and returns (rawToken, entry).
func NewAgentToken(id, role string, readOnly, allowShell bool) (string, AgentTokenEntry, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", AgentTokenEntry{}, errors.New("agent id is required")
	}
	var buf [24]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", AgentTokenEntry{}, err
	}
	raw := "swmag_" + hex.EncodeToString(buf[:])
	entry := AgentTokenEntry{
		ID:         id,
		Role:       strings.TrimSpace(role),
		TokenHash:  SHA256Hex(raw),
		ReadOnly:   readOnly,
		AllowShell: allowShell,
		CreatedAt:  time.Now().UTC().Format(time.RFC3339),
	}
	return raw, entry, nil
}

// VerifyAgentToken checks candidate against entries using constant-time SHA-256 comparison.
func VerifyAgentToken(entries []AgentTokenEntry, candidate string) (AgentIdentity, bool) {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" || len(entries) == 0 {
		return AgentIdentity{}, false
	}
	candHash := SHA256Hex(candidate)
	matched := false
	var out AgentIdentity
	for _, e := range entries {
		if e.TokenHash != "" && SafeEqual(candHash, e.TokenHash) {
			matched = true
			out = AgentIdentity{
				ID:             e.ID,
				Role:           e.Role,
				ReadOnly:       e.ReadOnly,
				AllowShell:     e.AllowShell,
				AllowedBundles: append([]string(nil), e.AllowedBundles...),
			}
		}
	}
	return out, matched
}
