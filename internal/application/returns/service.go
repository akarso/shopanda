package returns

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	assignmentapp "github.com/akarso/shopanda/internal/application/assignment"
	downloadapp "github.com/akarso/shopanda/internal/application/download"
	voucherapp "github.com/akarso/shopanda/internal/application/voucher"
	domainAssignment "github.com/akarso/shopanda/internal/domain/assignment"
	"github.com/akarso/shopanda/internal/domain/catalog"
	domainDownload "github.com/akarso/shopanda/internal/domain/download"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/pricing"
	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
	"github.com/akarso/shopanda/internal/domain/shared"
	domainVoucher "github.com/akarso/shopanda/internal/domain/voucher"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// TxStarter begins the transaction that commits MarkReceived, restock, and
// RestockedAt together. *sql.DB satisfies it.
type TxStarter interface {
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

type txReturnRepo interface {
	domainReturns.Repository
	WithTx(tx *sql.Tx) domainReturns.Repository
}

type txStockRepo interface {
	inventory.StockRepository
	WithTx(tx *sql.Tx) inventory.StockRepository
}

type lockingStockRepo interface {
	GetStockForUpdate(ctx context.Context, variantID string) (inventory.StockEntry, error)
}

// restockReturnRepo locks the return row and records restock only while
// restocked_at is null. Both methods run on the transaction-bound repo.
type restockReturnRepo interface {
	LockForRestock(ctx context.Context, id string) (*domainReturns.Return, error)
	UpdateIfUnrestocked(ctx context.Context, ret *domainReturns.Return) error
}

// orderReturnLocker locks the order row for the caller's transaction so
// return requests of one order run one at a time (PR-1923). It runs on the
// transaction-bound return repo; false means the order does not exist.
type orderReturnLocker interface {
	LockOrderForReturns(ctx context.Context, orderID string) (bool, error)
}

// assignmentHooks is the ProductAssignment surface returns needs
// (PR-1072). *assignmentapp.Flow satisfies it.
type assignmentHooks interface {
	AssertParentReturnable(ctx context.Context, parentUnitID string, skipChildUnitIDs ...string) error
	RevokeForUnit(ctx context.Context, childUnitID, reason string) (*domainAssignment.ProductAssignment, error)
	BindsTx() bool
	WithTx(tx *sql.Tx) *assignmentapp.Flow
}

// grantHooks is the DownloadGrant surface returns needs (PR-1075).
// *downloadapp.Service satisfies it.
type grantHooks interface {
	RevokeForOrderItem(ctx context.Context, orderItemID, reason string) ([]*domainDownload.DownloadGrant, error)
	ListByOrderItem(ctx context.Context, orderItemID string) ([]domainDownload.DownloadGrant, error)
	BindsTx() bool
	WithTx(tx *sql.Tx) *downloadapp.Service
}

// grantIssuer retries DownloadGrant issuance after a blocking return is
// rejected or cancelled (PR-1075). *downloadapp.Issuer satisfies it.
type grantIssuer interface {
	IssueForOrder(ctx context.Context, orderID string) (int, error)
}

// voucherHooks voids issued vouchers on approve/refund (Phase 18).
// *voucherapp.Service satisfies it.
type voucherHooks interface {
	VoidForOrderItem(ctx context.Context, orderItemID string) ([]domainVoucher.Voucher, error)
	ListByOrder(ctx context.Context, orderID string) ([]domainVoucher.Voucher, error)
	BindsTx() bool
	WithTx(tx *sql.Tx) *voucherapp.Service
}

// voucherIssuer retries voucher issuance after a blocking return is closed.
type voucherIssuer interface {
	IssueForOrder(ctx context.Context, orderID string) (int, error)
}

// Service orchestrates the return (RMA) workflow.
type Service struct {
	returns         domainReturns.Repository
	orders          order.OrderRepository
	stock           inventory.StockRepository
	variants        catalog.VariantRepository
	payments        payment.PaymentRepository
	refunders       func(payment.PaymentMethod) (payment.Refunder, bool)
	bus             *event.Bus
	log             logger.Logger
	txStarter       TxStarter
	assignments     assignmentHooks
	grants          grantHooks
	issuer          grantIssuer
	vouchers        voucherHooks
	voucherIssuer   voucherIssuer
	voucherSettings voucherSettingsFinder
	products        catalog.ProductRepository
	storeCredit     storeCreditRestorer
}

// storeCreditRestorer gives store credit back to a customer; a repeat call
// with the same idempotency key credits once. *storecreditapp.Service
// satisfies it (Restore: the customer's own money, no issuance cap).
type storeCreditRestorer interface {
	Restore(ctx context.Context, customerID string, amount shared.Money, note, idempotencyKey string) error
}

// WithStoreCredit wires the store credit service that return refunds give
// the store credit part back through (PR-1929). Without it, a refund with a
// store credit part fails before any money moves.
func (s *Service) WithStoreCredit(credits storeCreditRestorer) *Service {
	s.storeCredit = credits
	return s
}

// voucherSettingsFinder looks up live voucher_settings for partial-return
// refusal when the order line has no checkout entitlement snapshot yet.
type voucherSettingsFinder interface {
	FindByProductID(ctx context.Context, productID string) (*domainVoucher.Settings, error)
}

// WithTxStarter wires the transaction used by Receive. Without it, Receive
// fails closed before any status or stock write.
func (s *Service) WithTxStarter(starter TxStarter) *Service {
	if s == nil {
		return nil
	}
	s.txStarter = starter
	return s
}

// WithAssignmentFlow hooks ProductAssignment into returns (PR-1072).
// Nil skips the parent-with-children block and revoke-on-approve/refund
// (tests without assignment). Production always wires the flow.
// A typed-nil *Flow must clear the interface; storing it would make
// s.assignments != nil while method calls still hit a nil receiver.
func (s *Service) WithAssignmentFlow(flow *assignmentapp.Flow) *Service {
	if s == nil {
		return nil
	}
	if flow == nil {
		s.assignments = nil
	} else {
		s.assignments = flow
	}
	return s
}

// WithDownloadGrants hooks DownloadGrant revoke into approve/refund
// (PR-1075), same timing as assignment revoke. Nil skips grant revoke
// (tests without grants). Production always wires the service.
func (s *Service) WithDownloadGrants(grants *downloadapp.Service) *Service {
	if s == nil {
		return nil
	}
	if grants == nil {
		s.grants = nil
	} else {
		s.grants = grants
	}
	return s
}

// WithDownloadGrantIssuer hooks grant re-issuance after Reject/Cancel so
// lines skipped while a return was requested still get grants once the
// blocking return is gone. Nil skips retry (tests). Production wires the
// issuer. Failures are logged — they must not undo a closed return.
func (s *Service) WithDownloadGrantIssuer(issuer *downloadapp.Issuer) *Service {
	if s == nil {
		return nil
	}
	if issuer == nil {
		s.issuer = nil
	} else {
		s.issuer = issuer
	}
	return s
}

// WithVouchers hooks voucher void into approve/refund (Phase 18).
func (s *Service) WithVouchers(v *voucherapp.Service) *Service {
	if s == nil {
		return nil
	}
	if v == nil {
		s.vouchers = nil
	} else {
		s.vouchers = v
	}
	return s
}

// WithVoucherIssuer retries voucher issuance after Reject/Cancel.
func (s *Service) WithVoucherIssuer(issuer *voucherapp.Issuer) *Service {
	if s == nil {
		return nil
	}
	if issuer == nil {
		s.voucherIssuer = nil
	} else {
		s.voucherIssuer = issuer
	}
	return s
}

// WithVoucherSettings refuses partial returns when live settings would still
// issue codes for a line that has no checkout snapshot yet.
func (s *Service) WithVoucherSettings(finder voucherSettingsFinder) *Service {
	if s == nil {
		return nil
	}
	s.voucherSettings = finder
	return s
}

// WithProducts loads product type for live voucher-settings partial checks
// (issuer only issues for virtual products).
func (s *Service) WithProducts(products catalog.ProductRepository) *Service {
	if s == nil {
		return nil
	}
	s.products = products
	return s
}

func (s *Service) retryDownloadGrantsAfterReturnClosed(ctx context.Context, orderID string) {
	if s == nil || s.issuer == nil {
		return
	}
	if _, err := s.issuer.IssueForOrder(ctx, orderID); err != nil {
		s.log.Warn("returns: download grant retry after return closed failed", map[string]interface{}{
			"order_id": orderID,
			"error":    err.Error(),
		})
	}
	if s.voucherIssuer != nil {
		if _, err := s.voucherIssuer.IssueForOrder(ctx, orderID); err != nil {
			s.log.Warn("returns: voucher issue retry after return closed failed", map[string]interface{}{
				"order_id": orderID,
				"error":    err.Error(),
			})
		}
	}
}

// AssertNotOnOpenReturn fails when unitID appears on a return that still
// blocks rebinding: requested / approved / received, or refunded.
// Rejected and cancelled are skipped so a closed RMA does not trap the
// unit. Wired into assignment.Flow so AssignOwned / AdminAssign /
// RecordPurchase / ListOwnedParents cannot treat a refunded ticket as a
// fresh parent or child.
func (s *Service) AssertNotOnOpenReturn(ctx context.Context, unitID string) error {
	blocked, err := s.UnitsOnBlockingReturn(ctx, []string{unitID})
	if err != nil {
		return err
	}
	if len(blocked) > 0 {
		return apperror.Validation(assignmentapp.UnitOnOpenReturnMessage)
	}
	return nil
}

// UnitsOnBlockingReturn reports which of unitIDs appear on an open or
// refunded return. Loads returns once per unique order ID so
// ListOwnedParents does not N+1 FindByOrderID across sibling lines.
func (s *Service) UnitsOnBlockingReturn(ctx context.Context, unitIDs []string) (map[string]struct{}, error) {
	blocked := make(map[string]struct{})
	if s == nil {
		return blocked, nil
	}
	type unitRef struct {
		unitID    string
		variantID string
	}
	byOrder := make(map[string][]unitRef)
	seen := make(map[string]struct{}, len(unitIDs))
	for _, unitID := range unitIDs {
		unitID = strings.TrimSpace(unitID)
		if unitID == "" {
			continue
		}
		orderID, variantID, ok := domainAssignment.SplitUnitID(unitID)
		if !ok {
			continue
		}
		if canon, ok := domainAssignment.CanonicalUnitID(unitID); ok {
			unitID = canon
			orderID, variantID, _ = domainAssignment.SplitUnitID(canon)
		}
		if _, dup := seen[unitID]; dup {
			continue
		}
		seen[unitID] = struct{}{}
		byOrder[orderID] = append(byOrder[orderID], unitRef{unitID: unitID, variantID: variantID})
	}
	for orderID, refs := range byOrder {
		list, err := s.returns.FindByOrderID(ctx, orderID)
		if err != nil {
			return nil, fmt.Errorf("returns: open-return check: %w", err)
		}
		blockingVariants := make(map[string]struct{})
		for _, ret := range list {
			st := ret.Status()
			// Rejected/cancelled no longer block; refunded stays blocked so a
			// returned unit cannot be re-bound as if the RMA never happened.
			if st.IsTerminal() && st != domainReturns.StatusRefunded {
				continue
			}
			for _, item := range ret.Items() {
				blockingVariants[item.VariantID] = struct{}{}
			}
		}
		for _, ref := range refs {
			if _, ok := blockingVariants[ref.variantID]; ok {
				blocked[ref.unitID] = struct{}{}
			}
		}
	}
	return blocked, nil
}

// NewService creates a return workflow service.
// refunder may be nil; provider refunds are skipped when unavailable.
func NewService(
	returns domainReturns.Repository,
	orders order.OrderRepository,
	stock inventory.StockRepository,
	variants catalog.VariantRepository,
	payments payment.PaymentRepository,
	refunder payment.Refunder,
	bus *event.Bus,
	log logger.Logger,
) *Service {
	if returns == nil {
		panic("returns.NewService: nil returns repository")
	}
	if orders == nil {
		panic("returns.NewService: nil orders repository")
	}
	if stock == nil {
		panic("returns.NewService: nil stock repository")
	}
	if variants == nil {
		panic("returns.NewService: nil variants repository")
	}
	if payments == nil {
		panic("returns.NewService: nil payments repository")
	}
	if bus == nil {
		panic("returns.NewService: nil event bus")
	}
	if log == nil {
		panic("returns.NewService: nil logger")
	}
	return &Service{
		returns:  returns,
		orders:   orders,
		stock:    stock,
		variants: variants,
		payments: payments,
		refunders: func(method payment.PaymentMethod) (payment.Refunder, bool) {
			if method == payment.MethodStripe {
				return refunder, refunder != nil
			}
			return nil, method == payment.MethodManual
		},
		bus: bus,
		log: log,
	}
}

// WithRefunders resolves refund capability. The flag indicates registration,
// and a registered method may return a nil refunder for offline settlement.
func (s *Service) WithRefunders(lookup func(payment.PaymentMethod) (payment.Refunder, bool)) *Service {
	if lookup == nil {
		panic("returns.WithRefunders: nil provider lookup")
	}
	s.refunders = lookup
	return s
}

// RequestLine identifies a quantity to return for an order variant.
type RequestLine struct {
	VariantID string
	Quantity  int
}

// RequestReturn creates a return in requested status after validating the order and quantities.
func (s *Service) RequestReturn(ctx context.Context, orderID, customerID, reason string, lines []RequestLine) (*domainReturns.Return, error) {
	if orderID == "" {
		return nil, apperror.Validation("order id must not be empty")
	}
	if reason == "" {
		return nil, apperror.Validation("reason must not be empty")
	}
	if len(lines) == 0 {
		return nil, apperror.Validation("at least one return line is required")
	}

	ord, err := s.orders.FindByID(ctx, orderID)
	if err != nil {
		return nil, fmt.Errorf("returns: find order: %w", err)
	}
	if ord == nil {
		return nil, apperror.NotFound("order not found")
	}
	// Owner first: a foreign order answers the same whatever its status (PR-1999).
	if !ownsOrder(ord, customerID) {
		return nil, apperror.Validation("order does not belong to customer")
	}
	if ord.Status() != order.OrderStatusPaid {
		return nil, apperror.Validation("returns are only allowed for paid orders")
	}

	basis, err := newRefundBasis(ord)
	if err != nil {
		return nil, err
	}
	returnItems, err := s.buildReturnItems(basis.items, lines)
	if err != nil {
		return nil, err
	}
	// Early check for a fast error; persistNewReturnLocked re-checks under
	// the order lock and that check is the authority (PR-1923, F11).
	if _, err := s.validateReturnQuantities(ctx, s.returns, orderID, basis, returnItems); err != nil {
		return nil, err
	}
	if err := s.assertParentsReturnable(ctx, orderID, returnItems); err != nil {
		return nil, err
	}

	build := func(items []domainReturns.Item, shipping returnShipping) (domainReturns.Return, error) {
		ret, err := domainReturns.NewReturn(id.New(), orderID, ord.CustomerID, reason, ord.Currency, items)
		if err != nil {
			return domainReturns.Return{}, apperror.Validation(err.Error())
		}
		if err := ret.SetShippingRefund(shipping.amount, shipping.tax); err != nil {
			return domainReturns.Return{}, apperror.Validation(err.Error())
		}
		return ret, nil
	}
	ret, err := s.persistNewReturnLocked(ctx, orderID, basis, returnItems, build)
	if err != nil {
		return nil, err
	}
	s.publish(ctx, domainReturns.EventReturnRequested, ret)
	return &ret, nil
}

// Approve transitions requested → approved.
//
// PR-1072: a parent unit with live assigned children not also on this
// return is refused. The status transition runs in memory first; then
// revoke + Update commit in one transaction so a failed persist leaves
// assignments intact. Refund also revokes as an idempotent safety net.
func (s *Service) Approve(ctx context.Context, returnID string) (*domainReturns.Return, error) {
	ret, err := s.loadReturn(ctx, returnID)
	if err != nil {
		return nil, err
	}
	if err := s.assertParentsReturnable(ctx, ret.OrderID, ret.Items()); err != nil {
		return nil, err
	}
	if err := ret.Approve(); err != nil {
		return nil, apperror.Validation(err.Error())
	}
	if err := s.persistReturnWithAssignmentRevoke(ctx, ret, assignmentapp.RevokeReasonReturnApproved, "approve"); err != nil {
		return nil, err
	}
	s.publish(ctx, domainReturns.EventReturnApproved, *ret)
	return ret, nil
}

// Reject transitions requested → rejected.
func (s *Service) Reject(ctx context.Context, returnID string) (*domainReturns.Return, error) {
	ret, err := s.loadReturn(ctx, returnID)
	if err != nil {
		return nil, err
	}
	if err := ret.Reject(); err != nil {
		return nil, apperror.Validation(err.Error())
	}
	if err := persistReturnUpdate(s.returns.Update(ctx, ret), "reject"); err != nil {
		return nil, err
	}
	s.publish(ctx, domainReturns.EventReturnRejected, *ret)
	// Requested returns block grant issuance; retry now that the block is gone.
	s.retryDownloadGrantsAfterReturnClosed(ctx, ret.OrderID)
	return ret, nil
}

// Cancel transitions requested → cancelled.
func (s *Service) Cancel(ctx context.Context, returnID string) (*domainReturns.Return, error) {
	ret, err := s.loadReturn(ctx, returnID)
	if err != nil {
		return nil, err
	}
	if err := ret.Cancel(); err != nil {
		return nil, apperror.Validation(err.Error())
	}
	if err := persistReturnUpdate(s.returns.Update(ctx, ret), "cancel"); err != nil {
		return nil, err
	}
	s.publish(ctx, domainReturns.EventReturnCancelled, *ret)
	// Requested returns block grant issuance; retry now that the block is gone.
	s.retryDownloadGrantsAfterReturnClosed(ctx, ret.OrderID)
	return ret, nil
}

// Receive transitions approved → received and restocks inventory.
//
// Classification uses the order line's Restockable snapshot and runs before
// the transaction so a missing order line fails with no MarkReceived and no
// SetStock. Inside the transaction the return row is locked FOR UPDATE. If
// RestockedAt is already set, the transaction rolls back and Receive returns
// success without adding stock. Otherwise MarkReceived (when still approved),
// every GetStockForUpdate + SetStock, and RecordRestocked commit together.
// The restock update matches only while restocked_at IS NULL. Zero rows means
// another writer won: this transaction rolls back and Receive returns the
// stored return as an idempotent success.
//
// A row already stored as received with RestockedAt nil (the previous
// non-transactional Receive could stop between those writes) still restocks
// inside the same transaction and then sets RestockedAt. Do not retry those
// legacy rows if stock was already incremented: this path cannot see which
// lines the old Receive wrote. New failures do not land in that state.
func (s *Service) Receive(ctx context.Context, returnID string) (*domainReturns.Return, error) {
	ret, err := s.loadReturn(ctx, returnID)
	if err != nil {
		return nil, err
	}
	if ret.RestockedAt != nil {
		return ret, nil
	}
	if ret.Status() != domainReturns.StatusApproved && ret.Status() != domainReturns.StatusReceived {
		return nil, apperror.Validation("return is not in a receivable state")
	}
	// Re-check parent gate: an assignment may have landed after approve.
	if err := s.assertParentsReturnable(ctx, ret.OrderID, ret.Items()); err != nil {
		return nil, err
	}

	ord, err := s.orders.FindByID(ctx, ret.OrderID)
	if err != nil {
		return nil, fmt.Errorf("returns: find order: %w", err)
	}
	if ord == nil {
		return nil, apperror.NotFound("order not found")
	}
	orderItems := indexOrderItems(ord.Items())
	targets := make([]domainReturns.Item, 0, len(ret.Items()))
	for _, item := range ret.Items() {
		line, ok := orderItems[item.VariantID]
		if !ok {
			return nil, apperror.Wrap(apperror.CodeValidation, "return line is not on the order", fmt.Errorf("variant %s", item.VariantID))
		}
		if line.Restockable {
			targets = append(targets, item)
		}
	}
	sort.Slice(targets, func(i, j int) bool {
		return targets[i].VariantID < targets[j].VariantID
	})

	if s.txStarter == nil {
		return nil, apperror.Internal("returns: transaction starter is required")
	}
	txReturns, ok := s.returns.(txReturnRepo)
	if !ok {
		return nil, apperror.Internal("returns: return repository does not support transactions")
	}
	txStock, ok := s.stock.(txStockRepo)
	if !ok {
		return nil, apperror.Internal("returns: stock repository does not support transactions")
	}

	tx, err := s.txStarter.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("returns: begin tx: %w", err)
	}
	defer tx.Rollback()

	boundReturns := txReturns.WithTx(tx)
	returnLocker, ok := boundReturns.(restockReturnRepo)
	if !ok {
		return nil, apperror.Internal("returns: return repository does not support restock locks")
	}
	boundStock := txStock.WithTx(tx)
	stockLocker, ok := boundStock.(lockingStockRepo)
	if !ok {
		return nil, apperror.Internal("returns: stock repository does not support row locks")
	}

	locked, err := returnLocker.LockForRestock(ctx, ret.ID)
	if err != nil {
		return nil, fmt.Errorf("returns: lock return: %w", err)
	}
	if locked == nil {
		return nil, apperror.NotFound("return not found")
	}
	if locked.RestockedAt != nil {
		return locked, nil
	}
	if locked.Status() != domainReturns.StatusApproved && locked.Status() != domainReturns.StatusReceived {
		return nil, apperror.Validation("return is not in a receivable state")
	}

	now := time.Now().UTC()
	if locked.Status() == domainReturns.StatusApproved {
		if err := locked.MarkReceived(); err != nil {
			return nil, apperror.Validation(err.Error())
		}
		if err := persistReturnUpdate(boundReturns.Update(ctx, locked), "receive"); err != nil {
			return nil, err
		}
	}

	type restocked struct {
		variantID string
		onHand    int
		delta     int
	}
	events := make([]restocked, 0, len(targets))
	for _, item := range targets {
		entry, err := stockLocker.GetStockForUpdate(ctx, item.VariantID)
		if err != nil {
			return nil, fmt.Errorf("returns: get stock: %w", err)
		}
		next, err := addRestockQty(entry.Quantity, item.Quantity)
		if err != nil {
			return nil, fmt.Errorf("returns: restock: %w", err)
		}
		entry.Quantity = next
		entry.UpdatedAt = now
		if err := boundStock.SetStock(ctx, &entry); err != nil {
			return nil, fmt.Errorf("returns: restock: %w", err)
		}
		events = append(events, restocked{variantID: item.VariantID, onHand: entry.Quantity, delta: item.Quantity})
	}
	if err := locked.RecordRestocked(now); err != nil {
		return nil, apperror.Validation(err.Error())
	}
	if err := returnLocker.UpdateIfUnrestocked(ctx, locked); err != nil {
		if errors.Is(err, domainReturns.ErrAlreadyRestocked) {
			fresh, ferr := s.returns.FindByID(ctx, ret.ID)
			if ferr != nil {
				return nil, fmt.Errorf("returns: reload restocked: %w", ferr)
			}
			if fresh == nil {
				return nil, apperror.NotFound("return not found")
			}
			return fresh, nil
		}
		return nil, fmt.Errorf("returns: receive restock update: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("returns: receive commit: %w", err)
	}
	for _, ev := range events {
		s.publishStockUpdated(ctx, ev.variantID, ev.onHand, ev.delta)
	}
	s.publish(ctx, domainReturns.EventReturnReceived, *locked)
	return locked, nil
}

// Refund sends the provider refund and then commits received → refunded.
//
// PR-1921 (F09): the provider is called first, with the return id as the
// refund reference (PR-1922), and the return is marked refunded only after it
// succeeds. A provider failure leaves the return received and returns the
// error so the admin can retry. When the provider succeeded but the commit
// fails, a retry calls the provider again with the same reference (the
// provider replays the earlier refund) and then commits.
//
// Registered methods without a refunder settle offline. A removed provider
// leaves the return received so an operator can restore the provider and retry.
//
// PR-1929 (F38, D10): the refund is split like the payment. The card part
// goes to the provider (skipped when zero); the store credit part is given
// back to the order's customer with the key return-refund:<return id>
// (skipped when zero), after the provider call and before the commit. A
// failure after the provider call leaves the return received; a retry
// repeats both (each idempotent) and commits. The split is stored.
//
// PR-1072: parent gate re-checks; revoke + Update share one transaction.
// Revoke is idempotent so a return approved before assignment wiring, or a
// child rebound outside Flow, still ends revoked.
func (s *Service) Refund(ctx context.Context, returnID string) (*domainReturns.Return, error) {
	ret, err := s.loadReturn(ctx, returnID)
	if err != nil {
		return nil, err
	}
	if ret.Status() == domainReturns.StatusRefunded {
		return ret, nil
	}

	// Stage refund changes independently of the repository's returned record.
	staged := ret.Clone()
	ret = &staged

	ord, err := s.orders.FindByID(ctx, ret.OrderID)
	if err != nil {
		return nil, fmt.Errorf("returns: find order: %w", err)
	}
	if ord == nil {
		return nil, apperror.NotFound("order not found")
	}
	paid, err := newOrderPaidSplit(ord)
	if err != nil {
		return nil, err
	}
	p, err := s.payments.FindByOrderID(ctx, ret.OrderID)
	if err != nil {
		return nil, fmt.Errorf("returns: find payment: %w", err)
	}
	if p == nil {
		// An order paid wholly by store credit has no payment (PR-1929).
		if paid.card() > 0 {
			return nil, apperror.Validation("payment not found for order")
		}
	} else if p.Status() != payment.StatusCompleted {
		return nil, apperror.Validation("payment is not in a refundable state")
	}

	if err := s.assertParentsReturnable(ctx, ret.OrderID, ret.Items()); err != nil {
		return nil, err
	}
	// Refusals the commit would raise are checked before money moves; the
	// in-transaction check stays the authority.
	if s.vouchers != nil {
		if err := assertNoRedeemedVouchersOnReturn(ctx, s.vouchers, ret); err != nil {
			return nil, err
		}
	}

	// The transition is checked in memory before the provider call; nothing
	// is stored until the provider has accepted the refund.
	now := time.Now().UTC()
	if err := ret.MarkRefunded(now); err != nil {
		return nil, apperror.Validation(err.Error())
	}
	// Each line refunds its net + VAT share; a full return adds shipping
	// (PR-1917, PR-1926).
	total, err := ret.TotalAmount()
	if err != nil {
		return nil, fmt.Errorf("returns: total amount: %w", err)
	}
	split, err := s.splitRefund(ctx, ret, paid, p, total)
	if err != nil {
		return nil, err
	}
	if split.StoreCredit > 0 {
		if s.storeCredit == nil {
			return nil, fmt.Errorf("returns: store credit refund of %d needed but store credit is not wired", split.StoreCredit)
		}
		if strings.TrimSpace(ord.CustomerID) == "" {
			return nil, apperror.Validation("order paid with store credit has no customer to give the store credit back to")
		}
	}
	cardMoney, err := shared.NewMoney(split.Card, total.Currency())
	if err != nil {
		return nil, fmt.Errorf("returns: card refund: %w", err)
	}
	creditMoney, err := shared.NewMoney(split.StoreCredit, total.Currency())
	if err != nil {
		return nil, fmt.Errorf("returns: store credit refund: %w", err)
	}
	if err := ret.SetRefundSplit(cardMoney, creditMoney); err != nil {
		return nil, fmt.Errorf("returns: refund split: %w", err)
	}

	var refunder payment.Refunder
	if split.Card > 0 && p != nil && s.refunders != nil {
		provider, registered := s.refunders(p.Method)
		if !registered {
			return nil, apperror.Unavailable("payment provider is unavailable for this return")
		}
		if provider != nil {
			if p.ProviderRef == "" {
				return nil, apperror.Validation("payment has no provider reference")
			}
			refunder = provider
		}
	}
	sentToProvider := refunder != nil
	if sentToProvider {
		// The return id names the refund: a retry keeps the provider
		// idempotency key, another return of the same value gets its own.
		if _, err := refunder.Refund(ctx, p.ProviderRef, split.Card, total.Currency(), ret.ID); err != nil {
			return nil, fmt.Errorf("returns: provider refund: %w", err)
		}
	}
	if split.StoreCredit > 0 {
		// The key makes a retry (after a later failure) credit once.
		if err := s.storeCredit.Restore(ctx, ord.CustomerID, creditMoney,
			returnRefundCreditNote(ret), returnRefundCreditKey(ret.ID)); err != nil {
			s.log.Error("returns.refund.store_credit_failed", err, map[string]interface{}{
				"return_id":     ret.ID,
				"order_id":      ret.OrderID,
				"card_amount":   split.Card,
				"credit_amount": split.StoreCredit,
				"provider_sent": sentToProvider,
			})
			return nil, fmt.Errorf("returns: store credit refund: %w", err)
		}
	}

	if err := s.persistReturnWithAssignmentRevoke(ctx, ret, assignmentapp.RevokeReasonReturnRefunded, "refund"); err != nil {
		if sentToProvider || split.StoreCredit > 0 {
			s.log.Error("returns.refund.commit_failed_after_provider", err, map[string]interface{}{
				"return_id":     ret.ID,
				"order_id":      ret.OrderID,
				"amount":        total.Amount(),
				"card_amount":   split.Card,
				"credit_amount": split.StoreCredit,
			})
		}
		return nil, err
	}

	s.publish(ctx, domainReturns.EventReturnRefunded, *ret)
	return ret, nil
}

// returnRefundCreditKey is the store credit idempotency key of a return
// refund (PR-1929): one credit per return, however often Refund is retried.
func returnRefundCreditKey(returnID string) string {
	return "return-refund:" + returnID
}

func returnRefundCreditNote(ret *domainReturns.Return) string {
	return fmt.Sprintf("return refund %s (order %s)", ret.ID, ret.OrderID)
}

// orderPaidSplit is how the order was paid (D10): grand total and the part
// store credit covered.
type orderPaidSplit struct {
	grand  shared.Money
	credit int64
}

func newOrderPaidSplit(ord *order.Order) (orderPaidSplit, error) {
	grand, err := ord.GrandTotal()
	if err != nil {
		return orderPaidSplit{}, fmt.Errorf("returns: order grand total: %w", err)
	}
	credit := ord.StoreCreditApplied.Amount()
	if credit < 0 || credit > grand.Amount() {
		return orderPaidSplit{}, fmt.Errorf("returns: order store credit %d outside 0..%d", credit, grand.Amount())
	}
	return orderPaidSplit{grand: grand, credit: credit}, nil
}

// card is what the order charged to the payment: grand total − store credit.
func (o orderPaidSplit) card() int64 {
	return o.grand.Amount() - o.credit
}

// splitRefund divides the refund between card and store credit like the
// payment (PR-1929, D10), counting what the order's other refunded returns
// sent to each side (a return refunded before PR-1929 counts as all card).
// It refuses a card part above what is left on the payment (PR-1921 guard;
// manual payments too): that is a real over-refund. Without a payment row
// (order paid wholly by store credit) nothing may go to the card.
func (s *Service) splitRefund(ctx context.Context, ret *domainReturns.Return, paid orderPaidSplit, p *payment.Payment, total shared.Money) (domainReturns.RefundSplit, error) {
	if total.Currency() != paid.grand.Currency() {
		return domainReturns.RefundSplit{}, apperror.Validation("refund currency does not match the order")
	}
	var cardCap int64
	if p != nil {
		if total.Currency() != p.Amount.Currency() {
			return domainReturns.RefundSplit{}, apperror.Validation("refund currency does not match the payment")
		}
		cardCap = p.Amount.Amount()
	}
	list, err := s.returns.FindByOrderID(ctx, ret.OrderID)
	if err != nil {
		return domainReturns.RefundSplit{}, fmt.Errorf("returns: list order returns: %w", err)
	}
	var prevCard, prevCredit int64
	for _, other := range list {
		if other.ID == ret.ID || other.Status() != domainReturns.StatusRefunded {
			continue
		}
		earlier, err := other.RefundedSplit()
		if err != nil {
			return domainReturns.RefundSplit{}, fmt.Errorf("returns: earlier refund amount: %w", err)
		}
		prevCard += earlier.Card
		prevCredit += earlier.StoreCredit
	}
	split, err := domainReturns.SplitRefund(total.Amount(), paid.grand.Amount(), paid.credit, prevCard, prevCredit)
	if err != nil {
		return domainReturns.RefundSplit{}, fmt.Errorf("returns: refund split: %w", err)
	}
	if split.Card > cardCap-prevCard {
		return domainReturns.RefundSplit{}, apperror.Validation("refund exceeds the amount left on the payment")
	}
	return split, nil
}

// Get loads a return by ID.
func (s *Service) Get(ctx context.Context, returnID string) (*domainReturns.Return, error) {
	return s.loadReturn(ctx, returnID)
}

// List returns paginated returns, newest first.
func (s *Service) List(ctx context.Context, offset, limit int) ([]domainReturns.Return, error) {
	if offset < 0 {
		return nil, apperror.Validation("offset must not be negative")
	}
	if limit <= 0 || limit > 100 {
		return nil, apperror.Validation("limit must be between 1 and 100")
	}
	list, err := s.returns.List(ctx, offset, limit)
	if err != nil {
		return nil, fmt.Errorf("returns: list: %w", err)
	}
	return list, nil
}

// ListByOrderID returns all returns for an order.
func (s *Service) ListByOrderID(ctx context.Context, orderID string) ([]domainReturns.Return, error) {
	if orderID == "" {
		return nil, apperror.Validation("order id must not be empty")
	}
	list, err := s.returns.FindByOrderID(ctx, orderID)
	if err != nil {
		return nil, fmt.Errorf("returns: list by order: %w", err)
	}
	return list, nil
}

// ListByOrderForCustomer returns returns for an order after verifying customer ownership.
func (s *Service) ListByOrderForCustomer(ctx context.Context, orderID, customerID string) ([]domainReturns.Return, error) {
	if err := s.assertOrderCustomer(ctx, orderID, customerID); err != nil {
		return nil, err
	}
	return s.ListByOrderID(ctx, orderID)
}

// ListByCustomerID returns all returns for a customer.
func (s *Service) ListByCustomerID(ctx context.Context, customerID string) ([]domainReturns.Return, error) {
	if customerID == "" {
		return nil, apperror.Validation("customer id must not be empty")
	}
	list, err := s.returns.FindByCustomerID(ctx, customerID)
	if err != nil {
		return nil, fmt.Errorf("returns: list by customer: %w", err)
	}
	return list, nil
}

// ReturnableLine describes how many units of an order line can still be returned.
type ReturnableLine struct {
	VariantID  string
	SKU        string
	Name       string
	Ordered    int
	Returnable int
	UnitPrice  shared.Money
}

// ReturnableLines computes remaining returnable quantities for a paid order.
func (s *Service) ReturnableLines(ctx context.Context, orderID, customerID string) ([]ReturnableLine, error) {
	if err := s.assertOrderCustomer(ctx, orderID, customerID); err != nil {
		return nil, err
	}
	ord, err := s.orders.FindByID(ctx, orderID)
	if err != nil {
		return nil, fmt.Errorf("returns: find order: %w", err)
	}
	if ord == nil {
		return nil, apperror.NotFound("order not found")
	}
	if ord.Status() != order.OrderStatusPaid {
		return nil, apperror.Validation("returns are only allowed for paid orders")
	}

	existing, err := s.returns.FindByOrderID(ctx, orderID)
	if err != nil {
		return nil, fmt.Errorf("returns: list existing: %w", err)
	}
	already := make(map[string]int)
	for _, ret := range existing {
		if ret.Status().IsTerminal() && ret.Status() != domainReturns.StatusRefunded {
			continue
		}
		for _, item := range ret.Items() {
			already[item.VariantID] += item.Quantity
		}
	}

	// Candidate lines still returnable on this order. Same-RMA skip must
	// use only lines that remain mutually returnable: a blocked child is
	// dropped from the skip set so its parent cannot stay listed alone.
	type candidateLine struct {
		item       order.Item
		returnable int
		unit       string
	}
	candidates := make([]candidateLine, 0, len(ord.Items()))
	for _, item := range ord.Items() {
		returnable := item.Quantity - already[item.VariantID]
		if returnable <= 0 {
			continue
		}
		candidates = append(candidates, candidateLine{
			item:       item,
			returnable: returnable,
			unit:       domainAssignment.UnitID(orderID, item.VariantID),
		})
	}

	if s.assignments != nil && len(candidates) > 0 {
		remaining := make([]candidateLine, len(candidates))
		copy(remaining, candidates)
		for {
			skip := make([]string, 0, len(remaining))
			for _, c := range remaining {
				skip = append(skip, c.unit)
			}
			next := make([]candidateLine, 0, len(remaining))
			dropped := false
			for _, c := range remaining {
				if err := s.assignments.AssertParentReturnable(ctx, c.unit, skip...); err != nil {
					if apperror.Is(err, apperror.CodeValidation) {
						dropped = true
						continue
					}
					return nil, err
				}
				next = append(next, c)
			}
			remaining = next
			if !dropped {
				break
			}
		}
		candidates = remaining
	}

	out := make([]ReturnableLine, 0, len(candidates))
	for _, c := range candidates {
		out = append(out, ReturnableLine{
			VariantID:  c.item.VariantID,
			SKU:        c.item.SKU,
			Name:       c.item.Name,
			Ordered:    c.item.Quantity,
			Returnable: c.returnable,
			UnitPrice:  c.item.UnitPrice,
		})
	}
	return out, nil
}

func (s *Service) assertOrderCustomer(ctx context.Context, orderID, customerID string) error {
	ord, err := s.orders.FindByID(ctx, orderID)
	if err != nil {
		return fmt.Errorf("returns: find order: %w", err)
	}
	if ord == nil {
		return apperror.NotFound("order not found")
	}
	if !ownsOrder(ord, customerID) {
		return apperror.Forbidden("order not found")
	}
	return nil
}

// ownsOrder reports whether customerID is the order's customer. A guest order
// (no customer) or an empty caller id never matches (PR-1933, F17): the guest
// claims the order into an account first.
func ownsOrder(ord *order.Order, customerID string) bool {
	return customerID != "" && ord.CustomerID == customerID
}

// assertParentsReturnable blocks returning a unit that still has live
// assigned children not also listed on this return. Children that are
// themselves lines on the current request are skipped so same-order
// "return card and its tickets" succeeds. Ticket-only returns are
// unaffected. Nil assignment flow skips the gate.
func (s *Service) assertParentsReturnable(ctx context.Context, orderID string, items []domainReturns.Item) error {
	if s.assignments == nil {
		return nil
	}
	returning := make([]string, 0, len(items))
	for _, item := range items {
		returning = append(returning, domainAssignment.UnitID(orderID, item.VariantID))
	}
	for _, item := range items {
		unit := domainAssignment.UnitID(orderID, item.VariantID)
		if err := s.assignments.AssertParentReturnable(ctx, unit, returning...); err != nil {
			return err
		}
	}
	return nil
}

// persistNewReturnLocked saves a new RMA. With a transaction it first locks
// the order row (serialising return requests of the order), re-checks the
// quantities and refund shares against the returns that still hold units,
// then takes the per-unit advisory locks assignment / voucher issue / redeem
// take and re-checks the parent gate and partial-downloadable/voucher rules
// so a concurrent IssueForOrder cannot land codes under a partial return.
// build turns the re-checked lines and the shipping refund into the return.
// Without a transaction (in-memory wiring) the quantity check runs once,
// unlocked.
func (s *Service) persistNewReturnLocked(
	ctx context.Context,
	orderID string,
	basis refundBasis,
	items []domainReturns.Item,
	build func([]domainReturns.Item, returnShipping) (domainReturns.Return, error),
) (domainReturns.Return, error) {
	orderItems := basis.items
	txReturns, ok := s.returns.(txReturnRepo)
	if s.txStarter == nil || !ok {
		unlocked := make([]domainReturns.Item, len(items))
		copy(unlocked, items)
		shipping, err := s.validateReturnQuantities(ctx, s.returns, orderID, basis, unlocked)
		if err != nil {
			return domainReturns.Return{}, err
		}
		ret, err := build(unlocked, shipping)
		if err != nil {
			return domainReturns.Return{}, err
		}
		if err := s.assertNoPartialDownloadableReturn(ctx, orderID, orderItems, ret.Items()); err != nil {
			return domainReturns.Return{}, err
		}
		return ret, persistReturnSave(s.returns.Save(ctx, &ret))
	}
	tx, err := s.txStarter.BeginTx(ctx, nil)
	if err != nil {
		return domainReturns.Return{}, fmt.Errorf("returns: begin tx: %w", err)
	}
	defer tx.Rollback()
	bound := txReturns.WithTx(tx)
	locker, ok := bound.(orderReturnLocker)
	if !ok {
		return domainReturns.Return{}, apperror.Internal("returns: return repository cannot lock the order")
	}
	found, err := locker.LockOrderForReturns(ctx, orderID)
	if err != nil {
		return domainReturns.Return{}, err
	}
	if !found {
		return domainReturns.Return{}, apperror.NotFound("order not found")
	}
	locked := make([]domainReturns.Item, len(items))
	copy(locked, items)
	shipping, err := s.validateReturnQuantities(ctx, bound, orderID, basis, locked)
	if err != nil {
		return domainReturns.Return{}, err
	}
	ret, err := build(locked, shipping)
	if err != nil {
		return domainReturns.Return{}, err
	}
	if s.assignments != nil || s.vouchers != nil || s.grants != nil {
		if err := assignmentapp.LockAssignmentUnits(ctx, tx, returnUnitIDs(&ret)...); err != nil {
			return domainReturns.Return{}, err
		}
		if err := s.assertParentsReturnable(ctx, orderID, ret.Items()); err != nil {
			return domainReturns.Return{}, err
		}
	}
	if err := s.assertNoPartialDownloadableReturn(ctx, orderID, orderItems, ret.Items()); err != nil {
		return domainReturns.Return{}, err
	}
	if err := persistReturnSave(bound.Save(ctx, &ret)); err != nil {
		return domainReturns.Return{}, err
	}
	if err := tx.Commit(); err != nil {
		return domainReturns.Return{}, fmt.Errorf("returns: save commit: %w", err)
	}
	return ret, nil
}

func persistReturnSave(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("returns: save: %w", err)
}

func returnUnitIDs(ret *domainReturns.Return) []string {
	if ret == nil {
		return nil
	}
	out := make([]string, 0, len(ret.Items()))
	for _, item := range ret.Items() {
		out = append(out, domainAssignment.UnitID(ret.OrderID, item.VariantID))
	}
	return out
}

// persistReturnWithAssignmentRevoke commits assignment + download-grant
// revoke + voucher void + return Update in one transaction when any hook
// is wired. Domain transition must already have succeeded in memory.
// Without hooks, updates the return directly.
func (s *Service) persistReturnWithAssignmentRevoke(ctx context.Context, ret *domainReturns.Return, revokeReason, op string) error {
	if s.assignments == nil && s.grants == nil && s.vouchers == nil {
		return persistReturnUpdate(s.returns.Update(ctx, ret), op)
	}
	if s.txStarter == nil {
		return apperror.Internal("returns: transaction starter is required")
	}
	if s.assignments != nil && !s.assignments.BindsTx() {
		return apperror.Internal("returns: assignment repository does not support transactions")
	}
	if s.grants != nil && !s.grants.BindsTx() {
		return apperror.Internal("returns: download grant repository does not support transactions")
	}
	if s.vouchers != nil && !s.vouchers.BindsTx() {
		return apperror.Internal("returns: voucher repository does not support transactions")
	}
	txReturns, ok := s.returns.(txReturnRepo)
	if !ok {
		return apperror.Internal("returns: return repository does not support transactions")
	}
	tx, err := s.txStarter.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("returns: begin tx: %w", err)
	}
	defer tx.Rollback()

	// Serialize against AssignOwned / AdminAssign / RecordPurchase / voucher
	// IssueForOrder on the same unit ids (advisory locks + open-return recheck).
	if s.assignments != nil || s.vouchers != nil {
		if err := assignmentapp.LockAssignmentUnits(ctx, tx, returnUnitIDs(ret)...); err != nil {
			return err
		}
	}
	if s.assignments != nil {
		if err := s.assertParentsReturnable(ctx, ret.OrderID, ret.Items()); err != nil {
			return err
		}
	}

	var revoked []*domainAssignment.ProductAssignment
	if s.assignments != nil {
		bound := s.assignments.WithTx(tx)
		revoked, err = revokeAssignmentsForReturn(ctx, bound, ret, revokeReason)
		if err != nil {
			return err
		}
	}
	var revokedGrants []*domainDownload.DownloadGrant
	if s.grants != nil {
		boundGrants := s.grants.WithTx(tx)
		revokedGrants, err = revokeGrantsForReturn(ctx, boundGrants, ret, revokeReason)
		if err != nil {
			return err
		}
	}
	var voidedVouchers []domainVoucher.Voucher
	if s.vouchers != nil {
		boundVouchers := s.vouchers.WithTx(tx)
		if err := assertNoRedeemedVouchersOnReturn(ctx, boundVouchers, ret); err != nil {
			return err
		}
		voidedVouchers, err = voidVouchersForReturn(ctx, boundVouchers, ret)
		if err != nil {
			return err
		}
	}
	boundReturns := txReturns.WithTx(tx)
	if err := persistReturnUpdate(boundReturns.Update(ctx, ret), op); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("returns: %s commit: %w", op, err)
	}
	for _, a := range revoked {
		s.publishAssignmentRevoked(ctx, a, revokeReason)
	}
	for _, g := range revokedGrants {
		s.publishGrantRevoked(ctx, g, revokeReason)
	}
	for i := range voidedVouchers {
		s.publishVoucherVoided(ctx, &voidedVouchers[i], revokeReason)
	}
	return nil
}

