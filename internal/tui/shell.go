package tui

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
)

const (
	ansiReset = "\x1b[0m"
	ansiBold  = "\x1b[1m"
	ansiDim   = "\x1b[2m"
	ansiCyan  = "\x1b[36m"
	ansiRed   = "\x1b[31m"
	ansiGreen = "\x1b[32m"
)

// ShellConfig configures the zero-dependency ANSI interactive TUI shell.
type ShellConfig struct {
	Banner  string
	Prompt  string
	NoColor bool
	Exec    func(ctx context.Context, line string) (string, error)
}

// Shell renders a Claude-Code / agy-cli style interactive REPL over any io.Reader/io.Writer
// with zero external dependencies.
type Shell struct {
	cfg ShellConfig
}

// NewShell constructs a Shell with sensible defaults.
func NewShell(cfg ShellConfig) *Shell {
	if strings.TrimSpace(cfg.Prompt) == "" {
		cfg.Prompt = "swarm> "
	}
	if strings.TrimSpace(cfg.Banner) == "" {
		cfg.Banner = "swarm-gate interactive shell (type /help for commands, /quit to exit)"
	}
	return &Shell{cfg: cfg}
}

func (s *Shell) style(code, text string) string {
	if s.cfg.NoColor {
		return text
	}
	return code + text + ansiReset
}

// Run starts the interactive shell loop until EOF, ctx cancellation, /quit, or /exit.
func (s *Shell) Run(ctx context.Context, in io.Reader, out io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, err := fmt.Fprintln(out, s.style(ansiBold+ansiCyan, s.cfg.Banner)); err != nil {
		return err
	}
	reader := bufio.NewReader(in)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := fmt.Fprint(out, s.style(ansiCyan, s.cfg.Prompt)); err != nil {
			return err
		}
		raw, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return err
		}
		line := strings.TrimSpace(raw)
		if line != "" {
			switch strings.ToLower(line) {
			case "/quit", "/exit":
				_, _ = fmt.Fprintln(out, s.style(ansiDim, "bye"))
				return nil
			case "/help":
				_, _ = fmt.Fprintln(out, "Commands: /board /workers /accounts /spawn /pause /reap /local /cost /help /quit")
			default:
				if s.cfg.Exec != nil {
					res, execErr := s.cfg.Exec(ctx, line)
					if execErr != nil {
						_, _ = fmt.Fprintln(out, s.style(ansiRed, "error: "+execErr.Error()))
					} else if res != "" {
						_, _ = fmt.Fprintln(out, s.style(ansiGreen, res))
					}
				}
			}
		}
		if err == io.EOF {
			return nil
		}
	}
}
