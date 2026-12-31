package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/notification/repository"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/notify"
)

type fakeSender struct {
	desc   notify.ProviderDescriptor
	res    notify.SendResult
	err    error
	calls  int
	fn     func(ctx context.Context, m notify.Message) (notify.SendResult, error)
}

func (f *fakeSender) Descriptor() notify.ProviderDescriptor { return f.desc }
func (f *fakeSender) Live() bool                          { return f.desc.Live }
func (f *fakeSender) Deliver(ctx context.Context, m notify.Message) (notify.SendResult, error) {
	f.calls++
	if f.fn != nil {
		return f.fn(ctx, m)
	}
	return f.res, f.err
}
func (f *fakeSender) Send(ctx context.Context, m notify.Message) error {
	res, err := f.Deliver(ctx, m)
	if err != nil {
		return err
	}
	if !res.Outcome.IsDelivered() {
		return notify.ErrNotDelivered
	}
	return nil
}

type fakeDispatchStore struct {
	due               []repository.Notification
	prefsByUser       map[int64]repository.UserPreferences
	tokensByUser      map[int64][]string
	deliveredIDs      []string
	mockedIDs         []string
	skippedIDs        map[string]string
	failedIDs         map[string]string
	deactivatedTokens []string
}

func newFakeDispatchStore(due []repository.Notification) *fakeDispatchStore {
	return &fakeDispatchStore{
		due:          due,
		prefsByUser:  map[int64]repository.UserPreferences{},
		tokensByUser: map[int64][]string{},
		skippedIDs:   map[string]string{},
		failedIDs:    map[string]string{},
	}
}

func (s *fakeDispatchStore) ClaimDue(_ context.Context, _ int, _ int, _ time.Duration) ([]repository.Notification, error) {
	return s.due, nil
}
func (s *fakeDispatchStore) GetPreferences(_ context.Context, userID int64) (repository.UserPreferences, error) {
	if p, ok := s.prefsByUser[userID]; ok {
		return p, nil
	}
	return repository.UserPreferences{
		EmailEnabled: true, SMSEnabled: true, WhatsAppEnabled: true, PushEnabled: true, GeoEnabled: true,
	}, nil
}
func (s *fakeDispatchStore) ActiveTokens(_ context.Context, userID int64) ([]string, error) {
	return s.tokensByUser[userID], nil
}
func (s *fakeDispatchStore) DeactivateToken(_ context.Context, token string) error {
	s.deactivatedTokens = append(s.deactivatedTokens, token)
	return nil
}
func (s *fakeDispatchStore) MarkDelivered(_ context.Context, id, _, _ string, _ bool) error {
	s.deliveredIDs = append(s.deliveredIDs, id)
	return nil
}
func (s *fakeDispatchStore) MarkMocked(_ context.Context, id, _, _ string) error {
	s.mockedIDs = append(s.mockedIDs, id)
	return nil
}
func (s *fakeDispatchStore) MarkSkipped(_ context.Context, id, provider, reason string) error {
	s.skippedIDs[id] = provider + ":" + reason
	return nil
}
func (s *fakeDispatchStore) MarkDeliveryFailed(_ context.Context, id, provider string, _, _ int, cause string) error {
	s.failedIDs[id] = provider + ":" + cause
	return nil
}

func int64Ptr(v int64) *int64 { return &v }

