package inventory

import "testing"

// PR-1982b: the product choice wins over the shop default.
func TestResolveTrackStock(t *testing.T) {
	cases := []struct {
		shop bool
		own  TrackStockMode
		want bool
	}{
		{true, TrackStockInherit, true},
		{false, TrackStockInherit, false},
		{false, TrackStockOn, true},
		{true, TrackStockOff, false},
		{true, TrackStockOn, true},
		{false, TrackStockOff, false},
	}
	for _, c := range cases {
		if got := ResolveTrackStock(c.shop, ProductStockSettings{TrackStock: c.own}); got != c.want {
			t.Errorf("ResolveTrackStock(%v, %q) = %v, want %v", c.shop, c.own, got, c.want)
		}
	}
}

func TestTrackStockMode_Validate(t *testing.T) {
	for _, m := range []TrackStockMode{TrackStockInherit, TrackStockOn, TrackStockOff} {
		if !m.IsValid() {
			t.Errorf("%q: want valid", m)
		}
		if err := (ProductStockSettings{ProductID: "p", TrackStock: m}).Validate(); err != nil {
			t.Errorf("%q: Validate = %v", m, err)
		}
	}
	if TrackStockMode("yes").IsValid() {
		t.Error("yes: want invalid")
	}
	if err := (ProductStockSettings{ProductID: "p", TrackStock: "yes"}).Validate(); err == nil {
		t.Error("Validate(yes): want error")
	}
}

// An untracked product always sells and is never on backorder, whatever
// the quantity and backorder rule.
func TestBackorderPolicy_Untracked(t *testing.T) {
	limit := 2
	for _, p := range []BackorderPolicy{
		{Untracked: true},
		{Untracked: true, Allowed: true},
		{Untracked: true, Allowed: true, Limit: &limit},
	} {
		for _, q := range []int{-5, 0, 3} {
			if got := p.Sellable(q); got != UntrackedSellable {
				t.Errorf("%+v Sellable(%d) = %d, want %d", p, q, got, UntrackedSellable)
			}
			if p.OnBackorder(q) {
				t.Errorf("%+v OnBackorder(%d) = true", p, q)
			}
		}
	}
	if UntrackedSellable <= MaxBackorderLimit {
		t.Fatalf("UntrackedSellable = %d, want above any backorder limit", UntrackedSellable)
	}
	// Tracked policies are unchanged.
	if (BackorderPolicy{}).Sellable(3) != 3 || !(BackorderPolicy{Allowed: true}).OnBackorder(0) {
		t.Fatal("tracked policy changed")
	}
}
