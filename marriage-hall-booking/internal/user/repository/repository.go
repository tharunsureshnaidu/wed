package repository

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/venuetype"
)

var (
	ErrNotFound    = errors.New("not found")
	ErrPhoneExists = errors.New("phone number already exists")
)

type Repo struct{ db *pgxpool.Pool }

func New(db *pgxpool.Pool) *Repo { return &Repo{db: db} }

type Profile struct {
	ID        int64   `json:"id"`
	FirstName string  `json:"firstName"`
	LastName  *string `json:"lastName"`
	AvatarURL *string `json:"avatarUrl"`
	KycStatus string  `json:"kycStatus"`
	Bio       *string `json:"bio"`

	// Account-level fields, joined from users so /me is a single call.
	Email         *string    `json:"email"`
	PhoneNumber   *string    `json:"phoneNumber"`
	Status        string     `json:"status"`
	EmailVerified bool       `json:"emailVerified"`
	PhoneVerified bool       `json:"phoneVerified"`
	MemberSince   *time.Time `json:"memberSince"`
	Roles         []string   `json:"roles"`
	Addresses     []Address  `json:"addresses"`
}

type Address struct {
	ID      int64   `json:"id"`
	Street  *string `json:"street"`
	City    *string `json:"city"`
	State   *string `json:"state"`
	ZipCode *string `json:"zipCode"`
	Country *string `json:"country"`
}

// EnsureProfile creates the profile row if it is missing. Called at registration,
// and again on first read so an account created before this existed still works.
func (r *Repo) EnsureProfile(ctx context.Context, userID int64, firstName string, lastName *string) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO user_profiles (id, first_name, last_name) VALUES ($1, $2, $3)
		 ON CONFLICT (id) DO NOTHING`, userID, firstName, lastName)
	return err
}

// AddAddress saves one address against the profile. The profile must exist
// already - EnsureProfile first. a.ID is ignored.
func (r *Repo) AddAddress(ctx context.Context, userID int64, a Address) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO addresses (user_profile_id, street, city, state, zip_code, country)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		userID, a.Street, a.City, a.State, a.ZipCode, a.Country)
	return err
}

func (r *Repo) Get(ctx context.Context, userID int64) (*Profile, error) {
	var p Profile
	err := r.db.QueryRow(ctx,
		`SELECT p.id, p.first_name, p.last_name, p.avatar_url, p.kyc_status, p.bio,
		        u.email, u.phone_number, u.status,
		        u.is_email_verified, u.is_phone_verified, u.created_at
		 FROM user_profiles p JOIN users u ON u.id = p.id
		 WHERE p.id = $1 AND p.is_deleted = FALSE`, userID).
		Scan(&p.ID, &p.FirstName, &p.LastName, &p.AvatarURL, &p.KycStatus, &p.Bio,
			&p.Email, &p.PhoneNumber, &p.Status,
			&p.EmailVerified, &p.PhoneVerified, &p.MemberSince)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	rows, err := r.db.Query(ctx,
		`SELECT r.role_name FROM user_roles ur JOIN roles r ON r.id = ur.role_id
		 WHERE ur.user_id = $1 ORDER BY r.id`, userID)
	if err != nil {
		return nil, err
	}
	p.Roles = []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return nil, err
		}
		p.Roles = append(p.Roles, s)
	}
	rows.Close()

	arows, err := r.db.Query(ctx,
		`SELECT id, street, city, state, zip_code, country FROM addresses
		 WHERE user_profile_id = $1 AND is_deleted = FALSE ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer arows.Close()
	p.Addresses = []Address{}
	for arows.Next() {
		var a Address
		if err := arows.Scan(&a.ID, &a.Street, &a.City, &a.State, &a.ZipCode, &a.Country); err != nil {
			return nil, err
		}
		p.Addresses = append(p.Addresses, a)
	}
	return &p, arows.Err()
}

