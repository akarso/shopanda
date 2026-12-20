package checkout

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	assignmentapp "github.com/akarso/shopanda/internal/application/assignment"
	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	appinventory "github.com/akarso/shopanda/internal/application/inventory"
	orderapp "github.com/akarso/shopanda/internal/application/order"
	pricingapp "github.com/akarso/shopanda/internal/application/pricing"
	"github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/translation"
	domainvoucher "github.com/akarso/shopanda/internal/domain/voucher"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// OrderLinesCouldNotBeCreatedMessage is the customer-facing text when exploded
// order lines cannot be built. Variant and component ids stay on Unwrap.
const OrderLinesCouldNotBeCreatedMessage = "order lines could not be created"

// AssignmentConflictMessage is returned when two cart lines explode to
// the same leaf variant with different assignment contexts.
const AssignmentConflictMessage = "the same product cannot be assigned to different parents in one order"

type storeCreditService interface {
	GetBalance(ctx context.Context, customerID, currency string) (shared.Money, error)
	Redeem(ctx context.Context, customerID, orderID string, amount shared.Money) error
	Restore(ctx context.Context, customerID string, amount shared.Money, note, idempotencyKey string) error
}

type extensionSnapshotter interface {
	SnapshotCartItemToOrderItem(ctx context.Context, cartID, orderID, variantID, updatedBy string) error
}

// CreateOrderStep builds and persists an order from the cart and pricing snapshot.
// orders, variants, products, components, and prices are required. A nil
// dependency panics at construction so a bundle with ExplodeOrderLines cannot
// silently stay one parent line. credits, extensions, and reservations may be
// nil. reservations releases Meta reservations when Execute fails before the
// order is saved.
type voucherSettingsFinder interface {
	FindByProductID(ctx context.Context, productID string) (*domainvoucher.Settings, error)
}

type CreateOrderStep struct {
	orders       order.OrderRepository
	variants     catalog.VariantRepository
	credits      storeCreditService
	extensions   extensionSnapshotter
	products     catalog.ProductRepository
	components   catalog.BundleComponentRepository
	prices       pricing.PriceRepository
	reservations inventory.ReservationRepository
	// orderReservations links this checkout's holds to the saved order
	// (PR-1904). Nil skips linking.
	orderReservations inventory.OrderReservationRepository
	assignments       *assignmentapp.Flow
	tx                assignmentTxBeginner
	bus               *event.Bus
	log               logger.Logger
	vouchers          voucherSettingsFinder
	// coupons counts the cart coupon's use in the order-save transaction
	// (PR-1912). Nil skips counting.
	coupons couponUsageBinder
	// backorders tells untracked products (PR-1982b): their lines are not
	// restockable and have no reservation. Nil tracks every product.
	backorders appinventory.BackorderPolicyReader
}

// WithBackorders reads the product stock rules, so lines of untracked
// products (PR-1982b) match what ReserveInventoryStep held. Pass the same
// reader as the reserve step.
func (s *CreateOrderStep) WithBackorders(r appinventory.BackorderPolicyReader) *CreateOrderStep {
	if s == nil {
		return nil
	}
	s.backorders = r
	return s
}

// untracked reports that the product's stock is not counted (PR-1982b).
func (s *CreateOrderStep) untracked(ctx context.Context, productID string) (bool, error) {
	policy, err := appinventory.ResolveBackorderPolicy(ctx, s.backorders, productID)
	if err != nil {
		return false, fmt.Errorf("create_order: %w", err)
	}
	return policy.Untracked, nil
}

