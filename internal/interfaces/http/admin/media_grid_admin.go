package admin

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/akarso/shopanda/internal/application/admin"
	domainMedia "github.com/akarso/shopanda/internal/domain/media"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// WithGrid adds a total to List for the media library grid (PR-1918f3).
func (h *MediaHandler) WithGrid(counter domainMedia.AssetCounter) *MediaHandler {
	if counter == nil {
		panic("MediaHandler: counter must not be nil")
	}
	h.counter = counter
	return h
}

type mediaBatchRequest struct {
	AssetIDs []string `json:"asset_ids"`
	Action   string   `json:"action"`
}

func mediaRows(rows []domainMedia.BatchRowError) ([]interface{}, []string) {
	list := make([]interface{}, 0, len(rows))
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		list = append(list, map[string]interface{}{"asset_id": row.AssetID, "message": row.Message})
		ids = append(ids, row.AssetID)
	}
	return list, ids
}

// Batch handles POST /api/v1/admin/media/batch: {asset_ids, action} with
// action delete. Every file is checked first; when any is missing or in use
// nothing is deleted (422, error.details.rows). When a file fails while
// deleting, the others still go (409, error.details.rows and
// error.details.deleted_asset_ids). One audit entry.
func (h *MediaHandler) Batch() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		details := map[string]interface{}{}
		audit := func(err error) {
			h.audit(r, admin.AuditMediaBatch, "", details, err)
		}
		var req mediaBatchRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReviewBatchBodyBytes))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			verr := apperror.Validation("invalid request body")
			audit(verr)
			httpshared.JSONError(w, verr)
			return
		}
		details["action"] = req.Action
		details["count"] = len(req.AssetIDs)
		if req.Action != "delete" {
			verr := apperror.Validation("action must be delete")
			audit(verr)
			httpshared.JSONError(w, verr)
			return
		}

		deleted, err := h.svc.DeleteMany(r.Context(), req.AssetIDs)
		if err != nil {
			var refused *domainMedia.BatchRefusedError
			var incomplete *domainMedia.BatchIncompleteError
			switch {
			case errors.As(err, &refused):
				list, bad := mediaRows(refused.Rows)
				details["refused_asset_ids"] = bad
				audit(refused)
				httpshared.JSONError(w, apperror.Validation(refused.Error()).WithDetails(map[string]interface{}{"rows": list}))
			case errors.As(err, &incomplete):
				list, bad := mediaRows(incomplete.Rows)
				details["deleted_asset_ids"] = deleted
				details["failed_asset_ids"] = bad
				audit(incomplete)
				httpshared.JSONError(w, apperror.Conflict(incomplete.Error()).WithDetails(map[string]interface{}{"rows": list, "deleted_asset_ids": deleted}))
			default:
				audit(err)
				httpshared.JSONError(w, err)
			}
			return
		}
		details["deleted_asset_ids"] = deleted
		audit(nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"deleted":   len(deleted),
			"asset_ids": deleted,
		})
	}
}
