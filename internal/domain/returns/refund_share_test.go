package returns_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/returns"
	"github.com/akarso/shopanda/internal/domain/shared"
)

// PR-1917 (D6): a return refunds its share of the order line net.

func TestRefundShare_PartialRoundsHalfUp(t *testing.T) {
	// Line 3 × 1000 with a 10% discount: net 2700 → one unit 900.
	got, err := returns.RefundShare(2700, 3, 0, 1, 0)
	if err != nil || got != 900 {
		t.Fatalf("share = %d (%v), want 900", got, err)
	}
	// Net 1000 over 3 units: 333.33 → 333; 2 units 666.67 → 667.
	if got, _ := returns.RefundShare(1000, 3, 0, 1, 0); got != 333 {
		t.Fatalf("1 of 3 = %d, want 333", got)
	}
	if got, _ := returns.RefundShare(1000, 3, 0, 2, 0); got != 667 {
		t.Fatalf("2 of 3 = %d, want 667", got)
	}
	// Exactly half rounds up: 1001 over 2 → 500.5 → 501 for the first unit.
	if got, _ := returns.RefundShare(1001, 2, 0, 1, 0); got != 501 {
		t.Fatalf("half = %d, want 501", got)
	}
}

func TestRefundShare_SingleUnitReturnsSumToLineNet(t *testing.T) {
	const net = int64(1000)
	var refunded int64
	for i := 0; i < 3; i++ {
		share, err := returns.RefundShare(net, 3, i, 1, refunded)
		if err != nil {
			t.Fatalf("return %d: %v", i+1, err)
		}
		refunded += share
	}
	if refunded != net {
		t.Fatalf("refunded = %d, want %d", refunded, net)
	}
}

func TestRefundShare_CappedByEarlierRefunds(t *testing.T) {
	// 4999 over 5 units: each unit 999.8 → 1000; the fifth gets the 999 left.
	var refunded int64
	for i := 0; i < 5; i++ {
		share, err := returns.RefundShare(4999, 5, i, 1, refunded)
		if err != nil {
			t.Fatalf("return %d: %v", i+1, err)
		}
		refunded += share
	}
	if refunded != 4999 {
		t.Fatalf("refunded = %d, want 4999", refunded)
	}
	// Earlier returns already took more than the rounded share leaves.
	if got, _ := returns.RefundShare(1000, 4, 2, 1, 900); got != 100 {
		t.Fatalf("capped share = %d, want 100", got)
	}
}

func TestRefundShare_InvalidInput(t *testing.T) {
	if _, err := returns.RefundShare(1000, 3, 2, 2, 0); err == nil {
		t.Fatal("more units than the line must fail")
	}
	if _, err := returns.RefundShare(1000, 0, 0, 1, 0); err == nil {
		t.Fatal("zero line quantity must fail")
	}
	if _, err := returns.RefundShare(-1, 1, 0, 1, 0); err == nil {
		t.Fatal("negative net must fail")
	}
}

func TestItem_LineTotalUsesRefundAmount(t *testing.T) {
	item := mustItem(t, "v1", 1, 1000)
	if line, _ := item.LineTotal(); line.Amount() != 1000 {
		t.Fatalf("no refund amount: LineTotal = %d, want 1000", line.Amount())
	}
	if err := item.SetRefundAmount(shared.MustNewMoney(900, "EUR")); err != nil {
		t.Fatalf("SetRefundAmount: %v", err)
	}
	if line, _ := item.LineTotal(); line.Amount() != 900 {
		t.Fatalf("LineTotal = %d, want 900", line.Amount())
	}
	if err := item.SetRefundAmount(shared.MustNewMoney(-1, "EUR")); err == nil {
		t.Fatal("negative refund must fail")
	}
}
