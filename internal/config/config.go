package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

const Version = "0.1.0"

var tokenPattern = regexp.MustCompile(`^[0-9a-f]{32,}$`)

// DefaultAllowedCommands lists practical dev/inspection executables allowed
// when shell is enabled in allowlist mode (no /bin/sh -c).
var DefaultAllowedCommands = []string{
	"go", "node", "npm", "npx", "pnpm", "bun",
	"git", "rg", "fd", "rustc", "cargo",
	"python3", "pytest", "make",
	"ls", "which", "whereis", "echo", "pwd",
	"head", "tail", "wc", "stat", "file", "uname", "whoami", "id",
}

// Persistent holds user preferences saved in ~/.mcp-gate/config.json.
type Persistent struct {
	Tunnel          string   `json:"tunnel,omitempty"`
	AllowedCommands []string `json:"allowedCommands,omitempty"`
	RecentProjects  []string `json:"recentProjects,omitempty"`
}

// State holds runtime configuration protected by a mutex for live updates.
type State struct {
	mu sync.RWMutex

	HomeDir      string
	ConfigFile   string
	TokenFile    string
	PIDFile      string
	OAuthFile    string
	Port         int
	Token        string
	AdminSecret  string
	TunnelMode   string
	PublicURL    string
	TunnelError  string
	NoOpen       bool
	RotateToken  bool
	ProjectRoot  string
	ReadOnly     bool
	ShellEnabled bool
	AllowRawShell bool
	SkipJail     bool
	AllowedCmds  []string
	Recents      []string
	FunnelHost   string
}

// Snapshot is an immutable view of runtime state for HTTP responses.
type Snapshot struct {
	Version         string
	Port            int
	ProjectRoot     string
	RecentProjects  []string
	ReadOnly        bool
	ShellEnabled    bool
	AllowRawShell   bool
	SkipJail        bool
	AllowedCommands []string
	TunnelMode      string
	PublicURL       string
	TunnelError     string
}

func DefaultHomeDir() string {
	h, err := os.UserHomeDir()
	if err != nil || h == "" {
		return filepath.Join(os.TempDir(), ".mcp-gate")
	}
	return filepath.Join(h, ".mcp-gate")
}

func NewState(homeDir string) (*State, error) {
	if homeDir == "" {
		homeDir = DefaultHomeDir()
	}
	if err := os.MkdirAll(homeDir, 0o700); err != nil {
		return nil, fmt.Errorf("create home dir: %w", err)
	}
	adminSecret, err := RandomHex(32)
	if err != nil {
		return nil, err
	}
	s := &State{
		HomeDir:     homeDir,
		ConfigFile:  filepath.Join(homeDir, "config.json"),
		TokenFile:   filepath.Join(homeDir, "token"),
		PIDFile:     filepath.Join(homeDir, "mcp-gate.pid"),
		OAuthFile:   filepath.Join(homeDir, "oauth-store.json"),
		Port:        9494,
		AdminSecret: adminSecret,
		TunnelMode:  "cloudflare",
		AllowedCmds: slices.Clone(DefaultAllowedCommands),
	}
	p := s.loadPersistent()
	if p.Tunnel == "cloudflare" || p.Tunnel == "funnel" || p.Tunnel == "none" {
		s.TunnelMode = p.Tunnel
	}
	if len(p.AllowedCommands) > 0 {
		s.AllowedCmds = normalizeCommands(p.AllowedCommands)
	}
	if len(p.RecentProjects) > 0 {
		s.Recents = dedupeStrings(p.RecentProjects, 10)
	}
	return s, nil
}

func RandomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// LoadOrCreateToken loads a persistent master token or mints a fresh one.
func (s *State) LoadOrCreateToken(explicit string, rotate bool) (string, error) {
	explicit = strings.TrimSpace(explicit)
	if explicit != "" {
		if len(explicit) < 16 {
			return "", errors.New("token must be at least 16 characters")
		}
		s.mu.Lock()
		s.Token = explicit
		s.mu.Unlock()
		return explicit, nil
	}
	if !rotate {
		if raw, err := os.ReadFile(s.TokenFile); err == nil {
			tok := strings.TrimSpace(string(raw))
			if tokenPattern.MatchString(tok) {
				s.mu.Lock()
				s.Token = tok
				s.mu.Unlock()
				return tok, nil
			}
		}
	}
	fresh, err := RandomHex(24)
	if err != nil {
		return "", err
	}
	if err := WriteFileAtomic(s.TokenFile, []byte(fresh+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("write token file: %w", err)
	}
	s.mu.Lock()
	s.Token = fresh
	s.mu.Unlock()
	return fresh, nil
}

func (s *State) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return Snapshot{
		Version:         Version,
		Port:            s.Port,
		ProjectRoot:     s.ProjectRoot,
		RecentProjects:  slices.Clone(s.Recents),
		ReadOnly:        s.ReadOnly,
		ShellEnabled:    s.ShellEnabled,
		AllowRawShell:   s.AllowRawShell,
		SkipJail:        s.SkipJail,
		AllowedCommands: slices.Clone(s.AllowedCmds),
		TunnelMode:      s.TunnelMode,
		PublicURL:       s.PublicURL,
		TunnelError:     s.TunnelError,
	}
}

func (s *State) GetProjectRoot() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ProjectRoot
}

func (s *State) SetProject(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("project path is empty")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("project folder does not exist: %s", abs)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("not a directory: %s", abs)
	}
	if realPath, err := filepath.EvalSymlinks(abs); err == nil {
		abs = realPath
	}

	s.mu.Lock()
	s.ProjectRoot = abs
	s.Recents = dedupeStrings(append([]string{abs}, s.Recents...), 10)
	s.mu.Unlock()
	_ = s.savePersistent()
	return abs, nil
}

func (s *State) UpdateSettings(readOnly, shellEnabled, allowRawShell, skipJail *bool, allowedCmds []string) {
	s.mu.Lock()
	if readOnly != nil {
		s.ReadOnly = *readOnly
	}
	if shellEnabled != nil {
		s.ShellEnabled = *shellEnabled
	}
	if allowRawShell != nil {
		s.AllowRawShell = *allowRawShell
	}
	if skipJail != nil {
		s.SkipJail = *skipJail
	}
	if allowedCmds != nil {
		s.AllowedCmds = normalizeCommands(allowedCmds)
	}
	s.mu.Unlock()
	_ = s.savePersistent()
}

func (s *State) SetTunnelState(mode, publicURL, tunnelErr string) {
	s.mu.Lock()
	if mode != "" {
		s.TunnelMode = mode
	}
	s.PublicURL = strings.TrimRight(publicURL, "/")
	s.TunnelError = tunnelErr
	s.mu.Unlock()
	if mode != "" {
		_ = s.savePersistent()
	}
}

func (s *State) GetToken() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Token
}

func (s *State) GetPublicURL() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.PublicURL
}

func (s *State) GetAllowedCommands() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.AllowedCmds)
}

func (s *State) loadPersistent() Persistent {
	var p Persistent
	raw, err := os.ReadFile(s.ConfigFile)
	if err != nil {
		return p
	}
	_ = json.Unmarshal(raw, &p)
	return p
}

func (s *State) savePersistent() error {
	s.mu.RLock()
	p := Persistent{
		Tunnel:          s.TunnelMode,
		AllowedCommands: slices.Clone(s.AllowedCmds),
		RecentProjects:  slices.Clone(s.Recents),
	}
	s.mu.RUnlock()
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(s.ConfigFile, append(data, '\n'), 0o600)
}

// WriteFileAtomic writes data to a sibling temp file and renames it into place.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".mcp-gate-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func normalizeCommands(list []string) []string {
	out := make([]string, 0, len(list))
	seen := make(map[string]struct{}, len(list))
	for _, item := range list {
		name := strings.TrimSpace(item)
		if name == "" {
			continue
		}
		// Keep base executable name only so entries cannot sneak in full paths with args.
		if strings.ContainsAny(name, " \t\n\r/\\") {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

func dedupeStrings(in []string, limit int) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}