// assertNoPartialDownloadableReturn rejects partial qty on lines that already
// have DownloadGrant rows. Until download_limit scaling exists, a return of a
// downloadable line must cover the full ordered quantity (approve/refund then
// fully revokes). Lines without grants are unaffected (virtual / non-digital).
// Voucher lines are always full-quantity: checkout snapshot, any live code, or
// live voucher_settings that would still issue (legacy rows without snapshot).
// Call under the unit advisory lock so IssueForOrder cannot insert in the gap.
func (s *Service) assertNoPartialDownloadableReturn(
	ctx context.Context,
	orderID string,
	orderItems map[string]order.Item,
	items []domainReturns.Item,
) error {
	if s == nil {
		return nil
	}
	var voucherByItem map[string][]domainVoucher.Voucher
	if s.vouchers != nil {
		needVoucherScan := false
		for _, item := range items {
			oi := orderItems[item.VariantID]
			if item.Quantity < oi.Quantity && oi.VoucherCodesPerUnit == nil {
				needVoucherScan = true
				break
			}
		}
		if needVoucherScan {
			all, err := s.vouchers.ListByOrder(ctx, orderID)
			if err != nil {
				return err
			}
			voucherByItem = make(map[string][]domainVoucher.Voucher)
			for i := range all {
				voucherByItem[all[i].OrderItemID] = append(voucherByItem[all[i].OrderItemID], all[i])
			}
		}
	}
	for _, item := range items {
		oi := orderItems[item.VariantID]
		ordered := oi.Quantity
		if item.Quantity >= ordered {
			continue
		}
		orderItemID := domainDownload.OrderItemID(orderID, item.VariantID)
		if s.grants != nil {
			rows, err := s.grants.ListByOrderItem(ctx, orderItemID)
			if err != nil {
				return err
			}
			if len(rows) > 0 {
				return apperror.Validation("partial return is not supported for downloadable items")
			}
		}
		if oi.VoucherCodesPerUnit != nil {
			return apperror.Validation("partial return is not supported for voucher items")
		}
		for _, v := range voucherByItem[orderItemID] {
			if v.VoidedAt == nil {
				return apperror.Validation("partial return is not supported for voucher items")
			}
		}
		if ok, err := s.liveVoucherSettingsWouldIssue(ctx, item.VariantID); err != nil {
			return err
		} else if ok {
			return apperror.Validation("partial return is not supported for voucher items")
		}
	}
	return nil
}

