package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

// --- Meta WhatsApp Cloud API provider ---

type metaWhatsAppProvider struct {
	phoneID, token, template, lang string
	httpc                          *http.Client
	baseURL                        string
}

func (s *metaWhatsAppProvider) Name() string { return "meta_whatsapp" }

func (s *metaWhatsAppProvider) MissingConfig() []string {
	var m []string
	if strings.TrimSpace(s.phoneID) == "" {
		m = append(m, "WHATSAPP_PHONE_ID")
	}
	if strings.TrimSpace(s.token) == "" {
		m = append(m, "WHATSAPP_TOKEN")
	}
	return m
}

func (s *metaWhatsAppProvider) Live() bool { return len(s.MissingConfig()) == 0 }

func (s *metaWhatsAppProvider) Send(ctx context.Context, m Message) (string, error) {
	var payload map[string]any
	if s.template != "" {
		payload = map[string]any{
			"messaging_product": "whatsapp", "to": m.To, "type": "template",
			"template": map[string]any{
				"name":     s.template,
				"language": map[string]any{"code": s.lang},
				"components": []any{map[string]any{
					"type":       "body",
					"parameters": []any{map[string]any{"type": "text", "text": m.Body}},
				}},
			},
		}
	} else {
		payload = map[string]any{
			"messaging_product": "whatsapp", "to": m.To, "type": "text",
			"text": map[string]any{"body": m.Body},
		}
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	endpoint := s.baseURL
	if endpoint == "" {
		endpoint = "https://graph.facebook.com/v21.0/" + s.phoneID + "/messages"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Content-Type", "application/json")
	body, _, err := doWithBody(s.httpc, req, "whatsapp")
	if err != nil {
		return "", err
	}
	var parsed struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(body, &parsed)
	if len(parsed.Messages) > 0 {
		return parsed.Messages[0].ID, nil
	}
	return "", nil
}

// --- Twilio WhatsApp provider ---

type twilioWhatsAppProvider struct {
	sid, token, from string
	httpc            *http.Client
	baseURL          string
}

func (s *twilioWhatsAppProvider) Name() string { return "twilio_whatsapp" }

func (s *twilioWhatsAppProvider) MissingConfig() []string {
	var m []string
	if strings.TrimSpace(s.sid) == "" {
		m = append(m, "TWILIO_SID")
	}
	if strings.TrimSpace(s.token) == "" {
		m = append(m, "TWILIO_TOKEN")
	}
	if strings.TrimSpace(s.from) == "" {
		m = append(m, "TWILIO_WHATSAPP_FROM")
	}
	return m
}

func (s *twilioWhatsAppProvider) Live() bool { return len(s.MissingConfig()) == 0 }

func (s *twilioWhatsAppProvider) Send(ctx context.Context, m Message) (string, error) {
	endpoint := s.baseURL
	if endpoint == "" {
		endpoint = "https://api.twilio.com/2010-04-01/Accounts/" + s.sid + "/Messages.json"
	}
	ensureWA := func(num string) string {
		trimmed := strings.TrimSpace(num)
		if strings.HasPrefix(trimmed, "whatsapp:") {
			return trimmed
		}
		return "whatsapp:" + trimmed
	}
	form := url.Values{
		"To":   {ensureWA(m.To)},
		"From": {ensureWA(s.from)},
		"Body": {m.Body},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(s.sid, s.token)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	body, _, err := doWithBody(s.httpc, req, "twilio_whatsapp")
	if err != nil {
		return "", err
	}
	var parsed struct {
		SID string `json:"sid"`
	}
	_ = json.Unmarshal(body, &parsed)
	return parsed.SID, nil
}
