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
		Enabled: ptr(false), Title: ptr("Flat"), SortOrder: ptr(20), AllowedCountries: ptr([]string{"PL"}),
		Fields: map[string]any{"amount": int64(700), "publishable_key": "public", "secret_key": "private", "unregistered": true},
	}
	globalEffective := Effective{
		Title: "Flat", SortOrder: 20, AllowedCountries: []string{"PL"},
		Fields: map[string]any{"amount": int64(700), "publishable_key": "public"},
	}
	storeEffective := globalEffective
	storeEffective.Title = "Kurier"
	storeEffective.AllowedCountries = []string{}
	storeEffective.MinOrderTotal = ptr(int64(300))
	storeEffective.MaxOrderTotal = ptr(int64(900))
	storeEffective.Fields = map[string]any{"amount": int64(800), "publishable_key": "public"}
	for _, tc := range []struct {
		name          string
		global, store *Settings
		want          Effective
	}{
		{"schema defaults", nil, nil, defaults},
		{"global overrides", &global, nil, globalEffective},
		{"store title inherits other values", &global, &Settings{StoreID: "pl", Title: ptr("Kurier")}, Effective{
			Title: "Kurier", SortOrder: 20, AllowedCountries: []string{"PL"}, Fields: globalEffective.Fields,
		}},
		{"missing store id ignores store layer", &global, &Settings{Title: ptr("ignored"), Fields: map[string]any{"amount": int64(800)}, MaxOrderTotal: ptr(int64(200))}, globalEffective},
		{"null and invalid values inherit", &global, &Settings{StoreID: "pl", Fields: map[string]any{"amount": nil}}, globalEffective},
		{"incorrect type inherits", &global, &Settings{StoreID: "pl", Fields: map[string]any{"amount": "900"}}, globalEffective},
		{"invalid store limits disable method", nil, &Settings{StoreID: "pl", MinOrderTotal: ptr(int64(300)), MaxOrderTotal: ptr(int64(200))}, Effective{
			InvalidOrderLimits: true, Title: "Flat Rate Shipping", SortOrder: 10, Fields: defaults.Fields,
		}},
		{"global limits never merge into store limits", &Settings{MinOrderTotal: ptr(int64(300))}, &Settings{StoreID: "pl", MaxOrderTotal: ptr(int64(200))}, Effective{
			Enabled: true, Title: "Flat Rate Shipping", SortOrder: 10, MaxOrderTotal: ptr(int64(200)), Fields: defaults.Fields,
		}},
		{"store overrides scoped fields and clears country restriction", &global, &Settings{
			StoreID: "pl", Title: ptr("Kurier"), AllowedCountries: ptr([]string{}), MinOrderTotal: ptr(int64(300)), MaxOrderTotal: ptr(int64(900)),
			Fields: map[string]any{"amount": int64(800), "publishable_key": "ignored", "secret_key": "ignored"},
		}, storeEffective},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Resolve(schema, tc.global, tc.store)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
