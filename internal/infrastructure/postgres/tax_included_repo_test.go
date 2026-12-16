package postgres_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/invoice"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1913b (migration 158): a tax-inclusive order line keeps its flag and an
// invoice line keeps the VAT inside its price.
func TestTaxIncluded_OrderAndInvoiceLinesRoundTrip(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() { cleanupOrderAndInvoiceRows(db) })
	ctx := context.Background()

	orders, err := postgres.NewOrderRepo(db)
	if err != nil {
		t.Fatalf("NewOrderRepo: %v", err)
	}
	item, err := order.NewItem("var-1", "SKU-001", "Book", 1, shared.MustNewMoney(12300, "PLN"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	item.TaxIncluded = true
	if err := item.SetTax(shared.MustNewMoney(2300, "PLN")); err != nil {
		t.Fatalf("SetTax: %v", err)
	}
	o, err := order.NewOrder(id.New(), "cust-1", "", "PLN", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := orders.Save(ctx, &o); err != nil {
		t.Fatalf("Save order: %v", err)
	}
	got, err := orders.FindByID(ctx, o.ID)
	if err != nil || got == nil {
		t.Fatalf("FindByID: %v", err)
	}
	if line := got.Items()[0]; !line.TaxIncluded || got.TotalAmount.Amount() != 10000 {
		t.Fatalf("loaded line TaxIncluded=%v total=%d, want true / 10000", line.TaxIncluded, got.TotalAmount.Amount())
	}
	batch, err := orders.FindByIDs(ctx, []string{o.ID})
	if err != nil || batch[o.ID] == nil || !batch[o.ID].Items()[0].TaxIncluded {
		t.Fatalf("FindByIDs TaxIncluded lost: %v", err)
	}

	invoices, err := postgres.NewInvoiceRepo(db)
	if err != nil {
		t.Fatalf("NewInvoiceRepo: %v", err)
	}
	ii, err := invoice.NewItem("var-1", "SKU-001", "Book", 1, shared.MustNewMoney(12300, "PLN"))
	if err != nil {
		t.Fatalf("invoice NewItem: %v", err)
	}
	if err := ii.SetIncludedTax(shared.MustNewMoney(2300, "PLN")); err != nil {
		t.Fatalf("SetIncludedTax: %v", err)
	}
	inv, err := invoice.NewInvoice(id.New(), o.ID, "cust-1", "PLN", []invoice.Item{ii}, shared.MustNewMoney(2300, "PLN"))
	if err != nil {
		t.Fatalf("NewInvoice: %v", err)
	}
	if err := invoices.Save(ctx, &inv); err != nil {
		t.Fatalf("Save invoice: %v", err)
	}
	loaded, err := invoices.FindByID(ctx, inv.ID())
	if err != nil || loaded == nil {
		t.Fatalf("FindByID invoice: %v", err)
	}
	if line := loaded.Items()[0]; line.IncludedTax().Amount() != 2300 || loaded.SubtotalAmount().Amount() != 10000 {
		t.Fatalf("invoice line included VAT=%d subtotal=%d, want 2300 / 10000", line.IncludedTax().Amount(), loaded.SubtotalAmount().Amount())
	}
}
