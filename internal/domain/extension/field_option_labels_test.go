package extension_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/akarso/shopanda/internal/domain/extension"
)

func enumDef(labels map[string]extension.OptionLabel) extension.FieldDef {
	return extension.FieldDef{
		Code:        "acme.gift.wrap",
		Label:       "Wrap",
		Type:        extension.FieldTypeEnum,
		Scope:       extension.TargetCartItem,
		StorageMode: extension.StorageStored,
		Validation: extension.Validation{
			Options:      []string{"red", "gold, matte", "none"},
			OptionLabels: labels,
		},
	}
}

func TestValidation_OptionText(t *testing.T) {
	v := extension.Validation{
		Options: []string{"red", "gold", "none"},
		OptionLabels: map[string]extension.OptionLabel{
			"red":  {Label: "Red", Labels: map[string]string{"pl": "Czerwony"}},
			"gold": {Labels: map[string]string{"pl": "Złoty"}},
		},
	}
	cases := []struct{ value, lang, want string }{
		{"red", "pl", "Czerwony"},
		{"red", "pl-PL", "Czerwony"},
		{"red", "en", "Red"},
		{"red", "", "Red"},
		{"gold", "pl", "Złoty"},
		{"gold", "en", "gold"},
		{"none", "pl", "none"},
		{"other", "pl", "other"},
	}
	for _, c := range cases {
		if got := v.OptionText(c.value, c.lang); got != c.want {
			t.Errorf("OptionText(%q, %q) = %q, want %q", c.value, c.lang, got, c.want)
		}
	}
}

func TestNewExtensionField_NormalizesOptionLabels(t *testing.T) {
	field, err := extension.NewExtensionField(enumDef(map[string]extension.OptionLabel{
		"red":         {Label: " Red ", Labels: map[string]string{" pl ": " Czerwony ", "de": " ", "": "x"}},
		"gold, matte": {Label: "gold, matte"},
		"none":        {Label: " ", Labels: map[string]string{"pl": ""}},
		"blue":        {Label: "Blue"},
	}))
	if err != nil {
		t.Fatalf("NewExtensionField: %v", err)
	}
	want := map[string]extension.OptionLabel{
		"red": {Label: "Red", Labels: map[string]string{"pl": "Czerwony"}},
	}
	if !reflect.DeepEqual(field.Validation.OptionLabels, want) {
		t.Fatalf("OptionLabels = %#v, want %#v", field.Validation.OptionLabels, want)
	}
}

func TestNewExtensionField_OptionLabelsOnlyText(t *testing.T) {
	field, err := extension.NewExtensionField(enumDef(map[string]extension.OptionLabel{
		"none": {Labels: map[string]string{"pl": "Brak"}},
	}))
	if err != nil {
		t.Fatalf("NewExtensionField: %v", err)
	}
	want := map[string]extension.OptionLabel{"none": {Labels: map[string]string{"pl": "Brak"}}}
	if !reflect.DeepEqual(field.Validation.OptionLabels, want) {
		t.Fatalf("OptionLabels = %#v", field.Validation.OptionLabels)
	}
	field, err = extension.NewExtensionField(enumDef(map[string]extension.OptionLabel{"none": {Label: "None"}}))
	if err != nil {
		t.Fatalf("NewExtensionField: %v", err)
	}
	if got := field.Validation.OptionLabels["none"]; got.Label != "None" || got.Labels != nil {
		t.Fatalf("label only = %#v", got)
	}
}

func TestNewExtensionField_OptionLabelsDroppedWhenEmptyOrNotEnum(t *testing.T) {
	field, err := extension.NewExtensionField(enumDef(map[string]extension.OptionLabel{"blue": {Label: "Blue"}}))
	if err != nil {
		t.Fatalf("NewExtensionField: %v", err)
	}
	if field.Validation.OptionLabels != nil {
		t.Fatalf("unknown value kept: %#v", field.Validation.OptionLabels)
	}
	def := validProductFieldDef()
	def.Type = extension.FieldTypeString
	def.Validation.OptionLabels = map[string]extension.OptionLabel{"x": {Label: "X"}}
	def.Validation.Options = []string{"x"}
	field, err = extension.NewExtensionField(def)
	if err != nil {
		t.Fatalf("NewExtensionField: %v", err)
	}
	if field.Validation.OptionLabels != nil {
		t.Fatalf("non-enum kept labels: %#v", field.Validation.OptionLabels)
	}
}

func TestNewExtensionField_OptionLabelsNotShared(t *testing.T) {
	in := map[string]extension.OptionLabel{"red": {Label: "Red", Labels: map[string]string{"pl": "Czerwony"}}}
	field, err := extension.NewExtensionField(enumDef(in))
	if err != nil {
		t.Fatalf("NewExtensionField: %v", err)
	}
	in["red"].Labels["pl"] = "changed"
	if got := field.Validation.OptionText("red", "pl"); got != "Czerwony" {
		t.Fatalf("labels shared with the caller: %q", got)
	}
}

func TestValidation_OptionLabelsJSONRoundTrip(t *testing.T) {
	field, err := extension.NewExtensionField(enumDef(map[string]extension.OptionLabel{
		"red": {Label: "Red", Labels: map[string]string{"pl": "Czerwony"}},
	}))
	if err != nil {
		t.Fatalf("NewExtensionField: %v", err)
	}
	raw, err := json.Marshal(field)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var back extension.ExtensionField
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !reflect.DeepEqual(back.Validation, field.Validation) {
		t.Fatalf("round trip = %#v, want %#v", back.Validation, field.Validation)
	}
	plain, _ := json.Marshal(extension.EnumOptions("a"))
	if string(plain) != `{"options":["a"]}` {
		t.Fatalf("no labels JSON = %s", plain)
	}
}
