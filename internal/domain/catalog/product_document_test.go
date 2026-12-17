package catalog

import (
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/platform/apperror"
)

func TestNormalizeProductDocuments(t *testing.T) {
	got, err := NormalizeProductDocuments([]ProductDocument{
		{AssetID: " a1 ", Title: "  Manual ", Titles: map[string]string{" pl ": " Instrukcja ", "pt-br": "Manual BR", "de": "  "}},
		{AssetID: "  "},
		{AssetID: "a2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].AssetID != "a1" || got[0].Title != "Manual" || got[1].AssetID != "a2" || got[1].Title != "" {
		t.Fatalf("got %+v", got)
	}
	if len(got[0].Titles) != 2 || got[0].Titles["pl"] != "Instrukcja" || got[0].Titles["pt-BR"] != "Manual BR" {
		t.Fatalf("titles %+v", got[0].Titles)
	}
	if got[1].Titles == nil || len(got[1].Titles) != 0 {
		t.Fatalf("empty titles = %#v, want empty map", got[1].Titles)
	}
	if out, err := NormalizeProductDocuments(nil); err != nil || out == nil || len(out) != 0 {
		t.Fatalf("nil = %#v, %v", out, err)
	}
}

func TestNormalizeProductDocuments_Refused(t *testing.T) {
	long := strings.Repeat("ą", MaxProductDocumentTitle+1)
	many := make([]ProductDocument, MaxProductDocuments+1)
	for i := range many {
		many[i] = ProductDocument{AssetID: string(rune('a' + i))}
	}
	langs := map[string]string{}
	for _, l := range []string{"aa", "ab", "af", "ak", "am", "an", "ar", "as", "av", "ay", "az", "ba", "be", "bg", "bi", "bm", "bn", "bo", "br", "bs", "ca", "ce", "ch", "co", "cr", "cs", "cu", "cv", "cy", "da", "de", "dv", "dz", "ee", "el", "en", "eo", "es", "et", "eu", "fa", "ff", "fi", "fj", "fo", "fr", "fy", "ga", "gd", "gl", "gn"} {
		langs[l] = "t"
	}
	for _, c := range []struct {
		name string
		docs []ProductDocument
		want string
	}{
		{"twice", []ProductDocument{{AssetID: "a"}, {AssetID: " a "}}, "a file is listed twice: a"},
		{"long title", []ProductDocument{{AssetID: "a", Title: long}}, "at most 200 characters"},
		{"long language title", []ProductDocument{{AssetID: "a", Titles: map[string]string{"pl": long}}}, "at most 200 characters"},
		{"bad tag", []ProductDocument{{AssetID: "a", Titles: map[string]string{"not a tag!": "x"}}}, `"not a tag!" is not a valid language tag`},
		{"same tag twice", []ProductDocument{{AssetID: "a", Titles: map[string]string{"pt-br": "x", "pt-BR": "y"}}}, `"pt-BR" is given twice`},
		{"too many languages", []ProductDocument{{AssetID: "a", Titles: langs}}, "at most 50 languages"},
		{"too many", many, "at most 20 documents per product"},
	} {
		_, err := NormalizeProductDocuments(c.docs)
		if err == nil || !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
	exact := strings.Repeat("ą", MaxProductDocumentTitle)
	if _, err := NormalizeProductDocuments([]ProductDocument{{AssetID: "a", Title: exact}}); err != nil {
		t.Errorf("200 characters: %v", err)
	}
	if _, err := NormalizeProductDocuments(many[:MaxProductDocuments]); err != nil {
		t.Errorf("20 documents: %v", err)
	}
	delete(langs, "gn")
	if _, err := NormalizeProductDocuments([]ProductDocument{{AssetID: "a", Titles: langs}}); err != nil {
		t.Errorf("50 languages: %v", err)
	}
}

func TestProductDocument_TitleFor(t *testing.T) {
	d := ProductDocument{Title: "Manual", Titles: map[string]string{"pl": "Instrukcja", "pt": "Manual PT", "pt-BR": "Manual BR"}}
	for lang, want := range map[string]string{
		"pl":    "Instrukcja",
		"pt-BR": "Manual BR",
		"pt-PT": "Manual PT",
		"de":    "Manual",
		"de-AT": "Manual",
		"":      "Manual",
		"-x":    "Manual",
	} {
		if got := d.TitleFor(lang); got != want {
			t.Errorf("TitleFor(%q) = %q, want %q", lang, got, want)
		}
	}
	if got := (ProductDocument{}).TitleFor("pl"); got != "" {
		t.Errorf("no titles = %q", got)
	}
}
