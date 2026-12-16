package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	reviewsApp "github.com/akarso/shopanda/internal/application/reviews"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/identity"
	domainReview "github.com/akarso/shopanda/internal/domain/review"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/auth"
)

const (
	gridReviewA  = "33333333-3333-4333-8333-333333333333"
	gridReviewB  = "44444444-4444-4444-8444-444444444444"
	gridProductA = "55555555-5555-4555-8555-555555555555"
)

type nopReviewRepo struct{ domainReview.Repository }
type nopReviewProducts struct{ catalog.ProductRepository }

type fakeReviewGrid struct {
	rows   []domainReview.GridRow
	total  int
	filter *domainReview.GridFilter
	ids    []string
	action domainReview.Moderation
	refuse []domainReview.ModerationRowError
}

func (f *fakeReviewGrid) ListReviewGrid(_ context.Context, filter domainReview.GridFilter) ([]domainReview.GridRow, error) {
	f.filter = &filter
	return f.rows, nil
}

func (f *fakeReviewGrid) CountReviewGrid(_ context.Context, _ domainReview.GridFilter) (int, error) {
	return f.total, nil
}

func (f *fakeReviewGrid) ModerateReviews(_ context.Context, ids []string, action domainReview.Moderation) error {
	if len(f.refuse) > 0 {
		return &domainReview.ModerationRefusedError{Rows: f.refuse}
	}
	f.ids, f.action = ids, action
	return nil
}

func newReviewGridMux(grid *fakeReviewGrid) (*http.ServeMux, *recordingAuditLogRepo) {
	auditor, audits := newRecordingAuditor()
	svc := reviewsApp.NewService(nopReviewRepo{}, nopReviewProducts{})
	h := admin.NewReviewAdminHandler(svc, auditor).WithGrid(grid, adminapp.NewReviewModeration(grid))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/reviews", h.List())
	mux.HandleFunc("POST /api/v1/admin/reviews/batch", h.Batch())
	return mux, audits
}

func asRole(r *http.Request, role identity.Role) *http.Request {
	return r.WithContext(auth.WithIdentity(r.Context(), identity.Identity{UserID: "staff-1", Role: role}))
}

