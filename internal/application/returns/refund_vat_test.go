package returns_test

import (
	"context"
	"testing"

	returnsApp "github.com/akarso/shopanda/internal/application/returns"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
	"github.com/akarso/shopanda/internal/domain/shared"
)

// PR-1926 (F35, D9): a returned line refunds its net plus its VAT; the
// shipping and its VAT are refunded with the return that completes a full
// order return.

type vatLine struct {
	variant  string
	qty      int
	unit     int64
	discount int64
	tax      int64 // stored line VAT (0 = none, as on legacy orders)
}

// vatPaidOrder builds a paid order "o1" with the given lines, shipping and
// order tax total (goods VAT + shipping VAT).
func vatPaidOrder(t *testing.T, lines []vatLine, shipping, shippingTax, taxTotal int64) *order.Order {
	t.Helper()
	items := make([]order.Item, 0, len(lines))
	for _, l := range lines {
		item, err := order.NewItem(l.variant, "SKU-"+l.variant, "Item "+l.variant, l.qty, shared.MustNewMoney(l.unit, "EUR"))
		if err != nil {
			t.Fatalf("NewItem: %v", err)
		}
		if err := item.SetDiscount(shared.MustNewMoney(l.discount, "EUR")); err != nil {
			t.Fatalf("SetDiscount: %v", err)
		}
		if l.tax > 0 {
			if err := item.SetTax(shared.MustNewMoney(l.tax, "EUR")); err != nil {
				t.Fatalf("SetTax: %v", err)
			}
		}
		items = append(items, item)
	}
	ord, err := order.NewOrder("o1", "c1", "", "EUR", items)
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := ord.SetShipping(shared.MustNewMoney(shipping, "EUR"), shared.MustNewMoney(shippingTax, "EUR")); err != nil {
		t.Fatalf("SetShipping: %v", err)
	}
	if err := ord.SetTaxSnapshot("DE", shared.MustNewMoney(taxTotal, "EUR")); err != nil {
		t.Fatalf("SetTaxSnapshot: %v", err)
	}
	if err := ord.Confirm(); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if err := ord.MarkPaid(); err != nil {
		t.Fatalf("MarkPaid: %v", err)
	}
	return &ord
}

func newVATService(t *testing.T, ord *order.Order) (*returnsApp.Service, *amountRefunder) {
	t.Helper()
	grand, err := ord.GrandTotal()
	if err != nil {
		t.Fatalf("GrandTotal: %v", err)
	}
	pay, err := payment.NewPayment("pay1", "o1", payment.MethodStripe, grand)
	if err != nil {
		t.Fatalf("NewPayment: %v", err)
	}
	if err := pay.Complete("pi_vat"); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	refunder := &amountRefunder{}
	stock := map[string]int{}
	for _, item := range ord.Items() {
		stock[item.VariantID] = 0
	}
	svc := newService(t, &memOrderRepo{order: ord}, newMemReturnRepo(), &memStockRepo{qty: stock}, &memPaymentRepo{payment: &pay}, refunder)
	return svc, refunder
}

