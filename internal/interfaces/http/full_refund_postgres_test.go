package http_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	downloadapp "github.com/akarso/shopanda/internal/application/download"
	refundapp "github.com/akarso/shopanda/internal/application/refund"
	voucherapp "github.com/akarso/shopanda/internal/application/voucher"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/domain/download"
	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/voucher"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	shophttp "github.com/akarso/shopanda/internal/interfaces/http"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1925 (F27, D5): a full refund outside the returns flow (admin refund,
// Stripe charge.refunded) revokes the order's download grants and voids its
// unused vouchers; fully redeemed vouchers stay redeemed and are logged.
// Real Postgres repositories; the payment.refunded handler is registered
// sync so the test is deterministic (cmd/api registers it async).

const refundUnitPrice = 1000 // EUR minor units

type refundLog struct {
	mu     sync.Mutex
	errors []refundLogEntry
}

type refundLogEntry struct {
	event  string
	fields map[string]interface{}
}

func (l *refundLog) Info(string, map[string]interface{}) {}
func (l *refundLog) Warn(string, map[string]interface{}) {}
func (l *refundLog) Error(e string, _ error, f map[string]interface{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.errors = append(l.errors, refundLogEntry{event: e, fields: f})
}

func (l *refundLog) entries(e string) []refundLogEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []refundLogEntry
	for _, x := range l.errors {
		if x.event == e {
			out = append(out, x)
		}
	}
	return out
}

type refundFixture struct {
	t           *testing.T
	db          *sql.DB
	mux         *http.ServeMux
	bus         *event.Bus
	log         *refundLog
	payments    *postgres.PaymentRepo
	orders      *postgres.OrderRepo
	grants      *postgres.DownloadGrantRepo
	vouchers    *postgres.VoucherRepo
	orderID     string
	paymentID   string
	providerRef string
	amount      int64
	grantIDs    []string
	unused      string // voucher never used (max 1)
	redeemed    string // voucher fully used (max 1, used 1)
	partly      string // voucher partly used (max 3, used 1)
	handlerErr  []error
	revoked     int // download.grant.revoked events
	voided      int // voucher.voided events
	evMu        sync.Mutex
}

