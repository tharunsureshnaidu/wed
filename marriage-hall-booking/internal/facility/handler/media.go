package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/audit"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/events"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/logger"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/middleware"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/response"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/storage"
)

// RegisterMedia mounts the image/video routes.
//
// POST /api/v1/facilities/{id}/media accepts one or more image/video files in a
// single multipart/form-data request, detects each file's kind from its bytes,
// and stores it in facility_images or facility_videos accordingly.
func (h *Handler) RegisterMedia(mux *http.ServeMux) {
	owner := func(fn http.HandlerFunc) http.Handler {
		return middleware.Chain(fn, middleware.RequireAuth(h.signer),
			middleware.RequireRole(domain.RoleHallOwner, domain.RoleAdmin, domain.RoleSuperAdmin))
	}
	mux.Handle("POST /api/v1/facilities/{id}/media", owner(h.addMedia))
	mux.Handle("PUT /api/v1/facilities/{id}/media/reorder", owner(h.reorderMedia))
	mux.Handle("PUT /api/v1/facilities/{id}/images/{childId}/cover", owner(h.setCover))
	mux.Handle("DELETE /api/v1/facilities/{id}/media/{childId}", owner(h.deleteMedia))
	mux.Handle("POST /api/v1/facilities/{id}/block", owner(h.block))
	mux.Handle("POST /api/v1/facilities/{id}/unblock", owner(h.unblock))
}

const (
	maxMediaFiles        = 25
	maxVideosPerRequest  = 5
	maxMediaRequestBytes = storage.MaxVideoBytes + 50<<20 // 250 MB total multipart body cap
)

var mediaFieldNames = []string{
	"coverImage",
	"media",
	"files",
	"file",
	"images",
	"image",
	"photos",
	"videos",
	"video",
}

type mediaItemResp struct {
	ID         string `json:"id"`
	FacilityID string `json:"facilityId"`
	Type       string `json:"type"`
	URL        string `json:"url"`
	IsCover    *bool  `json:"isCover,omitempty"`
	SortOrder  int    `json:"sortOrder"`
	Status     string `json:"status"`
}

