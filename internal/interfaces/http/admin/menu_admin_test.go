package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// mockMenuRepo duplicates the storefront menu_test.go mock — unexported, so
// it can't be shared across the http_test/admin_test package boundary
// created by the admin package split.
type mockMenuRepo struct {
	listFn       func(ctx context.Context) ([]*cms.Menu, error)
	findByIDFn   func(ctx context.Context, id string) (*cms.MenuWithItems, error)
	findByCodeFn func(ctx context.Context, code string) (*cms.MenuWithItems, error)
	saveFn       func(ctx context.Context, menu *cms.MenuWithItems) error
}

func (m *mockMenuRepo) List(ctx context.Context) ([]*cms.Menu, error) {
	if m.listFn != nil {
		return m.listFn(ctx)
	}
	return nil, nil
}

func (m *mockMenuRepo) FindByID(ctx context.Context, id string) (*cms.MenuWithItems, error) {
	if m.findByIDFn != nil {
		return m.findByIDFn(ctx, id)
	}
	return nil, nil
}

func (m *mockMenuRepo) FindByCode(ctx context.Context, code string) (*cms.MenuWithItems, error) {
	if m.findByCodeFn != nil {
		return m.findByCodeFn(ctx, code)
	}
	return nil, nil
}

func (m *mockMenuRepo) Save(ctx context.Context, menu *cms.MenuWithItems) error {
	if m.saveFn != nil {
		return m.saveFn(ctx, menu)
	}
	return nil
}

func TestMenuAdminHandlerUpdate(t *testing.T) {
	now := time.Now().UTC()
	menu := cms.NewMenuFromDB("menu-header", "header", "Header", true, now, now)
	var saved *cms.MenuWithItems

	repo := &mockMenuRepo{
		findByIDFn: func(_ context.Context, id string) (*cms.MenuWithItems, error) {
			if id != menu.ID() {
				return nil, nil
			}
			if saved != nil {
				return saved, nil
			}
			return &cms.MenuWithItems{Menu: menu, Items: nil}, nil
		},
		saveFn: func(_ context.Context, data *cms.MenuWithItems) error {
			saved = data
			return nil
		},
	}
	auditor := adminapp.NewAuditor(logger.New("error"))
	h := admin.NewMenuAdminHandler(repo, auditor)

	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/v1/admin/menus/{id}", h.Update())

	body := map[string]interface{}{
		"title":     "Main Header",
		"is_active": true,
		"items": []map[string]interface{}{
			{"label": "Home", "link_type": "url", "link_target": "/", "position": 0},
		},
	}
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest("PUT", "/api/v1/admin/menus/"+menu.ID(), bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if saved == nil || len(saved.Items) != 1 || saved.Items[0].Label() != "Home" {
		t.Fatalf("unexpected save: %+v", saved)
	}
}

func TestMenuAdminHandlerUpdate_ReplacesClientTempIDs(t *testing.T) {
	now := time.Now().UTC()
	menu := cms.NewMenuFromDB("menu-header", "header", "Header", true, now, now)
	existingID := "00000000-0000-4000-8000-000000000511"
	var saved *cms.MenuWithItems

	repo := &mockMenuRepo{
		findByIDFn: func(_ context.Context, id string) (*cms.MenuWithItems, error) {
			if id != menu.ID() {
				return nil, nil
			}
			if saved != nil {
				return saved, nil
			}
			return &cms.MenuWithItems{Menu: menu}, nil
		},
		saveFn: func(_ context.Context, data *cms.MenuWithItems) error {
			saved = data
			return nil
		},
	}
	h := admin.NewMenuAdminHandler(repo, adminapp.NewAuditor(logger.New("error")))
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/v1/admin/menus/{id}", h.Update())

	body := map[string]interface{}{
		"title":     "Header",
		"is_active": true,
		"items": []map[string]interface{}{
			{"id": existingID, "label": "Home", "link_type": "url", "link_target": "/", "position": 0},
			{"id": "new-1796404268161-1", "label": "Shop", "link_type": "url", "link_target": "/products", "position": 1},
			{"id": "new-1796404268161-2", "parent_id": "new-1796404268161-1", "label": "Mouse", "link_type": "url", "link_target": "/products/wireless-mouse", "position": 2},
			{"id": "new-1", "parent_id": "new-1796404268161-1", "label": "Audio", "link_type": "category", "link_target": "cat-2", "position": 3},
		},
	}
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/menus/"+menu.ID(), bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if saved == nil || len(saved.Items) != 4 {
		t.Fatalf("saved items = %v", saved)
	}
	byLabel := map[string]*cms.MenuItem{}
	for _, item := range saved.Items {
		byLabel[item.Label()] = item
		if !id.IsValid(item.ID()) {
			t.Fatalf("item %q id %q is not a UUID", item.Label(), item.ID())
		}
	}
	if byLabel["Home"].ID() != existingID {
		t.Fatalf("existing id = %q", byLabel["Home"].ID())
	}
	if byLabel["Mouse"].ParentID() != byLabel["Shop"].ID() {
		t.Fatalf("parent = %q, shop = %q", byLabel["Mouse"].ParentID(), byLabel["Shop"].ID())
	}
	if byLabel["Audio"].ParentID() != byLabel["Shop"].ID() {
		t.Fatalf("audio parent = %q, shop = %q", byLabel["Audio"].ParentID(), byLabel["Shop"].ID())
	}
}

