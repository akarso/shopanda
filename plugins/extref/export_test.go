package extref

import (
	"context"

	"github.com/akarso/shopanda/pkg/extapi"
)

func QuotePickupForTest(fields map[string]any) (extapi.ShippingQuote, error) {
	return quotePickup(context.Background(), extapi.ShippingQuoteRequest{Fields: fields})
}

func InitiateCODForTest(id string) (extapi.PaymentResult, error) {
	return initiateCOD(context.Background(), extapi.PaymentRequest{PaymentID: id})
}