func (s *Service) liveVoucherSettingsWouldIssue(ctx context.Context, variantID string) (bool, error) {
	if s == nil || s.voucherSettings == nil || s.variants == nil || s.products == nil {
		return false, nil
	}
	variant, err := s.variants.FindByID(ctx, variantID)
	if err != nil {
		return false, err
	}
	if variant == nil {
		return false, nil
	}
	product, err := s.products.FindByID(ctx, variant.ProductID)
	if err != nil {
		return false, err
	}
	// Match issuer entitlementForLine: settings alone do not issue after a
	// product leaves TypeVirtual (orphan voucher_settings row can remain).
	if product == nil || product.Type != catalog.TypeVirtual {
		return false, nil
	}
	settings, err := s.voucherSettings.FindByProductID(ctx, variant.ProductID)
	if err != nil {
		return false, err
	}
	if settings == nil || !settings.Enabled {
		return false, nil
	}
	if err := settings.Validate(); err != nil {
		return false, nil
	}
	return true, nil
}

// assertNoRedeemedVouchersOnReturn refuses approve/refund when a live code on
// the returned line already has redemptions (admission spent).
func assertNoRedeemedVouchersOnReturn(ctx context.Context, hooks voucherHooks, ret *domainReturns.Return) error {
	if hooks == nil || ret == nil {
		return nil
	}
	all, err := hooks.ListByOrder(ctx, ret.OrderID)
	if err != nil {
		return err
	}
	wanted := make(map[string]struct{}, len(ret.Items()))
	for _, item := range ret.Items() {
		wanted[domainVoucher.OrderItemKey(ret.OrderID, item.VariantID)] = struct{}{}
	}
	for i := range all {
		v := &all[i]
		if _, ok := wanted[v.OrderItemID]; !ok {
			continue
		}
		if v.VoidedAt != nil {
			continue
		}
		if v.RedeemedCount > 0 {
			return apperror.Validation("cannot approve or refund: a voucher on this line has already been redeemed")
		}
	}
	return nil
}

