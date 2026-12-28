package security

import (
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveInProjectAndSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	outFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(outFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveInProject(root, "../outside/secret.txt", false); err == nil {
		t.Fatal("expected traversal to fail")
	}
	if _, err := ResolveInProject(root, outFile, false); err == nil {
		t.Fatal("expected absolute outside path to fail")
	}
	linkPath := filepath.Join(root, "escape")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Skip("symlink unavailable:", err)
	}
	if _, err := ResolveInProject(root, "escape/secret.txt", false); err == nil {
		t.Fatal("expected symlink escape to fail")
	}
	if _, err := ResolveInProject(root, "escape/new-nonexistent.txt", false); err == nil {
		t.Fatal("expected non-existent file through symlink escape to fail")
	}
	okPath, err := ResolveInProject(root, "sub/new.txt", false)
	if err != nil {
		t.Fatalf("expected normal new path to succeed: %v", err)
	}
	if !strings.HasPrefix(okPath, root) {
		t.Fatalf("unexpected resolved path: %s", okPath)
	}
	// skipJail allows outside path
	if _, err := ResolveInProject(root, outFile, true); err != nil {
		t.Fatalf("expected skipJail to allow outside path: %v", err)
	}
}

func TestAssertNotGitInternal(t *testing.T) {
	root := t.TempDir()
	blocked := []string{".git/config", ".git/hooks/pre-commit", ".git/info/attributes", ".gitmodules", ".gitattributes"}
	for _, rel := range blocked {
		abs := filepath.Join(root, rel)
		if err := AssertNotGitInternal(root, abs, false); err == nil {
			t.Fatalf("expected %s to be blocked when raw shell is disabled", rel)
		}
		if err := AssertNotGitInternal(root, abs, true); err != nil {
			t.Fatalf("expected %s to be allowed when raw shell is enabled: %v", rel, err)
		}
	}
	if err := AssertNotGitInternal(root, filepath.Join(root, "src/main.go"), false); err != nil {
		t.Fatalf("unexpected block on normal file: %v", err)
	}
}

func TestIsPrivateAddrAndHost(t *testing.T) {
	priv := []string{"127.0.0.1", "10.0.0.1", "172.16.5.4", "192.168.1.10", "169.254.169.254", "100.64.0.1", "0.0.0.0", "::1", "fe80::1", "fc00::1"}
	for _, ip := range priv {
		addr := netip.MustParseAddr(ip)
		if !IsPrivateAddr(addr) {
			t.Fatalf("expected %s to be private/blocked", ip)
		}
	}
	if IsPrivateAddr(netip.MustParseAddr("93.184.216.34")) {
		t.Fatal("public IP incorrectly flagged as private")
	}
	if !IsPrivateHost("localhost") || !IsPrivateHost("foo.localhost") || !IsPrivateHost("service.local") {
		t.Fatal("local hostnames must be blocked")
	}
}

func TestParseArgvAndAllowlist(t *testing.T) {
	argv, err := ParseArgv(`go test -run "TestFoo Bar" ./...`)
	if err != nil {
		t.Fatal(err)
	}
	if len(argv) != 5 || argv[3] != "TestFoo Bar" {
		t.Fatalf("unexpected argv: %#v", argv)
	}
	badCmds := []string{
		"ls | head",
		"echo hi; id",
		"go version && whoami",
		"echo $(cat /etc/passwd)",
		"echo `id`",
		"cat foo > bar",
	}
	for _, cmd := range badCmds {
		if _, err := ParseArgv(cmd); err == nil {
			t.Fatalf("expected shell metacharacter command to fail: %s", cmd)
		}
	}
	allowed := []string{"go", "git", "rg", "find"}
	if _, _, err := ValidateAllowlistCommand([]string{"/bin/go", "version"}, allowed, true); err == nil {
		t.Fatal("expected explicit path executable to be blocked")
	}
	if _, _, err := ValidateAllowlistCommand([]string{"git", "-c", "core.pager=sh", "status"}, allowed, true); err == nil {
		t.Fatal("expected git -c override to be blocked")
	}
	if _, _, err := ValidateAllowlistCommand([]string{"rg", "--pre=sh", "foo"}, allowed, true); err == nil {
		t.Fatal("expected rg --pre to be blocked")
	}
	if _, _, err := ValidateAllowlistCommand([]string{"find", ".", "-exec", "sh", ";"}, allowed, true); err == nil {
		t.Fatal("expected find -exec to be blocked")
	}
	prog, args, err := ValidateAllowlistCommand([]string{"git", "status"}, allowed, true)
	if err != nil || prog != "git" || args[0] != "--no-pager" {
		t.Fatalf("expected safe git prefix, got %s %v err=%v", prog, args, err)
	}
}

