package postgres_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/akarso/shopanda/internal/domain/invoice"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// cleanupOrderAndInvoiceRows removes rows left behind by seedOrderForInvoice
// and seedInvoiceForCreditNote (credit_note_repo_test.go), in FK-safe order
// (children before parents: credit notes -> invoices -> orders). Shared by
// invoice_repo_test.go and credit_note_repo_test.go so the two seed helpers
// and their cleanup can't drift out of sync.
func cleanupOrderAndInvoiceRows(db *sql.DB) {
	db.Exec("DELETE FROM credit_note_items")
	db.Exec("DELETE FROM credit_notes")
	db.Exec("DELETE FROM invoice_items")
	db.Exec("DELETE FROM invoices")
	db.Exec("DELETE FROM order_items")
	db.Exec("DELETE FROM orders")
}

// seedOrderForInvoice inserts a minimal order (invoices.order_id FKs to it,
// UNIQUE) and returns its ID.
func seedOrderForInvoice(t *testing.T, db *sql.DB) string {
	t.Helper()
	repo, err := postgres.NewOrderRepo(db)
	if err != nil {
		t.Fatalf("NewOrderRepo: %v", err)
	}
	o := mustNewOrder(t, id.New(), "USD")
	if err := repo.Save(context.Background(), &o); err != nil {
		t.Fatalf("seed order: %v", err)
	}
	return o.ID
}

func mustNewInvoice(t *testing.T, orderID string) invoice.Invoice {
	t.Helper()
	price := shared.MustNewMoney(1000, "USD")
	tax := shared.MustNewMoney(100, "USD")
	item, err := invoice.NewItem(id.New(), "SKU-1", "Widget", 1, price)
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	inv, err := invoice.NewInvoice(id.New(), orderID, id.New(), "USD", []invoice.Item{item}, tax)
	if err != nil {
		t.Fatalf("NewInvoice: %v", err)
	}
	return inv
}

func TestInvoiceRepo_NilDB(t *testing.T) {
	_, err := postgres.NewInvoiceRepo(nil)
	if err == nil {
		t.Fatal("expected error for nil db")
	}
}

func TestInvoiceRepo_SaveAndFindByID(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() { cleanupOrderAndInvoiceRows(db) })

	repo, err := postgres.NewInvoiceRepo(db)
	if err != nil {
		t.Fatalf("NewInvoiceRepo: %v", err)
	}
	ctx := context.Background()

	inv := mustNewInvoice(t, seedOrderForInvoice(t, db))
	if err := repo.Save(ctx, &inv); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if inv.InvoiceNumber() == 0 {
		t.Fatal("expected invoice number to be assigned by DB")
	}

	got, err := repo.FindByID(ctx, inv.ID())
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got == nil {
		t.Fatal("FindByID returned nil")
	}
	if got.ID() != inv.ID() {
		t.Errorf("ID: got %q, want %q", got.ID(), inv.ID())
	}
	if got.OrderID() != inv.OrderID() {
		t.Errorf("OrderID: got %q, want %q", got.OrderID(), inv.OrderID())
	}
	if got.CustomerID() != inv.CustomerID() {
		t.Errorf("CustomerID: got %q, want %q", got.CustomerID(), inv.CustomerID())
	}
	if got.Currency() != "USD" {
		t.Errorf("Currency: got %q, want %q", got.Currency(), "USD")
	}
	if got.InvoiceNumber() != inv.InvoiceNumber() {
		t.Errorf("InvoiceNumber: got %d, want %d", got.InvoiceNumber(), inv.InvoiceNumber())
	}
	if len(got.Items()) != 1 {
		t.Fatalf("Items: got %d, want 1", len(got.Items()))
	}
	if got.Items()[0].SKU != "SKU-1" {
		t.Errorf("Item SKU: got %q, want %q", got.Items()[0].SKU, "SKU-1")
	}
}

func TestInvoiceRepo_FindByOrderID(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() { cleanupOrderAndInvoiceRows(db) })

	repo, err := postgres.NewInvoiceRepo(db)
	if err != nil {
		t.Fatalf("NewInvoiceRepo: %v", err)
	}
	ctx := context.Background()

	orderID := seedOrderForInvoice(t, db)
	inv := mustNewInvoice(t, orderID)
	if err := repo.Save(ctx, &inv); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.FindByOrderID(ctx, orderID)
	if err != nil {
		t.Fatalf("FindByOrderID: %v", err)
	}
	if got == nil {
		t.Fatal("FindByOrderID returned nil")
	}
	if got.ID() != inv.ID() {
		t.Errorf("ID: got %q, want %q", got.ID(), inv.ID())
	}
	if len(got.Items()) != 1 {
		t.Fatalf("Items: got %d, want 1", len(got.Items()))
	}
}

func TestInvoiceRepo_FindByID_NotFound(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)

	repo, err := postgres.NewInvoiceRepo(db)
	if err != nil {
		t.Fatalf("NewInvoiceRepo: %v", err)
	}
	ctx := context.Background()

	got, err := repo.FindByID(ctx, id.New())
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got != nil {
		t.Fatal("expected nil for non-existent invoice")
	}
}

