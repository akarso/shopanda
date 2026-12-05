package postgres_test

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	returnsapp "github.com/akarso/shopanda/internal/application/returns"
	storecreditapp "github.com/akarso/shopanda/internal/application/storecredit"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// PR-1929 (F38, D10): return refunds split between card and store credit
// like the payment, against the real return and store credit tables.

type splitPayments struct {
	noopPayments
	p *payment.Payment
}

func (s splitPayments) FindByOrderID(context.Context, string) (*payment.Payment, error) {
	return s.p, nil
}

type splitRefunder struct {
	amounts []int64
	refs    []string
}

func (r *splitRefunder) Refund(_ context.Context, _ string, amount int64, _, reference string) (payment.RefundResult, error) {
	r.amounts = append(r.amounts, amount)
	r.refs = append(r.refs, reference)
	return payment.RefundResult{ProviderRef: "re_split"}, nil
}

type splitSetup struct {
	db         *sql.DB
	orderID    string
	customerID string
	returns    *postgres.ReturnRepo
	credits    *storecreditapp.Service
	refunder   *splitRefunder
	svc        *returnsapp.Service
}

// newSplitSetup saves a paid order of 2 × 500 (G 1000) with 400 store credit
// and a payment of 600.
func newSplitSetup(t *testing.T) splitSetup {
	t.Helper()
	db := testDB(t)
	ensureMigrations(t, db)
	ctx := context.Background()
	st := splitSetup{db: db, customerID: seedStoreCreditCustomer(t, db), refunder: &splitRefunder{}}
	t.Cleanup(func() {
		db.Exec("DELETE FROM order_returns WHERE order_id = $1", st.orderID)
		db.Exec("DELETE FROM orders WHERE id = $1", st.orderID)
		db.Exec("DELETE FROM store_credit_ledger WHERE customer_id = $1", st.customerID)
		db.Exec("DELETE FROM store_credit_accounts WHERE customer_id = $1", st.customerID)
		db.Exec("DELETE FROM customers WHERE id = $1", st.customerID)
	})

	item, err := order.NewItem(id.New(), "SKU-SPLIT", "Widget", 2, shared.MustNewMoney(500, "EUR"))
	if err != nil {
		t.Fatalf("order.NewItem: %v", err)
	}
	ord, err := order.NewOrder(id.New(), st.customerID, "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := ord.ApplyStoreCredit(shared.MustNewMoney(400, "EUR")); err != nil {
		t.Fatalf("ApplyStoreCredit: %v", err)
	}
	if err := ord.Confirm(); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if err := ord.MarkPaid(); err != nil {
		t.Fatalf("MarkPaid: %v", err)
	}
	orders, err := postgres.NewOrderRepo(db)
	if err != nil {
		t.Fatalf("NewOrderRepo: %v", err)
	}
	if err := orders.Save(ctx, &ord); err != nil {
		t.Fatalf("Save order: %v", err)
	}
	st.orderID = ord.ID

	st.returns, err = postgres.NewReturnRepo(db)
	if err != nil {
		t.Fatalf("NewReturnRepo: %v", err)
	}
	creditRepo, err := postgres.NewStoreCreditRepo(db)
	if err != nil {
		t.Fatalf("NewStoreCreditRepo: %v", err)
	}
	customers, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	st.credits = storecreditapp.NewService(creditRepo, customers)
	stock, err := postgres.NewStockRepo(db)
	if err != nil {
		t.Fatalf("NewStockRepo: %v", err)
	}
	variants, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	pay, err := payment.NewPayment(id.New(), ord.ID, payment.MethodStripe, shared.MustNewMoney(600, "EUR"))
	if err != nil {
		t.Fatalf("NewPayment: %v", err)
	}
	if err := pay.Complete("pi_split"); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	log := logger.NewWithWriter(io.Discard, "info")
	st.svc = returnsapp.NewService(st.returns, orders, stock, variants, splitPayments{p: &pay},
		st.refunder, event.NewBus(log), log).WithTxStarter(db).WithStoreCredit(st.credits)
	return st
}

