package postgres_test

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	returnsapp "github.com/akarso/shopanda/internal/application/returns"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/order"
	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// barrierReturnRepo holds the first two early quantity checks (FindByOrderID
// outside a transaction) until both have read, so both requests pass the
// early check before either saves. Transaction-bound reads (WithTx) go to
// the plain repo and are not held.
type barrierReturnRepo struct {
	*postgres.ReturnRepo
	calls   atomic.Int32
	arrived sync.WaitGroup
}

func (r *barrierReturnRepo) FindByOrderID(ctx context.Context, orderID string) ([]domainReturns.Return, error) {
	list, err := r.ReturnRepo.FindByOrderID(ctx, orderID)
	if r.calls.Add(1) <= 2 {
		r.arrived.Done()
		done := make(chan struct{})
		go func() { r.arrived.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			return nil, errors.New("barrier timeout")
		}
	}
	return list, err
}

// PR-1923 (F11): two concurrent requests for all units of a qty-2 line must
// not both succeed.
func TestReturnRequest_ConcurrentRequestsCannotOverReturn(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	cleanupReceiveRows(t, db)
	t.Cleanup(func() { cleanupReceiveRows(t, db) })
	ctx := context.Background()

	product := createTestProduct(t, db)
	variantRepo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	variant, err := catalog.NewVariant(receiveVariantLow, product.ID, "SKU-RET-LOCK")
	if err != nil {
		t.Fatalf("NewVariant: %v", err)
	}
	if err := variantRepo.Create(ctx, &variant); err != nil {
		t.Fatalf("Create variant: %v", err)
	}
	stockRepo, err := postgres.NewStockRepo(db)
	if err != nil {
		t.Fatalf("NewStockRepo: %v", err)
	}
	entry, err := inventory.NewStockEntry(receiveVariantLow, 0)
	if err != nil {
		t.Fatalf("NewStockEntry: %v", err)
	}
	if err := stockRepo.SetStock(ctx, &entry); err != nil {
		t.Fatalf("SetStock: %v", err)
	}
	orderRepo, err := postgres.NewOrderRepo(db)
	if err != nil {
		t.Fatalf("NewOrderRepo: %v", err)
	}
	item, err := order.NewItem(receiveVariantLow, "SKU-RET-LOCK", "Widget", 2, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("order.NewItem: %v", err)
	}
	ord, err := order.NewOrder(id.New(), "cust-1", "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := ord.Confirm(); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if err := ord.MarkPaid(); err != nil {
		t.Fatalf("MarkPaid: %v", err)
	}
	if err := orderRepo.Save(ctx, &ord); err != nil {
		t.Fatalf("Save order: %v", err)
	}

	plain, err := postgres.NewReturnRepo(db)
	if err != nil {
		t.Fatalf("NewReturnRepo: %v", err)
	}
	returns := &barrierReturnRepo{ReturnRepo: plain}
	returns.arrived.Add(2)
	log := logger.NewWithWriter(io.Discard, "info")
	svc := returnsapp.NewService(returns, orderRepo, stockRepo, variantRepo, noopPayments{}, nil, event.NewBus(log), log).
		WithTxStarter(db)

	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = svc.RequestReturn(ctx, ord.ID, "cust-1", "damaged",
				[]returnsapp.RequestLine{{VariantID: receiveVariantLow, Quantity: 2}})
		}(i)
	}
	close(start)
	wg.Wait()

	var ok, refused int
	for _, err := range errs {
		var ae *apperror.Error
		switch {
		case err == nil:
			ok++
		case errors.As(err, &ae) && ae.Code == apperror.CodeValidation:
			refused++
		default:
			t.Fatalf("RequestReturn: unexpected error %v", err)
		}
	}
	if ok != 1 || refused != 1 {
		t.Fatalf("succeeded = %d, refused = %d (errs %v), want exactly one of each", ok, refused, errs)
	}
	stored, err := plain.FindByOrderID(ctx, ord.ID)
	if err != nil {
		t.Fatalf("FindByOrderID: %v", err)
	}
	units := 0
	for _, ret := range stored {
		for _, it := range ret.Items() {
			units += it.Quantity
		}
	}
	if len(stored) != 1 || units != 2 {
		t.Fatalf("stored returns = %d holding %d units, want 1 holding 2", len(stored), units)
	}
}

func TestReturnRepo_LockOrderForReturns(t *testing.T) {
	db := testDB(t)
	repo, err := postgres.NewReturnRepo(db)
	if err != nil {
		t.Fatalf("NewReturnRepo: %v", err)
	}
	ctx := context.Background()
	if _, err := repo.LockOrderForReturns(ctx, id.New()); err == nil {
		t.Fatal("expected error outside a transaction")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	defer tx.Rollback()
	bound := repo.WithTx(tx).(*postgres.ReturnRepo)
	found, err := bound.LockOrderForReturns(ctx, id.New())
	if err != nil || found {
		t.Fatalf("missing order: found=%v err=%v, want false, nil", found, err)
	}
}
