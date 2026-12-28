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

func TestFetchGeminiUsageViaCookies(t *testing.T) {
	dir := t.TempDir()
	cookieFile := filepath.Join(dir, "cookies.json")
	if err := os.WriteFile(cookieFile, []byte(`[
		{"name":"SID","value":"s1","domain":".google.com"},
		{"name":"__Secure-1PSID","value":"p1","domain":".google.com"},
		{"name":"unrelated","value":"x","domain":"example.com"}
	]`), 0o600); err != nil {
		t.Fatal(err)
	}

	var gotCookie, gotAT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/usage":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<script>window.WIZ_global_data={"SNlM0e":"test-at-token"};</script>`))
		case r.Method == http.MethodPost && r.URL.Path == "/_/BardChatUi/data/batchexecute":
			gotCookie = r.Header.Get("Cookie")
			_ = r.ParseForm()
			gotAT = r.FormValue("at")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`)]}'\n[["wrb.fr","MaZiqc","ok"]]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	body, err := fetchGeminiUsageViaCookies(context.Background(), srv.Client(), srv.URL, cookieFile)
	if err != nil {
		t.Fatalf("fetchGeminiUsageViaCookies failed: %v", err)
	}
	if !strings.Contains(body, "MaZiqc") {
		t.Fatalf("expected MaZiqc in response, got: %s", body)
	}
	if gotAT != "test-at-token" {
		t.Fatalf("expected at=test-at-token, got %q", gotAT)
	}
	if !strings.Contains(gotCookie, "SID=s1") || strings.Contains(gotCookie, "unrelated=x") {
		t.Fatalf("unexpected cookie header: %q", gotCookie)
	}
}
