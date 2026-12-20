package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/apperr"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/venuetype"
)

// EffectiveHotelRoomMultiplier returns the room multiplier for pricing.
// For marriage halls, roomCount is informational/unpriced (migration 041), so
// the multiplier is always 1. For hotels, omitted/zero counts default to 1 room.
func EffectiveHotelRoomMultiplier(facilityType string, roomCount *int) int {
	if facilityType != venuetype.Hotel || roomCount == nil || *roomCount <= 0 {
		return 1
	}
	return *roomCount
}

// ComputeVenueBasePrice computes the canonical day-rate or hourly-package charge
// shared by both CreateVenueBooking and POST /api/v1/bookings/quote.
//
// Enforces three critical invariants:
//  1. Hourly packages ONLY apply to single-day (days == 1) HOTEL stays where
//     the slot is HOURLY (or inferred single-day time window when slotType is omitted).
//     Multi-day hourly requests are rejected rather than billing 14 days at a 3-hour rate.
//  2. Non-negotiated venues without a positive base price fail closed with 400 PRICE_NOT_CONFIGURED.
//  3. For HOTEL bookings, base price (hourly package or per-night day rate) scales
//     by roomCount (defaulting to 1). For MARRIAGE_HALL bookings, roomCount stays unpriced.
func ComputeVenueBasePrice(
	ctx context.Context,
	db *pgxpool.Pool,
	facilityID, facilityType string,
	basePrice, discountPct *float64,
	startDate, endDate time.Time,
	startTime, endTime, rawSlotType string,
	roomCount *int,
	overrideAmount *float64,
) (total, venueDiscount float64, days int, hourlyPriced bool, err error) {
	if endDate.IsZero() || endDate.Before(startDate) {
		endDate = startDate
	}
	days = int(endDate.Sub(startDate).Hours()/24) + 1
	if days < 1 {
		days = 1
	}
	roomMult := EffectiveHotelRoomMultiplier(facilityType, roomCount)

	normSlot := strings.ToUpper(strings.TrimSpace(rawSlotType))
	if normSlot == "HOURLY" {
		if facilityType != venuetype.Hotel {
			return 0, 0, days, false, apperr.BadRequest("INVALID_SLOT", "Hourly slot is only supported for hotels")
		}
		if days > 1 {
			return 0, 0, days, false, apperr.BadRequest("INVALID_HOURLY_RANGE", "Hourly bookings can only span a single day")
		}
		dur, err2 := HourlyDuration(startTime, endTime)
		if err2 != nil || dur <= 0 {
			return 0, 0, days, false, apperr.BadRequest("VALIDATION_ERROR", "Valid startTime and endTime are required for hourly booking")
		}
		var pkgPrice float64
		qErr := db.QueryRow(ctx,
			`SELECT p.price
			   FROM hotel_hourly_packages p
			   JOIN facilities f ON f.id = p.facility_id
			  WHERE p.facility_id = $1
			    AND p.hours = $2
			    AND COALESCE(f.hourly_booking_enabled, FALSE) = TRUE`,
			facilityID, dur,
		).Scan(&pkgPrice)
		if errors.Is(qErr, pgx.ErrNoRows) {
			return 0, 0, days, false, apperr.BadRequest("INVALID_HOURLY_PACKAGE", "No matching hourly package is configured for this duration")
		}
		if qErr != nil {
			return 0, 0, days, false, qErr
		}
		if pkgPrice <= 0 && overrideAmount == nil {
			return 0, 0, days, false, apperr.BadRequest("PRICE_NOT_CONFIGURED", "Hourly package price is not configured")
		}
		return pkgPrice * float64(roomMult), 0, days, true, nil
	}

	if facilityType == venuetype.Hotel && days == 1 && startTime != "" && endTime != "" && normSlot == "" {
		if dur, err2 := HourlyDuration(startTime, endTime); err2 == nil && dur > 0 {
			var pkgPrice float64
			qErr := db.QueryRow(ctx,
				`SELECT p.price
				   FROM hotel_hourly_packages p
				   JOIN facilities f ON f.id = p.facility_id
				  WHERE p.facility_id = $1
				    AND p.hours = $2
				    AND COALESCE(f.hourly_booking_enabled, FALSE) = TRUE`,
				facilityID, dur,
			).Scan(&pkgPrice)
			if qErr == nil && pkgPrice > 0 {
				return pkgPrice * float64(roomMult), 0, days, true, nil
			}
		}
	}

	if overrideAmount != nil {
		return 0, 0, days, false, nil
	}
	if basePrice == nil || *basePrice <= 0 {
		return 0, 0, days, false, apperr.BadRequest("PRICE_NOT_CONFIGURED", "Venue price is not configured")
	}

	rate := DayRate(*basePrice, discountPct)
	units := float64(days) * float64(roomMult)
	total = rate * units
	venueDiscount = (*basePrice - rate) * units
	return total, venueDiscount, days, false, nil
}

