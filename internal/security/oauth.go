package security

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"mcp-gate/internal/config"
)

type OAuthClient struct {
	ClientID     string   `json:"clientId"`
	SecretHash   string   `json:"secretHash,omitempty"`
	RedirectURIs []string `json:"redirectUris"`
	AuthMethod   string   `json:"authMethod"`
	ClientName   string   `json:"clientName,omitempty"`
	CreatedAt    int64    `json:"createdAt"`
}

type OAuthTokenRecord struct {
	Type      string `json:"type"` // "access" or "refresh"
	ClientID  string `json:"clientId"`
	Exp       int64  `json:"exp"` // unix ms; 0 = no expiry
	CreatedAt int64  `json:"createdAt"`
}

type OAuthAuthRequest struct {
	ID            string
	ClientID      string
	ClientName    string
	RedirectURI   string
	State         string
	CodeChallenge string
	Method        string
	Scope         string
	Issuer        string
	ExpiresAt     int64
}

type oauthCode struct {
	ClientID    string
	RedirectURI string
	Challenge   string
	Method      string
	ExpiresAt   int64
}

type oauthDisk struct {
	Clients map[string]OAuthClient      `json:"clients"`
	Tokens  map[string]OAuthTokenRecord `json:"tokens"`
}

type OAuthStore struct {
	mu           sync.Mutex
	file         string
	clients      map[string]OAuthClient
	tokens       map[string]OAuthTokenRecord
	codes        map[string]oauthCode
	pendingReqs  map[string]OAuthAuthRequest
	registerHits []int64
}

type OAuthClientSummary struct {
	ClientID   string `json:"clientId"`
	ClientName string `json:"clientName,omitempty"`
	AuthMethod string `json:"authMethod"`
	CreatedAt  int64  `json:"createdAt"`
	Tokens     int    `json:"tokens"`
}

func NewOAuthStore(file string) *OAuthStore {
	s := &OAuthStore{
		file:        file,
		clients:     make(map[string]OAuthClient),
		tokens:      make(map[string]OAuthTokenRecord),
		codes:       make(map[string]oauthCode),
		pendingReqs: make(map[string]OAuthAuthRequest),
	}
	s.load()
	return s
}

func (s *OAuthStore) load() {
	raw, err := os.ReadFile(s.file)
	if err != nil {
		return
	}
	var d oauthDisk
	if err := json.Unmarshal(raw, &d); err != nil {
		return
	}
	if d.Clients != nil {
		s.clients = d.Clients
	}
	if d.Tokens != nil {
		s.tokens = d.Tokens
	}
}

func (s *OAuthStore) saveLocked() {
	if s.file == "" {
		return
	}
	data, err := json.MarshalIndent(oauthDisk{
		Clients: s.clients,
		Tokens:  s.tokens,
	}, "", "  ")
	if err != nil {
		return
	}
	_ = config.WriteFileAtomic(s.file, append(data, '\n'), 0o600)
}

func ValidRedirectURI(u string) bool {
	parsed, err := url.Parse(strings.TrimSpace(u))
	if err != nil || parsed.Host == "" {
		return false
	}
	if parsed.Scheme == "https" {
		return true
	}
	if parsed.Scheme == "http" {
		h := parsed.Hostname()
		return h == "127.0.0.1" || h == "localhost" || h == "::1"
	}
	return false
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *OAuthStore) RegisterClient(clientName string, rawURIs []string, authMethod string) (OAuthClient, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UnixMilli()
	// Rate limit: max 20 client registrations per minute.
	cutoff := now - 60_000
	kept := s.registerHits[:0]
	for _, ts := range s.registerHits {
		if ts >= cutoff {
			kept = append(kept, ts)
		}
	}
	s.registerHits = kept
	if len(s.registerHits) >= 20 {
		return OAuthClient{}, "", errors.New("rate_limited")
	}
	s.registerHits = append(s.registerHits, now)

	uris := make([]string, 0, len(rawURIs))
	for _, u := range rawURIs {
		if ValidRedirectURI(u) {
			uris = append(uris, u)
		}
	}
	if len(rawURIs) > 0 && len(uris) == 0 {
		return OAuthClient{}, "", errors.New("invalid_redirect_uri")
	}
	if authMethod != "none" && authMethod != "client_secret_post" && authMethod != "client_secret_basic" {
		authMethod = "client_secret_post"
	}
	idRand, err := randomHex(16)
	if err != nil {
		return OAuthClient{}, "", err
	}
	clientID := "mcp_" + idRand
	var secret, secretHash string
	if authMethod != "none" {
		secret, err = randomHex(32)
		if err != nil {
			return OAuthClient{}, "", err
		}
		secretHash = SHA256Hex(secret)
	}
	client := OAuthClient{
		ClientID:     clientID,
		SecretHash:   secretHash,
		RedirectURIs: uris,
		AuthMethod:   authMethod,
		ClientName:   strings.TrimSpace(clientName),
		CreatedAt:    now,
	}
	s.clients[clientID] = client
	s.pruneClientsLocked()
	s.saveLocked()
	return client, secret, nil
}

