package mailer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type sendGridAdapter struct {
	apiKey string
}

func newSendGridAdapter(opts map[string]string) (*sendGridAdapter, error) {
	a := &sendGridAdapter{
		apiKey: opts["api-key"],
	}
	if a.apiKey == "" {
		return nil, fmt.Errorf("sendgrid: api-key is required")
	}
	return a, nil
}

func (a *sendGridAdapter) Type() string { return "sendgrid" }

func (a *sendGridAdapter) Send(msg *EmailMessage) (string, error) {
	payload := a.buildPayload(msg)

	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("sendgrid: marshal: %w", err)
	}

	req, err := http.NewRequest("POST", "https://api.sendgrid.com/v3/mail/send", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("sendgrid: create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("sendgrid: request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		respBody, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("sendgrid: HTTP %d: %s", resp.StatusCode, string(respBody))
	}

	messageID := resp.Header.Get("X-Message-Id")
	return messageID, nil
}

func (a *sendGridAdapter) buildPayload(msg *EmailMessage) map[string]any {
	to := make([]map[string]string, len(msg.To))
	for i, addr := range msg.To {
		to[i] = map[string]string{"email": addr.Address}
		if addr.Name != "" {
			to[i]["name"] = addr.Name
		}
	}

	personalization := map[string]any{"to": to}

	if len(msg.CC) > 0 {
		cc := make([]map[string]string, len(msg.CC))
		for i, addr := range msg.CC {
			cc[i] = map[string]string{"email": addr.Address}
			if addr.Name != "" {
				cc[i]["name"] = addr.Name
			}
		}
		personalization["cc"] = cc
	}

	if len(msg.Headers) > 0 {
		headers := make(map[string]string, len(msg.Headers))
		for _, h := range msg.Headers {
			headers[h.Name] = h.Value
		}
		personalization["headers"] = headers
	}

	content := make([]map[string]string, 0, 2)
	if msg.TextBody != "" {
		content = append(content, map[string]string{
			"type":  "text/plain",
			"value": msg.TextBody,
		})
	}
	if msg.HTMLBody != "" {
		content = append(content, map[string]string{
			"type":  "text/html",
			"value": msg.HTMLBody,
		})
	}

	from := map[string]string{"email": msg.From.Address}
	if msg.From.Name != "" {
		from["name"] = msg.From.Name
	}

	payload := map[string]any{
		"personalizations": []any{personalization},
		"from":             from,
		"subject":          msg.Subject,
		"content":          content,
	}

	if msg.ReplyTo != nil {
		rt := map[string]string{"email": msg.ReplyTo.Address}
		if msg.ReplyTo.Name != "" {
			rt["name"] = msg.ReplyTo.Name
		}
		payload["reply_to"] = rt
	}

	if len(msg.Attachments) > 0 {
		atts := make([]map[string]string, len(msg.Attachments))
		for i, att := range msg.Attachments {
			atts[i] = map[string]string{
				"content":  att.Data,
				"filename": att.Filename,
				"type":     att.MimeType,
			}
		}
		payload["attachments"] = atts
	}

	return payload
}
