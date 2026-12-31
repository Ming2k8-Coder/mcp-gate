package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"

	"swarm-gate/internal/security"
)

func (s *Server) hostAllowed(host string, port int, publicURL string) bool {
	if security.IsLoopbackHost(host, port) {
		return true
	}
	if publicURL != "" {
		if u, err := url.Parse(publicURL); err == nil {
			return strings.EqualFold(host, u.Host)
		}
	}
	return false
}

func (s *Server) baseURL(r *http.Request, publicURL string) string {
	if publicURL != "" {
		return strings.TrimRight(publicURL, "/")
	}
	proto := r.Header.Get("X-Forwarded-Proto")
	if proto == "" {
		proto = "http"
	}
	return proto + "://" + r.Host
}

func (s *Server) authorized(r *http.Request, pathToken string) bool {
	master := s.cfg.GetToken()
	if master == "" {
		return false
	}
	given := ""
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		given = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	} else if h := r.Header.Get("X-Swarm-Gate-Token"); h != "" {
		given = strings.TrimSpace(h)
	} else if q := r.URL.Query().Get("token"); q != "" {
		given = q
	} else if pathToken != "" {
		given = pathToken
	}
	if given == "" {
		return false
	}
	if security.SafeEqual(given, master) {
		return true
	}
	if id, ok := verifyAgentLink(given); ok {
		*r = *r.WithContext(security.WithAgentIdentity(r.Context(), id))
		return true
	}
	if sid := r.URL.Query().Get("sessionId"); sid != "" {
		s.mu.Lock()
		sess := s.sseSessions[sid]
		s.mu.Unlock()
		if sess != nil && security.SafeEqual(given, sess.token) {
			return true
		}
	}
	return s.oauth.ValidateAccessToken(given)
}

func (s *Server) handleOAuthMeta(w http.ResponseWriter, r *http.Request, publicURL string) {
	base := s.baseURL(r, publicURL)
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                base,
		"authorization_endpoint":                base + "/oauth/authorize",
		"token_endpoint":                        base + "/oauth/token",
		"registration_endpoint":                 base + "/oauth/register",
		"scopes_supported":                      []string{"mcp"},
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_post", "client_secret_basic", "none"},
	})
}

func (s *Server) handleProtectedResource(w http.ResponseWriter, r *http.Request, path, publicURL string) {
	base := s.baseURL(r, publicURL)
	suffix := strings.TrimPrefix(path, "/.well-known/oauth-protected-resource")
	if suffix == "" {
		suffix = "/mcp"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 base + suffix,
		"authorization_servers":    []string{base},
		"bearer_methods_supported": []string{"header"},
		"scopes_supported":         []string{"mcp"},
	})
}

func remoteRateKey(r *http.Request) string {
	// Used strictly for rate-limit bucketing (never for authentication).
	if cf := strings.TrimSpace(r.Header.Get("Cf-Connecting-Ip")); cf != "" {
		return cf
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if idx := strings.IndexByte(xff, ','); idx >= 0 {
			return strings.TrimSpace(xff[:idx])
		}
		return xff
	}
	host := r.RemoteAddr
	if idx := strings.LastIndexByte(host, ':'); idx > 0 {
		return host[:idx]
	}
	return host
}

func (s *Server) handleOAuthRegister(w http.ResponseWriter, r *http.Request) {
	var meta struct {
		ClientName              string   `json:"client_name"`
		RedirectURIs            []string `json:"redirect_uris"`
		TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	}
	body, _ := readBody(r, 65536)
	_ = json.Unmarshal(body, &meta)
	client, secret, err := s.oauth.RegisterClientFrom(remoteRateKey(r), meta.ClientName, meta.RedirectURIs, meta.TokenEndpointAuthMethod)
	if err != nil {
		code := http.StatusBadRequest
		switch err.Error() {
		case "rate_limited", "too_many_clients":
			code = http.StatusTooManyRequests
		}
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}
	out := map[string]any{
		"client_id":                  client.ClientID,
		"client_id_issued_at":        client.CreatedAt / 1000,
		"client_secret_expires_at":   0,
		"redirect_uris":              client.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": client.AuthMethod,
		"scope":                      "mcp",
	}
	if secret != "" {
		out["client_secret"] = secret
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) handleOAuthAuthorizeGet(w http.ResponseWriter, r *http.Request, publicURL string) {
	q := r.URL.Query()
	redirectURI := q.Get("redirect_uri")
	if redirectURI == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "error_description": "redirect_uri is required"})
		return
	}
	issuer := s.baseURL(r, publicURL)
	req, err := s.oauth.CreateAuthRequest(
		q.Get("client_id"),
		redirectURI,
		q.Get("response_type"),
		q.Get("state"),
		q.Get("code_challenge"),
		q.Get("code_challenge_method"),
		q.Get("scope"),
		issuer,
	)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "error_description": err.Error()})
		return
	}
	renderConsentPage(w, req, "")
}

