package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

type regionalAdminConfig map[string]interface{}

func (c regionalAdminConfig) Get(_ context.Context, key string) (interface{}, error) {
	return c[key], nil
}

func getRegional(t *testing.T, h *admin.RegionalAdminHandler) (int, map[string]interface{}) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.Get().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/regional?store_id=s1", nil))
	var env struct {
		Data map[string]interface{} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &env)
	return rec.Code, env.Data
}

// PR-2214: the admin reads the resolved shop settings: product weights and
// rate tiers are shared by all stores, so the selected store is ignored.
func TestRegionalAdminHandler_ShopSettings(t *testing.T) {
	us := &store.Store{ID: "default", Language: "en", Country: "US"}
	cases := []struct {
		name       string
		cfg        regionalAdminConfig
		st         *store.Store
		unit, week string
	}{
		{"defaults from the default store country", regionalAdminConfig{}, us, "lb", "sunday"},
		{"shop value wins", regionalAdminConfig{"locale.weight_unit": "kg", "locale.first_day_of_week": "monday"}, us, "kg", "monday"},
		{"selected store ignored", regionalAdminConfig{"store::s1::locale.weight_unit": "lb"}, &store.Store{ID: "default", Country: "PL", Language: "pl"}, "kg", "monday"},
		{"no default store", regionalAdminConfig{}, nil, "kg", "monday"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := c.st
			h := admin.NewRegionalAdminHandler(c.cfg, func(context.Context) (*store.Store, error) { return st, nil })
			code, data := getRegional(t, h)
			if code != http.StatusOK {
				t.Fatalf("status = %d", code)
			}
			if data["weight_unit"] != c.unit || data["first_day_of_week"] != c.week {
				t.Fatalf("data = %v, want weight_unit %s, first_day_of_week %s", data, c.unit, c.week)
			}
			if data["time_zone"] != "Europe/Warsaw" {
				t.Errorf("time_zone = %v", data["time_zone"])
			}
		})
	}

	h := admin.NewRegionalAdminHandler(regionalAdminConfig{}, func(context.Context) (*store.Store, error) { return nil, errors.New("db down") })
	if code, _ := getRegional(t, h); code != http.StatusInternalServerError {
		t.Fatalf("store error: status = %d, want 500", code)
	}
}
