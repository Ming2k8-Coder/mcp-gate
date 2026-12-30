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
