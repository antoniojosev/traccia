// Package notify delivers short plain-text messages to where people already
// look: a Telegram chat or any webhook that accepts {"text": "..."}
// (Slack-compatible).
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/antoniojosev/traccia/internal/ports"
)

const telegramAPI = "https://api.telegram.org"

type poster struct {
	name   string
	url    string
	fields map[string]string
	client *http.Client
}

// New returns nil when no channel is configured. Telegram wins if both are.
func New(webhookURL, telegramToken, telegramChat string) ports.Notifier {
	client := &http.Client{Timeout: 10 * time.Second}
	switch {
	case telegramToken != "" && telegramChat != "":
		return &poster{name: "telegram", url: telegramAPI + "/bot" + telegramToken + "/sendMessage", fields: map[string]string{"chat_id": telegramChat}, client: client}
	case webhookURL != "":
		return &poster{name: "webhook", url: webhookURL, client: client}
	default:
		return nil
	}
}

func (p *poster) Notify(ctx context.Context, text string) error {
	body := map[string]string{"text": text}
	for k, v := range p.fields {
		body[k] = v
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("%s: invalid address", p.name)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := p.client.Do(req)
	if err != nil {
		// url.Error prints the address, which carries the credential.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("%s: %w", p.name, err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("%s: answered %s", p.name, res.Status)
	}
	return nil
}
