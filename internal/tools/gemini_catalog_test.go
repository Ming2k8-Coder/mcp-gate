package tools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestParseGeminiCatalogRPCs(t *testing.T) {
	// otAQ7b wrapped in batchexecute envelope.
	otRaw := `)]}'\n[["wrb.fr","otAQ7b","[[\"auto\",\"Auto\",\"Balanced\"],[\"helium\",\"Helium\",\"Fast\"],[\"neon\",\"Neon\",\"Reasoning\"]]"]]`
	models, err := ParseOtAQ7bModels(otRaw)
	if err != nil {
		t.Fatalf("ParseOtAQ7bModels failed: %v", err)
	}
	if len(models) != 3 || models[0].ID != "auto" || models[1].ID != "helium" || models[2].ID != "neon" {
		t.Fatalf("unexpected models: %+v", models)
	}

	// ESY5D capabilities & extensions.
	esyRaw := `{"flags":{"deep_research":true,"canvas":false},"extensions":["google_workspace","youtube"]}`
	caps, err := ParseESY5DCapabilities(esyRaw)
	if err != nil {
		t.Fatalf("ParseESY5DCapabilities failed: %v", err)
	}
	if !caps.Flags["deep_research"] || caps.Flags["canvas"] {
		t.Fatalf("unexpected flags: %+v", caps.Flags)
	}
	wantExts := []string{"google_workspace", "youtube"}
	if !reflect.DeepEqual(caps.Extensions, wantExts) {
		t.Fatalf("extensions=%v, want %v", caps.Extensions, wantExts)
	}

	// CNgdBe custom Gems catalog.
	gemRaw := `[["gem_coder","Go Expert","Systems Go helper"],["gem_rev","PR Critic","Strict reviewer"]]`
	gems, err := ParseCNgdBeGems(gemRaw)
	if err != nil {
		t.Fatalf("ParseCNgdBeGems failed: %v", err)
	}
	if len(gems) != 2 || gems[0].ID != "gem_coder" || gems[1].Name != "PR Critic" {
		t.Fatalf("unexpected gems: %+v", gems)
	}
}

func TestParseL5adheAndGraphQLProbe(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

	okProbe := ParseL5adheHealth(http.StatusOK, `["pro_tier","active"]`, now)
	if !okProbe.Healthy || okProbe.Tier != "pro" {
		t.Fatalf("expected healthy pro tier, got %+v", okProbe)
	}
	authProbe := ParseL5adheHealth(http.StatusUnauthorized, "", now)
	if authProbe.Healthy || authProbe.Reason != "auth_expired" {
		t.Fatalf("expected auth_expired, got %+v", authProbe)
	}
	rlProbe := ParseL5adheHealth(http.StatusTooManyRequests, "", now)
	if rlProbe.Healthy || rlProbe.Reason != "rate_limited" {
		t.Fatalf("expected rate_limited, got %+v", rlProbe)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"__typename":"Query"}}`))
	}))
	defer srv.Close()

	res, err := ProbeGeminiGraphQLEndpoint(context.Background(), srv.Client(), srv.URL, "", "")
	if err != nil {
		t.Fatalf("ProbeGeminiGraphQLEndpoint failed: %v", err)
	}
	if !res.Reachable || !res.HasData || res.HasErrors || res.StatusCode != http.StatusOK {
		t.Fatalf("unexpected graphql probe result: %+v", res)
	}
}

func TestGeminiCatalogReviewRegressions(t *testing.T) {
	now := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)

	// 1. L5adhe free payload containing "pro" substring ("profile_active", "promo") stays "free".
	for _, raw := range []string{`["free","profile_active"]`, `["promo","product_ok"]`} {
		p := ParseL5adheHealth(http.StatusOK, raw, now)
		if !p.Healthy || p.Tier != "free" {
			t.Fatalf("payload %s: expected healthy free tier, got %+v", raw, p)
		}
	}

	// 2. otAQ7b must not invent "auto" from "Automatic routing" when structured walk found models.
	otAutoTrap := `[["helium","Helium","Fast"],["neon","Neon","Automatic routing"]]`
	models, err := ParseOtAQ7bModels(otAutoTrap)
	if err != nil {
		t.Fatalf("ParseOtAQ7bModels failed: %v", err)
	}
	if len(models) != 2 || models[0].ID != "helium" || models[1].ID != "neon" {
		t.Fatalf("expected only helium & neon, got %+v", models)
	}

	// 3. ESY5D duplicate nested keys resolve deterministically (sorted key order: groupB wins).
	dupESY := `{"groupA":{"canvas":true},"groupB":{"canvas":false}}`
	for i := 0; i < 20; i++ {
		caps, err := ParseESY5DCapabilities(dupESY)
		if err != nil {
			t.Fatalf("ParseESY5DCapabilities failed: %v", err)
		}
		if caps.Flags["canvas"] {
			t.Fatalf("run %d: expected deterministic canvas=false, got true", i)
		}
	}

	// 4. Missing wrb.fr / non-JSON payload returns error for all parsers.
	if _, err := ParseOtAQ7bModels("not-json"); err == nil {
		t.Fatal("expected error for missing otAQ7b payload")
	}
	if _, err := ParseESY5DCapabilities("not-json"); err == nil {
		t.Fatal("expected error for missing ESY5D payload")
	}
	if _, err := ParseCNgdBeGems("not-json"); err == nil {
		t.Fatal("expected error for missing CNgdBe payload")
	}
	if p := ParseL5adheHealth(http.StatusOK, "not-json", now); p.Healthy || p.Reason != "missing_L5adhe_payload" {
		t.Fatalf("expected missing_L5adhe_payload, got %+v", p)
	}

	// 5. GraphQL probe: 401 -> Reachable=false; >256 KiB -> Truncated=true + error.
	srv401 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv401.Close()
	r401, err := ProbeGeminiGraphQLEndpoint(context.Background(), srv401.Client(), srv401.URL, "", "")
	if err != nil {
		t.Fatalf("unexpected error on 401 probe: %v", err)
	}
	if r401.Reachable || r401.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected Reachable=false for 401, got %+v", r401)
	}

	bigBody := make([]byte, 256*1024+16)
	for i := range bigBody {
		bigBody[i] = 'a'
	}
	srvBig := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bigBody)
	}))
	defer srvBig.Close()
	rBig, err := ProbeGeminiGraphQLEndpoint(context.Background(), srvBig.Client(), srvBig.URL, "", "")
	if err == nil || !rBig.Truncated {
		t.Fatalf("expected truncation error and Truncated=true, got err=%v res=%+v", err, rBig)
	}
}
