package service

import (
	"context"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/venuetype"
)

func TestComputeVenueBasePrice_RejectsMultiDayHourlyExploitAndZeroPrice(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2027, 6, 10, 0, 0, 0, 0, time.UTC)
	base := 10000.0

	// 1. Hotel with HOURLY slot spanning 5 days -> rejected
	_, _, _, _, err := ComputeVenueBasePrice(
		ctx, nil, "11111111-1111-1111-1111-111111111111", venuetype.Hotel,
		&base, nil, start, start.AddDate(0, 0, 4), "10:00", "13:00", "HOURLY", nil, nil,
	)
	if code(err) != "INVALID_HOURLY_RANGE" {
		t.Fatalf("multi-day hourly hotel: want INVALID_HOURLY_RANGE, got %v", err)
	}

	// 2. Marriage Hall with HOURLY slot -> rejected
	_, _, _, _, err = ComputeVenueBasePrice(
		ctx, nil, "11111111-1111-1111-1111-111111111111", venuetype.StoredHall,
		&base, nil, start, start, "10:00", "13:00", "HOURLY", nil, nil,
	)
	if code(err) != "INVALID_SLOT" {
		t.Fatalf("hall hourly slot: want INVALID_SLOT, got %v", err)
	}

	// 3. Venue with NULL base_price_per_day -> rejected with PRICE_NOT_CONFIGURED
	_, _, _, _, err = ComputeVenueBasePrice(
		ctx, nil, "11111111-1111-1111-1111-111111111111", venuetype.StoredHall,
		nil, nil, start, start, "", "", "FULL_DAY", nil, nil,
	)
	if code(err) != "PRICE_NOT_CONFIGURED" {
		t.Fatalf("nil base price: want PRICE_NOT_CONFIGURED, got %v", err)
	}

	// 4. Venue with 0 base_price_per_day -> rejected
	zero := 0.0
	_, _, _, _, err = ComputeVenueBasePrice(
		ctx, nil, "11111111-1111-1111-1111-111111111111", venuetype.Hotel,
		&zero, nil, start, start.AddDate(0, 0, 2), "", "", "FULL_DAY", nil, nil,
	)
	if code(err) != "PRICE_NOT_CONFIGURED" {
		t.Fatalf("zero base price: want PRICE_NOT_CONFIGURED, got %v", err)
	}

	// 5. Multi-day hotel with explicit non-hourly FULL_DAY + startTime/endTime does NOT use hourly rate
	pct := 10.0
	gotTotal, gotDiscount, gotDays, hourly, err := ComputeVenueBasePrice(
		ctx, nil, "11111111-1111-1111-1111-111111111111", venuetype.Hotel,
		&base, &pct, start, start.AddDate(0, 0, 2), "10:00", "13:00", "FULL_DAY", nil, nil,
	)
	if err != nil {
		t.Fatalf("unexpected error for multi-day FULL_DAY hotel: %v", err)
	}
	if hourly || gotDays != 3 || gotTotal != 27000 || gotDiscount != 3000 {
		t.Fatalf("got (total=%.2f, discount=%.2f, days=%d, hourly=%v), want (27000, 3000, 3, false)",
			gotTotal, gotDiscount, gotDays, hourly)
	}
}

func TestComputeVenueBasePrice_HotelRoomCountScaling(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2027, 6, 10, 0, 0, 0, 0, time.UTC)
	base := 2000.0
	pct := 10.0
	rooms := func(n int) *int { return &n }

	// Hotel 1 night, 1 room (default nil)
	total, discount, days, hourly, err := ComputeVenueBasePrice(
		ctx, nil, "11111111-1111-1111-1111-111111111111", venuetype.Hotel,
		&base, &pct, start, start, "", "", "FULL_DAY", nil, nil,
	)
	if err != nil || hourly || days != 1 || total != 1800 || discount != 200 {
		t.Fatalf("hotel 1 room nil: got (%.2f, %.2f, %d, %v, %v), want (1800, 200, 1, false, nil)", total, discount, days, hourly, err)
	}

	// Hotel 2 nights, 3 rooms -> 1800 * 2 * 3 = 10800, discount = 200 * 2 * 3 = 1200
	total, discount, days, hourly, err = ComputeVenueBasePrice(
		ctx, nil, "11111111-1111-1111-1111-111111111111", venuetype.Hotel,
		&base, &pct, start, start.AddDate(0, 0, 1), "", "", "FULL_DAY", rooms(3), nil,
	)
	if err != nil || hourly || days != 2 || total != 10800 || discount != 1200 {
		t.Fatalf("hotel 2 nights 3 rooms: got (%.2f, %.2f, %d, %v, %v), want (10800, 1200, 2, false, nil)", total, discount, days, hourly, err)
	}

	// Hotel roomCount=0 defaults to 1 room multiplier
	total, discount, days, _, err = ComputeVenueBasePrice(
		ctx, nil, "11111111-1111-1111-1111-111111111111", venuetype.Hotel,
		&base, nil, start, start, "", "", "FULL_DAY", rooms(0), nil,
	)
	if err != nil || days != 1 || total != 2000 || discount != 0 {
		t.Fatalf("hotel 0 rooms: got (%.2f, %.2f, %d, %v), want (2000, 0, 1, nil)", total, discount, days, err)
	}

	// Marriage Hall with roomCount=5 stays unpriced (migration 041)
	hallBase := 50000.0
	total, discount, days, _, err = ComputeVenueBasePrice(
		ctx, nil, "11111111-1111-1111-1111-111111111111", venuetype.StoredHall,
		&hallBase, nil, start, start, "", "", "FULL_DAY", rooms(5), nil,
	)
	if err != nil || days != 1 || total != 50000 || discount != 0 {
		t.Fatalf("hall 5 rooms unpriced: got (%.2f, %.2f, %d, %v), want (50000, 0, 1, nil)", total, discount, days, err)
	}

	// EffectiveHotelRoomMultiplier unit checks
	if got := EffectiveHotelRoomMultiplier(venuetype.Hotel, rooms(2)); got != 2 {
		t.Fatalf("EffectiveHotelRoomMultiplier(hotel, 2) = %d, want 2", got)
	}
	if got := EffectiveHotelRoomMultiplier(venuetype.StoredHall, rooms(4)); got != 1 {
		t.Fatalf("EffectiveHotelRoomMultiplier(hall, 4) = %d, want 1", got)
	}
}
