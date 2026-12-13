package checkout_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/application/checkout"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
)

type allowAllBackorders struct{ limit *int }

func (a allowAllBackorders) BackorderPolicy(context.Context, string) (inventory.BackorderPolicy, error) {
	return inventory.BackorderPolicy{Allowed: true, Limit: a.limit}, nil
}

func (a allowAllBackorders) BackorderPolicies(_ context.Context, ids []string) (map[string]inventory.BackorderPolicy, error) {
	out := map[string]inventory.BackorderPolicy{}
	for _, id := range ids {
		out[id] = inventory.BackorderPolicy{Allowed: true, Limit: a.limit}
	}
	return out, nil
}

// backorderingRepo reports every unit of a hold with a negative floor as
// backordered, like Postgres at zero stock.
type backorderingRepo struct{ mockReservationRepo }

func (r *backorderingRepo) Reserve(ctx context.Context, res *inventory.Reservation) error {
	if res.Floor < 0 {
		res.Backordered = res.Quantity
	}
	return r.mockReservationRepo.Reserve(ctx, res)
}

// PR-1982: holds carry the product's backorder floor and the step records
// the backordered units per variant.
func TestReserveInventoryStep_BackorderFloor(t *testing.T) {
	limit := 5
	repo := &backorderingRepo{}
	step := newPermissiveReserveStep(repo, checkout.WithBackorders(allowAllBackorders{limit: &limit}))
	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems037(t, "cust-1", "v1")

	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(repo.reserved) != 1 || repo.reserved[0].Floor != -5 {
		t.Fatalf("reserved = %+v, want one hold with floor -5", repo.reserved)
	}
	raw, _ := cctx.GetMeta(checkout.BackorderedVariantQtyMeta)
	if m, ok := raw.(map[string]int); !ok || m["v1"] != 2 {
		t.Fatalf("backordered meta = %#v, want v1=2", raw)
	}

	// Without WithBackorders the floor stays 0.
	plain := &mockReservationRepo{}
	if err := newPermissiveReserveStep(plain).Execute(context.Background(), func() *checkout.Context {
		c := checkout.NewContext("cart-2", "cust-1", "EUR")
		c.Cart = cartWithItems037(t, "cust-1", "v1")
		return c
	}()); err != nil {
		t.Fatalf("Execute plain: %v", err)
	}
	if plain.reserved[0].Floor != 0 {
		t.Fatalf("plain floor = %d, want 0", plain.reserved[0].Floor)
	}
}

func TestMarkBackorderedLines(t *testing.T) {
	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.SetMeta(checkout.BackorderedVariantQtyMeta, map[string]int{"v1": 5})
	item, err := order.NewItem("v1", "SKU", "Name", 3, shared.MustNewMoney(100, "EUR"))
	if err != nil {
		t.Fatal(err)
	}
	items := []order.Item{item}
	checkout.MarkBackorderedLinesForTest(cctx, items)
	if items[0].BackorderedQty != 3 {
		t.Fatalf("BackorderedQty = %d, want 3 (capped at line quantity)", items[0].BackorderedQty)
	}
}
