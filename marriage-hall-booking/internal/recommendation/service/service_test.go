package service

import (
	"context"
	"errors"
	"testing"

	facilityrepo "github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/facility/repository"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/recommendation/dto"
)

type stubRecRepo struct {
	venues []facilityrepo.VenueResponse
	total  int64
	err    error
}

func (s stubRecRepo) GetRecommendations(context.Context, dto.RecommendationParams) ([]facilityrepo.VenueResponse, int64, error) {
	return s.venues, s.total, s.err
}

func TestGetRecommendationsEdgeCases(t *testing.T) {
	t.Run("nil venues and zero total returns empty slice and empty message", func(t *testing.T) {
		svc := New(stubRecRepo{venues: nil, total: 0})
		data, msg, err := svc.GetRecommendations(context.Background(), dto.RecommendationParams{Page: 0, Size: 10})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if data.Content == nil || len(data.Content) != 0 {
			t.Fatalf("expected non-nil empty slice, got %#v", data.Content)
		}
		if data.TotalPages != 0 {
			t.Fatalf("expected TotalPages=0, got %d", data.TotalPages)
		}
		if msg != "No recommendations found in this area" {
			t.Fatalf("unexpected msg: %q", msg)
		}
	})

	t.Run("calculates totalPages ceiling and guards zero size", func(t *testing.T) {
		svc := New(stubRecRepo{venues: make([]facilityrepo.VenueResponse, 2), total: 21})
		data, msg, err := svc.GetRecommendations(context.Background(), dto.RecommendationParams{Page: 1, Size: 10})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if data.TotalPages != 3 {
			t.Fatalf("want TotalPages=3 for 21/10, got %d", data.TotalPages)
		}
		if msg != "Recommendations fetched successfully" {
			t.Fatalf("unexpected msg: %q", msg)
		}

		dataZero, _, err := svc.GetRecommendations(context.Background(), dto.RecommendationParams{Page: 0, Size: 0})
		if err != nil || dataZero.TotalPages != 0 {
			t.Fatalf("size=0 should not panic and produce TotalPages=0, got %+v err=%v", dataZero, err)
		}
	})

	t.Run("propagates repository errors", func(t *testing.T) {
		wantErr := errors.New("db failure")
		svc := New(stubRecRepo{err: wantErr})
		data, _, err := svc.GetRecommendations(context.Background(), dto.RecommendationParams{Page: 0, Size: 10})
		if !errors.Is(err, wantErr) || data != nil {
			t.Fatalf("expected error %v and nil data, got data=%v err=%v", wantErr, data, err)
		}
	})
}
