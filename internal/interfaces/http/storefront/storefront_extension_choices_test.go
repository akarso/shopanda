package storefront

import (
	"context"
	"html/template"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	extensionapp "github.com/akarso/shopanda/internal/application/extension"
	domainext "github.com/akarso/shopanda/internal/domain/extension"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/domain/translation"
)

func choicesTestHandler(t *testing.T) *StorefrontHandler {
	t.Helper()
	reg := extensionapp.NewRegistry()
	if err := reg.Register(domainext.FieldDef{
		Code: "acme.gift.wrap", Label: "Wrap", Type: domainext.FieldTypeEnum,
		Scope: domainext.TargetCartItem, StorageMode: domainext.StorageStored,
		Validation: domainext.Validation{
			Options: []string{"red", "gold, matte"},
			OptionLabels: map[string]domainext.OptionLabel{
				"red": {Label: "Red", Labels: map[string]string{"pl": "Czerwony"}},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(domainext.FieldDef{
		Code: "acme.gift.message", Label: "Message", Type: domainext.FieldTypeString,
		Scope: domainext.TargetCartItem, StorageMode: domainext.StorageStored,
	}); err != nil {
		t.Fatal(err)
	}
	return &StorefrontHandler{extensions: extensionapp.NewValueService(reg, storefrontFormTestValueRepo{})}
}

func TestStorefrontCartExtensionFields_ChoicesInLanguage(t *testing.T) {
	h := choicesTestHandler(t)
	for lang, want := range map[string]string{"pl": "Czerwony", "pl-PL": "Czerwony", "en": "Red", "": "Red"} {
		fields := h.storefrontCartExtensionFields(lang)
		if len(fields) != 2 {
			t.Fatalf("fields = %+v", fields)
		}
		wantChoices := []StorefrontCartExtensionChoice{{Value: "red", Label: want}, {Value: "gold, matte", Label: "gold, matte"}}
		if !reflect.DeepEqual(fields[0].Choices, wantChoices) {
			t.Fatalf("lang %q choices = %+v", lang, fields[0].Choices)
		}
		if !reflect.DeepEqual(fields[0].Options, []string{"red", "gold, matte"}) {
			t.Fatalf("options = %+v (kept for older themes)", fields[0].Options)
		}
		if fields[1].Choices != nil {
			t.Fatalf("string field choices = %+v", fields[1].Choices)
		}
	}
}

func TestDefaultThemeBuyForm_ShowsChoiceLabels(t *testing.T) {
	h := choicesTestHandler(t)
	path := filepath.Join("..", "..", "..", "..", "themes", "default", "templates", "_product_buy_form.html")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tmpl, err := template.New("buy").Funcs(theme.SourceTextFuncs()).Funcs(template.FuncMap{
		"static_url": func(p string) string { return "/static/" + p },
	}).Parse(string(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var buf strings.Builder
	data := map[string]interface{}{
		"CartForm": &StorefrontCartFormData{Action: "/cart/add", VariantID: "v1", Quantity: 1, ExtensionFields: h.storefrontCartExtensionFields("pl")},
		"Product":  map[string]interface{}{},
		"Layout":   map[string]interface{}{},
	}
	if err := tmpl.Execute(&buf, data); err != nil {
		t.Fatalf("execute: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		`<option value="red">Czerwony</option>`,
		`<option value="gold, matte">gold, matte</option>`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("buy form missing %q:\n%s", want, out)
		}
	}
}

type orderLineLabelRepo struct {
	storefrontFormTestValueRepo
	value domainext.Value
}

func (r orderLineLabelRepo) ListByTargets(context.Context, domainext.TargetType, []string) ([]domainext.Value, error) {
	return []domainext.Value{r.value}, nil
}

// PR-1957: order lines on account and confirmation pages show the enum
// option label in the request language, else the store language.
func TestStorefrontOrderLineItems_EnumOptionLabel(t *testing.T) {
	reg := extensionapp.NewRegistry()
	if err := reg.Register(domainext.FieldDef{
		Code: "acme.gift.wrap", Label: "Wrap", Type: domainext.FieldTypeEnum,
		Scope: domainext.TargetOrderItem, StorageMode: domainext.StorageSnapshot,
		Validation: domainext.Validation{
			Options:      []string{"red"},
			OptionLabels: map[string]domainext.OptionLabel{"red": {Label: "Red", Labels: map[string]string{"pl": "Czerwony"}}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	red := "red"
	repo := orderLineLabelRepo{value: domainext.Value{
		FieldCode: "acme.gift.wrap", TargetType: domainext.TargetOrderItem, TargetID: "ord-1:var-1",
		Payload: domainext.ValuePayload{StringValue: &red},
	}}
	h := &StorefrontHandler{extensions: extensionapp.NewValueService(reg, repo)}
	item, err := order.NewItem("var-1", "SKU-1", "Widget", 1, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatal(err)
	}
	o, err := order.NewOrder("ord-1", "cust-1", "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		ctx  context.Context
		want string
	}{
		{translation.WithLanguage(context.Background(), "pl"), "Czerwony"},
		{store.WithStore(context.Background(), &store.Store{Language: "pl"}), "Czerwony"},
		{translation.WithLanguage(context.Background(), "en"), "Red"},
	} {
		items, err := h.storefrontOrderLineItems(c.ctx, &o)
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 1 || len(items[0].Extensions) != 1 || items[0].Extensions[0].Value != c.want {
			t.Fatalf("items = %+v, want %q", items, c.want)
		}
	}
}

// PR-1957b: cart page lines show an enum value's label.
func TestStorefrontExtensionDisplays_UsesValueLabel(t *testing.T) {
	got := storefrontExtensionDisplays(storefrontText{}, []cartItemExtensionResponse{
		{FieldCode: "acme.gift.wrap", Label: "Wrap", Type: "enum", Value: "red", ValueLabel: "Czerwony"},
		{FieldCode: "acme.gift.message", Type: "string", Value: "Hello"},
	})
	want := []StorefrontCartExtensionDisplay{{Label: "Wrap", Value: "Czerwony"}, {Label: "acme.gift.message", Value: "Hello"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("displays = %+v, want %+v", got, want)
	}
}