func (h *Handler) addMedia(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}
	if !isMultipart(r) {
		response.Error(w, http.StatusBadRequest, "Content-Type must be multipart/form-data", "VALIDATION_ERROR")
		return
	}

	// Extend per-connection deadlines for large authenticated media uploads (up to 200MB videos)
	// matching nginx's 300s proxy_read_timeout without weakening global server Slowloris defaults.
	rc := http.NewResponseController(w)
	uploadDeadline := time.Now().Add(5 * time.Minute)
	_ = rc.SetReadDeadline(uploadDeadline)
	_ = rc.SetWriteDeadline(uploadDeadline)

	r.Body = http.MaxBytesReader(w, r.Body, maxMediaRequestBytes)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		response.Error(w, http.StatusBadRequest, "File is too large or the form is malformed", "VALIDATION_ERROR")
		return
	}

	type incomingFile struct {
		fh           *multipart.FileHeader
		isCoverField bool
		kind         storage.Kind
	}

	var incoming []incomingFile
	for _, field := range mediaFieldNames {
		for _, fh := range r.MultipartForm.File[field] {
			incoming = append(incoming, incomingFile{
				fh:           fh,
				isCoverField: field == "coverImage",
			})
		}
	}
	if len(incoming) == 0 {
		response.Error(w, http.StatusBadRequest, "At least one image or video file is required", "INVALID_FILE")
		return
	}
	if len(incoming) > maxMediaFiles {
		response.Error(w, http.StatusBadRequest, fmt.Sprintf("At most %d media files per request", maxMediaFiles), "VALIDATION_ERROR")
		return
	}

	// Validate every file's sniffed type and per-kind size limit before saving anything.
	imageCount, videoCount := 0, 0
	for i := range incoming {
		kind, err := detectMediaKind(incoming[i].fh)
		if err != nil {
			response.Error(w, http.StatusBadRequest, err.Error(), "INVALID_FILE")
			return
		}
		if incoming[i].isCoverField && kind != storage.Image {
			response.Error(w, http.StatusBadRequest, "coverImage must be an image", "INVALID_FILE")
			return
		}
		incoming[i].kind = kind
		if kind == storage.Image {
			imageCount++
		} else {
			videoCount++
		}
	}
	if imageCount > maxImages {
		response.Error(w, http.StatusBadRequest, fmt.Sprintf("At most %d images per request", maxImages), "VALIDATION_ERROR")
		return
	}
	if videoCount > maxVideosPerRequest {
		response.Error(w, http.StatusBadRequest, fmt.Sprintf("At most %d videos per request", maxVideosPerRequest), "VALIDATION_ERROR")
		return
	}

	// Determine at most one cover image for this batch.
	coverIdx := -1
	for i, item := range incoming {
		if item.isCoverField && item.kind == storage.Image {
			coverIdx = i
			break
		}
	}
	if coverIdx == -1 && r.FormValue("isCover") == "true" {
		for i, item := range incoming {
			if item.kind == storage.Image {
				coverIdx = i
				break
			}
		}
	}

	// The key is namespaced by vendor, so look up which one owns this facility.
	var vendorID *string
	if err := h.repo.Pool().QueryRow(r.Context(),
		`SELECT vendor_id FROM facilities WHERE id = $1`, facilityID).Scan(&vendorID); err != nil {
		httpx.Fail(w, err)
		return
	}
	var vid string
	if vendorID != nil {
		vid = *vendorID
	}

	type stagedItem struct {
		kind    storage.Kind
		table   string
		url     string
		status  string
		isCover bool
		queued  pendingUpload
		id      string
		order   int
	}

	staged := make([]stagedItem, 0, len(incoming))
	cleanupStaged := func() {
		for _, s := range staged {
			if s.queued.path != "" {
				_ = storage.Unspool(s.queued.path)
			} else if s.url != "" {
				_ = h.media.Delete(context.WithoutCancel(r.Context()), s.url)
			}
		}
	}

	for i, item := range incoming {
		table := "facility_images"
		if item.kind == storage.Video {
			table = "facility_videos"
		}
		st := stagedItem{
			kind:    item.kind,
			table:   table,
			isCover: item.kind == storage.Image && i == coverIdx,
		}
		if h.OnMediaUpload == nil {
			url, err := h.saveUpload(r.Context(), item.fh, item.kind, facilityID, vid)
			if err != nil {
				cleanupStaged()
				response.Error(w, http.StatusBadRequest, err.Error(), "INVALID_FILE")
				return
			}
			st.url = url
			st.status = "READY"
		} else {
			path, ct, ext, size, err := h.spoolUpload(item.fh, item.kind)
			if err != nil {
				cleanupStaged()
				response.Error(w, http.StatusBadRequest, err.Error(), "INVALID_FILE")
				return
			}
			st.status = "PENDING"
			st.queued = pendingUpload{
				path: path, contentType: ct, ext: ext, size: size,
				facilityID: facilityID, vendorID: vid, kind: item.kind,
			}
		}
		staged = append(staged, st)
	}

	tx, err := h.repo.Pool().Begin(r.Context())
	if err != nil {
		cleanupStaged()
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())

	nextImageOrder := 0
	if imageCount > 0 {
		if err := tx.QueryRow(r.Context(),
			`SELECT COALESCE(MAX(sort_order), -1) + 1 FROM facility_images WHERE facility_id = $1`,
			facilityID).Scan(&nextImageOrder); err != nil {
			cleanupStaged()
			httpx.Fail(w, err)
			return
		}
	}
	nextVideoOrder := 0
	if videoCount > 0 {
		if err := tx.QueryRow(r.Context(),
			`SELECT COALESCE(MAX(sort_order), -1) + 1 FROM facility_videos WHERE facility_id = $1`,
			facilityID).Scan(&nextVideoOrder); err != nil {
			cleanupStaged()
			httpx.Fail(w, err)
			return
		}
	}

	if coverIdx != -1 {
		if _, err := tx.Exec(r.Context(),
			`UPDATE facility_images SET is_cover = FALSE WHERE facility_id = $1`,
			facilityID); err != nil {
			cleanupStaged()
			httpx.Fail(w, err)
			return
		}
	}

	for i := range staged {
		s := &staged[i]
		if s.kind == storage.Image {
			s.order = nextImageOrder
			nextImageOrder++
			if err := tx.QueryRow(r.Context(),
				`INSERT INTO facility_images (facility_id, url, is_cover, sort_order, status)
				 VALUES ($1,$2,$3,$4,$5) RETURNING id`,
				facilityID, s.url, s.isCover, s.order, s.status).Scan(&s.id); err != nil {
				cleanupStaged()
				httpx.Fail(w, err)
				return
			}
		} else {
			s.order = nextVideoOrder
			nextVideoOrder++
			if err := tx.QueryRow(r.Context(),
				`INSERT INTO facility_videos (facility_id, url, sort_order, status)
				 VALUES ($1,$2,$3,$4) RETURNING id`,
				facilityID, s.url, s.order, s.status).Scan(&s.id); err != nil {
				cleanupStaged()
				httpx.Fail(w, err)
				return
			}
		}
	}

	if err := tx.Commit(r.Context()); err != nil {
		cleanupStaged()
		httpx.Fail(w, err)
		return
	}

	// Queue spooled uploads after commit; fall back to inline upload if broker refuses.
	failedCount := 0
	for i := range staged {
		s := &staged[i]
		if s.status == "PENDING" && !h.queueUpload(r.Context(), s.id, s.table, s.queued) {
			s.url, s.status = h.finishInline(r.Context(), s.id, s.table, s.queued)
			if s.status == "FAILED" {
				failedCount++
			}
		}
	}
	if failedCount == len(staged) {
		response.Error(w, http.StatusBadGateway, "Media upload failed", "MEDIA_UPLOAD_FAILED")
		return
	}

	media := make([]mediaItemResp, 0, len(staged))
	images := []mediaItemResp{}
	videos := []mediaItemResp{}
	for _, s := range staged {
		item := mediaItemResp{
			ID:         s.id,
			FacilityID: facilityID,
			URL:        s.url,
			SortOrder:  s.order,
			Status:     s.status,
		}
		if s.kind == storage.Image {
			isCover := s.isCover
			item.Type = "IMAGE"
			item.IsCover = &isCover
			images = append(images, item)
		} else {
			item.Type = "VIDEO"
			videos = append(videos, item)
		}
		media = append(media, item)
	}

	response.OK(w, "Media uploaded successfully", map[string]any{
		"facilityId": facilityID,
		"media":      media,
		"images":     images,
		"videos":     videos,
	})
}

