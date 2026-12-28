package security

import (
	"fmt"
	"strings"
	"sync"
)

// EndpointPolicy describes a public MCP link/endpoint that can multiplex
// multiple private virtual agents behind it (NAT-style public:private mapping).
type EndpointPolicy struct {
	ID           string   `json:"id"`
	ReadOnly     bool     `json:"readOnly,omitempty"`
	AllowShell   bool     `json:"allowShell,omitempty"`
	MaxAgents    int      `json:"maxAgents,omitempty"` // 0 = unlimited
	AllowedRoles []string `json:"allowedRoles,omitempty"`
}

// ResolveAgentAddr formats a canonical "endpoint:agent" identity string.
func ResolveAgentAddr(endpointID, privateAgent string) string {
	ep := strings.TrimSpace(endpointID)
	ag := strings.TrimSpace(privateAgent)
	switch {
	case ep != "" && ag != "":
		return ep + ":" + ag
	case ag != "":
		return ag
	case ep != "":
		return ep
	default:
		return "agent"
	}
}

// SplitAgentAddr parses a canonical "endpoint:agent" address.
func SplitAgentAddr(addr string) (endpoint, agent string) {
	s := strings.TrimSpace(addr)
	if idx := strings.IndexByte(s, ':'); idx >= 0 {
		return s[:idx], s[idx+1:]
	}
	return "", s
}

// EndpointNAT tracks active private agents sharing each public MCP endpoint.
type EndpointNAT struct {
	mu        sync.RWMutex
	policies  map[string]EndpointPolicy
	activeMap map[string]map[string]struct{} // endpointID -> set of privateAgentIDs
}

func NewEndpointNAT() *EndpointNAT {
	return &EndpointNAT{
		policies:  make(map[string]EndpointPolicy),
		activeMap: make(map[string]map[string]struct{}),
	}
}

// SetPolicy registers or updates a public endpoint policy.
func (n *EndpointNAT) SetPolicy(p EndpointPolicy) error {
	id := strings.TrimSpace(p.ID)
	if id == "" {
		return fmt.Errorf("endpoint id is required")
	}
	p.ID = id
	n.mu.Lock()
	defer n.mu.Unlock()
	n.policies[id] = p
	return nil
}

// Admit registers privateAgent behind endpointID if allowed by policy and MaxAgents.
// Returns the canonical "endpoint:agent" address.
func (n *EndpointNAT) Admit(endpointID, privateAgent string) (string, error) {
	ep := strings.TrimSpace(endpointID)
	ag := strings.TrimSpace(privateAgent)
	if ep == "" {
		return ResolveAgentAddr("", ag), nil
	}
	if ag == "" {
		ag = "default"
	}

	n.mu.Lock()
	defer n.mu.Unlock()

	p, hasPolicy := n.policies[ep]
	agents := n.activeMap[ep]
	if agents == nil {
		agents = make(map[string]struct{})
		n.activeMap[ep] = agents
	}
	if _, already := agents[ag]; !already && hasPolicy && p.MaxAgents > 0 && len(agents) >= p.MaxAgents {
		return "", fmt.Errorf("endpoint %q reached max_agents limit (%d)", ep, p.MaxAgents)
	}
	agents[ag] = struct{}{}
	return ResolveAgentAddr(ep, ag), nil
}

// Release removes a private agent slot from an endpoint.
func (n *EndpointNAT) Release(endpointID, privateAgent string) {
	ep := strings.TrimSpace(endpointID)
	ag := strings.TrimSpace(privateAgent)
	n.mu.Lock()
	defer n.mu.Unlock()
	if agents := n.activeMap[ep]; agents != nil {
		delete(agents, ag)
		if len(agents) == 0 {
			delete(n.activeMap, ep)
		}
	}
}

// ActiveCount returns the number of active private agents behind endpointID.
func (n *EndpointNAT) ActiveCount(endpointID string) int {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return len(n.activeMap[strings.TrimSpace(endpointID)])
}