func (r *Repo) Update(ctx context.Context, userID int64, firstName string, lastName, bio *string) error {
	tag, err := r.db.Exec(ctx,
		`UPDATE user_profiles SET first_name = $2, last_name = $3, bio = $4,
		    updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND is_deleted = FALSE`, userID, firstName, lastName, bio)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repo) UpdateAvatar(ctx context.Context, userID int64, avatarURL *string) error {
	tag, err := r.db.Exec(ctx,
		`UPDATE user_profiles SET avatar_url = $2, updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND is_deleted = FALSE`, userID, avatarURL)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// PhoneExistsForOtherUser checks uniqueness across all user rows (including soft-deleted)
// because the database UNIQUE constraint on users.phone_number spans every row.
func (r *Repo) PhoneExistsForOtherUser(ctx context.Context, phone string, excludeUserID int64) (bool, error) {
	var exists bool
	err := r.db.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM users WHERE phone_number = $1 AND id <> $2)`,
		phone, excludeUserID).Scan(&exists)
	return exists, err
}

// UpdatePhoneNumber updates the authenticated user's verified phone number.
// Returns ErrPhoneExists on a concurrent UNIQUE violation (SQLSTATE 23505).
func (r *Repo) UpdatePhoneNumber(ctx context.Context, userID int64, phone string) error {
	tag, err := r.db.Exec(ctx,
		`UPDATE users
		    SET phone_number = $2,
		        is_phone_verified = TRUE,
		        status = CASE WHEN status = 'PENDING_VERIFICATION' THEN 'ACTIVE' ELSE status END,
		        updated_at = CURRENT_TIMESTAMP
		  WHERE id = $1 AND is_deleted = FALSE`,
		userID, phone)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrPhoneExists
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SoftDelete marks the profile and the account deleted. Rows are kept because
// bookings and payments reference this user and must stay auditable.
func (r *Repo) SoftDelete(ctx context.Context, userID int64) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx,
		`UPDATE user_profiles SET is_deleted = TRUE, updated_at = CURRENT_TIMESTAMP WHERE id = $1`,
		userID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE users SET is_deleted = TRUE, status = 'INACTIVE', updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1`, userID); err != nil {
		return err
	}
	// Deleting the account must also end every live session.
	if _, err := tx.Exec(ctx,
		`UPDATE refresh_tokens SET revoked = TRUE WHERE user_id = $1 AND revoked = FALSE`,
		userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// --- favourites ---

func (r *Repo) GetFacilityStoredType(ctx context.Context, facilityID string) (string, error) {
	var storedType string
	err := r.db.QueryRow(ctx,
		`SELECT type FROM facilities WHERE id = $1 AND is_deleted = FALSE`,
		facilityID).Scan(&storedType)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return storedType, err
}

func (r *Repo) AddFavourite(ctx context.Context, userID int64, facilityID string) error {
	var exists bool
	if err := r.db.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM facilities WHERE id = $1 AND is_deleted = FALSE)`,
		facilityID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	_ = r.EnsureProfile(ctx, userID, "User", nil)
	_, err := r.db.Exec(ctx,
		`INSERT INTO favourite_facilities (user_profile_id, facility_id) VALUES ($1, $2)
		 ON CONFLICT (user_profile_id, facility_id) DO NOTHING`, userID, facilityID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return ErrNotFound
	}
	return err
}

func (r *Repo) RemoveFavourite(ctx context.Context, userID int64, facilityID string) error {
	_, err := r.db.Exec(ctx,
		`DELETE FROM favourite_facilities WHERE user_profile_id = $1 AND facility_id = $2`,
		userID, facilityID)
	return err
}

func (r *Repo) RemoveFavouriteTyped(ctx context.Context, userID int64, facilityID string, storedType string) error {
	_, err := r.db.Exec(ctx,
		`DELETE FROM favourite_facilities
		  WHERE user_profile_id = $1
		    AND facility_id = $2
		    AND EXISTS (
		        SELECT 1 FROM facilities
		         WHERE id = $2
		           AND type = $3
		    )`,
		userID, facilityID, storedType)
	return err
}

type FavouriteImage struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	IsCover   bool   `json:"isCover"`
	SortOrder int    `json:"sortOrder"`
}

type FavouriteFacility struct {
	ID              string           `json:"id"`
	Name            string           `json:"name"`
	Type            string           `json:"type"`
	City            *string          `json:"city"`
	FullAddress     *string          `json:"fullAddress"`
	AvgRating       float64          `json:"avgRating"`
	ReviewCount     int              `json:"reviewCount"`
	StarRating      *int             `json:"starRating"`
	CapacityPax     *int             `json:"capacityPax"`
	BasePricePerDay *float64         `json:"basePricePerDay"`
	StartingPrice   *float64         `json:"startingPrice"`
	DiscountPercent *float64         `json:"discountPercent"`
	DiscountLabel   *string          `json:"discountLabel"`
	DiscountedPrice *float64         `json:"discountedPrice"`
	HasDiscount     bool             `json:"hasDiscount"`
	CoverImage      *string          `json:"coverImage"`
	Images          []FavouriteImage `json:"images"`
}

func (f *FavouriteFacility) applyDiscount() {
	if f.DiscountPercent == nil || *f.DiscountPercent <= 0 {
		return
	}
	f.HasDiscount = true
	if f.StartingPrice == nil {
		return
	}
	d := math.Round(*f.StartingPrice * (100 - *f.DiscountPercent) / 100)
	f.DiscountedPrice = &d
}

func deriveFavouriteCoverImage(images []FavouriteImage) *string {
	for _, img := range images {
		if img.IsCover && strings.TrimSpace(img.URL) != "" {
			c := strings.TrimSpace(img.URL)
			return &c
		}
	}
	for _, img := range images {
		if strings.TrimSpace(img.URL) != "" {
			c := strings.TrimSpace(img.URL)
			return &c
		}
	}
	return nil
}

func (r *Repo) loadFavouriteImages(ctx context.Context, ids []string) (map[string][]FavouriteImage, error) {
	out := make(map[string][]FavouriteImage, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.db.Query(ctx, `
		SELECT facility_id::text, id::text, url, is_cover, sort_order
		  FROM facility_images
		 WHERE facility_id = ANY($1::uuid[])
		   AND COALESCE(status, 'READY') <> 'FAILED'
		 ORDER BY facility_id, is_cover DESC, sort_order ASC, created_at ASC`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var fid string
		var im FavouriteImage
		if err := rows.Scan(&fid, &im.ID, &im.URL, &im.IsCover, &im.SortOrder); err != nil {
			return nil, err
		}
		out[fid] = append(out[fid], im)
	}
	return out, rows.Err()
}

func (r *Repo) ListFavourites(ctx context.Context, userID int64, typeFilter string) ([]FavouriteFacility, error) {
	rows, err := r.db.Query(ctx,
		`SELECT f.id::text, f.name, f.type, f.city, f.full_address,
		        COALESCE(f.avg_rating, 0), COALESCE(f.review_count, 0),
		        f.star_rating, f.capacity_pax, f.base_price_per_day,
		        CASE WHEN f.type = 'MARRIAGE_HALL' THEN f.base_price_per_day
		             ELSE (SELECT MIN(rt.base_price_per_night) FROM room_types rt
		                    WHERE rt.facility_id = f.id AND rt.is_deleted = FALSE)
		        END AS starting_price,
		        CASE WHEN f.discount_valid_until IS NULL OR f.discount_valid_until > CURRENT_TIMESTAMP
		             THEN f.discount_percent END AS discount_percent,
		        CASE WHEN f.discount_valid_until IS NULL OR f.discount_valid_until > CURRENT_TIMESTAMP
		             THEN f.discount_label END AS discount_label
		 FROM favourite_facilities ff JOIN facilities f ON f.id = ff.facility_id
		 WHERE ff.user_profile_id = $1 AND f.is_deleted = FALSE
		   AND ($2 = '' OR f.type = $2)
		 ORDER BY ff.created_at DESC`, userID, typeFilter)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []FavouriteFacility{}
	ids := make([]string, 0)
	for rows.Next() {
		var f FavouriteFacility
		if err := rows.Scan(
			&f.ID, &f.Name, &f.Type, &f.City, &f.FullAddress,
			&f.AvgRating, &f.ReviewCount,
			&f.StarRating, &f.CapacityPax, &f.BasePricePerDay,
			&f.StartingPrice, &f.DiscountPercent, &f.DiscountLabel,
		); err != nil {
			return nil, err
		}
		f.Type = venuetype.API(f.Type)
		f.applyDiscount()
		f.Images = []FavouriteImage{}
		ids = append(ids, f.ID)
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(ids) == 0 {
		return out, nil
	}

	imagesByFacility, err := r.loadFavouriteImages(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if imgs, ok := imagesByFacility[out[i].ID]; ok && len(imgs) > 0 {
			out[i].Images = imgs
			out[i].CoverImage = deriveFavouriteCoverImage(imgs)
		}
	}
	return out, nil
}
