package order_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
)

func TestOrder_FeeIsPayable(t *testing.T) {
	o := newShippingOrder(t)
	if err := o.SetShipping(eur(500), eur(115)); err != nil {
		t.Fatalf("SetShipping: %v", err)
	}
	if err := o.SetFees(eur(300)); err != nil {
		t.Fatalf("SetFees: %v", err)
	}
	if err := o.SetTaxSnapshot("PL", eur(460+115)); err != nil {
		t.Fatalf("SetTaxSnapshot: %v", err)
	}
	grand, err := o.GrandTotal()
	if err != nil {
		t.Fatalf("GrandTotal: %v", err)
	}
	pay, err := o.PayableAmount()
	if err != nil {
		t.Fatalf("PayableAmount: %v", err)
	}
	if want := int64(2000 + 500 + 300 + 460 + 115); grand.Amount() != want || pay.Amount() != want {
		t.Fatalf("grand=%d payable=%d, want %d", grand.Amount(), pay.Amount(), want)
	}
}

func TestOrder_NoFeeAddsNothing(t *testing.T) {
	o := newShippingOrder(t)
	if !o.FeeAmount.IsZero() || o.FeeAmount.Currency() != "EUR" {
		t.Fatalf("new order fee = %v, want EUR 0", o.FeeAmount)
	}
	pay, err := o.PayableAmount()
	if err != nil {
		t.Fatalf("PayableAmount: %v", err)
	}
	if pay.Amount() != 2000 {
		t.Fatalf("payable = %d, want 2000", pay.Amount())
	}
}

func TestOrder_StoreCreditMayCoverFees(t *testing.T) {
	o := newShippingOrder(t)
	if err := o.SetShipping(eur(500), eur(115)); err != nil {
		t.Fatalf("SetShipping: %v", err)
	}
	if err := o.SetFees(eur(300)); err != nil {
		t.Fatalf("SetFees: %v", err)
	}
	if err := o.SetTaxSnapshot("PL", eur(575)); err != nil {
		t.Fatalf("SetTaxSnapshot: %v", err)
	}
	limit, err := o.StoreCreditLimit()
	if err != nil {
		t.Fatalf("StoreCreditLimit: %v", err)
	}
	if limit.Amount() != 2800 {
		t.Fatalf("limit = %d, want 2800 (goods + shipping + fees)", limit.Amount())
	}
	if err := o.ApplyStoreCredit(eur(2801)); err == nil {
		t.Fatal("credit above goods + shipping + fees must fail")
	}
	if err := o.ApplyStoreCredit(eur(2800)); err != nil {
		t.Fatalf("ApplyStoreCredit(goods + shipping + fees): %v", err)
	}
	pay, err := o.PayableAmount()
	if err != nil {
		t.Fatalf("PayableAmount: %v", err)
	}
	if pay.Amount() != 575 {
		t.Fatalf("payable = %d, want 575 (tax stays payable)", pay.Amount())
	}
}

func TestOrder_SetFeesValidation(t *testing.T) {
	o := newShippingOrder(t)
	if err := o.SetFees(shared.MustNewMoney(-1, "EUR")); err == nil {
		t.Fatal("negative fee must fail")
	}
	if err := o.SetFees(shared.MustNewMoney(100, "USD")); err == nil {
		t.Fatal("fee in another currency must fail")
	}
}

func TestOrder_StructLiteralWithoutFeeCountsZero(t *testing.T) {
	o := order.Order{
		ID:          "o1",
		Currency:    "EUR",
		TotalAmount: eur(1000),
	}
	grand, err := o.GrandTotal()
	if err != nil {
		t.Fatalf("GrandTotal: %v", err)
	}
	if grand.Amount() != 1000 {
		t.Fatalf("grand = %d, want 1000", grand.Amount())
	}
}
