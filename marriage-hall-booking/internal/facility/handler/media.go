package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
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
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/validate"
)

// RegisterMedia mounts the image/video routes.
//
// These record URLs of files that are already hosted somewhere; there is no
// object store configured here, so the caller supplies the URL rather than
// uploading bytes. Swapping in a real uploader means changing these handlers
// only - the storage, ordering and cover-image rules stay as they are.
func (h *Handler) RegisterMedia(mux *http.ServeMux) {
	owner := func(fn http.HandlerFunc) http.Handler {
		return middleware.Chain(fn, middleware.RequireAuth(h.signer),
			middleware.RequireRole(domain.RoleHallOwner, domain.RoleAdmin, domain.RoleSuperAdmin))
	}
	mux.Handle("POST /api/v1/facilities/{id}/images", owner(h.addImage))
	mux.Handle("PUT /api/v1/facilities/{id}/images/reorder", owner(h.reorderImages))
	mux.Handle("PUT /api/v1/facilities/{id}/images/{childId}/cover", owner(h.setCover))
	mux.Handle("DELETE /api/v1/facilities/{id}/images/{childId}", owner(h.deleteImage))
	mux.Handle("POST /api/v1/facilities/{id}/videos", owner(h.addVideo))
	mux.Handle("PUT /api/v1/facilities/{id}/videos/reorder", owner(h.reorderVideos))
	mux.Handle("DELETE /api/v1/facilities/{id}/videos/{childId}", owner(h.deleteVideo))
	mux.Handle("POST /api/v1/facilities/{id}/block", owner(h.block))
	mux.Handle("POST /api/v1/facilities/{id}/unblock", owner(h.unblock))
}

type imageReq struct {
	URL       string `json:"url"`
	IsCover   bool   `json:"isCover"`
	SortOrder int    `json:"sortOrder"`
}

