package notify

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/oauth2"
)

// Unconfigured channels must never prevent startup and must report
// OutcomeSkipped (never OutcomeDelivered) so skipped sends are never marked SENT.
func TestUnconfiguredProvidersReportSkippedAndNeverDelivered(t *testing.T) {
	senders := Senders{
		Email:    &configuredSender{channel: Email, providerName: "smtp", enabled: true, backend: &smtpProvider{}},
		SMS:      &configuredSender{channel: SMS, providerName: "twilio", enabled: true, backend: &twilioSMSProvider{}},
		WhatsApp: &configuredSender{channel: WhatsApp, providerName: "meta", enabled: true, backend: &metaWhatsAppProvider{}},
		Push:     &configuredSender{channel: Push, providerName: "fcm", enabled: true, backend: &fcmSender{}},
	}
	for ch, s := range senders {
		t.Run(string(ch), func(t *testing.T) {
			if s.Live() {
				t.Fatal("Live() must be false without credentials")
			}
			res, err := s.Deliver(context.Background(), Message{To: "x", Body: "y"})
			if err != nil {
				t.Fatalf("unexpected error for unconfigured channel: %v", err)
			}
			if res.Outcome != OutcomeSkipped || res.Outcome.IsDelivered() {
				t.Fatalf("expected OutcomeSkipped (not delivered), got %+v", res)
			}
			if !errors.Is(s.Send(context.Background(), Message{To: "x", Body: "y"}), ErrNotDelivered) {
				t.Fatal("Send() must return ErrNotDelivered when skipped")
			}
		})
	}
}

func TestMockProviderNeverReportsDelivered(t *testing.T) {
	t.Setenv("NOTIFY_EMAIL_PROVIDER", "mock")
	t.Setenv("NOTIFY_SMS_PROVIDER", "mock")
	t.Setenv("NOTIFY_WHATSAPP_PROVIDER", "mock")
	t.Setenv("NOTIFY_PUSH_PROVIDER", "mock")

	senders := FromEnv(nil)
	for _, ch := range []Channel{Email, SMS, WhatsApp, Push} {
		s := senders[ch]
		if s.Live() {
			t.Fatalf("%s: mock provider must not report Live()=true", ch)
		}
		if !s.Descriptor().Mock {
			t.Fatalf("%s: expected Descriptor().Mock=true", ch)
		}
		res, err := s.Deliver(context.Background(), Message{To: "user@example.com", Subject: "Hi", Body: "Hello"})
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", ch, err)
		}
		if res.Outcome != OutcomeMocked || res.Outcome.IsDelivered() {
			t.Fatalf("%s: expected OutcomeMocked (never delivered), got %+v", ch, res)
		}
		if !errors.Is(s.Send(context.Background(), Message{To: "x", Body: "y"}), ErrNotDelivered) {
			t.Fatalf("%s: Send() must return ErrNotDelivered for mock provider", ch)
		}
	}
}

func TestChannelEnableDisableOverridesCredentials(t *testing.T) {
	t.Setenv("NOTIFY_SMS_ENABLED", "false")
	t.Setenv("NOTIFY_SMS_PROVIDER", "twilio")
	t.Setenv("TWILIO_SID", "AC123")
	t.Setenv("TWILIO_TOKEN", "tok123")
	t.Setenv("TWILIO_FROM", "+15550001")

	t.Setenv("NOTIFY_WHATSAPP_ENABLED", "true")
	t.Setenv("NOTIFY_WHATSAPP_PROVIDER", "disabled")
	t.Setenv("WHATSAPP_PHONE_ID", "123")
	t.Setenv("WHATSAPP_TOKEN", "wa_tok")

	senders := FromEnv(nil)
	for _, ch := range []Channel{SMS, WhatsApp} {
		s := senders[ch]
		if s.Live() {
			t.Fatalf("%s: disabled channel must report Live()=false", ch)
		}
		res, err := s.Deliver(context.Background(), Message{To: "+919999999999", Body: "test"})
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", ch, err)
		}
		if res.Outcome != OutcomeSkipped || res.Reason != "channel_disabled" {
			t.Fatalf("%s: expected skipped/channel_disabled, got %+v", ch, res)
		}
	}
}

func TestGlobalMockModeIgnoredInProduction(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("NOTIFY_MOCK_MODE", "true")
	t.Setenv("NOTIFY_EMAIL_PROVIDER", "smtp")

	senders := FromEnv(nil)
	if senders[Email].Descriptor().Mock {
		t.Fatal("global NOTIFY_MOCK_MODE must not activate mock mode when APP_ENV=production")
	}
}

func TestLiveRequiresAllCredentials(t *testing.T) {
	if (&twilioSMSProvider{sid: "a", token: "b"}).Live() {
		t.Error("twilio SMS Live() without From")
	}
	if !(&twilioSMSProvider{sid: "a", token: "b", from: "+1"}).Live() {
		t.Error("twilio SMS not Live() with full credentials")
	}
	if (&smtpProvider{host: "smtp.x"}).Live() {
		t.Error("smtp Live() without From")
	}
	if !(&sendgridProvider{apiKey: "sg-key", from: "noreply@apnavenues.com"}).Live() {
		t.Error("sendgrid not Live() with credentials")
	}
	if !(&msg91Provider{authKey: "k", senderID: "APNAVN", templateID: "tpl1"}).Live() {
		t.Error("msg91 not Live() with credentials")
	}
	if !(&metaWhatsAppProvider{phoneID: "1", token: "t"}).Live() {
		t.Error("meta whatsapp not Live() with credentials")
	}
	if (&twilioWhatsAppProvider{sid: "a", token: "b"}).Live() {
		t.Error("twilio whatsapp Live() without From")
	}
}

