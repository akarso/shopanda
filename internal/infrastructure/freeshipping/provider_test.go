package freeshipping_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/infrastructure/freeshipping"
)

func TestFreeShipping_AlwaysZero(t *testing.T) {
	p := freeshipping.NewProvider()
	rate, err := p.CalculateRate(context.Background(), shipping.QuoteRequest{CartID: "c1", Currency: "PLN", ItemCount: 5, SubtotalMinor: 99999})
	if err != nil || rate.Cost.Amount() != 0 || rate.Cost.Currency() != "PLN" || rate.ProviderRef != "free_shipping:c1" || rate.Label != "Free shipping" || p.Method() != shipping.MethodFreeShipping {
		t.Fatalf("rate = %+v, err = %v", rate, err)
	}
	if _, err := p.CalculateRate(context.Background(), shipping.QuoteRequest{Currency: "pln"}); err == nil {
		t.Fatal("expected an error for an invalid currency")
	}
}

func TestFreeShipping_SchemaIsDisabledWithoutFields(t *testing.T) {
	s := freeshipping.Schema()
	if s.DefaultEnabled || len(s.Fields) != 0 || s.DefaultTitle != "Free shipping" {
		t.Fatalf("schema = %+v", s)
	}
}
