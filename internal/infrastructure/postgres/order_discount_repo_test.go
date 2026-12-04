package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/invoice"
	"github.com/akarso/shopanda/internal/domain/order"
	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1917 (migration 131): line discounts, the order discount total, invoice
// line discounts and return refund amounts persist.

// mustNewDiscountedOrder: 2 × 1000 with a 200 line discount (net 1800).
func mustNewDiscountedOrder(t *testing.T) order.Order {
	t.Helper()
	item, err := order.NewItem("var-1", "SKU-001", "Test Product", 2, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	if err := item.SetDiscount(shared.MustNewMoney(200, "EUR")); err != nil {
		t.Fatalf("SetDiscount: %v", err)
	}
	o, err := order.NewOrder(id.New(), "cust-1", "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	return o
}

func TestOrderRepo_DiscountRoundTrip(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM order_items")
		db.Exec("DELETE FROM orders")
	})
	repo, err := postgres.NewOrderRepo(db)
	if err != nil {
		t.Fatalf("NewOrderRepo: %v", err)
	}
	ctx := context.Background()

	o := mustNewDiscountedOrder(t)
	if err := o.SetShipping(shared.MustNewMoney(500, "EUR"), shared.MustNewMoney(115, "EUR")); err != nil {
		t.Fatalf("SetShipping: %v", err)
	}
	if err := o.SetTaxSnapshot("DE", shared.MustNewMoney(529, "EUR")); err != nil {
		t.Fatalf("SetTaxSnapshot: %v", err)
	}
	if err := o.ApplyStoreCredit(shared.MustNewMoney(2300, "EUR")); err != nil {
		t.Fatalf("ApplyStoreCredit: %v", err)
	}
	if err := repo.Save(ctx, &o); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.FindByID(ctx, o.ID)
	if err != nil || got == nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.TotalAmount.Amount() != 1800 || got.DiscountAmount.Amount() != 200 {
		t.Fatalf("total=%d discount=%d, want 1800/200", got.TotalAmount.Amount(), got.DiscountAmount.Amount())
	}
	items := got.Items()
	if len(items) != 1 || items[0].UnitPrice.Amount() != 1000 || items[0].Discount().Amount() != 200 {
		t.Fatalf("items = %+v, want unit 1000 discount 200", items)
	}
	var lineDiscount, orderDiscount int64
	if err := db.QueryRowContext(ctx, `SELECT discount_amount FROM order_items WHERE order_id = $1`, o.ID).Scan(&lineDiscount); err != nil {
		t.Fatalf("read line discount: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT discount_amount FROM orders WHERE id = $1`, o.ID).Scan(&orderDiscount); err != nil {
		t.Fatalf("read order discount: %v", err)
	}
	if lineDiscount != 200 || orderDiscount != 200 {
		t.Fatalf("columns line=%d order=%d, want 200/200", lineDiscount, orderDiscount)
	}
	pay, err := got.PayableAmount()
	if err != nil || pay.Amount() != 1800+500+529-2300 {
		t.Fatalf("payable = %d (%v), want 529", pay.Amount(), err)
	}

	// Batch load (FindByIDs) reads the discount too.
	byID, err := repo.FindByIDs(ctx, []string{o.ID})
	if err != nil || byID[o.ID] == nil || byID[o.ID].Items()[0].Discount().Amount() != 200 {
		t.Fatalf("FindByIDs discount: %v %+v", err, byID[o.ID])
	}

	// OSS base is net goods + shipping.
	if _, err := db.ExecContext(ctx, `UPDATE orders SET status = 'paid' WHERE id = $1`, o.ID); err != nil {
		t.Fatalf("mark paid: %v", err)
	}
	rows, err := repo.ListPaidTaxSnapshots(ctx, o.CreatedAt.Add(-time.Hour), o.CreatedAt.Add(time.Hour))
	if err != nil {
		t.Fatalf("ListPaidTaxSnapshots: %v", err)
	}
	if len(rows) != 1 || rows[0].SubtotalAmount != 2300 {
		t.Fatalf("tax snapshot rows = %+v, want base 2300", rows)
	}

	// Store credit is capped at net goods + shipping (2300), not gross (2500).
	if _, err := db.ExecContext(ctx, `UPDATE orders SET store_credit_amount = 2301 WHERE id = $1`, o.ID); err == nil {
		t.Fatal("store credit above net goods + shipping must be rejected")
	}
	if _, err := db.ExecContext(ctx, `UPDATE order_items SET discount_amount = -1 WHERE order_id = $1`, o.ID); err == nil {
		t.Fatal("negative line discount must be rejected")
	}
	if _, err := db.ExecContext(ctx, `UPDATE orders SET discount_amount = -1 WHERE id = $1`, o.ID); err == nil {
		t.Fatal("negative order discount must be rejected")
	}
}

func TestInvoiceRepo_LineDiscountRoundTrip(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() { cleanupOrderAndInvoiceRows(db) })
	orderID := seedOrderForInvoice(t, db)

	item, err := invoice.NewItem(id.New(), "SKU-1", "Widget", 2, shared.MustNewMoney(1000, "USD"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	if err := item.SetDiscount(shared.MustNewMoney(200, "USD")); err != nil {
		t.Fatalf("SetDiscount: %v", err)
	}
	inv, err := invoice.NewInvoice(id.New(), orderID, id.New(), "USD", []invoice.Item{item}, shared.MustNewMoney(414, "USD"))
	if err != nil {
		t.Fatalf("NewInvoice: %v", err)
	}
	if inv.SubtotalAmount().Amount() != 1800 || inv.TotalAmount().Amount() != 2214 {
		t.Fatalf("subtotal=%d total=%d, want 1800/2214", inv.SubtotalAmount().Amount(), inv.TotalAmount().Amount())
	}
	repo, err := postgres.NewInvoiceRepo(db)
	if err != nil {
		t.Fatalf("NewInvoiceRepo: %v", err)
	}
	ctx := context.Background()
	if err := repo.Save(ctx, &inv); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := repo.FindByID(ctx, inv.ID())
	if err != nil || got == nil {
		t.Fatalf("FindByID: %v", err)
	}
	if items := got.Items(); len(items) != 1 || items[0].Discount().Amount() != 200 {
		t.Fatalf("items = %+v, want discount 200", got.Items())
	}
	if got.SubtotalAmount().Amount() != 1800 {
		t.Fatalf("subtotal = %d, want 1800", got.SubtotalAmount().Amount())
	}
}

func TestReturnRepo_RefundAmountRoundTrip(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	mustExec(t, db, "DELETE FROM order_return_items")
	mustExec(t, db, "DELETE FROM order_returns")
	t.Cleanup(func() {
		mustExec(t, db, "DELETE FROM order_return_items")
		mustExec(t, db, "DELETE FROM order_returns")
		mustExec(t, db, "DELETE FROM order_items")
		mustExec(t, db, "DELETE FROM orders")
	})
	orderRepo, err := postgres.NewOrderRepo(db)
	if err != nil {
		t.Fatalf("NewOrderRepo: %v", err)
	}
	repo, err := postgres.NewReturnRepo(db)
	if err != nil {
		t.Fatalf("NewReturnRepo: %v", err)
	}
	ctx := context.Background()

	ord := mustNewDiscountedOrder(t)
	if err := orderRepo.Save(ctx, &ord); err != nil {
		t.Fatalf("Save order: %v", err)
	}
	item, err := domainReturns.NewItem("var-1", "SKU-001", "Test Product", 1, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	if err := item.SetRefundAmount(shared.MustNewMoney(900, "EUR")); err != nil {
		t.Fatalf("SetRefundAmount: %v", err)
	}
	ret, err := domainReturns.NewReturn(id.New(), ord.ID, ord.CustomerID, "damaged", "EUR", []domainReturns.Item{item})
	if err != nil {
		t.Fatalf("NewReturn: %v", err)
	}
	if err := repo.Save(ctx, &ret); err != nil {
		t.Fatalf("Save return: %v", err)
	}
	got, err := repo.FindByID(ctx, ret.ID)
	if err != nil || got == nil {
		t.Fatalf("FindByID: %v", err)
	}
	total, err := got.TotalAmount()
	if err != nil || total.Amount() != 900 {
		t.Fatalf("refund total = %d (%v), want 900", total.Amount(), err)
	}
	if got.Items()[0].UnitPrice.Amount() != 1000 {
		t.Fatalf("unit price = %d, want 1000", got.Items()[0].UnitPrice.Amount())
	}
}
