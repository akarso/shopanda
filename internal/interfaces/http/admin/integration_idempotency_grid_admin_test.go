package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/interfaces/http/admin"

	domainintegration "github.com/akarso/shopanda/internal/domain/integration"
	"github.com/akarso/shopanda/internal/domain/rbac"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
)

// pagedIdempotencyRepo answers up to the asked limit from n records.
type pagedIdempotencyRepo struct {
	n     int
	err   error
	calls int
	last  domainintegration.IdempotencyListFilter
}

func (p *pagedIdempotencyRepo) List(_ context.Context, f domainintegration.IdempotencyListFilter) ([]domainintegration.IdempotencyAdminRecord, error) {
	p.calls++
	p.last = f
	if p.err != nil {
		return nil, p.err
	}
	out := []domainintegration.IdempotencyAdminRecord{}
	for i := 0; i < p.n && i < f.Limit; i++ {
		out = append(out, domainintegration.IdempotencyAdminRecord{PluginSlug: "erp", IdempotencyKey: fmt.Sprintf("k%d", i), CreatedAt: time.Unix(0, 0)})
	}
	return out, nil
}

func (p *pagedIdempotencyRepo) Get(context.Context, string, string) (*domainintegration.IdempotencyAdminRecord, error) {
	return nil, nil
}

func idempotencyListGET(t *testing.T, repo *pagedIdempotencyRepo, query string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/integrations/idempotency", admin.RequirePermission(rbac.SettingsRead)(admin.NewIntegrationIdempotencyAdminHandler(repo).List()))
	rec := httptest.NewRecorder()
	req := testhelper.AdminRequest(httptest.NewRequest(http.MethodGet, "/api/v1/admin/integrations/idempotency"+query, nil), "admin-1")
	mux.ServeHTTP(rec, req)
	return rec
}

type idempotencyPage struct {
	Data struct {
		Records []map[string]interface{} `json:"records"`
		Offset  int                      `json:"offset"`
		Limit   int                      `json:"limit"`
		HasMore *bool                    `json:"has_more"`
	} `json:"data"`
}

func decodeIdempotencyPage(t *testing.T, rec *httptest.ResponseRecorder) idempotencyPage {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var page idempotencyPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return page
}

// PR-1918g3: key and sort reach the repo, one extra row answers has_more,
// and bad values are a 422 before the repo is asked.
func TestIntegrationIdempotencyAdmin_GridList(t *testing.T) {
	repo := &pagedIdempotencyRepo{n: 3}
	page := decodeIdempotencyPage(t, idempotencyListGET(t, repo, "?offset=4&limit=2&key=%20Order-1%20&sort=created_at&plugin=erp"))
	if repo.last.Key != "Order-1" || !repo.last.Ascending || repo.last.Limit != 3 || repo.last.Offset != 4 || repo.last.PluginSlug != "erp" {
		t.Fatalf("filter = %+v", repo.last)
	}
	if len(page.Data.Records) != 2 || page.Data.HasMore == nil || !*page.Data.HasMore || page.Data.Offset != 4 || page.Data.Limit != 2 {
		t.Fatalf("page = %+v", page.Data)
	}
	if page.Data.Records[1]["idempotency_key"] != "k1" {
		t.Fatalf("records = %+v", page.Data.Records)
	}

	repo = &pagedIdempotencyRepo{n: 2}
	page = decodeIdempotencyPage(t, idempotencyListGET(t, repo, "?limit=2&sort=-created_at"))
	if repo.last.Ascending || repo.last.Key != "" || len(page.Data.Records) != 2 || page.Data.HasMore == nil || *page.Data.HasMore {
		t.Fatalf("exact page: filter %+v page %+v", repo.last, page.Data)
	}
	decodeIdempotencyPage(t, idempotencyListGET(t, repo, "?sort=%20created_at%20"))
	if !repo.last.Ascending {
		t.Fatalf("a padded sort is trimmed: %+v", repo.last)
	}
	page = decodeIdempotencyPage(t, idempotencyListGET(t, repo, ""))
	if repo.last.Ascending || repo.last.Limit != 21 || repo.last.Offset != 0 || len(page.Data.Records) != 2 || *page.Data.HasMore {
		t.Fatalf("default: filter %+v page %+v", repo.last, page.Data)
	}

	long := strings.Repeat("é", 255) // the column's length, in characters
	decodeIdempotencyPage(t, idempotencyListGET(t, repo, "?key="+long))
	if repo.last.Key != long {
		t.Fatalf("a 255-character key is allowed: %q", repo.last.Key)
	}

	for _, tc := range []struct{ query, msg string }{
		{"?key=" + long + "x", "key must be at most 255 characters"},
		{"?sort=key", "sort must be created_at (prefix - for descending)"},
		{"?sort=-", "sort must be created_at (prefix - for descending)"},
	} {
		repo = &pagedIdempotencyRepo{n: 1}
		rec := idempotencyListGET(t, repo, tc.query)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), tc.msg) || repo.calls != 0 {
			t.Fatalf("%s: status %d calls %d body %s", tc.query, rec.Code, repo.calls, rec.Body.String())
		}
	}

	repo = &pagedIdempotencyRepo{err: errors.New("db down")}
	if rec := idempotencyListGET(t, repo, ""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("repo error: status %d body %s", rec.Code, rec.Body.String())
	}
}
