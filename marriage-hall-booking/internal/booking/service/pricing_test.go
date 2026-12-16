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
		&base, nil, start, start.AddDate(0, 0, 4), "10:00", "13:00", "HOURLY", nil,
	)
	if code(err) != "INVALID_HOURLY_RANGE" {
		t.Fatalf("multi-day hourly hotel: want INVALID_HOURLY_RANGE, got %v", err)
	}

	// 2. Marriage Hall with HOURLY slot -> rejected
	_, _, _, _, err = ComputeVenueBasePrice(
		ctx, nil, "11111111-1111-1111-1111-111111111111", venuetype.StoredHall,
		&base, nil, start, start, "10:00", "13:00", "HOURLY", nil,
	)
	if code(err) != "INVALID_SLOT" {
		t.Fatalf("hall hourly slot: want INVALID_SLOT, got %v", err)
	}

	// 3. Venue with NULL base_price_per_day -> rejected with PRICE_NOT_CONFIGURED
	_, _, _, _, err = ComputeVenueBasePrice(
		ctx, nil, "11111111-1111-1111-1111-111111111111", venuetype.StoredHall,
		nil, nil, start, start, "", "", "FULL_DAY", nil,
	)
	if code(err) != "PRICE_NOT_CONFIGURED" {
		t.Fatalf("nil base price: want PRICE_NOT_CONFIGURED, got %v", err)
	}

	// 4. Venue with 0 base_price_per_day -> rejected
	zero := 0.0
	_, _, _, _, err = ComputeVenueBasePrice(
		ctx, nil, "11111111-1111-1111-1111-111111111111", venuetype.Hotel,
		&zero, nil, start, start.AddDate(0, 0, 2), "", "", "FULL_DAY", nil,
	)
	if code(err) != "PRICE_NOT_CONFIGURED" {
		t.Fatalf("zero base price: want PRICE_NOT_CONFIGURED, got %v", err)
	}

	// 5. Multi-day hotel with explicit non-hourly FULL_DAY + startTime/endTime does NOT use hourly rate
	pct := 10.0
	gotTotal, gotDiscount, gotDays, hourly, err := ComputeVenueBasePrice(
		ctx, nil, "11111111-1111-1111-1111-111111111111", venuetype.Hotel,
		&base, &pct, start, start.AddDate(0, 0, 2), "10:00", "13:00", "FULL_DAY", nil,
	)
	if err != nil {
		t.Fatalf("unexpected error for multi-day FULL_DAY hotel: %v", err)
	}
	if hourly || gotDays != 3 || gotTotal != 27000 || gotDiscount != 3000 {
		t.Fatalf("got (total=%.2f, discount=%.2f, days=%d, hourly=%v), want (27000, 3000, 3, false)",
			gotTotal, gotDiscount, gotDays, hourly)
	}
}
