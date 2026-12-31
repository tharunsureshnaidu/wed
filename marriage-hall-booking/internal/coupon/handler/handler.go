// Package handler serves coupon CRUD for vendors and admins.
//
// No service layer: a coupon is a flat table with validation, which is the
// shape internal/vendors and internal/quote already use.
package handler

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/coupon"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/middleware"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/response"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/storage"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/validate"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/venuetype"
)

type Handler struct {
	db     *pgxpool.Pool
	signer *jwt.Signer
	store  storage.Store

	// OnCouponCreated announces a new coupon: to customers near the venue it
	// is scoped to, or - for an all-halls coupon - to every customer. Nil
	// disables the announcement entirely.
	OnCouponCreated func(ctx context.Context, c Created)
}

// Created is what the announcement needs to say what the offer is.
type Created struct {
	ID            string
	Code          string
	FacilityID    string // empty for an all-halls coupon
	DiscountType  string
	DiscountValue float64
	MaxDiscount   *float64
	CreatedBy     int64
}

func New(db *pgxpool.Pool, signer *jwt.Signer, store ...storage.Store) *Handler {
	h := &Handler{db: db, signer: signer}
	if len(store) > 0 {
		h.store = store[0]
	}
	return h
}

func (h *Handler) getStore() storage.Store {
	if h.store != nil {
		return h.store
	}
	return storage.NewLocal("uploads", os.Getenv("PUBLIC_BASE_URL"))
}

const maxBannerImageSize = 5 << 20 // 5 MB upload limit

var bannerImageTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

func (h *Handler) Register(mux *http.ServeMux) {
	auth := middleware.RequireAuth(h.signer)
	// "Vendor" is ROLE_HALL_OWNER - there is no ROLE_VENDOR in this codebase.
	owner := func(fn http.HandlerFunc) http.Handler {
		return middleware.Chain(fn, auth,
			middleware.RequireRole(domain.RoleHallOwner, domain.RoleAdmin, domain.RoleSuperAdmin))
	}

	mux.Handle("POST /api/v1/coupons", owner(h.create))
	mux.Handle("GET /api/v1/coupons", owner(h.list))
	mux.Handle("PUT /api/v1/coupons/{id}", owner(func(w http.ResponseWriter, r *http.Request) { h.save(w, r, false) }))
	mux.Handle("DELETE /api/v1/coupons/{id}", owner(func(w http.ResponseWriter, r *http.Request) { h.remove(w, r, false) }))

	// Coupon cards for app screen (public endpoint: no token required; optional auth when signed in)
	mux.Handle("GET /api/v1/coupons/available", middleware.OptionalAuth(h.signer)(http.HandlerFunc(h.listAvailable)))

	// Any signed-in customer can check a code before booking.
	mux.Handle("POST /api/v1/coupons/validate", auth(http.HandlerFunc(h.validateCode)))
	// Public: the offers a venue's page can show, for a visitor who is not
	// signed in. What it lists is exactly what checkout accepts - both use
	// coupon.AppliesSQL.
	//
	// Its own path rather than /available: that one is the signed-in card list
	// and filters by the caller's saved location, which a logged-out visitor
	// does not have. Registering both on one pattern panics ServeMux at start.
	mux.HandleFunc("GET /api/v1/coupons/offers", h.available)

	// Admin coupons for every marriage hall. Their own routes, with no
	// facilityId in the request at all, rather than "leave facilityId out on
	// POST /coupons" - which used to create a coupon valid on hotels too.
	admin := func(fn http.HandlerFunc) http.Handler {
		return middleware.Chain(fn, auth, middleware.RequireRole(domain.RoleAdmin, domain.RoleSuperAdmin))
	}
	mux.Handle("POST /api/v1/admin/coupons", admin(h.adminCreate))
	mux.Handle("GET /api/v1/admin/coupons", admin(h.adminList))
	mux.Handle("PUT /api/v1/admin/coupons/{id}", admin(func(w http.ResponseWriter, r *http.Request) { h.save(w, r, true) }))
	mux.Handle("DELETE /api/v1/admin/coupons/{id}", admin(func(w http.ResponseWriter, r *http.Request) { h.remove(w, r, true) }))
}

// hallType is the stored facility type an admin coupon applies to. Halls only
// for now; the column takes HOTEL too, so a hotel-wide coupon needs no
// migration - only a route.
const hallType = "MARRIAGE_HALL"

// scopeAll is the facility_type an admin coupon carries when it applies to
// every venue, hall and hotel alike. A value rather than NULL, so the scope
// CHECK still guarantees no coupon means "applies nowhere".
const scopeAll = "ALL"

// adminScope maps the appliesTo a request may send onto the stored
// facility_type. HALL is the default: every admin coupon before this field
// existed was a halls-only coupon, and an omitted value must not silently
// widen those to hotels too.
func adminScope(appliesTo string) (string, bool) {
	switch strings.ToUpper(strings.TrimSpace(appliesTo)) {
	case "", venuetype.Hall, venuetype.StoredHall:
		return hallType, true
	case venuetype.Hotel:
		return venuetype.Hotel, true
	case scopeAll:
		return scopeAll, true
	}
	return "", false
}

type couponReq struct {
	Code             string   `json:"code"`
	Description      *string  `json:"description"`
	FacilityID       *string  `json:"facilityId"`
	DiscountType     string   `json:"discountType"`
	DiscountValue    float64  `json:"discountValue"`
	MaxDiscount      *float64 `json:"maxDiscount"`
	MinBookingAmount *float64 `json:"minBookingAmount"`
	ValidFrom        *string  `json:"validFrom"`
	ValidUntil       *string  `json:"validUntil"`
	StartDate        *string  `json:"start_date"`
	EndDate          *string  `json:"end_date"`
	StartDateCamel   *string  `json:"startDate"`
	EndDateCamel     *string  `json:"endDate"`
	UsageLimit       *int     `json:"usageLimit"`
	IsActive         *bool    `json:"isActive"`

	// AppliesTo scopes an admin coupon: HALL (the default), HOTEL, or ALL for
	// every venue. Ignored on a vendor coupon, which is scoped by ownership.
	AppliesTo *string `json:"appliesTo"`

	BannerImage         *string `json:"bannerImage"`
	BannerImageURL      *string `json:"bannerImageUrl"`
	BannerImageSnake    *string `json:"banner_image"`
	BannerImageURLSnake *string `json:"banner_image_url"`
}

func (r *couponReq) bannerValue() *string {
	for _, s := range []*string{r.BannerImage, r.BannerImageURL, r.BannerImageSnake, r.BannerImageURLSnake} {
		if s != nil && strings.TrimSpace(*s) != "" {
			trimmed := strings.TrimSpace(*s)
			return &trimmed
		}
	}
	return nil
}

