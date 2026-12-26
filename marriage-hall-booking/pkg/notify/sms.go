package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

// --- Twilio SMS provider ---

type twilioSMSProvider struct {
	sid, token, from string
	httpc            *http.Client
	baseURL          string
}

func (s *twilioSMSProvider) Name() string { return "twilio" }

func (s *twilioSMSProvider) MissingConfig() []string {
	var m []string
	if strings.TrimSpace(s.sid) == "" {
		m = append(m, "TWILIO_SID")
	}
	if strings.TrimSpace(s.token) == "" {
		m = append(m, "TWILIO_TOKEN")
	}
	if strings.TrimSpace(s.from) == "" {
		m = append(m, "TWILIO_FROM")
	}
	return m
}

func (s *twilioSMSProvider) Live() bool { return len(s.MissingConfig()) == 0 }

func (s *twilioSMSProvider) Send(ctx context.Context, m Message) (string, error) {
	endpoint := s.baseURL
	if endpoint == "" {
		endpoint = "https://api.twilio.com/2010-04-01/Accounts/" + s.sid + "/Messages.json"
	}
	form := url.Values{"To": {m.To}, "From": {s.from}, "Body": {m.Body}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(s.sid, s.token)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	body, _, err := doWithBody(s.httpc, req, "twilio")
	if err != nil {
		return "", err
	}
	var parsed struct {
		SID string `json:"sid"`
	}
	_ = json.Unmarshal(body, &parsed)
	return parsed.SID, nil
}

// --- MSG91 SMS provider (India / DLT-ready) ---

type msg91Provider struct {
	authKey    string
	senderID   string
	templateID string
	httpc      *http.Client
	baseURL    string
}

func (s *msg91Provider) Name() string { return "msg91" }

func (s *msg91Provider) MissingConfig() []string {
	var m []string
	if strings.TrimSpace(s.authKey) == "" {
		m = append(m, "MSG91_AUTH_KEY")
	}
	if strings.TrimSpace(s.senderID) == "" {
		m = append(m, "MSG91_SENDER_ID")
	}
	if strings.TrimSpace(s.templateID) == "" {
		m = append(m, "MSG91_TEMPLATE_ID")
	}
	return m
}

func (s *msg91Provider) Live() bool { return len(s.MissingConfig()) == 0 }

func (s *msg91Provider) Send(ctx context.Context, m Message) (string, error) {
	endpoint := s.baseURL
	if endpoint == "" {
		endpoint = "https://control.msg91.com/api/v5/flow/"
	}
	mobile := strings.TrimPrefix(strings.TrimSpace(m.To), "+")
	payload := map[string]any{
		"template_id": s.templateID,
		"sender":      s.senderID,
		"short_url":   "0",
		"recipients": []any{
			map[string]any{
				"mobiles": mobile,
				"message": m.Body,
			},
		},
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("authkey", s.authKey)
	req.Header.Set("Content-Type", "application/json")
	body, _, err := doWithBody(s.httpc, req, "msg91")
	if err != nil {
		return "", err
	}
	var parsed struct {
		RequestID string `json:"request_id"`
	}
	_ = json.Unmarshal(body, &parsed)
	return parsed.RequestID, nil
}