// queueUpload hands a spooled file to the worker. Returns false when the broker
// would not take it, so the caller uploads inline instead: the event is the
// only record that the file still needs uploading, and a dropped one would
// leave the row PENDING forever with nobody to finish it.
func (h *Handler) queueUpload(ctx context.Context, mediaID, table string, q pendingUpload) bool {
	if q.path == "" || h.OnMediaUpload == nil {
		return false
	}
	if err := h.OnMediaUpload(ctx, events.MediaUpload{
		MediaID: mediaID, Table: table, FacilityID: q.facilityID, VendorID: q.vendorID,
		SpoolPath: q.path, ContentType: q.contentType, Ext: q.ext,
		Size: q.size, Kind: int(q.kind),
	}); err != nil {
		logger.Warn("media upload could not be queued, uploading inline",
			logger.Component, "storage", "mediaId", mediaID, logger.Err(err))
		return false
	}
	return true
}

// finishInline uploads a spooled file on this request and records the result,
// for when the broker would not accept the job. Returns the URL and status the
// response should report.
func (h *Handler) finishInline(ctx context.Context, id, table string, q pendingUpload) (string, string) {
	url, err := h.uploadSpooled(ctx, q)
	if err != nil {
		logger.Error("inline media upload failed", logger.Component, "storage",
			"mediaId", id, logger.Err(err))
		_, _ = h.repo.Pool().Exec(ctx,
			`UPDATE `+table+` SET status = 'FAILED', error_message = 'media upload failed' WHERE id = $1 AND status <> 'READY'`,
			id)
		_ = storage.Unspool(q.path)
		return "", "FAILED"
	}
	if _, err := h.repo.Pool().Exec(ctx,
		`UPDATE `+table+` SET url = $2, status = 'READY' WHERE id = $1`, id, url); err != nil {
		logger.Error("media row update failed", "mediaId", id, logger.Err(err))
	}
	return url, "READY"
}

