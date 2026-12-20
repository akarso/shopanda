package translation_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/translation"
)

func TestLabelFor(t *testing.T) {
	labels := map[string]string{"pl": "Czerwony", "pt-BR": "Vermelho", "de": ""}
	cases := []struct {
		lang string
		want string
		ok   bool
	}{
		{"pl", "Czerwony", true},
		{" PL ", "Czerwony", true},
		{"pl-PL", "Czerwony", true},
		{"pt-br", "Vermelho", true},
		{"pt", "", false},
		{"de", "", false},
		{"en", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := translation.LabelFor(labels, c.lang)
		if got != c.want || ok != c.ok {
			t.Errorf("LabelFor(%q) = %q, %v; want %q, %v", c.lang, got, ok, c.want, c.ok)
		}
	}
	if got, ok := translation.LabelFor(nil, "pl"); got != "" || ok {
		t.Errorf("LabelFor(nil) = %q, %v", got, ok)
	}
}

func TestLabelFor_ExactBeatsBase(t *testing.T) {
	labels := map[string]string{"pt": "Base", "pt-BR": "Exact"}
	for i := 0; i < 20; i++ { // map order varies
		if got, _ := translation.LabelFor(labels, "pt-BR"); got != "Exact" {
			t.Fatalf("LabelFor(pt-BR) = %q", got)
		}
	}
	if got, _ := translation.LabelFor(labels, "pt-PT"); got != "Base" {
		t.Fatalf("LabelFor(pt-PT) = %q", got)
	}
}
