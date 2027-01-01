package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"swarm-gate/internal/config"
	"swarm-gate/internal/dashboard"
	"swarm-gate/internal/security"
	"swarm-gate/internal/tools"
	"swarm-gate/internal/tunnel"
	"sync"
	"time"
)

const MaxBodyBytes = 10 * 1024 * 1024

type sseSession struct {
	token string
	ch    chan string
	done  chan struct{}
}

type mcpClientInfo struct {
	Name            string `json:"name"`
	Version         string `json:"version,omitempty"`
	ProtocolVersion string `json:"protocolVersion"`
	Method          string `json:"method"`
	LastSeen        string `json:"lastSeen"`
}

type Server struct {
	cfg       *config.State
	tools     *tools.Registry
	oauth     *security.OAuthStore
	tunnel    *tunnel.Manager
	startedAt time.Time

	mu             sync.Mutex
	sseSessions    map[string]*sseSession
	mcpSessions    map[string]time.Time
	mcpClients     map[string]mcpClientInfo
	inFlight       map[string]context.CancelFunc
	remoteSessions map[string]time.Time
	loginFailures  map[string]loginFailureWindow
	webauthnReg    map[string]webauthnChallenge
	webauthnLogin  map[string]webauthnChallenge

	orch       *geminiOrchestrator
	poller     *quotaPollerState
	approval   *security.ApprovalGate
	supervisor *boardSupervisorState
}

func New(cfg *config.State, reg *tools.Registry, oauth *security.OAuthStore, tun *tunnel.Manager) *Server {
	return &Server{
		cfg:            cfg,
		tools:          reg,
		oauth:          oauth,
		tunnel:         tun,
		startedAt:      time.Now(),
		sseSessions:    make(map[string]*sseSession),
		mcpSessions:    make(map[string]time.Time),
		mcpClients:     make(map[string]mcpClientInfo),
		inFlight:       make(map[string]context.CancelFunc),
		remoteSessions: make(map[string]time.Time),
		loginFailures:  make(map[string]loginFailureWindow),
		webauthnReg:    make(map[string]webauthnChallenge),
		webauthnLogin:  make(map[string]webauthnChallenge),
	}
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(s.serveHTTP)
}

