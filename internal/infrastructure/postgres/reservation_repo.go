package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

// Compile-time checks that ReservationRepo implements the reservation ports.
var (
	_ inventory.ReservationRepository      = (*ReservationRepo)(nil)
	_ inventory.OrderReservationRepository = (*ReservationRepo)(nil)
)

// defaultReservationExpiryBatchSize is ReservationRepo's default
// reservationExpiryBatchSize (see that field's doc comment).
const defaultReservationExpiryBatchSize = 500

// ReservationRepo implements inventory.ReservationRepository using PostgreSQL.
type ReservationRepo struct {
	db *sql.DB

	// reservationExpiryBatchSize bounds how many reservations
	// ReleaseExpiredBefore processes per transaction. See its doc comment
	// for why an unbounded single transaction is unsafe here. An
	// instance field, not a package-level var: a package-level var mutated
	// by a test-only setter is shared, unsynchronized state that any test
	// touching it — including a future one added with t.Parallel(), a
	// common way to speed up this package's DB-integration suite — could
	// race on or silently stomp another test's expectations. Each test
	// already constructs its own *ReservationRepo, so scoping the override
	// to one instance makes cross-test interference structurally
	// impossible instead of merely unlikely under today's sequential
	// execution. See SetReservationExpiryBatchSizeForTest.
	reservationExpiryBatchSize int
}

// NewReservationRepo returns a new ReservationRepo backed by db.
func NewReservationRepo(db *sql.DB) (*ReservationRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewReservationRepo: nil *sql.DB")
	}
	return &ReservationRepo{db: db, reservationExpiryBatchSize: defaultReservationExpiryBatchSize}, nil
}

// SetReservationExpiryBatchSizeForTest overrides the batch size this repo
// instance uses for ReleaseExpiredBefore, for tests only — lets a test
// exercise the multi-batch loop at a manageable scale instead of seeding
// 500+ rows, without any shared state across tests (see the field's doc
// comment).
func (r *ReservationRepo) SetReservationExpiryBatchSizeForTest(n int) {
	r.reservationExpiryBatchSize = n
}

