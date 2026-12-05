package postgres_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/order"
	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1926 (migration 133): line VAT on the order, return line VAT refunds and
// the shipping refunded with a return persist.

func TestReturnVAT_ColumnsRoundTrip(t *testing.T) {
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
	returnRepo, err := postgres.NewReturnRepo(db)
	if err != nil {
		t.Fatalf("NewReturnRepo: %v", err)
	}
	ctx := context.Background()

	ord := mustNewDiscountedOrder(t) // 2 × 1000, discount 200 → net 1800
	items := ord.Items()
	if err := items[0].SetTax(shared.MustNewMoney(414, "EUR")); err != nil {
		t.Fatalf("SetTax: %v", err)
	}
	ord, err = order.NewOrder(ord.ID, ord.CustomerID, "", "EUR", items)
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := ord.SetTaxSnapshot("DE", shared.MustNewMoney(414, "EUR")); err != nil {
		t.Fatalf("SetTaxSnapshot: %v", err)
	}
	if err := orderRepo.Save(ctx, &ord); err != nil {
		t.Fatalf("Save order: %v", err)
	}
	gotOrder, err := orderRepo.FindByID(ctx, ord.ID)
	if err != nil || gotOrder == nil {
		t.Fatalf("FindByID order: %v", err)
	}
	if got := gotOrder.Items()[0].Tax().Amount(); got != 414 {
		t.Fatalf("line tax = %d, want 414", got)
	}
	batch, err := orderRepo.FindByIDs(ctx, []string{ord.ID})
	if err != nil || batch[ord.ID] == nil || batch[ord.ID].Items()[0].Tax().Amount() != 414 {
		t.Fatalf("FindByIDs line tax: %v", err)
	}

	item, err := domainReturns.NewItem("var-1", "SKU-001", "Test Product", 2, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	if err := item.SetRefundAmount(shared.MustNewMoney(1800, "EUR")); err != nil {
		t.Fatalf("SetRefundAmount: %v", err)
	}
	if err := item.SetRefundTax(shared.MustNewMoney(414, "EUR")); err != nil {
		t.Fatalf("SetRefundTax: %v", err)
	}
	ret, err := domainReturns.NewReturn(id.New(), ord.ID, ord.CustomerID, "damaged", "EUR", []domainReturns.Item{item})
	if err != nil {
		t.Fatalf("NewReturn: %v", err)
	}
	if err := ret.SetShippingRefund(shared.MustNewMoney(500, "EUR"), shared.MustNewMoney(115, "EUR")); err != nil {
		t.Fatalf("SetShippingRefund: %v", err)
	}
	if err := returnRepo.Save(ctx, &ret); err != nil {
		t.Fatalf("Save return: %v", err)
	}
	for name, load := range map[string]func() (*domainReturns.Return, error){
		"FindByID": func() (*domainReturns.Return, error) { return returnRepo.FindByID(ctx, ret.ID) },
		"FindByOrderID": func() (*domainReturns.Return, error) {
			list, err := returnRepo.FindByOrderID(ctx, ord.ID)
			if err != nil || len(list) != 1 {
				return nil, err
			}
			return &list[0], nil
		},
	} {
		got, err := load()
		if err != nil || got == nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.Items()[0].RefundTax().Amount() != 414 {
			t.Fatalf("%s: refund tax = %d, want 414", name, got.Items()[0].RefundTax().Amount())
		}
		if got.ShippingRefundAmount().Amount() != 500 || got.ShippingTaxRefundAmount().Amount() != 115 {
			t.Fatalf("%s: shipping = %d + %d, want 500 + 115", name,
				got.ShippingRefundAmount().Amount(), got.ShippingTaxRefundAmount().Amount())
		}
		total, err := got.TotalAmount()
		if err != nil || total.Amount() != 1800+414+500+115 {
			t.Fatalf("%s: total = %d (%v), want 2829", name, total.Amount(), err)
		}
	}

	if _, err := db.Exec(`UPDATE order_items SET tax_amount = -1 WHERE order_id = $1`, ord.ID); err == nil {
		t.Fatal("negative line tax must be refused")
	}
	if _, err := db.Exec(`UPDATE order_returns SET shipping_refund_amount = -1 WHERE id = $1`, ret.ID); err == nil {
		t.Fatal("negative shipping refund must be refused")
	}
}