func TestInvoiceRepo_FindByID_EmptyID(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)

	repo, err := postgres.NewInvoiceRepo(db)
	if err != nil {
		t.Fatalf("NewInvoiceRepo: %v", err)
	}
	ctx := context.Background()

	_, err = repo.FindByID(ctx, "")
	if err == nil {
		t.Fatal("expected error for empty id")
	}
}

func TestInvoiceRepo_FindByOrderID_EmptyID(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)

	repo, err := postgres.NewInvoiceRepo(db)
	if err != nil {
		t.Fatalf("NewInvoiceRepo: %v", err)
	}
	ctx := context.Background()

	_, err = repo.FindByOrderID(ctx, "")
	if err == nil {
		t.Fatal("expected error for empty order id")
	}
}

func TestInvoiceRepo_Save_Nil(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)

	repo, err := postgres.NewInvoiceRepo(db)
	if err != nil {
		t.Fatalf("NewInvoiceRepo: %v", err)
	}
	ctx := context.Background()

	if err := repo.Save(ctx, nil); err == nil {
		t.Fatal("expected error for nil invoice")
	}
}

func TestInvoiceRepo_MultipleItems(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() { cleanupOrderAndInvoiceRows(db) })

	repo, err := postgres.NewInvoiceRepo(db)
	if err != nil {
		t.Fatalf("NewInvoiceRepo: %v", err)
	}
	ctx := context.Background()

	price1 := shared.MustNewMoney(500, "USD")
	price2 := shared.MustNewMoney(2000, "USD")
	tax := shared.MustNewMoney(250, "USD")
	item1, err := invoice.NewItem(id.New(), "SKU-A", "Item A", 2, price1)
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	item2, err := invoice.NewItem(id.New(), "SKU-B", "Item B", 1, price2)
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	inv, err := invoice.NewInvoice(id.New(), seedOrderForInvoice(t, db), id.New(), "USD",
		[]invoice.Item{item1, item2}, tax)
	if err != nil {
		t.Fatalf("NewInvoice: %v", err)
	}

	if err := repo.Save(ctx, &inv); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.FindByID(ctx, inv.ID())
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got == nil {
		t.Fatal("FindByID returned nil")
	}
	if len(got.Items()) != 2 {
		t.Fatalf("Items: got %d, want 2", len(got.Items()))
	}
}

func TestInvoiceRepo_SellerSnapshotRoundTrip(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() { cleanupOrderAndInvoiceRows(db) })

	repo, err := postgres.NewInvoiceRepo(db)
	if err != nil {
		t.Fatalf("NewInvoiceRepo: %v", err)
	}
	ctx := context.Background()

	inv := mustNewInvoice(t, seedOrderForInvoice(t, db))
	// Persist raw (including newline) the way a pre-sanitize row might look;
	// issue path sanitizes via SetSellerSnapshot before Save.
	inv.SetSellerSnapshotFromDB(invoice.SellerBlock{
		LegalName:    "Spółka\nŁódź",
		AddressLines: []string{"Ul. Świętokrzyska 1"},
		TaxIDs:       []invoice.SellerTaxLine{{Label: "NIP", Value: "5252344022"}},
	})
	inv.SetFormatLocale("pl-PL")     // PR-2202
	inv.SetTimeZone("Europe/Warsaw") // PR-2211
	inv.SetLabelLanguage("pl")       // PR-2237b
	if err := repo.Save(ctx, &inv); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.FindByID(ctx, inv.ID())
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got == nil {
		t.Fatal("FindByID returned nil")
	}
	if got.FormatLocale() != "pl-PL" {
		t.Errorf("FormatLocale = %q, want pl-PL", got.FormatLocale())
	}
	if got.TimeZone() != "Europe/Warsaw" {
		t.Errorf("TimeZone = %q, want Europe/Warsaw", got.TimeZone())
	}
	if got.LabelLanguage() != "pl" {
		t.Errorf("LabelLanguage = %q, want pl", got.LabelLanguage())
	}
	seller := got.Seller()
	if seller.LegalName != "Spółka\nŁódź" {
		t.Errorf("LegalName = %q, want newline preserved in JSONB", seller.LegalName)
	}
	if len(seller.AddressLines) != 1 || seller.AddressLines[0] != "Ul. Świętokrzyska 1" {
		t.Errorf("AddressLines = %#v", seller.AddressLines)
	}
	if len(seller.TaxIDs) != 1 || seller.TaxIDs[0].Value != "5252344022" {
		t.Errorf("TaxIDs = %#v", seller.TaxIDs)
	}

	if err := repo.Delete(ctx, inv.ID()); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	gone, err := repo.FindByID(ctx, inv.ID())
	if err != nil {
		t.Fatalf("FindByID after delete: %v", err)
	}
	if gone != nil {
		t.Fatal("expected nil after Delete")
	}
}