func TestMenuAdminHandlerUpdate_AfterSave(t *testing.T) {
	now := time.Now().UTC()
	menu := cms.NewMenuFromDB("menu-footer", "footer", "Footer", true, now, now)
	repo := &mockMenuRepo{
		findByIDFn: func(_ context.Context, id string) (*cms.MenuWithItems, error) {
			if id != menu.ID() {
				return nil, nil
			}
			return &cms.MenuWithItems{Menu: menu}, nil
		},
		saveFn: func(context.Context, *cms.MenuWithItems) error { return nil },
	}
	var got string
	var purgeCtx context.Context
	h := admin.NewMenuAdminHandler(repo, adminapp.NewAuditor(logger.New("error"))).
		WithAfterSave(func(ctx context.Context, code string) error {
			got = code
			purgeCtx = ctx
			return nil
		})
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/v1/admin/menus/{id}", h.Update())
	raw, _ := json.Marshal(map[string]interface{}{
		"title":     "Footer",
		"is_active": true,
		"items":     []map[string]interface{}{},
	})
	parent, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest("PUT", "/api/v1/admin/menus/"+menu.ID(), bytes.NewReader(raw)).WithContext(parent)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if got != "footer" {
		t.Fatalf("after save code %q", got)
	}
	if purgeCtx == nil || purgeCtx.Err() != nil {
		t.Fatal("purge context must be detached from the request")
	}
}

func TestMenuAdminHandlerUpdate_PurgeBeforeFollowUpRead(t *testing.T) {
	now := time.Now().UTC()
	menu := cms.NewMenuFromDB("menu-footer", "footer", "Footer", true, now, now)
	reads := 0
	repo := &mockMenuRepo{
		findByIDFn: func(_ context.Context, id string) (*cms.MenuWithItems, error) {
			if id != menu.ID() {
				return nil, nil
			}
			reads++
			if reads == 1 {
				return &cms.MenuWithItems{Menu: menu}, nil
			}
			return nil, errors.New("read failed")
		},
		saveFn: func(context.Context, *cms.MenuWithItems) error { return nil },
	}
	purged := false
	h := admin.NewMenuAdminHandler(repo, adminapp.NewAuditor(logger.New("error"))).
		WithAfterSave(func(context.Context, string) error {
			purged = true
			return nil
		})
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/v1/admin/menus/{id}", h.Update())
	raw, _ := json.Marshal(map[string]interface{}{"title": "Footer", "is_active": true, "items": []map[string]interface{}{}})
	parent, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest("PUT", "/api/v1/admin/menus/"+menu.ID(), bytes.NewReader(raw)).WithContext(parent)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if !purged {
		t.Fatal("purge must run after Save even when the follow-up read fails")
	}
	if rec.Code == http.StatusOK {
		t.Fatal("follow-up read failure must not be success")
	}
}

func TestMenuAdminHandlerUpdate_PurgeFailureIsNotSuccess(t *testing.T) {
	now := time.Now().UTC()
	menu := cms.NewMenuFromDB("menu-header", "header", "Header", true, now, now)
	repo := &mockMenuRepo{
		findByIDFn: func(_ context.Context, id string) (*cms.MenuWithItems, error) {
			return &cms.MenuWithItems{Menu: menu}, nil
		},
		saveFn: func(context.Context, *cms.MenuWithItems) error { return nil },
	}
	h := admin.NewMenuAdminHandler(repo, adminapp.NewAuditor(logger.New("error"))).
		WithAfterSave(func(context.Context, string) error { return errors.New("purge down") })
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/v1/admin/menus/{id}", h.Update())
	raw, _ := json.Marshal(map[string]interface{}{"title": "Header", "is_active": true, "items": []map[string]interface{}{}})
	req := httptest.NewRequest("PUT", "/api/v1/admin/menus/"+menu.ID(), bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("purge failure returned %d", rec.Code)
	}
}

