package checkout_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/checkout"
	orderapp "github.com/akarso/shopanda/internal/application/order"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/migrate"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// PR-1912: create_order counts the cart coupon's use with the order (real
// Postgres orders + coupons, one transaction); order.failed gives it back once.

type couponCheckoutDB struct {
	db         *sql.DB
	orders     *postgres.OrderRepo
	coupons    *postgres.CouponRepo
	customerID string
}

func openCouponCheckoutDB(t *testing.T) couponCheckoutDB {
	t.Helper()
	dsn := os.Getenv("SHOPANDA_TEST_DSN")
	if dsn == "" {
		t.Skip("SHOPANDA_TEST_DSN not set")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.Ping(); err != nil {
		t.Fatal(err)
	}
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	orders, err := postgres.NewOrderRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	coupons, err := postgres.NewCouponRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	customerID := "cust-1912-" + id.New()
	t.Cleanup(func() { db.Exec(`DELETE FROM orders WHERE customer_id = $1`, customerID) })
	return couponCheckoutDB{db: db, orders: orders, coupons: coupons, customerID: customerID}
}

func (f couponCheckoutDB) coupon(t *testing.T, code string, limit int) {
	t.Helper()
	ctx := context.Background()
	promos, err := postgres.NewPromotionRepo(f.db)
	if err != nil {
		t.Fatal(err)
	}
	p, err := promotion.NewPromotion(id.New(), "PR-1912 "+code, promotion.TypeCart)
	if err != nil {
		t.Fatal(err)
	}
	if err := promos.Save(ctx, &p); err != nil {
		t.Fatalf("save promotion: %v", err)
	}
	t.Cleanup(func() { f.db.Exec(`DELETE FROM promotions WHERE id = $1`, p.ID) })
	c, err := promotion.NewCoupon(id.New(), code, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	c.UsageLimit = limit
	if err := f.coupons.Save(ctx, &c); err != nil {
		t.Fatalf("save coupon: %v", err)
	}
}

func (f couponCheckoutDB) usageCount(t *testing.T, code string) int {
	t.Helper()
	var n int
	if err := f.db.QueryRow(`SELECT usage_count FROM coupons WHERE code = $1`, code).Scan(&n); err != nil {
		t.Fatalf("usage_count: %v", err)
	}
	return n
}

func (f couponCheckoutDB) orderCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.db.QueryRow(`SELECT count(*) FROM orders WHERE customer_id = $1`, f.customerID).Scan(&n); err != nil {
		t.Fatalf("count orders: %v", err)
	}
	return n
}

func (f couponCheckoutDB) step() *checkout.CreateOrderStep {
	variants := &mockVariantRepo037{variants: variantMap037("v1")}
	return checkout.NewCreateOrderStep(f.orders, variants, nil, nil, idleProducts(), idleComponents(), idlePrices()).
		WithCouponUsage(f.coupons, f.db)
}

func (f couponCheckoutDB) checkout(t *testing.T, code string) (*checkout.Context, error) {
	t.Helper()
	cctx := checkout.NewContext("cart-1912", f.customerID, "EUR")
	attachCreateOrderInput(cctx)
	cctx.Cart = cartWithItems037(t, f.customerID, "v1")
	if err := cctx.Cart.ApplyCoupon(code); err != nil {
		t.Fatalf("ApplyCoupon: %v", err)
	}
	cctx.SetMeta("pricing", pricingContext037(t, "v1"))
	return cctx, f.step().Execute(context.Background(), cctx)
}

func TestCreateOrderStep_Postgres_SingleUseCouponOnce(t *testing.T) {
	f := openCouponCheckoutDB(t)
	f.coupon(t, "ONE1912", 1)

	cctx, err := f.checkout(t, "ONE1912")
	if err != nil {
		t.Fatalf("first checkout: %v", err)
	}
	if got := f.usageCount(t, "ONE1912"); got != 1 {
		t.Fatalf("usage_count = %d after first order, want 1", got)
	}
	stored, err := f.orders.FindByID(context.Background(), cctx.Order.ID)
	if err != nil || stored == nil {
		t.Fatalf("FindByID = %v, %v", stored, err)
	}
	if stored.CouponCode != "ONE1912" {
		t.Fatalf("order coupon_code = %q, want ONE1912", stored.CouponCode)
	}

	_, err = f.checkout(t, "ONE1912")
	if err == nil {
		t.Fatal("second checkout succeeded with a used-up single-use coupon")
	}
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Code != apperror.CodeConflict || appErr.Message != checkout.CouponNoLongerAvailableMessage {
		t.Fatalf("err = %v, want conflict %q", err, checkout.CouponNoLongerAvailableMessage)
	}
	if got := f.orderCount(t); got != 1 {
		t.Fatalf("orders = %d, want 1 (second checkout must not save an order)", got)
	}
	if got := f.usageCount(t, "ONE1912"); got != 1 {
		t.Fatalf("usage_count = %d after refused checkout, want 1", got)
	}
}

func TestCreateOrderStep_Postgres_FailedOrderReleasesUseOnce(t *testing.T) {
	f := openCouponCheckoutDB(t)
	f.coupon(t, "MANY1912", 0)

	first, err := f.checkout(t, "MANY1912")
	if err != nil {
		t.Fatalf("first checkout: %v", err)
	}
	if _, err := f.checkout(t, "MANY1912"); err != nil {
		t.Fatalf("second checkout: %v", err)
	}
	if got := f.usageCount(t, "MANY1912"); got != 2 {
		t.Fatalf("usage_count = %d, want 2 (unlimited keeps counting)", got)
	}

	ctx := context.Background()
	orderID := first.Order.ID
	if changed, err := f.orders.FailIfPending(ctx, orderID); err != nil || !changed {
		t.Fatalf("FailIfPending = %v, %v", changed, err)
	}
	bus := event.NewBus(testLogger())
	bus.OnAsync(order.EventOrderFailed, checkout.NewCouponUseReleaser(f.coupons, testLogger()).HandleOrderFailed)
	for i := 0; i < 2; i++ {
		if err := orderapp.PublishFailed(ctx, bus, "test", orderID, "pending", "failed"); err != nil {
			t.Fatalf("publish order.failed: %v", err)
		}
	}
	bus.Drain(5 * time.Second)

	if got := f.usageCount(t, "MANY1912"); got != 1 {
		t.Fatalf("usage_count = %d after order.failed twice, want 1 (released once)", got)
	}
}
