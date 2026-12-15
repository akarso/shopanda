package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/store"
)

func TestNewStore(t *testing.T) {
	before := time.Now().UTC()
	s, err := store.NewStore("s-1", "default", "Default Store", "EUR", "DE", "de", "shop.example.com")
	after := time.Now().UTC()

	if err != nil {
		t.Fatalf("NewStore() error = %v", err)
	}
	if s.ID != "s-1" {
		t.Errorf("ID = %q, want s-1", s.ID)
	}
	if s.Code != "default" {
		t.Errorf("Code = %q, want default", s.Code)
	}
	if s.Name != "Default Store" {
		t.Errorf("Name = %q, want Default Store", s.Name)
	}
	if s.Currency != "EUR" {
		t.Errorf("Currency = %q, want EUR", s.Currency)
	}
	if s.Country != "DE" {
		t.Errorf("Country = %q, want DE", s.Country)
	}
	if s.Domain != "shop.example.com" {
		t.Errorf("Domain = %q, want shop.example.com", s.Domain)
	}
	if s.IsDefault {
		t.Error("IsDefault should be false by default")
	}
	if s.CreatedAt.Before(before) || s.CreatedAt.After(after) {
		t.Errorf("CreatedAt = %v, want between %v and %v", s.CreatedAt, before, after)
	}
	if s.UpdatedAt.Before(before) || s.UpdatedAt.After(after) {
		t.Errorf("UpdatedAt = %v, want between %v and %v", s.UpdatedAt, before, after)
	}
}

func TestNewStore_NormalizesCase(t *testing.T) {
	s, err := store.NewStore("s-1", "us", "US Store", "usd", "us", "en", "")
	if err != nil {
		t.Fatalf("NewStore() error = %v", err)
	}
	if s.Currency != "USD" {
		t.Errorf("Currency = %q, want USD (uppercased)", s.Currency)
	}
	if s.Country != "US" {
		t.Errorf("Country = %q, want US (uppercased)", s.Country)
	}
}

func TestNewDefaultStore(t *testing.T) {
	s, err := store.NewDefaultStore("s-1", "default", "Default Store", "PLN", "PL", "pl", "")
	if err != nil {
		t.Fatalf("NewDefaultStore() error = %v", err)
	}
	if !s.IsDefault {
		t.Fatal("IsDefault should be true for a default store")
	}
}

func TestNewStore_Validation(t *testing.T) {
	tests := []struct {
		name     string
		id       string
		code     string
		sName    string
		currency string
		country  string
		language string
		domain   string
	}{
		{"empty id", "", "code", "Name", "EUR", "DE", "en", ""},
		{"empty code", "id", "", "Name", "EUR", "DE", "en", ""},
		{"empty name", "id", "code", "", "EUR", "DE", "en", ""},
		{"empty currency", "id", "code", "Name", "", "DE", "en", ""},
		{"invalid currency length", "id", "code", "Name", "EU", "DE", "en", ""},
		{"empty country", "id", "code", "Name", "EUR", "", "en", ""},
		{"invalid country length", "id", "code", "Name", "EUR", "DEU", "en", ""},
		{"empty language", "id", "code", "Name", "EUR", "DE", "", ""},
		{"invalid BCP 47 tag", "id", "code", "Name", "EUR", "DE", "!!!", ""},
		{"whitespace id", "  ", "code", "Name", "EUR", "DE", "en", ""},
		{"whitespace code", "id", "  ", "Name", "EUR", "DE", "en", ""},
		{"whitespace name", "id", "code", "  ", "EUR", "DE", "en", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := store.NewStore(tc.id, tc.code, tc.sName, tc.currency, tc.country, tc.language, tc.domain)
			if err == nil {
				t.Error("NewStore() expected error")
			}
		})
	}
}

func TestNewStoreFromDB(t *testing.T) {
	now := time.Now().UTC()
	s := store.NewStoreFromDB("s-1", "default", "Default", "EUR", "DE", "de", "shop.com", true, now, now)

	if s == nil {
		t.Fatal("NewStoreFromDB() returned nil")
	}
	if s.ID != "s-1" {
		t.Errorf("ID = %q, want s-1", s.ID)
	}
	if !s.IsDefault {
		t.Error("IsDefault should be true")
	}
}

func TestStoreContext(t *testing.T) {
	s := store.NewStoreFromDB("s-1", "default", "Default", "EUR", "DE", "en", "", true, time.Now(), time.Now())

	ctx := store.WithStore(context.Background(), s)
	got := store.FromContext(ctx)
	if got == nil {
		t.Fatal("FromContext() returned nil")
	}
	if got.ID != "s-1" {
		t.Errorf("FromContext().ID = %q, want s-1", got.ID)
	}
}

func TestStoreContext_Missing(t *testing.T) {
	got := store.FromContext(context.Background())
	if got != nil {
		t.Errorf("FromContext() = %v, want nil", got)
	}
}

func TestNormalizeCurrency(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{"valid uppercase", "EUR", "EUR", false},
		{"valid lowercase", "usd", "USD", false},
		{"trims whitespace", " eur ", "EUR", false},
		{"empty", "", "", true},
		{"whitespace only", "  ", "", true},
		{"too short", "EU", "", true},
		{"too long", "EURO", "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := store.NormalizeCurrency(tc.input)
			if (err != nil) != tc.wantErr {
				t.Fatalf("NormalizeCurrency(%q) error = %v, wantErr %v", tc.input, err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("NormalizeCurrency(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestNormalizeCountry(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{"valid uppercase", "DE", "DE", false},
		{"valid lowercase", "us", "US", false},
		{"trims whitespace", " de ", "DE", false},
		{"uk to gb", "uk", "GB", false},
		{"empty", "", "", true},
		{"whitespace only", "  ", "", true},
		{"too short", "D", "", true},
		{"too long", "DEU", "", true},
		{"digits", "12", "", true},
		{"alnum", "A1", "", true},
		{"two-byte rune", "Å", "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := store.NormalizeCountry(tc.input)
			if (err != nil) != tc.wantErr {
				t.Fatalf("NormalizeCountry(%q) error = %v, wantErr %v", tc.input, err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("NormalizeCountry(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// PR-2230: a store offers its primary language plus optional extras.
func TestStore_SetExtraLanguages(t *testing.T) {
	s, err := store.NewStore("s1", "us", "US", "USD", "US", "en", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetExtraLanguages([]string{" es ", "PT-br", ""}); err != nil {
		t.Fatalf("SetExtraLanguages: %v", err)
	}
	if got := s.Languages(); len(got) != 3 || got[0] != "en" || got[1] != "es" || got[2] != "pt-BR" {
		t.Fatalf("Languages = %v, want [en es pt-BR]", got)
	}
	for _, bad := range [][]string{{"en"}, {"es", "ES"}, {"!!"}} {
		if err := s.SetExtraLanguages(bad); err == nil {
			t.Errorf("SetExtraLanguages(%v) = nil, want error", bad)
		}
	}
	if got := s.Languages(); len(got) != 3 {
		t.Fatalf("a refused list changed the store: %v", got)
	}
	if err := s.SetExtraLanguages(nil); err != nil || len(s.Languages()) != 1 {
		t.Fatalf("clear: %v %v", err, s.Languages())
	}
}