type assignmentTxBeginner interface {
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

type orderTxBinder interface {
	WithTx(tx *sql.Tx) order.OrderRepository
}

// WithReservations releases checkout reservations when Execute fails before
// the order is saved. Nil skips that best-effort release.
func (s *CreateOrderStep) WithReservations(reservations inventory.ReservationRepository) *CreateOrderStep {
	if s == nil {
		return nil
	}
	s.reservations = reservations
	return s
}

// WithOrderReservations links the checkout's reservations to the order once
// it is saved and moves their expiry to inventory.OrderPaymentWindow, so the
// 15-minute sweep does not return sold stock (PR-1904). Nil skips linking.
func (s *CreateOrderStep) WithOrderReservations(reservations inventory.OrderReservationRepository) *CreateOrderStep {
	if s == nil {
		return nil
	}
	s.orderReservations = reservations
	return s
}

// WithStockEventPublishing publishes inventory.EventStockUpdated when a
// failed order releases reservations, using the same variant and parent
// rollup path as ReserveInventoryStep. It also publishes order.created
// after a successful save (same bus). Release / publish failures are logged.
func (s *CreateOrderStep) WithStockEventPublishing(bus *event.Bus, log logger.Logger) *CreateOrderStep {
	if s == nil {
		return nil
	}
	if bus == nil {
		panic("checkout: stock event bus must not be nil")
	}
	if log == nil {
		panic("checkout: logger must not be nil")
	}
	s.bus = bus
	s.log = log
	return s
}

// WithAssignmentFlow writes ProductAssignment rows on order create
// (PR-1070). Assignment lines fail closed unless the order repo, the
// assignment repo, and db share one transaction. The save-then-record
// path is not used.
func (s *CreateOrderStep) WithAssignmentFlow(flow *assignmentapp.Flow, db assignmentTxBeginner) *CreateOrderStep {
	if s == nil {
		return nil
	}
	s.assignments = flow
	s.tx = db
	return s
}

// WithVoucherSettings snapshots voucher entitlement onto order lines at
// checkout so order.paid issues from what was bought, not live settings.
func (s *CreateOrderStep) WithVoucherSettings(finder voucherSettingsFinder) *CreateOrderStep {
	if s == nil {
		return nil
	}
	s.vouchers = finder
	return s
}

func (s *CreateOrderStep) applyVoucherSnapshot(ctx context.Context, product *catalog.Product, item *order.Item) error {
	if s == nil || s.vouchers == nil || product == nil || item == nil {
		return nil
	}
	if product.Type != catalog.TypeVirtual {
		return nil
	}
	settings, err := s.vouchers.FindByProductID(ctx, product.ID)
	if err != nil {
		return fmt.Errorf("create_order: voucher settings %s: %w", product.ID, err)
	}
	if settings == nil || !settings.Enabled {
		return nil
	}
	if err := settings.Validate(); err != nil {
		return orderLinesValidation(err.Error())
	}
	cpu, maxR := settings.CodesPerUnit, settings.MaxRedemptions
	item.VoucherCodesPerUnit = &cpu
	item.VoucherMaxRedemptions = &maxR
	return nil
}

// NewCreateOrderStep creates a CreateOrderStep.
// orders, variants, products, components, and prices must be non-nil.
// Production wiring passes the product, component, and price repositories.
func NewCreateOrderStep(
	orders order.OrderRepository,
	variants catalog.VariantRepository,
	credits storeCreditService,
	extensions extensionSnapshotter,
	products catalog.ProductRepository,
	components catalog.BundleComponentRepository,
	prices pricing.PriceRepository,
) *CreateOrderStep {
	if orders == nil {
		panic("checkout: orders must not be nil")
	}
	if variants == nil {
		panic("checkout: variants must not be nil")
	}
	if products == nil {
		panic("checkout: products must not be nil")
	}
	if components == nil {
		panic("checkout: bundle components must not be nil")
	}
	if prices == nil {
		panic("checkout: prices must not be nil")
	}
	return &CreateOrderStep{
		orders:     orders,
		variants:   variants,
		credits:    credits,
		extensions: extensions,
		products:   products,
		components: components,
		prices:     prices,
	}
}

func (s *CreateOrderStep) Name() string { return "create_order" }

// Execute creates an order with items sourced from the pricing snapshot.
// Sets cctx.Order and stores order ID in Meta["created_order_id"].
// A failure before that id is stored releases Meta["reservations"] when
// reserve_inventory set Meta["reserved"] or left holds in meta. A release
// that succeeds clears Meta["reserved"]. A release that fails clears it
// too and keeps only the holds that are still active, so the context does
// not treat that reservation as valid.
func (s *CreateOrderStep) Execute(ctx context.Context, cctx *Context) (err error) {
	defer func() {
		if err != nil {
			s.releaseReservations(ctx, cctx)
		}
	}()
	if cctx == nil {
		return fmt.Errorf("create_order: checkout context must not be nil")
	}
	if id := createdOrderIDMeta(cctx); id != "" {
		if orderCreatedPublished(cctx) {
			return nil // idempotent: snapshot + publish already finished
		}
		// Half-finished create (snapshot/publish failed after Save): resume.
		return s.finishCreatedOrder(ctx, cctx, id)
	}

	if cctx.Cart == nil {
		return fmt.Errorf("create_order: cart not loaded")
	}

	raw, ok := cctx.GetMeta("pricing")
	if !ok {
		return fmt.Errorf("create_order: pricing context not found in meta")
	}
	pctx, ok := raw.(*pricing.PricingContext)
	if !ok {
		return fmt.Errorf("create_order: invalid pricing context type")
	}

	priceByVariant := make(map[string]pricing.PricingItem, len(pctx.Items))
	for _, pi := range pctx.Items {
		priceByVariant[pi.VariantID] = pi
	}
	storeID := pricingStoreID(cctx, pctx)

	groups := make([][]order.Item, 0, len(cctx.Cart.Items))
	anyExploded := false
	explodedReserved := make(map[string]int)
	kept := make([]cart.Item, 0, len(cctx.Cart.Items))
	for _, ci := range cctx.Cart.Items {
		pi, found := priceByVariant[ci.VariantID]
		if !found {
			return orderLinesValidation(fmt.Sprintf("no pricing for variant %s", ci.VariantID))
		}
		lines, exploded, err := s.linesForCartItem(ctx, cctx, ci, pi, storeID)
		if err != nil {
			return err
		}
		if exploded {
			anyExploded = true
			for _, item := range lines {
				if item.Restockable {
					explodedReserved[item.VariantID] += item.Quantity
				}
			}
		} else {
			kept = append(kept, ci)
		}
		groups = append(groups, lines)
	}
	items, err := mergeOrderItems(groups)
	if err != nil {
		return err
	}
	markBackorderedLines(cctx, items)
	if err := s.assertExplodedReservations(ctx, cctx, anyExploded, explodedReserved, kept); err != nil {
		return err
	}

	o, err := order.NewOrder(id.New(), cctx.CustomerID, cctx.Input.ContactEmail, cctx.Currency, items)
	if err != nil {
		return fmt.Errorf("create_order: %w", err)
	}

	// D7: the order carries its shipping charge and the shipping VAT; the
	// order tax total includes the shipping tax (OSS).
	shippingAmount, shippingTax, err := orderShippingCharge(cctx)
	if err != nil {
		return err
	}
	if err := o.SetShipping(shippingAmount, shippingTax); err != nil {
		return fmt.Errorf("create_order: shipping: %w", err)
	}
	// PR-1927 (F36): fee adjustments from plugin pricing steps are charged.
	// Core tax does not tax them; a plugin's tax on its fee is a tax
	// adjustment and already part of pctx.TaxTotal.
	fees, err := orderFeeCharge(cctx, pctx)
	if err != nil {
		return err
	}
	if err := o.SetFees(fees); err != nil {
		return fmt.Errorf("create_order: fees: %w", err)
	}
	taxTotal, err := pctx.TaxTotal.AddChecked(shippingTax)
	if err != nil {
		return fmt.Errorf("create_order: tax total: %w", err)
	}
	if err := o.SetTaxSnapshot(cctx.Input.Address.Country, taxTotal); err != nil {
		return fmt.Errorf("create_order: tax snapshot: %w", err)
	}
	// Persist only when WithLanguage set a value (do not invent "en" from an
	// empty context — leave NULL so email can fall back to the store language).
	if raw, ok := translation.LanguageOK(ctx); ok {
		if lang := translation.PrimaryLanguage(raw); lang != "" {
			o.Language = lang
		}
	}

	appliedCredit, err := s.applyStoreCredit(ctx, cctx, &o)
	if err != nil {
		return err
	}

	if cctx.requiresZeroPayable {
		payable, err := o.PayableAmount()
		if err == nil && !payable.IsZero() {
			err = apperror.Validation(unavailablePayment)
		}
		if err != nil {
			return s.rollbackAppliedCredit(ctx, cctx, &o, appliedCredit, err)
		}
	}

	if err := s.persistOrder(ctx, cctx, &o, appliedCredit); err != nil {
		return err
	}

	cctx.Order = &o
	// Set before snapshot/publish so a later failure still keeps reservations
	// (order already committed). finishCreatedOrder resumes when this is set
	// but order_created_published is not.
	cctx.SetMeta("created_order_id", o.ID)

	return s.finishCreatedOrder(ctx, cctx, o.ID)
}

// orderShippingCharge returns the shipping amount and its VAT from the
// quote_shipping quote. Without a quote the order charges no shipping, which
// is only allowed when validate_cart found nothing to ship.
func orderShippingCharge(cctx *Context) (shared.Money, shared.Money, error) {
	zero, err := shared.Zero(cctx.Currency)
	if err != nil {
		return shared.Money{}, shared.Money{}, fmt.Errorf("create_order: %w", err)
	}
	quote, err := shippingQuoteFromMeta(cctx)
	if err != nil {
		return shared.Money{}, shared.Money{}, fmt.Errorf("create_order: %w", err)
	}
	if quote == nil {
		if raw, ok := cctx.GetMeta(ShippingRequiredMetaKey); ok {
			if needs, isBool := raw.(bool); !isBool || needs {
				return shared.Money{}, shared.Money{}, fmt.Errorf("create_order: shipping not quoted (quote_shipping must run first)")
			}
		}
		return zero, zero, nil
	}
	if !quote.Required {
		return zero, zero, nil
	}
	return quote.Amount, quote.TaxAmount, nil
}

// orderFeeCharge returns the pricing fee total (cart-level and line-level fee
// adjustments, summed by the finalize step). A pricing context built without
// one charges no fee. A negative total is a plugin bug and fails the order.
func orderFeeCharge(cctx *Context, pctx *pricing.PricingContext) (shared.Money, error) {
	fees := pctx.FeesTotal
	if fees.Currency() == "" {
		zero, err := shared.Zero(cctx.Currency)
		if err != nil {
			return shared.Money{}, fmt.Errorf("create_order: %w", err)
		}
		return zero, nil
	}
	if fees.IsNegative() {
		return shared.Money{}, fmt.Errorf("create_order: pricing fee total %d is negative", fees.Amount())
	}
	return fees, nil
}

// orderCreatedPublishedMeta is set only when every cart→order snapshot and
// publishOrderCreated both succeeded. Execute short-circuits only then.
const orderCreatedPublishedMeta = "order_created_published"

// orderCreatedEmittedMeta means order.created was published at least once on
// this context. Resume skips a second publish (at-least-once already
// satisfied) but still finishes remaining snapshots.
const orderCreatedEmittedMeta = "order_created_emitted"

func createdOrderIDMeta(cctx *Context) string {
	if cctx == nil {
		return ""
	}
	raw, ok := cctx.GetMeta("created_order_id")
	if !ok {
		return ""
	}
	id, _ := raw.(string)
	return strings.TrimSpace(id)
}

func orderCreatedPublished(cctx *Context) bool {
	return metaBool(cctx, orderCreatedPublishedMeta)
}

func orderCreatedEmitted(cctx *Context) bool {
	return metaBool(cctx, orderCreatedEmittedMeta)
}

func metaBool(cctx *Context, key string) bool {
	if cctx == nil {
		return false
	}
	raw, ok := cctx.GetMeta(key)
	if !ok {
		return false
	}
	done, _ := raw.(bool)
	return done
}

// finishCreatedOrder links the checkout's reservations to the order, runs
// the cart→order extension snapshot, then publishes order.created. Publish
// uses a detached timeout so a canceled request context cannot skip OnAsync
// (webhooks / RegisterOnEvent).
//
// Snapshot failure still attempts publish so listeners are not left with
// order.failed and no preceding order.created. The snapshot error is
// returned afterward. Workflow.Execute retries create_order once when
// created_order_id is set and order_created_published is not; only if that
// resume still fails does compensation mark the pending order failed and
// emit order.failed (shopper retry then creates a new order).
// Same-context re-entry (order_created_published unset) resumes remaining
// snapshots without republishing when order_created_emitted is set.
//
// Publish failure always returns an error (joined with any snapshot error)
// and leaves both flags unset so the workflow resume (or a second Execute)
// retries publish.
func (s *CreateOrderStep) finishCreatedOrder(ctx context.Context, cctx *Context, orderID string) error {
	if s == nil || cctx == nil {
		return fmt.Errorf("create_order: finish: nil step or context")
	}
	o := cctx.Order
	if o == nil || strings.TrimSpace(o.ID) != orderID {
		loaded, err := s.orders.FindByID(ctx, orderID)
		if err != nil {
			return fmt.Errorf("create_order: finish reload: %w", err)
		}
		if loaded == nil {
			return fmt.Errorf("create_order: finish: order %s not found", orderID)
		}
		o = loaded
		cctx.Order = o
	}

	// Linking and the snapshot are both part of the resumable finish. A
	// failure in either still publishes order.created (see above) and is
	// returned so the workflow resume, then compensation, runs.
	snapErr := errors.Join(
		s.linkOrderReservations(ctx, cctx, orderID),
		s.snapshotCartExtensions(ctx, cctx, o),
	)

	if !orderCreatedEmitted(cctx) {
		pubCtx, pubCancel := detachedTimeout(ctx, compensateTimeout)
		defer pubCancel()
		if err := s.publishOrderCreated(pubCtx, o); err != nil {
			if s.log != nil {
				s.log.Error("create_order.publish_order_created_failed", err, map[string]interface{}{
					"order_id": o.ID,
				})
			}
			pubErr := fmt.Errorf("create_order: publish order.created: %w", err)
			if snapErr != nil {
				return errors.Join(snapErr, pubErr)
			}
			return pubErr
		}
		cctx.SetMeta(orderCreatedEmittedMeta, true)
	}

	if snapErr != nil {
		// Emitted but incomplete — leave order_created_published unset so
		// re-entry can finish remaining variant snapshots.
		return snapErr
	}
	cctx.SetMeta(orderCreatedPublishedMeta, true)
	return nil
}

// reservationsLinkedMeta is set once the checkout's holds are linked to the
// created order. A resume skips linking when it is set.
const reservationsLinkedMeta = "reservations_linked"

// ReservationNoLongerHeldMessage is returned when a hold expired or was
// released before the order could take it over. Its stock is back on sale,
// so the order must not go ahead on it.
const ReservationNoLongerHeldMessage = "reserved stock is no longer held; please check out again"

// linkOrderReservations links the holds ReserveInventoryStep recorded to the
// saved order and moves their expiry to now + inventory.OrderPaymentWindow.
// Linking is idempotent (the repository re-links holds already on this
// order), so a resume after a partial failure is safe. A hold that is no
// longer active returns a conflict: its stock was already returned, so the
// workflow resume fails the same way and compensation fails the order
// (order.failed then releases the holds that were linked).
func (s *CreateOrderStep) linkOrderReservations(ctx context.Context, cctx *Context, orderID string) error {
	if s == nil || s.orderReservations == nil || cctx == nil || metaBool(cctx, reservationsLinkedMeta) {
		return nil
	}
	ids := heldReservationIDs(cctx)
	if len(ids) == 0 {
		cctx.SetMeta(reservationsLinkedMeta, true)
		return nil
	}
	lctx, cancel := detachedTimeout(ctx, compensateTimeout)
	defer cancel()
	expiresAt := time.Now().UTC().Add(inventory.OrderPaymentWindow)
	linked, err := s.orderReservations.LinkToOrder(lctx, orderID, ids, expiresAt)
	if err != nil {
		return fmt.Errorf("create_order: link reservations to order %s: %w", orderID, err)
	}
	if linked != len(ids) {
		return apperror.Wrap(apperror.CodeConflict, ReservationNoLongerHeldMessage, fmt.Errorf(
			"create_order: %d of %d reservations for order %s are no longer active",
			len(ids)-linked, len(ids), orderID,
		))
	}
	cctx.SetMeta(reservationsLinkedMeta, true)
	return nil
}

// heldReservationIDs returns the distinct reservation ids ReserveInventoryStep
// recorded: the hold list, or the bare id list when holds are absent.
func heldReservationIDs(cctx *Context) []string {
	var ids []string
	if holds := reservationHoldsFromMeta(cctx); len(holds) > 0 {
		ids = make([]string, 0, len(holds))
		for _, hold := range holds {
			ids = append(ids, hold.ID)
		}
	} else if raw, ok := cctx.GetMeta("reservations"); ok {
		ids, _ = raw.([]string)
	}
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, rid := range ids {
		rid = strings.TrimSpace(rid)
		if rid == "" {
			continue
		}
		if _, dup := seen[rid]; dup {
			continue
		}
		seen[rid] = struct{}{}
		out = append(out, rid)
	}
	return out
}

func (s *CreateOrderStep) snapshotCartExtensions(ctx context.Context, cctx *Context, o *order.Order) error {
	if s == nil || s.extensions == nil || cctx == nil || o == nil {
		return nil
	}
	if cctx.Cart == nil {
		// Fail closed on resume: treating a missing cart as "nothing to
		// snapshot" would set order_created_published with no copies.
		return fmt.Errorf("create_order: finish: cart missing; cannot complete extension snapshot")
	}
	updatedBy := strings.TrimSpace(cctx.CustomerID)
	if updatedBy == "" {
		updatedBy = "system"
	}
	snapCtx, snapCancel := detachedTimeout(ctx, compensateTimeout)
	defer snapCancel()
	orderVariants := make(map[string]struct{}, len(o.Items()))
	for _, item := range o.Items() {
		orderVariants[item.VariantID] = struct{}{}
	}
	var snapErr error
	for _, ci := range cctx.Cart.Items {
		if _, onOrder := orderVariants[ci.VariantID]; !onOrder {
			continue
		}
		if err := s.extensions.SnapshotCartItemToOrderItem(snapCtx, cctx.Cart.ID, o.ID, ci.VariantID, updatedBy); err != nil {
			snapErr = errors.Join(snapErr, fmt.Errorf("create_order: snapshot extensions for variant %s: %w", ci.VariantID, err))
			// Keep going so later variants still snapshot in this pass.
		}
	}
	return snapErr
}

func (s *CreateOrderStep) publishOrderCreated(ctx context.Context, o *order.Order) error {
	if s == nil || s.bus == nil || o == nil {
		return nil
	}
	return orderapp.PublishCreated(ctx, s.bus, "checkout.create_order", o)
}

func (s *CreateOrderStep) persistOrder(ctx context.Context, cctx *Context, o *order.Order, appliedCredit *shared.Money) error {
	lines, err := s.assignmentLines(ctx, cctx, o)
	if err != nil {
		return s.rollbackAppliedCredit(ctx, cctx, o, appliedCredit, err)
	}
	lines, err = collapsePurchaseLines(lines)
	if err != nil {
		return s.rollbackAppliedCredit(ctx, cctx, o, appliedCredit, err)
	}
	couponCode := s.couponToConsume(cctx)
	if len(lines) == 0 && couponCode == "" {
		if err := s.orders.Save(ctx, o); err != nil {
			return s.rollbackAppliedCredit(ctx, cctx, o, appliedCredit, fmt.Errorf("create_order: save: %w", err))
		}
		return nil
	}
	binder, canBindOrder := s.orders.(orderTxBinder)
	if len(lines) > 0 && (s.assignments == nil || s.tx == nil || !canBindOrder || !s.assignments.BindsTx()) {
		return s.rollbackAppliedCredit(ctx, cctx, o, appliedCredit, fmt.Errorf("create_order: assignment writes require a shared transaction"))
	}
	if s.tx == nil || !canBindOrder {
		return s.rollbackAppliedCredit(ctx, cctx, o, appliedCredit, fmt.Errorf("create_order: coupon usage requires a shared transaction"))
	}
	tx, err := s.tx.BeginTx(ctx, nil)
	if err != nil {
		return s.rollbackAppliedCredit(ctx, cctx, o, appliedCredit, fmt.Errorf("create_order: begin order tx: %w", err))
	}
	defer tx.Rollback()
	// PR-1912: count the coupon use first, in the same transaction, so a
	// used-up coupon saves no order and a failed save gives the use back.
	if couponCode != "" {
		if err := s.consumeCoupon(ctx, tx, o, couponCode); err != nil {
			return s.rollbackAppliedCredit(ctx, cctx, o, appliedCredit, err)
		}
	}
	if err := binder.WithTx(tx).Save(ctx, o); err != nil {
		return s.rollbackAppliedCredit(ctx, cctx, o, appliedCredit, fmt.Errorf("create_order: save: %w", err))
	}
	if len(lines) > 0 {
		if err := s.assignments.WithTx(tx).RecordPurchase(ctx, cctx.CustomerID, o.ID, lines); err != nil {
			return s.rollbackAppliedCredit(ctx, cctx, o, appliedCredit, fmt.Errorf("create_order: assignment: %w", err))
		}
	}
	if err := tx.Commit(); err != nil {
		return s.rollbackAppliedCredit(ctx, cctx, o, appliedCredit, fmt.Errorf("create_order: commit: %w", err))
	}
	return nil
}

func (s *CreateOrderStep) rollbackAppliedCredit(ctx context.Context, cctx *Context, o *order.Order, appliedCredit *shared.Money, cause error) error {
	if appliedCredit == nil || s.credits == nil || o == nil {
		return cause
	}
	rbctx, rbcancel := detachedTimeout(ctx, compensateTimeout)
	// No idempotency key here — see the package-level comment
	// above applyStoreCredit for why neither o.ID (changes every
	// attempt, so it can never collide) nor cctx.CartID (stable,
	// but unsafe: see that comment) is a correct choice without a
	// bigger fix this rollback call alone can't provide.
	rollbackErr := s.credits.Restore(rbctx, cctx.CustomerID, *appliedCredit, fmt.Sprintf("create_order rollback: order save failed (%s)", o.ID), "")
	rbcancel()
	if rollbackErr != nil {
		return fmt.Errorf("%w (store credit rollback failed: %v)", cause, rollbackErr)
	}
	return cause
}

func (s *CreateOrderStep) assignmentLines(ctx context.Context, cctx *Context, o *order.Order) ([]assignmentapp.PurchaseLine, error) {
	if cctx == nil || cctx.Cart == nil || o == nil {
		return nil, nil
	}
	onOrder := make(map[string]struct{}, len(o.Items()))
	for _, item := range o.Items() {
		onOrder[item.VariantID] = struct{}{}
	}
	lines := make([]assignmentapp.PurchaseLine, 0)
	for _, ci := range cctx.Cart.Items {
		v := cartVariantFromMeta(cctx, ci.VariantID)
		if v == nil {
			var err error
			v, err = s.variants.FindByID(ctx, ci.VariantID)
			if err != nil {
				return nil, fmt.Errorf("create_order: lookup variant %s: %w", ci.VariantID, err)
			}
		}
		if v == nil {
			continue
		}
		product := cartProductFromMeta(cctx, v.ProductID)
		if product == nil {
			var err error
			product, err = s.products.FindByID(ctx, v.ProductID)
			if err != nil {
				return nil, fmt.Errorf("create_order: lookup product %s: %w", v.ProductID, err)
			}
		}
		if product == nil {
			continue
		}
		ac := catalog.ResolvePurchaseAssignment(ctx, lineAssignment(ci))
		if len(ac.Leaves) > 0 && (product.Type != catalog.TypeBundle || !product.ExplodeOrderLines) {
			return nil, catalogapp.RejectLeafAssignmentSet(product, nil, ac)
		}
		// ValidateCartStep is the normal gate. A line stamped when the kit
		// had one leaf, or a caller that skips validate, still reaches here.
		// Refuse one parent unit before explode expands it onto every leaf.
		if product.Type == catalog.TypeBundle {
			leafIDs, err := catalogapp.RequiredFlaggedLeafIDs(ctx, s.products, s.components, product)
			if err != nil {
				return nil, err
			}
			if err := catalogapp.RejectLeafAssignmentSet(product, leafIDs, ac); err != nil {
				return nil, err
			}
			if err := catalogapp.RejectMultiLeafParentUnit(leafIDs, ac); err != nil {
				return nil, err
			}
		}
		if product.Type == catalog.TypeBundle && product.ExplodeOrderLines {
			leaves, err := catalogapp.RequiredLeafVariants(linePurchaseContext(ctx, ci), s.products, s.variants, s.components, product.ID)
			if err != nil {
				return nil, err
			}
			for _, leaf := range leaves {
				if leaf.Product == nil || !leaf.Product.RequiresLinkedParent {
					continue
				}
				if _, ok := onOrder[leaf.Variant.ID]; !ok {
					continue
				}
				leafAC := ac
				if len(ac.Leaves) > 0 {
					var ok bool
					leafAC, ok = ac.Leaves[leaf.Product.ID]
					if !ok {
						return nil, apperror.Validation(catalog.RequiresLinkedParentNotPurchasableMessage)
					}
					leafAC.Leaves = nil
				}
				lines = append(lines, assignmentapp.PurchaseLine{
					ChildVariantID: leaf.Variant.ID,
					ChildProductID: leaf.Product.ID,
					Assignment:     leafAC,
				})
			}
			continue
		}
		if _, ok := onOrder[ci.VariantID]; !ok {
			continue
		}
		if product.RequiresLinkedParent {
			lines = append(lines, assignmentapp.PurchaseLine{
				ChildVariantID: ci.VariantID,
				ChildProductID: product.ID,
				Assignment:     ac,
			})
			continue
		}
		if product.Type != catalog.TypeBundle {
			continue
		}
		eligible, err := catalogapp.LinkedParentChildProductIDs(ctx, s.products, s.components, product)
		if err != nil {
			return nil, err
		}
		if len(eligible) == 0 {
			continue
		}
		lines = append(lines, assignmentapp.PurchaseLine{
			ChildVariantID:     ci.VariantID,
			ChildProductID:     product.ID,
			EligibleProductIDs: eligible,
			Assignment:         ac,
		})
	}
	return lines, nil
}

func collapsePurchaseLines(lines []assignmentapp.PurchaseLine) ([]assignmentapp.PurchaseLine, error) {
	if len(lines) < 2 {
		return lines, nil
	}
	seen := make(map[string]assignmentapp.PurchaseLine, len(lines))
	out := make([]assignmentapp.PurchaseLine, 0, len(lines))
	for _, line := range lines {
		key := strings.TrimSpace(line.ChildVariantID)
		if key == "" {
			return nil, apperror.Validation("child variant id must not be empty")
		}
		line.Assignment.ParentProductID = strings.TrimSpace(line.Assignment.ParentProductID)
		line.Assignment.ParentUnitID = strings.TrimSpace(line.Assignment.ParentUnitID)
		if existing, ok := seen[key]; ok {
			if !samePurchaseAssignment(existing.Assignment, line.Assignment) {
				return nil, apperror.Validation(AssignmentConflictMessage)
			}
			continue
		}
		seen[key] = line
		out = append(out, line)
	}
	return out, nil
}

func samePurchaseAssignment(a, b catalog.AssignmentContext) bool {
	return strings.TrimSpace(a.ParentProductID) == strings.TrimSpace(b.ParentProductID) &&
		strings.TrimSpace(a.ParentUnitID) == strings.TrimSpace(b.ParentUnitID) &&
		a.Deferred == b.Deferred
}

func pricingStoreID(cctx *Context, pctx *pricing.PricingContext) string {
	if pctx != nil && pctx.Meta != nil {
		if storeID, ok := pctx.Meta["store_id"].(string); ok && storeID != "" {
			return storeID
		}
	}
	if cctx != nil {
		if raw, ok := cctx.GetMeta("store_id"); ok {
			if storeID, ok := raw.(string); ok {
				return storeID
			}
		}
	}
	return ""
}

// linesForCartItem returns the order lines for one cart row and whether the
// parent line was exploded. A bundle with ExplodeOrderLines writes one line
// per required leaf and drops the parent. Every other row stays one line at
// the pricing snapshot unit price. Exploded line totals must equal the cart
// line total before included tax is removed from PricingItem.Total. Leaf
// unit prices come from one batch of stored component prices. Each line
// carries its discount (PR-1917, D6); an exploded parent's discount is split
// over its component lines by value.
func (s *CreateOrderStep) linesForCartItem(ctx context.Context, cctx *Context, ci cart.Item, pi pricing.PricingItem, storeID string) ([]order.Item, bool, error) {
	v := cartVariantFromMeta(cctx, ci.VariantID)
	if v == nil {
		var err error
		v, err = s.variants.FindByID(ctx, ci.VariantID)
		if err != nil {
			return nil, false, fmt.Errorf("create_order: lookup variant %s: %w", ci.VariantID, err)
		}
		if v == nil {
			return nil, false, orderLinesValidation(fmt.Sprintf("variant %s not found", ci.VariantID))
		}
	}

	product := cartProductFromMeta(cctx, v.ProductID)
	if product == nil {
		var err error
		product, err = s.products.FindByID(ctx, v.ProductID)
		if err != nil {
			return nil, false, fmt.Errorf("create_order: lookup product %s: %w", v.ProductID, err)
		}
		if product == nil {
			return nil, false, orderLinesValidation(fmt.Sprintf("product %s not found", v.ProductID))
		}
	}
	if product.Type != catalog.TypeBundle || !product.ExplodeOrderLines {
		oi, err := order.NewItem(ci.VariantID, v.SKU, v.Name, ci.Quantity, pi.UnitPrice)
		if err != nil {
			return nil, false, orderLinesValidation(fmt.Sprintf("item %s: %v", ci.VariantID, err))
		}
		discount, err := pricingLineDiscount(pi)
		if err != nil {
			return nil, false, orderLinesValidation(fmt.Sprintf("item %s discount: %v", ci.VariantID, err))
		}
		if err := oi.SetDiscount(discount); err != nil {
			return nil, false, orderLinesValidation(fmt.Sprintf("item %s: %v", ci.VariantID, err))
		}
		tax, err := pricingLineTax(pi)
		if err != nil {
			return nil, false, orderLinesValidation(fmt.Sprintf("item %s tax: %v", ci.VariantID, err))
		}
		included, err := pricingLineTaxIncluded(pi)
		if err != nil {
			return nil, false, orderLinesValidation(fmt.Sprintf("item %s tax: %v", ci.VariantID, err))
		}
		oi.TaxIncluded = included
		if err := oi.SetTax(tax); err != nil {
			return nil, false, orderLinesValidation(fmt.Sprintf("item %s: %v", ci.VariantID, err))
		}
		if _, err := oi.LineTotal(); err != nil {
			return nil, false, orderLinesValidation(fmt.Sprintf("item %s: %v", ci.VariantID, err))
		}
		untracked, err := s.untracked(ctx, product.ID)
		if err != nil {
			return nil, false, err
		}
		oi.Restockable = orderLineRestockable(product.Type) && !untracked
		// Dynamic stock is reserved on the leaves. The parent line must not
		// be restocked on return. Fixed-stock bundles and every other type
		// keep orderLineRestockable.
		if product.Type == catalog.TypeBundle && product.StockMode == catalog.StockModeDynamic {
			oi.Restockable = false
		}
		if err := s.applyVoucherSnapshot(ctx, product, &oi); err != nil {
			return nil, false, err
		}
		return []order.Item{oi}, false, nil
	}
	if product.PricingMode != catalog.PricingModeDynamic || product.StockMode != catalog.StockModeDynamic {
		return nil, false, apperror.Wrap(
			apperror.CodeValidation,
			catalog.ExplodeOrderLinesRequiresDynamicMessage,
			fmt.Errorf("product %s", product.ID),
		)
	}
	leaves, err := catalogapp.RequiredLeafVariants(linePurchaseContext(ctx, ci), s.products, s.variants, s.components, product.ID)
	if err != nil {
		if apperror.Is(err, apperror.CodeValidation) || apperror.Is(err, apperror.CodeNotFound) || apperror.Is(err, apperror.CodeConflict) {
			return nil, false, catalogapp.BundleCustomerError(err)
		}
		return nil, false, fmt.Errorf("create_order: %w", err)
	}
	variantIDs := make([]string, len(leaves))
	for i, leaf := range leaves {
		variantIDs[i] = leaf.Variant.ID
	}
	priced, err := pricingapp.LookupComponentPrices(ctx, s.prices, variantIDs, cctx.Currency, storeID)
	if err != nil {
		return nil, false, fmt.Errorf("create_order: component prices: %w", err)
	}
	policies, err := appinventory.LeafPolicies(ctx, s.backorders, leaves)
	if err != nil {
		return nil, false, fmt.Errorf("create_order: %w", err)
	}
	leafLines := make([]order.Item, 0, len(leaves))
	for i, leaf := range leaves {
		qty, err := checkedMulQty(leaf.Component.Quantity, ci.Quantity)
		if err != nil {
			return nil, false, orderLinesValidation(fmt.Sprintf("component %s quantity: %v", leaf.Component.ComponentProductID, err))
		}
		price := priced[variantIDs[i]]
		if price == nil {
			return nil, false, orderLinesValidation(fmt.Sprintf("component %s has no price in %s", leaf.Component.ComponentProductID, cctx.Currency))
		}
		if price.Amount.Currency() != cctx.Currency {
			return nil, false, orderLinesValidation(fmt.Sprintf("component %s currency mismatch", leaf.Variant.ID))
		}
		item, err := order.NewItem(leaf.Variant.ID, leaf.Variant.SKU, leaf.Variant.Name, qty, price.Amount)
		if err != nil {
			return nil, false, orderLinesValidation(fmt.Sprintf("item %s: %v", leaf.Variant.ID, err))
		}
		if leaf.Product == nil {
			return nil, false, orderLinesValidation(fmt.Sprintf("component %s product is missing", leaf.Component.ComponentProductID))
		}
		item.Restockable = appinventory.ClassifyLeaf(leaf.Product, policies) == appinventory.LeafGated
		if err := s.applyVoucherSnapshot(ctx, leaf.Product, &item); err != nil {
			return nil, false, err
		}
		leafLines = append(leafLines, item)
	}
	merged, err := mergeOrderItems([][]order.Item{leafLines})
	if err != nil {
		return nil, false, err
	}
	sum, err := shared.Zero(cctx.Currency)
	if err != nil {
		return nil, false, orderLinesValidation(err.Error())
	}
	for _, item := range merged {
		lineTotal, err := item.GrossTotal()
		if err != nil {
			return nil, false, orderLinesValidation(fmt.Sprintf("line total %s: %v", item.VariantID, err))
		}
		sum, err = sum.AddChecked(lineTotal)
		if err != nil {
			return nil, false, orderLinesValidation(fmt.Sprintf("exploded total %s: %v", ci.VariantID, err))
		}
	}
	expected, err := explodedCompareTotal(pi)
	if err != nil {
		return nil, false, orderLinesValidation(fmt.Sprintf("exploded total %s: %v", ci.VariantID, err))
	}
	if !sum.Equal(expected) {
		return nil, false, orderLinesValidation(fmt.Sprintf("exploded total for variant %s does not match cart line total", ci.VariantID))
	}
	included, err := pricingLineTaxIncluded(pi)
	if err != nil {
		return nil, false, orderLinesValidation(fmt.Sprintf("exploded tax %s: %v", ci.VariantID, err))
	}
	for i := range merged {
		merged[i].TaxIncluded = included
	}
	if err := splitExplodedDiscount(merged, pi); err != nil {
		return nil, false, orderLinesValidation(fmt.Sprintf("exploded discount %s: %v", ci.VariantID, err))
	}
	if err := splitExplodedTax(merged, pi); err != nil {
		return nil, false, orderLinesValidation(fmt.Sprintf("exploded tax %s: %v", ci.VariantID, err))
	}
	for i := range merged {
		if _, err := merged[i].LineTotal(); err != nil {
			return nil, false, orderLinesValidation(fmt.Sprintf("item %s: %v", merged[i].VariantID, err))
		}
	}
	return merged, true, nil
}

// pricingLineTax is the line's VAT from pricing (PR-1926, D9): the sum of its
// tax adjustments, the same amounts FinalizeStep adds to TaxTotal. Tax
// adjustments on the cart (not on a line) stay on the order tax total only.
func pricingLineTax(pi pricing.PricingItem) (shared.Money, error) {
	total, err := shared.Zero(pi.Total.Currency())
	if err != nil {
		return shared.Money{}, err
	}
	for _, adj := range pi.Adjustments {
		if adj.Type != pricing.AdjustmentTax {
			continue
		}
		if adj.Amount.Currency() != total.Currency() {
			return shared.Money{}, fmt.Errorf("tax currency mismatch")
		}
		total, err = total.AddChecked(adj.Amount)
		if err != nil {
			return shared.Money{}, err
		}
	}
	return total, nil
}

// pricingLineTaxIncluded reports whether the line's VAT is inside its shelf
// price (PR-1913b): every tax adjustment on the line is Included. A line
// with no tax is not included. A line mixing included and added tax cannot
// be stored as one order line and is refused.
func pricingLineTaxIncluded(pi pricing.PricingItem) (bool, error) {
	seen, included := false, false
	for _, adj := range pi.Adjustments {
		if adj.Type != pricing.AdjustmentTax {
			continue
		}
		if seen && adj.Included != included {
			return false, fmt.Errorf("line mixes included and added tax")
		}
		seen, included = true, adj.Included
	}
	return included, nil
}

// splitExplodedTax spreads the parent line's VAT over the component lines
// in proportion to their net value (largest remainder, as the discount), so
// the parts sum exactly to the parent VAT. Call after splitExplodedDiscount.
func splitExplodedTax(lines []order.Item, pi pricing.PricingItem) error {
	tax, err := pricingLineTax(pi)
	if err != nil {
		return err
	}
	if tax.IsZero() {
		return nil
	}
	weights := make([]int64, len(lines))
	for i := range lines {
		net, err := lines[i].LineTotal()
		if err != nil {
			return err
		}
		weights[i] = net.Amount()
	}
	shares, err := pricing.SplitByWeight(tax.Amount(), weights)
	if err != nil {
		return err
	}
	for i, share := range shares {
		m, err := shared.NewMoney(share, tax.Currency())
		if err != nil {
			return err
		}
		if err := lines[i].SetTax(m); err != nil {
			return err
		}
	}
	return nil
}

// pricingLineDiscount is the line's discount from pricing (D6): its catalog
// discount adjustments plus its share of cart discounts, i.e. Total minus
// NetTotal (NetTotal never goes below zero, so neither does the line net).
func pricingLineDiscount(pi pricing.PricingItem) (shared.Money, error) {
	net, err := pi.NetTotal()
	if err != nil {
		return shared.Money{}, err
	}
	return pi.Total.Sub(net)
}

// splitExplodedDiscount spreads the parent line's discount over the
// component lines in proportion to their gross value (largest remainder),
// so the parts sum exactly to the parent discount and the component nets
// sum to the parent net.
func splitExplodedDiscount(lines []order.Item, pi pricing.PricingItem) error {
	discount, err := pricingLineDiscount(pi)
	if err != nil {
		return err
	}
	if discount.IsZero() {
		return nil
	}
	weights := make([]int64, len(lines))
	for i := range lines {
		gross, err := lines[i].GrossTotal()
		if err != nil {
			return err
		}
		weights[i] = gross.Amount()
	}
	shares, err := pricing.SplitByWeight(discount.Amount(), weights)
	if err != nil {
		return err
	}
	for i, share := range shares {
		m, err := shared.NewMoney(share, discount.Currency())
		if err != nil {
			return err
		}
		if err := lines[i].SetDiscount(m); err != nil {
			return err
		}
	}
	return nil
}

// explodedCompareTotal is the amount leaf catalog prices must match.
// Inclusive tax subtracts the included amount from PricingItem.Total and
// leaves the shelf price in place. Adding those adjustments back restores
// the pre-tax total the component prices sum to. Exclusive tax does not
// change Total, so the comparison stays on PricingItem.Total.
func explodedCompareTotal(pi pricing.PricingItem) (shared.Money, error) {
	total := pi.Total
	for _, adj := range pi.Adjustments {
		if adj.Type != pricing.AdjustmentTax || !adj.Included {
			continue
		}
		if adj.Amount.Currency() != total.Currency() {
			return shared.Money{}, fmt.Errorf("included tax currency mismatch")
		}
		next, err := total.AddChecked(adj.Amount)
		if err != nil {
			return shared.Money{}, err
		}
		total = next
	}
	return total, nil
}

func orderLineRestockable(productType catalog.Type) bool {
	switch productType {
	case catalog.TypeVirtual, catalog.TypeDownloadable:
		return false
	default:
		return true
	}
}

// markBackorderedLines copies the units ReserveInventoryStep held below
// zero stock onto the order lines (PR-1982). Lines are merged per variant.
func markBackorderedLines(cctx *Context, items []order.Item) {
	raw, ok := cctx.GetMeta(BackorderedVariantQtyMeta)
	if !ok {
		return
	}
	byVariant, ok := raw.(map[string]int)
	if !ok || len(byVariant) == 0 {
		return
	}
	for i := range items {
		n := byVariant[items[i].VariantID]
		if n > items[i].Quantity {
			n = items[i].Quantity
		}
		if n > 0 {
			items[i].BackorderedQty = n
		}
	}
}

func orderLinesValidation(detail string) error {
	return apperror.Wrap(apperror.CodeValidation, OrderLinesCouldNotBeCreatedMessage, errors.New(detail))
}

func mergeOrderItems(groups [][]order.Item) ([]order.Item, error) {
	merged := make([]order.Item, 0)
	index := make(map[string]int)
	for _, group := range groups {
		for _, item := range group {
			if i, ok := index[item.VariantID]; ok {
				if !merged[i].UnitPrice.Equal(item.UnitPrice) {
					return nil, orderLinesValidation(fmt.Sprintf("variant %s has conflicting unit prices", item.VariantID))
				}
				if merged[i].TaxIncluded != item.TaxIncluded {
					return nil, orderLinesValidation(fmt.Sprintf("variant %s has conflicting tax-included flags", item.VariantID))
				}
				if merged[i].Restockable != item.Restockable {
					return nil, orderLinesValidation(fmt.Sprintf("variant %s has conflicting restockable flags", item.VariantID))
				}
				qty, err := checkedAddQty(merged[i].Quantity, item.Quantity)
				if err != nil {
					return nil, orderLinesValidation(fmt.Sprintf("variant %s: %v", item.VariantID, err))
				}
				merged[i].Quantity = qty
				discount, err := merged[i].Discount().AddChecked(item.Discount())
				if err != nil {
					return nil, orderLinesValidation(fmt.Sprintf("variant %s discount: %v", item.VariantID, err))
				}
				if err := merged[i].SetDiscount(discount); err != nil {
					return nil, orderLinesValidation(fmt.Sprintf("variant %s: %v", item.VariantID, err))
				}
				tax, err := merged[i].Tax().AddChecked(item.Tax())
				if err != nil {
					return nil, orderLinesValidation(fmt.Sprintf("variant %s tax: %v", item.VariantID, err))
				}
				if err := merged[i].SetTax(tax); err != nil {
					return nil, orderLinesValidation(fmt.Sprintf("variant %s: %v", item.VariantID, err))
				}
				continue
			}
			index[item.VariantID] = len(merged)
			merged = append(merged, item)
		}
	}
	return merged, nil
}

// assertExplodedReservations checks that Meta reserved quantities are what
// ReserveInventoryStep held. The check runs only when a cart line exploded
// and that meta is set. Exploded lines contribute restockable leaf
// quantities (simple products). Digital exploded leaves are not reserved.
// A non-exploded line contributes the same targets reserve uses: the cart
// variant and its quantity (including virtual and downloadable, which
// reserve still holds), or each simple leaf quantity of a dynamic-stock
// bundle rather than its parent. A quantity mismatch is validation.
func (s *CreateOrderStep) assertExplodedReservations(ctx context.Context, cctx *Context, anyExploded bool, explodedReserved map[string]int, kept []cart.Item) error {
	if !anyExploded || cctx == nil {
		return nil
	}
	raw, ok := cctx.GetMeta(ReservedVariantQtyMeta)
	if !ok {
		if reserved, exists := cctx.GetMeta("reserved"); exists {
			if flag, isBool := reserved.(bool); isBool && flag {
				return orderLinesValidation("reserved variant quantities are missing")
			}
		}
		return nil
	}
	got, ok := raw.(map[string]int)
	if !ok || got == nil {
		return orderLinesValidation("reserved variant quantities are missing")
	}
	want := make(map[string]int, len(explodedReserved)+len(kept))
	for id, qty := range explodedReserved {
		want[id] += qty
	}
	for _, ci := range kept {
		held, err := s.keptReservedQty(ctx, cctx, ci)
		if err != nil {
			return err
		}
		for id, qty := range held {
			want[id] += qty
		}
	}
	if !reservedQtyMatch(got, want) {
		return orderLinesValidation(fmt.Sprintf("reserved quantities %v do not match the quantities reserve held %v", want, got))
	}
	return nil
}

func reservedQtyMatch(got, want map[string]int) bool {
	if len(got) != len(want) {
		return false
	}
	for id, qty := range want {
		if got[id] != qty {
			return false
		}
	}
	return true
}

// keptReservedQty is the quantity map ReserveInventoryStep.reserveTargets
// stores for a cart line that was not exploded. A dynamic-stock bundle
// reserves each required tracked simple leaf for component.quantity * line
// quantity and skips digital and untracked leaves. An untracked product
// (PR-1982b) reserves nothing. Every other line reserves the cart variant
// for the cart quantity, including virtual and downloadable.
func (s *CreateOrderStep) keptReservedQty(ctx context.Context, cctx *Context, ci cart.Item) (map[string]int, error) {
	v := cartVariantFromMeta(cctx, ci.VariantID)
	if v == nil {
		var err error
		v, err = s.variants.FindByID(ctx, ci.VariantID)
		if err != nil {
			return nil, fmt.Errorf("create_order: lookup variant %s: %w", ci.VariantID, err)
		}
		if v == nil {
			return nil, orderLinesValidation(fmt.Sprintf("variant %s not found", ci.VariantID))
		}
	}
	product := cartProductFromMeta(cctx, v.ProductID)
	if product == nil {
		var err error
		product, err = s.products.FindByID(ctx, v.ProductID)
		if err != nil {
			return nil, fmt.Errorf("create_order: lookup product %s: %w", v.ProductID, err)
		}
		if product == nil {
			return nil, orderLinesValidation(fmt.Sprintf("product %s not found", v.ProductID))
		}
	}
	if product.Type == catalog.TypeBundle && product.StockMode == catalog.StockModeDynamic {
		return s.dynamicBundleReservedQty(linePurchaseContext(ctx, ci), product.ID, ci.Quantity)
	}
	untracked, err := s.untracked(ctx, product.ID)
	if err != nil {
		return nil, err
	}
	if untracked {
		return map[string]int{}, nil
	}
	return map[string]int{ci.VariantID: ci.Quantity}, nil
}

func (s *CreateOrderStep) dynamicBundleReservedQty(ctx context.Context, bundleProductID string, itemQty int) (map[string]int, error) {
	leaves, err := catalogapp.RequiredLeafVariants(ctx, s.products, s.variants, s.components, bundleProductID)
	if err != nil {
		if apperror.Is(err, apperror.CodeValidation) || apperror.Is(err, apperror.CodeNotFound) || apperror.Is(err, apperror.CodeConflict) {
			return nil, catalogapp.BundleCustomerError(err)
		}
		return nil, fmt.Errorf("create_order: %w", err)
	}
	policies, err := appinventory.LeafPolicies(ctx, s.backorders, leaves)
	if err != nil {
		return nil, fmt.Errorf("create_order: %w", err)
	}
	qty := make(map[string]int)
	for _, leaf := range leaves {
		if leaf.Product == nil {
			return nil, orderLinesValidation(fmt.Sprintf("component %s product is missing", leaf.Component.ComponentProductID))
		}
		switch appinventory.ClassifyLeaf(leaf.Product, policies) {
		case appinventory.LeafNotGated:
			continue
		case appinventory.LeafGated:
			need, err := checkedMulQty(leaf.Component.Quantity, itemQty)
			if err != nil {
				return nil, orderLinesValidation(fmt.Sprintf("component %s quantity: %v", leaf.Component.ComponentProductID, err))
			}
			qty[leaf.Variant.ID] += need
		default:
			return nil, catalogapp.BundleCustomerError(apperror.Validation(fmt.Sprintf(
				"dynamic bundle component %s must be a simple, virtual, or downloadable product",
				leaf.Component.ComponentProductID,
			)))
		}
	}
	return qty, nil
}

// releaseReservations returns stock held by this checkout when the order was
// not saved. created_order_id is set only after Save, and a later snapshot
// failure must keep the reservation for the order that already exists.
// Release uses the same publish path as ReserveInventoryStep: a failed
// Release is logged, and a successful one publishes EventStockUpdated for
// the variant and the dynamic-bundle parent when the hold recorded one.
// Holds still listed after a failed release are released again even when
// Meta["reserved"] is already false.
func (s *CreateOrderStep) releaseReservations(ctx context.Context, cctx *Context) {
	if s == nil || s.reservations == nil || cctx == nil {
		return
	}
	if raw, ok := cctx.GetMeta("created_order_id"); ok {
		if id, isStr := raw.(string); isStr && id != "" {
			return
		}
	}
	holds := reservationHoldsFromMeta(cctx)
	if len(holds) == 0 {
		if !reservedMetaTrue(cctx) {
			return
		}
		rawIDs, ok := cctx.GetMeta("reservations")
		if !ok {
			noteReservationRelease(cctx, nil)
			return
		}
		ids, ok := rawIDs.([]string)
		if !ok {
			return
		}
		// No variant id and no quantity on this fallback. Release still runs.
		// releaseCheckoutHolds skips EventStockUpdated for an empty variant
		// or a zero quantity so the payload is not empty.
		holds = make([]ReservationHold, len(ids))
		for i, id := range ids {
			holds[i] = ReservationHold{ID: id}
		}
	}
	failed := releaseCheckoutHolds(ctx, compensateTimeout, s.reservations, s.variants, s.bus, s.log, cctx, holds, "checkout.create_order")
	noteReservationRelease(cctx, failed)
}

func reservationHoldsFromMeta(cctx *Context) []ReservationHold {
	if cctx == nil {
		return nil
	}
	raw, ok := cctx.GetMeta(ReservationHoldsMeta)
	if !ok {
		return nil
	}
	holds, ok := raw.([]ReservationHold)
	if !ok {
		return nil
	}
	return holds
}

func checkedMulQty(a, b int) (int, error) {
	if a <= 0 || b <= 0 {
		return 0, fmt.Errorf("quantity must be positive")
	}
	if a > math.MaxInt/b {
		return 0, fmt.Errorf("quantity overflow")
	}
	return a * b, nil
}

func checkedAddQty(a, b int) (int, error) {
	if a <= 0 || b <= 0 {
		return 0, fmt.Errorf("quantity must be positive")
	}
	if a > math.MaxInt-b {
		return 0, fmt.Errorf("quantity overflow")
	}
	return a + b, nil
}

// applyStoreCredit redeems store credit toward o's total, with a
// compensating Issue if applying it to the order subsequently fails (see
// Execute's own rollback on Save failure, above).
//
// Neither Redeem nor these compensating Issue calls carry idempotency
// protection against a process crash between Redeem committing and the
// compensating/final step completing — a retried checkout after such a
// crash can double-debit the customer. This was flagged in review; a naive
// fix (key Redeem/the rollback Issue by a stable identifier like
// cctx.CartID, since a cart is single-use and its ID doesn't change across
// retries the way a freshly generated order ID does) is NOT safe, and
// actively introduces a worse bug: once ANY key is reused across two
// GENUINELY DIFFERENT attempts on the same cart (e.g. attempt 1 redeems,
// Save fails, rollback correctly refunds — then the customer retries and
// attempt 2 redeems again), the second Redeem would be deduplicated
// against the first (now-already-refunded) one and silently skip debiting
// the balance at all, while the order still records the store credit as
// applied — the customer gets a real discount that was never actually
// paid for, on every legitimate retry-after-failure, not just crashes.
//
// A correct fix needs to distinguish "retry of the exact same in-flight
// attempt" (same key must dedupe) from "a new attempt after the previous
// one was fully resolved, successfully or via rollback" (must NOT dedupe)
// — which requires state that survives a crash and is explicitly
// invalidated when an attempt resolves, e.g. a pending-order-id persisted
// on the cart record itself, set before Redeem and cleared after Save
// succeeds or a rollback completes. That's a real feature (schema change
// + repo changes + careful ordering), not a one-line idempotency key, so
// it's deliberately not implemented here — see the follow-up task this
// review generated instead of guessing at that design under review
// pressure.
func (s *CreateOrderStep) applyStoreCredit(ctx context.Context, cctx *Context, o *order.Order) (*shared.Money, error) {
	requested := cctx.Input.StoreCreditAmount
	if requested <= 0 {
		return nil, nil
	}
	if cctx.CustomerID == "" {
		return nil, apperror.Validation("store credit requires an authenticated customer")
	}
	if s.credits == nil {
		return nil, apperror.Validation("store credit is not available")
	}

	balance, err := s.credits.GetBalance(ctx, cctx.CustomerID, cctx.Currency)
	if err != nil {
		return nil, fmt.Errorf("create_order: store credit balance: %w", err)
	}

	applyAmount := requested
	if balance.Amount() < applyAmount {
		applyAmount = balance.Amount()
	}
	// Credit covers goods, shipping and fees; tax stays payable.
	limit, err := o.StoreCreditLimit()
	if err != nil {
		return nil, fmt.Errorf("create_order: store credit limit: %w", err)
	}
	if limit.Amount() < applyAmount {
		applyAmount = limit.Amount()
	}
	if cctx.requiresZeroPayable {
		due, err := o.GrandTotal()
		if err != nil {
			return nil, err
		}
		if applyAmount < due.Amount() {
			return nil, apperror.Validation(unavailablePayment)
		}
	}
	if applyAmount <= 0 {
		return nil, nil
	}

	creditMoney, err := shared.NewMoney(applyAmount, cctx.Currency)
	if err != nil {
		return nil, fmt.Errorf("create_order: store credit amount: %w", err)
	}
	if err := s.credits.Redeem(ctx, cctx.CustomerID, o.ID, creditMoney); err != nil {
		return nil, fmt.Errorf("create_order: redeem store credit: %w", err)
	}
	if err := o.ApplyStoreCredit(creditMoney); err != nil {
		rbctx, rbcancel := detachedTimeout(ctx, compensateTimeout)
		// No idempotency key — see this function's doc comment above.
		rollbackErr := s.credits.Restore(rbctx, cctx.CustomerID, creditMoney, fmt.Sprintf("create_order rollback: apply failed (%s)", o.ID), "")
		rbcancel()
		if rollbackErr != nil {
			return nil, fmt.Errorf("create_order: apply store credit: %w (rollback failed: %v)", err, rollbackErr)
		}
		return nil, fmt.Errorf("create_order: apply store credit: %w", err)
	}
	return &creditMoney, nil
}
