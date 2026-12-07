package checkoutmethod

import (
	"reflect"
	"strings"
	"testing"
)

func ptr[T any](value T) *T { return &value }

func TestValidCode(t *testing.T) {
	for _, code := range []string{"flat_rate", "payu", "p24", strings.Repeat("a", 32)} {
		if !ValidCode(code) {
			t.Errorf("rejected %q", code)
		}
	}
	for _, code := range []string{"", "a", "Flat", "1abc", "flat-rate", strings.Repeat("a", 33)} {
		if ValidCode(code) {
			t.Errorf("accepted %q", code)
		}
	}
}

func TestSettingsNormalize(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings Settings
	}{
		{"invalid kind", Settings{Kind: "other", Code: "payu"}},
		{"invalid code", Settings{Kind: KindPayment, Code: "PayU"}},
		{"invalid country", Settings{Kind: KindPayment, Code: "payu", AllowedCountries: ptr([]string{"POL"})}},
		{"blank title", Settings{Kind: KindPayment, Code: "payu", Title: ptr("  ")}},
		{"negative minimum", Settings{StoreID: "pl", Kind: KindPayment, Code: "payu", MinOrderTotal: ptr(int64(-1))}},
		{"negative maximum", Settings{StoreID: "pl", Kind: KindPayment, Code: "payu", MaxOrderTotal: ptr(int64(-1))}},
		{"inverted limits", Settings{StoreID: "pl", Kind: KindPayment, Code: "payu", MinOrderTotal: ptr(int64(1000)), MaxOrderTotal: ptr(int64(500))}},
		{"global limit", Settings{Kind: KindPayment, Code: "payu", MinOrderTotal: ptr(int64(0))}},
		{"long title", Settings{Kind: KindPayment, Code: "payu", Title: ptr(strings.Repeat("ą", 201))}},
		{"empty field key", Settings{Kind: KindPayment, Code: "payu", Fields: map[string]any{"": true}}},
		{"reserved field", Settings{Kind: KindPayment, Code: "payu", Fields: map[string]any{"title": "x"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.settings.Normalize(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
	settings := Settings{Kind: KindShipping, Code: "flat_rate", StoreID: "pl", AllowedCountries: ptr([]string{" pl", "de", "uk", "PL", "gb"}), Title: ptr("  Kurier "), MinOrderTotal: ptr(int64(500))}
	if err := settings.Normalize(); err != nil {
		t.Fatal(err)
	}
	if *settings.Title != "Kurier" || !reflect.DeepEqual(*settings.AllowedCountries, []string{"PL", "DE", "GB"}) {
		t.Fatalf("unexpected normalized values: %q, %v", *settings.Title, *settings.AllowedCountries)
	}
	settings.AllowedCountries = ptr([]string{})
	if err := settings.Normalize(); err != nil {
		t.Fatal(err)
	}
	if settings.AllowedCountries == nil || *settings.AllowedCountries == nil || len(*settings.AllowedCountries) != 0 {
		t.Fatal("lost explicit empty country list")
	}
	settings.Title = ptr(strings.Repeat("ą", 200))
	if err := settings.Normalize(); err != nil {
		t.Fatalf("200-character title: %v", err)
	}

}
