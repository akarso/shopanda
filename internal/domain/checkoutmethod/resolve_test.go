package checkoutmethod

import (
	"reflect"
	"testing"
)

func TestResolve(t *testing.T) {
	schema := Schema{
		DefaultEnabled: true, DefaultTitle: "Flat Rate Shipping", DefaultSortOrder: 10,
		Fields: []FieldSpec{
			{Key: "amount", Type: FieldTypeMoney, Scope: FieldScopeStore, Default: int64(500)},
			{Key: "publishable_key", Type: FieldTypeString, Scope: FieldScopeGlobal},
			{Key: "secret_key", Type: FieldTypeString, Scope: FieldScopeGlobal, Secret: true, EnvVar: "PAYMENT_KEY"},
		},
	}
	defaults := Effective{Enabled: true, Title: "Flat Rate Shipping", SortOrder: 10, Fields: map[string]any{"amount": int64(500)}}
	global := Settings{
		Enabled: ptr(false), Title: ptr("Flat"), SortOrder: ptr(20), AllowedCountries: ptr([]string{"PL"}), MinOrderTotal: ptr(int64(300)), MaxOrderTotal: ptr(int64(900)),
		Fields: map[string]any{"amount": int64(700), "publishable_key": "public", "secret_key": "private", "unregistered": true},
	}
	globalEffective := Effective{
		Title: "Flat", SortOrder: 20, AllowedCountries: []string{"PL"}, MinOrderTotal: ptr(int64(300)), MaxOrderTotal: ptr(int64(900)),
		Fields: map[string]any{"amount": int64(700), "publishable_key": "public"},
	}
	storeEffective := globalEffective
	storeEffective.Title = "Kurier"
	storeEffective.AllowedCountries = nil
	storeEffective.Fields = map[string]any{"amount": int64(800), "publishable_key": "public"}
	for _, tc := range []struct {
		name          string
		global, store *Settings
		want          Effective
	}{
		{"schema defaults", nil, nil, defaults},
		{"global overrides", &global, nil, globalEffective},
		{"store title inherits other values", &global, &Settings{Title: ptr("Kurier")}, Effective{
			Title: "Kurier", SortOrder: 20, AllowedCountries: []string{"PL"}, MinOrderTotal: ptr(int64(300)), MaxOrderTotal: ptr(int64(900)), Fields: globalEffective.Fields,
		}},
		{"store overrides scoped fields and clears country restriction", &global, &Settings{
			Title: ptr("Kurier"), AllowedCountries: ptr([]string{}),
			Fields: map[string]any{"amount": int64(800), "publishable_key": "ignored", "secret_key": "ignored"},
		}, storeEffective},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Resolve(schema, tc.global, tc.store)
			if len(got.AllowedCountries) == 0 {
				got.AllowedCountries = nil
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