func (h *Handler) decodeCouponReq(w http.ResponseWriter, r *http.Request) (*couponReq, *multipart.FileHeader, bool) {
	var req couponReq
	var fh *multipart.FileHeader

	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, maxBannerImageSize+1<<20)
		if err := r.ParseMultipartForm(maxBannerImageSize); err != nil {
			response.Error(w, http.StatusBadRequest, "Banner image exceeds 5 MB limit or form is malformed", "VALIDATION_ERROR")
			return nil, nil, false
		}

		if blob := r.FormValue("data"); blob != "" {
			if err := json.Unmarshal([]byte(blob), &req); err != nil {
				response.Error(w, http.StatusBadRequest, "The data part is not valid JSON: "+err.Error(), "VALIDATION_ERROR")
				return nil, nil, false
			}
		} else {
			if v := strings.TrimSpace(r.FormValue("code")); v != "" {
				req.Code = v
			}
			if v := strings.TrimSpace(r.FormValue("description")); v != "" {
				req.Description = &v
			}
			if v := strings.TrimSpace(r.FormValue("facilityId")); v != "" {
				req.FacilityID = &v
			} else if v := strings.TrimSpace(r.FormValue("facility_id")); v != "" {
				req.FacilityID = &v
			}
			if v := strings.TrimSpace(r.FormValue("discountType")); v != "" {
				req.DiscountType = v
			} else if v := strings.TrimSpace(r.FormValue("discount_type")); v != "" {
				req.DiscountType = v
			}
			if v := strings.TrimSpace(r.FormValue("discountValue")); v != "" {
				f, err := strconv.ParseFloat(v, 64)
				if err != nil {
					response.Error(w, http.StatusBadRequest, "discountValue must be a valid number", "VALIDATION_ERROR")
					return nil, nil, false
				}
				req.DiscountValue = f
			} else if v := strings.TrimSpace(r.FormValue("discount_value")); v != "" {
				f, err := strconv.ParseFloat(v, 64)
				if err != nil {
					response.Error(w, http.StatusBadRequest, "discount_value must be a valid number", "VALIDATION_ERROR")
					return nil, nil, false
				}
				req.DiscountValue = f
			}
			if v := strings.TrimSpace(r.FormValue("maxDiscount")); v != "" {
				f, err := strconv.ParseFloat(v, 64)
				if err != nil {
					response.Error(w, http.StatusBadRequest, "maxDiscount must be a valid number", "VALIDATION_ERROR")
					return nil, nil, false
				}
				req.MaxDiscount = &f
			} else if v := strings.TrimSpace(r.FormValue("max_discount")); v != "" {
				f, err := strconv.ParseFloat(v, 64)
				if err != nil {
					response.Error(w, http.StatusBadRequest, "max_discount must be a valid number", "VALIDATION_ERROR")
					return nil, nil, false
				}
				req.MaxDiscount = &f
			}
			if v := strings.TrimSpace(r.FormValue("minBookingAmount")); v != "" {
				f, err := strconv.ParseFloat(v, 64)
				if err != nil {
					response.Error(w, http.StatusBadRequest, "minBookingAmount must be a valid number", "VALIDATION_ERROR")
					return nil, nil, false
				}
				req.MinBookingAmount = &f
			} else if v := strings.TrimSpace(r.FormValue("min_booking_amount")); v != "" {
				f, err := strconv.ParseFloat(v, 64)
				if err != nil {
					response.Error(w, http.StatusBadRequest, "min_booking_amount must be a valid number", "VALIDATION_ERROR")
					return nil, nil, false
				}
				req.MinBookingAmount = &f
			}
			if v := strings.TrimSpace(r.FormValue("validFrom")); v != "" {
				req.ValidFrom = &v
			} else if v := strings.TrimSpace(r.FormValue("valid_from")); v != "" {
				req.ValidFrom = &v
			} else if v := strings.TrimSpace(r.FormValue("start_date")); v != "" {
				req.ValidFrom = &v
			} else if v := strings.TrimSpace(r.FormValue("startDate")); v != "" {
				req.ValidFrom = &v
			}
			if v := strings.TrimSpace(r.FormValue("validUntil")); v != "" {
				req.ValidUntil = &v
			} else if v := strings.TrimSpace(r.FormValue("valid_until")); v != "" {
				req.ValidUntil = &v
			} else if v := strings.TrimSpace(r.FormValue("end_date")); v != "" {
				req.ValidUntil = &v
			} else if v := strings.TrimSpace(r.FormValue("endDate")); v != "" {
				req.ValidUntil = &v
			}
			if v := strings.TrimSpace(r.FormValue("usageLimit")); v != "" {
				n, err := strconv.Atoi(v)
				if err != nil {
					response.Error(w, http.StatusBadRequest, "usageLimit must be a valid integer", "VALIDATION_ERROR")
					return nil, nil, false
				}
				req.UsageLimit = &n
			} else if v := strings.TrimSpace(r.FormValue("usage_limit")); v != "" {
				n, err := strconv.Atoi(v)
				if err != nil {
					response.Error(w, http.StatusBadRequest, "usage_limit must be a valid integer", "VALIDATION_ERROR")
					return nil, nil, false
				}
				req.UsageLimit = &n
			}
			if v := strings.TrimSpace(r.FormValue("isActive")); v != "" {
				switch strings.ToLower(v) {
				case "true", "1":
					b := true
					req.IsActive = &b
				case "false", "0":
					b := false
					req.IsActive = &b
				default:
					response.Error(w, http.StatusBadRequest, "isActive must be true or false", "VALIDATION_ERROR")
					return nil, nil, false
				}
			} else if v := strings.TrimSpace(r.FormValue("is_active")); v != "" {
				switch strings.ToLower(v) {
				case "true", "1":
					b := true
					req.IsActive = &b
				case "false", "0":
					b := false
					req.IsActive = &b
				default:
					response.Error(w, http.StatusBadRequest, "is_active must be true or false", "VALIDATION_ERROR")
					return nil, nil, false
				}
			}
			if v := strings.TrimSpace(r.FormValue("appliesTo")); v != "" {
				req.AppliesTo = &v
			} else if v := strings.TrimSpace(r.FormValue("applies_to")); v != "" {
				req.AppliesTo = &v
			}
			if v := strings.TrimSpace(r.FormValue("bannerImage")); v != "" {
				req.BannerImage = &v
			} else if v := strings.TrimSpace(r.FormValue("banner_image")); v != "" {
				req.BannerImage = &v
			} else if v := strings.TrimSpace(r.FormValue("bannerImageUrl")); v != "" {
				req.BannerImage = &v
			} else if v := strings.TrimSpace(r.FormValue("banner_image_url")); v != "" {
				req.BannerImage = &v
			}
		}

		if r.MultipartForm != nil {
			for _, key := range []string{"banner_image", "bannerImage", "banner", "image", "file"} {
				if fhs := r.MultipartForm.File[key]; len(fhs) > 0 {
					fh = fhs[0]
					break
				}
			}
		}
		normalizeDates(&req)
		return &req, fh, true
	}

	if !httpx.Decode(w, r, &req) {
		return nil, nil, false
	}
	normalizeDates(&req)
	return &req, nil, true
}

func normalizeDates(req *couponReq) {
	if req.ValidFrom == nil {
		if req.StartDate != nil && strings.TrimSpace(*req.StartDate) != "" {
			v := strings.TrimSpace(*req.StartDate)
			req.ValidFrom = &v
		} else if req.StartDateCamel != nil && strings.TrimSpace(*req.StartDateCamel) != "" {
			v := strings.TrimSpace(*req.StartDateCamel)
			req.ValidFrom = &v
		}
	}
	if req.ValidUntil == nil {
		if req.EndDate != nil && strings.TrimSpace(*req.EndDate) != "" {
			v := strings.TrimSpace(*req.EndDate)
			req.ValidUntil = &v
		} else if req.EndDateCamel != nil && strings.TrimSpace(*req.EndDateCamel) != "" {
			v := strings.TrimSpace(*req.EndDateCamel)
			req.ValidUntil = &v
		}
	}
}

