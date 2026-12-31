package handler

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/middleware"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/response"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/validate"
)

type Handler struct {
	db     *pgxpool.Pool
	signer *jwt.Signer
}

func New(db *pgxpool.Pool, signer *jwt.Signer) *Handler {
	return &Handler{db: db, signer: signer}
}

func (h *Handler) Register(mux *http.ServeMux) {
	vendor := func(fn http.HandlerFunc) http.Handler {
		return middleware.Chain(fn,
			middleware.RequireAuth(h.signer),
			middleware.RequireRole(domain.RoleHallOwner, domain.RoleAdmin, domain.RoleSuperAdmin))
	}
	mux.Handle("GET /api/v1/vendors/me", vendor(h.get))
	mux.Handle("PUT /api/v1/vendors/me", vendor(h.upsert))
	mux.Handle("GET /api/v1/vendors/dashboard", vendor(h.dashboard))
}

// vendorView mirrors Java's VendorResponse.
type vendorView struct {
	ID        string     `json:"id"`
	UserID    int64      `json:"userId"`
	Status    string     `json:"status"`
	Kyc       *kycView   `json:"kyc"`
	AppliedAt *time.Time `json:"appliedAt"`

	BusinessName               string  `json:"businessName"`
	BusinessAddress            *string `json:"businessAddress"`
	BusinessDescription        *string `json:"businessDescription"`
	BusinessType               *string `json:"businessType"`
	BusinessTypeOther          *string `json:"businessTypeOther"`
	BusinessLogoURL            *string `json:"businessLogoUrl"`
	CoverImageURL              *string `json:"coverImageUrl"`
	BusinessPhone              *string `json:"businessPhone"`
	BusinessEmail              *string `json:"businessEmail"`
	Website                    *string `json:"website"`
	UpiID                      *string `json:"upiId"`
	BusinessRegistrationNumber *string `json:"businessRegistrationNumber"`
	SupportContact             *string `json:"supportContact"`
	BankAccountOnFile          bool    `json:"bankAccountOnFile"`

	// The account behind the vendor, joined from users.
	FullName    string  `json:"fullName"`
	Email       *string `json:"email"`
	PhoneNumber *string `json:"phoneNumber"`

	TotalHotels int64    `json:"totalHotels"`
	TotalHalls  int64    `json:"totalHalls"`
	FacilityIDs []string `json:"facilityIds"`

	// Kept from before this alignment - Java exposes the document and bank
	// details through separate admin endpoints, but these already shipped.
	KycStatus         string  `json:"kycStatus"`
	KycDocumentURL    *string `json:"kycDocumentUrl"`
	BankAccountMasked *string `json:"bankAccountMasked"`
	BankIFSC          *string `json:"bankIfsc"`
	BankHolderName    *string `json:"bankHolderName"`
}

// kycView is Java's VendorResponse.KycDetails.
type kycView struct {
	BusinessName    *string `json:"businessName"`
	BusinessAddress *string `json:"businessAddress"`
	GstNumber       *string `json:"gstNumber"`
	PanNumber       *string `json:"panNumber"`
	Status          string  `json:"status"`
	RejectionReason *string `json:"rejectionReason"`
}