func (s *Server) serveHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	pathToken := ""
	if strings.HasPrefix(path, "/mcp/") {
		rest := strings.TrimPrefix(path, "/mcp/")
		if rest != "" && !strings.Contains(rest, "/") {
			if decoded, err := url.PathUnescape(rest); err == nil {
				pathToken = decoded
			} else {
				pathToken = rest
			}
			path = "/mcp"
		}
	}

	snap := s.cfg.Snapshot()

	// Hardening against browser-to-localhost CSRF / Private Network Access / DNS rebinding.
	if strings.EqualFold(r.Header.Get("Access-Control-Request-Private-Network"), "true") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if !s.hostAllowed(r.Host, snap.Port, snap.PublicURL) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if security.IsLoopbackHost(r.Host, snap.Port) &&
		r.Method != http.MethodGet && r.Method != http.MethodHead &&
		r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		w.WriteHeader(http.StatusForbidden)
		return
	}

	// Security headers on all responses.
	w.Header().Set("X-Content-Type-Options", "nosniff")

	// CORS only on MCP / discovery / public icon endpoints — never on /api/* or /oauth/*.
	corsPath := path == "/mcp" || path == "/sse" || path == "/messages" || strings.HasPrefix(path, "/.well-known/") || isIconPath(path)
	if corsPath {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS, DELETE, HEAD")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Mcp-Session-Id, x-swarm-gate-token, mcp-protocol-version, mcp-method, mcp-name, *")
		w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id, *")
		w.Header().Set("Access-Control-Max-Age", "86400")
	}
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	isLocal := security.IsLocalAdminRequest(r, snap.Port)
	isRemoteSession := false

	if path == "/dashboard/login" {
		if !snap.RemoteDashboard && !isLocal {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found"})
			return
		}
		if r.Method == http.MethodPost {
			s.handleRemoteLogin(w, r)
			return
		}
		if r.Method == http.MethodGet {
			serveRemoteLoginPage(w, http.StatusOK, "", len(snap.Passkeys) > 0)
			return
		}
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	if path == "/dashboard/passkey/login/begin" && r.Method == http.MethodPost {
		if !snap.RemoteDashboard && !isLocal {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found"})
			return
		}
		s.handlePasskeyLoginBegin(w, r)
		return
	}
	if path == "/dashboard/passkey/login/finish" && r.Method == http.MethodPost {
		if !snap.RemoteDashboard && !isLocal {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found"})
			return
		}
		s.handlePasskeyLoginFinish(w, r)
		return
	}
	if path == "/dashboard/logout" && r.Method == http.MethodPost {
		if !snap.RemoteDashboard && !isLocal {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found"})
			return
		}
		s.handleRemoteLogout(w, r)
		return
	}

	isAdminRoute := path == "/" || path == "/dashboard" || path == "/dashboard/style.css" || path == "/dashboard/app.mjs" || path == "/dashboard/remote-auth.mjs" || path == "/dashboard/agent_stage.mjs" || path == "/dashboard/app_swarm.js" || path == "/dashboard/app_overview.js" || strings.HasPrefix(path, "/dashboard/kit/") || strings.HasPrefix(path, "/dashboard/vendor/") || strings.HasPrefix(path, "/api/")
	if isAdminRoute {
		if !isLocal {
			if path == "/" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
				servePublicRoot(w, r)
				return
			}
			if !snap.RemoteDashboard {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found"})
				return
			}
			if !s.isRemoteSessionValid(r) {
				if path == "/dashboard" && r.Method == http.MethodGet {
					serveRemoteLoginPage(w, http.StatusOK, "", len(snap.Passkeys) > 0)
					return
				}
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
				return
			}
			isRemoteSession = true
		}
		if strings.HasPrefix(path, "/api/") {
			if len(snap.AdminIPAllowlist) > 0 {
				allow, err := security.ParseIPAllowlist(snap.AdminIPAllowlist)
				if err != nil || !allow.AllowRequest(r) {
					writeJSON(w, http.StatusForbidden, map[string]string{"error": "IP not allowed"})
					return
				}
			}
			if !security.SafeEqual(r.Header.Get("X-Swarm-Gate-Admin"), s.cfg.AdminSecret) {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
				return
			}
		}
	} else if !isPublicPath(path) && !s.authorized(r, pathToken) {
		if path == "/mcp" {
			base := s.baseURL(r, snap.PublicURL)
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata="%s/.well-known/oauth-protected-resource"`, base))
		}
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
		return
	}

	switch {
	case r.Method == http.MethodGet && path == "/healthz":
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
	case r.Method == http.MethodGet && path == "/readyz":
		snapReady := s.cfg.Snapshot()
		writeJSON(w, http.StatusOK, map[string]any{"status": "ready", "workspaces": len(snapReady.Workspaces)})
	case (r.Method == http.MethodGet || r.Method == http.MethodHead) && path == "/favicon.ico":
		serveIcon(w, r, "image/x-icon", dashboard.FaviconICO)
	case (r.Method == http.MethodGet || r.Method == http.MethodHead) && path == "/favicon.svg":
		serveIcon(w, r, "image/svg+xml", dashboard.IconSVG)
	case (r.Method == http.MethodGet || r.Method == http.MethodHead) && path == "/favicon-32x32.png":
		serveIcon(w, r, "image/png", dashboard.Favicon32PNG)
	case (r.Method == http.MethodGet || r.Method == http.MethodHead) && (path == "/icon.png" || path == "/apple-touch-icon.png"):
		serveIcon(w, r, "image/png", dashboard.IconPNG)
	case (r.Method == http.MethodGet || r.Method == http.MethodHead) && path == "/icon-512.png":
		serveIcon(w, r, "image/png", dashboard.Icon512PNG)
	case (r.Method == http.MethodGet || r.Method == http.MethodHead) && path == "/site.webmanifest":
		serveIcon(w, r, "application/manifest+json", []byte(siteWebManifest))
	case path == "/.well-known/oauth-authorization-server" || path == "/.well-known/openid-configuration":
		s.handleOAuthMeta(w, r, snap.PublicURL)
	case path == "/.well-known/oauth-protected-resource" || strings.HasPrefix(path, "/.well-known/oauth-protected-resource/"):
		s.handleProtectedResource(w, r, path, snap.PublicURL)
	case path == "/oauth/register" && r.Method == http.MethodPost:
		s.handleOAuthRegister(w, r)
	case path == "/oauth/authorize" && r.Method == http.MethodGet:
		s.handleOAuthAuthorizeGet(w, r, snap.PublicURL)
	case path == "/oauth/authorize" && r.Method == http.MethodPost:
		s.handleOAuthAuthorizePost(w, r)
	case path == "/oauth/token" && r.Method == http.MethodPost:
		s.handleOAuthToken(w, r)

	case (r.Method == http.MethodGet || r.Method == http.MethodHead) && (path == "/" || path == "/dashboard"):
		isHTTPS := r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
		security.ApplySecurityHeaders(w, isHTTPS)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		if r.Method == http.MethodHead {
			return
		}
		body := strings.Replace(dashboard.HTML, "__SWARM_GATE_ADMIN__", s.cfg.AdminSecret, 1)
		_, _ = io.WriteString(w, body)
	case r.Method == http.MethodGet && path == "/dashboard/style.css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.WriteString(w, dashboard.CSS)
	case r.Method == http.MethodGet && path == "/dashboard/app.mjs":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.WriteString(w, dashboard.AppMJS)
	case r.Method == http.MethodGet && path == "/dashboard/remote-auth.mjs":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.WriteString(w, dashboard.RemoteAuthMJS)
	case r.Method == http.MethodGet && path == "/dashboard/agent_stage.mjs":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.WriteString(w, dashboard.AgentStageMJS)
	case r.Method == http.MethodGet && path == "/dashboard/app_swarm.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.WriteString(w, dashboard.AppSwarmJS)
	case r.Method == http.MethodGet && path == "/dashboard/app_overview.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.WriteString(w, dashboard.AppOverviewJS)
	case r.Method == http.MethodGet && (strings.HasPrefix(path, "/dashboard/kit/") || strings.HasPrefix(path, "/dashboard/vendor/")):
		rel := strings.TrimPrefix(path, "/dashboard/")
		data, err := fs.ReadFile(dashboard.Assets, rel)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(rel, ".mjs") {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		} else if strings.HasSuffix(rel, ".css") {
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		} else if ct := mime.TypeByExtension(rel); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
	case r.Method == http.MethodGet && path == "/api/dashboard":
		writeJSON(w, http.StatusOK, s.dashboardData(isRemoteSession))
	case r.Method == http.MethodGet && path == "/api/status":
		d := s.dashboardData(isRemoteSession)
		writeJSON(w, http.StatusOK, map[string]any{
			"status":      d["status"],
			"project":     d["project"],
			"toolsCount":  d["toolsCount"],
			"sseSessions": d["sseSessions"],
			"uptimeSec":   d["uptimeSec"],
		})
	case r.Method == http.MethodPost && path == "/api/set-project":
		s.handleSetProject(w, r)
	case r.Method == http.MethodPost && path == "/api/workspaces":
		s.handleAddWorkspace(w, r)
	case r.Method == http.MethodPost && path == "/api/workspaces/remove":
		s.handleRemoveWorkspace(w, r)
	case r.Method == http.MethodPost && path == "/api/recents/remove":
		s.handleRemoveRecent(w, r)
	case r.Method == http.MethodPost && path == "/api/skills-dirs":
		s.handleAddSkillsDir(w, r)
	case r.Method == http.MethodPost && path == "/api/skills-dirs/remove":
		s.handleRemoveSkillsDir(w, r)
	case r.Method == http.MethodPost && path == "/api/set-tunnel":
		s.handleSetTunnel(w, r)
	case r.Method == http.MethodGet && path == "/api/settings":
		writeJSON(w, http.StatusOK, map[string]any{
			"readOnly":        snap.ReadOnly,
			"shellEnabled":    snap.ShellEnabled,
			"lspEnabled":      snap.LSPEnabled,
			"remoteDashboard": snap.RemoteDashboard,
			"allowRawShell":   snap.AllowRawShell,
			"skipJail":        snap.SkipJail,
			"allowedCommands": snap.AllowedCommands,
		})
	case r.Method == http.MethodPost && path == "/api/settings":
		s.handleUpdateSettings(w, r)
	case r.Method == http.MethodPost && path == "/api/dashboard-password":
		s.handleSetDashboardPassword(w, r)
	case r.Method == http.MethodPost && path == "/api/passkeys/register/begin":
		s.handlePasskeyRegisterBegin(w, r)
	case r.Method == http.MethodPost && path == "/api/passkeys/register/finish":
		s.handlePasskeyRegisterFinish(w, r)
	case r.Method == http.MethodPost && path == "/api/passkeys/remove":
		s.handlePasskeyRemove(w, r)
	case r.Method == http.MethodPost && path == "/api/stop-job":
		s.handleStopJob(w, r)
	case r.Method == http.MethodPost && path == "/api/oauth/revoke":
		s.handleOAuthRevoke(w, r)
	case r.Method == http.MethodGet && path == "/api/swarm":
		s.handleSwarmGet(w, r)
	case r.Method == http.MethodPost && path == "/api/swarm/action":
		s.handleSwarmAction(w, r)
	case r.Method == http.MethodGet && path == "/api/agent-links":
		s.handleAgentLinksList(w, r)
	case r.Method == http.MethodPost && path == "/api/agent-links/generate":
		s.handleAgentLinksGenerate(w, r)
	case r.Method == http.MethodPost && path == "/api/agent-links/revoke":
		s.handleAgentLinksRevoke(w, r)
	case r.Method == http.MethodPost && path == "/api/gemini/send":
		s.handleGeminiSend(w, r)
	case r.Method == http.MethodGet && path == "/api/gemini/thinking":
		s.handleGeminiThinkingGet(w, r)
	case r.Method == http.MethodPost && path == "/api/gemini/thinking":
		s.handleGeminiThinkingPost(w, r)
	case r.Method == http.MethodPost && path == "/api/gemini/broadcast":
		s.handleGeminiBroadcast(w, r)
	case r.Method == http.MethodGet && path == "/api/gemini/pool":
		s.handleGeminiPool(w, r)
	case r.Method == http.MethodPost && path == "/api/gemini/pool/refresh":
		s.handleGeminiPoolRefresh(w, r)
	case r.Method == http.MethodPost && path == "/api/gemini/usage":
		s.handleGeminiUsageUpdate(w, r)
	case r.Method == http.MethodPost && path == "/api/gemini/dispatch":
		s.handleGeminiDispatch(w, r)
	case r.Method == http.MethodGet && path == "/api/gemini/handoff":
		s.handleGeminiHandoffGet(w, r)
	case r.Method == http.MethodPost && path == "/api/gemini/handoff":
		s.handleGeminiHandoffPost(w, r)
	case r.Method == http.MethodGet && path == "/api/gemini/audit":
		s.handleGeminiAudit(w, r)
	case r.Method == http.MethodGet && path == "/api/approvals":
		s.handleApprovalsList(w, r)
	case r.Method == http.MethodPost && path == "/api/approvals/decide":
		s.handleApprovalsDecide(w, r)

	case r.Method == http.MethodPost && path == "/call":
		s.handleConvenienceCall(w, r)
	case path == "/mcp" && r.Method == http.MethodPost:
		s.handleMCPPost(w, r)
	case path == "/mcp" && r.Method == http.MethodGet:
		s.handleMCPGet(w, r)
	case path == "/mcp" && r.Method == http.MethodDelete:
		s.handleMCPDelete(w, r)
	case path == "/sse" && r.Method == http.MethodGet:
		s.handleSSE(w, r)
	case path == "/messages" && r.Method == http.MethodPost:
		s.handleMessages(w, r)
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found"})
	}
}

func isIconPath(path string) bool {
	switch path {
	case "/favicon.ico", "/favicon.svg", "/favicon-32x32.png", "/icon.png", "/icon-512.png", "/apple-touch-icon.png", "/site.webmanifest":
		return true
	}
	return false
}

const siteWebManifest = `{
  "name": "MCP Gate",
  "short_name": "MCP Gate",
  "start_url": "/",
  "display": "standalone",
  "background_color": "#0a0a0a",
  "theme_color": "#0a0a0a",
  "icons": [
    {
      "src": "/icon.png",
      "sizes": "192x192",
      "type": "image/png"
    },
    {
      "src": "/icon-512.png",
      "sizes": "512x512",
      "type": "image/png"
    }
  ]
}
`

func serveIcon(w http.ResponseWriter, r *http.Request, contentType string, data []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

const publicRootHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>MCP Gate</title>
<meta property="og:title" content="MCP Gate">
<meta property="og:image" content="/icon-512.png">
<link rel="manifest" href="/site.webmanifest">
<link rel="icon" type="image/png" sizes="32x32" href="/favicon-32x32.png">
<link rel="icon" type="image/png" sizes="192x192" href="/icon.png">
<link rel="icon" type="image/svg+xml" href="/favicon.svg">
<link rel="shortcut icon" href="/favicon.ico">
<link rel="apple-touch-icon" href="/apple-touch-icon.png">
</head>
<body>MCP Gate</body>
</html>
`

func servePublicRoot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, publicRootHTML)
	}
}

