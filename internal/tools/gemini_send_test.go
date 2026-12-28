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

func TestSendGeminiMessage(t *testing.T) {
	cookieFile := filepath.Join(t.TempDir(), "cookies.json")
	if err := os.WriteFile(cookieFile, []byte(`[
		{"name":"SID","value":"s1","domain":".google.com"},
		{"name":"__Secure-1PSID","value":"p1","domain":"gemini.google.com"}
	]`), 0o600); err != nil {
		t.Fatal(err)
	}

	var gotBL, gotAT, gotSameDomain, gotFReq string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/app":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"SNlM0e":"at-123","cfb2h":"boq_assistant-bard-web-server_2026"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/_/BardChatUi/data/assistant.lamda.BardFrontendService/StreamGenerate":
			gotBL = r.URL.Query().Get("bl")
			gotSameDomain = r.Header.Get("X-Same-Domain")
			_ = r.ParseForm()
			gotAT = r.FormValue("at")
			gotFReq = r.FormValue("f.req")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`)]}'\n[["wrb.fr",null,"ok"]]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	resp, err := sendGeminiMessage(context.Background(), srv.Client(), srv.URL, cookieFile, "9ca34848a82a95da", "hello leader")
	if err != nil {
		t.Fatalf("sendGeminiMessage failed: %v", err)
	}
	if !strings.Contains(resp, "wrb.fr") {
		t.Fatalf("unexpected response: %s", resp)
	}
	if gotAT != "at-123" || gotBL != "boq_assistant-bard-web-server_2026" || gotSameDomain != "1" {
		t.Fatalf("unexpected request meta: at=%q bl=%q sameDomain=%q", gotAT, gotBL, gotSameDomain)
	}
	if !strings.Contains(gotFReq, "c_9ca34848a82a95da") || !strings.Contains(gotFReq, "hello leader") {
		t.Fatalf("unexpected f.req: %s", gotFReq)
	}

	// Spawn a new agent conversation (empty convID + role prompt).
	if _, err := spawnGeminiAgent(context.Background(), srv.Client(), srv.URL, cookieFile, "fe-2", "fix navbar"); err != nil {
		t.Fatalf("spawnGeminiAgent failed: %v", err)
	}
	if !strings.Contains(gotFReq, "fe-2") || !strings.Contains(gotFReq, "role: fe") || !strings.Contains(gotFReq, "fix navbar") {
		t.Fatalf("unexpected spawn f.req: %s", gotFReq)
	}
}
