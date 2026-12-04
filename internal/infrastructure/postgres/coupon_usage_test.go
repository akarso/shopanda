package postgres_test

import (
	"context"
	"database/sql"
	"sync"
	"testing"

	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
)

// PR-1912: coupon uses are counted atomically at order creation and given
// back once when the order fails.

type couponUsageFixture struct {
	db   *sql.DB
	repo *postgres.CouponRepo
}

func newCouponUsageFixture(t *testing.T) couponUsageFixture {
	t.Helper()
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM coupons")
		db.Exec("DELETE FROM promotions")
	})
	repo, err := postgres.NewCouponRepo(db)
	if err != nil {
		t.Fatalf("NewCouponRepo: %v", err)
	}
	return couponUsageFixture{db: db, repo: repo}
}

func (f couponUsageFixture) coupon(t *testing.T, code string, limit int, active bool) *promotion.Coupon {
	t.Helper()
	c := mustNewCoupon(t, code, seedPromotion(t, f.db))
	c.UsageLimit = limit
	c.Active = active
	if err := f.repo.Save(context.Background(), &c); err != nil {
		t.Fatalf("Save coupon: %v", err)
	}
	return &c
}

func (f couponUsageFixture) count(t *testing.T, code string) int {
	t.Helper()
	var n int
	if err := f.db.QueryRow(`SELECT usage_count FROM coupons WHERE code = $1`, code).Scan(&n); err != nil {
		t.Fatalf("usage_count %s: %v", code, err)
	}
	return n
}

func (f couponUsageFixture) consume(t *testing.T, code string) bool {
	t.Helper()
	ok, err := f.repo.ConsumeUse(context.Background(), code)
	if err != nil {
		t.Fatalf("ConsumeUse(%s): %v", code, err)
	}
	return ok
}

// order seeds an order with the given status and coupon code (empty = none).
func (f couponUsageFixture) order(t *testing.T, status, code string) string {
	t.Helper()
	orderID := seedOrderForInvoice(t, f.db)
	t.Cleanup(func() { f.db.Exec("DELETE FROM orders WHERE id = $1", orderID) })
	var coupon interface{}
	if code != "" {
		coupon = code
	}
	mustExec(t, f.db, "UPDATE orders SET status = $1, coupon_code = $2 WHERE id = $3", status, coupon, orderID)
	return orderID
}

func TestCouponRepo_ConsumeUse_StopsAtLimit(t *testing.T) {
	f := newCouponUsageFixture(t)
	f.coupon(t, "ONCE1912", 1, true)

	if !f.consume(t, "ONCE1912") {
		t.Fatal("first use refused, want counted")
	}
	if f.consume(t, "once1912") {
		t.Fatal("second use counted past usage_limit 1")
	}
	if got := f.count(t, "ONCE1912"); got != 1 {
		t.Fatalf("usage_count = %d, want 1", got)
	}
}

func TestCouponRepo_ConsumeUse_ConcurrentExactlyLimit(t *testing.T) {
	f := newCouponUsageFixture(t)
	const limit, workers = 3, 12
	f.coupon(t, "RACE1912", limit, true)

	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	succeeded := 0
	var errs []error
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			ok, err := f.repo.ConsumeUse(context.Background(), "RACE1912")
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			if ok {
				succeeded++
			}
		}()
	}
	close(start)
	wg.Wait()

	if len(errs) > 0 {
		t.Fatalf("ConsumeUse errors: %v", errs)
	}
	if succeeded != limit {
		t.Fatalf("successful uses = %d, want %d", succeeded, limit)
	}
	if got := f.count(t, "RACE1912"); got != limit {
		t.Fatalf("usage_count = %d, want %d", got, limit)
	}
}

func TestCouponRepo_ConsumeUse_UnlimitedKeepsCounting(t *testing.T) {
	f := newCouponUsageFixture(t)
	f.coupon(t, "FREE1912", 0, true)
	for i := 0; i < 5; i++ {
		if !f.consume(t, "FREE1912") {
			t.Fatalf("use %d refused on an unlimited coupon", i+1)
		}
	}
	if got := f.count(t, "FREE1912"); got != 5 {
		t.Fatalf("usage_count = %d, want 5", got)
	}
}

func TestCouponRepo_ConsumeUse_InactiveOrUnknownRefused(t *testing.T) {
	f := newCouponUsageFixture(t)
	f.coupon(t, "OFF1912", 0, false)
	if f.consume(t, "OFF1912") {
		t.Fatal("inactive coupon counted")
	}
	if got := f.count(t, "OFF1912"); got != 0 {
		t.Fatalf("usage_count = %d, want 0", got)
	}
	if f.consume(t, "NOPE1912") {
		t.Fatal("unknown coupon counted")
	}
	if f.consume(t, "  ") {
		t.Fatal("blank code counted")
	}
}

func TestCouponRepo_ReleaseOrderUse_Once(t *testing.T) {
	f := newCouponUsageFixture(t)
	ctx := context.Background()
	f.coupon(t, "BACK1912", 0, true)
	f.consume(t, "BACK1912")
	f.consume(t, "BACK1912")

	failed := f.order(t, "failed", "BACK1912")
	released, err := f.repo.ReleaseOrderUse(ctx, failed)
	if err != nil || !released {
		t.Fatalf("first release = %v, %v; want true", released, err)
	}
	released, err = f.repo.ReleaseOrderUse(ctx, failed)
	if err != nil || released {
		t.Fatalf("second release = %v, %v; want false", released, err)
	}
	if got := f.count(t, "BACK1912"); got != 1 {
		t.Fatalf("usage_count = %d, want 1 (released once)", got)
	}

	pending := f.order(t, "pending", "BACK1912")
	noCoupon := f.order(t, "failed", "")
	for _, orderID := range []string{pending, noCoupon} {
		released, err := f.repo.ReleaseOrderUse(ctx, orderID)
		if err != nil || released {
			t.Fatalf("release(%s) = %v, %v; want false", orderID, released, err)
		}
	}
	if got := f.count(t, "BACK1912"); got != 1 {
		t.Fatalf("usage_count = %d, want 1", got)
	}
}

func TestCouponRepo_SaveKeepsUsageCount(t *testing.T) {
	f := newCouponUsageFixture(t)
	ctx := context.Background()
	stale := f.coupon(t, "EDIT1912", 5, true)
	f.consume(t, "EDIT1912")
	f.consume(t, "EDIT1912")

	// Admin edit from a read taken before the two uses.
	stale.UsageLimit = 10
	if err := f.repo.Save(ctx, stale); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := f.repo.FindByCode(ctx, "EDIT1912")
	if err != nil || got == nil {
		t.Fatalf("FindByCode = %v, %v", got, err)
	}
	if got.UsageCount != 2 {
		t.Fatalf("usage_count = %d after admin update, want 2", got.UsageCount)
	}
	if got.UsageLimit != 10 {
		t.Fatalf("usage_limit = %d, want 10", got.UsageLimit)
	}
}
