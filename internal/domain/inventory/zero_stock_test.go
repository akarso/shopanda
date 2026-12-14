package inventory

import "testing"

func TestResolveZeroStockDisplay(t *testing.T) {
	cases := []struct {
		shop, product, want ZeroStockDisplay
	}{
		{"", "", ZeroStockOutOfStock},
		{"bogus", "", ZeroStockOutOfStock},
		{ZeroStockHide, "", ZeroStockHide},
		{ZeroStockHide, ZeroStockShowZero, ZeroStockShowZero},
		{ZeroStockOutOfStock, ZeroStockHide, ZeroStockHide},
	}
	for _, tc := range cases {
		if got := ResolveZeroStockDisplay(tc.shop, tc.product); got != tc.want {
			t.Errorf("Resolve(%q, %q) = %q, want %q", tc.shop, tc.product, got, tc.want)
		}
	}
}

func TestHiddenAtZeroStock(t *testing.T) {
	if !HiddenAtZeroStock(ZeroStockHide, BackorderPolicy{}) {
		t.Fatal("hide without backorders: want hidden")
	}
	if HiddenAtZeroStock(ZeroStockHide, BackorderPolicy{Allowed: true}) {
		t.Fatal("backorder-allowed products are never hidden")
	}
	if HiddenAtZeroStock(ZeroStockShowZero, BackorderPolicy{}) {
		t.Fatal("show_zero: not hidden")
	}
	if err := ValidateShopZeroStockDisplay(""); err == nil {
		t.Fatal("shop value must not be empty")
	}
}
