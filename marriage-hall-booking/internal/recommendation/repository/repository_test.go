package repository_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/migrations"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/recommendation/dto"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/recommendation/repository"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/database"
)

func openRecTestDB(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	pool, err := database.New(ctx, dbURL)
	if err != nil {
		t.Skipf("Skipping live database test: unable to connect: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := database.Migrate(ctx, pool, migrations.FS, "."); err != nil {
		t.Fatalf("failed to run migrations: %v", err)
	}
	return ctx, pool
}

func acquireRecCouponLock(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("failed to acquire lock connection: %v", err)
	}
	for {
		var locked bool
		if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(998877)`).Scan(&locked); err != nil {
			conn.Release()
			t.Fatalf("failed to acquire advisory lock: %v", err)
		}
		if locked {
			break
		}
		select {
		case <-ctx.Done():
			conn.Release()
			t.Fatalf("timed out waiting for advisory lock: %v", ctx.Err())
		case <-time.After(25 * time.Millisecond):
		}
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock(998877)`)
		conn.Release()
	})
}

func hideRecActivePlatformCoupons(t *testing.T, ctx context.Context, pool *pgxpool.Pool, exceptCode string) {
	t.Helper()
	rows, err := pool.Query(ctx,
		`SELECT id::text FROM coupons WHERE facility_type IS NOT NULL AND is_deleted = FALSE AND is_active = TRUE AND code <> $1`,
		exceptCode)
	if err != nil {
		t.Fatalf("failed to query active platform coupons: %v", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if len(ids) > 0 {
		if _, err := pool.Exec(ctx, `UPDATE coupons SET is_active = FALSE WHERE id = ANY($1::uuid[])`, ids); err != nil {
			t.Fatalf("failed to hide existing platform coupons: %v", err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), `UPDATE coupons SET is_active = TRUE WHERE id = ANY($1::uuid[])`, ids)
		})
	}
}