func (h *Handler) load(r *http.Request, userID int64) (*vendorView, error) {
	var v vendorView
	var kyc kycView
	err := h.db.QueryRow(r.Context(),
		`SELECT v.id, v.user_id, v.status, v.created_at,
		        v.business_name, v.business_address, v.business_description,
		        v.business_type, v.business_type_other, v.business_logo_url,
		        v.cover_image_url, v.business_phone, v.business_email, v.website,
		        v.upi_id, v.business_registration_number, v.support_contact,
		        v.kyc_status, v.kyc_document_url, v.bank_account_masked,
		        v.bank_ifsc, v.bank_holder_name,
		        v.kyc_business_name, v.kyc_business_address, v.kyc_gst_number,
		        v.kyc_pan_number, v.kyc_rejection_reason,
		        u.full_name, u.email, u.phone_number,
		        COALESCE((SELECT count(*) FROM facilities f
		                   WHERE f.vendor_id = v.id AND f.type = 'HOTEL' AND f.is_deleted = FALSE),0),
		        COALESCE((SELECT count(*) FROM facilities f
		                   WHERE f.vendor_id = v.id AND f.type = 'MARRIAGE_HALL' AND f.is_deleted = FALSE),0),
		        COALESCE((SELECT array_agg(f.id::text ORDER BY f.created_at)
		                    FROM facilities f
		                   WHERE f.vendor_id = v.id AND f.is_deleted = FALSE), '{}')
		 FROM vendors v JOIN users u ON u.id = v.user_id
		 WHERE v.user_id = $1 AND v.is_deleted = FALSE`, userID).
		Scan(&v.ID, &v.UserID, &v.Status, &v.AppliedAt,
			&v.BusinessName, &v.BusinessAddress, &v.BusinessDescription,
			&v.BusinessType, &v.BusinessTypeOther, &v.BusinessLogoURL,
			&v.CoverImageURL, &v.BusinessPhone, &v.BusinessEmail, &v.Website,
			&v.UpiID, &v.BusinessRegistrationNumber, &v.SupportContact,
			&v.KycStatus, &v.KycDocumentURL, &v.BankAccountMasked,
			&v.BankIFSC, &v.BankHolderName,
			&kyc.BusinessName, &kyc.BusinessAddress, &kyc.GstNumber,
			&kyc.PanNumber, &kyc.RejectionReason,
			&v.FullName, &v.Email, &v.PhoneNumber,
			&v.TotalHotels, &v.TotalHalls, &v.FacilityIDs)
	if err != nil {
		return &v, err
	}
	// Java omits the whole kyc block until KYC has actually been submitted.
	if kyc.BusinessName != nil || kyc.GstNumber != nil || kyc.PanNumber != nil {
		kyc.Status = v.KycStatus
		v.Kyc = &kyc
	}
	v.BankAccountOnFile = v.BankAccountMasked != nil
	if v.FacilityIDs == nil {
		v.FacilityIDs = []string{}
	}
	return &v, nil
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	userID, _ := middleware.UserID(r.Context())
	v, err := h.load(r, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		response.Error(w, http.StatusNotFound, "Vendor profile not found", "VENDOR_NOT_FOUND")
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Vendor retrieved successfully", v)
}

// vendorReq mirrors Java's UpdateVendorProfileRequest plus optional kyc and
// bankAccount sections so profile, KYC submission, and payout bank details can
// be saved individually or together via PUT /api/v1/vendors/me.
type vendorReq struct {
	BusinessName               *string  `json:"businessName"`
	BusinessAddress            *string  `json:"businessAddress"`
	BusinessDescription        *string  `json:"businessDescription"`
	BusinessType               *string  `json:"businessType"`
	BusinessTypeOther          *string  `json:"businessTypeOther"`
	BusinessLogoURL            *string  `json:"businessLogoUrl"`
	CoverImageURL              *string  `json:"coverImageUrl"`
	BusinessPhone              *string  `json:"businessPhone"`
	BusinessEmail              *string  `json:"businessEmail"`
	Website                    *string  `json:"website"`
	UpiID                      *string  `json:"upiId"`
	BusinessRegistrationNumber *string  `json:"businessRegistrationNumber"`
	SupportContact             *string  `json:"supportContact"`
	Kyc                        *kycReq  `json:"kyc"`
	BankAccount                *bankReq `json:"bankAccount"`
}

type kycReq struct {
	DocumentURL string `json:"documentUrl"`
	// Both optional: KYC can be submitted in stages, and a null value means
	// "not submitted yet" (patterns run on non-nil values only).
	GstNumber *string `json:"gstNumber"`
	PanNumber *string `json:"panNumber"`
	// KYC-filed legal business name, which may differ from display businessName.
	BusinessName *string `json:"businessName"`
}

type bankReq struct {
	AccountNumber string `json:"accountNumber"`
	IFSC          string `json:"ifsc"`
	HolderName    string `json:"holderName"`
}

// Java validates these with @Pattern; same expressions.
var (
	gstRe  = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z]{1}[1-9A-Z]{1}Z[0-9A-Z]{1}$`)
	panRe  = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]{1}$`)
	ifscRe = regexp.MustCompile(`^[A-Z]{4}0[A-Z0-9]{6}$`)
	acctRe = regexp.MustCompile(`^\d{9,18}$`)
)

