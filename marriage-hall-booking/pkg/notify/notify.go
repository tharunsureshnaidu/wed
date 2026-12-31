// Package notify delivers messages across EMAIL, SMS, WHATSAPP, and PUSH using
// independently configurable providers.
//
// Each channel selects its provider and enable/disable flag from environment
// variables. Missing credentials never prevent process startup, and mocked or
// skipped deliveries return explicit DeliveryOutcome values (OutcomeMocked /
// OutcomeSkipped) rather than falsely reporting OutcomeDelivered.
package notify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/logger"
)

type Channel string

const (
	Email    Channel = "EMAIL"
	SMS      Channel = "SMS"
	WhatsApp Channel = "WHATSAPP"
	Push     Channel = "PUSH"
)

// DeliveryOutcome records the factual result of a delivery attempt.
type DeliveryOutcome string

const (
	// OutcomeDelivered means a live vendor provider accepted the message.
	OutcomeDelivered DeliveryOutcome = "DELIVERED"
	// OutcomeMocked means a development-mode mock provider handled the send.
	// Callers must never mark a MOCKED attempt as SENT/DELIVERED.
	OutcomeMocked DeliveryOutcome = "MOCKED"
	// OutcomeSkipped means delivery did not happen (channel disabled, missing
	// credentials, opted-out preference, or no registered devices).
	OutcomeSkipped DeliveryOutcome = "SKIPPED"
)

func (o DeliveryOutcome) IsDelivered() bool {
	return o == OutcomeDelivered
}

// ErrNotDelivered is returned by Send when a message was mocked or skipped
// rather than delivered to a live upstream provider.
var ErrNotDelivered = errors.New("notification not delivered to live provider")

// Message is what a Sender delivers. Subject is ignored by SMS and WhatsApp.
type Message struct {
	To      string
	Subject string
	Body    string
	// Data is push-only: key/value hints the mobile app reads to open the
	// right screen when the notification is tapped.
	Data map[string]string
}

type SendResult struct {
	Outcome    DeliveryOutcome
	Provider   string
	ExternalID string
	Reason     string
}

type ProviderDescriptor struct {
	Channel       Channel
	Provider      string
	Enabled       bool
	Mock          bool
	Live          bool
	MissingConfig []string
}

type Sender interface {
	Deliver(ctx context.Context, m Message) (SendResult, error)
	Send(ctx context.Context, m Message) error
	Live() bool
	Descriptor() ProviderDescriptor
}

type provider interface {
	Name() string
	Live() bool
	MissingConfig() []string
	Send(ctx context.Context, m Message) (externalID string, err error)
}

type Senders map[Channel]Sender

type configuredSender struct {
	channel      Channel
	providerName string
	enabled      bool
	mock         bool
	backend      provider
}

func (s *configuredSender) Descriptor() ProviderDescriptor {
	var missing []string
	if s.backend != nil && !s.mock && s.enabled {
		missing = s.backend.MissingConfig()
	}
	return ProviderDescriptor{
		Channel:       s.channel,
		Provider:      s.providerName,
		Enabled:       s.enabled,
		Mock:          s.mock,
		Live:          s.Live(),
		MissingConfig: missing,
	}
}

func (s *configuredSender) Live() bool {
	return s.enabled && !s.mock && s.backend != nil && s.backend.Live()
}