// voidVouchersForReturn voids issued vouchers for each return line.
func voidVouchersForReturn(ctx context.Context, hooks voucherHooks, ret *domainReturns.Return) ([]domainVoucher.Voucher, error) {
	if hooks == nil || ret == nil {
		return nil, nil
	}
	out := make([]domainVoucher.Voucher, 0)
	for _, item := range ret.Items() {
		orderItemID := domainVoucher.OrderItemKey(ret.OrderID, item.VariantID)
		voided, err := hooks.VoidForOrderItem(ctx, orderItemID)
		if err != nil {
			return nil, err
		}
		out = append(out, voided...)
	}
	return out, nil
}

func (s *Service) publishVoucherVoided(ctx context.Context, v *domainVoucher.Voucher, reason string) {
	if s == nil || v == nil || s.bus == nil {
		return
	}
	data := domainVoucher.VoidedData{
		VoucherID:   v.ID,
		OrderID:     v.OrderID,
		OrderItemID: v.OrderItemID,
		Reason:      reason,
	}
	if err := s.bus.Publish(ctx, event.New(domainVoucher.EventVoucherVoided, "returns.service", data)); err != nil {
		s.log.Warn("returns: publish voucher voided failed", map[string]interface{}{
			"event":      domainVoucher.EventVoucherVoided,
			"voucher_id": v.ID,
			"error":      err.Error(),
		})
	}
}

