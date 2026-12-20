package admin

import (
	"encoding/json"
	"errors"
	"net/http"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	domainjobs "github.com/akarso/shopanda/internal/domain/jobs"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// Types handles GET /api/v1/admin/jobs/types: the job types in the queue,
// in order, for the grid's Type select (PR-1918g).
func (h *JobAdminHandler) Types() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		types, err := h.svc.ListTypes(r.Context())
		if err != nil {
			httpshared.JSONError(w, apperror.Wrap(apperror.CodeInternal, "list job types failed", err))
			return
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{"types": types})
	}
}

type jobBatchRequest struct {
	JobIDs []string `json:"job_ids"`
	Action string   `json:"action"`
}

// Batch handles POST /api/v1/admin/jobs/batch: {job_ids, action} with
// action retry, all or nothing; refused rows in error.details.rows. One
// audit entry (PR-1918g).
func (h *JobAdminHandler) Batch() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		details := map[string]interface{}{}
		audit := func(err error) {
			h.audit(r, adminapp.AuditJobBatch, "", details, err)
		}
		var req jobBatchRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReviewBatchBodyBytes))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			verr := apperror.Validation("invalid request body")
			audit(verr)
			httpshared.JSONError(w, verr)
			return
		}
		details["action"] = req.Action
		details["count"] = len(req.JobIDs)
		if req.Action != "retry" {
			verr := apperror.Validation("action must be retry")
			audit(verr)
			httpshared.JSONError(w, verr)
			return
		}

		ids, err := h.svc.RetryMany(r.Context(), req.JobIDs)
		if err != nil {
			var refused *domainjobs.BatchRefusedError
			if errors.As(err, &refused) {
				rows := make([]interface{}, 0, len(refused.Rows))
				bad := make([]string, 0, len(refused.Rows))
				for _, row := range refused.Rows {
					rows = append(rows, map[string]interface{}{"job_id": row.JobID, "message": row.Message})
					bad = append(bad, row.JobID)
				}
				details["refused_job_ids"] = bad
				audit(refused)
				httpshared.JSONError(w, apperror.Validation(refused.Error()).WithDetails(map[string]interface{}{"rows": rows}))
				return
			}
			audit(err)
			httpshared.JSONError(w, err)
			return
		}
		details["job_ids"] = ids
		audit(nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"retried": len(ids),
			"job_ids": ids,
		})
	}
}
