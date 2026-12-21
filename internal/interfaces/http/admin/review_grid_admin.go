package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/rbac"
	domainReview "github.com/akarso/shopanda/internal/domain/review"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/auth"
	"github.com/google/uuid"
)

// maxReviewFilterRunes caps the product and author filters.
const maxReviewFilterRunes = 100

// maxReviewBatchBodyBytes fits domainReview.MaxModerationBatch ids with room.
const maxReviewBatchBodyBytes = 64 << 10

// WithGrid adds the review grid (product, author, rating and sort filters,
// a total, product and author on each row) and batch moderation (PR-1918c).
func (h *ReviewAdminHandler) WithGrid(grid domainReview.GridReader, batch *admin.ReviewModeration) *ReviewAdminHandler {
	if grid == nil || batch == nil {
		panic("http: review grid and batch must not be nil")
	}
	h.grid = grid
	h.batch = batch
	return h
}

// reviewGridResponse is one admin grid row. author_email is set only for
// roles that may read customers.
type reviewGridResponse struct {
	ID          string `json:"id"`
	ProductID   string `json:"product_id"`
	ProductName string `json:"product_name"`
	CustomerID  string `json:"customer_id"`
	AuthorName  string `json:"author_name"`
	AuthorEmail string `json:"author_email,omitempty"`
	Rating      int    `json:"rating"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	Status      string `json:"status"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

func toReviewGridResponse(row *domainReview.GridRow, withEmail bool) reviewGridResponse {
	out := reviewGridResponse{
		ID:          row.ID,
		ProductID:   row.ProductID,
		ProductName: row.ProductName,
		CustomerID:  row.CustomerID,
		AuthorName:  row.AuthorName,
		Rating:      row.Rating,
		Title:       row.Title,
		Body:        row.Body,
		Status:      string(row.Status()),
		CreatedAt:   row.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:   row.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if withEmail {
		out.AuthorEmail = row.AuthorEmail
	}
	return out
}

func (h *ReviewAdminHandler) logList(r *http.Request, details map[string]interface{}, err error) {
	entry := admin.AuditEntry{AdminID: adminIDFromRequest(r), Action: admin.AuditReviewList, ResourceType: "review", Result: "success", Details: details}
	if err != nil {
		entry.Result = "error"
		entry.Error = err.Error()
	}
	h.auditor.LogAction(r.Context(), entry)
}

// listGrid serves List with the grid reader. The author filter matches
// the email too, and rows carry it, only when the role has customers.read.
func (h *ReviewAdminHandler) listGrid(w http.ResponseWriter, r *http.Request, status domainReview.Status, offset, limit int) {
	q := r.URL.Query()
	withEmail := rbac.HasPermission(auth.IdentityFrom(r.Context()).Role, rbac.CustomersRead)
	filter := domainReview.GridFilter{Status: status, AuthorEmail: withEmail, Offset: offset, Limit: limit}
	details := map[string]interface{}{"offset": offset, "limit": limit, "status": string(status)}
	refuse := func(msg string) {
		verr := apperror.Validation(msg)
		h.logList(r, details, verr)
		httpshared.JSONError(w, verr)
	}
	if v := strings.TrimSpace(q.Get("product_id")); v != "" {
		parsed, err := uuid.Parse(v)
		if err != nil {
			refuse("product_id must be a UUID")
			return
		}
		filter.ProductID = parsed.String()
		details["product_id"] = filter.ProductID
	}
	for _, f := range []struct {
		key  string
		dest *string
	}{{"product", &filter.Product}, {"author", &filter.Author}} {
		v := strings.TrimSpace(q.Get(f.key))
		if utf8.RuneCountInString(v) > maxReviewFilterRunes {
			refuse(fmt.Sprintf("%s must be at most %d characters", f.key, maxReviewFilterRunes))
			return
		}
		*f.dest = v
		if v != "" {
			details[f.key] = v
		}
	}
	if v := strings.TrimSpace(q.Get("rating")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 5 {
			refuse("rating must be 1 to 5")
			return
		}
		filter.Rating = n
		details["rating"] = n
	}
	sortBy, desc, err := domainReview.ParseGridSort(strings.TrimSpace(q.Get("sort")))
	if err != nil {
		refuse(err.Error())
		return
	}
	filter.Sort, filter.Desc = sortBy, desc
	details["sort"] = strings.TrimSpace(q.Get("sort"))

	rows, err := h.grid.ListReviewGrid(r.Context(), filter)
	if err == nil {
		var total int
		total, err = h.grid.CountReviewGrid(r.Context(), filter)
		if err == nil {
			out := make([]reviewGridResponse, 0, len(rows))
			for i := range rows {
				out = append(out, toReviewGridResponse(&rows[i], withEmail))
			}
			details["count"] = len(out)
			h.logList(r, details, nil)
			httpshared.JSON(w, http.StatusOK, map[string]interface{}{
				"reviews": out,
				"offset":  offset,
				"limit":   limit,
				"total":   total,
			})
			return
		}
	}
	h.logList(r, details, err)
	httpshared.JSONError(w, apperror.Internal("review list failed"))
}

type reviewBatchRequest struct {
	ReviewIDs []string `json:"review_ids"`
	Action    string   `json:"action"`
}

// Batch handles POST /api/v1/admin/reviews/batch (PR-1918c): approve or
// reject many pending reviews, all or nothing. Unknown or already
// moderated reviews are refused (422, error.details.rows). One audit
// entry.
func (h *ReviewAdminHandler) Batch() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		details := map[string]interface{}{}
		audit := func(err error) {
			entry := admin.AuditEntry{AdminID: adminIDFromRequest(r), Action: admin.AuditReviewBatchModerate, ResourceType: "review", Result: "success", Details: details}
			if err != nil {
				entry.Result = "error"
				entry.Error = err.Error()
			}
			h.auditor.LogAction(r.Context(), entry)
		}
		if h.batch == nil {
			err := apperror.Internal("review admin: batch moderation is not configured")
			audit(err)
			httpshared.JSONError(w, err)
			return
		}
		var req reviewBatchRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReviewBatchBodyBytes))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			verr := apperror.Validation("invalid request body")
			audit(verr)
			httpshared.JSONError(w, verr)
			return
		}
		details["action"] = req.Action
		details["count"] = len(req.ReviewIDs)

		ids, err := h.batch.Apply(r.Context(), req.ReviewIDs, domainReview.Moderation(req.Action))
		if err != nil {
			var refused *domainReview.ModerationRefusedError
			if errors.As(err, &refused) {
				list := make([]interface{}, 0, len(refused.Rows))
				bad := make([]string, 0, len(refused.Rows))
				for _, row := range refused.Rows {
					list = append(list, map[string]interface{}{"review_id": row.ReviewID, "message": row.Message})
					bad = append(bad, row.ReviewID)
				}
				details["refused_review_ids"] = bad
				audit(refused)
				httpshared.JSONError(w, apperror.Validation(refused.Error()).WithDetails(map[string]interface{}{"rows": list}))
				return
			}
			audit(err)
			httpshared.JSONError(w, err)
			return
		}
		details["review_ids"] = ids
		audit(nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"moderated":  len(ids),
			"review_ids": ids,
		})
	}
}