// Reserve atomically decrements stock and creates a reservation within a transaction.
func (r *ReservationRepo) Reserve(ctx context.Context, res *inventory.Reservation) error {
	if res == nil {
		return fmt.Errorf("reservation_repo: reserve: reservation must not be nil")
	}
	if res.Status != inventory.ReservationActive {
		return fmt.Errorf("reservation_repo: reserve: status must be active, got %q", res.Status)
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("reservation_repo: begin tx: %w", err)
	}
	defer tx.Rollback()

	if res.Floor > 0 {
		return fmt.Errorf("reservation_repo: reserve: floor must not be positive, got %d", res.Floor)
	}
	now := time.Now().UTC()
	// A backorder may sell a variant that has no stock row yet (PR-1982).
	if res.Floor < 0 {
		const ensure = `INSERT INTO stock (variant_id, quantity, updated_at) VALUES ($1, 0, $2)
			ON CONFLICT (variant_id) DO NOTHING`
		if _, err := tx.ExecContext(ctx, ensure, res.VariantID, now); err != nil {
			return fmt.Errorf("reservation_repo: ensure stock row: %w", err)
		}
	}

	// Decrement stock atomically, fail if it would go below the floor
	// (0 without backorders).
	const decr = `UPDATE stock SET quantity = quantity - $1, updated_at = $2
		WHERE variant_id = $3 AND quantity - $1 >= $4
		RETURNING quantity`
	var after int
	err = tx.QueryRowContext(ctx, decr, res.Quantity, now, res.VariantID, res.Floor).Scan(&after)
	if errors.Is(err, sql.ErrNoRows) {
		return apperror.New(apperror.CodeConflict, "insufficient stock")
	}
	if err != nil {
		return fmt.Errorf("reservation_repo: decrement stock: %w", err)
	}
	res.Backordered = backorderedUnits(res.Quantity, after)

	// Insert reservation.
	const ins = `INSERT INTO reservations (id, variant_id, quantity, status, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)`
	_, err = tx.ExecContext(ctx, ins,
		res.ID, res.VariantID, res.Quantity, string(res.Status), res.ExpiresAt, res.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("reservation_repo: insert reservation: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("reservation_repo: commit: %w", err)
	}
	return nil
}

// backorderedUnits is how many of qty units left stock below zero, given
// the stock after the decrement.
func backorderedUnits(qty, after int) int {
	if after >= 0 {
		return 0
	}
	if -after > qty {
		return qty
	}
	return -after
}

// Release cancels an active reservation and restores stock.
func (r *ReservationRepo) Release(ctx context.Context, reservationID string) error {
	if reservationID == "" {
		return fmt.Errorf("reservation_repo: release: empty reservation id")
	}
	if !id.IsValid(reservationID) {
		return apperror.NotFound("reservation not found or not active")
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("reservation_repo: begin tx: %w", err)
	}
	defer tx.Rollback()

	// Mark reservation as released, returning its variant_id and quantity.
	const upd = `UPDATE reservations SET status = 'released'
		WHERE id = $1 AND status = 'active'
		RETURNING variant_id, quantity`
	var variantID string
	var qty int
	err = tx.QueryRowContext(ctx, upd, reservationID).Scan(&variantID, &qty)
	if errors.Is(err, sql.ErrNoRows) {
		return apperror.NotFound("reservation not found or not active")
	}
	if err != nil {
		return fmt.Errorf("reservation_repo: update reservation: %w", err)
	}

	// Restore stock.
	const incr = `UPDATE stock SET quantity = quantity + $1, updated_at = $2
		WHERE variant_id = $3`
	_, err = tx.ExecContext(ctx, incr, qty, time.Now().UTC(), variantID)
	if err != nil {
		return fmt.Errorf("reservation_repo: restore stock: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("reservation_repo: commit: %w", err)
	}
	return nil
}

// Confirm marks a reservation as confirmed without restoring stock.
func (r *ReservationRepo) Confirm(ctx context.Context, reservationID string) error {
	if reservationID == "" {
		return fmt.Errorf("reservation_repo: confirm: empty reservation id")
	}
	if !id.IsValid(reservationID) {
		return apperror.NotFound("reservation not found or not active")
	}

	const q = `UPDATE reservations SET status = 'confirmed'
		WHERE id = $1 AND status = 'active'`
	result, err := r.db.ExecContext(ctx, q, reservationID)
	if err != nil {
		return fmt.Errorf("reservation_repo: confirm: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("reservation_repo: rows affected: %w", err)
	}
	if rows == 0 {
		return apperror.NotFound("reservation not found or not active")
	}
	return nil
}

// FindByID returns a reservation by its ID.
// Returns (nil, nil) when not found, including when reservationID is not a
// well-formed UUID (it can never match a row on the uuid column).
func (r *ReservationRepo) FindByID(ctx context.Context, reservationID string) (*inventory.Reservation, error) {
	if reservationID == "" {
		return nil, fmt.Errorf("reservation_repo: find: empty id")
	}
	if !id.IsValid(reservationID) {
		return nil, nil
	}
	const q = `SELECT id, variant_id, quantity, status, expires_at, created_at
		FROM reservations WHERE id = $1`
	var res inventory.Reservation
	var status string
	err := r.db.QueryRowContext(ctx, q, reservationID).Scan(
		&res.ID, &res.VariantID, &res.Quantity, &status, &res.ExpiresAt, &res.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reservation_repo: find: %w", err)
	}
	res.Status = inventory.ReservationStatus(status)
	return &res, nil
}

// ListActiveByVariantID returns all active reservations for a variant.
func (r *ReservationRepo) ListActiveByVariantID(ctx context.Context, variantID string) ([]inventory.Reservation, error) {
	if variantID == "" {
		return nil, fmt.Errorf("reservation_repo: list active: empty variant id")
	}
	const q = `SELECT id, variant_id, quantity, status, expires_at, created_at
		FROM reservations WHERE variant_id = $1 AND status = 'active'
		ORDER BY created_at`

	rows, err := r.db.QueryContext(ctx, q, variantID)
	if err != nil {
		return nil, fmt.Errorf("reservation_repo: list active: %w", err)
	}
	defer rows.Close()

	var reservations []inventory.Reservation
	for rows.Next() {
		var res inventory.Reservation
		var status string
		if err := rows.Scan(&res.ID, &res.VariantID, &res.Quantity, &status, &res.ExpiresAt, &res.CreatedAt); err != nil {
			return nil, fmt.Errorf("reservation_repo: list scan: %w", err)
		}
		res.Status = inventory.ReservationStatus(status)
		reservations = append(reservations, res)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reservation_repo: list rows: %w", err)
	}
	return reservations, nil
}

// reservationExpiryStatementTimeout is a per-batch-transaction backstop
// (via SET LOCAL, scoped to just that transaction) against a single batch
// running away — e.g. a missing index turning the bounded LIMIT query into
// a full scan — independent of whatever deadline the caller's ctx carries.
const reservationExpiryStatementTimeout = "30s"

// ReleaseExpiredBefore atomically releases active reservations that expired
// before cutoff, restoring their quantities to stock. An expired hold linked
// to a paid order is confirmed instead (stock stays deducted) and is not in
// the returned slice (PR-1904 safety net). Processes in bounded
// batches — one transaction per up-to-reservationExpiryBatchSize rows,
// SELECT ... FOR UPDATE SKIP LOCKED — rather than one single transaction
// over the entire expired set:
//
//   - Bounded lock duration: an unbounded single transaction would hold
//     locks on every touched stock row for however long the full sweep
//     takes, blocking concurrent checkout Reserve calls on those same
//     variants for that entire duration. This matters most on a first run
//     after deploy, which is expected to sweep a potentially large
//     historical backlog (see RUNBOOK.md) — with batching, no checkout is
//     ever blocked longer than one batch takes to commit.
//   - Bounded retry cost: a failure partway (timeout, connection drop,
//     process restart) only loses the batch in flight, not the whole
//     backlog — every already-committed batch stays committed.
//   - SKIP LOCKED also makes concurrent invocations of this method safe
//     (e.g. two worker processes both processing the reservation-expiry
//     job while a large sweep is still in progress on one of them): each
//     invocation's SELECT skips rows already locked by the other's
//     in-flight batch instead of blocking on or reprocessing them, so
//     overlapping runs partition the work instead of contending for it.
//
// Stops early — returning what it released so far, with a nil error — if
// ctx is cancelled or its deadline expires before every expired-as-of-
// cutoff row is drained. This is expected for a large backlog, not a
// failure: cutoff is recomputed fresh on the caller's next invocation, so
// the remaining backlog is picked up there. Callers that want to detect
// "stopped early vs. fully drained" can check ctx.Err() themselves after
// the call returns — same context object, so a deadline that fired is
// still observable there.
//
// If any released reservation's stock row no longer existed to receive the
// restored quantity back (the variant was deleted after the reservation
// was created), the returned slice still includes it — the release itself
// is not in doubt — but the error return is a non-nil
// *inventory.OrphanedStockRestoreError describing which ones. Callers
// should log it, not treat it as cause to retry.
func (r *ReservationRepo) ReleaseExpiredBefore(ctx context.Context, cutoff time.Time) ([]inventory.ReleasedReservation, error) {
	var released []inventory.ReleasedReservation
	var orphaned []string
	for {
		if ctx.Err() != nil {
			break
		}
		batch, batchOrphaned, processed, err := r.releaseExpiredBatch(ctx, cutoff, r.reservationExpiryBatchSize)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				break
			}
			return released, err
		}
		released = append(released, batch...)
		orphaned = append(orphaned, batchOrphaned...)
		if processed < r.reservationExpiryBatchSize {
			break
		}
	}
	if len(orphaned) > 0 {
		const maxReportedIDs = 20
		ids := orphaned
		if len(ids) > maxReportedIDs {
			ids = ids[:maxReportedIDs]
		}
		return released, &inventory.OrphanedStockRestoreError{Count: len(orphaned), ReservationIDs: ids}
	}
	return released, nil
}

// releaseExpiredBatch settles at most limit expired reservations in one
// transaction. A hold whose order is paid is confirmed; every other hold is
// released. Returns one ReleasedReservation per reservation released, the
// IDs of any whose stock restore no-opped (variant no longer exists), and
// how many rows the batch settled (released + confirmed), which the caller
// compares to limit to decide whether more remain.
func (r *ReservationRepo) releaseExpiredBatch(ctx context.Context, cutoff time.Time, limit int) ([]inventory.ReleasedReservation, []string, int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("reservation_repo: begin tx: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "SET LOCAL statement_timeout = '"+reservationExpiryStatementTimeout+"'"); err != nil {
		return nil, nil, 0, fmt.Errorf("reservation_repo: set statement_timeout: %w", err)
	}

	// FOR UPDATE OF r SKIP LOCKED: skip reservation rows a concurrent
	// transaction (another overlapping sweep) already holds, instead of
	// blocking on them — see the doc comment above. Only reservation rows
	// are locked; the orders join only reads the status.
	//
	// PR-1904 safety net: a hold linked to a paid order is sold stock. It is
	// confirmed here instead of released, so a missed order.paid handler
	// cannot put sold stock back on the shelf.
	const sel = `SELECT r.id, r.variant_id, r.quantity, COALESCE(o.status = 'paid', false)
		FROM reservations r
		LEFT JOIN orders o ON o.id = r.order_id
		WHERE r.status = 'active' AND r.expires_at < $1
		ORDER BY r.expires_at
		LIMIT $2
		FOR UPDATE OF r SKIP LOCKED`
	rows, err := tx.QueryContext(ctx, sel, cutoff, limit)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("reservation_repo: select expired batch: %w", err)
	}

	type restore struct {
		id        string
		variantID string
		quantity  int
	}
	var restores []restore
	var confirmIDs []string
	for rows.Next() {
		var rs restore
		var paid bool
		if err := rows.Scan(&rs.id, &rs.variantID, &rs.quantity, &paid); err != nil {
			rows.Close()
			return nil, nil, 0, fmt.Errorf("reservation_repo: scan expired batch: %w", err)
		}
		if paid {
			confirmIDs = append(confirmIDs, rs.id)
			continue
		}
		restores = append(restores, rs)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, 0, fmt.Errorf("reservation_repo: rows expired batch: %w", err)
	}
	rows.Close()

	processed := len(restores) + len(confirmIDs)
	if processed == 0 {
		return nil, nil, 0, nil
	}

	if len(confirmIDs) > 0 {
		const confirm = `UPDATE reservations SET status = 'confirmed' WHERE id = ANY($1)`
		if _, err := tx.ExecContext(ctx, confirm, confirmIDs); err != nil {
			return nil, nil, 0, fmt.Errorf("reservation_repo: confirm paid expired batch: %w", err)
		}
	}

	ids := make([]string, len(restores))
	for i, rs := range restores {
		ids[i] = rs.id
	}
	if len(ids) > 0 {
		const upd = `UPDATE reservations SET status = 'released' WHERE id = ANY($1)`
		if _, err := tx.ExecContext(ctx, upd, ids); err != nil {
			return nil, nil, 0, fmt.Errorf("reservation_repo: release expired batch: %w", err)
		}
	}

	const incr = `UPDATE stock SET quantity = quantity + $1, updated_at = $2
		WHERE variant_id = $3`
	now := time.Now().UTC()
	released := make([]inventory.ReleasedReservation, 0, len(restores))
	var orphaned []string
	for _, rs := range restores {
		result, err := tx.ExecContext(ctx, incr, rs.quantity, now, rs.variantID)
		if err != nil {
			return nil, nil, 0, fmt.Errorf("reservation_repo: restore stock: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return nil, nil, 0, fmt.Errorf("reservation_repo: restore stock rows affected: %w", err)
		}
		if affected == 0 {
			orphaned = append(orphaned, rs.id)
		}
		released = append(released, inventory.ReleasedReservation{VariantID: rs.variantID, Quantity: rs.quantity})
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, 0, fmt.Errorf("reservation_repo: commit: %w", err)
	}
	return released, orphaned, processed, nil
}

// LinkToOrder links each listed active reservation to orderID and moves its
// expiry to expiresAt (the order payment window). A reservation already
// linked to orderID is linked again (idempotent across a create_order
// resume); one linked to another order, or no longer active, is skipped.
// Ids that are not well-formed UUIDs can never match and are skipped.
// Returns how many reservations are now linked to orderID.
func (r *ReservationRepo) LinkToOrder(ctx context.Context, orderID string, reservationIDs []string, expiresAt time.Time) (int, error) {
	if !id.IsValid(orderID) {
		return 0, fmt.Errorf("reservation_repo: link to order: invalid order id %q", orderID)
	}
	if expiresAt.IsZero() {
		return 0, fmt.Errorf("reservation_repo: link to order: expires_at must not be zero")
	}
	ids := make([]string, 0, len(reservationIDs))
	for _, rid := range reservationIDs {
		if id.IsValid(rid) {
			ids = append(ids, rid)
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	const q = `UPDATE reservations SET order_id = $1, expires_at = $2
		WHERE id = ANY($3) AND status = 'active'
		AND (order_id IS NULL OR order_id = $1)`
	result, err := r.db.ExecContext(ctx, q, orderID, expiresAt.UTC(), ids)
	if err != nil {
		return 0, fmt.Errorf("reservation_repo: link to order: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("reservation_repo: link to order rows affected: %w", err)
	}
	return int(n), nil
}

// ConfirmForOrder marks the order's active reservations confirmed. Stock
// is not changed (it was decremented at reserve time). The status check in
// the UPDATE makes a repeat call a no-op.
func (r *ReservationRepo) ConfirmForOrder(ctx context.Context, orderID string) (int, error) {
	if !id.IsValid(orderID) {
		return 0, fmt.Errorf("reservation_repo: confirm for order: invalid order id %q", orderID)
	}
	const q = `UPDATE reservations SET status = 'confirmed'
		WHERE order_id = $1 AND status = 'active'`
	result, err := r.db.ExecContext(ctx, q, orderID)
	if err != nil {
		return 0, fmt.Errorf("reservation_repo: confirm for order: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("reservation_repo: confirm for order rows affected: %w", err)
	}
	return int(n), nil
}

// ReleaseForOrder marks the order's active reservations released and adds
// their quantity back to stock, all in one transaction. The status check in
// the UPDATE makes a repeat call (or a race with the expiry sweep, which
// locks the same rows) restore stock at most once.
func (r *ReservationRepo) ReleaseForOrder(ctx context.Context, orderID string) ([]inventory.ReleasedReservation, error) {
	if !id.IsValid(orderID) {
		return nil, fmt.Errorf("reservation_repo: release for order: invalid order id %q", orderID)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("reservation_repo: begin tx: %w", err)
	}
	defer tx.Rollback()

	const upd = `UPDATE reservations SET status = 'released'
		WHERE order_id = $1 AND status = 'active'
		RETURNING variant_id, quantity`
	rows, err := tx.QueryContext(ctx, upd, orderID)
	if err != nil {
		return nil, fmt.Errorf("reservation_repo: release for order: %w", err)
	}
	var released []inventory.ReleasedReservation
	for rows.Next() {
		var rr inventory.ReleasedReservation
		if err := rows.Scan(&rr.VariantID, &rr.Quantity); err != nil {
			rows.Close()
			return nil, fmt.Errorf("reservation_repo: release for order scan: %w", err)
		}
		released = append(released, rr)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("reservation_repo: release for order rows: %w", err)
	}
	rows.Close()

	const incr = `UPDATE stock SET quantity = quantity + $1, updated_at = $2
		WHERE variant_id = $3`
	now := time.Now().UTC()
	for _, rr := range released {
		if _, err := tx.ExecContext(ctx, incr, rr.Quantity, now, rr.VariantID); err != nil {
			return nil, fmt.Errorf("reservation_repo: release for order restore stock: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("reservation_repo: commit: %w", err)
	}
	return released, nil
}

// reserveAgainForOrderTx holds the order's stock again for a late payment
// (PR-1920), inside the caller's transaction. Holds that are still active
// (order.failed not handled yet) are released first, so every hold is
// taken once. Then each released hold of the order is reserved again: a
// conditional stock decrement and a new reservation row linked to the
// order, already confirmed (the payment has settled). The old rows stay
// released as history. A decrement that finds too little stock returns
// *order.ReviveRefusedError; the caller rolls the transaction back.
// Returns how many holds were reserved again.
func reserveAgainForOrderTx(ctx context.Context, tx *sql.Tx, orderID string, now time.Time) (int, error) {
	if !id.IsValid(orderID) {
		return 0, fmt.Errorf("reservation_repo: reserve again for order: invalid order id %q", orderID)
	}
	const incr = `UPDATE stock SET quantity = quantity + $1, updated_at = $2
		WHERE variant_id = $3`
	const releaseActive = `UPDATE reservations SET status = 'released'
		WHERE order_id = $1 AND status = 'active'
		RETURNING variant_id, quantity`
	stillActive, err := scanVariantQuantities(tx.QueryContext(ctx, releaseActive, orderID))
	if err != nil {
		return 0, fmt.Errorf("reservation_repo: reserve again: release active: %w", err)
	}
	for _, rr := range stillActive {
		if _, err := tx.ExecContext(ctx, incr, rr.Quantity, now, rr.VariantID); err != nil {
			return 0, fmt.Errorf("reservation_repo: reserve again: restore stock: %w", err)
		}
	}

	// Variant order keeps the stock row locks in one order across callers.
	const selReleased = `SELECT variant_id, quantity FROM reservations
		WHERE order_id = $1 AND status = 'released'
		ORDER BY variant_id, id`
	held, err := scanVariantQuantities(tx.QueryContext(ctx, selReleased, orderID))
	if err != nil {
		return 0, fmt.Errorf("reservation_repo: reserve again: list released: %w", err)
	}
	const decr = `UPDATE stock SET quantity = quantity - $1, updated_at = $2
		WHERE variant_id = $3 AND quantity >= $1`
	const ins = `INSERT INTO reservations (id, variant_id, quantity, status, expires_at, created_at, order_id)
		VALUES ($1, $2, $3, 'confirmed', $4, $4, $5)`
	for _, h := range held {
		res, err := tx.ExecContext(ctx, decr, h.Quantity, now, h.VariantID)
		if err != nil {
			return 0, fmt.Errorf("reservation_repo: reserve again: decrement stock: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, fmt.Errorf("reservation_repo: reserve again: rows affected: %w", err)
		}
		if n == 0 {
			return 0, &order.ReviveRefusedError{
				Reason: order.ReviveRefusedStock,
				Detail: fmt.Sprintf("variant %s needs %d", h.VariantID, h.Quantity),
			}
		}
		if _, err := tx.ExecContext(ctx, ins, id.New(), h.VariantID, h.Quantity, now, orderID); err != nil {
			return 0, fmt.Errorf("reservation_repo: reserve again: insert reservation: %w", err)
		}
	}
	return len(held), nil
}

// scanVariantQuantities reads (variant_id, quantity) rows.
func scanVariantQuantities(rows *sql.Rows, err error) ([]inventory.ReleasedReservation, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []inventory.ReleasedReservation
	for rows.Next() {
		var rr inventory.ReleasedReservation
		if err := rows.Scan(&rr.VariantID, &rr.Quantity); err != nil {
			return nil, err
		}
		out = append(out, rr)
	}
	return out, rows.Err()
}
