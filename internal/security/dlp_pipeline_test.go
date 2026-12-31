package security

import (
	"strings"
	"testing"
)

func TestDLPPipelineRedactsSecretsAndRunsCustomPreFilter(t *testing.T) {
	emailFilter, err := NewRegexDLPFilter("email", `[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`, "[EMAIL]")
	if err != nil {
		t.Fatal(err)
	}
	pipe := NewDLPPipeline([]DLPFilter{emailFilter}, nil)

	pre := pipe.ApplyPre("contact admin@example.com please")
	if pre.Redacts != 1 || strings.Contains(pre.Output, "admin@example.com") {
		t.Fatalf("unexpected pre result: %+v", pre)
	}

	raw := "ghp_1234567890abcdefghijklmnop Bearer abcdefghijklmnopqrstuvwx AKIAIOSFODNN7EXAMPLE"
	post := pipe.ApplyPost(raw)
	if post.Redacts != 3 {
		t.Fatalf("expected 3 redactions, got %+v", post)
	}
	for _, leaked := range []string{"ghp_123456", "abcdefghijklmnopqrstuvwx", "AKIAIOSFODNN7EXAMPLE"} {
		if strings.Contains(post.Output, leaked) {
			t.Errorf("secret %q leaked in output: %q", leaked, post.Output)
		}
	}
	if !strings.Contains(post.Output, "[REDACTED_GITHUB_TOKEN]") || !strings.Contains(post.Output, "[REDACTED_AWS_KEY]") {
		t.Fatalf("missing redaction placeholders: %q", post.Output)
	}
}