// uploadSpooled does the work the worker would have done, on this request.
func (h *Handler) uploadSpooled(ctx context.Context, q pendingUpload) (string, error) {
	f, err := os.Open(q.path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	res, err := h.media.Put(ctx, storage.Upload{
		Kind: q.kind, Body: f, Size: q.size, ContentType: q.contentType, Ext: q.ext,
		FacilityID: q.facilityID, VendorID: q.vendorID,
	})
	if err != nil {
		return "", err
	}
	_ = storage.Unspool(q.path)
	return res.URL, nil
}

// deleteMedia removes an image or video row from facility_images / facility_videos
// and the stored object behind it. hardDeleteChild deletes only the row, which
// for media leaves the file orphaned in the bucket forever - nothing else ever
// references it, so nothing else can clean it up.
//
// The row is deleted first and the object after: a failed object delete leaves
// a file nobody can reach, while the reverse order would leave a row pointing
// at a file that no longer exists, which is the one users actually see.
func (h *Handler) deleteMedia(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}
	childID, ok := child(w, r)
	if !ok {
		return
	}
	var url string
	var err error
	for _, table := range []string{"facility_images", "facility_videos"} {
		err = h.repo.Pool().QueryRow(r.Context(),
			`DELETE FROM `+table+` WHERE id = $1 AND facility_id = $2 RETURNING url`,
			childID, facilityID).Scan(&url)
		if !errors.Is(err, pgx.ErrNoRows) {
			break
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		response.Error(w, http.StatusNotFound, "Not found", "NOT_FOUND")
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if url != "" {
		if err := h.media.Delete(r.Context(), url); err != nil {
			// The row is already gone, so the media is unreachable either way.
			// Report success and log, rather than telling the caller a delete they
			// can no longer retry has failed.
			logger.Warn("stored object could not be removed",
				logger.Component, "storage", "url", url, logger.Err(err))
		}
	}
	response.OK(w, "Deleted successfully", nil)
}

func (h *Handler) setCover(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}
	imageID, ok := child(w, r)
	if !ok {
		return
	}
	tx, err := h.repo.Pool().Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())

	if _, err := tx.Exec(r.Context(),
		`UPDATE facility_images SET is_cover = FALSE WHERE facility_id = $1`,
		facilityID); err != nil {
		httpx.Fail(w, err)
		return
	}
	tag, err := tx.Exec(r.Context(),
		`UPDATE facility_images SET is_cover = TRUE WHERE id = $1 AND facility_id = $2`,
		imageID, facilityID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		response.Error(w, http.StatusNotFound, "Image not found", "NOT_FOUND")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Cover image updated successfully", nil)
}

type reorderReq struct {
	// Ids in their new display order.
	Order []string `json:"order"`
	IDs   []string `json:"ids"`
}

// reorderMedia updates sort_order across facility_images and facility_videos
// from a single ordered list of mixed media UUIDs (index preserves both global
// and per-table relative ordering).
func (h *Handler) reorderMedia(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}
	var req reorderReq
	if !httpx.Decode(w, r, &req) {
		return
	}
	order := req.Order
	if len(order) == 0 {
		order = req.IDs
	}
	if len(order) == 0 {
		response.Error(w, http.StatusBadRequest,
			"order must list the ids in their new order", "VALIDATION_ERROR")
		return
	}
	seenOrder := make(map[string]bool, len(order))
	for _, id := range order {
		if !httpx.ValidUUID(id) {
			response.Error(w, http.StatusBadRequest, "Invalid id in order", "VALIDATION_ERROR")
			return
		}
		low := strings.ToLower(id)
		if seenOrder[low] {
			response.Error(w, http.StatusBadRequest, "Duplicate id in order", "VALIDATION_ERROR")
			return
		}
		seenOrder[low] = true
	}

	tx, err := h.repo.Pool().Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())

	// Scoped to the facility; each id must exist in either facility_images or facility_videos.
	for i, id := range order {
		tag, err := tx.Exec(r.Context(),
			`UPDATE facility_images SET sort_order = $3 WHERE id = $1 AND facility_id = $2`,
			id, facilityID, i)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		if tag.RowsAffected() == 0 {
			tag, err = tx.Exec(r.Context(),
				`UPDATE facility_videos SET sort_order = $3 WHERE id = $1 AND facility_id = $2`,
				id, facilityID, i)
			if err != nil {
				httpx.Fail(w, err)
				return
			}
		}
		if tag.RowsAffected() == 0 {
			response.Error(w, http.StatusBadRequest, "One or more media ids do not belong to this facility", "VALIDATION_ERROR")
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	response.OK(w, "Order updated successfully", nil)
}

// pendingUpload describes a file parked in the spool for the worker. An empty
// path means the upload already happened inline.
type pendingUpload struct {
	path, contentType, ext string
	size                   int64
	facilityID, vendorID   string
	kind                   storage.Kind
}

type blockFacilityReq struct {
	Action string `json:"action"`
}

func (h *Handler) block(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}

	var req blockFacilityReq
	if r.Body != nil {
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			response.Error(w, http.StatusBadRequest, "Invalid JSON body", "VALIDATION_ERROR")
			return
		}
	}

	actorID, _ := middleware.UserID(r.Context())
	action := strings.ToUpper(strings.TrimSpace(req.Action))
	switch action {
	case "BLOCK":
		h.setStatusForID(w, r, facilityID, "BLOCKED", "= 'APPROVED'", actorID)
		return
	case "UNBLOCK":
		if !isAdminOrSuper(r.Context()) {
			response.Error(w, http.StatusForbidden,
				"Only an admin can unblock a listing", "UNBLOCK_ADMIN_ONLY")
			return
		}
		h.setStatusForID(w, r, facilityID, "APPROVED", "= 'BLOCKED'", actorID)
		return
	case "":
		if !isAdminOrSuper(r.Context()) {
			h.setStatusForID(w, r, facilityID, "BLOCKED", "= 'APPROVED'", actorID)
			return
		}
		var status string
		err := h.repo.Pool().QueryRow(r.Context(),
			`UPDATE facilities
			    SET status = CASE
			            WHEN status = 'BLOCKED' THEN 'APPROVED'
			            WHEN status = 'APPROVED' THEN 'BLOCKED'
			            ELSE status
			        END,
			        updated_at = CURRENT_TIMESTAMP
			  WHERE id = $1 AND is_deleted = FALSE AND status IN ('APPROVED', 'BLOCKED')
			  RETURNING status`, facilityID).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			response.Error(w, http.StatusConflict, "Only approved or blocked facilities can be toggled", "INVALID_STATE")
			return
		}
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		audit.Record(context.WithoutCancel(r.Context()), h.repo.Pool(), audit.Decision{
			Actor: actorID, Action: "TOGGLE_FACILITY_BLOCK", Entity: audit.EntityFacility, EntityID: facilityID, Status: status,
		})
		response.OK(w, "Facility "+status, map[string]any{"id": facilityID, "status": status})
	default:
		response.Error(w, http.StatusBadRequest, "action must be BLOCK or UNBLOCK", "VALIDATION_ERROR")
	}
}

