package handler

import (
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/middleware"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/response"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/validate"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/venuetype"
)

// RegisterInventory mounts the sub-resources of a facility: room types, packages,
// add-ons, advance rules, policies and pricing rules.
//
// Reads are public (a customer browsing a hall needs to see its packages and
// prices); every write requires ownership of the parent facility.
func (h *Handler) RegisterInventory(mux *http.ServeMux) {
	auth := middleware.RequireAuth(h.signer)
	owner := func(fn http.HandlerFunc) http.Handler {
		return middleware.Chain(fn, auth,
			middleware.RequireRole(domain.RoleHallOwner, domain.RoleAdmin, domain.RoleSuperAdmin))
	}

	mux.Handle("DELETE /api/v1/hotels/{id}/room-types/{childId}", owner(h.deleteRoomType))

	mux.HandleFunc("GET /api/v1/hotels/{id}/hourly-packages", h.listHourlyPackages)
	mux.Handle("POST /api/v1/hotels/{id}/hourly-packages", owner(h.createHourlyPackage))
	mux.Handle("DELETE /api/v1/hotels/{id}/hourly-packages/{childId}", owner(h.deleteHourlyPackage))

	mux.HandleFunc("GET /api/v1/halls/{id}/addons", h.listAddons)
	mux.Handle("POST /api/v1/halls/{id}/addons", owner(h.createAddon))
	mux.Handle("DELETE /api/v1/halls/{id}/addons/{childId}", owner(h.deleteAddon))

	mux.HandleFunc("GET /api/v1/halls/{id}/advance-rules", h.getAdvanceRule)
	mux.Handle("POST /api/v1/halls/{id}/advance-rules", owner(h.setAdvanceRule))

	mux.HandleFunc("GET /api/v1/facilities/{id}/policies", h.listPolicies)
	mux.Handle("POST /api/v1/facilities/{id}/policies", owner(h.createPolicy))
	mux.Handle("PUT /api/v1/facilities/{id}/policies/{childId}", owner(h.updatePolicy))
	mux.Handle("DELETE /api/v1/facilities/{id}/policies/{childId}", owner(h.deletePolicy))
}

// parent validates the {id} path value without an ownership check, for reads.
func parent(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !httpx.ValidUUID(id) {
		response.Error(w, http.StatusBadRequest, "Invalid facility id", "VALIDATION_ERROR")
		return "", false
	}
	return id, true
}

// child validates the sub-resource id.
func child(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("childId")
	if !httpx.ValidUUID(id) {
		response.Error(w, http.StatusBadRequest, "Invalid id", "VALIDATION_ERROR")
		return "", false
	}
	return id, true
}

// deleted soft-deletes a child row, scoped to its parent facility so an owner
// cannot delete a row belonging to someone else's facility by guessing its id.
func (h *Handler) softDeleteChild(w http.ResponseWriter, r *http.Request, table string) {
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}
	childID, ok := child(w, r)
	if !ok {
		return
	}
	tag, err := h.repo.Pool().Exec(r.Context(),
		`UPDATE `+table+` SET is_deleted = TRUE, updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND facility_id = $2 AND is_deleted = FALSE`, childID, facilityID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		response.Error(w, http.StatusNotFound, "Not found", "NOT_FOUND")
		return
	}
	response.OK(w, "Deleted successfully", nil)
}

func (h *Handler) hardDeleteChild(w http.ResponseWriter, r *http.Request, table string) {
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}
	childID, ok := child(w, r)
	if !ok {
		return
	}
	tag, err := h.repo.Pool().Exec(r.Context(),
		`DELETE FROM `+table+` WHERE id = $1 AND facility_id = $2`, childID, facilityID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		response.Error(w, http.StatusNotFound, "Not found", "NOT_FOUND")
		return
	}
	response.OK(w, "Deleted successfully", nil)
}

func (h *Handler) deleteRoomType(w http.ResponseWriter, r *http.Request) {
	h.softDeleteChild(w, r, "room_types")
}

