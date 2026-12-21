package storefront_test

import (
	"context"
	"encoding/json"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/theme"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

// PR-1913g: order JSON says whether VAT is inside the line prices; the
// account order page labels that VAT "Including VAT".

func TestToOrderResponse_TaxIncludedFlag(t *testing.T) {
	for _, included := range []bool{true, false} {
		item, err := order.NewItem("v1", "SKU-1", "Item", 1, shared.MustNewMoney(12300, "PLN"))
		if err != nil {
			t.Fatal(err)
		}
		item.TaxIncluded = included
		if err := item.SetTax(shared.MustNewMoney(2300, "PLN")); err != nil {
			t.Fatal(err)
		}
		o, err := order.NewOrder("o1", "c1", "", "PLN", []order.Item{item})
		if err != nil {
			t.Fatal(err)
		}
		if err := o.SetTaxSnapshot("PL", shared.MustNewMoney(2300, "PLN")); err != nil {
			t.Fatal(err)
		}
		resp, err := storefront.ToOrderResponse(context.Background(), nil, &o)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(resp)
		var got map[string]interface{}
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if got["tax_included"] != included {
			t.Fatalf("tax_included = %v, want %v", got["tax_included"], included)
		}
		wantGrand := 14600.0
		if included {
			wantGrand = 12300
		}
		if got["grand_total"] != wantGrand {
			t.Fatalf("grand_total = %v, want %v", got["grand_total"], wantGrand)
		}
	}
}

func TestAccountOrderDetailTemplate_TaxIncludedLabel(t *testing.T) {
	root := findRepoRoot(t)
	rel := "themes/default/templates/account_order_detail.html"
	raw, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	src := `{{ define "_account_nav.html" }}{{ end }}` + "\n" + string(raw) + "\n{{ template \"content\" . }}\n"
	tmpl, err := template.New(filepath.Base(rel)).Funcs(theme.SourceTextFuncs()).Parse(src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	render := func(included bool) string {
		var buf strings.Builder
		if err := tmpl.ExecuteTemplate(&buf, "content", map[string]interface{}{
			"OrderID":     "ord-1",
			"TotalText":   "PLN 123.00",
			"TaxText":     "PLN 23.00",
			"TaxIncluded": included,
			"AccountNav":  map[string]string{},
		}); err != nil {
			t.Fatalf("execute: %v", err)
		}
		return buf.String()
	}
	if out := render(true); !strings.Contains(out, "<span>Including VAT</span>") {
		t.Fatalf("inclusive label missing: %s", out)
	}
	if out := render(false); !strings.Contains(out, "<span>Tax</span>") {
		t.Fatalf("exclusive label missing: %s", out)
	}
}