// CheckVenueQuoteAvailability verifies current availability using the same rules
// enforced during booking creation.
func CheckVenueQuoteAvailability(
	ctx context.Context,
	db *pgxpool.Pool,
	facilityID, facilityType string,
	startDate, endDate time.Time,
	slotType, startTime, endTime string,
) (bool, error) {
	if endDate.IsZero() || endDate.Before(startDate) {
		endDate = startDate
	}
	slot := strings.ToUpper(strings.TrimSpace(slotType))
	if slot == "" {
		slot = "FULL_DAY"
	}

	if facilityType == venuetype.Hotel && slot != "HOURLY" {
		var hasRoomTypes bool
		if err := db.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM room_types WHERE facility_id = $1 AND is_deleted = FALSE)`,
			facilityID).Scan(&hasRoomTypes); err != nil {
			return false, err
		}
		if hasRoomTypes {
			nightEnd := endDate
			if !nightEnd.After(startDate) {
				nightEnd = startDate.AddDate(0, 0, 1)
			}
			var roomAvail bool
			if err := db.QueryRow(ctx,
				`SELECT EXISTS (
					SELECT 1 FROM room_types rt
					 WHERE rt.facility_id = $1
					   AND rt.is_deleted = FALSE
					   AND rt.total_rooms > 0
					   AND NOT EXISTS (
						SELECT 1 FROM generate_series($2::date, ($3::date - interval '1 day')::date, interval '1 day') AS d
						 LEFT JOIN room_availability ra ON ra.room_type_id = rt.id AND ra.date = d::date
						 WHERE (COALESCE(ra.total_rooms, rt.total_rooms) - COALESCE(ra.booked_rooms, 0)) <= 0
					   )
				)`,
				facilityID, startDate, nightEnd).Scan(&roomAvail); err != nil {
				return false, err
			}
			return roomAvail, nil
		}
	}

	if slot == "HOURLY" {
		var clash bool
		if err := db.QueryRow(ctx,
			`SELECT EXISTS (
				SELECT 1 FROM hall_availability
				 WHERE facility_id = $1
				   AND date BETWEEN $2 AND $3
				   AND (
				     (status IN ('BOOKED', 'BLOCKED') AND slot_type = 'FULL_DAY')
				     OR (status = 'BLOCKED' AND slot_type = 'HOURLY')
				     OR (status IN ('BOOKED', 'BLOCKED') AND slot_type = 'MORNING' AND NULLIF($4, '')::time < '12:00'::time)
				     OR (status IN ('BOOKED', 'BLOCKED') AND slot_type = 'EVENING' AND NULLIF($5, '')::time > '12:00'::time)
				   )
			) OR EXISTS (
				SELECT 1 FROM bookings
				 WHERE target_id = $1 AND is_deleted = FALSE
				   AND status IN ('PENDING', 'CONFIRMED')
				   AND check_in <= $3 AND check_out >= $2
				   AND slot_type = 'HOURLY'
				   AND start_time IS NOT NULL AND end_time IS NOT NULL
				   AND NULLIF($4, '')::time IS NOT NULL AND NULLIF($5, '')::time IS NOT NULL
				   AND start_time < NULLIF($5, '')::time AND end_time > NULLIF($4, '')::time
			)`,
			facilityID, startDate, endDate, startTime, endTime).Scan(&clash); err != nil {
			return false, err
		}
		return !clash, nil
	}

	var clash bool
	if err := db.QueryRow(ctx,
		`SELECT EXISTS (
			SELECT 1 FROM hall_availability
			 WHERE facility_id = $1
			   AND date BETWEEN $2 AND $3
			   AND status IN ('BOOKED', 'BLOCKED')
			   AND (slot_type = 'FULL_DAY' OR $4 = 'FULL_DAY' OR slot_type = $4)
		) OR EXISTS (
			SELECT 1 FROM bookings
			 WHERE target_id = $1 AND is_deleted = FALSE
			   AND status IN ('PENDING', 'CONFIRMED')
			   AND check_in <= $3 AND check_out >= $2
			   AND slot_type = 'HOURLY'
			   AND (
			     $4 = 'FULL_DAY'
			     OR ($4 = 'MORNING' AND start_time < '12:00'::time)
			     OR ($4 = 'EVENING' AND end_time > '12:00'::time)
			   )
		)`,
		facilityID, startDate, endDate, slot).Scan(&clash); err != nil {
		return false, err
	}
	return !clash, nil
}