// --- hotel hourly packages ---

type hourlyPackageReq struct {
	Hours int     `json:"hours"`
	Price float64 `json:"price"`
}

func (h *Handler) listHourlyPackages(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := parent(w, r)
	if !ok {
		return
	}
	rows, err := h.repo.Pool().Query(r.Context(),
		`SELECT id, facility_id, hours, price, created_at, updated_at
		 FROM hotel_hourly_packages
		 WHERE facility_id = $1
		 ORDER BY hours ASC`, facilityID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	type row struct {
		ID         string    `json:"id"`
		FacilityID string    `json:"facilityId"`
		Hours      int       `json:"hours"`
		Price      float64   `json:"price"`
		CreatedAt  time.Time `json:"createdAt"`
		UpdatedAt  time.Time `json:"updatedAt"`
	}
	out := []row{}
	for rows.Next() {
		var item row
		if err := rows.Scan(&item.ID, &item.FacilityID, &item.Hours, &item.Price, &item.CreatedAt, &item.UpdatedAt); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Hourly packages retrieved successfully", out)
}

func (h *Handler) createHourlyPackage(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}
	f, err := h.repo.Get(r.Context(), facilityID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if venuetype.Stored(f.Type) != venuetype.Hotel {
		response.Error(w, http.StatusBadRequest, "Hourly booking options are only supported for hotels", "INVALID_VENUE")
		return
	}
	var req hourlyPackageReq
	if !httpx.Decode(w, r, &req) {
		return
	}
	var e validate.Errors
	if req.Hours <= 0 || req.Hours > 24 {
		e = append(e, "hours must be between 1 and 24")
	}
	if req.Price < 0 {
		e = append(e, "price cannot be negative")
	}
	var count int
	_ = h.repo.Pool().QueryRow(r.Context(),
		`SELECT COUNT(*) FROM hotel_hourly_packages WHERE facility_id = $1`, facilityID).Scan(&count)
	if count >= 3 {
		e = append(e, "A maximum of 3 hourly booking options are allowed")
	}
	if len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}

	var id string
	if err := h.repo.Pool().QueryRow(r.Context(),
		`INSERT INTO hotel_hourly_packages (facility_id, hours, price)
		 VALUES ($1, $2, $3)
		 RETURNING id`, facilityID, req.Hours, req.Price).Scan(&id); err != nil {
		if isUniqueViolation(err) {
			response.Error(w, http.StatusConflict, "An hourly package for that duration already exists", "HOURLY_PACKAGE_EXISTS")
			return
		}
		httpx.Fail(w, err)
		return
	}
	_, _ = h.repo.Pool().Exec(r.Context(),
		`UPDATE facilities SET hourly_booking_enabled = TRUE WHERE id = $1`, facilityID)

	response.Created(w, "Hourly package created successfully",
		"/api/v1/hotels/"+facilityID+"/hourly-packages/"+id, map[string]any{
			"id": id, "facilityId": facilityID, "hours": req.Hours, "price": req.Price,
		})
}

func (h *Handler) deleteHourlyPackage(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}
	childID, ok := child(w, r)
	if !ok {
		return
	}
	tag, err := h.repo.Pool().Exec(r.Context(),
		`DELETE FROM hotel_hourly_packages WHERE id = $1 AND facility_id = $2`, childID, facilityID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		response.Error(w, http.StatusNotFound, "Not found", "NOT_FOUND")
		return
	}
	var count int
	_ = h.repo.Pool().QueryRow(r.Context(),
		`SELECT COUNT(*) FROM hotel_hourly_packages WHERE facility_id = $1`, facilityID).Scan(&count)
	if count == 0 {
		_, _ = h.repo.Pool().Exec(r.Context(),
			`UPDATE facilities SET hourly_booking_enabled = FALSE WHERE id = $1`, facilityID)
	}
	response.OK(w, "Deleted successfully", nil)
}

// --- add-on services ---

type addonReq struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Price       float64 `json:"price"`
	ServiceType *string `json:"serviceType"`
	Unit        *string `json:"unit"`
}