// revokeGrantsForReturn revokes DownloadGrant rows for each return line.
func revokeGrantsForReturn(ctx context.Context, hooks grantHooks, ret *domainReturns.Return, reason string) ([]*domainDownload.DownloadGrant, error) {
	if hooks == nil || ret == nil {
		return nil, nil
	}
	out := make([]*domainDownload.DownloadGrant, 0)
	for _, item := range ret.Items() {
		orderItemID := domainDownload.OrderItemID(ret.OrderID, item.VariantID)
		revoked, err := hooks.RevokeForOrderItem(ctx, orderItemID, reason)
		if err != nil {
			return nil, err
		}
		out = append(out, revoked...)
	}
	return out, nil
}

func (s *Service) publishGrantRevoked(ctx context.Context, g *domainDownload.DownloadGrant, reason string) {
	if s == nil || g == nil || s.bus == nil {
		return
	}
	data := domainDownload.GrantRevokedData{
		GrantID:     g.ID,
		OrderItemID: g.OrderItemID,
		CustomerID:  g.CustomerID,
		AssetID:     g.AssetID,
		Reason:      reason,
	}
	if err := s.bus.Publish(ctx, event.New(domainDownload.EventDownloadGrantRevoked, "returns.service", data)); err != nil {
		s.log.Warn("returns: publish download grant revoked failed", map[string]interface{}{
			"event":    domainDownload.EventDownloadGrantRevoked,
			"grant_id": g.ID,
			"error":    err.Error(),
		})
	}
}

