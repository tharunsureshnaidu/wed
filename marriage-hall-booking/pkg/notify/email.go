package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/smtp"
	"strings"
	"time"
)

// --- SMTP provider ---

type smtpProvider struct {
	host, port, user, pass, from string
}

func (s *smtpProvider) Name() string { return "smtp" }

func (s *smtpProvider) MissingConfig() []string {
	var m []string
	if strings.TrimSpace(s.host) == "" {
		m = append(m, "SMTP_HOST")
	}
	if strings.TrimSpace(s.from) == "" {
		m = append(m, "SMTP_FROM")
	}
	return m
}

func (s *smtpProvider) Live() bool { return len(s.MissingConfig()) == 0 }

func (s *smtpProvider) Send(ctx context.Context, m Message) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
	}
	from := sanitizeSMTPHeader(s.from)
	to := sanitizeSMTPHeader(m.To)
	subject := sanitizeSMTPHeader(m.Subject)
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s",
		from, to, subject, m.Body)
	addr := net.JoinHostPort(s.host, s.port)

	conn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	c, err := smtp.NewClient(conn, s.host)
	if err != nil {
		_ = conn.Close()
		return "", err
	}
	defer c.Close()

	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}); err != nil {
			return "", err
		}
	}
	if s.user != "" {
		if err := c.Auth(smtp.PlainAuth("", s.user, s.pass, s.host)); err != nil {
			return "", err
		}
	}
	if err := c.Mail(from); err != nil {
		return "", err
	}
	if err := c.Rcpt(to); err != nil {
		return "", err
	}
	w, err := c.Data()
	if err != nil {
		return "", err
	}
	if _, err := w.Write([]byte(msg)); err != nil {
		_ = w.Close()
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	return "", c.Quit()
}

// --- SendGrid v3 API provider ---

type sendgridProvider struct {
	apiKey  string
	from    string
	httpc   *http.Client
	baseURL string
}

func (s *sendgridProvider) Name() string { return "sendgrid" }

func (s *sendgridProvider) MissingConfig() []string {
	var m []string
	if strings.TrimSpace(s.apiKey) == "" {
		m = append(m, "SENDGRID_API_KEY")
	}
	if strings.TrimSpace(s.from) == "" {
		m = append(m, "SENDGRID_FROM")
	}
	return m
}

func (s *sendgridProvider) Live() bool { return len(s.MissingConfig()) == 0 }

func (s *sendgridProvider) Send(ctx context.Context, m Message) (string, error) {
	endpoint := s.baseURL
	if endpoint == "" {
		endpoint = "https://api.sendgrid.com/v3/mail/send"
	}
	payload := map[string]any{
		"personalizations": []any{
			map[string]any{
				"to":      []any{map[string]string{"email": sanitizeSMTPHeader(m.To)}},
				"subject": sanitizeSMTPHeader(m.Subject),
			},
		},
		"from": map[string]string{"email": sanitizeSMTPHeader(s.from)},
		"content": []any{
			map[string]string{"type": "text/plain", "value": m.Body},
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
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	req.Header.Set("Content-Type", "application/json")
	_, hdr, err := doWithBody(s.httpc, req, "sendgrid")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(hdr.Get("X-Message-Id")), nil
}