func validateVendorReq(req *vendorReq) validate.Errors {
	var e validate.Errors
	if req.BusinessName != nil && strings.TrimSpace(*req.BusinessName) == "" {
		e = append(e, "Business name cannot be blank")
	}
	e.MaxLength("Business name", req.BusinessName, 255)
	e.MaxLength("Business address", req.BusinessAddress, 2000)
	e.MaxLength("Business description", req.BusinessDescription, 2000)
	e.MaxLength("Business type", req.BusinessType, 50)
	e.MaxLength("Business type other", req.BusinessTypeOther, 100)
	e.MaxLength("Business logo URL", req.BusinessLogoURL, 500)
	e.URL("Business logo URL", req.BusinessLogoURL)
	e.MaxLength("Cover image URL", req.CoverImageURL, 500)
	e.URL("Cover image URL", req.CoverImageURL)
	e.MaxLength("Business registration number", req.BusinessRegistrationNumber, 50)
	e.MaxLength("Support contact", req.SupportContact, 255)
	e.Phone("Business phone", req.BusinessPhone)
	e.Email("Business email", req.BusinessEmail)
	e.URL("Website", req.Website)
	e.UpiID("UPI id", req.UpiID)

	if req.Kyc != nil {
		req.Kyc.DocumentURL = strings.TrimSpace(req.Kyc.DocumentURL)
		if req.Kyc.DocumentURL == "" {
			e = append(e, "kyc.documentUrl is required")
		} else {
			e.MaxLength("kyc.documentUrl", &req.Kyc.DocumentURL, 500)
			e.URL("kyc.documentUrl", &req.Kyc.DocumentURL)
		}
		if req.Kyc.BusinessName != nil {
			trimmed := strings.TrimSpace(*req.Kyc.BusinessName)
			if trimmed == "" {
				e = append(e, "kyc.businessName cannot be blank")
			} else {
				req.Kyc.BusinessName = &trimmed
			}
		}
		e.MaxLength("kyc.businessName", req.Kyc.BusinessName, 255)
		if req.Kyc.GstNumber != nil {
			v := strings.ToUpper(strings.TrimSpace(*req.Kyc.GstNumber))
			req.Kyc.GstNumber = &v
			if !gstRe.MatchString(v) {
				e = append(e, "Invalid GST number")
			}
		}
		if req.Kyc.PanNumber != nil {
			v := strings.ToUpper(strings.TrimSpace(*req.Kyc.PanNumber))
			req.Kyc.PanNumber = &v
			if !panRe.MatchString(v) {
				e = append(e, "Invalid PAN number")
			}
		}
	}

	if req.BankAccount != nil {
		req.BankAccount.AccountNumber = strings.TrimSpace(req.BankAccount.AccountNumber)
		req.BankAccount.IFSC = strings.ToUpper(strings.TrimSpace(req.BankAccount.IFSC))
		req.BankAccount.HolderName = strings.TrimSpace(req.BankAccount.HolderName)

		e.Required("Account number", req.BankAccount.AccountNumber)
		if req.BankAccount.AccountNumber != "" && !acctRe.MatchString(req.BankAccount.AccountNumber) {
			e = append(e, "Account number must be 9 to 18 digits")
		}
		e.Required("IFSC", req.BankAccount.IFSC)
		if req.BankAccount.IFSC != "" && !ifscRe.MatchString(req.BankAccount.IFSC) {
			e = append(e, "Invalid IFSC code")
		}
		e.Required("Holder name", req.BankAccount.HolderName)
		e.MaxLength("Holder name", &req.BankAccount.HolderName, 150)
	}
	return e
}

