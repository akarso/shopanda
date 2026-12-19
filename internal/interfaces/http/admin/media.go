package admin

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"unicode/utf8"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	"github.com/akarso/shopanda/internal/application/admin"
	mediaApp "github.com/akarso/shopanda/internal/application/media"
	domainMedia "github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/logger"
)

const maxUploadSize = config.DefaultHTTPMediaMaxBodyBytes // default; overridable via SetMaxUploadBytes

const maxMediaSearchRunes = 100

// MediaHandler handles media endpoints.
type MediaHandler struct {
	svc            *mediaApp.Service
	auditor        *admin.Auditor
	maxUploadBytes int64
	counter        domainMedia.AssetCounter // PR-1918f3; nil = no total
}

// NewMediaHandler creates a MediaHandler with a default auditor.
func NewMediaHandler(svc *mediaApp.Service) *MediaHandler {
	return NewMediaHandlerWithAuditor(svc, admin.NewAuditor(logger.New("info")))
}

// NewMediaHandlerWithAuditor creates a MediaHandler with a custom auditor.
func NewMediaHandlerWithAuditor(svc *mediaApp.Service, auditor *admin.Auditor) *MediaHandler {
	if auditor == nil {
		panic("MediaHandler: auditor must not be nil")
	}
	return &MediaHandler{svc: svc, auditor: auditor, maxUploadBytes: maxUploadSize}
}

// SetMaxUploadBytes overrides the multipart upload cap (bytes). Non-positive keeps the default.
func (h *MediaHandler) SetMaxUploadBytes(n int64) {
	if n > 0 {
		h.maxUploadBytes = n
	}
}

func (h *MediaHandler) audit(r *http.Request, action admin.AuditAction, resourceID string, details map[string]interface{}, err error) {
	merged := mergeAuditDetails(details, fullAdminScopeDetailsFromRequest(r))
	result := "success"
	errMsg := ""
	if err != nil {
		result = "error"
		errMsg = err.Error()
	}
	h.auditor.LogAction(r.Context(), admin.AuditEntry{
		AdminID:      adminIDFromRequest(r),
		Action:       action,
		ResourceType: "media",
		ResourceID:   resourceID,
		Details:      merged,
		Result:       result,
		Error:        errMsg,
	})
}

type assetResponse struct {
	ID         string            `json:"id"`
	Path       string            `json:"path"`
	Filename   string            `json:"filename"`
	MimeType   string            `json:"mime_type"`
	Size       int64             `json:"size"`
	URL        string            `json:"url"`
	Thumbnails map[string]string `json:"thumbnails,omitempty"`
	CreatedAt  string            `json:"created_at"`
}

func toAssetResponse(view mediaApp.AssetView) assetResponse {
	return assetResponse{
		ID:         view.Asset.ID,
		Path:       view.Asset.Path,
		Filename:   view.Asset.Filename,
		MimeType:   view.Asset.MimeType,
		Size:       view.Asset.Size,
		URL:        view.URL,
		Thumbnails: view.Thumbnails,
		CreatedAt:  view.Asset.CreatedAt.Format("2006-01-02T15:04:05Z"),
	}
}