// unblock is admin-only.
func (h *Handler) unblock(w http.ResponseWriter, r *http.Request) {
	if !isAdminOrSuper(r.Context()) {
		response.Error(w, http.StatusForbidden,
			"Only an admin can unblock a listing", "UNBLOCK_ADMIN_ONLY")
		return
	}
	actorID, _ := middleware.UserID(r.Context())
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}
	h.setStatusForID(w, r, facilityID, "APPROVED", "= 'BLOCKED'", actorID)
}

func (h *Handler) setStatusForID(w http.ResponseWriter, r *http.Request, facilityID, status, from string, actorID int64) {
	tag, err := h.repo.Pool().Exec(r.Context(),
		`UPDATE facilities SET status = $2, updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND is_deleted = FALSE AND COALESCE(status, 'APPROVED') `+from,
		facilityID, status)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		response.Error(w, http.StatusConflict,
			"Facility is not in a state that allows this", "INVALID_STATE")
		return
	}
	audit.Record(context.WithoutCancel(r.Context()), h.repo.Pool(), audit.Decision{
		Actor: actorID, Action: "FACILITY_STATUS_" + status, Entity: audit.EntityFacility, EntityID: facilityID, Status: status,
	})
	response.OK(w, "Facility "+status, map[string]any{"id": facilityID, "status": status})
}
