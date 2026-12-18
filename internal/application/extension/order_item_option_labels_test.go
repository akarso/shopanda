package extension_test

import (
	"testing"

	extensionapp "github.com/akarso/shopanda/internal/application/extension"
	domainext "github.com/akarso/shopanda/internal/domain/extension"
)

func TestExtensionDisplayRows_EnumOptionLabels(t *testing.T) {
	reg := extensionapp.NewRegistry()
	if err := reg.Register(domainext.FieldDef{
		Code:        "acme.gift.wrap",
		Label:       "Wrap",
		Type:        domainext.FieldTypeEnum,
		Scope:       domainext.TargetOrderItem,
		StorageMode: domainext.StorageSnapshot,
		Validation: domainext.Validation{
			Options: []string{"red", "gold"},
			OptionLabels: map[string]domainext.OptionLabel{
				"red": {Label: "Red", Labels: map[string]string{"pl": "Czerwony"}},
			},
		},
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := reg.Register(domainext.FieldDef{
		Code:        "acme.gift.note",
		Label:       "Note",
		Type:        domainext.FieldTypeString,
		Scope:       domainext.TargetOrderItem,
		StorageMode: domainext.StorageSnapshot,
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	items := []extensionapp.APIValueItem{
		{FieldCode: "acme.gift.wrap", Label: "Wrap", Type: "enum", Value: "red"},
		{FieldCode: "acme.gift.note", Label: "Note", Type: "string", Value: "red"},
		{FieldCode: "acme.gone", Label: "Gone", Type: "enum", Value: "red"},
	}
	cases := []struct {
		lang string
		want string
	}{
		{"pl", "Czerwony"},
		{"pl-PL", "Czerwony"},
		{"en", "Red"},
		{"", "Red"},
	}
	for _, c := range cases {
		rows := extensionapp.ExtensionDisplayRows(reg, items, c.lang)
		if len(rows) != 3 || rows[0].Value != c.want || rows[1].Value != "red" || rows[2].Value != "red" {
			t.Fatalf("lang %q rows = %+v", c.lang, rows)
		}
	}
	gold := []extensionapp.APIValueItem{{FieldCode: "acme.gift.wrap", Label: "Wrap", Type: "enum", Value: "gold"}}
	if rows := extensionapp.ExtensionDisplayRows(reg, gold, "pl"); len(rows) != 1 || rows[0].Value != "gold" {
		t.Fatalf("unlabeled rows = %+v", rows)
	}
	if rows := extensionapp.ExtensionDisplayRows(nil, items[:1], "pl"); len(rows) != 1 || rows[0].Value != "red" {
		t.Fatalf("nil registry rows = %+v", rows)
	}
}