func TestOAuthRequiresMasterTokenApproval(t *testing.T) {
	store := NewOAuthStore("")
	client, _, err := store.RegisterClient("Gemini Web", []string{"https://example.com/cb"}, "none")
	if err != nil {
		t.Fatal(err)
	}
	challenge := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"

	req, err := store.CreateAuthRequest(client.ClientID, "https://example.com/cb", "code", "xyz", challenge, "S256", "mcp", "https://my.tunnel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ApproveAuthRequest(req.ID, "wrong-token", "correct-master-token", false); err == nil {
		t.Fatal("expected wrong master token to be rejected")
	}
	redir, err := store.ApproveAuthRequest(req.ID, "correct-master-token", "correct-master-token", false)
	if err != nil {
		t.Fatalf("expected valid master token approval to succeed: %v", err)
	}
	u, err := url.Parse(redir)
	if err != nil {
		t.Fatal(err)
	}
	code := u.Query().Get("code")
	if code == "" || u.Query().Get("state") != "xyz" {
		t.Fatalf("unexpected redirect: %s", redir)
	}
	// Wrong PKCE verifier fails and consumes single-use code.
	if _, err := store.ExchangeCode(code, client.ClientID, "", "https://example.com/cb", "bad-verifier"); err == nil {
		t.Fatal("expected bad PKCE verifier to fail")
	}
	if _, err := store.ExchangeCode(code, client.ClientID, "", "https://example.com/cb", verifier); err == nil {
		t.Fatal("expected code to be single-use")
	}
	// Full valid flow
	req2, _ := store.CreateAuthRequest(client.ClientID, "https://example.com/cb", "code", "s2", challenge, "S256", "mcp", "https://my.tunnel")
	redir2, _ := store.ApproveAuthRequest(req2.ID, "correct-master-token", "correct-master-token", false)
	u2, _ := url.Parse(redir2)
	toks, err := store.ExchangeCode(u2.Query().Get("code"), client.ClientID, "", "https://example.com/cb", verifier)
	if err != nil {
		t.Fatalf("expected valid token exchange: %v", err)
	}
	access := toks["access_token"].(string)
	if !store.ValidateAccessToken(access) {
		t.Fatal("expected issued access token to validate")
	}
	if !store.RevokeClient(client.ClientID) {
		t.Fatal("expected revoke to return true")
	}
	if store.ValidateAccessToken(access) {
		t.Fatal("expected access token to be invalid after client revoke")
	}
}

func TestIsLocalAdminRequest(t *testing.T) {
	req, _ := http.NewRequest("GET", "http://127.0.0.1:9494/", nil)
	req.Host = "127.0.0.1:9494"
	if !IsLocalAdminRequest(req, 9494) {
		t.Fatal("expected loopback request to be allowed")
	}
	req.Header.Set("Cf-Ray", "12345")
	if IsLocalAdminRequest(req, 9494) {
		t.Fatal("expected proxied request with Cf-Ray to be denied")
	}
	req2, _ := http.NewRequest("GET", "https://abc.trycloudflare.com/", nil)
	req2.Host = "abc.trycloudflare.com"
	if IsLocalAdminRequest(req2, 9494) {
		t.Fatal("expected tunnel host to be denied")
	}
}

func TestOAuthPrunePreservesActiveClientsAndRateLimits(t *testing.T) {
	store := NewOAuthStore("")
	activeClient, _, err := store.RegisterClientFrom("google-ip", "Google", []string{"https://example.com/cb"}, "none")
	if err != nil {
		t.Fatal(err)
	}
	challenge := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	authReq, err := store.CreateAuthRequest(activeClient.ClientID, "https://example.com/cb", "code", "s1", challenge, "S256", "mcp", "https://mcp.ngxc.io.vn")
	if err != nil {
		t.Fatal(err)
	}
	redir, err := store.ApproveAuthRequest(authReq.ID, "master", "master", false)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(redir)
	toks, err := store.ExchangeCode(u.Query().Get("code"), activeClient.ClientID, "", "https://example.com/cb", verifier)
	if err != nil {
		t.Fatal(err)
	}
	access := toks["access_token"].(string)

	// Flood inactive clients from different attacker keys — active client must survive!
	for i := 0; i < 80; i++ {
		key := "attacker-" + string(rune('a'+i%26)) + string(rune('0'+i/26))
		_, _, _ = store.RegisterClientFrom(key, "Spam", []string{"https://spam.example/cb"}, "none")
		// Reset global limiter only in test to simulate spread over multiple minutes.
		store.registerGlobal = newSlidingWindow(60_000, 30)
	}
	if !store.ValidateAccessToken(access) {
		t.Fatal("active client token was evicted by inactive client spam!")
	}
	if store.ClientCount() > maxTotalClients {
		t.Fatalf("client count exceeded cap: %d", store.ClientCount())
	}

	// Per-IP registration rate limit triggers cleanly without affecting another source.
	var limited bool
	for i := 0; i < 15; i++ {
		if _, _, err := store.RegisterClientFrom("same-ip", "Flood", nil, "none"); err != nil && err.Error() == "rate_limited" {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("expected per-source registration rate limit to trigger")
	}
	if _, _, err := store.RegisterClientFrom("legit-ip", "Legit", nil, "none"); err != nil {
		t.Fatalf("expected unrelated source not to be blocked by noisy IP: %v", err)
	}
}