// revokeAssignmentsForReturn revokes the current ProductAssignment for
// each return line's child unit (assigned or never-assigned unassigned).
// Missing rows are skipped. Returns the rows that were revoked for event
// publishing after commit.
func revokeAssignmentsForReturn(ctx context.Context, hooks assignmentHooks, ret *domainReturns.Return, reason string) ([]*domainAssignment.ProductAssignment, error) {
	if hooks == nil || ret == nil {
		return nil, nil
	}
	out := make([]*domainAssignment.ProductAssignment, 0, len(ret.Items()))
	for _, item := range ret.Items() {
		unit := domainAssignment.UnitID(ret.OrderID, item.VariantID)
		revoked, err := hooks.RevokeForUnit(ctx, unit, reason)
		if err != nil {
			return nil, err
		}
		if revoked != nil {
			out = append(out, revoked)
		}
	}
	return out, nil
}

func (s *Service) publishAssignmentRevoked(ctx context.Context, a *domainAssignment.ProductAssignment, reason string) {
	if s == nil || a == nil {
		return
	}
	data := domainAssignment.AssignmentRevokedData{
		AssignmentID:      a.ID,
		ChildOrderItemID:  a.ChildOrderItemID,
		ParentOrderItemID: a.ParentOrderItemID,
		Reason:            reason,
	}
	if err := s.bus.Publish(ctx, event.New(domainAssignment.EventAssignmentRevoked, "returns.service", data)); err != nil {
		s.log.Warn("returns: publish assignment revoked failed", map[string]interface{}{
			"event":         domainAssignment.EventAssignmentRevoked,
			"assignment_id": a.ID,
			"reason":        reason,
			"error":         err.Error(),
		})
	}
}

