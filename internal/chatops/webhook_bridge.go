package chatops

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Provider identifies a supported ChatOps webhook destination.
type Provider string

const (
	ProviderSlack    Provider = "slack"
	ProviderDiscord  Provider = "discord"
	ProviderTelegram Provider = "telegram"
)

// Notification describes an outbound swarm alert message.
type Notification struct {
	Title   string `json:"title"`
	Message string `json:"message"`
	ChatID  string `json:"chatId,omitempty"` // required for Telegram
}

// SignPayload returns the hex-encoded HMAC-SHA256 signature header value ("sha256=<hex>").
func SignPayload(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// FormatPayload renders the provider-specific JSON payload for n.
func FormatPayload(provider Provider, n Notification) ([]byte, error) {
	text := strings.TrimSpace(n.Message)
	if t := strings.TrimSpace(n.Title); t != "" {
		text = fmt.Sprintf("*%s*\n%s", t, text)
	}
	if text == "" {
		return nil, errors.New("notification message is required")
	}
	switch provider {
	case ProviderSlack:
		return json.Marshal(map[string]string{"text": text})
	case ProviderDiscord:
		return json.Marshal(map[string]string{"content": text})
	case ProviderTelegram:
		if strings.TrimSpace(n.ChatID) == "" {
			return nil, errors.New("telegram chatId is required")
		}
		return json.Marshal(map[string]string{
			"chat_id": strings.TrimSpace(n.ChatID),
			"text":    text,
		})
	default:
		return nil, fmt.Errorf("unsupported chatops provider %q", provider)
	}
}

// WebhookBridge dispatches signed HTTP webhook notifications to Slack, Discord, or Telegram.
type WebhookBridge struct {
	Provider Provider
	URL      string
	Secret   string
	Client   *http.Client
}

// Send formats, optionally signs (X-Swarm-Signature-256), and POSTs n to the webhook URL.
func (b WebhookBridge) Send(ctx context.Context, n Notification) error {
	if strings.TrimSpace(b.URL) == "" {
		return errors.New("webhook URL is required")
	}
	body, err := FormatPayload(b.Provider, n)
	if err != nil {
		return err
	}
	client := b.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if b.Secret != "" {
		req.Header.Set("X-Swarm-Signature-256", SignPayload(b.Secret, body))
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook %s returned HTTP %d", b.Provider, resp.StatusCode)
	}
	return nil
}