// List returns a handler for GET /api/v1/admin/media: q = part of the
// filename, type = image, pdf or zip, sort = created_at, filename or size
// (- for descending; default newest first). With WithGrid the answer
// carries total, offset and limit (PR-1918f3).
func (h *MediaHandler) List() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		offset, limit, err := httpshared.ParseAdminPagination(r)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}

		search := strings.TrimSpace(r.URL.Query().Get("q"))
		if utf8.RuneCountInString(search) > maxMediaSearchRunes {
			httpshared.JSONError(w, apperror.Validation(fmt.Sprintf("q must be at most %d characters", maxMediaSearchRunes)))
			return
		}

		f := domainMedia.ListFilter{Search: search, Offset: offset, Limit: limit}
		if v := strings.TrimSpace(r.URL.Query().Get("type")); v != "" {
			if !domainMedia.ValidTypeGroup(domainMedia.TypeGroup(v)) {
				httpshared.JSONError(w, apperror.Validation("type must be image, pdf or zip"))
				return
			}
			f.Type = domainMedia.TypeGroup(v)
		}
		if v := strings.TrimSpace(r.URL.Query().Get("sort")); v != "" {
			sortBy, desc, err := domainMedia.ParseGridSort(v)
			if err != nil {
				httpshared.JSONError(w, apperror.Validation(err.Error()))
				return
			}
			f.Sort, f.Desc = sortBy, desc
		}

		assets, err := h.svc.List(r.Context(), f)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}

		out := make([]assetResponse, 0, len(assets))
		for i := range assets {
			out = append(out, toAssetResponse(assets[i]))
		}
		body := map[string]interface{}{"assets": out}
		if h.counter != nil {
			total, err := h.counter.Count(r.Context(), f)
			if err != nil {
				httpshared.JSONError(w, apperror.Internal("media list failed"))
				return
			}
			body["total"], body["offset"], body["limit"] = total, offset, limit
		}

		httpshared.JSON(w, http.StatusOK, body)
	}
}

// Upload returns a handler for POST /api/v1/admin/media/upload.
func (h *MediaHandler) Upload() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		limit := h.maxUploadBytes
		if limit <= 0 {
			limit = maxUploadSize
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)

		file, header, err := r.FormFile("file")
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				msg := fmt.Sprintf("file exceeds maximum upload size of %d bytes", limit)
				verr := apperror.Validation(msg)
				h.audit(r, admin.AuditMediaUpload, "", nil, verr)
				httpshared.JSONError(w, verr)
				return
			}
			verr := apperror.Validation("file is required")
			h.audit(r, admin.AuditMediaUpload, "", nil, verr)
			httpshared.JSONError(w, verr)
			return
		}
		defer file.Close()

		filename := filepath.Base(header.Filename)
		if filename == "." || filename == "/" {
			verr := apperror.Validation("invalid filename")
			h.audit(r, admin.AuditMediaUpload, "", nil, verr)
			httpshared.JSONError(w, verr)
			return
		}

		privateDownload := false
		switch strings.ToLower(strings.TrimSpace(r.FormValue("private_download"))) {
		case "1", "true", "yes", "on":
			privateDownload = true
		}

		result, err := h.svc.Upload(r.Context(), mediaApp.UploadInput{
			Filename:        filename,
			File:            file,
			PrivateDownload: privateDownload,
		})
		if err != nil {
			h.audit(r, admin.AuditMediaUpload, "", map[string]interface{}{"filename": filename}, err)
			httpshared.JSONError(w, err)
			return
		}

		details := map[string]interface{}{"filename": filename}
		if result.Sanitized {
			// An SVG is stored rebuilt (PR-1962b): say so, and how much went.
			details["sanitized"] = true
			details["removed"] = result.SVGRemoved
		}
		h.audit(r, admin.AuditMediaUpload, result.Asset.ID, details, nil)

		httpshared.JSON(w, http.StatusCreated, toAssetResponse(mediaApp.AssetView{
			Asset:      result.Asset,
			URL:        result.URL,
			Thumbnails: result.Thumbnails,
		}))
	}
}

// Delete returns a handler for DELETE /api/v1/admin/media/{assetId}.
func (h *MediaHandler) Delete() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		assetID := r.PathValue("assetId")
		if assetID == "" {
			verr := apperror.Validation("asset id is required")
			h.audit(r, admin.AuditMediaDelete, "", nil, verr)
			httpshared.JSONError(w, verr)
			return
		}
		if err := h.svc.Delete(r.Context(), assetID); err != nil {
			h.audit(r, admin.AuditMediaDelete, assetID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		h.audit(r, admin.AuditMediaDelete, assetID, nil, nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{"deleted": true, "asset_id": assetID})
	}
}