func (s *OAuthStore) pruneClientsLocked() {
	if len(s.clients) <= 100 {
		return
	}
	list := make([]OAuthClient, 0, len(s.clients))
	for _, c := range s.clients {
		list = append(list, c)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt < list[j].CreatedAt })
	for i := 0; i < len(list)-100; i++ {
		delete(s.clients, list[i].ClientID)
	}
}

// CreateAuthRequest validates an /oauth/authorize GET request and stores a pending
// consent request. It NEVER issues an authorization code without explicit approval.
func (s *OAuthStore) CreateAuthRequest(clientID, redirectURI, responseType, state, challenge, method, scope, issuer string) (OAuthAuthRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.pruneExpiredLocked()
	client, ok := s.clients[clientID]
	if !ok {
		return OAuthAuthRequest{}, errors.New("unknown client_id — register first")
	}
	if responseType != "code" {
		return OAuthAuthRequest{}, errors.New("unsupported_response_type")
	}
	if !ValidRedirectURI(redirectURI) {
		return OAuthAuthRequest{}, errors.New("invalid_redirect_uri")
	}
	if len(client.RedirectURIs) > 0 && !slices.Contains(client.RedirectURIs, redirectURI) {
		return OAuthAuthRequest{}, errors.New("redirect_uri not registered for this client")
	}
	if method == "" {
		method = "S256"
	}
	if method != "S256" {
		return OAuthAuthRequest{}, errors.New("only S256 PKCE code_challenge_method is supported")
	}
	if client.AuthMethod == "none" && challenge == "" {
		return OAuthAuthRequest{}, errors.New("PKCE code_challenge (S256) is required for public clients")
	}
	reqID, err := randomHex(24)
	if err != nil {
		return OAuthAuthRequest{}, err
	}
	req := OAuthAuthRequest{
		ID:            reqID,
		ClientID:      clientID,
		ClientName:    client.ClientName,
		RedirectURI:   redirectURI,
		State:         state,
		CodeChallenge: challenge,
		Method:        method,
		Scope:         scope,
		Issuer:        issuer,
		ExpiresAt:     time.Now().Add(10 * time.Minute).UnixMilli(),
	}
	s.pendingReqs[reqID] = req
	return req, nil
}

