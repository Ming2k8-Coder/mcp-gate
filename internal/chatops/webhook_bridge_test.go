package chatops

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWebhookBridgeFormatSignAndSend(t *testing.T) {
	var gotSig, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get("X-Swarm-Signature-256")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	bridge := WebhookBridge{
		Provider: ProviderSlack,
		URL:      srv.URL,
		Secret:   "whsec_test",
		Client:   srv.Client(),
	}
	if err := bridge.Send(context.Background(), Notification{Title: "CI Green", Message: "All tests passed"}); err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	expectedSig := SignPayload("whsec_test", []byte(gotBody))
	if gotSig != expectedSig || !strings.Contains(gotBody, `"text":`) {
		t.Fatalf("unexpected signature or body: sig=%q want=%q body=%q", gotSig, expectedSig, gotBody)
	}

	// Discord and Telegram formatting.
	if b, err := FormatPayload(ProviderDiscord, Notification{Message: "hi"}); err != nil || !strings.Contains(string(b), `"content":"hi"`) {
		t.Fatalf("unexpected discord payload: %q err=%v", b, err)
	}
	if _, err := FormatPayload(ProviderTelegram, Notification{Message: "hi"}); err == nil {
		t.Fatal("expected error when telegram chatId is missing")
	}
	if b, err := FormatPayload(ProviderTelegram, Notification{ChatID: "12345", Message: "hi"}); err != nil || !strings.Contains(string(b), `"chat_id":"12345"`) {
		t.Fatalf("unexpected telegram payload: %q err=%v", b, err)
	}
}