func (h *Handler) processBannerImage(ctx context.Context, fh *multipart.FileHeader, rawBanner *string, facilityID, vendorID *string) (*string, error) {
	if fh != nil {
		if fh.Size > maxBannerImageSize {
			return nil, errors.New("banner image must be 5 MB or smaller")
		}
		f, err := fh.Open()
		if err != nil {
			return nil, errors.New("could not read banner image file")
		}
		defer f.Close()

		head := make([]byte, 512)
		n, _ := io.ReadFull(f, head)
		ct := http.DetectContentType(head[:n])
		ext, ok := bannerImageTypes[ct]
		if !ok {
			return nil, errors.New("banner image must be a JPEG, PNG, WebP or GIF image")
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, errors.New("could not read banner image file")
		}

		store := h.getStore()
		facID := ""
		if facilityID != nil {
			facID = *facilityID
		}
		venID := ""
		if vendorID != nil {
			venID = *vendorID
		}
		res, err := store.Put(ctx, storage.Upload{
			Kind:        storage.Image,
			Body:        f,
			Size:        fh.Size,
			ContentType: ct,
			Ext:         ext,
			FacilityID:  facID,
			VendorID:    venID,
		})
		if err != nil {
			return nil, fmt.Errorf("could not store banner image: %w", err)
		}
		return &res.URL, nil
	}

	if rawBanner != nil && strings.TrimSpace(*rawBanner) != "" {
		str := strings.TrimSpace(*rawBanner)
		if strings.HasPrefix(strings.ToLower(str), "data:") {
			comma := strings.Index(str, ",")
			if comma == -1 {
				return nil, errors.New("invalid base64 banner image data")
			}
			data := str[comma+1:]
			decoded, err := base64.StdEncoding.DecodeString(data)
			if err != nil {
				return nil, errors.New("invalid base64 banner image data")
			}
			if int64(len(decoded)) > maxBannerImageSize {
				return nil, errors.New("banner image must be 5 MB or smaller")
			}
			sniffed := http.DetectContentType(decoded)
			ext, ok := bannerImageTypes[sniffed]
			if !ok {
				return nil, errors.New("banner image must be a JPEG, PNG, WebP or GIF image")
			}

			store := h.getStore()
			facID := ""
			if facilityID != nil {
				facID = *facilityID
			}
			venID := ""
			if vendorID != nil {
				venID = *vendorID
			}
			res, err := store.Put(ctx, storage.Upload{
				Kind:        storage.Image,
				Body:        bytes.NewReader(decoded),
				Size:        int64(len(decoded)),
				ContentType: sniffed,
				Ext:         ext,
				FacilityID:  facID,
				VendorID:    venID,
			})
			if err != nil {
				return nil, fmt.Errorf("could not store banner image: %w", err)
			}
			return &res.URL, nil
		}
		var urlErrs validate.Errors
		urlErrs.MaxLength("bannerImage", &str, 500)
		urlErrs.URL("bannerImage", &str)
		if len(urlErrs) > 0 {
			return nil, errors.New(urlErrs.Message())
		}
		return &str, nil
	}

	return nil, nil
}

func (r couponReq) validateInto(e *validate.Errors) (from, until *time.Time) {
	e.Required("Code", r.Code)
	trimmedCode := strings.TrimSpace(r.Code)
	if len([]rune(trimmedCode)) > 50 {
		*e = append(*e, "code must be at most 50 characters")
	}
	if math.IsNaN(r.DiscountValue) || math.IsInf(r.DiscountValue, 0) {
		*e = append(*e, "discountValue must be a finite number")
	}
	switch strings.ToUpper(r.DiscountType) {
	case "PERCENT":
		if r.DiscountValue <= 0 || r.DiscountValue > 100 {
			*e = append(*e, "A percent discount must be between 0 and 100")
		}
	case "FLAT":
		if r.DiscountValue <= 0 {
			*e = append(*e, "A flat discount must be greater than 0")
		}
	default:
		*e = append(*e, "discountType must be PERCENT or FLAT")
	}
	if r.MaxDiscount != nil && (math.IsNaN(*r.MaxDiscount) || math.IsInf(*r.MaxDiscount, 0) || *r.MaxDiscount <= 0) {
		*e = append(*e, "maxDiscount must be greater than 0")
	}
	if r.MinBookingAmount != nil && (math.IsNaN(*r.MinBookingAmount) || math.IsInf(*r.MinBookingAmount, 0) || *r.MinBookingAmount < 0) {
		*e = append(*e, "minBookingAmount cannot be negative")
	}
	if r.UsageLimit != nil && *r.UsageLimit <= 0 {
		*e = append(*e, "usageLimit must be greater than 0")
	}
	if r.FacilityID != nil && *r.FacilityID != "" && !httpx.ValidUUID(*r.FacilityID) {
		*e = append(*e, "facilityId must be a valid id")
	}
	for _, f := range []struct {
		raw  *string
		name string
		out  **time.Time
	}{{r.ValidFrom, "start_date", &from}, {r.ValidUntil, "end_date", &until}} {
		if f.raw == nil || *f.raw == "" {
			continue
		}
		t, err := parseWhen(*f.raw, f.name == "end_date")
		if err != nil {
			*e = append(*e, f.name+" must be YYYY-MM-DD or RFC3339")
			continue
		}
		*f.out = &t
	}
	if from != nil && until != nil && !until.After(*from) {
		*e = append(*e, "end_date must be after start_date")
	}
	return from, until
}

// ist is the campaign clock. India keeps no DST, so a fixed zone needs no
// tzdata in the image.
var ist = time.FixedZone("IST", 5*3600+30*60)

// parseWhen reads an RFC3339 instant, or a bare date so an admin setting a
// campaign window need not write an offset. A bare date is a day in IST: its
// first instant, or its last when endOfDay. Parsed as UTC midnight it killed a
// coupon "valid until the 10th" at 05:30 that morning, and made validFrom ==
// validUntil - a one-day campaign - impossible.
func parseWhen(raw string, endOfDay bool) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	t, err := time.ParseInLocation("2006-01-02", raw, ist)
	if err == nil && endOfDay {
		t = t.AddDate(0, 0, 1).Add(-time.Millisecond)
	}
	return t, err
}

func validateBannerFile(fh *multipart.FileHeader, rawBanner *string) error {
	if fh != nil {
		if fh.Size > maxBannerImageSize {
			return errors.New("banner image must be 5 MB or smaller")
		}
		f, err := fh.Open()
		if err != nil {
			return errors.New("could not read banner image file")
		}
		defer f.Close()

		head := make([]byte, 512)
		n, _ := io.ReadFull(f, head)
		ct := http.DetectContentType(head[:n])
		if _, ok := bannerImageTypes[ct]; !ok {
			return errors.New("banner image must be a JPEG, PNG, WebP or GIF image")
		}
	}

	if rawBanner != nil && strings.TrimSpace(*rawBanner) != "" {
		str := strings.TrimSpace(*rawBanner)
		if strings.HasPrefix(strings.ToLower(str), "data:") {
			comma := strings.Index(str, ",")
			if comma == -1 {
				return errors.New("invalid base64 banner image data")
			}
			data := str[comma+1:]
			decoded, err := base64.StdEncoding.DecodeString(data)
			if err != nil {
				return errors.New("invalid base64 banner image data")
			}
			if int64(len(decoded)) > maxBannerImageSize {
				return errors.New("banner image must be 5 MB or smaller")
			}
			sniffed := http.DetectContentType(decoded)
			if _, ok := bannerImageTypes[sniffed]; !ok {
				return errors.New("banner image must be a JPEG, PNG, WebP or GIF image")
			}
			return nil
		}
		var urlErrs validate.Errors
		urlErrs.MaxLength("bannerImage", &str, 500)
		urlErrs.URL("bannerImage", &str)
		if len(urlErrs) > 0 {
			return errors.New(urlErrs.Message())
		}
	}
	return nil
}

