package handler

import (
	"net/http"
	"strings"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/payment/service"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/middleware"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/response"
)

func (h *Handler) RegisterPolicyRoutes(mux *http.ServeMux) {
	auth := middleware.RequireAuth(h.signer)
	mux.Handle("GET /api/v1/payment-policies", auth(http.HandlerFunc(h.getPolicy)))
	mux.Handle("PUT /api/v1/payment-policies", middleware.Chain(
		http.HandlerFunc(h.upsertPolicy), auth, middleware.RequireRole(domain.RoleAdmin, domain.RoleSuperAdmin)))
	mux.Handle("GET /api/v1/facilities/{facilityId}/payment-policy", auth(http.HandlerFunc(h.getFacilityPolicy)))
	mux.Handle("PUT /api/v1/facilities/{facilityId}/payment-policy", middleware.Chain(
		http.HandlerFunc(h.upsertFacilityPolicy), auth, middleware.RequireRole(domain.RoleAdmin, domain.RoleSuperAdmin, domain.RoleHallOwner)))
}

type policyRequest struct {
	AdvancePercent             float64 `json:"advancePercent"`
	MinAdvanceAmount           float64 `json:"minAdvanceAmount"`
	MaxAdvanceAmount           float64 `json:"maxAdvanceAmount"`
	BalanceDueHoursBeforeEvent int     `json:"balanceDueHoursBeforeEvent"`
	CancellationWindowHours    int     `json:"cancellationWindowHours"`
	CancellationPenaltyPercent float64 `json:"cancellationPenaltyPercent"`
}

func (r policyRequest) toServicePolicy() service.Policy {
	return service.Policy{
		AdvancePercent:             r.AdvancePercent,
		MinAdvanceAmount:           r.MinAdvanceAmount,
		MaxAdvanceAmount:           r.MaxAdvanceAmount,
		BalanceDueHoursBeforeEvent: r.BalanceDueHoursBeforeEvent,
		CancellationWindowHours:    r.CancellationWindowHours,
		CancellationPenaltyPercent: r.CancellationPenaltyPercent,
	}
}

func (h *Handler) getPolicy(w http.ResponseWriter, r *http.Request) {
	bookingID := strings.TrimSpace(r.URL.Query().Get("bookingId"))
	if bookingID != "" {
		if !httpx.ValidUUID(bookingID) {
			response.Error(w, http.StatusBadRequest, "Invalid booking id", "VALIDATION_ERROR")
			return
		}
		userID, _ := middleware.UserID(r.Context())
		policy, err := h.svc.LoadPolicyForBookingForUser(r.Context(), bookingID, userID, isAdminOrSuper(r))
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		response.OK(w, "Payment policy retrieved", policy)
		return
	}
	policy, err := h.svc.LoadPolicyForBooking(r.Context(), "")
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Payment policy retrieved", policy)
}

func (h *Handler) getFacilityPolicy(w http.ResponseWriter, r *http.Request) {
	facilityID := r.PathValue("facilityId")
	if !httpx.ValidUUID(facilityID) {
		response.Error(w, http.StatusBadRequest, "Invalid facility id", "VALIDATION_ERROR")
		return
	}
	if h.svc != nil && h.svc.Pool() != nil {
		var exists bool
		if err := h.svc.Pool().QueryRow(r.Context(),
			`SELECT EXISTS(SELECT 1 FROM facilities WHERE id = $1 AND is_deleted = FALSE)`,
			facilityID).Scan(&exists); err != nil {
			httpx.Fail(w, err)
			return
		}
		if !exists {
			response.Error(w, http.StatusNotFound, "Facility not found", "FACILITY_NOT_FOUND")
			return
		}
	}
	policy, err := h.svc.LoadPolicyForFacility(r.Context(), facilityID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Facility payment policy retrieved", policy)
}

func (h *Handler) upsertPolicy(w http.ResponseWriter, r *http.Request) {
	var req policyRequest
	if !httpx.Decode(w, r, &req) {
		return
	}
	rawPolicy := req.toServicePolicy()
	if err := rawPolicy.Validate(); err != nil {
		response.Error(w, http.StatusBadRequest, err.Error(), "INVALID_POLICY")
		return
	}
	policy := rawPolicy.Normalize()
	stored, err := h.svc.UpsertPolicy(r.Context(), "MARKETPLACE", "", policy)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Marketplace payment policy updated", stored)
}

func (h *Handler) upsertFacilityPolicy(w http.ResponseWriter, r *http.Request) {
	facilityID := r.PathValue("facilityId")
	if !httpx.ValidUUID(facilityID) {
		response.Error(w, http.StatusBadRequest, "Invalid facility id", "VALIDATION_ERROR")
		return
	}
	userID, _ := middleware.UserID(r.Context())
	if !isAdminOrSuper(r) {
		var ownerID int64
		if err := h.svc.Pool().QueryRow(r.Context(), `SELECT owner_id FROM facilities WHERE id = $1 AND is_deleted = FALSE`, facilityID).Scan(&ownerID); err != nil {
			response.Error(w, http.StatusNotFound, "Facility not found", "FACILITY_NOT_FOUND")
			return
		}
		if ownerID != userID {
			response.Error(w, http.StatusForbidden, "You can only manage your own facility policy", "FORBIDDEN")
			return
		}
	}
	var req policyRequest
	if !httpx.Decode(w, r, &req) {
		return
	}
	rawPolicy := req.toServicePolicy()
	if err := rawPolicy.Validate(); err != nil {
		response.Error(w, http.StatusBadRequest, err.Error(), "INVALID_POLICY")
		return
	}
	policy := rawPolicy.Normalize()
	stored, err := h.svc.UpsertPolicy(r.Context(), "VENUE", facilityID, policy)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Facility payment policy updated", stored)
}
