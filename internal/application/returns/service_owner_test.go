package returns_test

import (
	"context"
	"errors"
	"testing"

	returnsApp "github.com/akarso/shopanda/internal/application/returns"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// PR-1933 (F17): only the order's owner reads returnable lines, files a
// return or lists the order's returns. A guest order (no customer) and an
// empty caller id are refused like a foreign order.

func guestPaidOrder(t *testing.T) *order.Order {
	t.Helper()
	item, err := order.NewItem("v1", "SKU-1", "Widget", 2, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	item.Restockable = true
	ord, err := order.NewOrder("o1", "", "guest@example.com", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := ord.Confirm(); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if err := ord.MarkPaid(); err != nil {
		t.Fatalf("MarkPaid: %v", err)
	}
	return &ord
}

func assertAppError(t *testing.T, op string, err error, code apperror.Code, msg string) {
	t.Helper()
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Code != code || appErr.Message != msg {
		t.Fatalf("%s: err = %v, want %s %q", op, err, code, msg)
	}
}

func TestService_NonOwnerRefused(t *testing.T) {
	cases := []struct {
		name     string
		order    func(*testing.T) *order.Order
		customer string
	}{
		{"guest order, signed-in customer", guestPaidOrder, "cB"},
		{"guest order, empty customer", guestPaidOrder, ""},
		{"owned order, empty customer", paidOrder, ""},
		{"owned order, other customer", paidOrder, "cB"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			returns := newMemReturnRepo()
			svc := newService(t, &memOrderRepo{order: tc.order(t)}, returns, &memStockRepo{qty: map[string]int{"v1": 5}}, &memPaymentRepo{}, nil)

			_, err := svc.ReturnableLines(ctx, "o1", tc.customer)
			assertAppError(t, "ReturnableLines", err, apperror.CodeForbidden, "order not found")

			_, err = svc.ListByOrderForCustomer(ctx, "o1", tc.customer)
			assertAppError(t, "ListByOrderForCustomer", err, apperror.CodeForbidden, "order not found")

			_, err = svc.RequestReturn(ctx, "o1", tc.customer, "damaged", []returnsApp.RequestLine{{VariantID: "v1", Quantity: 1}})
			assertAppError(t, "RequestReturn", err, apperror.CodeValidation, "order does not belong to customer")
			if len(returns.byID) != 0 {
				t.Fatalf("return persisted for non-owner: %d", len(returns.byID))
			}
		})
	}
}

func TestService_OwnerOnOwnOrder(t *testing.T) {
	ctx := context.Background()
	returns := newMemReturnRepo()
	svc := newService(t, &memOrderRepo{order: paidOrder(t)}, returns, &memStockRepo{qty: map[string]int{"v1": 5}}, &memPaymentRepo{}, nil)

	lines, err := svc.ReturnableLines(ctx, "o1", "c1")
	if err != nil || len(lines) != 1 || lines[0].Returnable != 2 {
		t.Fatalf("ReturnableLines = %+v, %v", lines, err)
	}
	ret, err := svc.RequestReturn(ctx, "o1", "c1", "damaged", []returnsApp.RequestLine{{VariantID: "v1", Quantity: 1}})
	if err != nil {
		t.Fatalf("RequestReturn: %v", err)
	}
	if ret.CustomerID != "c1" {
		t.Fatalf("return customer = %q, want c1", ret.CustomerID)
	}
	list, err := svc.ListByOrderForCustomer(ctx, "o1", "c1")
	if err != nil || len(list) != 1 {
		t.Fatalf("ListByOrderForCustomer = %d, %v", len(list), err)
	}
}

func TestService_ClaimedGuestOrder_OwnerCanReturn(t *testing.T) {
	ctx := context.Background()
	ord := guestPaidOrder(t)
	if err := ord.LinkToCustomer("cA"); err != nil {
		t.Fatalf("LinkToCustomer: %v", err)
	}
	returns := newMemReturnRepo()
	svc := newService(t, &memOrderRepo{order: ord}, returns, &memStockRepo{qty: map[string]int{"v1": 5}}, &memPaymentRepo{}, nil)

	if _, err := svc.ReturnableLines(ctx, "o1", "cA"); err != nil {
		t.Fatalf("ReturnableLines: %v", err)
	}
	ret, err := svc.RequestReturn(ctx, "o1", "cA", "damaged", []returnsApp.RequestLine{{VariantID: "v1", Quantity: 1}})
	if err != nil {
		t.Fatalf("RequestReturn: %v", err)
	}
	if ret.CustomerID != "cA" {
		t.Fatalf("return customer = %q, want cA", ret.CustomerID)
	}
	_, err = svc.RequestReturn(ctx, "o1", "cB", "damaged", []returnsApp.RequestLine{{VariantID: "v1", Quantity: 1}})
	assertAppError(t, "RequestReturn other customer", err, apperror.CodeValidation, "order does not belong to customer")
}

// PR-1999: ownership is checked before payment status, so a foreign order
// answers the same whether it is paid or not.
func TestService_RequestReturn_ForeignOrderSameAnswerWhateverStatus(t *testing.T) {
	unpaidOrder := func(t *testing.T) *order.Order {
		t.Helper()
		item, err := order.NewItem("v1", "SKU-1", "Widget", 2, shared.MustNewMoney(1000, "EUR"))
		if err != nil {
			t.Fatalf("NewItem: %v", err)
		}
		ord, err := order.NewOrder("o1", "c1", "", "EUR", []order.Item{item})
		if err != nil {
			t.Fatalf("NewOrder: %v", err)
		}
		return &ord
	}
	request := func(ord *order.Order) error {
		svc := newService(t, &memOrderRepo{order: ord}, newMemReturnRepo(), &memStockRepo{qty: map[string]int{"v1": 5}}, &memPaymentRepo{}, nil)
		_, err := svc.RequestReturn(context.Background(), "o1", "cB", "damaged", []returnsApp.RequestLine{{VariantID: "v1", Quantity: 1}})
		return err
	}

	paidErr := request(paidOrder(t))
	unpaidErr := request(unpaidOrder(t))

	assertAppError(t, "RequestReturn foreign paid", paidErr, apperror.CodeValidation, "order does not belong to customer")
	assertAppError(t, "RequestReturn foreign unpaid", unpaidErr, apperror.CodeValidation, "order does not belong to customer")
}