// ApproveAuthRequest verifies the master token (or local loopback approval) and
// converts a pending request into a single-use authorization code redirect URL.
func (s *OAuthStore) ApproveAuthRequest(reqID, providedMasterToken, actualMasterToken string, trustedLocal bool) (string, error) {
	if !trustedLocal && !SafeEqual(strings.TrimSpace(providedMasterToken), actualMasterToken) {
		return "", errors.New("invalid master token")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.pruneExpiredLocked()
	req, ok := s.pendingReqs[reqID]
	if !ok {
		return "", errors.New("authorization request expired or unknown")
	}
	delete(s.pendingReqs, reqID)

	code, err := randomHex(32)
	if err != nil {
		return "", err
	}
	s.codes[code] = oauthCode{
		ClientID:    req.ClientID,
		RedirectURI: req.RedirectURI,
		Challenge:   req.CodeChallenge,
		Method:      req.Method,
		ExpiresAt:   time.Now().Add(5 * time.Minute).UnixMilli(),
	}
	target, err := url.Parse(req.RedirectURI)
	if err != nil {
		return "", err
	}
	q := target.Query()
	q.Set("code", code)
	if req.State != "" {
		q.Set("state", req.State)
	}
	if req.Issuer != "" {
		q.Set("iss", req.Issuer)
	}
	target.RawQuery = q.Encode()
	return target.String(), nil
}

// DenyAuthRequest removes a pending request and returns the error redirect URL.
func (s *OAuthStore) DenyAuthRequest(reqID string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	req, ok := s.pendingReqs[reqID]
	if !ok {
		return "", errors.New("authorization request expired or unknown")
	}
	delete(s.pendingReqs, reqID)
	target, err := url.Parse(req.RedirectURI)
	if err != nil {
		return "", err
	}
	q := target.Query()
	q.Set("error", "access_denied")
	if req.State != "" {
		q.Set("state", req.State)
	}
	target.RawQuery = q.Encode()
	return target.String(), nil
}

func (s *OAuthStore) ExchangeCode(code, clientID, clientSecret, redirectURI, verifier string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.codes[code]
	delete(s.codes, code) // single-use
	if !ok || rec.ExpiresAt < time.Now().UnixMilli() {
		return nil, errors.New("unknown or expired authorization code")
	}
	if clientID != "" && rec.ClientID != clientID {
		return nil, errors.New("code was issued to another client")
	}
	if redirectURI != "" && rec.RedirectURI != redirectURI {
		return nil, errors.New("redirect_uri mismatch")
	}
	client, ok := s.clients[rec.ClientID]
	if !ok {
		return nil, errors.New("unknown client")
	}
	if client.AuthMethod != "none" && !SafeEqual(SHA256Hex(clientSecret), client.SecretHash) {
		return nil, errors.New("invalid client secret")
	}
	if rec.Challenge != "" {
		if verifier == "" {
			return nil, errors.New("missing PKCE code_verifier")
		}
		sum := sha256.Sum256([]byte(verifier))
		computed := base64.RawURLEncoding.EncodeToString(sum[:])
		if !SafeEqual(computed, rec.Challenge) {
			return nil, errors.New("PKCE verifier mismatch")
		}
	}
	return s.mintTokensLocked(rec.ClientID, "")
}

func (s *OAuthStore) RefreshToken(rt, clientID, clientSecret string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	hash := SHA256Hex(rt)
	rec, ok := s.tokens[hash]
	if !ok || rec.Type != "refresh" {
		return nil, errors.New("unknown refresh token")
	}
	if clientID != "" && rec.ClientID != clientID {
		return nil, errors.New("client_id mismatch")
	}
	client, ok := s.clients[rec.ClientID]
	if !ok {
		return nil, errors.New("client has been revoked")
	}
	if client.AuthMethod != "none" && !SafeEqual(SHA256Hex(clientSecret), client.SecretHash) {
		return nil, errors.New("invalid client secret")
	}
	// Rotate refresh token on use.
	delete(s.tokens, hash)
	return s.mintTokensLocked(rec.ClientID, "")
}

func (s *OAuthStore) mintTokensLocked(clientID, keepRefresh string) (map[string]any, error) {
	accRand, err := randomHex(32)
	if err != nil {
		return nil, err
	}
	access := "mcpg_at_" + accRand
	now := time.Now().UnixMilli()
	s.tokens[SHA256Hex(access)] = OAuthTokenRecord{
		Type:      "access",
		ClientID:  clientID,
		Exp:       now + 86_400_000,
		CreatedAt: now,
	}
	refresh := keepRefresh
	if refresh == "" {
		refRand, err := randomHex(32)
		if err != nil {
			return nil, err
		}
		refresh = "mcpg_rt_" + refRand
		s.tokens[SHA256Hex(refresh)] = OAuthTokenRecord{
			Type:      "refresh",
			ClientID:  clientID,
			Exp:       0,
			CreatedAt: now,
		}
	}
	s.saveLocked()
	return map[string]any{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    86400,
		"refresh_token": refresh,
		"scope":         "mcp",
	}, nil
}

func (s *OAuthStore) ValidateAccessToken(tok string) bool {
	if tok == "" {
		return false
	}
	hash := SHA256Hex(tok)
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.tokens[hash]
	if !ok || rec.Type != "access" {
		return false
	}
	if rec.Exp > 0 && rec.Exp < time.Now().UnixMilli() {
		delete(s.tokens, hash)
		s.saveLocked()
		return false
	}
	if _, exists := s.clients[rec.ClientID]; !exists {
		return false
	}
	return true
}

func (s *OAuthStore) ListClients() []OAuthClientSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	counts := make(map[string]int)
	now := time.Now().UnixMilli()
	for _, t := range s.tokens {
		if t.Exp > 0 && t.Exp < now {
			continue
		}
		counts[t.ClientID]++
	}
	out := make([]OAuthClientSummary, 0, len(s.clients))
	for _, c := range s.clients {
		out = append(out, OAuthClientSummary{
			ClientID:   c.ClientID,
			ClientName: c.ClientName,
			AuthMethod: c.AuthMethod,
			CreatedAt:  c.CreatedAt,
			Tokens:     counts[c.ClientID],
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

func (s *OAuthStore) ListPendingRequests() []OAuthAuthRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneExpiredLocked()
	out := make([]OAuthAuthRequest, 0, len(s.pendingReqs))
	for _, r := range s.pendingReqs {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ExpiresAt < out[j].ExpiresAt })
	return out
}

func (s *OAuthStore) RevokeClient(clientID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.clients[clientID]; !ok {
		return false
	}
	delete(s.clients, clientID)
	for h, t := range s.tokens {
		if t.ClientID == clientID {
			delete(s.tokens, h)
		}
	}
	for k, c := range s.codes {
		if c.ClientID == clientID {
			delete(s.codes, k)
		}
	}
	for k, r := range s.pendingReqs {
		if r.ClientID == clientID {
			delete(s.pendingReqs, k)
		}
	}
	s.saveLocked()
	return true
}

func (s *OAuthStore) pruneExpiredLocked() {
	now := time.Now().UnixMilli()
	for k, c := range s.codes {
		if c.ExpiresAt < now {
			delete(s.codes, k)
		}
	}
	for k, r := range s.pendingReqs {
		if r.ExpiresAt < now {
			delete(s.pendingReqs, k)
		}
	}
	if len(s.pendingReqs) > 50 {
		for k := range s.pendingReqs {
			delete(s.pendingReqs, k)
			if len(s.pendingReqs) <= 50 {
				break
			}
		}
	}
}

func (s *OAuthStore) ClientCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.clients)
}

func FormatOAuthError(err error) string {
	return fmt.Sprintf("oauth error: %s", err.Error())
}
