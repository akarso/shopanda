package catalog_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
)

func TestAttributeOption_UnmarshalOldAndNewShape(t *testing.T) {
	var opts []catalog.AttributeOption
	raw := `["red", {"value": "books, magazines", "label": "Books", "labels": {"pl": "Książki"}}]`
	if err := json.Unmarshal([]byte(raw), &opts); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	want := []catalog.AttributeOption{
		{Value: "red"},
		{Value: "books, magazines", Label: "Books", Labels: map[string]string{"pl": "Książki"}},
	}
	if !reflect.DeepEqual(opts, want) {
		t.Fatalf("opts = %+v, want %+v", opts, want)
	}
	out, err := json.Marshal(opts)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if got := string(out); got != `[{"value":"red"},{"value":"books, magazines","label":"Books","labels":{"pl":"Książki"}}]` {
		t.Fatalf("marshal = %s", got)
	}
}

func TestAttributeOption_UnmarshalRejectsOtherJSON(t *testing.T) {
	var o catalog.AttributeOption
	if err := json.Unmarshal([]byte(`12`), &o); err == nil {
		t.Fatal("number accepted as option")
	}
}

func TestAttributeOption_DisplayLabel(t *testing.T) {
	o := catalog.AttributeOption{Value: "red", Label: "Red", Labels: map[string]string{"pl": "Czerwony", "de-AT": "Rot (AT)", "fr": ""}}
	cases := []struct{ lang, want string }{
		{"pl", "Czerwony"},
		{"PL", "Czerwony"},
		{" pl ", "Czerwony"},
		{"pl-PL", "Czerwony"},
		{"PL-PL", "Czerwony"},
		{"DE-at", "Rot (AT)"},
		{"de-AT", "Rot (AT)"},
		{"de", "Red"},
		{"fr", "Red"},
		{"", "Red"},
		{"en", "Red"},
	}
	for _, c := range cases {
		if got := o.DisplayLabel(c.lang); got != c.want {
			t.Errorf("DisplayLabel(%q) = %q, want %q", c.lang, got, c.want)
		}
	}
	if got := (catalog.AttributeOption{Value: "red"}).DisplayLabel("pl"); got != "red" {
		t.Errorf("no labels = %q, want value", got)
	}
	exact := catalog.AttributeOption{Value: "v", Labels: map[string]string{"pl": "base", "pl-PL": "exact"}}
	for i := 0; i < 20; i++ {
		if got := exact.DisplayLabel("pl-PL"); got != "exact" {
			t.Fatalf("exact language = %q, want exact", got)
		}
	}
}

func TestAttribute_OptionLabelAndValues(t *testing.T) {
	a := catalog.Attribute{Code: "c", Type: catalog.AttributeTypeSelect, Options: []catalog.AttributeOption{
		{Value: "a, b", Label: "A and B"},
		{Value: "x", Labels: map[string]string{"pl": "Iks"}},
	}}
	if got := a.OptionLabel("a, b", "pl"); got != "A and B" {
		t.Errorf("label = %q", got)
	}
	if got := a.OptionLabel("x", "pl"); got != "Iks" {
		t.Errorf("pl label = %q", got)
	}
	if got := a.OptionLabel("gone", "pl"); got != "gone" {
		t.Errorf("unknown value = %q, want value", got)
	}
	if got := a.OptionValues(); !reflect.DeepEqual(got, []string{"a, b", "x"}) {
		t.Errorf("values = %v", got)
	}
	if err := a.Validate("a, b"); err != nil {
		t.Errorf("value with comma refused: %v", err)
	}
	if err := a.Validate("a"); err == nil {
		t.Error("part of a value accepted")
	}
	if err := a.Validate("A and B"); err == nil {
		t.Error("label accepted as value")
	}
}

