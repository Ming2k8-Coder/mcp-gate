package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"mcp-gate/internal/config"
	"mcp-gate/internal/security"
	"mcp-gate/internal/server"
	"mcp-gate/internal/tools"
	"mcp-gate/internal/tunnel"
)

var version = config.Version

func main() {
	var (
		port          = flag.Int("port", 9494, "local listen port on 127.0.0.1")
		tokenFlag     = flag.String("token", "", "explicit master token (or MCP_GATE_TOKEN env)")
		rotateToken   = flag.Bool("rotate-token", false, "generate and persist a new master token")
		readOnly      = flag.Bool("read-only", false, "block all file writes")
		enableShell   = flag.Bool("enable-shell", false, "enable shell tools (allowlist mode by default)")
		allowRawShell = flag.Bool("allow-raw-shell", false, "allow arbitrary /bin/sh -c execution when shell is enabled")
		skipJail      = flag.Bool("dangerously-skip-jail", false, "disable project folder jail (full filesystem access)")
		noTunnel      = flag.Bool("no-tunnel", false, "local only, do not start tunnel")
		useCloudflare = flag.Bool("cloudflare", false, "force Cloudflare quick tunnel")
		useFunnel     = flag.Bool("funnel", false, "force Tailscale Funnel tunnel")
		noOpen        = flag.Bool("no-open", false, "do not open browser automatically")
		showVersion   = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()

	if *showVersion {
		fmt.Printf("mcp-gate %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		return
	}

	cfg, err := config.NewState("")
	if err != nil {
		fatal(err)
	}
	stopPreviousInstance(cfg.PIDFile)

	explicitToken := *tokenFlag
	if explicitToken == "" {
		explicitToken = os.Getenv("MCP_GATE_TOKEN")
	}
	if _, err := cfg.LoadOrCreateToken(explicitToken, *rotateToken); err != nil {
		fatal(err)
	}

	// Determine project directory from positional argument or cwd.
	projectArg := ""
	if flag.NArg() > 0 {
		projectArg = flag.Arg(0)
	}
	if projectArg == "" {
		if cwd, err := os.Getwd(); err == nil {
			if *skipJail {
				projectArg = filepath.VolumeName(cwd) + string(filepath.Separator)
			} else {
				projectArg = cwd
			}
		}
	}
	if _, err := cfg.SetProject(projectArg); err != nil {
		fatal(err)
	}

	// Apply startup flags without overwriting persisted allowlist.
	ro := *readOnly || os.Getenv("MCP_GATE_READ_ONLY") == "1"
	sh := *enableShell || os.Getenv("MCP_GATE_ENABLE_SHELL") == "1"
	raw := *allowRawShell || os.Getenv("MCP_GATE_ALLOW_RAW_SHELL") == "1"
	jail := *skipJail || os.Getenv("MCP_GATE_SKIP_JAIL") == "1"
	cfg.UpdateSettings(&ro, &sh, &raw, &jail, nil)

	cfg.FunnelHost = os.Getenv("MCP_GATE_FUNNEL_HOST")

	// Tunnel mode override.
	mode := cfg.Snapshot().TunnelMode
	if envMode := os.Getenv("MCP_GATE_TUNNEL"); envMode != "" {
		mode = envMode
	}
	if *noTunnel {
		mode = "none"
	} else if *useCloudflare {
		mode = "cloudflare"
	} else if *useFunnel {
		mode = "funnel"
	}

	// Pick free port starting from requested port.
	ln, actualPort, err := listenFreePort(*port)
	if err != nil {
		fatal(err)
	}
	cfg.Port = actualPort
	cfg.SetTunnelState(mode, "", "")

	// Write PID file safely (never kill unrelated processes on the port).
	_ = config.WriteFileAtomic(cfg.PIDFile, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600)
	defer func() { _ = os.Remove(cfg.PIDFile) }()

	reg := tools.NewRegistry(cfg)
	oauth := security.NewOAuthStore(cfg.OAuthFile)
	tun := tunnel.NewManager(cfg)
	srv := server.New(cfg, reg, oauth, tun)

	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	dashURL := fmt.Sprintf("http://127.0.0.1:%d/", actualPort)
	fmt.Printf("mcp-gate v%s (Go static build)\n", version)
	fmt.Printf("Project:   %s\n", cfg.GetProjectRoot())
	fmt.Printf("Dashboard: %s\n", dashURL)
	fmt.Printf("Local MCP: http://127.0.0.1:%d/mcp/<token> (token stored in %s)\n", actualPort, cfg.TokenFile)
	if jail {
		fmt.Println("WARNING: --dangerously-skip-jail is ON. AI can access the entire filesystem.")
	}
	if sh && raw {
		fmt.Println("WARNING: --allow-raw-shell is ON. Arbitrary /bin/sh -c commands are enabled.")
	} else if sh {
		fmt.Println("Shell:     ON (allowlist mode, no /bin/sh -c)")
	} else {
		fmt.Println("Shell:     OFF (default; toggle in dashboard)")
	}
	fmt.Println("Press Ctrl+C to stop.")

	go func() {
		if err := tun.Start(mode); err != nil {
			fmt.Fprintf(os.Stderr, "Tunnel warning: %v\n", err)
		}
	}()

	if !*noOpen {
		go func() {
			time.Sleep(500 * time.Millisecond)
			openBrowser(dashURL)
		}()
	}

	go func() {
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			fatal(err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh

	fmt.Println("\nShutting down...")
	tun.Stop()
	reg.StopAllJobs()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}

func listenFreePort(start int) (net.Listener, int, error) {
	for i := 0; i <= 20; i++ {
		p := start + i
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			return ln, p, nil
		}
	}
	return nil, 0, fmt.Errorf("no free port found starting at %d", start)
}

func stopPreviousInstance(pidFile string) {
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 || pid == os.Getpid() {
		return
	}
	// On Linux verify cmdline mentions mcp-gate before sending SIGTERM.
	if runtime.GOOS == "linux" {
		cmd, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if err != nil || !strings.Contains(string(cmd), "mcp-gate") {
			return
		}
	}
	if proc, err := os.FindProcess(pid); err == nil {
		_ = proc.Signal(syscall.SIGTERM)
		time.Sleep(250 * time.Millisecond)
	}
}

func openBrowser(url string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("cmd", "/c", "start", "", url).Start()
	case "darwin":
		_ = exec.Command("open", url).Start()
	default:
		_ = exec.Command("xdg-open", url).Start()
	}
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "Error: %v\n", err)
	os.Exit(1)
}
