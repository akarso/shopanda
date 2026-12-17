package storefront

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/domain/translation"
)

// PR-1948: shoppers see option labels in the request language; URLs keep values.
var genreAttr = catalog.Attribute{
	Code: "genre", Label: "Genre", Type: catalog.AttributeTypeSelect,
	Options: []catalog.AttributeOption{
		{Value: "books, magazines", Label: "Books and magazines", Labels: map[string]string{"pl": "Książki i czasopisma"}},
		{Value: "film", Label: "Film"},
		{Value: "vinyl"},
	},
}

func TestStorefrontProductProperties_OptionLabels(t *testing.T) {
	attrs := map[string]interface{}{"genre": "books, magazines", "note": "film"}
	defs := []catalog.Attribute{genreAttr, {Code: "note", Label: "Note", Type: catalog.AttributeTypeText, Options: genreAttr.Options}}
	cases := []struct{ lang, want string }{
		{"pl", "Książki i czasopisma"},
		{"de", "Books and magazines"},
	}
	for _, c := range cases {
		tx := storefrontText{ctx: translation.WithLanguage(context.Background(), c.lang)}
		got := storefrontProductProperties(tx, attrs, defs)
		if len(got) != 2 || got[0].Value != c.want {
			t.Fatalf("%s: rows = %+v, want %q", c.lang, got, c.want)
		}
		if got[1].Value != "film" {
			t.Fatalf("%s: text attribute mapped through options: %+v", c.lang, got[1])
		}
	}
	got := storefrontProductProperties(storefrontText{}, map[string]interface{}{"genre": "books, magazines"}, defs)
	if len(got) != 1 || got[0].Value != "Books and magazines" {
		t.Fatalf("no request language = %+v, want default label", got)
	}
	got = storefrontProductProperties(storefrontText{}, map[string]interface{}{"genre": "vinyl"}, defs)
	if len(got) != 1 || got[0].Value != "vinyl" {
		t.Fatalf("no label = %+v, want value", got)
	}
	got = storefrontProductProperties(storefrontText{}, map[string]interface{}{"genre": "cassette"}, defs)
	if len(got) != 1 || got[0].Value != "cassette" {
		t.Fatalf("unknown value = %+v", got)
	}
}

func TestStorefrontAttributeFilterGroups_OptionLabels(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/search?q=x", nil)
	r = r.WithContext(translation.WithLanguage(r.Context(), "pl"))
	params := storefrontListingParams{Query: "x", AttributeFilters: map[string]string{"genre": "film"}}
	facets := map[string][]search.FacetValue{"genre": {
		{Value: "books, magazines", Count: 3},
		{Value: "film", Count: 2},
		{Value: "vinyl", Count: 1},
	}}
	groups := storefrontAttributeFilterGroups(r, params, facets, []catalog.Attribute{genreAttr}, nil)
	if len(groups) != 1 || len(groups[0].Values) != 3 {
		t.Fatalf("groups = %+v", groups)
	}
	vals := groups[0].Values
	if vals[0].Label != "Książki i czasopisma" || vals[1].Label != "Film" || vals[2].Label != "vinyl" {
		t.Fatalf("labels = %q, %q, %q", vals[0].Label, vals[1].Label, vals[2].Label)
	}
	if !strings.Contains(vals[0].URL, "attr_genre=books%2C+magazines") {
		t.Fatalf("url = %q, want the value", vals[0].URL)
	}
	if !vals[1].Selected || vals[0].Selected {
		t.Fatalf("selected = %v, %v", vals[0].Selected, vals[1].Selected)
	}
}