func isPublicPath(path string) bool {
	if isIconPath(path) {
		return true
	}
	switch path {
	case "/healthz",
		"/readyz",
		"/.well-known/oauth-authorization-server",
		"/.well-known/openid-configuration",
		"/.well-known/oauth-protected-resource",
		"/oauth/register",
		"/oauth/authorize",
		"/oauth/token":
		return true
	}
	return strings.HasPrefix(path, "/.well-known/oauth-protected-resource/")
}

func (s *Server) dashboardData(isRemoteSession bool) map[string]any {
	snap := s.cfg.Snapshot()
	stats := s.tools.Stats()
	tok := s.cfg.GetToken()
	var mcpURL, localMcpURL string
	if snap.PublicURL != "" {
		mcpURL = fmt.Sprintf("%s/mcp/%s", snap.PublicURL, tok)
	}
	localMcpURL = fmt.Sprintf("http://127.0.0.1:%d/mcp/%s", snap.Port, tok)

	s.mu.Lock()
	sseCount := len(s.sseSessions)
	s.mu.Unlock()

	return map[string]any{
		"status":               "online",
		"version":              snap.Version,
		"project":              snap.ProjectRoot,
		"workspaces":           snap.Workspaces,
		"workspaceRequired":    len(snap.Workspaces) > 1,
		"skillsDirs":           snap.SkillsDirs,
		"skillsCount":          len(s.tools.DiscoverSkills()),
		"recentProjects":       snap.RecentProjects,
		"readOnly":             snap.ReadOnly,
		"shellEnabled":         snap.ShellEnabled,
		"lspEnabled":           snap.LSPEnabled,
		"remoteDashboard":      snap.RemoteDashboard,
		"hasDashboardPassword": snap.HasDashboardPassword,
		"passkeys":             snap.Passkeys,
		"isRemoteSession":      isRemoteSession,
		"lspActive":            s.tools.LSPActiveStatus(),
		"lspAvailable":         s.tools.LSPAvailableServers(),
		"allowRawShell":        snap.AllowRawShell,
		"skipJail":             snap.SkipJail,
		"allowedCommands":      snap.AllowedCommands,
		"toolsCount":           s.tools.Count(),
		"toolNames":            s.tools.Names(),
		"sseSessions":          sseCount,
		"uptimeSec":            int64(time.Since(s.startedAt).Seconds()),
		"startedAt":            s.startedAt.UTC().Format(time.RFC3339),
		"totalCalls":           stats.TotalCalls,
		"totalErrors":          stats.TotalErrors,
		"totalRespBytes":       stats.TotalResponseBytes,
		"totalTruncated":       stats.TotalTruncated,
		"byTool":               stats.ByTool,
		"recentCalls":          stats.RecentCalls,
		"jobs":                 s.tools.ListJobs(),
		"publicUrl":            snap.PublicURL,
		"staticPublicUrl":      snap.StaticPublicURL,
		"cloudflareTunnel":     snap.CloudflareTunnel,
		"configFile":           s.cfg.ConfigFile,
		"tunnelMode":           snap.TunnelMode,
		"tunnelError":          snap.TunnelError,
		"mcpUrl":               mcpURL,
		"localMcpUrl":          localMcpURL,
		"oauthClients":         s.oauth.ListClients(),
		"oauthPending":         s.oauth.ListPendingRequests(),
		"mcpClients":           s.listMCPClients(),
	}
}