// persistReturnUpdate maps a lost status check to a conflict. Other update
// failures stay wrapped with op so the caller can see which transition failed.
func persistReturnUpdate(err error, op string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, domainReturns.ErrStatusConflict) {
		return apperror.Conflict("return status changed")
	}
	return fmt.Errorf("returns: %s update: %w", op, err)
}

func (s *Service) loadReturn(ctx context.Context, returnID string) (*domainReturns.Return, error) {
	if returnID == "" {
		return nil, apperror.Validation("return id must not be empty")
	}
	ret, err := s.returns.FindByID(ctx, returnID)
	if err != nil {
		return nil, fmt.Errorf("returns: find: %w", err)
	}
	if ret == nil {
		return nil, apperror.NotFound("return not found")
	}
	return ret, nil
}

func indexOrderItems(items []order.Item) map[string]order.Item {
	out := make(map[string]order.Item, len(items))
	for _, item := range items {
		out[item.VariantID] = item
	}
	return out
}

func (s *Service) buildReturnItems(orderItems map[string]order.Item, lines []RequestLine) ([]domainReturns.Item, error) {
	out := make([]domainReturns.Item, 0, len(lines))
	seen := make(map[string]struct{}, len(lines))
	for _, line := range lines {
		if line.VariantID == "" {
			return nil, apperror.Validation("variant id must not be empty")
		}
		if line.Quantity <= 0 {
			return nil, apperror.Validation("quantity must be positive")
		}
		if _, dup := seen[line.VariantID]; dup {
			return nil, apperror.Validation("duplicate variant in return request")
		}
		seen[line.VariantID] = struct{}{}

		orderItem, ok := orderItems[line.VariantID]
		if !ok {
			return nil, apperror.Validation("variant not found on order")
		}
		if line.Quantity > orderItem.Quantity {
			return nil, apperror.Validation("return quantity exceeds ordered quantity")
		}
		item, err := domainReturns.NewItem(orderItem.VariantID, orderItem.SKU, orderItem.Name, line.Quantity, orderItem.UnitPrice)
		if err != nil {
			return nil, apperror.Validation(err.Error())
		}
		out = append(out, item)
	}
	return out, nil
}

// refundBasis is what the returns of one order can refund (D6, D9): each
// line's net and VAT, and the order shipping with its VAT.
type refundBasis struct {
	items       map[string]order.Item
	lineTax     map[string]int64
	shipping    shared.Money
	shippingTax shared.Money
}

