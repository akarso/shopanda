package postgres_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1904: reservations linked to an order, confirmed on paid, released on
// failed, and the expiry sweep safety net for paid orders.

type orderReservationFixture struct {
	db        *sql.DB
	repo      *postgres.ReservationRepo
	stockRepo *postgres.StockRepo
	variantID string
}

func newOrderReservationFixture(t *testing.T, stock int) orderReservationFixture {
	t.Helper()
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM reservations")
		db.Exec("DELETE FROM stock")
		db.Exec("DELETE FROM orders")
	})
	vid := seedVariant(t, db)
	stockRepo, err := postgres.NewStockRepo(db)
	if err != nil {
		t.Fatalf("NewStockRepo: %v", err)
	}
	seedStock(t, stockRepo, vid, stock)
	repo, err := postgres.NewReservationRepo(db)
	if err != nil {
		t.Fatalf("NewReservationRepo: %v", err)
	}
	return orderReservationFixture{db: db, repo: repo, stockRepo: stockRepo, variantID: vid}
}

func (f orderReservationFixture) reserve(t *testing.T, qty int, expiresAt time.Time) string {
	t.Helper()
	res, err := inventory.NewReservation(id.New(), f.variantID, qty, expiresAt)
	if err != nil {
		t.Fatalf("NewReservation: %v", err)
	}
	if err := f.repo.Reserve(context.Background(), &res); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	return res.ID
}

func (f orderReservationFixture) order(t *testing.T, status string) string {
	t.Helper()
	orderID := seedOrderForInvoice(t, f.db)
	if status != "" && status != "pending" {
		mustExec(t, f.db, "UPDATE orders SET status = $1 WHERE id = $2", status, orderID)
	}
	return orderID
}

func (f orderReservationFixture) stock(t *testing.T) int {
	t.Helper()
	entry, err := f.stockRepo.GetStock(context.Background(), f.variantID)
	if err != nil {
		t.Fatalf("GetStock: %v", err)
	}
	return entry.Quantity
}

type reservationRow struct {
	status    string
	orderID   sql.NullString
	expiresAt time.Time
}

func (f orderReservationFixture) row(t *testing.T, reservationID string) reservationRow {
	t.Helper()
	var r reservationRow
	err := f.db.QueryRow(`SELECT status, order_id::text, expires_at FROM reservations WHERE id = $1`, reservationID).
		Scan(&r.status, &r.orderID, &r.expiresAt)
	if err != nil {
		t.Fatalf("select reservation %s: %v", reservationID, err)
	}
	return r
}

func TestReservationRepo_LinkToOrder_OnlyActiveHolds(t *testing.T) {
	f := newOrderReservationFixture(t, 10)
	ctx := context.Background()
	active := f.reserve(t, 2, time.Now().Add(15*time.Minute))
	released := f.reserve(t, 1, time.Now().Add(15*time.Minute))
	if err := f.repo.Release(ctx, released); err != nil {
		t.Fatalf("Release: %v", err)
	}
	orderID := f.order(t, "pending")
	window := time.Now().Add(inventory.OrderPaymentWindow).UTC().Truncate(time.Microsecond)

	n, err := f.repo.LinkToOrder(ctx, orderID, []string{active, released, "not-a-uuid"}, window)
	if err != nil {
		t.Fatalf("LinkToOrder: %v", err)
	}
	if n != 1 {
		t.Fatalf("linked = %d, want 1 (only the active hold)", n)
	}
	got := f.row(t, active)
	if !got.orderID.Valid || got.orderID.String != orderID {
		t.Errorf("active order_id = %v, want %s", got.orderID, orderID)
	}
	if !got.expiresAt.Equal(window) {
		t.Errorf("active expires_at = %v, want %v", got.expiresAt, window)
	}
	if rel := f.row(t, released); rel.orderID.Valid {
		t.Errorf("released hold order_id = %v, want NULL", rel.orderID)
	}

	// Re-link to the same order (create_order resume): still counted.
	n, err = f.repo.LinkToOrder(ctx, orderID, []string{active}, window)
	if err != nil || n != 1 {
		t.Fatalf("re-link = %d, %v; want 1, nil", n, err)
	}
	// Another order cannot take the hold.
	other := f.order(t, "pending")
	n, err = f.repo.LinkToOrder(ctx, other, []string{active}, window)
	if err != nil || n != 0 {
		t.Fatalf("link to other order = %d, %v; want 0, nil", n, err)
	}
	if got := f.row(t, active); got.orderID.String != orderID {
		t.Errorf("order_id after foreign link = %s, want %s", got.orderID.String, orderID)
	}
}