func (s *Server) recordMCPClient(name, version, protocolVersion, method string) {
	s.recordMCPClientOnce(name, version, protocolVersion, method)
}

// recordMCPClientOnce records a client observation and returns true if this
// (name, protocolVersion, method) tuple was not previously recorded.
func (s *Server) recordMCPClientOnce(name, version, protocolVersion, method string) bool {
	if name == "" {
		name = "unknown"
	}
	key := name + "@" + protocolVersion + ":" + method
	s.mu.Lock()
	_, exists := s.mcpClients[key]
	s.mcpClients[key] = mcpClientInfo{
		Name:            name,
		Version:         version,
		ProtocolVersion: protocolVersion,
		Method:          method,
		LastSeen:        time.Now().UTC().Format(time.RFC3339),
	}
	s.mu.Unlock()
	return !exists
}

func sanitizeLogVal(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func extractMetaProtocolVersion(params json.RawMessage) string {
	if len(params) == 0 {
		return ""
	}
	var wrap struct {
		Meta map[string]any `json:"_meta"`
	}
	if err := json.Unmarshal(params, &wrap); err != nil || wrap.Meta == nil {
		return ""
	}
	if v, ok := wrap.Meta["io.modelcontextprotocol/protocolVersion"].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func (s *Server) listMCPClients() []mcpClientInfo {
	s.mu.Lock()
	out := make([]mcpClientInfo, 0, len(s.mcpClients))
	for _, c := range s.mcpClients {
		out = append(out, c)
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastSeen != out[j].LastSeen {
			return out[i].LastSeen > out[j].LastSeen
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ---------------------------------------------------------------------------
// OAuth 2.0 (Fail-closed: master token approval required!)
// ---------------------------------------------------------------------------

func (s *Server) handleSetProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	raw, _ := readBody(r, 65536)
	if err := json.Unmarshal(raw, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "invalid JSON"})
		return
	}
	p, err := s.cfg.SetProject(body.Path)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "project": p, "workspaces": s.cfg.ListWorkspaces()})
}