func (h *Handler) addImage(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}
	// Java's POST /{id}/images is multipart with an "image" file part. The JSON
	// {url} form is kept because it shipped and clients send it, but a real file
	// upload is the path that stores bytes anywhere.
	var req imageReq
	var queued pendingUpload
	if isMultipart(r) {
		url, err := h.uploadPart(w, r, facilityID, storage.Image, "image", &queued)
		if err != nil {
			return // uploadPart has already written the response
		}
		req.URL = url
		req.IsCover = r.FormValue("isCover") == "true"
	} else {
		if !httpx.Decode(w, r, &req) {
			return
		}
		var e validate.Errors
		e.Required("url", req.URL)
		// Served to every visitor as a src/href: http(s) only, never javascript:.
		e.URL("url", &req.URL)
		if len(e) > 0 {
			response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
			return
		}
	}

	tx, err := h.repo.Pool().Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())

	// Exactly one cover per facility.
	if req.IsCover {
		if _, err := tx.Exec(r.Context(),
			`UPDATE facility_images SET is_cover = FALSE WHERE facility_id = $1`,
			facilityID); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	status := "READY"
	if queued.path != "" {
		status = "PENDING"
	}
	var id string
	if err := tx.QueryRow(r.Context(),
		`INSERT INTO facility_images (facility_id, url, is_cover, sort_order, status)
		 VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		facilityID, req.URL, req.IsCover, req.SortOrder, status).Scan(&id); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		_ = storage.Unspool(queued.path)
		httpx.Fail(w, err)
		return
	}
	// Queued after the commit, because the worker needs an id that exists. If
	// the broker will not take it, upload here instead: the event is the only
	// record that the file still needs uploading, so a dropped one would leave
	// this row PENDING forever with nobody to finish it.
	if status == "PENDING" && !h.queueUpload(r.Context(), id, "facility_images", queued) {
		req.URL, status = h.finishInline(r.Context(), id, "facility_images", queued)
		if status == "FAILED" {
			response.Error(w, http.StatusBadGateway, "Image upload failed", "MEDIA_UPLOAD_FAILED")
			return
		}
	}

	response.OK(w, "Image added successfully", map[string]any{
		"id": id, "facilityId": facilityID, "url": req.URL,
		"isCover": req.IsCover, "sortOrder": req.SortOrder, "status": status,
	})
}

func videoStatus(q pendingUpload) string {
	if q.path != "" {
		return "PENDING"
	}
	return "READY"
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

func (h *Handler) deleteImage(w http.ResponseWriter, r *http.Request) {
	h.deleteMedia(w, r, "facility_images")
}

// deleteMedia removes the row and the stored object behind it. hardDeleteChild
// deletes only the row, which for media leaves the file orphaned in the bucket
// forever - nothing else ever references it, so nothing else can clean it up.
//
// The row is deleted first and the object after: a failed object delete leaves
// a file nobody can reach, while the reverse order would leave a row pointing
// at a file that no longer exists, which is the one users actually see.
func (h *Handler) deleteMedia(w http.ResponseWriter, r *http.Request, table string) {
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}
	childID, ok := child(w, r)
	if !ok {
		return
	}
	var url string
	err := h.repo.Pool().QueryRow(r.Context(),
		`DELETE FROM `+table+` WHERE id = $1 AND facility_id = $2 RETURNING url`,
		childID, facilityID).Scan(&url)
	if errors.Is(err, pgx.ErrNoRows) {
		response.Error(w, http.StatusNotFound, "Not found", "NOT_FOUND")
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := h.media.Delete(r.Context(), url); err != nil {
		// The row is already gone, so the media is unreachable either way.
		// Report success and log, rather than telling the caller a delete they
		// can no longer retry has failed.
		logger.Warn("stored object could not be removed",
			logger.Component, "storage", "url", url, logger.Err(err))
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

func (h *Handler) reorderImages(w http.ResponseWriter, r *http.Request) {
	h.reorder(w, r, "facility_images")
}

func (h *Handler) reorderVideos(w http.ResponseWriter, r *http.Request) {
	h.reorder(w, r, "facility_videos")
}

func (h *Handler) reorder(w http.ResponseWriter, r *http.Request, table string) {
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

	// Scoped to the facility and fail if any referenced id doesn't belong to this facility.
	for i, id := range order {
		tag, err := tx.Exec(r.Context(),
			`UPDATE `+table+` SET sort_order = $3 WHERE id = $1 AND facility_id = $2`,
			id, facilityID, i)
		if err != nil {
			httpx.Fail(w, err)
			return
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

// uploadPart reads one named file part, stores it, and returns its URL. On any
// failure it writes the error response and returns a non-nil error, so callers
// just return.
// uploadPart reads one named file part. It either returns a URL (uploaded
// inline) or fills *queued with a spooled file for the worker to upload; on any
// failure it writes the error response and returns a non-nil error.
func (h *Handler) uploadPart(w http.ResponseWriter, r *http.Request, facilityID string,
	kind storage.Kind, field string, queued *pendingUpload) (string, error) {

	// Extend per-connection deadlines for large authenticated media uploads (up to 200MB videos)
	// matching nginx's 300s proxy_read_timeout without weakening global server Slowloris defaults.
	rc := http.NewResponseController(w)
	uploadDeadline := time.Now().Add(5 * time.Minute)
	_ = rc.SetReadDeadline(uploadDeadline)
	_ = rc.SetWriteDeadline(uploadDeadline)

	// Cap in-memory buffering at 16MB while MaxBytesReader guards total body size.
	r.Body = http.MaxBytesReader(w, r.Body, storage.Limit(kind)+1<<20)
	maxMem := int64(16 << 20)
	if storage.Limit(kind) < maxMem {
		maxMem = storage.Limit(kind)
	}
	if err := r.ParseMultipartForm(maxMem); err != nil {
		response.Error(w, http.StatusBadRequest, "File is too large or the form is malformed", "VALIDATION_ERROR")
		return "", err
	}
	files := r.MultipartForm.File[field]
	if len(files) == 0 {
		response.Error(w, http.StatusBadRequest, field+" file is required", "INVALID_FILE")
		return "", errNoFile
	}

	// The key is namespaced by vendor, so look up which one owns this facility.
	var vendorID *string
	if err := h.repo.Pool().QueryRow(r.Context(),
		`SELECT vendor_id FROM facilities WHERE id = $1`, facilityID).Scan(&vendorID); err != nil {
		httpx.Fail(w, err)
		return "", err
	}
	var vid string
	if vendorID != nil {
		vid = *vendorID
	}

	// With a publisher, park the file and let the worker do the network leg:
	// the S3 PUT is 1.7-6s of the request and the caller gains nothing by
	// waiting. Without one (Kafka disabled) upload inline, so the endpoint
	// behaves the same either way.
	if h.OnMediaUpload == nil {
		url, err := h.saveUpload(r.Context(), files[0], kind, facilityID, vid)
		if err != nil {
			response.Error(w, http.StatusBadRequest, err.Error(), "INVALID_FILE")
			return "", err
		}
		return url, nil
	}

	path, ct, ext, size, err := h.spoolUpload(files[0], kind)
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error(), "INVALID_FILE")
		return "", err
	}
	*queued = pendingUpload{
		path: path, contentType: ct, ext: ext, size: size,
		facilityID: facilityID, vendorID: vid, kind: kind,
	}
	return "", nil
}

// pendingUpload describes a file parked in the spool for the worker. An empty
// path means the upload already happened inline.
type pendingUpload struct {
	path, contentType, ext string
	size                   int64
	facilityID, vendorID   string
	kind                   storage.Kind
}

var errNoFile = errors.New("no file part")

type videoReq struct {
	URL             string  `json:"url"`
	ThumbnailURL    *string `json:"thumbnailUrl"`
	DurationSeconds *int    `json:"durationSeconds"`
	SortOrder       int     `json:"sortOrder"`
}

func (h *Handler) addVideo(w http.ResponseWriter, r *http.Request) {
	facilityID, ok := h.requireOwner(w, r)
	if !ok {
		return
	}
	// Java's POST /{id}/videos is multipart with a "video" file part, capped at
	// 200MB. The JSON {url} form is kept for the same reason as images.
	var req videoReq
	var queued pendingUpload
	if isMultipart(r) {
		url, err := h.uploadPart(w, r, facilityID, storage.Video, "video", &queued)
		if err != nil {
			return
		}
		req.URL = url
	} else {
		if !httpx.Decode(w, r, &req) {
			return
		}
		var e validate.Errors
		e.Required("url", req.URL)
		e.URL("url", &req.URL)
		e.URL("thumbnailUrl", req.ThumbnailURL)
		if len(e) > 0 {
			response.Error(w, http.StatusBadRequest, e.Message(), "VALIDATION_ERROR")
			return
		}
	}
	var id string
	if err := h.repo.Pool().QueryRow(r.Context(),
		`INSERT INTO facility_videos (facility_id, url, thumbnail_url, duration_seconds,
		    sort_order, status)
		 VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		facilityID, req.URL, req.ThumbnailURL, req.DurationSeconds, req.SortOrder,
		videoStatus(queued)).Scan(&id); err != nil {
		httpx.Fail(w, err)
		return
	}
	if videoStatus(queued) == "PENDING" && !h.queueUpload(r.Context(), id, "facility_videos", queued) {
		var status string
		req.URL, status = h.finishInline(r.Context(), id, "facility_videos", queued)
		if status == "FAILED" {
			response.Error(w, http.StatusBadGateway, "Video upload failed", "MEDIA_UPLOAD_FAILED")
			return
		}
	}
	response.OK(w, "Video added successfully", map[string]any{
		"id": id, "facilityId": facilityID, "url": req.URL,
	})
}

func (h *Handler) deleteVideo(w http.ResponseWriter, r *http.Request) {
	h.deleteMedia(w, r, "facility_videos")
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