// vendorOf returns the caller's vendor id, or nil for an admin (whose coupons
// are platform-wide). A hall owner with no vendor record cannot create one.
func (h *Handler) vendorOf(r *http.Request) (*string, bool, error) {
	if middleware.HasRole(r.Context(), domain.RoleAdmin) || middleware.HasRole(r.Context(), domain.RoleSuperAdmin) {
		return nil, true, nil
	}
	if h.db == nil {
		return nil, false, nil
	}
	userID, _ := middleware.UserID(r.Context())
	var id string
	err := h.db.QueryRow(r.Context(),
		`SELECT id::text FROM vendors WHERE user_id = $1 AND is_deleted = FALSE`,
		userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &id, true, nil
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	req, fh, ok := h.decodeCouponReq(w, r)
	if !ok {
		return
	}
	var e validate.Errors
	from, until := req.validateInto(&e)
	if req.FacilityID == nil || strings.TrimSpace(*req.FacilityID) == "" {
		e.Required("FacilityId", "")
	} else if !httpx.ValidUUID(*req.FacilityID) {
		e = append(e, "facilityId must be a valid id")
	}
	if err := validateBannerFile(fh, req.bannerValue()); err != nil {
		e = append(e, err.Error())
	}
	if len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}

	vendorID, ok, err := h.vendorOf(r)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if !ok {
		response.Error(w, http.StatusForbidden,
			"Create your vendor business first (PUT /api/v1/vendors/me)", "VENDOR_REQUIRED")
		return
	}
	// A vendor may only scope a coupon to a venue they own; an admin may scope
	// it to any existing venue. Checked before the insert so the coupon is never created.
	if vendorID != nil {
		var owns bool
		if err := h.db.QueryRow(r.Context(),
			`SELECT EXISTS(SELECT 1 FROM facilities f JOIN vendors v ON v.id = $2
			   WHERE f.id = $1 AND f.owner_id = v.user_id AND f.is_deleted = FALSE)`,
			*req.FacilityID, *vendorID).Scan(&owns); err != nil {
			httpx.Fail(w, err)
			return
		}
		if !owns {
			response.Error(w, http.StatusForbidden,
				"You do not own that facility", "NOT_FACILITY_OWNER")
			return
		}
	} else {
		var exists bool
		if err := h.db.QueryRow(r.Context(),
			`SELECT EXISTS(SELECT 1 FROM facilities WHERE id = $1 AND is_deleted = FALSE)`,
			*req.FacilityID).Scan(&exists); err != nil {
			httpx.Fail(w, err)
			return
		}
		if !exists {
			response.Error(w, http.StatusNotFound, "Facility not found", "FACILITY_NOT_FOUND")
			return
		}
	}

	bannerURL, err := h.processBannerImage(r.Context(), fh, req.bannerValue(), req.FacilityID, vendorID)
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error(), "VALIDATION_ERROR")
		return
	}

	userID, _ := middleware.UserID(r.Context())
	code := strings.ToUpper(strings.TrimSpace(req.Code))
	active := true
	if req.IsActive != nil {
		active = *req.IsActive
	}
	var id string
	err = h.db.QueryRow(r.Context(), `
		INSERT INTO coupons (code, description, vendor_id, facility_id,
		    discount_type, discount_value, max_discount, min_booking_amount,
		    valid_from, valid_until, usage_limit, is_active, created_by, banner_image_url)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		RETURNING id::text`,
		code, req.Description, vendorID,
		nullUUID(req.FacilityID), strings.ToUpper(req.DiscountType), req.DiscountValue,
		req.MaxDiscount, req.MinBookingAmount, from, until, req.UsageLimit,
		active, userID, bannerURL).Scan(&id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			response.Error(w, http.StatusConflict,
				"That coupon code already exists", "COUPON_EXISTS")
			return
		}
		httpx.Fail(w, err)
		return
	}

	// Announced only when scoped to a venue: a radius is measured from a point,
	// and a platform-wide coupon has none. Announcing it to everyone near some
	// arbitrary venue would be worse than not announcing it.
	if h.OnCouponCreated != nil && active && req.FacilityID != nil && *req.FacilityID != "" {
		h.OnCouponCreated(r.Context(), Created{
			ID: id, Code: code, FacilityID: *req.FacilityID,
			DiscountType: strings.ToUpper(req.DiscountType), DiscountValue: req.DiscountValue,
			MaxDiscount: req.MaxDiscount, CreatedBy: userID,
		})
	}
	respData := map[string]any{"id": id, "code": code, "start_date": from, "end_date": until}
	if bannerURL != nil {
		respData["bannerImage"] = *bannerURL
	}
	response.Created(w, "Coupon created successfully", "/api/v1/coupons/"+id, respData)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	vendorID, ok, err := h.vendorOf(r)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if !ok {
		response.OK(w, "Coupons retrieved successfully", []any{})
		return
	}
	// An admin sees every coupon; a vendor sees only their own.
	h.listWhere(w, r, `($1::uuid IS NULL OR vendor_id = $1::uuid)`, vendorID)
}

func (h *Handler) adminList(w http.ResponseWriter, r *http.Request) {
	h.listWhere(w, r, `facility_type IS NOT NULL`)
}

