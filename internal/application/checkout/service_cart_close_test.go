package checkout_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/akarso/shopanda/internal/application/checkout"
	"github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/testutil"
)

// statefulCartRepo stores one cart and hands out clones, so the status the
// checkout service writes is what the next caller loads (F02 / PR-1903).
type statefulCartRepo struct {
	mockCartRepo
	mu   sync.Mutex
	cart *cart.Cart
	// loaded, when set, is called after every FindByID (outside the lock).
	loaded func()
	// reopenCtxErr records ctx.Err() seen by ReopenAfterCheckout.
	reopenCtxErr error
}

func newStatefulCartRepo(c *cart.Cart) *statefulCartRepo {
	clone := *c
	return &statefulCartRepo{cart: &clone}
}

func (r *statefulCartRepo) FindByID(_ context.Context, _ string) (*cart.Cart, error) {
	r.mu.Lock()
	clone := *r.cart
	clone.Items = append([]cart.Item(nil), r.cart.Items...)
	r.mu.Unlock()
	if r.loaded != nil {
		r.loaded()
	}
	return &clone, nil
}

func (r *statefulCartRepo) CloseForCheckout(_ context.Context, _ string, v int) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return testutil.CloseCartForCheckout(r.cart, v)
}

func (r *statefulCartRepo) ReopenAfterCheckout(ctx context.Context, _ string, v int) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reopenCtxErr = ctx.Err()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return testutil.ReopenCartAfterCheckout(r.cart, v)
}

func (r *statefulCartRepo) stored() cart.Cart {
	r.mu.Lock()
	defer r.mu.Unlock()
	return *r.cart
}

// orderStep stands in for create_order: it counts orders and sets
// created_order_id like the real step does after the order is saved.
func orderStep(orders *int32) checkout.Step {
	return &mockStep{name: "create_order", fn: func(cctx *checkout.Context) error {
		n := atomic.AddInt32(orders, 1)
		cctx.SetMeta("created_order_id", fmt.Sprintf("order-%d", n))
		return nil
	}}
}

func TestService_StartCheckout_SecondSubmitDoesNotCreateSecondOrder(t *testing.T) {
	log := testLogger()
	c := activeCart(t, "cust-1")
	repo := newStatefulCartRepo(c)
	var orders int32
	wf := checkout.NewWorkflow([]checkout.Step{orderStep(&orders)}, testBus(t), log)
	svc := checkout.NewService(repo, repo, wf, log)

	if _, err := svc.StartCheckout(context.Background(), c.ID, "cust-1", validCheckoutInput()); err != nil {
		t.Fatalf("first StartCheckout: %v", err)
	}
	_, err := svc.StartCheckout(context.Background(), c.ID, "cust-1", validCheckoutInput())
	if err == nil {
		t.Fatal("second StartCheckout succeeded, want error for closed cart")
	}
	if got := atomic.LoadInt32(&orders); got != 1 {
		t.Fatalf("orders = %d, want 1", got)
	}
	stored := repo.stored()
	if stored.Status() != cart.CartStatusCheckedOut {
		t.Fatalf("cart status = %q, want checked_out", stored.Status())
	}
	if stored.Version != c.Version+1 {
		t.Fatalf("cart version = %d, want %d", stored.Version, c.Version+1)
	}
}

func TestService_StartCheckout_ParallelSubmitOneConflict(t *testing.T) {
	log := testLogger()
	c := activeCart(t, "cust-1")
	repo := newStatefulCartRepo(c)
	// Both requests load the active cart before either closes it.
	var barrier sync.WaitGroup
	barrier.Add(2)
	repo.loaded = func() {
		barrier.Done()
		barrier.Wait()
	}
	var orders int32
	wf := checkout.NewWorkflow([]checkout.Step{orderStep(&orders)}, testBus(t), log)
	svc := checkout.NewService(repo, repo, wf, log)

	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = svc.StartCheckout(context.Background(), c.ID, "cust-1", validCheckoutInput())
		}(i)
	}
	wg.Wait()

	conflicts, successes := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			successes++
		case apperror.Is(err, apperror.CodeConflict):
			conflicts++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("successes=%d conflicts=%d, want 1 and 1", successes, conflicts)
	}
	if got := atomic.LoadInt32(&orders); got != 1 {
		t.Fatalf("orders = %d, want 1", got)
	}
}