func (s *Server) handleOAuthAuthorizePost(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r, 16384)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	form, err := url.ParseQuery(string(body))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	reqID := form.Get("request_id")
	action := form.Get("action")
	if action == "deny" {
		target, err := s.oauth.DenyAuthRequest(reqID)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		http.Redirect(w, r, target, http.StatusFound)
		return
	}
	submitted := strings.TrimSpace(form.Get("master_token"))
	expected := s.cfg.GetToken()
	if _, ok := verifyAgentLink(submitted); ok {
		expected = submitted
	}
	target, err := s.oauth.ApproveAuthRequest(reqID, submitted, expected, false)
	if err != nil {
		if err.Error() == "invalid master token" && !s.oauth.AllowAuthAttempt(remoteRateKey(r)) {
			renderOAuthMessagePage(w, http.StatusTooManyRequests, "Too Many Attempts", "Rate limited. Wait a minute before trying again.", false)
			return
		}
		renderOAuthMessagePage(w, http.StatusUnauthorized, "Authorization Failed", err.Error(), true)
		return
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func (s *Server) handleOAuthToken(w http.ResponseWriter, r *http.Request) {
	body, _ := readBody(r, 65536)
	form, _ := url.ParseQuery(string(body))
	clientID := form.Get("client_id")
	clientSecret := form.Get("client_secret")
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Basic ") {
		if decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(auth, "Basic ")); err == nil {
			parts := strings.SplitN(string(decoded), ":", 2)
			if clientID == "" && len(parts) >= 1 {
				clientID = parts[0]
			}
			if clientSecret == "" && len(parts) == 2 {
				clientSecret = parts[1]
			}
		}
	}
	grantType := form.Get("grant_type")
	if grantType == "" {
		grantType = "authorization_code"
	}
	var (
		tok map[string]any
		err error
	)
	switch grantType {
	case "refresh_token":
		tok, err = s.oauth.RefreshToken(form.Get("refresh_token"), clientID, clientSecret)
	case "authorization_code":
		tok, err = s.oauth.ExchangeCode(form.Get("code"), clientID, clientSecret, form.Get("redirect_uri"), form.Get("code_verifier"))
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_grant", "error_description": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, tok)
}