// PR-1918c: the grid list takes product, author, rating and sort, carries
// a total, product and author; the author email only for customers.read.
func TestReviewAdminHandler_GridList(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	row := domainReview.GridRow{ProductName: "Mug", AuthorName: "Ada Lovelace", AuthorEmail: "ada@example.com"}
	row.ID, row.ProductID, row.CustomerID, row.Rating, row.Body, row.CreatedAt, row.UpdatedAt = gridReviewA, gridProductA, "c1", 4, "Nice", now, now
	if err := row.SetStatusFromDB("pending"); err != nil {
		t.Fatal(err)
	}
	grid := &fakeReviewGrid{total: 41, rows: []domainReview.GridRow{row}}
	mux, audits := newReviewGridMux(grid)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, asRole(httptest.NewRequest(http.MethodGet, "/api/v1/admin/reviews?offset=20&limit=50&status=pending&product=%20mug%20&author=ada&rating=4&sort=rating&product_id="+strings.ToUpper(gridProductA), nil), identity.RoleManager))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	want := domainReview.GridFilter{ProductID: gridProductA, Product: "mug", Author: "ada", AuthorEmail: true, Status: domainReview.StatusPending, Rating: 4, Sort: domainReview.SortRating, Offset: 20, Limit: 50}
	if grid.filter == nil || *grid.filter != want {
		t.Fatalf("filter = %+v, want %+v", grid.filter, want)
	}
	var body struct {
		Data struct {
			Reviews []map[string]interface{} `json:"reviews"`
			Total   int                      `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 41 || len(body.Data.Reviews) != 1 {
		t.Fatalf("body = %s", rec.Body.String())
	}
	got := body.Data.Reviews[0]
	if got["product_name"] != "Mug" || got["author_name"] != "Ada Lovelace" || got["author_email"] != "ada@example.com" ||
		got["status"] != "pending" || got["created_at"] != "2026-12-01T09:00:00Z" {
		t.Fatalf("row = %+v", got)
	}
	if len(audits.inserted) != 1 || audits.inserted[0].Action != string(adminapp.AuditReviewList) ||
		audits.inserted[0].Metadata["author"] != "ada" || audits.inserted[0].Metadata["rating"] != 4 || audits.inserted[0].Metadata["count"] != 1 {
		t.Fatalf("audit = %+v", audits.inserted)
	}

	// An editor moderates reviews but may not read customers: no email.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, asRole(httptest.NewRequest(http.MethodGet, "/api/v1/admin/reviews?author=ada", nil), identity.RoleEditor))
	if rec.Code != http.StatusOK || grid.filter.AuthorEmail || strings.Contains(rec.Body.String(), "ada@example.com") {
		t.Fatalf("editor: %d %+v %s", rec.Code, grid.filter, rec.Body.String())
	}
	if grid.filter.Sort != domainReview.SortCreatedAt || !grid.filter.Desc || grid.filter.Limit != 20 || grid.filter.Status != "" {
		t.Fatalf("defaults (newest first): %+v", grid.filter)
	}

	for _, q := range []string{"sort=title", "sort=-", "rating=0", "rating=6", "rating=x", "product_id=nope", "status=gone",
		"product=" + strings.Repeat("x", 101), "author=" + strings.Repeat("x", 101)} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/reviews?"+q, nil))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%.12s: status = %d, want 422", q, rec.Code)
		}
	}
}

// PR-1918c: one batch call; refusals name the reviews; one audit entry.
func TestReviewAdminHandler_Batch(t *testing.T) {
	grid := &fakeReviewGrid{}
	mux, audits := newReviewGridMux(grid)
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/reviews/batch", strings.NewReader(body)))
		return rec
	}
	rec := post(`{"review_ids":["` + strings.ToUpper(gridReviewA) + `","` + gridReviewB + `"],"action":"reject"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"moderated":2`) ||
		!strings.Contains(rec.Body.String(), `"review_ids":["`+gridReviewA+`","`+gridReviewB+`"]`) {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if len(grid.ids) != 2 || grid.ids[0] != gridReviewA || grid.action != domainReview.ModerationReject {
		t.Fatalf("written %+v %q", grid.ids, grid.action)
	}
	if len(audits.inserted) != 1 || audits.inserted[0].Action != "review.batch_moderate" || audits.inserted[0].Result != "success" {
		t.Fatalf("audit = %+v", audits.inserted)
	}
	md := audits.inserted[0].Metadata
	if ids, _ := md["review_ids"].([]string); md["action"] != "reject" || md["count"] != 2 || len(ids) != 2 {
		t.Fatalf("audit details = %+v", md)
	}

	for name, body := range map[string]string{
		"bad action":    `{"review_ids":["` + gridReviewA + `"],"action":"delete"}`,
		"unknown field": `{"review_ids":["` + gridReviewA + `"],"action":"approve","status":"approved"}`,
		"empty":         `{"review_ids":[],"action":"approve"}`,
		"not json":      `nope`,
	} {
		if rec := post(body); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}

	audits.inserted = nil
	grid.refuse = []domainReview.ModerationRowError{{ReviewID: gridReviewB, Message: "review: can only approve a pending review"}}
	rec = post(`{"review_ids":["` + gridReviewA + `","` + gridReviewB + `"],"action":"approve"}`)
	if rec.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(rec.Body.String(), `"rows":[{"message":"review: can only approve a pending review","review_id":"`+gridReviewB+`"}]`) {
		t.Fatalf("refusal: %d %s", rec.Code, rec.Body.String())
	}
	if len(audits.inserted) != 1 || audits.inserted[0].Result != "error" {
		t.Fatalf("refusal audit = %+v", audits.inserted)
	}
	if ids, _ := audits.inserted[0].Metadata["refused_review_ids"].([]string); len(ids) != 1 || ids[0] != gridReviewB {
		t.Fatalf("refused ids = %+v", audits.inserted[0].Metadata)
	}
}
