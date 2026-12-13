package inventory

import "testing"

func intp(n int) *int { return &n }

func TestResolveBackorderPolicy(t *testing.T) {
	cases := []struct {
		name    string
		shop    bool
		product ProductStockSettings
		allowed bool
		floor   int
	}{
		{"shop refuses, inherit", false, ProductStockSettings{}, false, 0},
		{"shop allows, inherit", true, ProductStockSettings{}, true, UnlimitedBackorderFloor},
		{"shop refuses, product allows", false, ProductStockSettings{Backorders: BackorderAllow}, true, UnlimitedBackorderFloor},
		{"shop allows, product refuses", true, ProductStockSettings{Backorders: BackorderRefuse, BackorderLimit: intp(5)}, false, 0},
		{"limit", true, ProductStockSettings{BackorderLimit: intp(5)}, true, -5},
		{"limit zero", false, ProductStockSettings{Backorders: BackorderAllow, BackorderLimit: intp(0)}, true, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := ResolveBackorderPolicy(tc.shop, tc.product)
			if p.Allowed != tc.allowed || p.Floor() != tc.floor {
				t.Fatalf("got allowed=%v floor=%d, want %v %d", p.Allowed, p.Floor(), tc.allowed, tc.floor)
			}
		})
	}
}

func TestBackorderPolicySellable(t *testing.T) {
	refuse := BackorderPolicy{}
	if got := refuse.Sellable(3); got != 3 {
		t.Fatalf("refuse 3: got %d", got)
	}
	if got := refuse.Sellable(-2); got != 0 {
		t.Fatalf("refuse -2: got %d", got)
	}
	limited := BackorderPolicy{Allowed: true, Limit: intp(5)}
	if got := limited.Sellable(-2); got != 3 {
		t.Fatalf("limit 5 at -2: got %d, want 3", got)
	}
	if got := limited.Sellable(-7); got != 0 {
		t.Fatalf("limit 5 at -7: got %d, want 0", got)
	}
	if !limited.OnBackorder(0) || limited.OnBackorder(1) || limited.OnBackorder(-5) {
		t.Fatal("OnBackorder: want true at 0, false at 1 and at the limit")
	}
	if refuse.OnBackorder(0) {
		t.Fatal("refuse: never on backorder")
	}
}

func TestProductStockSettingsValidate(t *testing.T) {
	if err := (ProductStockSettings{ProductID: "p", Backorders: "maybe"}).Validate(); err == nil {
		t.Fatal("want invalid mode error")
	}
	if err := (ProductStockSettings{ProductID: "p", BackorderLimit: intp(-1)}).Validate(); err == nil {
		t.Fatal("want negative limit error")
	}
	if err := (ProductStockSettings{ProductID: "p", Backorders: BackorderAllow, BackorderLimit: intp(10)}).Validate(); err != nil {
		t.Fatalf("valid: %v", err)
	}
}