func TestReservationRepo_ConfirmForOrder_Idempotent(t *testing.T) {
	f := newOrderReservationFixture(t, 10)
	ctx := context.Background()
	orderID := f.order(t, "pending")
	a := f.reserve(t, 2, time.Now().Add(15*time.Minute))
	b := f.reserve(t, 1, time.Now().Add(15*time.Minute))
	unlinked := f.reserve(t, 1, time.Now().Add(15*time.Minute))
	if n, err := f.repo.LinkToOrder(ctx, orderID, []string{a, b}, time.Now().Add(inventory.OrderPaymentWindow)); err != nil || n != 2 {
		t.Fatalf("LinkToOrder = %d, %v", n, err)
	}

	n, err := f.repo.ConfirmForOrder(ctx, orderID)
	if err != nil || n != 2 {
		t.Fatalf("ConfirmForOrder = %d, %v; want 2, nil", n, err)
	}
	n, err = f.repo.ConfirmForOrder(ctx, orderID)
	if err != nil || n != 0 {
		t.Fatalf("second ConfirmForOrder = %d, %v; want 0, nil", n, err)
	}
	for _, rid := range []string{a, b} {
		if got := f.row(t, rid).status; got != "confirmed" {
			t.Errorf("reservation %s status = %s, want confirmed", rid, got)
		}
	}
	if got := f.row(t, unlinked).status; got != "active" {
		t.Errorf("unlinked status = %s, want active", got)
	}
	if got := f.stock(t); got != 6 {
		t.Errorf("stock = %d, want 6 (confirm does not change stock)", got)
	}
}

func TestReservationRepo_ReleaseForOrder_RestoresStockOnce(t *testing.T) {
	f := newOrderReservationFixture(t, 10)
	ctx := context.Background()
	orderID := f.order(t, "failed")
	a := f.reserve(t, 2, time.Now().Add(15*time.Minute))
	b := f.reserve(t, 3, time.Now().Add(15*time.Minute))
	if n, err := f.repo.LinkToOrder(ctx, orderID, []string{a, b}, time.Now().Add(inventory.OrderPaymentWindow)); err != nil || n != 2 {
		t.Fatalf("LinkToOrder = %d, %v", n, err)
	}
	if got := f.stock(t); got != 5 {
		t.Fatalf("stock before release = %d, want 5", got)
	}

	released, err := f.repo.ReleaseForOrder(ctx, orderID)
	if err != nil {
		t.Fatalf("ReleaseForOrder: %v", err)
	}
	if len(released) != 2 {
		t.Fatalf("released = %d, want 2", len(released))
	}
	total := 0
	for _, rr := range released {
		if rr.VariantID != f.variantID {
			t.Errorf("released variant = %s, want %s", rr.VariantID, f.variantID)
		}
		total += rr.Quantity
	}
	if total != 5 {
		t.Errorf("released quantity = %d, want 5", total)
	}
	if got := f.stock(t); got != 10 {
		t.Fatalf("stock after release = %d, want 10", got)
	}

	again, err := f.repo.ReleaseForOrder(ctx, orderID)
	if err != nil {
		t.Fatalf("second ReleaseForOrder: %v", err)
	}
	if len(again) != 0 {
		t.Errorf("second release = %d rows, want 0", len(again))
	}
	if got := f.stock(t); got != 10 {
		t.Errorf("stock after second release = %d, want 10 (restored once)", got)
	}
}

func TestReservationRepo_ReleaseForOrder_SkipsConfirmed(t *testing.T) {
	f := newOrderReservationFixture(t, 10)
	ctx := context.Background()
	orderID := f.order(t, "pending")
	a := f.reserve(t, 4, time.Now().Add(15*time.Minute))
	if n, err := f.repo.LinkToOrder(ctx, orderID, []string{a}, time.Now().Add(inventory.OrderPaymentWindow)); err != nil || n != 1 {
		t.Fatalf("LinkToOrder = %d, %v", n, err)
	}
	if _, err := f.repo.ConfirmForOrder(ctx, orderID); err != nil {
		t.Fatalf("ConfirmForOrder: %v", err)
	}
	released, err := f.repo.ReleaseForOrder(ctx, orderID)
	if err != nil || len(released) != 0 {
		t.Fatalf("ReleaseForOrder = %v, %v; want none", released, err)
	}
	if got := f.stock(t); got != 6 {
		t.Errorf("stock = %d, want 6", got)
	}
}