func (h *Handler) upsert(w http.ResponseWriter, r *http.Request) {
	var req vendorReq
	if !httpx.Decode(w, r, &req) {
		return
	}
	if e := validateVendorReq(&req); len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}

	userID, _ := middleware.UserID(r.Context())

	tx, err := h.db.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())

	var existing *string
	var isDeleted bool
	checkErr := tx.QueryRow(r.Context(),
		`SELECT business_name, is_deleted FROM vendors WHERE user_id = $1`, userID).Scan(&existing, &isDeleted)
	if checkErr == nil && isDeleted {
		response.Error(w, http.StatusForbidden, "Vendor profile has been deleted", "VENDOR_DELETED")
		return
	}
	if checkErr != nil && !errors.Is(checkErr, pgx.ErrNoRows) {
		httpx.Fail(w, checkErr)
		return
	}

	name := req.BusinessName
	if name == nil || strings.TrimSpace(*name) == "" {
		if errors.Is(checkErr, pgx.ErrNoRows) || existing == nil {
			response.Error(w, http.StatusBadRequest,
				"Business name is required", "VALIDATION_ERROR")
			return
		}
		name = existing
	} else {
		trimmed := strings.TrimSpace(*name)
		name = &trimmed
	}

	if _, err := tx.Exec(r.Context(),
		`INSERT INTO vendors (user_id, business_name, business_address, business_description,
		    business_type, business_type_other, business_logo_url, cover_image_url,
		    business_phone, business_email, website, upi_id,
		    business_registration_number, support_contact)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		 ON CONFLICT (user_id) DO UPDATE SET
		    -- COALESCE, not excluded.*: this is a partial update, so a field the
		    -- client did not send keeps the value it already had. Assigning
		    -- excluded.* wiped address, phone and website whenever a vendor
		    -- edited only their business name.
		    business_name = COALESCE(excluded.business_name, vendors.business_name),
		    business_address = COALESCE(excluded.business_address, vendors.business_address),
		    business_description = COALESCE(excluded.business_description, vendors.business_description),
		    business_type = COALESCE(excluded.business_type, vendors.business_type),
		    business_type_other = COALESCE(excluded.business_type_other, vendors.business_type_other),
		    business_logo_url = COALESCE(excluded.business_logo_url, vendors.business_logo_url),
		    cover_image_url = COALESCE(excluded.cover_image_url, vendors.cover_image_url),
		    business_phone = COALESCE(excluded.business_phone, vendors.business_phone),
		    business_email = COALESCE(excluded.business_email, vendors.business_email),
		    website = COALESCE(excluded.website, vendors.website),
		    upi_id = COALESCE(excluded.upi_id, vendors.upi_id),
		    business_registration_number = COALESCE(excluded.business_registration_number,
		        vendors.business_registration_number),
		    support_contact = COALESCE(excluded.support_contact, vendors.support_contact),
		    updated_at = CURRENT_TIMESTAMP`,
		userID, name, req.BusinessAddress, req.BusinessDescription,
		req.BusinessType, req.BusinessTypeOther, req.BusinessLogoURL, req.CoverImageURL,
		req.BusinessPhone, req.BusinessEmail, req.Website, req.UpiID,
		req.BusinessRegistrationNumber, req.SupportContact); err != nil {
		httpx.Fail(w, err)
		return
	}

	if req.Kyc != nil {
		// Submitting KYC moves kyc_status to SUBMITTED for admin review.
		// A vendor can never set APPROVED themselves.
		if _, err := tx.Exec(r.Context(),
			`UPDATE vendors SET kyc_document_url = $2, kyc_status = 'SUBMITTED',
			    kyc_gst_number = COALESCE($3, kyc_gst_number),
			    kyc_pan_number = COALESCE($4, kyc_pan_number),
			    kyc_business_name = COALESCE($5, kyc_business_name, business_name),
			    kyc_business_address = COALESCE($6, kyc_business_address, business_address),
			    kyc_rejection_reason = NULL, updated_at = CURRENT_TIMESTAMP
			 WHERE user_id = $1 AND is_deleted = FALSE`,
			userID, req.Kyc.DocumentURL,
			req.Kyc.GstNumber, req.Kyc.PanNumber, req.Kyc.BusinessName, req.BusinessAddress); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				switch {
				case strings.Contains(pgErr.ConstraintName, "gst"):
					response.Error(w, http.StatusConflict,
						"GST Number already registered", "DUPLICATE_GST")
				case strings.Contains(pgErr.ConstraintName, "pan"):
					response.Error(w, http.StatusConflict,
						"PAN Number already registered", "DUPLICATE_PAN")
				default:
					response.Error(w, http.StatusConflict,
						"Those KYC details are already registered", "DUPLICATE_VALUE")
				}
				return
			}
			httpx.Fail(w, err)
			return
		}
	}

	if req.BankAccount != nil {
		if _, err := tx.Exec(r.Context(),
			`UPDATE vendors SET bank_account_masked = $2, bank_ifsc = $3, bank_holder_name = $4,
			    updated_at = CURRENT_TIMESTAMP
			 WHERE user_id = $1 AND is_deleted = FALSE`,
			userID, mask(req.BankAccount.AccountNumber), req.BankAccount.IFSC, req.BankAccount.HolderName); err != nil {
			httpx.Fail(w, err)
			return
		}
	}

	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}

	v, err := h.load(r, userID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Vendor saved successfully", v)
}

