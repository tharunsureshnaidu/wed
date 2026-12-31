package handler

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/logger"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/middleware"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/response"
)

// feedLimit caps a page. The app shows a scrolling list, so the cap exists to
// bound the query rather than to match any screen.
const feedLimit = 20

const maxFeedLimit = 100

// list is the notification feed: GET /api/v1/notifications.
//
// Returns the caller's own notifications only. Admin ops rows carry a NULL
// recipient_user_id by design (one shared ops inbox, migration 034), so they
// never appear in anyone's personal feed - an admin sees what was addressed to
// them as a person, not the platform queue.
func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserID(r.Context())
	if !ok {
		response.Error(w, http.StatusUnauthorized, "Authentication required", "UNAUTHORIZED")
		return
	}

	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = feedLimit
	}
	if limit > maxFeedLimit {
		limit = maxFeedLimit
	}

	// (created_at, id) keyset cursor prevents skipping notifications that share
	// the exact same timestamp across page boundaries.
	var before *time.Time
	var beforeID *string
	if v := q.Get("before"); v != "" {
		t, bid, errMsg := parseBeforeCursor(v)
		if errMsg != "" {
			response.Error(w, http.StatusBadRequest, errMsg, "VALIDATION_ERROR")
			return
		}
		before = t
		beforeID = bid
	}

	items, err := h.svc.Feed(r.Context(), userID, q.Get("unreadOnly") == "true", before, beforeID, limit)
	if err != nil {
		logger.Error("notify: feed", logger.Err(err))
		response.Error(w, http.StatusInternalServerError, "Could not load notifications", "INTERNAL_ERROR")
		return
	}
	unread, err := h.svc.UnreadCount(r.Context(), userID)
	if err != nil {
		logger.Error("notify: unread count", logger.Err(err))
		response.Error(w, http.StatusInternalServerError, "Could not load notifications", "INTERNAL_ERROR")
		return
	}

	// nextBefore is returned only on a full page. Sending it on a short page
	// would make the client fetch once more to discover the end.
	var nextBefore *string
	if len(items) == limit {
		last := items[len(items)-1]
		c := last.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" + last.ID
		nextBefore = &c
	}

	// "content" matches every other list in this service, so one client helper
	// reads them all. There is deliberately no page/totalElements here: this is
	// a keyset cursor, and reporting a page number for a feed that shifts as
	// notifications arrive would be a number the client could not act on.
	//
	// "items" is kept as an alias because the app shipped against it.
	response.OK(w, "Notifications retrieved successfully", map[string]any{
		"content":     items,
		"items":       items,
		"unreadCount": unread,
		"nextBefore":  nextBefore,
	})
}

// unreadCount is the badge on the bell icon: GET /api/v1/notifications/unread-count.
// Separate from the list because the app polls this far more often than it
// opens the screen, and it must not pay for a page of rows to draw a number.
func (h *Handler) unreadCount(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserID(r.Context())
	if !ok {
		response.Error(w, http.StatusUnauthorized, "Authentication required", "UNAUTHORIZED")
		return
	}
	n, err := h.svc.UnreadCount(r.Context(), userID)
	if err != nil {
		logger.Error("notify: unread count", logger.Err(err))
		response.Error(w, http.StatusInternalServerError, "Could not load unread count", "INTERNAL_ERROR")
		return
	}
	response.OK(w, "Unread count retrieved successfully", map[string]any{"unreadCount": n})
}

// markRead marks one feed item read: PUT /api/v1/notifications/{id}/read.
//
// Idempotent: marking an already-read notification is a 200 with updated 0, not
// an error. The app fires this on scroll and must not have to track what it has
// already sent.
func (h *Handler) markRead(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserID(r.Context())
	if !ok {
		response.Error(w, http.StatusUnauthorized, "Authentication required", "UNAUTHORIZED")
		return
	}
	// Validated as a UUID, not just length-checked: the column is uuid, so a
	// non-UUID string fails the cast inside Postgres and surfaces as a 500.
	// Bad input from a client is a 400.
	id := r.PathValue("id")
	if !httpx.ValidUUID(id) {
		response.Error(w, http.StatusBadRequest, "Invalid notification id", "VALIDATION_ERROR")
		return
	}
	n, err := h.svc.MarkRead(r.Context(), userID, id)
	if err != nil {
		logger.Error("notify: mark read", logger.Err(err))
		response.Error(w, http.StatusInternalServerError, "Could not update notification", "INTERNAL_ERROR")
		return
	}
	unread, err := h.svc.UnreadCount(r.Context(), userID)
	if err != nil {
		logger.Error("notify: unread count", logger.Err(err))
		response.Error(w, http.StatusInternalServerError, "Could not update notification", "INTERNAL_ERROR")
		return
	}
	// The fresh count comes back so the badge updates without a second call.
	response.OK(w, "Notification marked as read", map[string]any{
		"updated": n, "unreadCount": unread,
	})
}

// markAllRead is the "Read All" button: PUT /api/v1/notifications/read-all.
func (h *Handler) markAllRead(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserID(r.Context())
	if !ok {
		response.Error(w, http.StatusUnauthorized, "Authentication required", "UNAUTHORIZED")
		return
	}
	n, err := h.svc.MarkAllRead(r.Context(), userID)
	if err != nil {
		logger.Error("notify: mark all read", logger.Err(err))
		response.Error(w, http.StatusInternalServerError, "Could not update notifications", "INTERNAL_ERROR")
		return
	}
	response.OK(w, "All notifications marked as read", map[string]any{
		"updated": n, "unreadCount": 0,
	})
}

// repairCursor undoes the one mangling a client reliably inflicts on the
// keyset cursor: "+" in a query string decodes to a space, so the "+05:30"
// offset arrives as " 05:30". The cursor is our own value handed back
// verbatim, so repairing it is kinder than a 400 the app author has to debug.
//
// Anything else is left alone and fails the parse, which is what a genuinely
// bad cursor should do.
func parseBeforeCursor(v string) (*time.Time, *string, string) {
	tsPart := v
	var idPart *string
	if idx := strings.IndexByte(v, '|'); idx >= 0 {
		tsPart = v[:idx]
		rawID := strings.TrimSpace(v[idx+1:])
		if !httpx.ValidUUID(rawID) {
			return nil, nil, "before cursor id must be a valid UUID"
		}
		idPart = &rawID
	}
	t, err := time.Parse(time.RFC3339, repairCursor(tsPart))
	if err != nil {
		return nil, nil, "before must be an RFC3339 timestamp"
	}
	return &t, idPart, ""
}

func repairCursor(v string) string {
	i := strings.LastIndex(v, " ")
	if i <= 0 || i == len(v)-1 || !strings.Contains(v[i+1:], ":") {
		return v
	}
	return v[:i] + "+" + v[i+1:]
}