func (s *Server) handleAddWorkspace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	raw, _ := readBody(r, 65536)
	if err := json.Unmarshal(raw, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "invalid JSON"})
		return
	}
	ws, err := s.cfg.AddWorkspace(body.Name, body.Path, false)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "workspace": ws, "workspaces": s.cfg.ListWorkspaces()})
}

func (s *Server) handleRemoveWorkspace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	raw, _ := readBody(r, 16384)
	if err := json.Unmarshal(raw, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "invalid JSON"})
		return
	}
	if err := s.cfg.RemoveWorkspace(body.Name); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "workspaces": s.cfg.ListWorkspaces()})
}

func (s *Server) handleRemoveRecent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	raw, _ := readBody(r, 16384)
	if err := json.Unmarshal(raw, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "invalid JSON"})
		return
	}
	if err := s.cfg.RemoveRecent(body.Path); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
		return
	}
	snap := s.cfg.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "recentProjects": snap.RecentProjects})
}

func (s *Server) handleAddSkillsDir(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	raw, _ := readBody(r, 65536)
	if err := json.Unmarshal(raw, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "invalid JSON"})
		return
	}
	abs, err := s.cfg.AddSkillsDir(body.Path)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
		return
	}
	s.notifySkillCatalogChanged()
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "path": abs, "skillsDirs": s.cfg.GetSkillsDirs()})
}

func (s *Server) handleRemoveSkillsDir(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	raw, _ := readBody(r, 65536)
	if err := json.Unmarshal(raw, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "invalid JSON"})
		return
	}
	if err := s.cfg.RemoveSkillsDir(body.Path); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
		return
	}
	s.notifySkillCatalogChanged()
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "skillsDirs": s.cfg.GetSkillsDirs()})
}

func (s *Server) notifySkillCatalogChanged() {
	s.broadcastNotification("notifications/tools/list_changed")
	s.broadcastNotification("notifications/resources/list_changed")
	s.broadcastNotification("notifications/prompts/list_changed")
}

func (s *Server) broadcastNotification(method string) {
	payload, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
	})
	if err != nil {
		return
	}
	msg := string(payload)
	s.mu.Lock()
	sessions := make([]*sseSession, 0, len(s.sseSessions))
	for _, sess := range s.sseSessions {
		sessions = append(sessions, sess)
	}
	s.mu.Unlock()
	for _, sess := range sessions {
		select {
		case sess.ch <- msg:
		default:
		}
	}
}

