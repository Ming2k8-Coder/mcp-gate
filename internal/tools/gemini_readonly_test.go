package tools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFetchGeminiBatchRPCAndHelpers(t *testing.T) {
	var gotSameDomain, gotAt, gotRPC string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app":
			_, _ = w.Write([]byte(`<html>"SNlM0e":"test_at_token","cfb2h":"boq_test_bl"</html>`))
		case "/_/BardChatUi/data/batchexecute":
			gotSameDomain = r.Header.Get("X-Same-Domain")
			gotRPC = r.URL.Query().Get("rpcids")
			_ = r.ParseForm()
			gotAt = r.FormValue("at")
			_, _ = w.Write([]byte(`)]}'` + "\n" + `[["wrb.fr","` + gotRPC + `","[]"]]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	cookieFile := filepath.Join(dir, "cookies.json")
	if err := os.WriteFile(cookieFile, []byte(`[{"name":"__Secure-1PSID","value":"v1","domain":".google.com"}]`), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := FetchGeminiChatList(context.Background(), srv.Client(), srv.URL, cookieFile, 10)
	if err != nil {
		t.Fatalf("FetchGeminiChatList: %v", err)
	}
	if gotSameDomain != "1" || gotAt != "test_at_token" || gotRPC != "MaZiqc" {
		t.Fatalf("unexpected request: sameDomain=%q at=%q rpc=%q", gotSameDomain, gotAt, gotRPC)
	}
	if !strings.Contains(out, "MaZiqc") {
		t.Fatalf("unexpected response: %s", out)
	}

	if _, err := FetchGeminiQuotaRaw(context.Background(), srv.Client(), srv.URL, cookieFile); err != nil {
		t.Fatalf("FetchGeminiQuotaRaw: %v", err)
	}
	if gotRPC != "VxUbXb" {
		t.Fatalf("expected VxUbXb, got %q", gotRPC)
	}
}
