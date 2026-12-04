package postgres_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
)

var _ order.ConditionalStatusWriter = (*postgres.OrderRepo)(nil)

func TestOrderRepo_UpdateStatusIf(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM order_items")
		db.Exec("DELETE FROM orders")
	})

	repo, err := postgres.NewOrderRepo(db)
	if err != nil {
		t.Fatalf("NewOrderRepo: %v", err)
	}
	ctx := context.Background()

	// pending → paid applies when the stored status matches.
	o := mustNewOrder(t, "cust-1", "EUR")
	if err := repo.Save(ctx, &o); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := o.SettlePayment(); err != nil {
		t.Fatalf("SettlePayment: %v", err)
	}
	applied, err := repo.UpdateStatusIf(ctx, &o, order.OrderStatusPending)
	if err != nil || !applied {
		t.Fatalf("UpdateStatusIf pending = %v err=%v, want true", applied, err)
	}
	got, err := repo.FindByID(ctx, o.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.Status() != order.OrderStatusPaid {
		t.Fatalf("status = %q, want paid", got.Status())
	}
	// Second write with a stale expected status does not apply.
	applied, err = repo.UpdateStatusIf(ctx, &o, order.OrderStatusPending)
	if err != nil || applied {
		t.Fatalf("UpdateStatusIf stale = %v err=%v, want false", applied, err)
	}

	// Settle after FailIfPending does not overwrite failed.
	f := mustNewOrder(t, "cust-1", "EUR")
	if err := repo.Save(ctx, &f); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := repo.FindByID(ctx, f.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if changed, err := repo.FailIfPending(ctx, f.ID); err != nil || !changed {
		t.Fatalf("FailIfPending = %v err=%v, want true", changed, err)
	}
	if err := loaded.SettlePayment(); err != nil {
		t.Fatalf("SettlePayment: %v", err)
	}
	applied, err = repo.UpdateStatusIf(ctx, loaded, order.OrderStatusPending)
	if err != nil || applied {
		t.Fatalf("UpdateStatusIf after fail = %v err=%v, want false", applied, err)
	}
	got, err = repo.FindByID(ctx, f.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.Status() != order.OrderStatusFailed {
		t.Fatalf("status = %q, want failed", got.Status())
	}

	// A paid order cannot be failed by FailIfPending any more.
	if changed, err := repo.FailIfPending(ctx, o.ID); err != nil || changed {
		t.Fatalf("FailIfPending on paid = %v err=%v, want false", changed, err)
	}

	// Unknown order id: no row, no error.
	ghost := mustNewOrder(t, "cust-1", "EUR")
	applied, err = repo.UpdateStatusIf(ctx, &ghost, order.OrderStatusPending)
	if err != nil || applied {
		t.Fatalf("UpdateStatusIf unknown = %v err=%v, want false", applied, err)
	}
}