func (s *Server) handleSetTunnel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mode             *string `json:"mode"`
		PublicURL        *string `json:"publicUrl"`
		CloudflareTunnel *string `json:"cloudflareTunnel"`
	}
	raw, _ := readBody(r, 16384)
	if err := json.Unmarshal(raw, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "invalid JSON"})
		return
	}
	if err := s.cfg.SetTunnelConfig(body.Mode, body.PublicURL, body.CloudflareTunnel); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
		return
	}
	snap := s.cfg.Snapshot()
	err := s.tunnel.Start(snap.TunnelMode)
	snap = s.cfg.Snapshot()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"success":          false,
			"tunnelMode":       snap.TunnelMode,
			"staticPublicUrl":  snap.StaticPublicURL,
			"cloudflareTunnel": snap.CloudflareTunnel,
			"error":            err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":          true,
		"tunnelMode":       snap.TunnelMode,
		"publicUrl":        snap.PublicURL,
		"staticPublicUrl":  snap.StaticPublicURL,
		"cloudflareTunnel": snap.CloudflareTunnel,
	})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ReadOnly             *bool    `json:"readOnly"`
		ShellEnabled         *bool    `json:"shellEnabled"`
		LSPEnabled           *bool    `json:"lspEnabled"`
		RemoteDashboard      *bool    `json:"remoteDashboard"`
		AllowRawShell        *bool    `json:"allowRawShell"`
		SkipJail             *bool    `json:"skipJail"`
		AllowedCommands      []string `json:"allowedCommands"`
		ResetAllowedCommands bool     `json:"resetAllowedCommands"`
	}
	raw, _ := readBody(r, 65536)
	if err := json.Unmarshal(raw, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "invalid JSON"})
		return
	}
	if body.ResetAllowedCommands {
		body.AllowedCommands = config.DefaultAllowedCommands
	}
	s.cfg.UpdateSettings(body.ReadOnly, body.ShellEnabled, body.AllowRawShell, body.SkipJail, body.AllowedCommands)
	if body.LSPEnabled != nil {
		s.cfg.SetLSPEnabled(*body.LSPEnabled)
		if !*body.LSPEnabled {
			s.tools.StopAllLSP()
		}
	}
	if body.RemoteDashboard != nil {
		s.cfg.SetRemoteDashboard(*body.RemoteDashboard)
		if !*body.RemoteDashboard {
			s.revokeAllRemoteSessions()
		}
	}
	snap := s.cfg.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"success":         true,
		"readOnly":        snap.ReadOnly,
		"shellEnabled":    snap.ShellEnabled,
		"lspEnabled":      snap.LSPEnabled,
		"remoteDashboard": snap.RemoteDashboard,
		"allowRawShell":   snap.AllowRawShell,
		"skipJail":        snap.SkipJail,
		"allowedCommands": snap.AllowedCommands,
	})
}

func (s *Server) handleStopJob(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	raw, _ := readBody(r, 16384)
	_ = json.Unmarshal(raw, &body)
	if !s.tools.StopJobByID(body.ID) {
		writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "error": "unknown job"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Server) handleOAuthRevoke(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ClientID string `json:"clientId"`
	}
	raw, _ := readBody(r, 16384)
	_ = json.Unmarshal(raw, &body)
	if !s.oauth.RevokeClient(body.ClientID) {
		writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "error": "unknown client"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

// ---------------------------------------------------------------------------
// MCP JSON-RPC & SSE
// ---------------------------------------------------------------------------

type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func (s *Server) handleRPC(ctx context.Context, baseURL string, msg rpcMsg) map[string]any {
	reply := func(result any) map[string]any {
		return map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result}
	}
	fail := func(code int, message string) map[string]any {
		return map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": code, "message": message}}
	}

	switch msg.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"clientInfo"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		reqPV := strings.TrimSpace(p.ProtocolVersion)
		pv := reqPV
		if pv == "" {
			pv = "2025-03-26"
		}
		clientName := strings.TrimSpace(p.ClientInfo.Name)
		clientVer := strings.TrimSpace(p.ClientInfo.Version)
		s.recordMCPClient(clientName, clientVer, pv, "initialize")
		log.Printf("[mcp] initialize client=%s version=%s protocolVersion=%s", clientName, clientVer, pv)
		res := map[string]any{
			"protocolVersion": pv,
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": true},
				"resources": map[string]any{"listChanged": true},
				"prompts":   map[string]any{"listChanged": true},
			},
			"serverInfo": map[string]any{
				"name":    "swarm-gate",
				"title":   "MCP Gate",
				"version": config.BuildVersion(),
			},
		}
		if inst := s.tools.SkillInstructions(); inst != "" {
			res["instructions"] = inst
		}
		return reply(res)
	case "notifications/initialized":
		return nil
	case "notifications/cancelled":
		var p struct {
			RequestID json.RawMessage `json:"requestId"`
			Reason    string          `json:"reason"`
		}
		if err := json.Unmarshal(msg.Params, &p); err == nil {
			s.cancelInFlight(p.RequestID)
		}
		return nil
	case "ping":
		return reply(map[string]any{})
	case "resources/list":
		skills := s.tools.DiscoverSkills()
		resources := make([]map[string]any, 0, len(skills))
		for _, sk := range skills {
			resources = append(resources, map[string]any{
				"uri":         "skill://" + url.PathEscape(sk.Name) + "/SKILL.md",
				"name":        sk.Name,
				"description": sk.Description,
				"mimeType":    "text/markdown",
			})
		}
		return reply(map[string]any{"resources": resources})
	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(msg.Params, &p); err != nil || !strings.HasPrefix(p.URI, "skill://") {
			return fail(-32602, "Invalid resource URI (expected skill://<name>[/<file>])")
		}
		rest := strings.TrimPrefix(p.URI, "skill://")
		namePart, filePart, _ := strings.Cut(rest, "/")
		name, err := url.PathUnescape(namePart)
		if err != nil || strings.TrimSpace(name) == "" {
			return fail(-32602, "Invalid skill name in resource URI")
		}
		relFile := "SKILL.md"
		if filePart != "" {
			if unesc, uerr := url.PathUnescape(filePart); uerr == nil {
				relFile = unesc
			} else {
				return fail(-32602, "Invalid file path in resource URI")
			}
		}
		text, _, rel, err := s.tools.ReadSkill(name, relFile)
		if err != nil {
			return fail(-32002, err.Error())
		}
		if len(text) > tools.MaxSliceBytes {
			cut := tools.MaxSliceBytes
			for cut > 0 && (text[cut]&0xC0) == 0x80 {
				cut--
			}
			text = text[:cut] + "\n... [truncated]"
		}
		return reply(map[string]any{
			"contents": []map[string]any{{
				"uri":      p.URI,
				"mimeType": skillMimeType(rel),
				"text":     text,
			}},
		})
	case "prompts/list":
		skills := s.tools.DiscoverSkills()
		prompts := make([]map[string]any, 0, len(skills))
		for _, sk := range skills {
			prompts = append(prompts, map[string]any{
				"name":        sk.Name,
				"description": sk.Description,
				"arguments": []map[string]any{{
					"name":        "task",
					"description": "Optional task context to apply this skill to.",
					"required":    false,
				}},
			})
		}
		return reply(map[string]any{"prompts": prompts})
	case "prompts/get":
		var p struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if err := json.Unmarshal(msg.Params, &p); err != nil || strings.TrimSpace(p.Name) == "" {
			return fail(-32602, "Invalid prompts/get params (name is required)")
		}
		text, meta, _, err := s.tools.ReadSkill(p.Name, "SKILL.md")
		if err != nil {
			return fail(-32602, err.Error())
		}
		msgText := text
		if task := strings.TrimSpace(p.Arguments["task"]); task != "" {
			msgText += "\n\n---\nTask:\n" + task
		}
		return reply(map[string]any{
			"description": meta.Description,
			"messages": []map[string]any{{
				"role": "user",
				"content": map[string]any{
					"type": "text",
					"text": msgText,
				},
			}},
		})
	case "tools/list":
		return reply(map[string]any{"tools": s.tools.List()})
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			return reply(map[string]any{
				"content": []map[string]any{{"type": "text", "text": "Error: invalid tools/call params"}},
				"isError": true,
			})
		}
		callCtx, cleanup := s.trackInFlight(ctx, msg.ID)
		defer cleanup()
		text, err := s.tools.Call(callCtx, p.Name, p.Arguments)
		if err != nil {
			return reply(map[string]any{
				"content": []map[string]any{{"type": "text", "text": "Error: " + err.Error()}},
				"isError": true,
			})
		}
		return reply(map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
			"isError": false,
		})
	default:
		if strings.HasPrefix(msg.Method, "server/") || msg.Method == "subscriptions/listen" {
			s.recordMCPClient("probe", "", "2026-07-28?", msg.Method)
			log.Printf("[mcp] unsupported method=%s", msg.Method)
		}
		if len(msg.ID) == 0 || string(msg.ID) == "null" {
			return nil
		}
		return fail(-32601, "Method not found: "+msg.Method)
	}
}