func (s *configuredSender) Deliver(ctx context.Context, m Message) (SendResult, error) {
	if !s.enabled || s.providerName == "disabled" {
		logger.Info("notify: skipped (channel disabled)",
			"channel", string(s.channel), "provider", s.providerName, "to", m.To)
		return SendResult{
			Outcome:  OutcomeSkipped,
			Provider: s.providerName,
			Reason:   "channel_disabled",
		}, nil
	}
	if s.mock {
		logger.Info("notify: [MOCK] simulated delivery (not sent to real user)",
			"channel", string(s.channel), "provider", s.providerName, "to", m.To,
			"subject", m.Subject, "body", truncate(m.Body, 120))
		return SendResult{
			Outcome:  OutcomeMocked,
			Provider: "mock",
			Reason:   "mock_provider",
		}, nil
	}
	if s.backend == nil {
		return SendResult{
			Outcome:  OutcomeSkipped,
			Provider: s.providerName,
			Reason:   "unknown_provider:" + s.providerName,
		}, nil
	}
	if !s.backend.Live() {
		reason := "missing_credentials"
		if missing := s.backend.MissingConfig(); len(missing) > 0 {
			reason = "missing_credentials:" + strings.Join(missing, ",")
		}
		logger.Warn("notify: skipped (missing provider credentials)",
			"channel", string(s.channel), "provider", s.backend.Name(), "to", m.To, "reason", reason)
		return SendResult{
			Outcome:  OutcomeSkipped,
			Provider: s.backend.Name(),
			Reason:   reason,
		}, nil
	}

	extID, err := s.backend.Send(ctx, m)
	if err != nil {
		return SendResult{}, err
	}
	return SendResult{
		Outcome:    OutcomeDelivered,
		Provider:   s.backend.Name(),
		ExternalID: extID,
	}, nil
}

func (s *configuredSender) Send(ctx context.Context, m Message) error {
	res, err := s.Deliver(ctx, m)
	if err != nil {
		return err
	}
	if !res.Outcome.IsDelivered() {
		return fmt.Errorf("%w: outcome=%s provider=%s reason=%s",
			ErrNotDelivered, res.Outcome, res.Provider, res.Reason)
	}
	return nil
}

// FromEnv builds independent provider-backed senders for all four channels.
// Missing credentials never return an error and never block process startup.
func FromEnv(httpc *http.Client) Senders {
	if httpc == nil {
		httpc = &http.Client{Timeout: 15 * time.Second}
	}
	isProd := strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production")
	globalMock := !isProd && envBool("NOTIFY_MOCK_MODE", false)

	return Senders{
		Email:    buildEmailSender(httpc, globalMock, isProd),
		SMS:      buildSMSSender(httpc, globalMock, isProd),
		WhatsApp: buildWhatsAppSender(httpc, globalMock, isProd),
		Push:     buildPushSender(httpc, globalMock, isProd),
	}
}

func buildConfiguredSender(
	channel Channel,
	enabledKey string,
	providerKey string,
	defaultProvider string,
	globalMock bool,
	isProd bool,
	resolve func(name string) provider,
) Sender {
	enabled := envBool(enabledKey, true)
	provName := strings.ToLower(strings.TrimSpace(envOr(providerKey, defaultProvider)))
	if provName == "" {
		provName = defaultProvider
	}
	if provName == "disabled" || provName == "none" || provName == "off" {
		return &configuredSender{
			channel:      channel,
			providerName: "disabled",
			enabled:      false,
		}
	}
	isMock := provName == "mock" || (globalMock && enabled)
	if isMock && isProd && provName == "mock" {
		// Even if misconfigured in prod, mock stays explicit OutcomeMocked (never DELIVERED).
		logger.Warn("notify: mock provider selected while APP_ENV=production", "channel", string(channel))
	}
	if isMock {
		return &configuredSender{
			channel:      channel,
			providerName: "mock",
			enabled:      enabled,
			mock:         true,
		}
	}
	return &configuredSender{
		channel:      channel,
		providerName: provName,
		enabled:      enabled,
		backend:      resolve(provName),
	}
}

