package storefront_test

import (
	"encoding/json"
	"testing"

	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

type splitJSON struct {
	Card   int64 `json:"card_refund_amount"`
	Credit int64 `json:"store_credit_refund_amount"`
}

func splitOf(t *testing.T, ret *domainReturns.Return) splitJSON {
	t.Helper()
	raw, err := json.Marshal(storefront.ToReturnResponse(ret))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got splitJSON
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	return got
}

// PR-1929: the return JSON shows how the refund split between card and
// store credit.
func TestReturnResponse_ShowsRefundSplit(t *testing.T) {
	item, err := domainReturns.NewItem("v1", "SKU-1", "Widget", 1, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	ret, err := domainReturns.NewReturn("r1", "o1", "c1", "damaged", "EUR", []domainReturns.Item{item})
	if err != nil {
		t.Fatalf("NewReturn: %v", err)
	}
	if got := splitOf(t, &ret); got.Card != 0 || got.Credit != 0 {
		t.Fatalf("requested return split = %+v, want zeros", got)
	}
	if err := ret.SetStatusFromDB("refunded"); err != nil {
		t.Fatalf("SetStatusFromDB: %v", err)
	}
	// Refunded before PR-1929: no split stored, shown as all card.
	if got := splitOf(t, &ret); got.Card != 1000 || got.Credit != 0 {
		t.Fatalf("legacy split = %+v, want 1000 / 0", got)
	}
	if err := ret.SetRefundSplit(shared.MustNewMoney(600, "EUR"), shared.MustNewMoney(400, "EUR")); err != nil {
		t.Fatalf("SetRefundSplit: %v", err)
	}
	if got := splitOf(t, &ret); got.Card != 600 || got.Credit != 400 {
		t.Fatalf("split = %+v, want 600 / 400", got)
	}
}