func (h *Handler) listWhere(w http.ResponseWriter, r *http.Request, where string, args ...any) {
	rows, err := h.db.Query(r.Context(), `
		SELECT id::text, code, description, facility_id::text, facility_type, discount_type,
		       discount_value, max_discount, min_booking_amount,
		       valid_from, valid_until, usage_limit, used_count, is_active,
		       banner_image_url
		  FROM coupons
		 WHERE is_deleted = FALSE AND `+where+`
		 ORDER BY created_at DESC`, args...)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()

	type row struct {
		ID           string  `json:"id"`
		Code         string  `json:"code"`
		Description  *string `json:"description"`
		FacilityID   *string `json:"facilityId"`
		facilityType *string
		// AppliesTo is set on an all-venues-of-a-type coupon: "HALL".
		AppliesTo     *string    `json:"appliesTo"`
		DiscountType  string     `json:"discountType"`
		DiscountValue float64    `json:"discountValue"`
		MaxDiscount   *float64   `json:"maxDiscount"`
		MinBooking    *float64   `json:"minBookingAmount"`
		StartDate     *time.Time `json:"start_date"`
		EndDate       *time.Time `json:"end_date"`
		UsageLimit    *int       `json:"usageLimit"`
		UsedCount     int        `json:"usedCount"`
		IsActive      bool       `json:"isActive"`
		BannerImage   *string    `json:"bannerImage,omitempty"`
	}
	out := []row{}
	for rows.Next() {
		var x row
		var banner *string
		if err := rows.Scan(&x.ID, &x.Code, &x.Description, &x.FacilityID, &x.facilityType,
			&x.DiscountType, &x.DiscountValue, &x.MaxDiscount, &x.MinBooking, &x.StartDate,
			&x.EndDate, &x.UsageLimit, &x.UsedCount, &x.IsActive, &banner); err != nil {
			httpx.Fail(w, err)
			return
		}
		if x.facilityType != nil {
			t := venuetype.API(*x.facilityType)
			x.AppliesTo = &t
		}
		x.BannerImage = banner
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Coupons retrieved successfully", out)
}

// adminCreate creates a coupon valid at every marriage hall. There is no
// facilityId field: sending one is rejected rather than ignored, so a client
// that meant one venue finds out instead of discounting all of them.
func (h *Handler) adminCreate(w http.ResponseWriter, r *http.Request) {
	req, fh, ok := h.decodeCouponReq(w, r)
	if !ok {
		return
	}
	var e validate.Errors
	from, until := req.validateInto(&e)
	if req.FacilityID != nil {
		e = append(e, "facilityId is not accepted here - an admin coupon is scoped with appliesTo")
	}
	appliesTo := ""
	if req.AppliesTo != nil {
		appliesTo = *req.AppliesTo
	}
	scope, okScope := adminScope(appliesTo)
	if !okScope {
		e = append(e, "appliesTo must be HALL, HOTEL or ALL")
	}
	if len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}

	active := req.IsActive == nil || *req.IsActive
	bannerURL, err := h.processBannerImage(r.Context(), fh, req.bannerValue(), nil, nil)
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error(), "VALIDATION_ERROR")
		return
	}

	tx, err := h.db.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())

	if active {
		if _, err := tx.Exec(r.Context(), `SELECT pg_advisory_xact_lock(hashtext('admin_active_coupon'))`); err != nil {
			httpx.Fail(w, err)
			return
		}
		var exists bool
		err := tx.QueryRow(r.Context(), `
			SELECT EXISTS (
				SELECT 1 FROM coupons
				 WHERE facility_type IS NOT NULL
				   AND is_deleted = FALSE
				   AND is_active = TRUE
				   AND (valid_until IS NULL OR valid_until >= CURRENT_TIMESTAMP)
			)`).Scan(&exists)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		if exists {
			response.Error(w, http.StatusBadRequest,
				"Admin can only have one active coupon at a time. An active coupon already exists.",
				"COUPON_LIMIT_EXCEEDED")
			return
		}
	}

	userID, _ := middleware.UserID(r.Context())
	code := strings.ToUpper(strings.TrimSpace(req.Code))
	var id string
	err = tx.QueryRow(r.Context(), `
		INSERT INTO coupons (code, description, facility_type,
		    discount_type, discount_value, max_discount, min_booking_amount,
		    valid_from, valid_until, usage_limit, is_active, created_by, banner_image_url)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		RETURNING id::text`,
		code, req.Description, scope, strings.ToUpper(req.DiscountType), req.DiscountValue,
		req.MaxDiscount, req.MinBookingAmount, from, until, req.UsageLimit,
		active, userID, bannerURL).Scan(&id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			response.Error(w, http.StatusConflict,
				"That coupon code already exists", "COUPON_EXISTS")
			return
		}
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}

	// Told to every customer, but only when it can be used today: announcing a
	// coupon scheduled for next month sends people to a code that fails.
	now := time.Now()
	usableNow := active && (from == nil || !from.After(now)) && (until == nil || until.After(now))
	if h.OnCouponCreated != nil && usableNow {
		h.OnCouponCreated(r.Context(), Created{
			ID: id, Code: code, DiscountType: strings.ToUpper(req.DiscountType),
			DiscountValue: req.DiscountValue, MaxDiscount: req.MaxDiscount, CreatedBy: userID,
		})
	}
	adminData := map[string]any{
		"id":         id,
		"code":       code,
		"start_date": from,
		"end_date":   until,
		"appliesTo":  venuetype.API(scope),
		"announced":  h.OnCouponCreated != nil && usableNow,
	}
	if bannerURL != nil {
		adminData["bannerImage"] = *bannerURL
	}
	response.Created(w, "Coupon created successfully", "/api/v1/admin/coupons/"+id, adminData)
}

