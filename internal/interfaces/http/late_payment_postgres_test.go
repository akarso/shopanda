package http_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/checkout"
	inventoryapp "github.com/akarso/shopanda/internal/application/inventory"
	orderapp "github.com/akarso/shopanda/internal/application/order"
	storecreditapp "github.com/akarso/shopanda/internal/application/storecredit"
	"github.com/akarso/shopanda/internal/domain/assignment"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/infrastructure/webhook"
	shophttp "github.com/akarso/shopanda/internal/interfaces/http"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/migrate"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// PR-1920 (F08, D8): a declined card fails the payment and the order
// (stock released, store credit restored, coupon use given back). A retry
// on the same PaymentIntent then succeeds: the order is revived when it can
// take its stock and credit back, otherwise the payment is refunded. Real
// Postgres repositories, the real failed-payment compensation and
// order.failed handlers (sync), and the generic payment webhook handler.
//
// The payment is stored as method "manual": migration 012 allows only that
// method in payments.method, so a Stripe payment row cannot be stored in
// Postgres (separate finding). The Stripe handler shares LatePayment and is
// covered with in-memory repositories in late_payment_stripe_test.go.

const (
	lateStock      = 10
	lateQty        = 2
	lateUnitPrice  = 1000 // EUR minor units; order total 2000
	lateCredit     = 500  // store credit applied at checkout
	lateStartFunds = 800  // credit balance before checkout
)

type lateRefunder struct {
	mu    sync.Mutex
	calls []string
	err   error
}

func (r *lateRefunder) Refund(_ context.Context, providerRef string, amount int64, currency string, _ string) (payment.RefundResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return payment.RefundResult{}, r.err
	}
	r.calls = append(r.calls, providerRef+":"+currency)
	_ = amount
	return payment.RefundResult{ProviderRef: "re_" + providerRef}, nil
}