func normalizeRPCID(id json.RawMessage) string {
	trimmed := strings.TrimSpace(string(id))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	return trimmed
}

func (s *Server) trackInFlight(ctx context.Context, id json.RawMessage) (context.Context, func()) {
	key := normalizeRPCID(id)
	if key == "" {
		return ctx, func() {}
	}
	cctx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.inFlight[key] = cancel
	s.mu.Unlock()
	return cctx, func() {
		s.mu.Lock()
		delete(s.inFlight, key)
		s.mu.Unlock()
		cancel()
	}
}

func (s *Server) cancelInFlight(id json.RawMessage) bool {
	key := normalizeRPCID(id)
	if key == "" {
		return false
	}
	s.mu.Lock()
	cancel := s.inFlight[key]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		return true
	}
	return false
}

func (s *Server) handleConvenienceCall(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	raw, err := readBody(r, MaxBodyBytes)
	if err != nil || json.Unmarshal(raw, &body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "invalid JSON"})
		return
	}
	res, err := s.tools.Call(r.Context(), body.Name, body.Arguments)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "result": res})
}

func (s *Server) handleMCPPost(w http.ResponseWriter, r *http.Request) {
	raw, err := readBody(r, MaxBodyBytes)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "Body error"}})
		return
	}
	trimmed := strings.TrimSpace(string(raw))
	isBatch := strings.HasPrefix(trimmed, "[")
	var msgs []rpcMsg
	if isBatch {
		if err := json.Unmarshal(raw, &msgs); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "Parse error"}})
			return
		}
	} else {
		var m rpcMsg
		if err := json.Unmarshal(raw, &m); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "Parse error"}})
			return
		}
		msgs = []rpcMsg{m}
	}

	sessionID := r.Header.Get("Mcp-Session-Id")
	hdrPV := sanitizeLogVal(r.Header.Get("Mcp-Protocol-Version"))
	ua := sanitizeLogVal(r.UserAgent())
	for _, m := range msgs {
		metaPV := sanitizeLogVal(extractMetaProtocolVersion(m.Params))
		method := sanitizeLogVal(m.Method)
		if hdrPV != "" || metaPV != "" {
			pv := metaPV
			if pv == "" {
				pv = hdrPV
			}
			if s.recordMCPClientOnce(ua, "", pv, method) {
				//nolint:gosec // values are CR/LF-stripped and quoted via %q
				log.Printf("[mcp] request method=%q hdrVersion=%q metaVersion=%q hasSession=%v ua=%q", method, hdrPV, metaPV, sessionID != "", ua)
			}
		} else if m.Method != "initialize" {
			if s.recordMCPClientOnce(ua, "", "unspecified", method) {
				//nolint:gosec // values are CR/LF-stripped and quoted via %q
				log.Printf("[mcp] request method=%q hdrVersion=\"\" metaVersion=\"\" hasSession=%v ua=%q", method, sessionID != "", ua)
			}
		}
		if m.Method == "initialize" {
			if sid, err := config.RandomHex(16); err == nil {
				sessionID = sid
				s.mu.Lock()
				s.mcpSessions[sid] = time.Now()
				s.mu.Unlock()
			}
			break
		}
	}

	base := s.baseURL(r, s.cfg.Snapshot().PublicURL)
	var outs []map[string]any
	for _, m := range msgs {
		if out := s.handleRPC(r.Context(), base, m); out != nil {
			outs = append(outs, out)
		}
	}
	if len(outs) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var payload any = outs[0]
	if isBatch {
		payload = outs
	}
	data, _ := json.Marshal(payload)

	sseID := r.URL.Query().Get("sessionId")
	if sseID == "" {
		sseID = sessionID
	}
	if sseID != "" {
		s.mu.Lock()
		sess := s.sseSessions[sseID]
		s.mu.Unlock()
		if sess != nil {
			select {
			case sess.ch <- fmt.Sprintf("event: message\ndata: %s\n\n", data):
			default:
			}
		}
	}
	if sessionID != "" {
		w.Header().Set("Mcp-Session-Id", sessionID)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleMCPGet(w http.ResponseWriter, r *http.Request) {
	if !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":          "online",
			"service":         "swarm-gate",
			"version":         config.BuildVersion(),
			"protocolVersion": "2025-03-26",
			"toolsCount":      s.tools.Count(),
			"tools":           s.tools.Names(),
		})
		return
	}
	s.serveSSE(w, r, true)
}