func buildEmailSender(httpc *http.Client, globalMock, isProd bool) Sender {
	return buildConfiguredSender(Email, "NOTIFY_EMAIL_ENABLED", "NOTIFY_EMAIL_PROVIDER", "smtp", globalMock, isProd,
		func(name string) provider {
			switch name {
			case "sendgrid":
				from := envOr("SENDGRID_FROM", os.Getenv("SMTP_FROM"))
				return &sendgridProvider{apiKey: os.Getenv("SENDGRID_API_KEY"), from: from, httpc: httpc}
			case "smtp":
				return &smtpProvider{
					host: os.Getenv("SMTP_HOST"),
					port: envOr("SMTP_PORT", "587"),
					user: os.Getenv("SMTP_USER"),
					pass: os.Getenv("SMTP_PASS"),
					from: envOr("SMTP_FROM", os.Getenv("SMTP_USER")),
				}
			default:
				return nil
			}
		},
	)
}

func buildSMSSender(httpc *http.Client, globalMock, isProd bool) Sender {
	return buildConfiguredSender(SMS, "NOTIFY_SMS_ENABLED", "NOTIFY_SMS_PROVIDER", "twilio", globalMock, isProd,
		func(name string) provider {
			switch name {
			case "msg91":
				return &msg91Provider{
					authKey:    os.Getenv("MSG91_AUTH_KEY"),
					senderID:   os.Getenv("MSG91_SENDER_ID"),
					templateID: os.Getenv("MSG91_TEMPLATE_ID"),
					httpc:      httpc,
				}
			case "twilio":
				return &twilioSMSProvider{
					sid:   os.Getenv("TWILIO_SID"),
					token: os.Getenv("TWILIO_TOKEN"),
					from:  os.Getenv("TWILIO_FROM"),
					httpc: httpc,
				}
			default:
				return nil
			}
		},
	)
}

func buildWhatsAppSender(httpc *http.Client, globalMock, isProd bool) Sender {
	return buildConfiguredSender(WhatsApp, "NOTIFY_WHATSAPP_ENABLED", "NOTIFY_WHATSAPP_PROVIDER", "meta", globalMock, isProd,
		func(name string) provider {
			switch name {
			case "twilio":
				return &twilioWhatsAppProvider{
					sid:   os.Getenv("TWILIO_SID"),
					token: os.Getenv("TWILIO_TOKEN"),
					from:  envOr("TWILIO_WHATSAPP_FROM", os.Getenv("TWILIO_FROM")),
					httpc: httpc,
				}
			case "meta":
				return &metaWhatsAppProvider{
					phoneID:  os.Getenv("WHATSAPP_PHONE_ID"),
					token:    os.Getenv("WHATSAPP_TOKEN"),
					template: os.Getenv("WHATSAPP_TEMPLATE"),
					lang:     envOr("WHATSAPP_LANG", "en_US"),
					httpc:    httpc,
				}
			default:
				return nil
			}
		},
	)
}

func buildPushSender(httpc *http.Client, globalMock, isProd bool) Sender {
	return buildConfiguredSender(Push, "NOTIFY_PUSH_ENABLED", "NOTIFY_PUSH_PROVIDER", "fcm", globalMock, isProd,
		func(name string) provider {
			switch name {
			case "fcm":
				return &fcmSender{
					projectID: os.Getenv("FCM_PROJECT_ID"),
					credsFile: os.Getenv("FCM_CREDENTIALS_FILE"),
					httpc:     httpc,
				}
			default:
				return nil
			}
		},
	)
}

func envOr(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}

func envBool(k string, fallback bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(k)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func truncate(s string, n int) string {
	s = strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}

func sanitizeSMTPHeader(v string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(strings.TrimSpace(v))
}

// do sends an HTTP request and returns the raw response body alongside a typed
// vendor error if non-2xx so upstream IDs can be recorded for delivery tracking.
func doWithBody(c *http.Client, req *http.Request, vendor string) ([]byte, http.Header, error) {
	resp, err := c.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return buf.Bytes(), resp.Header, nil
	}
	return nil, resp.Header, fmt.Errorf("%s: %s: %s", vendor, resp.Status, truncate(buf.String(), 200))
}

func do(c *http.Client, req *http.Request, vendor string) error {
	_, _, err := doWithBody(c, req, vendor)
	return err
}