func seedRecOwner(t *testing.T, ctx context.Context, pool *pgxpool.Pool) int64 {
	t.Helper()
	var ownerID int64
	email := fmt.Sprintf("rec-test-%d@test.local", time.Now().UnixNano())
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (full_name, email, password_hash, status)
		 VALUES ('Rec Test Owner', $1, 'x', 'ACTIVE') RETURNING id`, email).Scan(&ownerID); err != nil {
		t.Fatalf("failed to seed test owner: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, ownerID)
	})
	return ownerID
}

func seedRecFacility(t *testing.T, ctx context.Context, pool *pgxpool.Pool, ownerID int64, name, fType string, rating, price float64) string {
	t.Helper()
	var facID string
	if err := pool.QueryRow(ctx, `
		INSERT INTO facilities (owner_id, name, type, city, state, country, lat, lng, status, is_verified, avg_rating, review_count, base_price_per_day)
		VALUES ($1, $2, $3, 'Bengaluru', 'Karnataka', 'India', 12.9716, 77.5946, 'APPROVED', TRUE, $4, 50, $5)
		RETURNING id::text`,
		ownerID, name, fType, rating, price).Scan(&facID); err != nil {
		t.Fatalf("failed to seed facility %q: %v", name, err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM facilities WHERE id = $1`, facID)
	})
	if fType == "HOTEL" && price > 0 {
		if _, err := pool.Exec(ctx, `
			INSERT INTO room_types (facility_id, name, capacity_adults, base_price_per_night, total_rooms)
			VALUES ($1, 'Standard Room', 2, $2, 5)`, facID, price); err != nil {
			t.Fatalf("failed to seed room type for %q: %v", name, err)
		}
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO facility_events (facility_id, event_code) VALUES ($1, 'WEDDING') ON CONFLICT DO NOTHING`, facID); err != nil {
		t.Fatalf("failed to seed WEDDING event for %q: %v", name, err)
	}
	return facID
}

func TestLiveDatabaseIntegration(t *testing.T) {
	ctx, pool := openRecTestDB(t)
	ownerID := seedRecOwner(t, ctx, pool)
	seedRecFacility(t, ctx, pool, ownerID, "Rec Integration Hall", "MARRIAGE_HALL", 4.9, 100000)
	seedRecFacility(t, ctx, pool, ownerID, "Rec Integration Hotel", "HOTEL", 4.8, 5000)

	var totalFacilities int
	err := pool.QueryRow(ctx, "SELECT count(*) FROM facilities").Scan(&totalFacilities)
	if err != nil {
		t.Fatalf("Query facilities failed: %v", err)
	}
	t.Logf("Total facilities in DB: %d", totalFacilities)

	rows, err := pool.Query(ctx, "SELECT id, name, type, status, is_deleted, lat, lng, avg_rating, review_count FROM facilities")
	if err != nil {
		t.Fatalf("Query facilities failed: %v", err)
	}
	defer rows.Close()

	for rows.Next() {
		var id, name, typ, status string
		var isDeleted bool
		var lat, lng *float64
		var avgRating *float64
		var reviewCount *int
		if err := rows.Scan(&id, &name, &typ, &status, &isDeleted, &lat, &lng, &avgRating, &reviewCount); err != nil {
			t.Fatalf("Scan failed: %v", err)
		}
		latVal, lngVal := 0.0, 0.0
		if lat != nil {
			latVal = *lat
		}
		if lng != nil {
			lngVal = *lng
		}
		t.Logf("Facility: id=%s name=%s type=%s status=%s lat=%f lng=%f", id, name, typ, status, latVal, lngVal)
	}

	repo := repository.New(pool)

	// 1. Test ALL
	itemsAll, countAll, err := repo.GetRecommendations(ctx, dto.RecommendationParams{
		Lat:      12.9716,
		Lng:      77.5946,
		Type:     "ALL",
		RadiusKm: 50,
		Page:     0,
		Size:     10,
	})
	if err != nil {
		t.Fatalf("GetRecommendations ALL error: %v", err)
	}
	if len(itemsAll) == 0 {
		t.Fatalf("GetRecommendations ALL returned 0 items (total=%d)", countAll)
	}
	t.Logf("=== TYPE=ALL: Found %d (total %d) ===", len(itemsAll), countAll)
	for i, it := range itemsAll {
		var dist float64
		if it.DistanceKm != nil {
			dist = *it.DistanceKm
		}
		t.Logf("[%d] %s (%s) - Rating: %.1f, Dist: %.2f km", i+1, it.Name, it.Type, it.AvgRating, dist)
		if !it.IsVerified {
			t.Errorf("Expected recommendation to have isVerified=true, got false for %s", it.Name)
		}
	}

	// 2. Test HALL
	itemsHall, countHall, err := repo.GetRecommendations(ctx, dto.RecommendationParams{
		Lat:      12.9716,
		Lng:      77.5946,
		Type:     "HALL",
		RadiusKm: 50,
		Page:     0,
		Size:     10,
	})
	if err != nil {
		t.Fatalf("GetRecommendations HALL error: %v", err)
	}
	if len(itemsHall) == 0 {
		t.Fatalf("GetRecommendations HALL returned 0 items (total=%d)", countHall)
	}
	t.Logf("=== TYPE=HALL: Found %d (total %d) ===", len(itemsHall), countHall)
	for i, it := range itemsHall {
		var dist float64
		if it.DistanceKm != nil {
			dist = *it.DistanceKm
		}
		t.Logf("[%d] %s (%s) - Rating: %.1f, Dist: %.2f km", i+1, it.Name, it.Type, it.AvgRating, dist)
		if it.Type != "HALL" {
			t.Errorf("Expected HALL, got %s", it.Type)
		}
	}

	// 3. Test HOTEL
	itemsHotel, countHotel, err := repo.GetRecommendations(ctx, dto.RecommendationParams{
		Lat:      12.9716,
		Lng:      77.5946,
		Type:     "HOTEL",
		RadiusKm: 50,
		Page:     0,
		Size:     10,
	})
	if err != nil {
		t.Fatalf("GetRecommendations HOTEL error: %v", err)
	}
	if len(itemsHotel) == 0 {
		t.Fatalf("GetRecommendations HOTEL returned 0 items (total=%d)", countHotel)
	}
	t.Logf("=== TYPE=HOTEL: Found %d (total %d) ===", len(itemsHotel), countHotel)
	for i, it := range itemsHotel {
		var dist float64
		if it.DistanceKm != nil {
			dist = *it.DistanceKm
		}
		t.Logf("[%d] %s (%s) - Rating: %.1f, Dist: %.2f km", i+1, it.Name, it.Type, it.AvgRating, dist)
		if it.Type != "HOTEL" {
			t.Errorf("Expected HOTEL, got %s", it.Type)
		}
	}

	// 4. Test with eventType = "WEDDING"
	itemsWed, countWed, err := repo.GetRecommendations(ctx, dto.RecommendationParams{
		Lat:       12.9716,
		Lng:       77.5946,
		Type:      "ALL",
		RadiusKm:  50,
		EventType: "WEDDING",
		Page:      0,
		Size:      10,
	})
	if err != nil {
		t.Fatalf("GetRecommendations WEDDING error: %v", err)
	}
	if len(itemsWed) == 0 {
		t.Fatalf("GetRecommendations WEDDING returned 0 items (total=%d)", countWed)
	}
	t.Logf("=== EVENT_TYPE=WEDDING: Found %d (total %d) ===", len(itemsWed), countWed)
	for _, it := range itemsWed {
		if len(it.EventCodes) > 0 {
			hasWedding := false
			for _, c := range it.EventCodes {
				if c == "WEDDING" {
					hasWedding = true
					break
				}
			}
			if !hasWedding {
				t.Errorf("Venue %s has events %v but neither empty nor contains WEDDING", it.Name, it.EventCodes)
			}
		}
	}
}

func TestRecommendationsDiscountFields(t *testing.T) {
	ctx, pool := openRecTestDB(t)
	acquireRecCouponLock(t, ctx, pool)
	hideRecActivePlatformCoupons(t, ctx, pool, "")

	ownerID := seedRecOwner(t, ctx, pool)
	fac1 := seedRecFacility(t, ctx, pool, ownerID, "Rec Discount Hall 1", "MARRIAGE_HALL", 5.0, 100000)
	fac2 := seedRecFacility(t, ctx, pool, ownerID, "Rec Discount Hotel 2", "HOTEL", 4.95, 5000)
	fac3 := seedRecFacility(t, ctx, pool, ownerID, "Rec Discount Hall 3", "MARRIAGE_HALL", 4.90, 120000)
	_ = seedRecFacility(t, ctx, pool, ownerID, "Rec No Discount Hall 4", "MARRIAGE_HALL", 4.85, 80000)

	repo := repository.New(pool)

	// Clean up any test coupons
	_, _ = pool.Exec(ctx, `DELETE FROM coupons WHERE code LIKE 'TEST_%' OR code LIKE 'ADMIN_REC_%' OR code LIKE 'SUPER_REC_%'`)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM coupons WHERE code LIKE 'TEST_%' OR code LIKE 'ADMIN_REC_%' OR code LIKE 'SUPER_REC_%'`)
	})

	// fac1: Admin coupon only
	_, err := pool.Exec(ctx, `
		INSERT INTO coupons (code, description, facility_id, discount_type, discount_value, is_active, is_deleted)
		VALUES ('ADMIN_REC_1', 'Admin 10% coupon', $1, 'PERCENT', 10, true, false)
	`, fac1)
	if err != nil {
		t.Fatalf("failed to insert admin coupon on fac1: %v", err)
	}

	// fac2: Super Admin coupon only
	_, err = pool.Exec(ctx, `
		INSERT INTO coupons (code, description, facility_id, discount_type, discount_value, is_active, is_deleted)
		VALUES ('SUPER_REC_2', 'Super Admin 20% coupon', $1, 'PERCENT', 20, true, false)
	`, fac2)
	if err != nil {
		t.Fatalf("failed to insert super admin coupon on fac2: %v", err)
	}

	// fac3: Both Admin and Super Admin coupons
	_, err = pool.Exec(ctx, `
		INSERT INTO coupons (code, description, facility_id, discount_type, discount_value, is_active, is_deleted)
		VALUES ('ADMIN_REC_BOTH', 'Admin 15% coupon', $1, 'PERCENT', 15, true, false)
	`, fac3)
	if err != nil {
		t.Fatalf("failed to insert admin coupon on fac3: %v", err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO coupons (code, description, facility_id, discount_type, discount_value, is_active, is_deleted)
		VALUES ('SUPER_REC_BOTH', 'Super 25% coupon', $1, 'PERCENT', 25, true, false)
	`, fac3)
	if err != nil {
		t.Fatalf("failed to insert super admin coupon on fac3: %v", err)
	}

	items, _, err := repo.GetRecommendations(ctx, dto.RecommendationParams{
		Lat:      12.9716,
		Lng:      77.5946,
		Type:     "ALL",
		RadiusKm: 50,
		Page:     0,
		Size:     50,
	})
	if err != nil {
		t.Fatalf("GetRecommendations error: %v", err)
	}

	var foundFac1, foundFac2, foundFac3, foundNone bool
	for _, v := range items {
		switch v.ID {
		case fac1:
			foundFac1 = true
			if v.AdminDiscountCouponCode == nil || *v.AdminDiscountCouponCode != "ADMIN_REC_1" {
				t.Errorf("rec fac1: expected AdminDiscountCouponCode 'ADMIN_REC_1', got %v", v.AdminDiscountCouponCode)
			}
			if v.AdminDiscountPercentage == nil || *v.AdminDiscountPercentage != 10 {
				t.Errorf("rec fac1: expected AdminDiscountPercentage 10, got %v", v.AdminDiscountPercentage)
			}
			if v.AdminDiscountPrice == nil || *v.AdminDiscountPrice <= 0 {
				t.Errorf("rec fac1: expected positive AdminDiscountPrice, got %v", v.AdminDiscountPrice)
			}
		case fac2:
			foundFac2 = true
			if v.AdminDiscountCouponCode == nil || *v.AdminDiscountCouponCode != "SUPER_REC_2" {
				t.Errorf("rec fac2: expected AdminDiscountCouponCode 'SUPER_REC_2', got %v", v.AdminDiscountCouponCode)
			}
			if v.AdminDiscountPercentage == nil || *v.AdminDiscountPercentage != 20 {
				t.Errorf("rec fac2: expected AdminDiscountPercentage 20, got %v", v.AdminDiscountPercentage)
			}
			if v.StartingPrice != nil && *v.StartingPrice > 0 {
				if v.AdminDiscountPrice == nil || *v.AdminDiscountPrice <= 0 {
					t.Errorf("rec fac2: expected positive AdminDiscountPrice, got %v", v.AdminDiscountPrice)
				}
			}
		case fac3:
			foundFac3 = true
			if v.AdminDiscountCouponCode == nil || *v.AdminDiscountCouponCode != "SUPER_REC_BOTH" {
				t.Errorf("rec fac3: expected AdminDiscountCouponCode 'SUPER_REC_BOTH', got %v", v.AdminDiscountCouponCode)
			}
			if v.AdminDiscountPercentage == nil || *v.AdminDiscountPercentage != 25 {
				t.Errorf("rec fac3: expected AdminDiscountPercentage 25, got %v", v.AdminDiscountPercentage)
			}
		default:
			if v.AdminDiscountCouponCode == nil || (v.AdminDiscountCouponCode != nil && *v.AdminDiscountCouponCode == "ALLHALLSDIWALI") {
				foundNone = true
			}
		}
	}

	if !foundFac1 {
		t.Errorf("recommendation fac1 (%s) not found in response", fac1)
	}
	if !foundFac2 {
		t.Errorf("recommendation fac2 (%s) not found in response", fac2)
	}
	if !foundFac3 {
		t.Errorf("recommendation fac3 (%s) not found in response", fac3)
	}
	if !foundNone {
		t.Errorf("expected at least one recommendation venue with no discounts")
	}
}

func TestPlatformOffersCouponInRecommendations(t *testing.T) {
	ctx, pool := openRecTestDB(t)
	acquireRecCouponLock(t, ctx, pool)
	hideRecActivePlatformCoupons(t, ctx, pool, "TEST_ALLHALLSDIWALI")

	ownerID := seedRecOwner(t, ctx, pool)
	seedRecFacility(t, ctx, pool, ownerID, "Rec Platform Offer Hall", "MARRIAGE_HALL", 5.0, 100000)

	repo := repository.New(pool)

	// Clean up any test coupons
	_, _ = pool.Exec(ctx, `DELETE FROM coupons WHERE code LIKE 'TEST_%'`)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM coupons WHERE code LIKE 'TEST_%'`)
	})

	// Insert platform-wide ALL-venues coupon matching user's exact example
	_, err := pool.Exec(ctx, `
		INSERT INTO coupons (code, description, facility_type, discount_type, discount_value, max_discount, is_active, is_deleted)
		VALUES ('TEST_ALLHALLSDIWALI', '10% off at any venue', 'ALL', 'PERCENT', 10, 5000, true, false)
	`)
	if err != nil {
		t.Fatalf("failed to insert test coupon: %v", err)
	}

	items, _, err := repo.GetRecommendations(ctx, dto.RecommendationParams{
		Lat:      12.9716,
		Lng:      77.5946,
		Type:     "ALL",
		RadiusKm: 50,
		Page:     0,
		Size:     10,
	})
	if err != nil {
		t.Fatalf("GetRecommendations error: %v", err)
	}

	if len(items) == 0 {
		t.Fatalf("expected recommendation items in response")
	}

	for _, v := range items {
		if v.AdminDiscountCouponCode == nil || (*v.AdminDiscountCouponCode != "TEST_ALLHALLSDIWALI" && *v.AdminDiscountCouponCode != "ALLHALLSDIWALI") {
			t.Errorf("recommendation item %s (%s): expected AdminDiscountCouponCode 'TEST_ALLHALLSDIWALI' or 'ALLHALLSDIWALI', got %v", v.ID, v.Name, v.AdminDiscountCouponCode)
		}
		if v.AdminDiscountPercentage == nil || *v.AdminDiscountPercentage < 10 {
			t.Errorf("recommendation item %s: expected AdminDiscountPercentage >= 10, got %v", v.ID, v.AdminDiscountPercentage)
		}
		if v.StartingPrice != nil && *v.StartingPrice > 0 {
			if v.AdminDiscountPrice == nil || *v.AdminDiscountPrice <= 0 {
				t.Errorf("recommendation item %s: expected positive AdminDiscountPrice, got %v", v.ID, v.AdminDiscountPrice)
			}
		}
	}
}