func TestMenuAdminHandlerUpdateNotFound(t *testing.T) {
	repo := &mockMenuRepo{
		findByIDFn: func(context.Context, string) (*cms.MenuWithItems, error) {
			return nil, nil
		},
	}
	h := admin.NewMenuAdminHandler(repo, adminapp.NewAuditor(logger.New("error")))
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/v1/admin/menus/{id}", h.Update())

	body := []byte(`{"title":"Header","items":[]}`)
	req := httptest.NewRequest("PUT", "/api/v1/admin/menus/missing", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Error.Code != "not_found" {
		t.Fatalf("unexpected error code: %+v", envelope.Error)
	}
}

// PR-1977: "show category tree" is saved for category items and returned;
// a URL item cannot turn it on.
func TestMenuAdminHandlerUpdate_ShowCategoryTree(t *testing.T) {
	now := time.Now().UTC()
	menu := cms.NewMenuFromDB("menu-header", "header", "Header", true, now, now)
	var saved *cms.MenuWithItems
	repo := &mockMenuRepo{
		findByIDFn: func(_ context.Context, menuID string) (*cms.MenuWithItems, error) {
			if saved != nil {
				return saved, nil
			}
			return &cms.MenuWithItems{Menu: menu}, nil
		},
		saveFn: func(_ context.Context, data *cms.MenuWithItems) error {
			saved = data
			return nil
		},
	}
	h := admin.NewMenuAdminHandler(repo, adminapp.NewAuditor(logger.New("error")))
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/v1/admin/menus/{id}", h.Update())

	raw, _ := json.Marshal(map[string]interface{}{
		"title": "Header",
		"items": []map[string]interface{}{
			{"id": "new-1", "label": "Shop", "link_type": "category", "link_target": "cat-1", "show_category_tree": true, "is_active": false},
			{"id": "new-2", "label": "Home", "link_type": "url", "link_target": "/", "show_category_tree": true},
		},
	})
	req := httptest.NewRequest("PUT", "/api/v1/admin/menus/"+menu.ID(), bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if saved == nil || len(saved.Items) != 2 {
		t.Fatalf("unexpected save: %+v", saved)
	}
	if !saved.Items[0].ShowCategoryTree() || saved.Items[0].IsActive() {
		t.Fatalf("category item: show=%v active=%v, want true/false", saved.Items[0].ShowCategoryTree(), saved.Items[0].IsActive())
	}
	if saved.Items[1].ShowCategoryTree() {
		t.Fatal("url item must not show a category tree")
	}
	var resp struct {
		Data struct {
			Items []struct {
				ShowCategoryTree bool `json:"show_category_tree"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Data.Items) != 2 || !resp.Data.Items[0].ShowCategoryTree || resp.Data.Items[1].ShowCategoryTree {
		t.Fatalf("response items = %s", rec.Body.String())
	}
}

// PR-2154: the Categories link keeps "show category tree"; a save that
// nests a non-category under a category link, or anything under a tree
// item, is refused with the reason and nothing is saved.
func TestMenuAdminHandlerUpdate_CategoryNesting(t *testing.T) {
	now := time.Now().UTC()
	menu := cms.NewMenuFromDB("menu-header", "header", "Header", true, now, now)
	var saved *cms.MenuWithItems
	repo := &mockMenuRepo{
		findByIDFn: func(_ context.Context, menuID string) (*cms.MenuWithItems, error) {
			return &cms.MenuWithItems{Menu: menu}, nil
		},
		saveFn: func(_ context.Context, data *cms.MenuWithItems) error {
			saved = data
			return nil
		},
	}
	h := admin.NewMenuAdminHandler(repo, adminapp.NewAuditor(logger.New("error")))
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/v1/admin/menus/{id}", h.Update())
	put := func(items []map[string]interface{}) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(map[string]interface{}{"title": "Header", "items": items})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/v1/admin/menus/"+menu.ID(), bytes.NewReader(raw)))
		return rec
	}

	rec := put([]map[string]interface{}{
		{"id": "all", "label": "Categories", "link_type": "url", "link_target": "/categories", "show_category_tree": true},
	})
	if rec.Code != http.StatusOK || saved == nil || !saved.Items[0].ShowCategoryTree() {
		t.Fatalf("Categories link with tree: status=%d saved=%+v body=%s", rec.Code, saved, rec.Body.String())
	}

	for _, c := range []struct {
		items []map[string]interface{}
		want  string
	}{
		{[]map[string]interface{}{
			{"id": "all", "label": "Categories", "link_type": "url", "link_target": "/categories"},
			{"id": "x", "parent_id": "all", "label": "About", "link_type": "url", "link_target": "/about"},
		}, `menu items: only categories can be nested under "Categories"; move "About" out`},
		{[]map[string]interface{}{
			{"id": "s", "label": "Shoes", "link_type": "category", "link_target": "cat-1", "show_category_tree": true},
			{"id": "b", "parent_id": "s", "label": "Boots", "link_type": "category", "link_target": "cat-2"},
		}, `menu items: "Shoes" shows its category tree, so nothing can be nested under it; turn off Show category tree or move "Boots" out`},
	} {
		saved = nil
		rec := put(c.items)
		var env struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &env)
		if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
		if env.Error.Message != c.want || saved != nil {
			t.Fatalf("message=%q saved=%v, want %q and no save", env.Error.Message, saved != nil, c.want)
		}
	}
}