// newRefundFixture seeds a paid order with a completed Stripe payment.
// digital adds a downloadable line (two grants) and a voucher line
// (unused, redeemed and partly redeemed codes); otherwise the order has a
// single physical line.
func newRefundFixture(t *testing.T, digital bool) *refundFixture {
	t.Helper()
	db := openLateDB(t)
	ctx := context.Background()
	f := &refundFixture{t: t, db: db, log: &refundLog{}}
	must := func(err error, what string) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}

	customers, err := postgres.NewCustomerRepo(db)
	must(err, "customer repo")
	c, err := customer.NewCustomer(id.New(), "refund-"+id.New()+"@example.com")
	must(err, "NewCustomer")
	must(customers.Create(ctx, &c), "create customer")

	products, err := postgres.NewProductRepo(db)
	must(err, "product repo")
	variants, err := postgres.NewVariantRepo(db)
	must(err, "variant repo")
	var productIDs, variantIDs []string
	newLine := func(name string) (catalog.Product, catalog.Variant) {
		p, err := catalog.NewProduct(id.New(), name, "refund-"+id.New()[:8])
		must(err, "NewProduct")
		must(products.Create(ctx, &p), "create product")
		v, err := catalog.NewVariant(id.New(), p.ID, "SKU-REF-"+id.New()[:8])
		must(err, "NewVariant")
		must(variants.Create(ctx, &v), "create variant")
		productIDs = append(productIDs, p.ID)
		variantIDs = append(variantIDs, v.ID)
		return p, v
	}

	var items []order.Item
	_, physical := newLine("Refund Physical")
	it, err := order.NewItem(physical.ID, physical.SKU, "Refund Physical", 1, shared.MustNewMoney(refundUnitPrice, "EUR"))
	must(err, "NewItem physical")
	items = append(items, it)
	var ebookVariant, passProduct, passVariant string
	if digital {
		_, ev := newLine("Refund Ebook")
		ebookVariant = ev.ID
		it, err := order.NewItem(ev.ID, ev.SKU, "Refund Ebook", 1, shared.MustNewMoney(refundUnitPrice, "EUR"))
		must(err, "NewItem ebook")
		items = append(items, it)
		pp, pv := newLine("Refund Pass")
		passProduct, passVariant = pp.ID, pv.ID
		it, err = order.NewItem(pv.ID, pv.SKU, "Refund Pass", 1, shared.MustNewMoney(refundUnitPrice, "EUR"))
		must(err, "NewItem pass")
		items = append(items, it)
	}

	f.orders, err = postgres.NewOrderRepo(db)
	must(err, "order repo")
	o, err := order.NewOrder(id.New(), c.ID, "", "EUR", items)
	must(err, "NewOrder")
	must(o.Confirm(), "Confirm")
	must(o.MarkPaid(), "MarkPaid")
	must(f.orders.Save(ctx, &o), "save order")
	f.orderID = o.ID
	payable, err := o.PayableAmount()
	must(err, "PayableAmount")
	f.amount = payable.Amount()

	f.payments, err = postgres.NewPaymentRepo(db)
	must(err, "payment repo")
	py, err := payment.NewPayment(id.New(), o.ID, payment.MethodStripe, payable)
	must(err, "NewPayment")
	must(f.payments.Create(ctx, &py), "create payment")
	prev := py.UpdatedAt
	f.providerRef = "pi_" + py.ID
	must(py.Complete(f.providerRef), "Complete")
	must(f.payments.UpdateStatus(ctx, &py, prev), "complete payment")
	f.paymentID = py.ID

	f.grants, err = postgres.NewDownloadGrantRepo(db)
	must(err, "grant repo")
	f.vouchers, err = postgres.NewVoucherRepo(db)
	must(err, "voucher repo")
	if digital {
		assets, err := postgres.NewAssetRepo(db)
		must(err, "asset repo")
		a, err := media.NewAsset(id.New(), "files/refund-"+id.New()[:8]+".pdf", "refund.pdf", "application/pdf", 1024)
		must(err, "NewAsset")
		must(assets.Save(ctx, &a), "save asset")
		a2, err := media.NewAsset(id.New(), "files/refund-"+id.New()[:8]+".pdf", "refund2.pdf", "application/pdf", 1024)
		must(err, "NewAsset 2")
		must(assets.Save(ctx, &a2), "save asset 2")
		unit := download.OrderItemID(o.ID, ebookVariant)
		for _, aid := range []string{a.ID, a2.ID} {
			g, err := download.NewDownloadGrant(id.New(), unit, c.ID, aid, time.Now().Add(30*24*time.Hour), 5)
			must(err, "NewDownloadGrant")
			must(f.grants.Insert(ctx, g), "insert grant")
			f.grantIDs = append(f.grantIDs, g.ID)
		}
		t.Cleanup(func() {
			db.Exec(`DELETE FROM download_grants WHERE order_item_id = $1`, unit)
			db.Exec(`DELETE FROM assets WHERE id IN ($1, $2)`, a.ID, a2.ID)
		})

		passUnit := voucher.OrderItemKey(o.ID, passVariant)
		insert := func(seq, max, used int) string {
			code, err := voucher.GenerateCode()
			must(err, "GenerateCode")
			v, err := voucher.NewVoucher(id.New(), code, o.ID, passUnit, passProduct, passVariant, c.ID, seq, max, time.Now().UTC())
			must(err, "NewVoucher")
			v.RedeemedCount = used
			must(f.vouchers.Insert(ctx, v), "insert voucher")
			return v.ID
		}
		f.unused = insert(0, 1, 0)
		f.redeemed = insert(1, 1, 1)
		f.partly = insert(2, 3, 1)
	}

	t.Cleanup(func() {
		db.Exec(`DELETE FROM vouchers WHERE order_id = $1`, f.orderID)
		db.Exec(`DELETE FROM payments WHERE order_id = $1`, f.orderID)
		db.Exec(`DELETE FROM order_items WHERE order_id = $1`, f.orderID)
		db.Exec(`DELETE FROM orders WHERE id = $1`, f.orderID)
		for _, v := range variantIDs {
			db.Exec(`DELETE FROM variants WHERE id = $1`, v)
		}
		for _, p := range productIDs {
			db.Exec(`DELETE FROM products WHERE id = $1`, p)
		}
		db.Exec(`DELETE FROM customers WHERE id = $1`, c.ID)
	})

	// Runtime wiring as in cmd/api, with payment.refunded handled sync.
	f.bus = event.NewBus(webhookTestLogger())
	grantSvc := downloadapp.NewService(f.grants, f.bus)
	voucherSvc := voucherapp.NewService(f.vouchers, f.bus, f.log)
	revoker := refundapp.NewRevokeOnFullRefund(f.payments, f.orders, grantSvc, voucherSvc, db, f.bus, f.log)
	f.bus.On(payment.EventPaymentRefunded, func(ctx context.Context, evt event.Event) error {
		err := revoker.HandlePaymentRefunded(ctx, evt)
		if err != nil {
			f.evMu.Lock()
			f.handlerErr = append(f.handlerErr, err)
			f.evMu.Unlock()
		}
		return err
	})
	f.bus.On(download.EventDownloadGrantRevoked, func(context.Context, event.Event) error {
		f.evMu.Lock()
		f.revoked++
		f.evMu.Unlock()
		return nil
	})
	f.bus.On(voucher.EventVoucherVoided, func(context.Context, event.Event) error {
		f.evMu.Lock()
		f.voided++
		f.evMu.Unlock()
		return nil
	})

	refundH := admin.NewRefundHandler(f.payments, func(method payment.PaymentMethod) (payment.Refunder, bool) {
		return &lateRefunder{}, method == payment.MethodStripe
	}, f.bus)
	stripeH := shophttp.NewStripeWebhookHandler(f.payments, f.bus, testStripeWebhookSecret)
	f.mux = http.NewServeMux()
	f.mux.HandleFunc("POST /api/v1/admin/orders/{orderId}/refund", refundH.Refund())
	f.mux.HandleFunc("POST /api/v1/payments/webhook/stripe", stripeH.Handle())
	return f
}

