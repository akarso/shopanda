package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/identity"
	"github.com/akarso/shopanda/internal/domain/rbac"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
)

// lookupMemCache adds the optional admin ports (PR-1906c2) to memCache.
type lookupMemCache struct {
	*memCache
	err error
}

func (m *lookupMemCache) ListKeys(_ context.Context, prefix string, limit int) ([]string, bool, error) {
	if m.err != nil {
		return nil, false, m.err
	}
	keys := []string{}
	for k := range m.keys {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	if len(keys) > limit {
		return keys[:limit], true, nil
	}
	return keys, false, nil
}

func (m *lookupMemCache) CountTag(_ context.Context, tag string) (int64, bool, error) {
	return int64(len(m.tags[tag])), false, m.err
}

func (m *lookupMemCache) CountPrefix(_ context.Context, prefix string, limit int64) (int64, error) {
	keys, _, _ := m.ListKeys(context.Background(), prefix, int(limit))
	return int64(len(keys)), m.err
}

func cacheGET(t *testing.T, mux http.Handler, path string, role identity.Role) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if role == "" {
		req = testhelper.AdminRequest(req, "admin-1")
	} else {
		req = testhelper.AuthenticatedRequest(req, "u-1", role)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestCacheAdminHandler_Keys(t *testing.T) {
	backend := &lookupMemCache{memCache: newMemCache()}
	for _, k := range []string{"fpc:v1:/a\x1fx", "fpc:v1:/b", "other"} {
		_ = backend.Set(k, "v", 0)
	}
	h, repo := newCacheAdminHandlerWithAudit(t, backend, nil)
	mux := newCacheAdminRouter(h)
	rec := cacheGET(t, mux, "/api/v1/admin/cache/keys?prefix="+url.QueryEscape("fpc:v1:"), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			Supported bool     `json:"supported"`
			Keys      []string `json:"keys"`
			More      bool     `json:"more"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Data.Supported || strings.Join(resp.Data.Keys, ",") != "fpc:v1:/a\x1fx,fpc:v1:/b" || resp.Data.More {
		t.Fatalf("keys = %+v", resp.Data)
	}
	if len(repo.records) != 0 {
		t.Fatalf("a search is not audited: %+v", repo.records)
	}

	rec = cacheGET(t, mux, "/api/v1/admin/cache/keys?prefix=fp", "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "prefix must be 3 to 512 characters") {
		t.Fatalf("short: %d %s", rec.Code, rec.Body.String())
	}
	if len(repo.records) != 1 || repo.records[0].Action != "cache.keys" || repo.records[0].Result != "error" || repo.records[0].Metadata["prefix"] != "fp" {
		t.Fatalf("a refused search is audited: %+v", repo.records)
	}
	backend.err = errors.New("db down")
	if rec := cacheGET(t, mux, "/api/v1/admin/cache/keys?prefix=fpc", ""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("backend error: %d", rec.Code)
	}
	if len(repo.records) != 2 {
		t.Fatalf("a failed search is audited: %+v", repo.records)
	}

	plain := newCacheAdminRouter(newCacheAdminHandler(t, newMemCache(), nil))
	rec = cacheGET(t, plain, "/api/v1/admin/cache/keys?prefix=fpc", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"supported":false`) || !strings.Contains(rec.Body.String(), `"keys":[]`) {
		t.Fatalf("no lister: %d %s", rec.Code, rec.Body.String())
	}

	readOnly := newCacheAdminRouterWithCheck(newCacheAdminHandler(t, backend, nil), allowRole(identity.RoleSupport, rbac.CacheRead))
	for _, path := range []string{"/api/v1/admin/cache/keys?prefix=fpc", "/api/v1/admin/cache/count?tag=x"} {
		if rec := cacheGET(t, readOnly, path, identity.RoleSupport); rec.Code != http.StatusForbidden {
			t.Fatalf("%s with cache.read only: %d", path, rec.Code)
		}
	}
	writer := newCacheAdminRouterWithCheck(newCacheAdminHandler(t, &lookupMemCache{memCache: newMemCache()}, nil), allowRole(identity.RoleSupport, rbac.CacheWrite))
	if rec := cacheGET(t, writer, "/api/v1/admin/cache/keys?prefix=fpc", identity.RoleSupport); rec.Code != http.StatusOK {
		t.Fatalf("cache.write is enough: %d", rec.Code)
	}
}

func TestCacheAdminHandler_Count(t *testing.T) {
	backend := &lookupMemCache{memCache: newMemCache()}
	ctx := context.Background()
	_ = backend.SetWithTags(ctx, "k1", "v", 0, "product:1")
	_ = backend.SetWithTags(ctx, "k2", "v", 0, "product:1")
	_ = backend.Set("fpc:v1:/a", "v", 0)
	h, repo := newCacheAdminHandlerWithAudit(t, backend, nil)
	mux := newCacheAdminRouter(h)
	body := func(path string) string {
		t.Helper()
		rec := cacheGET(t, mux, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		var resp struct {
			Data json.RawMessage `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		return string(resp.Data)
	}
	if got := body("/api/v1/admin/cache/count?tag=product:1"); got != `{"known":true,"count":2}` {
		t.Fatalf("tag = %s", got)
	}
	if got := body("/api/v1/admin/cache/count?prefix=fpc:"); got != `{"known":true,"count":1}` {
		t.Fatalf("prefix = %s", got)
	}
	if len(repo.records) != 0 {
		t.Fatalf("counts are not audited: %+v", repo.records)
	}
	for _, q := range []string{"", "?tag=a&prefix=b", "?tag=%20", "?key=k", "?all=true", "?tag=a&key=k", "?tag=a&all=true"} {
		rec := cacheGET(t, mux, "/api/v1/admin/cache/count"+q, "")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%q: %d %s", q, rec.Code, rec.Body.String())
		}
	}
	if !strings.Contains(cacheGET(t, mux, "/api/v1/admin/cache/count?key=k", "").Body.String(), "exactly one of tag or prefix is required") {
		t.Fatal("a key count says what is counted")
	}
	last := repo.records[len(repo.records)-1]
	if last.Action != "cache.count" || last.Result != "error" {
		t.Fatalf("a refused count is audited: %+v", last)
	}
	backend.err = errors.New("db down")
	if rec := cacheGET(t, mux, "/api/v1/admin/cache/count?tag=t&prefix=", ""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("backend error: %d", rec.Code)
	}
	last = repo.records[len(repo.records)-1]
	if last.Metadata["tag"] != "t" || last.Metadata["prefix"] != nil {
		t.Fatalf("the failed count's target is audited: %+v", last.Metadata)
	}
	if rec := cacheGET(t, mux, "/api/v1/admin/cache/count?prefix=p", ""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("backend error: %d", rec.Code)
	}
	if last = repo.records[len(repo.records)-1]; last.Metadata["prefix"] != "p" || last.Metadata["tag"] != nil {
		t.Fatalf("prefix audited: %+v", last.Metadata)
	}

	plain := newCacheAdminRouter(newCacheAdminHandler(t, newMemCache(), nil))
	rec := cacheGET(t, plain, "/api/v1/admin/cache/count?tag=x", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"known":false,"count":0`) {
		t.Fatalf("no counter: %s", rec.Body.String())
	}
}