func TestDispatchTracksDeliveredMockedSkippedAndPreferences(t *testing.T) {
	uid1 := int64Ptr(101)
	uid2 := int64Ptr(202)
	due := []repository.Notification{
		{ID: "n-live-email", RecipientRole: "CUSTOMER", RecipientID: uid1, Channel: "EMAIL", Destination: "u1@test.com", Body: "hi"},
		{ID: "n-mock-sms", RecipientRole: "CUSTOMER", RecipientID: uid1, Channel: "SMS", Destination: "+911", Body: "hi"},
		{ID: "n-skip-no-device", RecipientRole: "USER", RecipientID: uid1, Channel: "PUSH", Destination: "101", Body: "hi"},
		{ID: "n-pref-optout", RecipientRole: "USER", RecipientID: uid2, Channel: "WHATSAPP", Destination: "+912", Body: "hi"},
		{ID: "n-retry-fail", RecipientRole: "CUSTOMER", Channel: "EMAIL", Destination: "fail@test.com", Body: "hi"},
	}
	store := newFakeDispatchStore(due)
	store.prefsByUser[202] = repository.UserPreferences{
		EmailEnabled: true, SMSEnabled: true, WhatsAppEnabled: false, PushEnabled: true, GeoEnabled: true,
	}

	emailCalls := 0
	senders := notify.Senders{
		notify.Email: &fakeSender{
			desc: notify.ProviderDescriptor{Channel: notify.Email, Provider: "sendgrid", Enabled: true, Live: true},
			fn: func(_ context.Context, m notify.Message) (notify.SendResult, error) {
				emailCalls++
				if m.To == "fail@test.com" {
					return notify.SendResult{}, errors.New("smtp 503")
				}
				return notify.SendResult{Outcome: notify.OutcomeDelivered, Provider: "sendgrid", ExternalID: "sg-1"}, nil
			},
		},
		notify.SMS: &fakeSender{
			desc: notify.ProviderDescriptor{Channel: notify.SMS, Provider: "mock", Enabled: true, Mock: true},
			res:  notify.SendResult{Outcome: notify.OutcomeMocked, Provider: "mock", Reason: "mock_provider"},
		},
		notify.WhatsApp: &fakeSender{
			desc: notify.ProviderDescriptor{Channel: notify.WhatsApp, Provider: "meta_whatsapp", Enabled: true, Live: true},
			res:  notify.SendResult{Outcome: notify.OutcomeDelivered, Provider: "meta_whatsapp", ExternalID: "wa-1"},
		},
		notify.Push: &fakeSender{
			desc: notify.ProviderDescriptor{Channel: notify.Push, Provider: "fcm", Enabled: true, Live: true},
		},
	}

	svc := &Service{senders: senders, MaxAttempts: 5, BatchSize: 50, RetryEvery: time.Minute}
	count, err := svc.dispatchBatch(context.Background(), store)
	if err != nil {
		t.Fatalf("dispatchBatch error: %v", err)
	}
	if count != len(due) {
		t.Fatalf("processed = %d, want %d", count, len(due))
	}

	if fmt.Sprint(store.deliveredIDs) != "[n-live-email]" {
		t.Fatalf("expected ONLY n-live-email marked delivered, got %v", store.deliveredIDs)
	}
	if fmt.Sprint(store.mockedIDs) != "[n-mock-sms]" {
		t.Fatalf("expected n-mock-sms marked MOCKED, got %v", store.mockedIDs)
	}
	if store.skippedIDs["n-skip-no-device"] != "fcm:no_active_devices" {
		t.Fatalf("expected n-skip-no-device skipped with no_active_devices, got %q", store.skippedIDs["n-skip-no-device"])
	}
	if store.skippedIDs["n-pref-optout"] != "preference:user_preference_disabled" {
		t.Fatalf("expected n-pref-optout skipped by user preference, got %q", store.skippedIDs["n-pref-optout"])
	}
	if store.failedIDs["n-retry-fail"] != "sendgrid:smtp 503" {
		t.Fatalf("expected n-retry-fail failure recorded, got %v", store.failedIDs)
	}
}

func TestPushRetiresDeadTokenWithoutMarkingDelivered(t *testing.T) {
	uid := int64Ptr(55)
	due := []repository.Notification{
		{ID: "n-push-dead", RecipientRole: "USER", RecipientID: uid, Channel: "PUSH", Destination: "55", Body: "hi"},
	}
	store := newFakeDispatchStore(due)
	store.tokensByUser[55] = []string{"dead-tok-1"}

	senders := notify.Senders{
		notify.Push: &fakeSender{
			desc: notify.ProviderDescriptor{Channel: notify.Push, Provider: "fcm", Enabled: true, Live: true},
			err:  fmt.Errorf("%w: unregistered", notify.ErrTokenDead),
		},
	}
	svc := &Service{senders: senders, MaxAttempts: 5, BatchSize: 50, RetryEvery: time.Minute}
	_, err := svc.dispatchBatch(context.Background(), store)
	if err != nil {
		t.Fatalf("dispatchBatch error: %v", err)
	}
	if fmt.Sprint(store.deactivatedTokens) != "[dead-tok-1]" {
		t.Fatalf("expected dead-tok-1 deactivated, got %v", store.deactivatedTokens)
	}
	if len(store.deliveredIDs) != 0 {
		t.Fatalf("dead-token push must NEVER be marked delivered: %v", store.deliveredIDs)
	}
	if store.skippedIDs["n-push-dead"] != "fcm:dead_device_token_retired" {
		t.Fatalf("expected skipped/dead_device_token_retired, got %q", store.skippedIDs["n-push-dead"])
	}
}
