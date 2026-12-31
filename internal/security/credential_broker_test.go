package security

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestStripClientCredentials(t *testing.T) {
	h := http.Header{
		"Authorization":       []string{"Bearer client-secret"},
		"Proxy-Authorization": []string{"Basic abc"},
		"Cookie":              []string{"session=xyz"},
		"X-Swarm-Gate-Token":  []string{"tok-123"},
		"X-Swarm-Gate-Admin":  []string{"adm-456"},
		"X-Api-Key":           []string{"key-789"},
		"X-Auth-Token":        []string{"auth-000"},
		"X-Custom-Secret":     []string{"drop-me"},
		"Content-Type":        []string{"application/json"},
		"Accept":              []string{"application/json"},
	}

	StripClientCredentials(h, "X-Custom-Secret")

	for _, forbidden := range append([]string{"X-Custom-Secret"}, DefaultClientCredentialHeaders...) {
		if got := h.Get(forbidden); got != "" {
			t.Errorf("expected header %q to be stripped, got %q", forbidden, got)
		}
	}
	if h.Get("Content-Type") != "application/json" || h.Get("Accept") != "application/json" {
		t.Fatalf("expected non-credential headers preserved, got %v", h)
	}
}

func TestStripClientTokenQuery(t *testing.T) {
	orig, err := url.Parse("https://api.example.com/v1/items?token=secret&access_token=tok2&api_key=k3&page=2")
	if err != nil {
		t.Fatal(err)
	}
	clean := StripClientTokenQuery(orig)
	if clean.Query().Has("token") || clean.Query().Has("access_token") || clean.Query().Has("api_key") {
		t.Fatalf("expected token query params stripped, got %q", clean.RawQuery)
	}
	if clean.Query().Get("page") != "2" {
		t.Fatalf("expected page=2 preserved, got %q", clean.RawQuery)
	}
	if !orig.Query().Has("token") {
		t.Fatal("original URL must not be mutated")
	}
}

func TestCredentialBrokerTransport(t *testing.T) {
	var gotAuth, gotGateToken, gotAdmin, gotCookie, gotQuery string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotGateToken = r.Header.Get("X-Swarm-Gate-Token")
		gotAdmin = r.Header.Get("X-Swarm-Gate-Admin")
		gotCookie = r.Header.Get("Cookie")
		gotQuery = r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	client := &http.Client{
		Transport: &CredentialBrokerTransport{
			Base:         upstream.Client().Transport,
			UpstreamAuth: "Bearer broker-upstream-key",
		},
	}

	req, err := http.NewRequest(http.MethodGet, upstream.URL+"/data?token=client-tok&ok=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer client-tok")
	req.Header.Set("X-Swarm-Gate-Token", "client-gate-tok")
	req.Header.Set("X-Swarm-Gate-Admin", "client-admin-tok")
	req.Header.Set("Cookie", "sid=client-cookie")

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	_ = resp.Body.Close()

	if gotAuth != "Bearer broker-upstream-key" {
		t.Fatalf("expected broker upstream auth, got %q", gotAuth)
	}
	if gotGateToken != "" || gotAdmin != "" || gotCookie != "" {
		t.Fatalf("client credentials leaked upstream: gate=%q admin=%q cookie=%q", gotGateToken, gotAdmin, gotCookie)
	}
	if gotQuery != "ok=1" {
		t.Fatalf("expected query token stripped leaving ok=1, got %q", gotQuery)
	}
	// Original request must stay intact.
	if req.Header.Get("X-Swarm-Gate-Token") != "client-gate-tok" {
		t.Fatal("original request header was mutated")
	}
}