func (r *lateRefunder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

type lateLog struct {
	mu     sync.Mutex
	errors []string
	warns  []string
}

func (l *lateLog) Info(string, map[string]interface{}) {}
func (l *lateLog) Warn(e string, _ map[string]interface{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.warns = append(l.warns, e)
}
func (l *lateLog) Error(e string, _ error, _ map[string]interface{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.errors = append(l.errors, e)
}
func (l *lateLog) has(list *[]string, e string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, x := range *list {
		if x == e {
			return true
		}
	}
	return false
}

type lateFixture struct {
	t          *testing.T
	db         *sql.DB
	mux        *http.ServeMux
	refunder   *lateRefunder
	log        *lateLog
	payments   *postgres.PaymentRepo
	orders     *postgres.OrderRepo
	credits    *postgres.StoreCreditRepo
	coupons    *postgres.CouponRepo
	customerID string
	variantID  string
	orderID    string
	paymentID  string
	couponCode string
	paidMu     sync.Mutex
	paid       int
}

func openLateDB(t *testing.T) *sql.DB {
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
	return db
}

// newLateFixture seeds a checked-out order: stock reserved and linked,
// store credit redeemed, optional coupon use counted, pending Stripe payment.
func newLateFixture(t *testing.T, couponLimit int) *lateFixture {
	t.Helper()
	db := openLateDB(t)
	ctx := context.Background()
	f := &lateFixture{t: t, db: db, refunder: &lateRefunder{}, log: &lateLog{}}

	must := func(err error, what string) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	customers, err := postgres.NewCustomerRepo(db)
	must(err, "customer repo")
	c, err := customer.NewCustomer(id.New(), "late-"+id.New()+"@example.com")
	must(err, "NewCustomer")
	must(customers.Create(ctx, &c), "create customer")
	f.customerID = c.ID

	products, err := postgres.NewProductRepo(db)
	must(err, "product repo")
	prod, err := catalog.NewProduct(id.New(), "Late Product", "late-"+id.New()[:8])
	must(err, "NewProduct")
	must(products.Create(ctx, &prod), "create product")
	variants, err := postgres.NewVariantRepo(db)
	must(err, "variant repo")
	v, err := catalog.NewVariant(id.New(), prod.ID, "SKU-LATE-"+id.New()[:8])
	must(err, "NewVariant")
	must(variants.Create(ctx, &v), "create variant")
	f.variantID = v.ID
	stock, err := postgres.NewStockRepo(db)
	must(err, "stock repo")
	entry, err := inventory.NewStockEntry(v.ID, lateStock)
	must(err, "NewStockEntry")
	must(stock.SetStock(ctx, &entry), "set stock")

	f.orders, err = postgres.NewOrderRepo(db)
	must(err, "order repo")
	f.payments, err = postgres.NewPaymentRepo(db)
	must(err, "payment repo")
	f.credits, err = postgres.NewStoreCreditRepo(db)
	must(err, "credit repo")
	f.coupons, err = postgres.NewCouponRepo(db)
	must(err, "coupon repo")
	reservations, err := postgres.NewReservationRepo(db)
	must(err, "reservation repo")

	if couponLimit > 0 {
		promos, err := postgres.NewPromotionRepo(db)
		must(err, "promotion repo")
		p, err := promotion.NewPromotion(id.New(), "PR-1920", promotion.TypeCart)
		must(err, "NewPromotion")
		must(promos.Save(ctx, &p), "save promotion")
		f.couponCode = "LATE" + strings.ToUpper(id.New()[:8])
		cp, err := promotion.NewCoupon(id.New(), f.couponCode, p.ID)
		must(err, "NewCoupon")
		cp.UsageLimit = couponLimit
		must(f.coupons.Save(ctx, &cp), "save coupon")
		t.Cleanup(func() {
			db.Exec(`DELETE FROM coupons WHERE id = $1`, cp.ID)
			db.Exec(`DELETE FROM promotions WHERE id = $1`, p.ID)
		})
	}

	// Checkout: reserve, order with credit (and coupon), link, redeem.
	res, err := inventory.NewReservation(id.New(), v.ID, lateQty, time.Now().Add(15*time.Minute))
	must(err, "NewReservation")
	must(reservations.Reserve(ctx, &res), "reserve")
	item, err := order.NewItem(v.ID, v.SKU, "Late Product", lateQty, shared.MustNewMoney(lateUnitPrice, "EUR"))
	must(err, "NewItem")
	o, err := order.NewOrder(id.New(), c.ID, "", "EUR", []order.Item{item})
	must(err, "NewOrder")
	must(o.ApplyStoreCredit(shared.MustNewMoney(lateCredit, "EUR")), "ApplyStoreCredit")
	if f.couponCode != "" {
		ok, err := f.coupons.ConsumeUse(ctx, f.couponCode)
		if err != nil || !ok {
			t.Fatalf("ConsumeUse = %v, %v", ok, err)
		}
		o.CouponCode = f.couponCode
	}
	must(f.orders.Save(ctx, &o), "save order")
	f.orderID = o.ID
	if n, err := reservations.LinkToOrder(ctx, o.ID, []string{res.ID}, time.Now().Add(inventory.OrderPaymentWindow)); err != nil || n != 1 {
		t.Fatalf("LinkToOrder = %d, %v", n, err)
	}
	must(f.credits.Issue(ctx, c.ID, shared.MustNewMoney(lateStartFunds, "EUR"), "start funds", "late-start:"+o.ID), "issue")
	must(f.credits.Redeem(ctx, c.ID, o.ID, shared.MustNewMoney(lateCredit, "EUR")), "redeem")

	py, err := payment.NewPayment(id.New(), o.ID, payment.MethodManual, shared.MustNewMoney(lateQty*lateUnitPrice-lateCredit, "EUR"))
	must(err, "NewPayment")
	py.ProviderRef = "pi_" + py.ID
	must(f.payments.Create(ctx, &py), "create payment")
	f.paymentID = py.ID

	t.Cleanup(func() {
		db.Exec(`DELETE FROM payments WHERE order_id = $1`, f.orderID)
		db.Exec(`DELETE FROM reservations WHERE variant_id = $1`, f.variantID)
		db.Exec(`DELETE FROM store_credit_ledger WHERE customer_id = $1`, f.customerID)
		db.Exec(`DELETE FROM store_credit_accounts WHERE customer_id = $1`, f.customerID)
		db.Exec(`DELETE FROM product_assignments WHERE child_order_item_id LIKE $1`, f.orderID+"%")
		db.Exec(`DELETE FROM order_items WHERE order_id = $1`, f.orderID)
		db.Exec(`DELETE FROM orders WHERE id = $1`, f.orderID)
		db.Exec(`DELETE FROM stock WHERE variant_id = $1`, f.variantID)
		db.Exec(`DELETE FROM variants WHERE id = $1`, f.variantID)
		db.Exec(`DELETE FROM products WHERE id = $1`, prod.ID)
		db.Exec(`DELETE FROM customers WHERE id = $1`, f.customerID)
	})

	// Runtime wiring as in cmd/api, with order.failed / order.paid
	// handlers registered sync so the test is deterministic.
	bus := event.NewBus(webhookTestLogger())
	creditService := storecreditapp.NewService(f.credits, customers)
	checkout.RegisterPaymentFailedCompensation(bus, f.orders, creditService, nil, f.log)
	resHandler := inventoryapp.NewOrderReservationHandler(reservations, f.log)
	bus.On(order.EventOrderFailed, resHandler.HandleOrderFailed)
	bus.On(order.EventOrderPaid, resHandler.HandleOrderPaid)
	bus.On(order.EventOrderFailed, checkout.NewCouponUseReleaser(f.coupons, f.log).HandleOrderFailed)
	bus.On(order.EventOrderPaid, func(context.Context, event.Event) error {
		f.paidMu.Lock()
		f.paid++
		f.paidMu.Unlock()
		return nil
	})
	settler := orderapp.NewPaymentSettler(f.orders, f.orders, bus, f.log)
	revivals, err := postgres.NewLatePaymentRepo(db)
	must(err, "late payment repo")
	refunders := func(m payment.PaymentMethod) (payment.Refunder, bool) {
		if m != payment.MethodManual {
			return nil, false
		}
		return f.refunder, true
	}
	late := checkout.NewLatePayment(f.payments, f.orders, revivals, settler, refunders, bus, f.log)
	h := shophttp.NewPaymentWebhookHandler(f.payments, bus, webhook.NewHMACVerifier(nil, webhook.AllowUnsignedManual())).
		WithPaymentSettler(settler).
		WithLatePayment(late)
	f.mux = http.NewServeMux()
	f.mux.HandleFunc("POST /api/v1/payments/webhook/{provider}", h.Handle())
	return f
}

const (
	lateSucceeded = "succeeded"
	lateDeclined  = "declined"
)

func (f *lateFixture) post(kind string) (int, string) {
	body, _ := json.Marshal(map[string]interface{}{
		"payment_id":   f.paymentID,
		"provider_ref": "pi_" + f.paymentID,
		"success":      kind == lateSucceeded,
	})
	req := httptest.NewRequest("POST", "/api/v1/payments/webhook/manual", strings.NewReader(string(body)))
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	var resp struct {
		Data struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	return rec.Code, resp.Data.Status
}

func (f *lateFixture) mustPost(kind, wantStatus string) {
	f.t.Helper()
	code, status := f.post(kind)
	if code != http.StatusOK || status != wantStatus {
		f.t.Fatalf("%s: HTTP %d status %q, want 200 %q", kind, code, status, wantStatus)
	}
}

func (f *lateFixture) decline() {
	f.t.Helper()
	f.mustPost(lateDeclined, "accepted")
	if got := f.orderStatus(); got != order.OrderStatusFailed {
		f.t.Fatalf("after decline order = %q, want failed", got)
	}
	if got := f.stock(); got != lateStock {
		f.t.Fatalf("after decline stock = %d, want %d (released)", got, lateStock)
	}
	if got := f.balance(); got != lateStartFunds {
		f.t.Fatalf("after decline credit = %d, want %d (restored)", got, lateStartFunds)
	}
}

func (f *lateFixture) orderStatus() order.OrderStatus {
	f.t.Helper()
	o, err := f.orders.FindByID(context.Background(), f.orderID)
	if err != nil || o == nil {
		f.t.Fatalf("FindByID order = %v, %v", o, err)
	}
	return o.Status()
}

func (f *lateFixture) paymentStatus() payment.PaymentStatus {
	f.t.Helper()
	p, err := f.payments.FindByID(context.Background(), f.paymentID)
	if err != nil || p == nil {
		f.t.Fatalf("FindByID payment = %v, %v", p, err)
	}
	return p.Status()
}

func (f *lateFixture) stock() int {
	f.t.Helper()
	var n int
	if err := f.db.QueryRow(`SELECT quantity FROM stock WHERE variant_id = $1`, f.variantID).Scan(&n); err != nil {
		f.t.Fatalf("stock: %v", err)
	}
	return n
}

func (f *lateFixture) balance() int64 {
	f.t.Helper()
	b, err := f.credits.GetBalance(context.Background(), f.customerID, "EUR")
	if err != nil {
		f.t.Fatalf("GetBalance: %v", err)
	}
	return b.Amount()
}

func (f *lateFixture) couponCount() int {
	f.t.Helper()
	var n int
	if err := f.db.QueryRow(`SELECT usage_count FROM coupons WHERE code = $1`, f.couponCode).Scan(&n); err != nil {
		f.t.Fatalf("usage_count: %v", err)
	}
	return n
}

func (f *lateFixture) confirmedHolds() int {
	f.t.Helper()
	var n int
	if err := f.db.QueryRow(`SELECT count(*) FROM reservations WHERE order_id = $1 AND status = 'confirmed'`, f.orderID).Scan(&n); err != nil {
		f.t.Fatalf("count holds: %v", err)
	}
	return n
}

func (f *lateFixture) paidCount() int {
	f.paidMu.Lock()
	defer f.paidMu.Unlock()
	return f.paid
}

func TestLatePayment_Postgres_ReviveSucceeds(t *testing.T) {
	f := newLateFixture(t, 5)
	if got := f.couponCount(); got != 1 {
		t.Fatalf("coupon count after checkout = %d, want 1", got)
	}
	f.decline()
	if got := f.couponCount(); got != 0 {
		t.Fatalf("coupon count after decline = %d, want 0 (given back)", got)
	}

	f.mustPost(lateSucceeded, "revived")

	if got := f.orderStatus(); got != order.OrderStatusPaid {
		t.Fatalf("order = %q, want paid", got)
	}
	if got := f.paymentStatus(); got != payment.StatusCompleted {
		t.Fatalf("payment = %q, want completed", got)
	}
	if got := f.stock(); got != lateStock-lateQty {
		t.Fatalf("stock = %d, want %d (deducted once)", got, lateStock-lateQty)
	}
	if got := f.confirmedHolds(); got != 1 {
		t.Fatalf("confirmed holds = %d, want 1", got)
	}
	if got := f.balance(); got != lateStartFunds-lateCredit {
		t.Fatalf("credit = %d, want %d (taken once)", got, lateStartFunds-lateCredit)
	}
	if got := f.couponCount(); got != 1 {
		t.Fatalf("coupon count = %d, want 1 (counted again)", got)
	}
	if got := f.paidCount(); got != 1 {
		t.Fatalf("order.paid = %d, want 1", got)
	}
	if f.refunder.count() != 0 {
		t.Fatalf("refunds = %d, want 0", f.refunder.count())
	}

	// Duplicate success: no second revive.
	f.mustPost(lateSucceeded, "already_processed")
	if got := f.stock(); got != lateStock-lateQty {
		t.Fatalf("stock after duplicate = %d, want %d", got, lateStock-lateQty)
	}
	if got := f.balance(); got != lateStartFunds-lateCredit {
		t.Fatalf("credit after duplicate = %d, want %d", got, lateStartFunds-lateCredit)
	}
	if got := f.confirmedHolds(); got != 1 {
		t.Fatalf("confirmed holds after duplicate = %d, want 1", got)
	}
	if got := f.couponCount(); got != 1 {
		t.Fatalf("coupon count after duplicate = %d, want 1", got)
	}
	// A late payment.failed redelivery does not give the credit back.
	f.mustPost(lateDeclined, "already_processed")
	if got := f.balance(); got != lateStartFunds-lateCredit {
		t.Fatalf("credit after late decline redelivery = %d, want %d", got, lateStartFunds-lateCredit)
	}
	if got := f.orderStatus(); got != order.OrderStatusPaid {
		t.Fatalf("order after late decline redelivery = %q, want paid", got)
	}
}

func TestLatePayment_Postgres_ConcurrentWebhooksReviveOnce(t *testing.T) {
	f := newLateFixture(t, 0)
	f.decline()

	const n = 6
	statuses := make([]string, n)
	codes := make([]int, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			codes[i], statuses[i] = f.post(lateSucceeded)
		}(i)
	}
	close(start)
	wg.Wait()

	revived := 0
	for i := range statuses {
		if codes[i] != http.StatusOK {
			t.Fatalf("webhook %d: HTTP %d status %q", i, codes[i], statuses[i])
		}
		switch statuses[i] {
		case "revived":
			revived++
		case "already_processed":
		default:
			t.Fatalf("webhook %d: status %q", i, statuses[i])
		}
	}
	if revived != 1 {
		t.Fatalf("revived = %d, want 1 (statuses %v)", revived, statuses)
	}
	if got := f.orderStatus(); got != order.OrderStatusPaid {
		t.Fatalf("order = %q, want paid", got)
	}
	if got := f.stock(); got != lateStock-lateQty {
		t.Fatalf("stock = %d, want %d (deducted once)", got, lateStock-lateQty)
	}
	if got := f.balance(); got != lateStartFunds-lateCredit {
		t.Fatalf("credit = %d, want %d (taken once)", got, lateStartFunds-lateCredit)
	}
	if f.refunder.count() != 0 {
		t.Fatalf("refunds = %d, want 0", f.refunder.count())
	}
}

func TestLatePayment_Postgres_NoStockRefunds(t *testing.T) {
	f := newLateFixture(t, 0)
	f.decline()
	// Someone else bought the stock meanwhile.
	mustExecLate(t, f.db, `UPDATE stock SET quantity = 1 WHERE variant_id = $1`, f.variantID)

	f.mustPost(lateSucceeded, "refunded")

	if f.refunder.count() != 1 {
		t.Fatalf("refunds = %d, want 1", f.refunder.count())
	}
	if got := f.orderStatus(); got != order.OrderStatusFailed {
		t.Fatalf("order = %q, want failed", got)
	}
	if got := f.paymentStatus(); got != payment.StatusRefunded {
		t.Fatalf("payment = %q, want refunded", got)
	}
	if got := f.stock(); got != 1 {
		t.Fatalf("stock = %d, want 1 (unchanged)", got)
	}
	if got := f.balance(); got != lateStartFunds {
		t.Fatalf("credit = %d, want %d (not taken)", got, lateStartFunds)
	}
	if f.paidCount() != 0 {
		t.Fatalf("order.paid = %d, want 0", f.paidCount())
	}
	if !f.log.has(&f.log.errors, "checkout.late_payment.refunded") {
		t.Fatalf("missing error log checkout.late_payment.refunded; got %v", f.log.errors)
	}

	// Duplicate success after the refund: nothing more.
	f.mustPost(lateSucceeded, "already_processed")
	if f.refunder.count() != 1 {
		t.Fatalf("refunds after duplicate = %d, want 1", f.refunder.count())
	}
}

func TestLatePayment_Postgres_NoCreditRefunds(t *testing.T) {
	f := newLateFixture(t, 0)
	f.decline()
	// The shopper spent the restored credit on something else.
	if err := f.credits.Redeem(context.Background(), f.customerID, f.orderID, shared.MustNewMoney(lateStartFunds, "EUR")); err != nil {
		t.Fatalf("Redeem: %v", err)
	}

	f.mustPost(lateSucceeded, "refunded")

	if f.refunder.count() != 1 {
		t.Fatalf("refunds = %d, want 1", f.refunder.count())
	}
	if got := f.orderStatus(); got != order.OrderStatusFailed {
		t.Fatalf("order = %q, want failed", got)
	}
	if got := f.stock(); got != lateStock {
		t.Fatalf("stock = %d, want %d (revive rolled back)", got, lateStock)
	}
	if got := f.confirmedHolds(); got != 0 {
		t.Fatalf("confirmed holds = %d, want 0", got)
	}
	if got := f.balance(); got != 0 {
		t.Fatalf("credit = %d, want 0", got)
	}
}

func TestLatePayment_Postgres_ExhaustedCouponStillRevives(t *testing.T) {
	f := newLateFixture(t, 1)
	f.decline()
	// Another order takes the single coupon use that came back.
	if ok, err := f.coupons.ConsumeUse(context.Background(), f.couponCode); err != nil || !ok {
		t.Fatalf("ConsumeUse = %v, %v", ok, err)
	}

	f.mustPost(lateSucceeded, "revived")

	if got := f.orderStatus(); got != order.OrderStatusPaid {
		t.Fatalf("order = %q, want paid", got)
	}
	if got := f.couponCount(); got != 1 {
		t.Fatalf("coupon count = %d, want 1 (limit kept)", got)
	}
	if got := f.stock(); got != lateStock-lateQty {
		t.Fatalf("stock = %d, want %d", got, lateStock-lateQty)
	}
	if !f.log.has(&f.log.warns, "checkout.late_payment.coupon_exhausted") {
		t.Fatalf("missing warn log checkout.late_payment.coupon_exhausted; got %v", f.log.warns)
	}
}

func TestLatePayment_Postgres_AssignmentLinesRefund(t *testing.T) {
	f := newLateFixture(t, 0)
	f.decline()
	// The order sold a ticket unit; the decline revoked it.
	mustExecLate(t, f.db, `INSERT INTO product_assignments (id, child_order_item_id, status, revoked_at)
		VALUES ($1, $2, 'revoked', now())`, id.New(), assignment.UnitID(f.orderID, f.variantID))

	f.mustPost(lateSucceeded, "refunded")
	if got := f.orderStatus(); got != order.OrderStatusFailed {
		t.Fatalf("order = %q, want failed", got)
	}
	if got := f.stock(); got != lateStock {
		t.Fatalf("stock = %d, want %d", got, lateStock)
	}
}

func TestLatePayment_Postgres_RefundErrorRetries(t *testing.T) {
	f := newLateFixture(t, 0)
	f.decline()
	mustExecLate(t, f.db, `UPDATE stock SET quantity = 0 WHERE variant_id = $1`, f.variantID)
	f.refunder.err = errors.New("stripe down")

	code, _ := f.post(lateSucceeded)
	if code != http.StatusInternalServerError {
		t.Fatalf("HTTP %d, want 500 so Stripe retries", code)
	}
	if got := f.paymentStatus(); got != payment.StatusCompleted {
		t.Fatalf("payment = %q, want completed (claimed for refund)", got)
	}
	if !f.log.has(&f.log.errors, "checkout.late_payment.refund_failed") {
		t.Fatalf("missing error log refund_failed; got %v", f.log.errors)
	}

	// Stock is back meanwhile, but the payment is claimed for a refund:
	// the retry refunds and does not revive.
	mustExecLate(t, f.db, `UPDATE stock SET quantity = 10 WHERE variant_id = $1`, f.variantID)
	f.refunder.err = nil
	f.mustPost(lateSucceeded, "refunded")
	if f.refunder.count() != 1 {
		t.Fatalf("refunds = %d, want 1", f.refunder.count())
	}
	if got := f.orderStatus(); got != order.OrderStatusFailed {
		t.Fatalf("order = %q, want failed", got)
	}
	if got := f.paymentStatus(); got != payment.StatusRefunded {
		t.Fatalf("payment = %q, want refunded", got)
	}
}

func mustExecLate(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("exec %s: %v", q, err)
	}
}

// The success arrives before the decline compensation and the order.failed
// handlers ran (payment and order failed, holds still active, credit not
// restored, coupon use not given back). The revive takes nothing twice, and
// a compensation that runs afterwards does not give the credit back.
func TestLatePayment_Postgres_ReviveBeforeCompensationRan(t *testing.T) {
	f := newLateFixture(t, 5)
	mustExecLate(t, f.db, `UPDATE payments SET status = 'failed' WHERE id = $1`, f.paymentID)
	mustExecLate(t, f.db, `UPDATE orders SET status = 'failed' WHERE id = $1`, f.orderID)

	f.mustPost(lateSucceeded, "revived")

	if got := f.orderStatus(); got != order.OrderStatusPaid {
		t.Fatalf("order = %q, want paid", got)
	}
	if got := f.stock(); got != lateStock-lateQty {
		t.Fatalf("stock = %d, want %d (held once)", got, lateStock-lateQty)
	}
	var active int
	if err := f.db.QueryRow(`SELECT count(*) FROM reservations WHERE order_id = $1 AND status = 'active'`, f.orderID).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if active != 0 || f.confirmedHolds() != 1 {
		t.Fatalf("active = %d confirmed = %d, want 0 and 1", active, f.confirmedHolds())
	}
	if got := f.balance(); got != lateStartFunds-lateCredit {
		t.Fatalf("credit = %d, want %d", got, lateStartFunds-lateCredit)
	}
	if got := f.couponCount(); got != 1 {
		t.Fatalf("coupon count = %d, want 1", got)
	}

	// The late compensation restore finds its key and changes nothing.
	note := "checkout: restore store credit for failed payment (" + f.orderID + ")"
	if err := f.credits.Issue(context.Background(), f.customerID, shared.MustNewMoney(lateCredit, "EUR"), note, "checkout:payment-failed:"+f.orderID); err != nil {
		t.Fatalf("late restore: %v", err)
	}
	if got := f.balance(); got != lateStartFunds-lateCredit {
		t.Fatalf("credit after late restore = %d, want %d", got, lateStartFunds-lateCredit)
	}
}