func (f *refundFixture) adminRefund() {
	f.t.Helper()
	body := fmt.Sprintf(`{"amount":%d}`, f.amount)
	req := httptest.NewRequest("POST", "/api/v1/admin/orders/"+f.orderID+"/refund", strings.NewReader(body))
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		f.t.Fatalf("admin refund: HTTP %d: %s", rec.Code, rec.Body.String())
	}
}

func (f *refundFixture) chargeRefunded(refunded int64) string {
	f.t.Helper()
	body := chargeRefundedEvent("ch_"+f.paymentID[:8], f.providerRef, f.paymentID, f.amount, refunded)
	req := httptest.NewRequest("POST", "/api/v1/payments/webhook/stripe", strings.NewReader(string(body)))
	req.Header.Set("Stripe-Signature", stripeSignatureHeader(testStripeWebhookSecret, body))
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		f.t.Fatalf("charge.refunded: HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	return resp.Data.Status
}

func (f *refundFixture) republish() {
	f.t.Helper()
	err := f.bus.Publish(context.Background(), event.New(payment.EventPaymentRefunded, "test", payment.PaymentStatusChangedData{
		PaymentID: f.paymentID,
		OrderID:   f.orderID,
		OldStatus: payment.StatusCompleted,
		NewStatus: payment.StatusRefunded,
	}))
	if err != nil {
		f.t.Fatalf("republish payment.refunded: %v", err)
	}
}

func (f *refundFixture) paymentStatus() payment.PaymentStatus {
	f.t.Helper()
	p, err := f.payments.FindByID(context.Background(), f.paymentID)
	if err != nil || p == nil {
		f.t.Fatalf("FindByID payment = %v, %v", p, err)
	}
	return p.Status()
}

func (f *refundFixture) grant(grantID string) *download.DownloadGrant {
	f.t.Helper()
	g, err := f.grants.FindByID(context.Background(), grantID)
	if err != nil || g == nil {
		f.t.Fatalf("FindByID grant = %v, %v", g, err)
	}
	return g
}

func (f *refundFixture) voucher(voucherID string) *voucher.Voucher {
	f.t.Helper()
	v, err := f.vouchers.FindByID(context.Background(), voucherID)
	if err != nil || v == nil {
		f.t.Fatalf("FindByID voucher = %v, %v", v, err)
	}
	return v
}

func (f *refundFixture) counts() (revoked, voided int, errs []error) {
	f.evMu.Lock()
	defer f.evMu.Unlock()
	return f.revoked, f.voided, append([]error(nil), f.handlerErr...)
}

// assertLive checks that nothing was revoked or voided.
func (f *refundFixture) assertLive() {
	f.t.Helper()
	now := time.Now()
	for _, gid := range f.grantIDs {
		if g := f.grant(gid); g.Expired(now) {
			f.t.Errorf("grant %s expired at %v, want live", gid, g.ExpiresAt)
		}
	}
	for _, vid := range []string{f.unused, f.partly} {
		if vid == "" {
			continue
		}
		if v := f.voucher(vid); v.VoidedAt != nil {
			f.t.Errorf("voucher %s voided, want live", vid)
		}
	}
	revoked, voided, errs := f.counts()
	if revoked != 0 || voided != 0 || len(errs) != 0 {
		f.t.Errorf("events revoked=%d voided=%d errors=%v, want none", revoked, voided, errs)
	}
}

// assertRevoked checks the full-refund outcome.
func (f *refundFixture) assertRevoked() {
	f.t.Helper()
	now := time.Now()
	for _, gid := range f.grantIDs {
		if g := f.grant(gid); !g.Expired(now) {
			f.t.Errorf("grant %s live until %v, want revoked", gid, g.ExpiresAt)
		}
	}
	if v := f.voucher(f.unused); v.VoidedAt == nil {
		f.t.Error("unused voucher not voided")
	}
	if v := f.voucher(f.partly); v.VoidedAt == nil || v.RedeemedCount != 1 {
		f.t.Errorf("partly used voucher voided_at=%v redeemed=%d, want voided with redeemed 1", v.VoidedAt, v.RedeemedCount)
	}
	if v := f.voucher(f.redeemed); v.VoidedAt != nil || v.Status() != voucher.StatusRedeemed {
		f.t.Errorf("redeemed voucher status=%s, want redeemed and not voided", v.Status())
	}
	revoked, voided, errs := f.counts()
	if revoked != 2 || voided != 2 || len(errs) != 0 {
		f.t.Errorf("events revoked=%d voided=%d errors=%v, want 2, 2, none", revoked, voided, errs)
	}
	logs := f.log.entries(refundapp.LogRedeemedVouchers)
	if len(logs) == 0 {
		f.t.Fatalf("no %s log line", refundapp.LogRedeemedVouchers)
	}
	fields := logs[0].fields
	if fields["order_id"] != f.orderID {
		f.t.Errorf("log order_id = %v, want %s", fields["order_id"], f.orderID)
	}
	redeemedCodes, _ := fields["redeemed_codes"].([]string)
	if len(redeemedCodes) != 1 || redeemedCodes[0] != f.voucher(f.redeemed).Code {
		f.t.Errorf("log redeemed_codes = %v, want [%s]", redeemedCodes, f.voucher(f.redeemed).Code)
	}
	partlyCodes, _ := fields["partly_redeemed_codes"].([]string)
	if len(partlyCodes) != 1 || partlyCodes[0] != f.voucher(f.partly).Code {
		f.t.Errorf("log partly_redeemed_codes = %v, want [%s]", partlyCodes, f.voucher(f.partly).Code)
	}
	// The order keeps its status: there is no refunded order status.
	o, err := f.orders.FindByID(context.Background(), f.orderID)
	if err != nil || o == nil || o.Status() != order.OrderStatusPaid {
		f.t.Errorf("order = %v, %v; want status paid", o, err)
	}
}

func TestFullRefund_Admin_RevokesGrantsAndVoidsVouchers(t *testing.T) {
	f := newRefundFixture(t, true)
	f.assertLive()
	f.adminRefund()
	if got := f.paymentStatus(); got != payment.StatusRefunded {
		t.Fatalf("payment = %q, want refunded", got)
	}
	f.assertRevoked()
}

func TestFullRefund_StripeChargeRefunded_RevokesGrantsAndVoidsVouchers(t *testing.T) {
	f := newRefundFixture(t, true)
	if got := f.chargeRefunded(f.amount); got != "accepted" {
		t.Fatalf("charge.refunded status = %q, want accepted", got)
	}
	f.assertRevoked()
	// Stripe retries the webhook: already processed, nothing more happens.
	if got := f.chargeRefunded(f.amount); got != "already_processed" {
		t.Fatalf("second charge.refunded status = %q, want already_processed", got)
	}
	revoked, voided, _ := f.counts()
	if revoked != 2 || voided != 2 {
		t.Errorf("after retry revoked=%d voided=%d, want 2, 2", revoked, voided)
	}
}

func TestFullRefund_StripePartialRefund_RevokesNothing(t *testing.T) {
	f := newRefundFixture(t, true)
	if got := f.chargeRefunded(f.amount / 2); got != "partial_refund_acknowledged" {
		t.Fatalf("charge.refunded status = %q, want partial_refund_acknowledged", got)
	}
	if got := f.paymentStatus(); got != payment.StatusCompleted {
		t.Fatalf("payment = %q, want completed", got)
	}
	f.assertLive()
	if logs := f.log.entries(refundapp.LogRedeemedVouchers); len(logs) != 0 {
		t.Errorf("redeemed-voucher log on partial refund: %v", logs)
	}
}

func TestFullRefund_DuplicateEvent_ChangesNothing(t *testing.T) {
	f := newRefundFixture(t, true)
	f.adminRefund()
	f.assertRevoked()
	before := map[string]time.Time{}
	for _, gid := range f.grantIDs {
		before[gid] = f.grant(gid).ExpiresAt
	}
	unusedVoided := *f.voucher(f.unused).VoidedAt
	partlyVoided := *f.voucher(f.partly).VoidedAt

	f.republish()

	for _, gid := range f.grantIDs {
		if got := f.grant(gid).ExpiresAt; !got.Equal(before[gid]) {
			t.Errorf("grant %s expires_at moved %v → %v", gid, before[gid], got)
		}
	}
	if got := *f.voucher(f.unused).VoidedAt; !got.Equal(unusedVoided) {
		t.Errorf("unused voucher voided_at moved %v → %v", unusedVoided, got)
	}
	if got := *f.voucher(f.partly).VoidedAt; !got.Equal(partlyVoided) {
		t.Errorf("partly voucher voided_at moved %v → %v", partlyVoided, got)
	}
	if v := f.voucher(f.redeemed); v.VoidedAt != nil {
		t.Error("redeemed voucher voided by the repeated event")
	}
	revoked, voided, errs := f.counts()
	if revoked != 2 || voided != 2 || len(errs) != 0 {
		t.Errorf("after repeat revoked=%d voided=%d errors=%v, want 2, 2, none", revoked, voided, errs)
	}
}

func TestFullRefund_OrderWithoutDigitalGoods_NoOp(t *testing.T) {
	f := newRefundFixture(t, false)
	f.adminRefund()
	if got := f.paymentStatus(); got != payment.StatusRefunded {
		t.Fatalf("payment = %q, want refunded", got)
	}
	f.assertLive()
	if logs := f.log.entries(refundapp.LogRedeemedVouchers); len(logs) != 0 {
		t.Errorf("redeemed-voucher log for an order without vouchers: %v", logs)
	}
}