func TestProviderSendReturnsExternalIDs(t *testing.T) {
	t.Run("sendgrid captures X-Message-Id", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Message-Id", "sg-msg-42")
			w.WriteHeader(http.StatusAccepted)
		}))
		defer srv.Close()

		s := &configuredSender{
			channel:      Email,
			providerName: "sendgrid",
			enabled:      true,
			backend:      &sendgridProvider{apiKey: "k", from: "a@b.com", httpc: srv.Client(), baseURL: srv.URL},
		}
		res, err := s.Deliver(context.Background(), Message{To: "u@b.com", Subject: "Hi", Body: "Test"})
		if err != nil || res.Outcome != OutcomeDelivered || res.ExternalID != "sg-msg-42" || res.Provider != "sendgrid" {
			t.Fatalf("unexpected result: res=%+v err=%v", res, err)
		}
	})

	t.Run("twilio SMS captures sid", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"sid":"SM12345"}`))
		}))
		defer srv.Close()

		s := &configuredSender{
			channel:      SMS,
			providerName: "twilio",
			enabled:      true,
			backend:      &twilioSMSProvider{sid: "AC1", token: "tok", from: "+1", httpc: srv.Client(), baseURL: srv.URL},
		}
		res, err := s.Deliver(context.Background(), Message{To: "+9199", Body: "Test"})
		if err != nil || res.Outcome != OutcomeDelivered || res.ExternalID != "SM12345" {
			t.Fatalf("unexpected result: res=%+v err=%v", res, err)
		}
	})

	t.Run("msg91 captures request_id", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"type":"success","request_id":"req-msg91-9"}`))
		}))
		defer srv.Close()

		s := &configuredSender{
			channel:      SMS,
			providerName: "msg91",
			enabled:      true,
			backend:      &msg91Provider{authKey: "k", senderID: "APNAVN", templateID: "tpl1", httpc: srv.Client(), baseURL: srv.URL},
		}
		res, err := s.Deliver(context.Background(), Message{To: "+919999999999", Body: "Test"})
		if err != nil || res.Outcome != OutcomeDelivered || res.ExternalID != "req-msg91-9" {
			t.Fatalf("unexpected result: res=%+v err=%v", res, err)
		}
	})

	t.Run("meta whatsapp captures wamid", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"messages":[{"id":"wamid.abc"}]}`))
		}))
		defer srv.Close()

		s := &configuredSender{
			channel:      WhatsApp,
			providerName: "meta",
			enabled:      true,
			backend:      &metaWhatsAppProvider{phoneID: "1", token: "t", httpc: srv.Client(), baseURL: srv.URL},
		}
		res, err := s.Deliver(context.Background(), Message{To: "+9199", Body: "Test"})
		if err != nil || res.Outcome != OutcomeDelivered || res.ExternalID != "wamid.abc" {
			t.Fatalf("unexpected result: res=%+v err=%v", res, err)
		}
	})
}

func TestDoSurfacesVendorError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"template not found"}}`))
	}))
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	err := do(srv.Client(), req, "meta")
	if err == nil {
		t.Fatal("expected error on 400")
	}
	if !strings.Contains(err.Error(), "template not found") {
		t.Fatalf("vendor message lost: %v", err)
	}
}

func TestFCMDeadTokenIsDistinguishable(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		dead   bool
	}{
		{"unregistered", 404, `{"error":{"status":"NOT_FOUND"}}`, true},
		{"invalid argument", 400, `{"error":{"status":"INVALID_ARGUMENT"}}`, true},
		{"server error", 500, `{"error":{"status":"INTERNAL"}}`, false},
		{"rate limited", 429, `{"error":{"status":"RESOURCE_EXHAUSTED"}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			s := &fcmSender{
				projectID: "p", credsFile: "unused",
				httpc:   srv.Client(),
				ts:      staticToken{},
				baseURL: srv.URL,
			}
			_, err := s.Send(context.Background(), Message{To: "tok", Body: "hi"})
			if err == nil {
				t.Fatal("expected an error")
			}
			if got := errors.Is(err, ErrTokenDead); got != tc.dead {
				t.Fatalf("ErrTokenDead = %v, want %v (err: %v)", got, tc.dead, err)
			}
		})
	}
}

type staticToken struct{}

func (staticToken) Token() (*oauth2.Token, error) {
	return &oauth2.Token{AccessToken: "test"}, nil
}

func TestTruncateUTF8AndSanitizeSMTPHeader(t *testing.T) {
	s := "₹₹₹₹₹₹"
	out := truncate(s, 3)
	if !utf8.ValidString(out) || out != "₹₹₹..." {
		t.Fatalf("truncate corrupted UTF-8: got %q (valid=%v)", out, utf8.ValidString(out))
	}
	inj := sanitizeSMTPHeader("Booking\r\nBcc: attacker@evil.com")
	if strings.ContainsAny(inj, "\r\n") {
		t.Fatalf("SMTP header still contains CR/LF: %q", inj)
	}
}
