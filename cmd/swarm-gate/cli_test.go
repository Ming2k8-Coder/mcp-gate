package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseCLIHelpAndVersion(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"--help"}, {"./proj", "--help"}} {
		opts, err := parseCLI(args)
		if err != nil || !opts.ShowHelp {
			t.Fatalf("expected ShowHelp for %v, got opts=%+v err=%v", args, opts, err)
		}
	}
	for _, args := range [][]string{{"-v"}, {"--version"}} {
		opts, err := parseCLI(args)
		if err != nil || !opts.ShowVersion {
			t.Fatalf("expected ShowVersion for %v, got opts=%+v err=%v", args, opts, err)
		}
	}
	var buf bytes.Buffer
	printUsage(&buf)
	out := buf.String()
	for _, want := range []string{"Usage:", "--port", "--tunnel", "--no-tunnel", "--enable-shell", "Examples:", "SWARM_GATE_TOKEN"} {
		if !strings.Contains(out, want) {
			t.Fatalf("usage missing %q:\n%s", want, out)
		}
	}
}

func TestParseCLIFlagsBeforeAndAfterPositional(t *testing.T) {
	opts, err := parseCLI([]string{"./my-proj", "-p", "8080", "--no-tunnel", "--no-open", "--enable-shell", "--allow-raw-shell"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.ProjectDir != "./my-proj" || opts.Port != 8080 || opts.TunnelMode != "none" || !opts.NoOpen || !opts.EnableShell || !opts.AllowRawShell {
		t.Fatalf("unexpected opts: %+v", opts)
	}
	opts2, err := parseCLI([]string{"--port=7070", "--tunnel=cloudflare", "-t", "0123456789abcdef", "--", "-weird-dir"})
	if err != nil {
		t.Fatal(err)
	}
	if opts2.Port != 7070 || opts2.TunnelMode != "cloudflare" || opts2.Token != "0123456789abcdef" || opts2.ProjectDir != "-weird-dir" {
		t.Fatalf("unexpected opts2: %+v", opts2)
	}
}

func TestParseCLIErrors(t *testing.T) {
	badCases := [][]string{
		{"--unknown"},
		{"-p"},
		{"-p", "0"},
		{"-p", "70000"},
		{"-p", "abc"},
		{"--tunnel", "ngrok"},
		{"--no-tunnel", "--tunnel", "cloudflare"},
		{"--allow-raw-shell"},
		{"--token", "0123456789abcdef", "--rotate-token"},
		{"--cf-tunnel", "swarm-gate"},
		{"--cf-tunnel", "swarm-gate", "--no-tunnel", "--public-url", "https://mcp.ngxc.io.vn"},
		{"--public-url", "http://mcp.ngxc.io.vn"},
		{"--public-url", "https://mcp.ngxc.io.vn/mcp"},
		{"dir1", "dir2"},
		{"--no-open=true"},
	}
	for _, args := range badCases {
		if _, err := parseCLI(args); err == nil {
			t.Fatalf("expected error for %v, got nil", args)
		}
	}
	named, err := parseCLI([]string{"--cf-tunnel", "swarm-gate", "--public-url", "https://mcp.ngxc.io.vn/"})
	if err != nil {
		t.Fatalf("expected named tunnel args to pass: %v", err)
	}
	if named.TunnelMode != "cloudflare" || named.PublicURL != "https://mcp.ngxc.io.vn" || named.CloudflareTunnel != "swarm-gate" {
		t.Fatalf("unexpected named tunnel opts: %+v", named)
	}
}

func TestParseCLIAllowRawShellWithEnv(t *testing.T) {
	withShell := func(k string) string {
		if k == "SWARM_GATE_ENABLE_SHELL" {
			return "1"
		}
		return ""
	}
	opts, err := parseCLIWithEnv([]string{"--allow-raw-shell"}, withShell)
	if err != nil {
		t.Fatalf("expected --allow-raw-shell with SWARM_GATE_ENABLE_SHELL=1 to succeed, got: %v", err)
	}
	if !opts.AllowRawShell {
		t.Fatalf("expected AllowRawShell=true, got %+v", opts)
	}
	if _, err := parseCLIWithEnv([]string{"--allow-raw-shell"}, func(string) string { return "" }); err == nil {
		t.Fatalf("expected error without --enable-shell or SWARM_GATE_ENABLE_SHELL=1")
	}
}

func TestParseCLIProjectFlags(t *testing.T) {
	opts, err := parseCLI([]string{"--project", "api=./api", "--project=./web"})
	if err != nil {
		t.Fatal(err)
	}
	if len(opts.Projects) != 2 {
		t.Fatalf("expected 2 projects, got %+v", opts.Projects)
	}
	if opts.Projects[0].Name != "api" || opts.Projects[0].Path != "./api" {
		t.Fatalf("unexpected project[0]: %+v", opts.Projects[0])
	}
	if opts.Projects[1].Name != "" || opts.Projects[1].Path != "./web" {
		t.Fatalf("unexpected project[1]: %+v", opts.Projects[1])
	}
	for _, bad := range [][]string{{"--project"}, {"--project", "api="}, {"--project", "=./api"}, {"--skills-dir"}} {
		if _, err := parseCLI(bad); err == nil {
			t.Fatalf("expected error for %v", bad)
		}
	}
	sOpts, err := parseCLI([]string{"--skills-dir", "~/skills-a", "--skills-dir=/opt/skills-b"})
	if err != nil {
		t.Fatal(err)
	}
	if len(sOpts.SkillsDirs) != 2 || sOpts.SkillsDirs[0] != "~/skills-a" || sOpts.SkillsDirs[1] != "/opt/skills-b" {
		t.Fatalf("unexpected SkillsDirs: %+v", sOpts.SkillsDirs)
	}
}