func newRefundBasis(ord *order.Order) (refundBasis, error) {
	lineTax, err := orderLineTaxes(ord)
	if err != nil {
		return refundBasis{}, err
	}
	shipping, err := shared.NewMoney(ord.ShippingAmount.Amount(), ord.Currency)
	if err != nil {
		return refundBasis{}, fmt.Errorf("returns: order shipping: %w", err)
	}
	shippingTax, err := shared.NewMoney(ord.ShippingTaxAmount.Amount(), ord.Currency)
	if err != nil {
		return refundBasis{}, fmt.Errorf("returns: order shipping tax: %w", err)
	}
	return refundBasis{
		items:       indexOrderItems(ord.Items()),
		lineTax:     lineTax,
		shipping:    shipping,
		shippingTax: shippingTax,
	}, nil
}

// orderLineTaxes returns each order line's VAT by variant id. Orders created
// since PR-1926 store it on the line. Older orders have none: when no line
// has VAT but the order's goods VAT (tax − shipping tax) is positive, that
// VAT is spread over the lines by line net, largest remainder (the stored
// order is not changed). Goods VAT above the goods net cannot be spread that
// way and is left out (the lines then refund their net only, as before).
func orderLineTaxes(ord *order.Order) (map[string]int64, error) {
	items := ord.Items()
	out := make(map[string]int64, len(items))
	recorded := false
	for _, item := range items {
		tax := item.Tax()
		out[item.VariantID] = tax.Amount()
		if tax.IsPositive() {
			recorded = true
		}
	}
	goodsTax := ord.TaxAmount.Amount() - ord.ShippingTaxAmount.Amount()
	if recorded || goodsTax <= 0 {
		return out, nil
	}
	weights := make([]int64, len(items))
	for i, item := range items {
		net, err := item.LineTotal()
		if err != nil {
			return nil, fmt.Errorf("returns: order line net: %w", err)
		}
		weights[i] = net.Amount()
	}
	shares, err := pricing.SplitByWeight(goodsTax, weights)
	if err != nil {
		return out, nil
	}
	for i, item := range items {
		out[item.VariantID] = shares[i]
	}
	return out, nil
}

// returnShipping is the shipping and shipping VAT a return refunds.
type returnShipping struct {
	amount shared.Money
	tax    shared.Money
}

// validateReturnQuantities checks the new lines against the units earlier
// returns of the order still hold (rejected and cancelled returns free
// theirs) and sets each new line's refund: its share of the order line net
// (PR-1917, D6) and of the line VAT (PR-1926, D9), after what those earlier
// returns take. It returns the shipping the new return refunds: the order
// shipping and its VAT when this return makes every order line fully
// returned and no earlier return still holding units carries it (D9), else
// zero.
func (s *Service) validateReturnQuantities(ctx context.Context, returns domainReturns.Repository, orderID string, basis refundBasis, newItems []domainReturns.Item) (returnShipping, error) {
	noShipping := returnShipping{amount: shared.MustZero(basis.shipping.Currency()), tax: shared.MustZero(basis.shipping.Currency())}
	existing, err := returns.FindByOrderID(ctx, orderID)
	if err != nil {
		return noShipping, fmt.Errorf("returns: list existing: %w", err)
	}
	already := make(map[string]int)
	refunded := make(map[string]int64)
	refundedTax := make(map[string]int64)
	shippingTaken := false
	for _, ret := range existing {
		if ret.Status().IsTerminal() && ret.Status() != domainReturns.StatusRefunded {
			continue
		}
		if ret.ShippingRefundAmount().IsPositive() || ret.ShippingTaxRefundAmount().IsPositive() {
			shippingTaken = true
		}
		for _, item := range ret.Items() {
			already[item.VariantID] += item.Quantity
			line, err := item.LineTotal()
			if err != nil {
				return noShipping, fmt.Errorf("returns: earlier refund amount: %w", err)
			}
			refunded[item.VariantID] += line.Amount()
			refundedTax[item.VariantID] += item.RefundTax().Amount()
		}
	}
	returning := make(map[string]int, len(newItems))
	for i := range newItems {
		item := &newItems[i]
		orderItem := basis.items[item.VariantID]
		prev := lineRefundTaken{qty: already[item.VariantID], net: refunded[item.VariantID], tax: refundedTax[item.VariantID]}
		if prev.qty+item.Quantity > orderItem.Quantity {
			return noShipping, apperror.Validation("return quantity exceeds remaining returnable quantity")
		}
		if err := setReturnRefund(item, orderItem, basis.lineTax[item.VariantID], prev); err != nil {
			return noShipping, err
		}
		returning[item.VariantID] += item.Quantity
	}
	if shippingTaken {
		return noShipping, nil
	}
	for variantID, orderItem := range basis.items {
		if already[variantID]+returning[variantID] < orderItem.Quantity {
			return noShipping, nil
		}
	}
	return returnShipping{amount: basis.shipping, tax: basis.shippingTax}, nil
}

// lineRefundTaken is what earlier returns of an order line still hold: units,
// net refund and VAT refund.
type lineRefundTaken struct {
	qty int
	net int64
	tax int64
}

// setReturnRefund sets the refund for a return line: its share of the order
// line net and of the line VAT (lineTax), by RefundShare.
func setReturnRefund(item *domainReturns.Item, orderItem order.Item, lineTax int64, prev lineRefundTaken) error {
	net, err := orderItem.LineTotal()
	if err != nil {
		return fmt.Errorf("returns: order line net: %w", err)
	}
	share, err := domainReturns.RefundShare(net.Amount(), orderItem.Quantity, prev.qty, item.Quantity, prev.net)
	if err != nil {
		return apperror.Validation(err.Error())
	}
	amount, err := shared.NewMoney(share, net.Currency())
	if err != nil {
		return fmt.Errorf("returns: refund amount: %w", err)
	}
	if err := item.SetRefundAmount(amount); err != nil {
		return apperror.Validation(err.Error())
	}
	taxShare, err := domainReturns.RefundShare(lineTax, orderItem.Quantity, prev.qty, item.Quantity, prev.tax)
	if err != nil {
		return apperror.Validation(err.Error())
	}
	tax, err := shared.NewMoney(taxShare, net.Currency())
	if err != nil {
		return fmt.Errorf("returns: refund tax: %w", err)
	}
	if err := item.SetRefundTax(tax); err != nil {
		return apperror.Validation(err.Error())
	}
	return nil
}

func (s *Service) publish(ctx context.Context, name string, ret domainReturns.Return) {
	data := domainReturns.ReturnEventData{
		ReturnID:   ret.ID,
		OrderID:    ret.OrderID,
		Status:     ret.Status(),
		CustomerID: ret.CustomerID,
	}
	if err := s.bus.Publish(ctx, event.New(name, "returns.service", data)); err != nil {
		s.log.Warn("returns: publish event failed", map[string]interface{}{
			"event":     name,
			"return_id": ret.ID,
			"error":     err.Error(),
		})
	}
}

// addRestockQty adds a returned quantity onto on-hand stock. Both values are
// non-negative; a sum past MaxInt is an error so Receive does not wrap.
func addRestockQty(onHand, add int) (int, error) {
	if onHand < 0 || add < 1 {
		return 0, fmt.Errorf("quantity must be positive")
	}
	if onHand > math.MaxInt-add {
		return 0, fmt.Errorf("quantity overflow")
	}
	return onHand + add, nil
}

// publishStockUpdated publishes inventory.EventStockUpdated for one
// restocked item (PR-1049: returns restocking was another stock-changing
// path PR-1036's on-save search subscriber never heard about). Unlike
// publish above, a failed variant lookup or Publish error here is logged
// but never returned — Receive has already durably recorded the restock
// and the return's own state transition by this point; a stale search
// index entry is not worth turning a successful restock into a reported
// failure over.
func (s *Service) publishStockUpdated(ctx context.Context, variantID string, onHand, delta int) {
	variant, err := s.variants.FindByID(ctx, variantID)
	if err != nil {
		s.log.Warn("returns: variant lookup failed for stock event", map[string]interface{}{
			"variant_id": variantID,
			"error":      err.Error(),
		})
		return
	}
	if variant == nil {
		return
	}
	data := inventory.StockUpdatedData{
		ProductID: variant.ProductID,
		VariantID: variant.ID,
		SKU:       variant.SKU,
		OnHand:    inventory.Qty(onHand),
		Delta:     inventory.Qty(delta),
	}
	if err := s.bus.Publish(ctx, event.New(inventory.EventStockUpdated, "returns.service", data)); err != nil {
		s.log.Warn("returns: publish stock event failed", map[string]interface{}{
			"variant_id": variantID,
			"error":      err.Error(),
		})
	}
}
