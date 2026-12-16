package storefront

import (
	"time"

	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
)

type returnItemResp struct {
	VariantID string `json:"variant_id"`
	SKU       string `json:"sku"`
	Name      string `json:"name"`
	Quantity  int    `json:"quantity"`
	UnitPrice int64  `json:"unit_price"`
	// RefundAmount is the line's share of the order line net (PR-1917).
	RefundAmount int64 `json:"refund_amount"`
	// RefundTaxAmount is the line's share of the order line VAT (PR-1926).
	RefundTaxAmount int64  `json:"refund_tax_amount"`
	Currency        string `json:"currency"`
}

// ReturnResponse is the JSON shape of a return, for handlers that add
// fields to it.
type ReturnResponse = returnResp

type returnResp struct {
	ID         string           `json:"id"`
	OrderID    string           `json:"order_id"`
	CustomerID string           `json:"customer_id"`
	Reason     string           `json:"reason"`
	Status     string           `json:"status"`
	Currency   string           `json:"currency"`
	Items      []returnItemResp `json:"items"`
	// GoodsAmount is the sum of the lines' refund_amount (net).
	GoodsAmount int64 `json:"goods_amount"`
	// GoodsTaxAmount is the sum of the lines' refund_tax_amount (VAT).
	GoodsTaxAmount int64 `json:"goods_tax_amount"`
	// ShippingAmount and ShippingTaxAmount are the shipping and its VAT
	// refunded with this return (only on the return that completes a full
	// order return; else 0).
	ShippingAmount    int64 `json:"shipping_amount"`
	ShippingTaxAmount int64 `json:"shipping_tax_amount"`
	// TotalAmount is the refund total sent to the payment provider:
	// goods + goods VAT + shipping + shipping VAT (PR-1926).
	TotalAmount int64 `json:"total_amount"`
	// CardRefundAmount and StoreCreditRefundAmount are how the refund was
	// split between the card and store credit (PR-1929, D10); both 0 until
	// the return is refunded.
	CardRefundAmount        int64  `json:"card_refund_amount"`
	StoreCreditRefundAmount int64  `json:"store_credit_refund_amount"`
	RestockedAt             string `json:"restocked_at,omitempty"`
	RefundedAt              string `json:"refunded_at,omitempty"`
	CreatedAt               string `json:"created_at"`
	UpdatedAt               string `json:"updated_at"`
}

func ToReturnResponse(ret *domainReturns.Return) returnResp {
	items := make([]returnItemResp, 0, len(ret.Items()))
	var goods, goodsTax int64
	for _, item := range ret.Items() {
		var refund int64
		if line, err := item.LineTotal(); err == nil {
			refund = line.Amount()
			goods += refund
		}
		tax := item.RefundTax().Amount()
		goodsTax += tax
		items = append(items, returnItemResp{
			VariantID:       item.VariantID,
			SKU:             item.SKU,
			Name:            item.Name,
			Quantity:        item.Quantity,
			UnitPrice:       item.UnitPrice.Amount(),
			RefundAmount:    refund,
			RefundTaxAmount: tax,
			Currency:        item.UnitPrice.Currency(),
		})
	}
	shipping := ret.ShippingRefundAmount().Amount()
	shippingTax := ret.ShippingTaxRefundAmount().Amount()
	resp := returnResp{
		ID:                ret.ID,
		OrderID:           ret.OrderID,
		CustomerID:        ret.CustomerID,
		Reason:            ret.Reason,
		Status:            string(ret.Status()),
		Currency:          ret.Currency,
		Items:             items,
		GoodsAmount:       goods,
		GoodsTaxAmount:    goodsTax,
		ShippingAmount:    shipping,
		ShippingTaxAmount: shippingTax,
		TotalAmount:       goods + goodsTax + shipping + shippingTax,
		CreatedAt:         ret.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:         ret.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if ret.Status() == domainReturns.StatusRefunded {
		if split, err := ret.RefundedSplit(); err == nil {
			resp.CardRefundAmount = split.Card
			resp.StoreCreditRefundAmount = split.StoreCredit
		}
	}
	if ret.RestockedAt != nil {
		resp.RestockedAt = ret.RestockedAt.UTC().Format(time.RFC3339)
	}
	if ret.RefundedAt != nil {
		resp.RefundedAt = ret.RefundedAt.UTC().Format(time.RFC3339)
	}
	return resp
}

func ToReturnResponses(list []domainReturns.Return) []returnResp {
	out := make([]returnResp, 0, len(list))
	for i := range list {
		out = append(out, ToReturnResponse(&list[i]))
	}
	return out
}
