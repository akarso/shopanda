package tax_test

import (
	"math"
	"testing"

	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/tax"
)

func TestCalculate_Exclusive(t *testing.T) {
	price := shared.MustNewMoney(10000, "EUR")
	rate := tax.TaxRate{ID: "r1", Country: "DE", Class: "standard", Rate: 1900}
	got, err := tax.Calculate(price, rate, tax.ModeExclusive)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Amount() != 1900 {
		t.Fatalf("got amount %d, want 1900", got.Amount())
	}
	if got.Currency() != "EUR" {
		t.Fatalf("got currency %q, want EUR", got.Currency())
	}
}

func TestCalculate_Inclusive(t *testing.T) {
	price := shared.MustNewMoney(11900, "EUR")
	rate := tax.TaxRate{ID: "r1", Country: "DE", Class: "standard", Rate: 1900}
	got, err := tax.Calculate(price, rate, tax.ModeInclusive)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Amount() != 1900 {
		t.Fatalf("got amount %d, want 1900", got.Amount())
	}
}

func TestCalculate_ZeroRate(t *testing.T) {
	price := shared.MustNewMoney(5000, "EUR")
	rate := tax.TaxRate{ID: "r1", Country: "DE", Class: "zero", Rate: 0}
	got, err := tax.Calculate(price, rate, tax.ModeExclusive)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Amount() != 0 {
		t.Fatalf("got amount %d, want 0", got.Amount())
	}
}

func TestCalculate_InvalidMode(t *testing.T) {
	price := shared.MustNewMoney(1000, "EUR")
	rate := tax.TaxRate{ID: "r1", Country: "DE", Class: "standard", Rate: 1900}
	_, err := tax.Calculate(price, rate, "bogus")
	if err == nil {
		t.Fatal("expected error for invalid mode")
	}
}

func TestCalculate_ReducedRate(t *testing.T) {
	price := shared.MustNewMoney(10000, "EUR")
	rate := tax.TaxRate{ID: "r2", Country: "DE", Class: "reduced", Rate: 700}
	got, err := tax.Calculate(price, rate, tax.ModeExclusive)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Amount() != 700 {
		t.Fatalf("got amount %d, want 700", got.Amount())
	}
}

func TestCalculate_InclusiveReduced(t *testing.T) {
	price := shared.MustNewMoney(10700, "EUR")
	rate := tax.TaxRate{ID: "r2", Country: "DE", Class: "reduced", Rate: 700}
	got, err := tax.Calculate(price, rate, tax.ModeInclusive)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Amount() != 700 {
		t.Fatalf("got amount %d, want 700", got.Amount())
	}
}

func TestCalculate_ExclusiveOverflow(t *testing.T) {
	price := shared.MustNewMoney(math.MaxInt64, "EUR")
	rate := tax.TaxRate{ID: "r1", Country: "DE", Class: "standard", Rate: 1900}
	_, err := tax.Calculate(price, rate, tax.ModeExclusive)
	if err == nil {
		t.Fatal("expected overflow error")
	}
}

func TestCalculate_ExclusiveOverflowNegative(t *testing.T) {
	price := shared.MustNewMoney(-math.MaxInt64, "EUR")
	rate := tax.TaxRate{ID: "r1", Country: "DE", Class: "standard", Rate: 1900}
	_, err := tax.Calculate(price, rate, tax.ModeExclusive)
	if err == nil {
		t.Fatal("expected overflow error for negative amount")
	}
}

func TestCalculate_InclusiveOverflow(t *testing.T) {
	price := shared.MustNewMoney(math.MaxInt64, "EUR")
	rate := tax.TaxRate{ID: "r1", Country: "DE", Class: "standard", Rate: 1900}
	_, err := tax.Calculate(price, rate, tax.ModeInclusive)
	if err == nil {
		t.Fatal("expected overflow error")
	}
}

func TestCalculate_InclusiveOverflowNegative(t *testing.T) {
	price := shared.MustNewMoney(-math.MaxInt64, "EUR")
	rate := tax.TaxRate{ID: "r1", Country: "DE", Class: "standard", Rate: 1900}
	_, err := tax.Calculate(price, rate, tax.ModeInclusive)
	if err == nil {
		t.Fatal("expected overflow error for negative amount")
	}
}

func TestCalculate_RoundsHalfUp(t *testing.T) {
	tests := []struct {
		name    string
		amount  int64
		rate    int
		mode    tax.TaxMode
		wantTax int64
	}{
		{"exclusive 19.99 at 23%", 1999, 2300, tax.ModeExclusive, 460},
		{"exclusive 10.00 at 23%", 1000, 2300, tax.ModeExclusive, 230},
		{"exclusive 0.01 at 23% rounds down", 1, 2300, tax.ModeExclusive, 0},
		{"exclusive 0.03 at 23% rounds up", 3, 2300, tax.ModeExclusive, 1},
		{"exclusive exact half rounds up", 5, 1000, tax.ModeExclusive, 1},
		{"exclusive negative rounds away from zero", -3, 2300, tax.ModeExclusive, -1},
		{"inclusive 12.30 at 23%", 1230, 2300, tax.ModeInclusive, 230},
		{"inclusive 1.02 at 23% rounds tax down", 102, 2300, tax.ModeInclusive, 19},
		{"inclusive 1.05 at 23% rounds tax up", 105, 2300, tax.ModeInclusive, 20},
		{"inclusive exact half rounds up", 5, 10000, tax.ModeInclusive, 3},
		{"inclusive negative rounds away from zero", -102, 2300, tax.ModeInclusive, -19},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			price := shared.MustNewMoney(tc.amount, "EUR")
			rate := tax.TaxRate{ID: "r1", Country: "PL", Class: "standard", Rate: tc.rate}
			got, err := tax.Calculate(price, rate, tc.mode)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Amount() != tc.wantTax {
				t.Fatalf("tax = %d, want %d", got.Amount(), tc.wantTax)
			}
		})
	}
}

func TestCalculate_InclusiveNetPlusTaxEqualsGross(t *testing.T) {
	rate := tax.TaxRate{ID: "r1", Country: "PL", Class: "standard", Rate: 2300}
	price := shared.MustNewMoney(1230, "EUR")
	got, err := tax.Calculate(price, rate, tax.ModeInclusive)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	net := price.Amount() - got.Amount()
	if got.Amount() != 230 || net != 1000 {
		t.Fatalf("tax = %d net = %d, want tax 230 net 1000", got.Amount(), net)
	}
	for gross := int64(1); gross <= 5000; gross++ {
		got, err := tax.Calculate(shared.MustNewMoney(gross, "EUR"), rate, tax.ModeInclusive)
		if err != nil {
			t.Fatalf("gross %d: unexpected error: %v", gross, err)
		}
		// Rounded tax: |tax - gross*rate/(10000+rate)| <= 0.5 minor unit.
		diff := got.Amount()*12300 - gross*2300
		if diff < 0 {
			diff = -diff
		}
		if 2*diff > 12300 {
			t.Fatalf("gross %d: tax %d is not the rounded share", gross, got.Amount())
		}
	}
}

func TestCalculate_InclusiveOverflowHighRate(t *testing.T) {
	price := shared.MustNewMoney(math.MaxInt64/10000, "EUR")
	rate := tax.TaxRate{ID: "r1", Country: "DE", Class: "standard", Rate: 20000}
	_, err := tax.Calculate(price, rate, tax.ModeInclusive)
	if err == nil {
		t.Fatal("expected overflow error when amount × rate overflows")
	}
}
