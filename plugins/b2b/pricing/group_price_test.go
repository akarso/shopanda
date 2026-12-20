package pricing_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/akarso/shopanda/pkg/extapi"
	b2bpricing "github.com/akarso/shopanda/plugins/b2b/pricing"
)

func TestNewGroupPrice_Success(t *testing.T) {
	amount := extapi.MustNewMoney(1500, "EUR")
	p, err := b2bpricing.NewGroupPrice(uuid.NewString(), uuid.NewString(), uuid.NewString(), "", amount)
	if err != nil {
		t.Fatalf("NewGroupPrice: %v", err)
	}
	if p.Amount.Amount() != 1500 {
		t.Fatalf("Amount = %d", p.Amount.Amount())
	}
}

func TestNewGroupPrice_ZeroAmount(t *testing.T) {
	amount := extapi.MustNewMoney(0, "EUR")
	p, err := b2bpricing.NewGroupPrice(uuid.NewString(), uuid.NewString(), uuid.NewString(), "", amount)
	if err != nil {
		t.Fatalf("zero amount must be allowed: %v", err)
	}
	if !p.Amount.IsZero() {
		t.Fatalf("Amount = %d, want 0", p.Amount.Amount())
	}
}

func TestNewGroupPrice_NegativeAmount(t *testing.T) {
	amount := extapi.MustNewMoney(-1, "EUR")
	_, err := b2bpricing.NewGroupPrice(uuid.NewString(), uuid.NewString(), uuid.NewString(), "", amount)
	if err == nil {
		t.Fatal("expected error for negative amount")
	}
}