const oauthPageCSS = `:root{color-scheme:light;--background:#ffffff;--foreground:#0a0a0a;--card:#ffffff;--primary:#0a0a0a;--primary-foreground:#fafafa;--secondary:#f4f4f5;--secondary-foreground:#18181b;--muted-foreground:#71717a;--status-danger:#b91c1c;--border:#e4e4e7;--input:#d4d4d8;--ring:#18181b;--radius:0.5rem}` +
	`@media (prefers-color-scheme:dark){:root{color-scheme:dark;--background:#0a0a0a;--foreground:#fafafa;--card:#0a0a0a;--primary:#fafafa;--primary-foreground:#0a0a0a;--secondary:#1c1c1e;--secondary-foreground:#fafafa;--muted-foreground:#a1a1aa;--status-danger:#f87171;--border:#262626;--input:#2e2e32;--ring:#d4d4d8}}` +
	`*{box-sizing:border-box}` +
	`body{font-family:Inter,ui-sans-serif,system-ui,-apple-system,Segoe UI,Roboto,sans-serif;background:var(--background);color:var(--foreground);display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0;padding:16px;-webkit-font-smoothing:antialiased}` +
	`.card{background:var(--card);border:1px solid var(--border);border-radius:var(--radius);padding:24px;max-width:440px;width:100%}` +
	`h2{margin:0 0 10px;font-size:18px;font-weight:700;letter-spacing:-0.02em}` +
	`p{font-size:13px;color:var(--muted-foreground);margin:0 0 14px;line-height:1.5}` +
	`strong{color:var(--foreground)}` +
	`code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;word-break:break-all}` +
	`.err{color:var(--status-danger)}` +
	`label{display:block;font-size:12px;color:var(--muted-foreground);margin-bottom:6px}` +
	`input[type=password]{width:100%;padding:10px 11px;border-radius:calc(var(--radius) - 2px);border:1px solid var(--input);background:var(--background);color:var(--foreground);font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:13px;margin-bottom:14px}` +
	`input[type=password]:focus-visible{outline:2px solid var(--ring);outline-offset:1px}` +
	`.actions{display:flex;gap:8px}` +
	`button{padding:10px 14px;border-radius:calc(var(--radius) - 2px);font-size:13px;font-weight:600;cursor:pointer;transition:opacity .15s,border-color .15s}` +
	`button:focus-visible{outline:2px solid var(--ring);outline-offset:1px}` +
	`.primary{flex:1;border:1px solid var(--primary);background:var(--primary);color:var(--primary-foreground)}` +
	`.primary:hover{opacity:.88}` +
	`.secondary{border:1px solid var(--border);background:var(--secondary);color:var(--secondary-foreground)}` +
	`.secondary:hover{border-color:var(--ring)}` +
	`a{color:var(--foreground);text-decoration:underline;text-underline-offset:3px}`

func renderOAuthMessagePage(w http.ResponseWriter, status int, title, msg string, showBack bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.WriteHeader(status)
	backHTML := ""
	if showBack {
		backHTML = `<p style="margin-bottom:0;"><a href="javascript:history.back()">Go back and try again</a></p>`
	}
	_, _ = fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<link rel="icon" type="image/svg+xml" href="/favicon.svg"><link rel="icon" href="/favicon.ico">
<title>%s — swarm-gate</title><style>%s</style></head>
<body><div class="card"><h2>%s</h2><p class="err">%s</p>%s</div></body></html>`,
		html.EscapeString(title),
		oauthPageCSS,
		html.EscapeString(title),
		html.EscapeString(msg),
		backHTML,
	)
}

func renderConsentPage(w http.ResponseWriter, req security.OAuthAuthRequest, errMsg string) {
	name := req.ClientName
	if name == "" {
		name = req.ClientID
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	errHTML := ""
	if errMsg != "" {
		errHTML = fmt.Sprintf(`<p class="err">%s</p>`, html.EscapeString(errMsg))
	}
	_, _ = fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<link rel="icon" type="image/svg+xml" href="/favicon.svg"><link rel="icon" href="/favicon.ico">
<title>Authorize swarm-gate</title><style>%s</style></head>
<body>
<form method="POST" action="/oauth/authorize" class="card">
  <h2>Authorize AI Client</h2>
  <p>Client <strong>%s</strong> requests access to your local swarm-gate workspace.<br>Redirect URI: <code>%s</code></p>
  %s
  <input type="hidden" name="request_id" value="%s">
  <label for="master_token">Enter your swarm-gate Master Token (from <code>~/.config/swarm-gate/token</code> or dashboard):</label>
  <input id="master_token" type="password" name="master_token" placeholder="Master token" autocomplete="off">
  <div class="actions">
    <button type="submit" name="action" value="approve" class="primary">Approve Access</button>
    <button type="submit" name="action" value="deny" class="secondary">Deny</button>
  </div>
</form></body></html>`,
		oauthPageCSS,
		html.EscapeString(name),
		html.EscapeString(req.RedirectURI),
		errHTML,
		html.EscapeString(req.ID),
	)
}

// ---------------------------------------------------------------------------
// Dashboard Admin APIs
// ---------------------------------------------------------------------------
