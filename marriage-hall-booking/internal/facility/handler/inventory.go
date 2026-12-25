package handler

import (
	"net/http"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/middleware"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/response"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/validate"
)

// RegisterInventory mounts the sub-resources of a facility: policies.
//
// Reads are public; every write requires ownership of the parent facility.
func (h *Handler) RegisterInventory(mux *http.ServeMux) {
	auth := middleware.RequireAuth(h.signer)
	owner := func(fn http.HandlerFunc) http.Handler {
		return middleware.Chain(fn, auth,
			middleware.RequireRole(domain.RoleHallOwner, domain.RoleAdmin, domain.RoleSuperAdmin))
	}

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