// receivedOneUnit saves a received return of one unit (refund 500).
func (st splitSetup) receivedOneUnit(t *testing.T, variantID string) string {
	t.Helper()
	item, err := domainReturns.NewItem(variantID, "SKU-SPLIT", "Widget", 1, shared.MustNewMoney(500, "EUR"))
	if err != nil {
		t.Fatalf("returns.NewItem: %v", err)
	}
	ret, err := domainReturns.NewReturn(id.New(), st.orderID, st.customerID, "damaged", "EUR", []domainReturns.Item{item})
	if err != nil {
		t.Fatalf("NewReturn: %v", err)
	}
	if err := ret.Approve(); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if err := ret.MarkReceived(); err != nil {
		t.Fatalf("MarkReceived: %v", err)
	}
	if err := st.returns.Save(context.Background(), &ret); err != nil {
		t.Fatalf("Save return: %v", err)
	}
	return ret.ID
}

func (st splitSetup) storedSplit(t *testing.T, returnID string) (card, credit int64) {
	t.Helper()
	err := st.db.QueryRow(`SELECT card_refund_amount, store_credit_refund_amount FROM order_returns WHERE id = $1`, returnID).
		Scan(&card, &credit)
	if err != nil {
		t.Fatalf("read split: %v", err)
	}
	return card, credit
}

func (st splitSetup) balance(t *testing.T) int64 {
	t.Helper()
	b, err := st.credits.GetBalance(context.Background(), st.customerID, "EUR")
	if err != nil {
		t.Fatalf("GetBalance: %v", err)
	}
	return b.Amount()
}

func TestReturnRefundSplit_TwoHalfReturnsPostgres(t *testing.T) {
	st := newSplitSetup(t)
	ctx := context.Background()
	variantID := id.New()
	first := st.receivedOneUnit(t, variantID)
	second := st.receivedOneUnit(t, variantID)

	// A first attempt that credited and then lost its commit: the retry
	// below must not credit again (same key; the ledger also requires the
	// same amount and note, which the service derives from the return).
	note := fmt.Sprintf("return refund %s (order %s)", first, st.orderID)
	if err := st.credits.Restore(ctx, st.customerID, shared.MustNewMoney(200, "EUR"), note, "return-refund:"+first); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	for _, rid := range []string{first, second} {
		if _, err := st.svc.Refund(ctx, rid); err != nil {
			t.Fatalf("Refund %s: %v", rid, err)
		}
		card, credit := st.storedSplit(t, rid)
		if card != 300 || credit != 200 {
			t.Fatalf("stored split = %d / %d, want 300 / 200", card, credit)
		}
		got, err := st.returns.FindByID(ctx, rid)
		if err != nil || got.CardRefundAmount().Amount() != 300 || got.StoreCreditRefundAmount().Amount() != 200 {
			t.Fatalf("FindByID split: %+v (%v)", got, err)
		}
	}
	if len(st.refunder.amounts) != 2 || st.refunder.amounts[0] != 300 || st.refunder.amounts[1] != 300 {
		t.Fatalf("provider amounts = %v, want [300 300]", st.refunder.amounts)
	}
	if got := st.balance(t); got != 400 {
		t.Fatalf("store credit balance = %d, want 400 (no double credit)", got)
	}
}

func TestReturnRefundSplit_MigrationBackfillsRefundedAsCard(t *testing.T) {
	st := newSplitSetup(t)
	ctx := context.Background()
	rid := st.receivedOneUnit(t, id.New())
	ret, err := st.returns.FindByID(ctx, rid)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if err := ret.MarkRefunded(time.Now()); err != nil {
		t.Fatalf("MarkRefunded: %v", err)
	}
	if err := st.returns.Update(ctx, ret); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if _, err := st.db.Exec(`UPDATE order_return_items SET refund_tax_amount = 115 WHERE return_id = $1`, rid); err != nil {
		t.Fatalf("set VAT: %v", err)
	}
	if card, credit := st.storedSplit(t, rid); card != 0 || credit != 0 {
		t.Fatalf("before backfill = %d / %d, want 0 / 0", card, credit)
	}

	raw, err := os.ReadFile("../../../migrations/136_add_return_refund_split.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	backfill := string(raw)[strings.Index(string(raw), "UPDATE order_returns"):]
	if _, err := st.db.Exec(backfill); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if card, credit := st.storedSplit(t, rid); card != 615 || credit != 0 {
		t.Fatalf("after backfill = %d / %d, want 615 / 0", card, credit)
	}

	if _, err := st.db.Exec(`UPDATE order_returns SET store_credit_refund_amount = -1 WHERE id = $1`, rid); err == nil {
		t.Fatal("negative store credit refund: want check violation")
	}
}