func TestNormalizeAttributeOptions(t *testing.T) {
	if got := catalog.NormalizeAttributeOptions(nil); got != nil {
		t.Fatalf("nil = %v", got)
	}
	got := catalog.NormalizeAttributeOptions([]catalog.AttributeOption{
		{Value: "  red , dark ", Label: " Red ", Labels: map[string]string{" pl ": " Czerwony ", "de": " ", " ": "x"}},
		{Value: "  ", Label: "dropped"},
		{Value: "blue", Label: " blue "},
		{Value: "green", Labels: map[string]string{"pl": ""}},
	})
	want := []catalog.AttributeOption{
		{Value: "red , dark", Label: "Red", Labels: map[string]string{"pl": "Czerwony"}},
		{Value: "blue"},
		{Value: "green"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("normalized = %#v, want %#v", got, want)
	}
	if empty := catalog.NormalizeAttributeOptions([]catalog.AttributeOption{}); empty == nil || len(empty) != 0 {
		t.Fatalf("empty = %#v, want empty non-nil", empty)
	}
}

func TestValidateAttributeOptions(t *testing.T) {
	max := strings.Repeat("ą", catalog.MaxAttributeOptionLabelLen)
	over := max + "a"
	ok := []catalog.AttributeOption{{Value: "a, b"}, {Value: max, Label: max, Labels: map[string]string{"pl": max}}}
	if err := catalog.ValidateAttributeOptions(ok); err != nil {
		t.Fatalf("valid options refused: %v", err)
	}
	bad := map[string][]catalog.AttributeOption{
		"used twice":             {{Value: "a"}, {Value: "b"}, {Value: "a"}},
		"option value is longer": {{Value: over}},
		"\"a\" label is longer":  {{Value: "a", Label: over}},
		"label for pl":           {{Value: "a", Labels: map[string]string{"pl": over}}},
	}
	for want, opts := range bad {
		err := catalog.ValidateAttributeOptions(opts)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v", want, err)
		}
	}
}

func TestAttributeRegistry_DeepCopiesOptionLabels(t *testing.T) {
	reg := catalog.NewAttributeRegistry()
	a, _ := catalog.NewAttribute("color", "Color", catalog.AttributeTypeSelect)
	a.Options = []catalog.AttributeOption{{Value: "red", Labels: map[string]string{"pl": "Czerwony"}}, {Value: "blue"}}
	reg.RegisterAttribute(a)
	a.Options[0].Labels["pl"] = "changed after register"
	got, _ := reg.Attribute("color")
	got.Options[0].Labels["pl"] = "changed copy"
	again, _ := reg.Attribute("color")
	if again.Options[0].Labels["pl"] != "Czerwony" {
		t.Fatalf("labels shared: %q", again.Options[0].Labels["pl"])
	}
	if again.Options[1].Labels != nil {
		t.Fatalf("nil labels became %v", again.Options[1].Labels)
	}
}

func TestResolveOptionLanguages(t *testing.T) {
	prev := []catalog.AttributeOption{{Value: "a", Labels: map[string]string{"en-GB": "old"}}, {Value: "b", Labels: map[string]string{"fr": "x"}}}
	opts := []catalog.AttributeOption{
		{Value: "a", Labels: map[string]string{"PL": "P", "EN-gb": "new"}},
		{Value: "c"},
	}
	if err := catalog.ResolveOptionLanguages(opts, []string{"pl", "de"}, prev); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if !reflect.DeepEqual(opts[0].Labels, map[string]string{"pl": "P", "en-GB": "new"}) || opts[1].Labels != nil {
		t.Fatalf("opts = %#v", opts)
	}
	bad := []catalog.AttributeOption{{Value: "a", Labels: map[string]string{"fr": "x"}}}
	err := catalog.ResolveOptionLanguages(bad, []string{"pl"}, prev)
	if err == nil || err.Error() != `option "a" has a label for "fr", which no store offers` {
		t.Fatalf("err = %v", err)
	}
	one := []catalog.AttributeOption{{Value: "x"}, {Value: "y", Labels: map[string]string{"pl": "Y"}}}
	if catalog.AttributeOptionsHaveLanguageLabels(opts[1:]) || !catalog.AttributeOptionsHaveLanguageLabels(one) {
		t.Fatal("AttributeOptionsHaveLanguageLabels")
	}
}