// available lists the coupons a customer can use at a venue - or, without a
// facilityId, the ones valid at every marriage hall. Exhausted and expired
// coupons are filtered in SQL, so the list never offers a code checkout rejects.
func (h *Handler) available(w http.ResponseWriter, r *http.Request) {
	facilityID := strings.TrimSpace(r.URL.Query().Get("facilityId"))
	if facilityID == "" {
		facilityID = strings.TrimSpace(r.URL.Query().Get("venueId"))
	}
	if facilityID == "" {
		facilityID = strings.TrimSpace(r.URL.Query().Get("hotelId"))
	}
	if facilityID == "" {
		facilityID = strings.TrimSpace(r.URL.Query().Get("hallId"))
	}
	// Without a venue: the platform-wide offers - every-hall coupons and the
	// ALL-venue ones, which would otherwise be invisible on this screen even
	// though checkout accepts them everywhere. With a venue: whatever applies
	// there, by the same rule checkout uses.
	join, where, args := ``, `c.facility_type IN ($1, $2)`, []any{hallType, scopeAll}
	if facilityID != "" {
		if !httpx.ValidUUID(facilityID) {
			response.Error(w, http.StatusBadRequest, "facilityId must be a valid id", "VALIDATION_ERROR")
			return
		}
		var exists bool
		if err := h.db.QueryRow(r.Context(),
			`SELECT EXISTS(SELECT 1 FROM facilities WHERE id = $1 AND is_deleted = FALSE)`,
			facilityID).Scan(&exists); err != nil {
			httpx.Fail(w, err)
			return
		}
		if !exists {
			response.Error(w, http.StatusNotFound, "Facility not found", "FACILITY_NOT_FOUND")
			return
		}
		join = `JOIN facilities f ON f.id = $1 AND f.is_deleted = FALSE`
		where, args = coupon.AppliesSQL, []any{facilityID}
	} else if vt := strings.TrimSpace(r.URL.Query().Get("venueType")); vt != "" {
		upper := strings.ToUpper(vt)
		if upper == venuetype.Hotel {
			where, args = `c.facility_type IN ($1, $2)`, []any{venuetype.Hotel, scopeAll}
		} else if upper == venuetype.Hall || upper == venuetype.StoredHall {
			where, args = `c.facility_type IN ($1, $2)`, []any{hallType, scopeAll}
		}
	}
	rows, err := h.db.Query(r.Context(), `
		SELECT c.id::text, c.code, c.description, c.discount_type, c.discount_value,
		       c.max_discount, c.min_booking_amount, c.valid_until, c.facility_type,
		       c.banner_image_url
		  FROM coupons c `+join+`
		 WHERE `+coupon.LiveSQL+`
		   AND (c.usage_limit IS NULL OR c.used_count < c.usage_limit)
		   AND `+where+`
		 ORDER BY c.facility_type IS NULL, c.created_at DESC`, args...)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()

	type offer struct {
		ID            string     `json:"id"`
		Code          string     `json:"code"`
		Description   *string    `json:"description"`
		DiscountType  string     `json:"discountType"`
		DiscountValue float64    `json:"discountValue"`
		MaxDiscount   *float64   `json:"maxDiscount"`
		MinBooking    *float64   `json:"minBookingAmount"`
		ValidUntil    *time.Time `json:"validUntil"`
		// AppliesTo is "HALL" for a coupon valid at every marriage hall, null
		// for one scoped to this venue or its vendor.
		AppliesTo      *string `json:"appliesTo"`
		facilityType   *string
		BannerImage  *string `json:"bannerImage,omitempty"`
	}
	out := []offer{}
	for rows.Next() {
		var o offer
		var banner *string
		if err := rows.Scan(&o.ID, &o.Code, &o.Description, &o.DiscountType, &o.DiscountValue,
			&o.MaxDiscount, &o.MinBooking, &o.ValidUntil, &o.facilityType, &banner); err != nil {
			httpx.Fail(w, err)
			return
		}
		if o.facilityType != nil {
			t := venuetype.API(*o.facilityType)
			o.AppliesTo = &t
		}
		o.BannerImage = banner
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Coupons retrieved successfully", out)
}

// save updates a coupon. platform is the admin route: only all-halls coupons,
// and never a facilityId. Otherwise an admin may edit any coupon and a vendor
// only their own.
func (h *Handler) save(w http.ResponseWriter, r *http.Request, platform bool) {
	id := r.PathValue("id")
	if !httpx.ValidUUID(id) {
		response.Error(w, http.StatusBadRequest, "Invalid coupon id", "VALIDATION_ERROR")
		return
	}
	req, fh, ok := h.decodeCouponReq(w, r)
	if !ok {
		return
	}
	var e validate.Errors
	from, until := req.validateInto(&e)
	if platform && req.FacilityID != nil {
		e = append(e, "facilityId is not accepted here - this coupon applies to every marriage hall")
	}
	var updatedScope *string
	if platform && req.AppliesTo != nil && strings.TrimSpace(*req.AppliesTo) != "" {
		s, okScope := adminScope(*req.AppliesTo)
		if !okScope {
			e = append(e, "appliesTo must be HALL, HOTEL or ALL")
		} else {
			updatedScope = &s
		}
	}
	if len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}
	vendorID, ok, err := h.vendorOf(r)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if !ok {
		response.Error(w, http.StatusForbidden, "Not your coupon", "NOT_COUPON_OWNER")
		return
	}

	tx, err := h.db.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())

	var (
		curFacilityID *string
		curVendorID   *string
		curActive     bool
	)
	err = tx.QueryRow(r.Context(), `
		SELECT facility_id::text, vendor_id::text, is_active
		  FROM coupons
		 WHERE id = $1 AND is_deleted = FALSE
		   AND ($2::uuid IS NULL OR vendor_id = $2::uuid)
		   AND (NOT $3 OR facility_type IS NOT NULL)
		 FOR UPDATE`, id, vendorID, platform).Scan(&curFacilityID, &curVendorID, &curActive)
	if errors.Is(err, pgx.ErrNoRows) {
		response.Error(w, http.StatusNotFound, "Coupon not found", "COUPON_NOT_FOUND")
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	active := curActive
	if req.IsActive != nil {
		active = *req.IsActive
	}
	if platform && active {
		if _, err := tx.Exec(r.Context(), `SELECT pg_advisory_xact_lock(hashtext('admin_active_coupon'))`); err != nil {
			httpx.Fail(w, err)
			return
		}
		var exists bool
		err := tx.QueryRow(r.Context(), `
			SELECT EXISTS (
				SELECT 1 FROM coupons
				 WHERE facility_type IS NOT NULL
				   AND id <> $1::uuid
				   AND is_deleted = FALSE
				   AND is_active = TRUE
				   AND (valid_until IS NULL OR valid_until >= CURRENT_TIMESTAMP)
			)`, id).Scan(&exists)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		if exists {
			response.Error(w, http.StatusBadRequest,
				"Admin can only have one active coupon at a time. An active coupon already exists.",
				"COUPON_LIMIT_EXCEEDED")
			return
		}
	}

	// Validate updated facilityId ownership/existence for vendor coupons.
	var updatedFacilityID *string
	if !platform && req.FacilityID != nil && strings.TrimSpace(*req.FacilityID) != "" {
		fid := strings.TrimSpace(*req.FacilityID)
		if vendorID != nil {
			var owns bool
			if err := tx.QueryRow(r.Context(),
				`SELECT EXISTS(SELECT 1 FROM facilities f JOIN vendors v ON v.id = $2
				   WHERE f.id = $1 AND f.owner_id = v.user_id AND f.is_deleted = FALSE)`,
				fid, *vendorID).Scan(&owns); err != nil {
				httpx.Fail(w, err)
				return
			}
			if !owns {
				response.Error(w, http.StatusForbidden,
					"You do not own that facility", "NOT_FACILITY_OWNER")
				return
			}
		} else {
			var exists bool
			if err := tx.QueryRow(r.Context(),
				`SELECT EXISTS(SELECT 1 FROM facilities WHERE id = $1 AND is_deleted = FALSE)`,
				fid).Scan(&exists); err != nil {
				httpx.Fail(w, err)
				return
			}
			if !exists {
				response.Error(w, http.StatusNotFound, "Facility not found", "FACILITY_NOT_FOUND")
				return
			}
		}
		updatedFacilityID = &fid
	}

	// Ownership and authorization verified BEFORE touching storage.
	bannerFacilityID := curFacilityID
	if updatedFacilityID != nil {
		bannerFacilityID = updatedFacilityID
	} else if bannerFacilityID == nil {
		bannerFacilityID = req.FacilityID
	}
	bannerURL, err := h.processBannerImage(r.Context(), fh, req.bannerValue(), bannerFacilityID, curVendorID)
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error(), "VALIDATION_ERROR")
		return
	}

	tag, err := tx.Exec(r.Context(), `
		UPDATE coupons SET code = $2,
		    description = COALESCE($3, description),
		    discount_type = $4,
		    discount_value = $5,
		    max_discount = COALESCE($6, max_discount),
		    min_booking_amount = COALESCE($7, min_booking_amount),
		    valid_from = COALESCE($8, valid_from),
		    valid_until = COALESCE($9, valid_until),
		    usage_limit = COALESCE($10, usage_limit),
		    is_active = $11,
		    banner_image_url = COALESCE($12, banner_image_url),
		    facility_type = COALESCE($15, facility_type),
		    facility_id = COALESCE($16::uuid, facility_id),
		    updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND is_deleted = FALSE
		   AND ($13::uuid IS NULL OR vendor_id = $13::uuid)
		   AND (NOT $14 OR facility_type IS NOT NULL)`,
		id, strings.ToUpper(strings.TrimSpace(req.Code)), req.Description,
		strings.ToUpper(req.DiscountType), req.DiscountValue, req.MaxDiscount,
		req.MinBookingAmount, from, until, req.UsageLimit, active, bannerURL, vendorID, platform, updatedScope, updatedFacilityID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			response.Error(w, http.StatusConflict,
				"That coupon code already exists", "COUPON_EXISTS")
			return
		}
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		response.Error(w, http.StatusNotFound, "Coupon not found", "COUPON_NOT_FOUND")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Coupon updated successfully", nil)
}

func (h *Handler) remove(w http.ResponseWriter, r *http.Request, platform bool) {
	id := r.PathValue("id")
	if !httpx.ValidUUID(id) {
		response.Error(w, http.StatusBadRequest, "Invalid coupon id", "VALIDATION_ERROR")
		return
	}
	vendorID, ok, err := h.vendorOf(r)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if !ok {
		response.Error(w, http.StatusForbidden, "Not your coupon", "NOT_COUPON_OWNER")
		return
	}
	// Soft delete: a coupon already applied to bookings is part of their
	// pricing history and must stay resolvable.
	tag, err := h.db.Exec(r.Context(), `
		UPDATE coupons SET is_deleted = TRUE, updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND is_deleted = FALSE
		   AND ($2::uuid IS NULL OR vendor_id = $2::uuid)
		   AND (NOT $3 OR facility_type IS NOT NULL)`, id, vendorID, platform)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		response.Error(w, http.StatusNotFound, "Coupon not found", "COUPON_NOT_FOUND")
		return
	}
	response.OK(w, "Coupon deleted successfully", nil)
}