func (h *Handler) dashboard(w http.ResponseWriter, r *http.Request) {
	userID, _ := middleware.UserID(r.Context())
	var d struct {
		TotalHalls    int64  `json:"totalHalls"`
		TotalHotels   int64  `json:"totalHotels"`
		KycStatus     string `json:"kycStatus"`
		AccountStatus string `json:"accountStatus"`

		TotalProperties   int64   `json:"totalProperties"`
		TotalBookings     int64   `json:"totalBookings"`
		ConfirmedBookings int64   `json:"confirmedBookings"`
		Revenue           float64 `json:"revenue"`
		PendingQuotes     int64   `json:"pendingQuotes"`
	}
	err := h.db.QueryRow(r.Context(), `
		SELECT (SELECT count(*) FROM facilities
		          WHERE owner_id = $1 AND type = 'MARRIAGE_HALL' AND is_deleted = FALSE),
		       (SELECT count(*) FROM facilities
		          WHERE owner_id = $1 AND type = 'HOTEL' AND is_deleted = FALSE),
		       COALESCE((SELECT kyc_status FROM vendors WHERE user_id = $1 AND is_deleted = FALSE LIMIT 1), 'NONE'),
		       COALESCE((SELECT status FROM vendors WHERE user_id = $1 AND is_deleted = FALSE LIMIT 1), 'PENDING'),
		       (SELECT count(*) FROM facilities WHERE owner_id = $1 AND is_deleted = FALSE),
		       (SELECT count(*) FROM bookings b JOIN facilities f ON f.id = b.target_id
		          WHERE f.owner_id = $1 AND b.is_deleted = FALSE),
		       (SELECT count(*) FROM bookings b JOIN facilities f ON f.id = b.target_id
		          WHERE f.owner_id = $1 AND b.is_deleted = FALSE AND b.status = 'CONFIRMED'),
		       GREATEST(
		         (SELECT COALESCE(sum(p.amount),0) FROM payments p
		            JOIN bookings b ON b.id = p.booking_id
		            JOIN facilities f ON f.id = b.target_id
		            WHERE f.owner_id = $1 AND b.is_deleted = FALSE AND p.status IN ('SUCCESS', 'PARTIALLY_REFUNDED', 'REFUNDED'))
		         - (SELECT COALESCE(sum(rf.amount),0) FROM refunds rf
		              JOIN payments p2 ON p2.id = rf.payment_id
		              JOIN bookings b2 ON b2.id = p2.booking_id
		              JOIN facilities f2 ON f2.id = b2.target_id
		              WHERE f2.owner_id = $1 AND rf.status = 'SUCCESS'),
		         0),
		       (SELECT count(*) FROM quotes q JOIN facilities f ON f.id = q.facility_id
		          WHERE f.owner_id = $1 AND q.status IN ('REQUESTED','COUNTERED'))`,
		userID).Scan(&d.TotalHalls, &d.TotalHotels, &d.KycStatus, &d.AccountStatus,
		&d.TotalProperties, &d.TotalBookings, &d.ConfirmedBookings,
		&d.Revenue, &d.PendingQuotes)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Dashboard retrieved successfully", d)
}

// mask keeps only the last four digits, the most that should ever be displayed.
func mask(account string) string {
	account = strings.TrimSpace(account)
	if len(account) <= 4 {
		return strings.Repeat("*", len(account))
	}
	return strings.Repeat("*", len(account)-4) + account[len(account)-4:]
}