func TestService_StartCheckout_FailureBeforeOrderReopensCart(t *testing.T) {
	log := testLogger()
	c := activeCart(t, "cust-1")
	repo := newStatefulCartRepo(c)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fail := &mockStep{name: "reserve_inventory", fn: func(*checkout.Context) error {
		cancel() // the reopen must not depend on the request context
		return errors.New("out of stock")
	}}
	wf := checkout.NewWorkflow([]checkout.Step{fail}, testBus(t), log)
	svc := checkout.NewService(repo, repo, wf, log)

	result, err := svc.StartCheckout(ctx, c.ID, "cust-1", validCheckoutInput())
	if err == nil {
		t.Fatal("expected workflow error")
	}
	if repo.reopenCtxErr != nil {
		t.Fatalf("reopen ran on a cancelled context: %v", repo.reopenCtxErr)
	}
	stored := repo.stored()
	if !stored.IsActive() {
		t.Fatalf("cart status = %q, want active", stored.Status())
	}
	if stored.Version != c.Version+2 {
		t.Fatalf("cart version = %d, want %d (close + reopen)", stored.Version, c.Version+2)
	}
	if result == nil || result.Cart == nil || !result.Cart.IsActive() || result.Cart.Version != stored.Version {
		t.Fatalf("in-memory cart not reopened: %+v", result)
	}

	// The shopper can retry the same cart.
	var orders int32
	svc = checkout.NewService(repo, repo, checkout.NewWorkflow([]checkout.Step{orderStep(&orders)}, testBus(t), log), log)
	if _, err := svc.StartCheckout(context.Background(), c.ID, "cust-1", validCheckoutInput()); err != nil {
		t.Fatalf("retry StartCheckout: %v", err)
	}
	if orders != 1 {
		t.Fatalf("orders = %d, want 1", orders)
	}
}

func TestService_StartCheckout_FailureAfterOrderKeepsCartClosed(t *testing.T) {
	log := testLogger()
	c := activeCart(t, "cust-1")
	repo := newStatefulCartRepo(c)
	var orders int32
	fail := &mockStep{name: "initiate_payment", fn: func(*checkout.Context) error {
		return errors.New("payment provider down")
	}}
	wf := checkout.NewWorkflow([]checkout.Step{orderStep(&orders), fail}, testBus(t), log)
	svc := checkout.NewService(repo, repo, wf, log)

	if _, err := svc.StartCheckout(context.Background(), c.ID, "cust-1", validCheckoutInput()); err == nil {
		t.Fatal("expected workflow error")
	}
	if stored := repo.stored(); stored.Status() != cart.CartStatusCheckedOut {
		t.Fatalf("cart status = %q, want checked_out (order exists)", stored.Status())
	}
	if _, err := svc.StartCheckout(context.Background(), c.ID, "cust-1", validCheckoutInput()); err == nil {
		t.Fatal("resubmit succeeded, want error for closed cart")
	}
	if orders != 1 {
		t.Fatalf("orders = %d, want 1", orders)
	}
}

func TestService_StartCheckout_PanicBeforeOrderReopensCart(t *testing.T) {
	log := testLogger()
	c := activeCart(t, "cust-1")
	repo := newStatefulCartRepo(c)
	boom := &mockStep{name: "plugin_step", fn: func(*checkout.Context) error { panic("boom") }}
	wf := checkout.NewWorkflow([]checkout.Step{boom}, testBus(t), log)
	svc := checkout.NewService(repo, repo, wf, log)

	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic to propagate")
			}
		}()
		_, _ = svc.StartCheckout(context.Background(), c.ID, "cust-1", validCheckoutInput())
	}()
	if stored := repo.stored(); !stored.IsActive() {
		t.Fatalf("cart status = %q, want active after panic", stored.Status())
	}
}

func TestService_StartCheckout_ChangedCartVersionConflicts(t *testing.T) {
	log := testLogger()
	c := activeCart(t, "cust-1")
	repo := newStatefulCartRepo(c)
	// Another writer saves the cart between load and close.
	repo.loaded = func() {
		repo.mu.Lock()
		repo.cart.Version++
		repo.mu.Unlock()
	}
	var orders int32
	wf := checkout.NewWorkflow([]checkout.Step{orderStep(&orders)}, testBus(t), log)
	svc := checkout.NewService(repo, repo, wf, log)

	_, err := svc.StartCheckout(context.Background(), c.ID, "cust-1", validCheckoutInput())
	if !apperror.Is(err, apperror.CodeConflict) {
		t.Fatalf("err = %v, want conflict", err)
	}
	if orders != 0 {
		t.Fatalf("orders = %d, want 0", orders)
	}
	if stored := repo.stored(); !stored.IsActive() {
		t.Fatalf("cart status = %q, want active", stored.Status())
	}
}