type validateReq struct {
	Code             string   `json:"code"`
	Codes            []string `json:"codes"`
	AdminCouponCode  *string  `json:"adminCouponCode"`
	VendorCouponCode *string  `json:"vendorCouponCode"`
	Amount           float64  `json:"amount"`
	FacilityID       *string  `json:"facilityId"`
	VenueID          *string  `json:"venueId"`
	HotelID          *string  `json:"hotelId"`
	HallID           *string  `json:"hallId"`
}

// validateCode prices one or more coupon codes against an amount at one venue.
// Supports applying multiple coupons (e.g. 1 Admin coupon + 1 Hall Owner coupon).
//
// amount is what the coupon comes off: the price after the venue's own
// advertised discount, as the booking applies it. The discount is always
// computed here from the stored row, never taken from the client.
//
// facilityId is required. Without it, a coupon scoped to one venue - or to one
// vendor's venues - validated for any venue on the platform, because the scope
// check was skipped whenever the client left the id out.
func (h *Handler) validateCode(w http.ResponseWriter, r *http.Request) {
	var req validateReq
	if !httpx.Decode(w, r, &req) {
		return
	}
	var e validate.Errors
	targetFacilityID := ""
	if req.FacilityID != nil && strings.TrimSpace(*req.FacilityID) != "" {
		targetFacilityID = strings.TrimSpace(*req.FacilityID)
	} else if req.VenueID != nil && strings.TrimSpace(*req.VenueID) != "" {
		targetFacilityID = strings.TrimSpace(*req.VenueID)
	} else if req.HotelID != nil && strings.TrimSpace(*req.HotelID) != "" {
		targetFacilityID = strings.TrimSpace(*req.HotelID)
	} else if req.HallID != nil && strings.TrimSpace(*req.HallID) != "" {
		targetFacilityID = strings.TrimSpace(*req.HallID)
	}

	var codes []string
	addCode := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		for _, c := range codes {
			if strings.EqualFold(c, trimmed) {
				return
			}
		}
		codes = append(codes, trimmed)
	}
	for _, c := range req.Codes {
		addCode(c)
	}
	addCode(req.Code)
	if req.AdminCouponCode != nil {
		addCode(*req.AdminCouponCode)
	}
	if req.VendorCouponCode != nil {
		addCode(*req.VendorCouponCode)
	}

	if len(codes) == 0 {
		e.Required("Code", req.Code)
	}
	if req.Amount <= 0 {
		e = append(e, "amount must be greater than 0")
	}
	if targetFacilityID == "" || !httpx.ValidUUID(targetFacilityID) {
		e = append(e, "facilityId is required")
	}
	if len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}

	if len(codes) > 2 {
		response.Error(w, http.StatusBadRequest, "Maximum 2 coupons can be applied per booking", "COUPON_LIMIT_EXCEEDED")
		return
	}

	applied, totalDiscount, err := coupon.PriceCoupons(r.Context(), h.db, codes, targetFacilityID, req.Amount)
	var ce *coupon.Error
	if errors.As(err, &ce) {
		response.Error(w, ce.Status, ce.Message, ce.Code)
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	var couponsBreakdown []map[string]any
	var primaryID, primaryCode string
	var adminCouponID, vendorCouponID *string
	var adminDiscount, vendorDiscount float64
	for _, ac := range applied {
		if primaryID == "" {
			primaryID = ac.Coupon.ID
			primaryCode = ac.Coupon.Code
		}
		if ac.Scope == coupon.ScopeAdmin {
			cid := ac.Coupon.ID
			adminCouponID = &cid
			adminDiscount = ac.DiscountAmount
		} else if ac.Scope == coupon.ScopeVendor {
			cid := ac.Coupon.ID
			vendorCouponID = &cid
			vendorDiscount = ac.DiscountAmount
		}
		couponsBreakdown = append(couponsBreakdown, map[string]any{
			"couponId":       ac.Coupon.ID,
			"code":           ac.Coupon.Code,
			"scope":          ac.Scope,
			"discountAmount": ac.DiscountAmount,
		})
	}

	finalAmount := math.Round((req.Amount-totalDiscount)*100) / 100
	if finalAmount < 0 {
		finalAmount = 0
	}
	response.OK(w, "Coupon applied", map[string]any{
		"couponId":             primaryID,
		"code":                 primaryCode,
		"adminCouponId":        adminCouponID,
		"adminCouponDiscount":  adminDiscount,
		"vendorCouponId":       vendorCouponID,
		"vendorCouponDiscount": vendorDiscount,
		"discountAmount":       totalDiscount,
		"finalAmount":          finalAmount,
		"coupons":              couponsBreakdown,
	})
}

type availableCouponItem struct {
	ID               string     `json:"id"`
	Code             string     `json:"code"`
	Description      *string    `json:"description"`
	FacilityID       *string    `json:"facilityId,omitempty"`
	FacilityName     *string    `json:"facilityName,omitempty"`
	DiscountType     string     `json:"discountType"`
	DiscountValue    float64    `json:"discountValue"`
	MaxDiscount      *float64   `json:"maxDiscount,omitempty"`
	MinBookingAmount *float64   `json:"minBookingAmount,omitempty"`
	ValidFrom        *time.Time `json:"validFrom,omitempty"`
	ValidUntil       *time.Time `json:"validUntil,omitempty"`
	UsageLimit       *int       `json:"usageLimit,omitempty"`
	UsedCount        int        `json:"usedCount"`
	IsActive         bool       `json:"isActive"`
	DistanceKm       *float64   `json:"distanceKm,omitempty"`
	BannerImage      *string    `json:"bannerImage,omitempty"`
	BannerImageURL   *string    `json:"bannerImageUrl,omitempty"`
}

const (
	defaultGeoRadiusMetres = 50000.0 // 50 km
	maxGeoRadiusKm         = 500.0
)

// optLocation reads the caller's ?lat=&lng=, both or neither. Half a location,
// an unparseable or out-of-range value, and 0,0 (Null Island, what an
// uninitialised location object serialises to) are all treated as absent.
//
// ponytail: the same rule as facility/handler's parseUserLocation, copied
// because one handler must not import another. Keep the two identical; this
// one used to drop any single 0 coordinate, so a venue on the equator or the
// prime meridian lost its location here but not there.
func optLocation(r *http.Request) (lat, lng *float64) {
	q := r.URL.Query()
	la, err1 := strconv.ParseFloat(q.Get("lat"), 64)
	ln, err2 := strconv.ParseFloat(q.Get("lng"), 64)
	// Written as "in range" so NaN, which fails every comparison, is out.
	if err1 != nil || err2 != nil ||
		!(la >= -90 && la <= 90 && ln >= -180 && ln <= 180) || (la == 0 && ln == 0) {
		return nil, nil
	}
	return &la, &ln
}

