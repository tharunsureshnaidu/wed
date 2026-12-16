package repository

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/database"
)

func TestFavouriteFacilityJSONHasEveryCardField(t *testing.T) {
	item := FavouriteFacility{
		Images: []FavouriteImage{},
	}
	b, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{
		"id", "name", "type", "city", "fullAddress",
		"avgRating", "reviewCount", "starRating", "capacityPax",
		"basePricePerDay", "startingPrice",
		"discountPercent", "discountLabel", "discountedPrice", "hasDiscount",
		"coverImage", "images",
	} {
		if _, ok := got[field]; !ok {
			t.Errorf("/users/me/favourites is missing %q required by client cards", field)
		}
	}
}

func TestDeriveFavouriteCoverImage(t *testing.T) {
	if got := deriveFavouriteCoverImage(nil); got != nil {
		t.Fatalf("expected nil for nil slice, got %q", *got)
	}
	if got := deriveFavouriteCoverImage([]FavouriteImage{{ID: "1", URL: "   ", IsCover: true}}); got != nil {
		t.Fatalf("expected nil for whitespace URLs, got %q", *got)
	}

	gotExplicit := deriveFavouriteCoverImage([]FavouriteImage{
		{ID: "1", URL: "https://cdn.example.net/gallery-1.jpg", IsCover: false, SortOrder: 0},
		{ID: "2", URL: "  https://cdn.example.net/cover.jpg  ", IsCover: true, SortOrder: 1},
	})
	if gotExplicit == nil || *gotExplicit != "https://cdn.example.net/cover.jpg" {
		t.Fatalf("expected cover image to win, got %v", gotExplicit)
	}

	gotFallback := deriveFavouriteCoverImage([]FavouriteImage{
		{ID: "1", URL: "  ", IsCover: true, SortOrder: 0},
		{ID: "2", URL: "https://cdn.example.net/first-valid.jpg", IsCover: false, SortOrder: 1},
	})
	if gotFallback == nil || *gotFallback != "https://cdn.example.net/first-valid.jpg" {
		t.Fatalf("expected first non-empty image fallback, got %v", gotFallback)
	}
}

func TestFavouriteFacilityApplyDiscount(t *testing.T) {
	pctZero := 0.0
	fZero := FavouriteFacility{DiscountPercent: &pctZero}
	fZero.applyDiscount()
	if fZero.HasDiscount || fZero.DiscountedPrice != nil {
		t.Fatalf("expected no discount for 0%%, got %+v", fZero)
	}

	pct15 := 15.0
	fNoPrice := FavouriteFacility{DiscountPercent: &pct15}
	fNoPrice.applyDiscount()
	if !fNoPrice.HasDiscount || fNoPrice.DiscountedPrice != nil {
		t.Fatalf("expected HasDiscount=true and nil DiscountedPrice without StartingPrice, got %+v", fNoPrice)
	}

	price := 4500.0
	fValid := FavouriteFacility{StartingPrice: &price, DiscountPercent: &pct15}
	fValid.applyDiscount()
	if !fValid.HasDiscount || fValid.DiscountedPrice == nil || *fValid.DiscountedPrice != 3825 {
		t.Fatalf("expected discountedPrice=3825, got %+v", fValid)
	}
}

func TestListFavouritesIntegration(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL to run")
	}

	ctx := context.Background()
	pool, err := database.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("database connect: %v", err)
	}
	defer pool.Close()

	repo := New(pool)

	var ownerID, custID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (email, password_hash, full_name, phone_number, is_email_verified, status)
		 VALUES ($1, 'hash', 'Owner', '9111111111', TRUE, 'ACTIVE') RETURNING id`,
		"fav-owner@test.local",
	).Scan(&ownerID); err != nil {
		t.Fatalf("insert owner: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (email, password_hash, full_name, phone_number, is_email_verified, status)
		 VALUES ($1, 'hash', 'Customer', '9222222222', TRUE, 'ACTIVE') RETURNING id`,
		"fav-cust@test.local",
	).Scan(&custID); err != nil {
		t.Fatalf("insert customer: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id IN ($1, $2)`, ownerID, custID)
	})

	var custProfileID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO user_profiles (id, first_name) VALUES ($1, 'Cust') RETURNING id`, custID,
	).Scan(&custProfileID); err != nil {
		t.Fatalf("insert profile: %v", err)
	}

	var hallID, hotelID string
	if err := pool.QueryRow(ctx,
		`INSERT INTO facilities (owner_id, name, type, city, full_address, avg_rating, review_count, capacity_pax, base_price_per_day, discount_percent, status)
		 VALUES ($1, 'Fav Hall', 'MARRIAGE_HALL', 'Bengaluru', 'MG Road', 4.8, 12, 400, 50000, 10, 'APPROVED') RETURNING id::text`,
		ownerID,
	).Scan(&hallID); err != nil {
		t.Fatalf("insert hall: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO facilities (owner_id, name, type, city, full_address, avg_rating, review_count, star_rating, status)
		 VALUES ($1, 'Fav Hotel', 'HOTEL', 'Bengaluru', 'Residency Road', 4.9, 18, 5, 'APPROVED') RETURNING id::text`,
		ownerID,
	).Scan(&hotelID); err != nil {
		t.Fatalf("insert hotel: %v", err)
	}

	if _, err := pool.Exec(ctx,
		`INSERT INTO room_types (facility_id, name, capacity_adults, base_price_per_night, total_rooms) VALUES ($1::uuid, 'Deluxe', 2, 4500, 5)`,
		hotelID,
	); err != nil {
		t.Fatalf("insert room type: %v", err)
	}

	if _, err := pool.Exec(ctx,
		`INSERT INTO facility_images (facility_id, url, is_cover, sort_order, status)
		 VALUES ($1::uuid, 'https://images.unsplash.com/hall-cover.jpg', TRUE, 0, 'READY'),
		        ($2::uuid, 'https://images.unsplash.com/hotel-cover.jpg', TRUE, 0, 'READY')`,
		hallID, hotelID,
	); err != nil {
		t.Fatalf("insert images: %v", err)
	}

	if _, err := pool.Exec(ctx,
		`INSERT INTO favourite_facilities (user_profile_id, facility_id) VALUES ($1, $2::uuid), ($1, $3::uuid)`,
		custProfileID, hallID, hotelID,
	); err != nil {
		t.Fatalf("insert favourites: %v", err)
	}

	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM favourite_facilities WHERE user_profile_id = $1`, custProfileID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM facilities WHERE id IN ($1::uuid, $2::uuid)`, hallID, hotelID)
	})

	items, err := repo.ListFavourites(ctx, custProfileID, "")
	if err != nil {
		t.Fatalf("ListFavourites: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 favourites, got %d", len(items))
	}
	for _, it := range items {
		if it.CoverImage == nil || *it.CoverImage == "" {
			t.Fatalf("expected CoverImage for %s (%s), got nil", it.ID, it.Name)
		}
		if len(it.Images) == 0 {
			t.Fatalf("expected Images slice for %s, got empty", it.ID)
		}
		if it.StartingPrice == nil || *it.StartingPrice <= 0 {
			t.Fatalf("expected StartingPrice > 0 for %s, got %v", it.ID, it.StartingPrice)
		}
	}
}