// F03 end-to-end: reserve 2 of 5, link to the order, run the sweep past the
// 15-minute checkout hold. The sold stock must stay deducted.
func TestReservationRepo_LinkedHoldSurvivesCheckoutSweep(t *testing.T) {
	f := newOrderReservationFixture(t, 5)
	ctx := context.Background()
	hold := f.reserve(t, 2, time.Now().Add(15*time.Minute))
	orderID := f.order(t, "pending")
	if n, err := f.repo.LinkToOrder(ctx, orderID, []string{hold}, time.Now().UTC().Add(inventory.OrderPaymentWindow)); err != nil || n != 1 {
		t.Fatalf("LinkToOrder = %d, %v", n, err)
	}

	released, err := f.repo.ReleaseExpiredBefore(ctx, time.Now().Add(16*time.Minute))
	if err != nil {
		t.Fatalf("ReleaseExpiredBefore: %v", err)
	}
	if len(released) != 0 {
		t.Fatalf("released = %d, want 0", len(released))
	}
	if got := f.stock(t); got != 3 {
		t.Fatalf("stock after sweep = %d, want 3", got)
	}
	if got := f.row(t, hold).status; got != "active" {
		t.Errorf("hold status = %s, want active (inside the payment window)", got)
	}
}

func TestReservationRepo_SweepConfirmsPaidOrderHold(t *testing.T) {
	f := newOrderReservationFixture(t, 10)
	ctx := context.Background()
	paidHold := f.reserve(t, 2, time.Now().Add(15*time.Minute))
	unpaidHold := f.reserve(t, 3, time.Now().Add(15*time.Minute))
	unlinkedHold := f.reserve(t, 1, time.Now().Add(-time.Minute))
	paidOrder := f.order(t, "pending")
	unpaidOrder := f.order(t, "pending")
	window := time.Now().UTC().Add(inventory.OrderPaymentWindow)
	if n, err := f.repo.LinkToOrder(ctx, paidOrder, []string{paidHold}, window); err != nil || n != 1 {
		t.Fatalf("link paid = %d, %v", n, err)
	}
	if n, err := f.repo.LinkToOrder(ctx, unpaidOrder, []string{unpaidHold}, window); err != nil || n != 1 {
		t.Fatalf("link unpaid = %d, %v", n, err)
	}
	// order.paid handler missed: the order is paid, the hold still active.
	mustExec(t, f.db, "UPDATE orders SET status = 'paid' WHERE id = $1", paidOrder)
	if got := f.stock(t); got != 4 {
		t.Fatalf("stock before sweep = %d, want 4", got)
	}

	released, err := f.repo.ReleaseExpiredBefore(ctx, time.Now().Add(inventory.OrderPaymentWindow+time.Hour))
	if err != nil {
		t.Fatalf("ReleaseExpiredBefore: %v", err)
	}
	if len(released) != 2 {
		t.Fatalf("released = %+v, want the unpaid and unlinked holds only", released)
	}
	total := 0
	for _, rr := range released {
		total += rr.Quantity
	}
	if total != 4 {
		t.Errorf("released quantity = %d, want 4 (3 unpaid + 1 unlinked)", total)
	}
	if got := f.row(t, paidHold).status; got != "confirmed" {
		t.Errorf("paid hold status = %s, want confirmed", got)
	}
	if got := f.row(t, unpaidHold).status; got != "released" {
		t.Errorf("unpaid hold status = %s, want released", got)
	}
	if got := f.row(t, unlinkedHold).status; got != "released" {
		t.Errorf("unlinked hold status = %s, want released", got)
	}
	if got := f.stock(t); got != 8 {
		t.Errorf("stock after sweep = %d, want 8 (paid 2 stay deducted)", got)
	}
}

// Confirmed paid holds count toward the batch size, so the sweep keeps going
// past a batch made only of paid holds.
func TestReservationRepo_SweepPaidHoldsDoNotEndBatchLoop(t *testing.T) {
	f := newOrderReservationFixture(t, 10)
	ctx := context.Background()
	f.repo.SetReservationExpiryBatchSizeForTest(2)
	paidOrder := f.order(t, "paid")
	p1 := f.reserve(t, 1, time.Now().Add(-3*time.Minute))
	p2 := f.reserve(t, 1, time.Now().Add(-2*time.Minute))
	unlinked := f.reserve(t, 1, time.Now().Add(-time.Minute))
	// Link keeps an expiry in the past so the first batch is both paid holds.
	if n, err := f.repo.LinkToOrder(ctx, paidOrder, []string{p1, p2}, time.Now().Add(-10*time.Minute)); err != nil || n != 2 {
		t.Fatalf("LinkToOrder = %d, %v", n, err)
	}

	released, err := f.repo.ReleaseExpiredBefore(ctx, time.Now())
	if err != nil {
		t.Fatalf("ReleaseExpiredBefore: %v", err)
	}
	if len(released) != 1 {
		t.Fatalf("released = %d, want 1 (the unlinked hold)", len(released))
	}
	if got := f.row(t, unlinked).status; got != "released" {
		t.Errorf("unlinked status = %s, want released", got)
	}
	for _, rid := range []string{p1, p2} {
		if got := f.row(t, rid).status; got != "confirmed" {
			t.Errorf("paid hold %s status = %s, want confirmed", rid, got)
		}
	}
	if got := f.stock(t); got != 8 {
		t.Errorf("stock = %d, want 8", got)
	}
}