func (h *Handler) createAddon(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}
	var req addonReq
	if !httpx.Decode(w, r, &req) {
		return
	}
	var e validate.Errors
	e.Required("Name", req.Name)
	if req.Price < 0 {
		e = append(e, "price cannot be negative")
	}
	if len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}
	var id string
	if err := h.repo.Pool().QueryRow(r.Context(),
		`INSERT INTO add_on_services (facility_id, name, description, price, service_type, unit)
		 VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		facilityID, req.Name, req.Description, req.Price, req.ServiceType, req.Unit).Scan(&id); err != nil {
		httpx.Fail(w, err)
		return
	}
	response.Created(w, "Add-on created successfully",
		"/api/v1/halls/"+facilityID+"/addons/"+id, map[string]any{
			"id": id, "facilityId": facilityID, "name": req.Name,
			"price": req.Price, "serviceType": req.ServiceType,
		})
}

func (h *Handler) listAddons(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := parent(w, r)
	if !ok {
		return
	}
	rows, err := h.repo.Pool().Query(r.Context(),
		`SELECT id, name, description, price, service_type, unit
		 FROM add_on_services WHERE facility_id = $1 AND is_deleted = FALSE ORDER BY created_at`,
		facilityID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	type row struct {
		ID          string  `json:"id"`
		Name        string  `json:"name"`
		Description *string `json:"description"`
		Price       float64 `json:"price"`
		ServiceType *string `json:"serviceType"`
		Unit        *string `json:"unit"`
	}
	out := []row{}
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.ID, &x.Name, &x.Description, &x.Price, &x.ServiceType, &x.Unit); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Add-ons retrieved successfully", out)
}

func (h *Handler) deleteAddon(w http.ResponseWriter, r *http.Request) {
	h.softDeleteChild(w, r, "add_on_services")
}

// --- token advance rules ---

type advanceRuleReq struct {
	AdvancePercentage    float64 `json:"advancePercentage"`
	MinAdvanceAmount     float64 `json:"minAdvanceAmount"`
	BalanceDueDaysBefore int     `json:"balanceDueDaysBefore"`
	AutoReminderEnabled  bool    `json:"autoReminderEnabled"`
}

// setAdvanceRule upserts: a hall has one advance rule, and POSTing again
// replaces it rather than stacking conflicting rules.
func (h *Handler) setAdvanceRule(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}
	var req advanceRuleReq
	if !httpx.Decode(w, r, &req) {
		return
	}
	var e validate.Errors
	if req.AdvancePercentage <= 0 || req.AdvancePercentage > 100 {
		e = append(e, "advancePercentage must be between 0 and 100")
	}
	if req.MinAdvanceAmount < 0 {
		e = append(e, "minAdvanceAmount cannot be negative")
	}
	if req.BalanceDueDaysBefore < 0 {
		e = append(e, "balanceDueDaysBefore cannot be negative")
	}
	if len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}
	var id string
	if err := h.repo.Pool().QueryRow(r.Context(),
		`INSERT INTO token_advance_rules (facility_id, advance_percentage, min_advance_amount,
		    balance_due_days_before, auto_reminder_enabled, min_percentage)
		 VALUES ($1,$2,$3,$4,$5,$2)
		 ON CONFLICT (facility_id) DO UPDATE SET
		    advance_percentage = excluded.advance_percentage,
		    min_advance_amount = excluded.min_advance_amount,
		    balance_due_days_before = excluded.balance_due_days_before,
		    auto_reminder_enabled = excluded.auto_reminder_enabled,
		    min_percentage = excluded.advance_percentage
		 RETURNING id`,
		facilityID, req.AdvancePercentage, req.MinAdvanceAmount,
		req.BalanceDueDaysBefore, req.AutoReminderEnabled).Scan(&id); err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Advance rule saved successfully", map[string]any{
		"id": id, "facilityId": facilityID, "advancePercentage": req.AdvancePercentage,
		"minAdvanceAmount":     req.MinAdvanceAmount,
		"balanceDueDaysBefore": req.BalanceDueDaysBefore,
		"autoReminderEnabled":  req.AutoReminderEnabled,
	})
}

func (h *Handler) getAdvanceRule(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := parent(w, r)
	if !ok {
		return
	}
	var out struct {
		ID                   string   `json:"id"`
		FacilityID           string   `json:"facilityId"`
		AdvancePercentage    *float64 `json:"advancePercentage"`
		MinAdvanceAmount     *float64 `json:"minAdvanceAmount"`
		BalanceDueDaysBefore *int     `json:"balanceDueDaysBefore"`
		AutoReminderEnabled  bool     `json:"autoReminderEnabled"`
	}
	err := h.repo.Pool().QueryRow(r.Context(),
		`SELECT id, facility_id, advance_percentage, min_advance_amount,
		        balance_due_days_before, COALESCE(auto_reminder_enabled, FALSE)
		 FROM token_advance_rules WHERE facility_id = $1`, facilityID).
		Scan(&out.ID, &out.FacilityID, &out.AdvancePercentage, &out.MinAdvanceAmount,
			&out.BalanceDueDaysBefore, &out.AutoReminderEnabled)
	if errors.Is(err, pgx.ErrNoRows) {
		// No rule configured is a valid state, not an error.
		response.OK(w, "No advance rule configured", nil)
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Advance rule retrieved successfully", out)
}

// --- policies ---

type policyReq struct {
	PolicyType  string `json:"policyType"`
	Description string `json:"description"`
}

func (h *Handler) createPolicy(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}
	var req policyReq
	if !httpx.Decode(w, r, &req) {
		return
	}
	var e validate.Errors
	e.Required("policyType", req.PolicyType)
	e.Required("description", req.Description)
	if len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}
	var id string
	if err := h.repo.Pool().QueryRow(r.Context(),
		`INSERT INTO facility_policies (facility_id, policy_type, description)
		 VALUES ($1,$2,$3) RETURNING id`,
		facilityID, req.PolicyType, req.Description).Scan(&id); err != nil {
		httpx.Fail(w, err)
		return
	}
	response.Created(w, "Policy created successfully",
		"/api/v1/facilities/"+facilityID+"/policies/"+id, map[string]any{
			"id": id, "facilityId": facilityID,
			"policyType": req.PolicyType, "description": req.Description,
		})
}

func (h *Handler) updatePolicy(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}
	policyID, ok := child(w, r)
	if !ok {
		return
	}
	var req policyReq
	if !httpx.Decode(w, r, &req) {
		return
	}
	var e validate.Errors
	e.Required("policyType", req.PolicyType)
	e.Required("description", req.Description)
	if len(e) > 0 {
		response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
		return
	}
	tag, err := h.repo.Pool().Exec(r.Context(),
		`UPDATE facility_policies SET policy_type = $3, description = $4,
		    updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND facility_id = $2`, policyID, facilityID, req.PolicyType, req.Description)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		response.Error(w, http.StatusNotFound, "Policy not found", "NOT_FOUND")
		return
	}
	response.OK(w, "Policy updated successfully", map[string]any{
		"id": policyID, "facilityId": facilityID,
		"policyType": req.PolicyType, "description": req.Description,
	})
}

func (h *Handler) deletePolicy(w http.ResponseWriter, r *http.Request) {
	h.hardDeleteChild(w, r, "facility_policies")
}

func (h *Handler) listPolicies(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := parent(w, r)
	if !ok {
		return
	}
	rows, err := h.repo.Pool().Query(r.Context(),
		`SELECT id, policy_type, description FROM facility_policies
		 WHERE facility_id = $1 ORDER BY created_at`, facilityID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	type row struct {
		ID          string `json:"id"`
		PolicyType  string `json:"policyType"`
		Description string `json:"description"`
	}
	out := []row{}
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.ID, &x.PolicyType, &x.Description); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Policies retrieved successfully", out)
}