// listAvailable returns coupon cards for a user's app screen.
//
// Selection rule:
// 1. User has location AND Facility has location: included ONLY if distance <= 50 km.
// 2. User has NO location (lat/lng is null) OR Facility has NO location: ALWAYS INCLUDED.
// 3. Platform-wide coupons (facilityId is null): ALWAYS INCLUDED.
//
// Optional query parameter:
// - venueType=HALL|HOTEL  narrows results to coupons applicable to that venue
//   type only. Without it every live coupon in range is returned, which is the
//   historic behaviour preserved for backward compatibility.
func (h *Handler) listAvailable(w http.ResponseWriter, r *http.Request) {
	userID, _ := middleware.UserID(r.Context())

	// The live location the app sent wins over the saved profile one. Only 54
	// of 559 profiles have coordinates, so without this the radius filter does
	// nothing for most users - and a phone knows where it is right now, which
	// a stale profile address does not.
	lat, lng := optLocation(r)
	// Capped at 500 km: beyond that "nearby offers" is not a screen anyone is
	// looking at, and an unbounded radius is a cheap way to ask for every
	// coupon in the table. An out-of-range value is a 400 rather than a silent
	// fallback to 50 km, which would answer a question the caller did not ask.
	radius := float64(defaultGeoRadiusMetres)
	if v := r.URL.Query().Get("radiusKm"); v != "" {
		km, err := strconv.ParseFloat(v, 64)
		if err != nil || !(km > 0 && km <= maxGeoRadiusKm) { // NaN fails both
			response.Error(w, http.StatusBadRequest,
				"radiusKm must be a number between 0 and 500", "VALIDATION_ERROR")
			return
		}
		radius = km * 1000
	}

	// venueType narrows the coupon list to coupons that apply to that venue
	// type. A nil value means "return all" (backward-compatible default).
	var storedVenueType *string
	if vt := strings.TrimSpace(r.URL.Query().Get("venueType")); vt != "" {
		upper := strings.ToUpper(vt)
		if !venuetype.Valid(upper) {
			response.Error(w, http.StatusBadRequest,
				"venueType must be HALL or HOTEL", "VALIDATION_ERROR")
			return
		}
		s := venuetype.Stored(upper)
		storedVenueType = &s
	}

	facilityID := strings.TrimSpace(r.URL.Query().Get("facilityId"))
	if facilityID == "" {
		facilityID = strings.TrimSpace(r.URL.Query().Get("venueId"))
	}
	if facilityID == "" {
		facilityID = strings.TrimSpace(r.URL.Query().Get("hotelId"))
	}
	if facilityID == "" {
		facilityID = strings.TrimSpace(r.URL.Query().Get("hallId"))
	}
	var targetFacilityID *string
	if facilityID != "" {
		if !httpx.ValidUUID(facilityID) {
			response.Error(w, http.StatusBadRequest, "facilityId must be a valid id", "VALIDATION_ERROR")
			return
		}
		var exists bool
		if err := h.db.QueryRow(r.Context(),
			`SELECT EXISTS(SELECT 1 FROM facilities WHERE id = $1 AND is_deleted = FALSE)`,
			facilityID).Scan(&exists); err != nil {
			httpx.Fail(w, err)
			return
		}
		if !exists {
			response.Error(w, http.StatusNotFound, "Facility not found", "FACILITY_NOT_FOUND")
			return
		}
		targetFacilityID = &facilityID
	}

	rows, err := h.db.Query(r.Context(), `
		WITH me AS (
		    SELECT COALESCE($3::double precision, up.lat) AS lat,
		           COALESCE($4::double precision, up.lng) AS lng
		      FROM user_profiles up WHERE up.id = $1
		    UNION ALL
		    SELECT $3::double precision, $4::double precision
		     WHERE NOT EXISTS (SELECT 1 FROM user_profiles WHERE id = $1)
		    LIMIT 1
		)
		SELECT c.id::text, c.code, c.description, c.facility_id::text, COALESCE(f.name, ''),
		       c.discount_type, c.discount_value, c.max_discount, c.min_booking_amount,
		       c.valid_from, c.valid_until, c.usage_limit, c.used_count, c.is_active,
		       CASE
		         WHEN me.lat IS NOT NULL AND me.lng IS NOT NULL AND f.lat IS NOT NULL AND f.lng IS NOT NULL THEN
		           round((earth_distance(ll_to_earth(f.lat::double precision, f.lng::double precision),
		                                 ll_to_earth(me.lat, me.lng)) / 1000.0)::numeric, 2)
		       END AS distance_km,
		       c.banner_image_url
		  FROM coupons c
		  CROSS JOIN me
		  LEFT JOIN facilities f ON f.id = c.facility_id AND `+venuetype.LiveSQL("f")+`
		  LEFT JOIN facilities target_f ON target_f.id = $6::uuid AND target_f.is_deleted = FALSE
		 WHERE `+coupon.LiveSQL+`
		   AND (c.usage_limit IS NULL OR c.used_count < c.usage_limit)
		   -- A venue coupon whose venue is gone or not live is one checkout
		   -- refuses; offering it here was a code that could never be used.
		   AND (c.facility_id IS NULL OR f.id IS NOT NULL)
		   -- A venue-scoped coupon is hidden only when we can prove it is far
		   -- away. If target facility is specified, do not hide the venue's own coupon due to remote GPS.
		   AND (
		     $6::uuid IS NOT NULL
		     OR c.facility_id IS NULL
		     OR me.lat IS NULL OR me.lng IS NULL
		     OR f.lat IS NULL OR f.lng IS NULL
		     OR earth_distance(ll_to_earth(f.lat::double precision, f.lng::double precision),
		                       ll_to_earth(me.lat, me.lng)) <= $2
		   )
		   -- Target facility coupon scope check
		   AND (
		     $6::uuid IS NULL OR (
		       CASE
		         WHEN c.vendor_id IS NOT NULL THEN (c.facility_id IS NOT NULL AND c.facility_id = target_f.id)
		         WHEN c.facility_id IS NOT NULL THEN c.facility_id = target_f.id
		         WHEN c.facility_type = 'ALL' THEN TRUE
		         ELSE (c.facility_type = target_f.type OR (c.facility_type = 'HALL' AND target_f.type = 'MARRIAGE_HALL') OR (c.facility_type = 'MARRIAGE_HALL' AND target_f.type = 'HALL'))
		       END
		     )
		   )
		   -- venueType filter: when $5 is NULL every coupon passes through
		   -- (backward-compatible). When set, only coupons that can actually be
		   -- used at that venue type are shown:
		   --   ALL admin coupons apply everywhere.
		   --   Type-scoped admin coupons must match the requested type.
		   --   Venue-specific coupons are filtered by the joined facility's type.
		   AND (
		     $5::text IS NULL
		     OR c.facility_type = 'ALL'
		     OR c.facility_type = $5
		     OR (c.facility_id IS NOT NULL AND f.type = $5)
		   )
		 ORDER BY distance_km NULLS LAST, c.created_at DESC`,
		userID, radius, lat, lng, storedVenueType, targetFacilityID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()

	out := []availableCouponItem{}
	for rows.Next() {
		var x availableCouponItem
		var banner *string
		if err := rows.Scan(&x.ID, &x.Code, &x.Description, &x.FacilityID, &x.FacilityName,
			&x.DiscountType, &x.DiscountValue, &x.MaxDiscount, &x.MinBookingAmount,
			&x.ValidFrom, &x.ValidUntil, &x.UsageLimit, &x.UsedCount, &x.IsActive,
			&x.DistanceKm, &banner); err != nil {
			httpx.Fail(w, err)
			return
		}
		x.BannerImage = banner
		x.BannerImageURL = banner
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		httpx.Fail(w, err)
		return
	}

	response.OK(w, "Available coupons retrieved successfully", out)
}

func nullUUID(s *string) any {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	return *s
}
