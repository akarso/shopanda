package returns_test

import (
	"math"
	"testing"

	"github.com/akarso/shopanda/internal/domain/returns"
	"github.com/akarso/shopanda/internal/domain/shared"
)

// PR-1929 (D10): a return refund is split like the payment, with cumulative
// rounding so all refunds of an order return exactly the store credit used.

func TestSplitRefund_CumulativeRounding(t *testing.T) {
	cases := []struct {
		name                    string
		total, grand, credit    int64
		prevCard, prevCredit    int64
		wantCard, wantStoreCred int64
	}{
		{"full", 1000, 1000, 400, 0, 0, 600, 400},
		{"first half", 500, 1000, 400, 0, 0, 300, 200},
		{"second half", 500, 1000, 400, 300, 200, 300, 200},
		{"third 1", 333, 1000, 400, 0, 0, 200, 133},
		{"third 2", 333, 1000, 400, 200, 133, 200, 133},
		{"third 3", 334, 1000, 400, 400, 266, 200, 134},
		{"half up", 1, 2, 1, 0, 0, 0, 1},
		{"no credit", 700, 1000, 0, 0, 0, 700, 0},
		{"all credit", 500, 1000, 1000, 0, 0, 0, 500},
		{"zero grand", 0, 0, 0, 0, 0, 0, 0},
		// Pre-PR all-card refund of 600: target 280 is capped by this total.
		{"capped by total", 100, 1000, 400, 600, 0, 0, 100},
		// Credit already fully returned.
		{"credit exhausted", 100, 1000, 400, 500, 400, 100, 0},
	}
	for _, c := range cases {
		got, err := returns.SplitRefund(c.total, c.grand, c.credit, c.prevCard, c.prevCredit)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got.Card != c.wantCard || got.StoreCredit != c.wantStoreCred {
			t.Fatalf("%s: split = %+v, want card %d credit %d", c.name, got, c.wantCard, c.wantStoreCred)
		}
	}
}

func TestSplitRefund_SumsExactlyOverManyReturns(t *testing.T) {
	grand, credit := int64(9999), int64(3333)
	var card, cred int64
	for _, part := range []int64{1234, 2345, 17, 3000, 3403} {
		s, err := returns.SplitRefund(part, grand, credit, card, cred)
		if err != nil {
			t.Fatal(err)
		}
		if s.Card+s.StoreCredit != part {
			t.Fatalf("split %+v does not add up to %d", s, part)
		}
		card += s.Card
		cred += s.StoreCredit
	}
	if card != grand-credit || cred != credit {
		t.Fatalf("totals card %d credit %d, want %d / %d", card, cred, grand-credit, credit)
	}
}

func TestSplitRefund_LargeAmountsDoNotOverflow(t *testing.T) {
	big := int64(math.MaxInt64 / 2)
	s, err := returns.SplitRefund(big, big, big/2, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if s.StoreCredit != big/2 || s.Card != big-big/2 {
		t.Fatalf("split = %+v", s)
	}
}

func TestSplitRefund_InvalidInput(t *testing.T) {
	if _, err := returns.SplitRefund(-1, 10, 0, 0, 0); err == nil {
		t.Fatal("negative total: want error")
	}
	if _, err := returns.SplitRefund(1, 10, 11, 0, 0); err == nil {
		t.Fatal("credit above grand: want error")
	}
}

func TestReturn_SetRefundSplitMustAddUp(t *testing.T) {
	item, err := returns.NewItem("v1", "SKU", "Widget", 1, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatal(err)
	}
	ret, err := returns.NewReturn("r1", "o1", "c1", "damaged", "EUR", []returns.Item{item})
	if err != nil {
		t.Fatal(err)
	}
	if err := ret.SetRefundSplit(shared.MustNewMoney(600, "EUR"), shared.MustNewMoney(300, "EUR")); err == nil {
		t.Fatal("split 900 of a 1000 refund: want error")
	}
	if err := ret.SetRefundSplit(shared.MustNewMoney(600, "EUR"), shared.MustNewMoney(400, "EUR")); err != nil {
		t.Fatalf("SetRefundSplit: %v", err)
	}
	if ret.CardRefundAmount().Amount() != 600 || ret.StoreCreditRefundAmount().Amount() != 400 {
		t.Fatal("split not stored")
	}
	// No split stored (refunded before PR-1929): all card.
	other, _ := returns.NewReturn("r2", "o1", "c1", "damaged", "EUR", []returns.Item{item})
	s, err := other.RefundedSplit()
	if err != nil || s.Card != 1000 || s.StoreCredit != 0 {
		t.Fatalf("legacy split = %+v (%v), want all card 1000", s, err)
	}
}