// refundLines files, approves, receives and refunds one return.
func refundLines(t *testing.T, svc *returnsApp.Service, lines ...returnsApp.RequestLine) *domainReturns.Return {
	t.Helper()
	ctx := context.Background()
	ret, err := svc.RequestReturn(ctx, "o1", "c1", "damaged", lines)
	if err != nil {
		t.Fatalf("RequestReturn: %v", err)
	}
	if _, err := svc.Approve(ctx, ret.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if _, err := svc.Receive(ctx, ret.ID); err != nil {
		t.Fatalf("Receive: %v", err)
	}
	ret, err = svc.Refund(ctx, ret.ID)
	if err != nil {
		t.Fatalf("Refund: %v", err)
	}
	return ret
}

func line(variant string, qty int) returnsApp.RequestLine {
	return returnsApp.RequestLine{VariantID: variant, Quantity: qty}
}

// oneLineOrder: 3 × 400 with discount 200 (net 1000), VAT 230; shipping 500
// with VAT 115; order tax 345.
func oneLineOrder(t *testing.T) *order.Order {
	return vatPaidOrder(t, []vatLine{{variant: "v1", qty: 3, unit: 400, discount: 200, tax: 230}}, 500, 115, 345)
}

func TestRefundVAT_OneOfThreeUnitsRefundsNetAndVATShare(t *testing.T) {
	svc, refunder := newVATService(t, oneLineOrder(t))
	ret := refundLines(t, svc, line("v1", 1))
	item := ret.Items()[0]
	// Net 1000 × 1/3 = 333; VAT 230 × 1/3 = 76.67 → 77; no shipping.
	if item.RefundAmount.Amount() != 333 || item.RefundTax().Amount() != 77 {
		t.Fatalf("refund = %d + VAT %d, want 333 + 77", item.RefundAmount.Amount(), item.RefundTax().Amount())
	}
	if ret.ShippingRefundAmount().Amount() != 0 || ret.ShippingTaxRefundAmount().Amount() != 0 {
		t.Fatal("partial return must not refund shipping")
	}
	if len(refunder.amounts) != 1 || refunder.amounts[0] != 410 {
		t.Fatalf("provider = %v, want [410]", refunder.amounts)
	}
}

func TestRefundVAT_ThreeSingleUnitReturnsSumToLineNetAndVAT(t *testing.T) {
	svc, refunder := newVATService(t, oneLineOrder(t))
	var net, vat int64
	var rets []*domainReturns.Return
	for i := 0; i < 3; i++ {
		ret := refundLines(t, svc, line("v1", 1))
		item := ret.Items()[0]
		net += item.RefundAmount.Amount()
		vat += item.RefundTax().Amount()
		rets = append(rets, ret)
	}
	if net != 1000 || vat != 230 {
		t.Fatalf("sum = net %d + VAT %d, want 1000 + 230", net, vat)
	}
	if got := rets[2].Items()[0].RefundTax().Amount(); got != 76 {
		t.Fatalf("last VAT = %d, want the remainder 76", got)
	}
	// The third return completes the order: it also refunds shipping 500 + 115.
	if rets[0].ShippingRefundAmount().Amount() != 0 || rets[1].ShippingRefundAmount().Amount() != 0 {
		t.Fatal("only the completing return refunds shipping")
	}
	if rets[2].ShippingRefundAmount().Amount() != 500 || rets[2].ShippingTaxRefundAmount().Amount() != 115 {
		t.Fatalf("completing return shipping = %d + %d, want 500 + 115",
			rets[2].ShippingRefundAmount().Amount(), rets[2].ShippingTaxRefundAmount().Amount())
	}
	var sent int64
	for _, a := range refunder.amounts {
		sent += a
	}
	if sent != 1000+230+500+115 {
		t.Fatalf("provider total = %d, want 1845 (the whole charge)", sent)
	}
}

func TestRefundVAT_FullOrderReturnRefundsShippingOnce(t *testing.T) {
	// v1: 2 × 500 (VAT 230), v2: 1 × 600 (VAT 138); shipping 500 + 115.
	ord := vatPaidOrder(t, []vatLine{
		{variant: "v1", qty: 2, unit: 500, tax: 230},
		{variant: "v2", qty: 1, unit: 600, tax: 138},
	}, 500, 115, 230+138+115)
	svc, refunder := newVATService(t, ord)

	first := refundLines(t, svc, line("v1", 2))
	if first.ShippingRefundAmount().Amount() != 0 {
		t.Fatal("v1 alone does not complete the order: no shipping")
	}
	second := refundLines(t, svc, line("v2", 1))
	if second.ShippingRefundAmount().Amount() != 500 || second.ShippingTaxRefundAmount().Amount() != 115 {
		t.Fatalf("completing return shipping = %d + %d, want 500 + 115",
			second.ShippingRefundAmount().Amount(), second.ShippingTaxRefundAmount().Amount())
	}
	if len(refunder.amounts) != 2 || refunder.amounts[0] != 1000+230 || refunder.amounts[1] != 600+138+500+115 {
		t.Fatalf("provider = %v, want [1230 1353]", refunder.amounts)
	}
	total, err := second.TotalAmount()
	if err != nil || total.Amount() != 1353 {
		t.Fatalf("TotalAmount = %d (%v), want 1353", total.Amount(), err)
	}
}

func TestRefundVAT_ShippingRefundedOnlyByOneHoldingReturn(t *testing.T) {
	svc, _ := newVATService(t, oneLineOrder(t))
	ctx := context.Background()
	whole, err := svc.RequestReturn(ctx, "o1", "c1", "damaged", []returnsApp.RequestLine{line("v1", 3)})
	if err != nil {
		t.Fatalf("RequestReturn: %v", err)
	}
	if whole.ShippingRefundAmount().Amount() != 500 {
		t.Fatalf("full return shipping = %d, want 500", whole.ShippingRefundAmount().Amount())
	}
	// Rejecting it frees the units and the shipping: the next full return
	// carries the shipping instead.
	if _, err := svc.Reject(ctx, whole.ID); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	again := refundLines(t, svc, line("v1", 3))
	if again.ShippingRefundAmount().Amount() != 500 || again.ShippingTaxRefundAmount().Amount() != 115 {
		t.Fatal("full return after a rejected one must refund shipping")
	}
}

func TestRefundVAT_LegacyOrderSpreadsGoodsVATByLineNet(t *testing.T) {
	// No line VAT stored (pre-PR-1926). Goods VAT = 498 − 115 = 383 over nets
	// 1000 / 667 → 229.75 / 153.25 → 230 / 153.
	ord := vatPaidOrder(t, []vatLine{
		{variant: "v1", qty: 2, unit: 500},
		{variant: "v2", qty: 1, unit: 667},
	}, 500, 115, 383+115)
	svc, refunder := newVATService(t, ord)

	first := refundLines(t, svc, line("v1", 1))
	if got := first.Items()[0].RefundTax().Amount(); got != 115 {
		t.Fatalf("v1 1 of 2 VAT = %d, want 115 (230 / 2)", got)
	}
	second := refundLines(t, svc, line("v1", 1), line("v2", 1))
	byVariant := map[string]domainReturns.Item{}
	for _, item := range second.Items() {
		byVariant[item.VariantID] = item
	}
	if byVariant["v1"].RefundTax().Amount() != 115 || byVariant["v2"].RefundTax().Amount() != 153 {
		t.Fatalf("VAT = v1 %d, v2 %d, want 115 / 153",
			byVariant["v1"].RefundTax().Amount(), byVariant["v2"].RefundTax().Amount())
	}
	var sent int64
	for _, a := range refunder.amounts {
		sent += a
	}
	if want := int64(1667 + 383 + 500 + 115); sent != want {
		t.Fatalf("provider total = %d, want %d (the whole charge)", sent, want)
	}
	if ord.Items()[0].Tax().Amount() != 0 {
		t.Fatal("the stored order must not be rewritten")
	}
}
