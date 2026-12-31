package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"swarm-gate/internal/config"
	"swarm-gate/internal/security"
	"swarm-gate/internal/server"
	"swarm-gate/internal/tools"
	"swarm-gate/internal/tunnel"
	"syscall"
	"time"
)

type demoSandbox struct {
	RootDir     string
	WSDir       string
	BoardDir    string
	prevBoard   string
	hadBoardEnv bool
	Config      *config.State
	Tools       *tools.Registry
	Server      *server.Server
}

func (d *demoSandbox) Cleanup() {
	if d == nil {
		return
	}
	if d.hadBoardEnv {
		_ = os.Setenv("SWARM_GATE_BOARD_DIR", d.prevBoard)
	} else {
		_ = os.Unsetenv("SWARM_GATE_BOARD_DIR")
	}
	if d.RootDir != "" {
		_ = os.RemoveAll(d.RootDir)
	}
}

func setupDemoSandbox(ctx context.Context) (*demoSandbox, error) {
	rootDir, err := os.MkdirTemp("", "swarm-gate-demo-*")
	if err != nil {
		return nil, err
	}
	stateDir := filepath.Join(rootDir, "state")
	wsDir := filepath.Join(rootDir, "workspace")
	boardDir := filepath.Join(rootDir, "board")
	if err := os.MkdirAll(boardDir, 0o700); err != nil {
		_ = os.RemoveAll(rootDir)
		return nil, err
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		_ = os.RemoveAll(rootDir)
		return nil, err
	}
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		_ = os.RemoveAll(rootDir)
		return nil, err
	}

	// Seed a tiny sample workspace so no real repository files are ever touched.
	_ = os.WriteFile(filepath.Join(wsDir, "README.md"), []byte("# Demo Workspace\n\nTemporary sandbox created by `swarm-gate demo`.\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wsDir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)

	cfg, err := config.NewState(stateDir)
	if err != nil {
		_ = os.RemoveAll(rootDir)
		return nil, err
	}
	if _, err := cfg.LoadOrCreateToken("", false); err != nil {
		_ = os.RemoveAll(rootDir)
		return nil, err
	}
	if _, err := cfg.AddWorkspace("demo", wsDir, false); err != nil {
		_ = os.RemoveAll(rootDir)
		return nil, err
	}

	prevBoard, hadBoardEnv := os.LookupEnv("SWARM_GATE_BOARD_DIR")
	_ = os.Setenv("SWARM_GATE_BOARD_DIR", boardDir)
	restoreBoard := func() {
		if hadBoardEnv {
			_ = os.Setenv("SWARM_GATE_BOARD_DIR", prevBoard)
		} else {
			_ = os.Unsetenv("SWARM_GATE_BOARD_DIR")
		}
	}

	reg := tools.NewRegistry(cfg)
	if err := seedDemoBoard(ctx, reg); err != nil {
		restoreBoard()
		_ = os.RemoveAll(rootDir)
		return nil, err
	}

	oauth := security.NewOAuthStore(cfg.OAuthFile)
	tun := tunnel.NewManager(cfg)
	srv := server.New(cfg, reg, oauth, tun)

	return &demoSandbox{
		RootDir:     rootDir,
		WSDir:       wsDir,
		BoardDir:    boardDir,
		prevBoard:   prevBoard,
		hadBoardEnv: hadBoardEnv,
		Config:      cfg,
		Tools:       reg,
		Server:      srv,
	}, nil
}

func seedDemoBoard(ctx context.Context, reg *tools.Registry) error {
	calls := []map[string]any{
		{"action": "join", "agent": "demo-worker-1", "workspace": "demo"},
		{"action": "join", "agent": "demo-worker-2", "workspace": "demo"},
		{"action": "join", "agent": "demo-worker-3", "workspace": "demo"},
		{"action": "enqueue", "task": "demo-1", "area": "backend", "priority": 1, "note": "Wire health check endpoint", "workspace": "demo"},
		{"action": "enqueue", "task": "demo-2", "area": "dashboard", "priority": 1, "note": "Show live queue sparkline", "workspace": "demo"},
		{"action": "enqueue", "task": "demo-3", "area": "docs", "priority": 2, "note": "Document demo sandbox mode", "workspace": "demo"},
		{"action": "enqueue", "task": "demo-4", "area": "infra", "priority": 2, "note": "Verify container non-root user", "workspace": "demo"},
		{"action": "say", "agent": "demo-worker-1", "room": "general", "tag": "demo", "note": "Sandbox initialized with 3 virtual workers and 4 tasks", "workspace": "demo"},
		{"action": "say", "agent": "demo-worker-2", "room": "general", "tag": "progress", "note": "Dashboard Overview and Orchestra views ready", "workspace": "demo"},
	}
	for _, payload := range calls {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		if _, err := reg.CallInternal(ctx, "board", raw); err != nil {
			return fmt.Errorf("seed board %v: %w", payload["action"], err)
		}
	}
	return nil
}

func runDemoSubcommand(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("demo", flag.ContinueOnError)
	fs.SetOutput(stderr)
	port := fs.Int("port", 0, "HTTP port to listen on (0 picks a free port)")
	duration := fs.Duration("duration", 0, "Optional auto-exit duration (e.g. 60s); 0 waits for Ctrl+C")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *duration)
		defer cancel()
	}

	sb, err := setupDemoSandbox(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "demo setup failed: %v\n", err)
		return 1
	}
	defer sb.Cleanup()

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		fmt.Fprintf(stderr, "demo listen failed: %v\n", err)
		return 1
	}
	defer ln.Close()
	sb.Config.Port = ln.Addr().(*net.TCPAddr).Port

	httpSrv := &http.Server{
		Handler:           sb.Server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
	}()

	fmt.Fprintf(stdout, "swarm-gate demo sandbox running\n")
	fmt.Fprintf(stdout, "  Dashboard: http://127.0.0.1:%d/\n", sb.Config.Port)
	fmt.Fprintf(stdout, "  Workspace: %s (auto-cleaned on exit)\n", sb.WSDir)
	fmt.Fprintf(stdout, "  Seeded:    3 virtual workers, 4 tasks, 2 events\n")
	fmt.Fprintf(stdout, "Press Ctrl+C to stop and remove the temporary sandbox.\n")

	if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(stderr, "demo server error: %v\n", err)
		return 1
	}
	return 0
}
