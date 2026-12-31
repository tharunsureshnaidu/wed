package handler

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/response"
)

type termsDocument struct {
	Title     string     `json:"title"`
	Content   string     `json:"content"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

func (h *Handler) loadTerms(ctx context.Context) (*termsDocument, error) {
	rows, err := h.db.Query(ctx, `
		SELECT key, COALESCE(value, ''), updated_at
		  FROM app_settings
		 WHERE key IN ('legal.terms.title', 'legal.terms.content')
		   AND is_public = TRUE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	doc := &termsDocument{Title: "Terms & Conditions"}
	var newest time.Time
	found := false
	for rows.Next() {
		var key, value string
		var at *time.Time
		if err := rows.Scan(&key, &value, &at); err != nil {
			return nil, err
		}
		found = true
		switch key {
		case "legal.terms.title":
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				doc.Title = trimmed
			}
		case "legal.terms.content":
			doc.Content = value
		}
		if at != nil && at.After(newest) {
			newest = *at
			cp := *at
			doc.UpdatedAt = &cp
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !found || strings.TrimSpace(doc.Content) == "" {
		return nil, nil
	}
	return doc, nil
}

// getTerms serves GET /api/terms-conditions and GET /api/v1/terms-conditions.
// Public endpoint (no authentication required) so guests on Login/SignUp can read terms.
func (h *Handler) getTerms(w http.ResponseWriter, r *http.Request) {
	if h.db == nil {
		response.Error(w, http.StatusServiceUnavailable, "Terms & Conditions are currently unavailable", "TERMS_UNAVAILABLE")
		return
	}
	doc, err := h.loadTerms(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if doc == nil {
		response.Error(w, http.StatusNotFound, "Terms & Conditions not found", "TERMS_NOT_FOUND")
		return
	}
	response.OK(w, "Terms & Conditions retrieved successfully", doc)
}