func (s *Server) handleMCPDelete(w http.ResponseWriter, r *http.Request) {
	if sid := r.Header.Get("Mcp-Session-Id"); sid != "" {
		s.mu.Lock()
		delete(s.mcpSessions, sid)
		s.mu.Unlock()
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	s.serveSSE(w, r, false)
}

func (s *Server) serveSSE(w http.ResponseWriter, r *http.Request, mcpEndpoint bool) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming unsupported"})
		return
	}
	sid, _ := config.RandomHex(16)
	stoken, _ := config.RandomHex(16)
	sess := &sseSession{
		token: stoken,
		ch:    make(chan string, 32),
		done:  make(chan struct{}),
	}
	s.mu.Lock()
	s.sseSessions[sid] = sess
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.sseSessions, sid)
		s.mu.Unlock()
		close(sess.done)
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	if mcpEndpoint {
		proto := r.Header.Get("X-Forwarded-Proto")
		if proto == "" {
			proto = "https"
		}
		host := r.Header.Get("X-Forwarded-Host")
		if host == "" {
			host = r.Host
		}
		_, _ = fmt.Fprintf(w, ": %s\n\n", strings.Repeat(" ", 2048))
		_, _ = fmt.Fprintf(w, "event: endpoint\ndata: %s://%s/mcp?sessionId=%s&token=%s\n\n", proto, host, sid, stoken)
	} else {
		_, _ = fmt.Fprintf(w, "event: endpoint\ndata: /messages?token=%s&sessionId=%s\n\n", stoken, sid)
	}
	flusher.Flush()

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-sess.ch:
			_, _ = io.WriteString(w, msg)
			flusher.Flush()
		case <-ticker.C:
			_, _ = io.WriteString(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) handleMessages(w http.ResponseWriter, r *http.Request) {
	sid := r.URL.Query().Get("sessionId")
	raw, err := readBody(r, MaxBodyBytes)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "body error"})
		return
	}
	var msg rpcMsg
	if err := json.Unmarshal(raw, &msg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	base := s.baseURL(r, s.cfg.Snapshot().PublicURL)
	out := s.handleRPC(r.Context(), base, msg)
	if out != nil && sid != "" {
		s.mu.Lock()
		sess := s.sseSessions[sid]
		s.mu.Unlock()
		if sess != nil {
			data, _ := json.Marshal(out)
			select {
			case sess.ch <- fmt.Sprintf("event: message\ndata: %s\n\n", data):
			default:
			}
		}
	}
	w.WriteHeader(http.StatusAccepted)
}

func skillMimeType(rel string) string {
	lower := strings.ToLower(rel)
	switch {
	case strings.HasSuffix(lower, ".md"), strings.HasSuffix(lower, ".markdown"):
		return "text/markdown"
	case strings.HasSuffix(lower, ".json"):
		return "application/json"
	case strings.HasSuffix(lower, ".yaml"), strings.HasSuffix(lower, ".yml"):
		return "application/yaml"
	case strings.HasSuffix(lower, ".css"):
		return "text/css"
	case strings.HasSuffix(lower, ".html"), strings.HasSuffix(lower, ".htm"):
		return "text/html"
	case strings.HasSuffix(lower, ".js"), strings.HasSuffix(lower, ".mjs"), strings.HasSuffix(lower, ".cjs"):
		return "text/javascript"
	default:
		return "text/plain"
	}
}

func readBody(r *http.Request, maxBytes int64) ([]byte, error) {
	defer r.Body.Close()
	return io.ReadAll(io.LimitReader(r.Body, maxBytes))
}

func writeJSON(w http.ResponseWriter, status int, obj any) {
	data, err := json.Marshal(obj)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}
