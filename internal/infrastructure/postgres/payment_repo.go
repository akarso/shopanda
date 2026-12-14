package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/jackc/pgx/v5/pgconn"
)

// Compile-time check that PaymentRepo implements payment.PaymentRepository.
var _ payment.PaymentRepository = (*PaymentRepo)(nil)

// PaymentRepo implements payment.PaymentRepository using PostgreSQL.
type PaymentRepo struct {
	db *sql.DB
}

// NewPaymentRepo returns a new PaymentRepo backed by db.
func NewPaymentRepo(db *sql.DB) (*PaymentRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewPaymentRepo: nil *sql.DB")
	}
	return &PaymentRepo{db: db}, nil
}

// hydratePayment reads a payment row from a *sql.Row.
type paymentScanner interface {
	Scan(dest ...interface{}) error
}

func hydratePaymentFromScanner(s paymentScanner) (*payment.Payment, error) {
	var id, orderID string
	var status, method string
	var amount int64
	var currency string
	var providerRef sql.NullString
	var createdAt, updatedAt time.Time
	if err := s.Scan(&id, &orderID, &method, &status,
		&amount, &currency, &providerRef, &createdAt, &updatedAt); err != nil {
		return nil, err
	}
	money, err := shared.NewMoney(amount, currency)
	if err != nil {
		return nil, fmt.Errorf("payment_repo: amount money: %w", err)
	}
	var ref string
	if providerRef.Valid {
		ref = providerRef.String
	}
	return payment.NewPaymentFromDB(id, orderID, payment.PaymentMethod(method), status, money, ref, createdAt, updatedAt)
}

func hydratePayment(row *sql.Row) (*payment.Payment, error) {
	return hydratePaymentFromScanner(row)
}

const paymentColumns = `id, order_id, method, status, amount, currency, provider_ref, created_at, updated_at`

// FindByID returns a payment by its ID.
// Returns (nil, nil) when not found.
func (r *PaymentRepo) FindByID(ctx context.Context, id string) (*payment.Payment, error) {
	if id == "" {
		return nil, fmt.Errorf("payment_repo: find: empty id")
	}
	q := `SELECT ` + paymentColumns + ` FROM payments WHERE id = $1`
	p, err := hydratePayment(r.db.QueryRowContext(ctx, q, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("payment_repo: find by id: %w", err)
	}
	return p, nil
}

// FindByOrderIDs returns payments keyed by order ID. Missing orders are omitted.
func (r *PaymentRepo) FindByOrderIDs(ctx context.Context, orderIDs []string) (map[string]*payment.Payment, error) {
	if len(orderIDs) == 0 {
		return map[string]*payment.Payment{}, nil
	}
	q := `SELECT ` + paymentColumns + ` FROM payments WHERE order_id = ANY($1)`
	rows, err := r.db.QueryContext(ctx, q, orderIDs)
	if err != nil {
		return nil, fmt.Errorf("payment_repo: find by order ids: %w", err)
	}
	defer rows.Close()
	out := make(map[string]*payment.Payment, len(orderIDs))
	for rows.Next() {
		p, err := hydratePaymentFromScanner(rows)
		if err != nil {
			return nil, fmt.Errorf("payment_repo: find by order ids: %w", err)
		}
		out[p.OrderID] = p
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("payment_repo: find by order ids: %w", err)
	}
	return out, nil
}

// FindByOrderID returns the payment for a given order.
// Returns (nil, nil) when no payment exists for the order.
func (r *PaymentRepo) FindByOrderID(ctx context.Context, orderID string) (*payment.Payment, error) {
	if orderID == "" {
		return nil, fmt.Errorf("payment_repo: find by order: empty order id")
	}
	q := `SELECT ` + paymentColumns + ` FROM payments WHERE order_id = $1`
	p, err := hydratePayment(r.db.QueryRowContext(ctx, q, orderID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("payment_repo: find by order id: %w", err)
	}
	return p, nil
}

// ListExpiredPending returns payments of the given methods created before
// createdBefore whose order is still pending: pending payments, and failed
// ones whose payment.failed handling did not fail the order. Oldest first.
func (r *PaymentRepo) ListExpiredPending(ctx context.Context, methods []string, createdBefore time.Time, limit int) ([]*payment.Payment, error) {
	if len(methods) == 0 || limit <= 0 {
		return nil, nil
	}
	q := `SELECT p.id, p.order_id, p.method, p.status, p.amount, p.currency, p.provider_ref, p.created_at, p.updated_at
		FROM payments p JOIN orders o ON o.id = p.order_id
		WHERE p.status IN ('pending', 'failed') AND o.status = 'pending'
			AND p.method = ANY($1) AND p.created_at < $2
		ORDER BY p.created_at, p.id
		LIMIT $3`
	rows, err := r.db.QueryContext(ctx, q, methods, createdBefore, limit)
	if err != nil {
		return nil, fmt.Errorf("payment_repo: list expired pending: %w", err)
	}
	defer rows.Close()
	var out []*payment.Payment
	for rows.Next() {
		p, err := hydratePaymentFromScanner(rows)
		if err != nil {
			return nil, fmt.Errorf("payment_repo: list expired pending: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("payment_repo: list expired pending: %w", err)
	}
	return out, nil
}

// Create persists a new payment.
func (r *PaymentRepo) Create(ctx context.Context, p *payment.Payment) error {
	if p == nil {
		return fmt.Errorf("payment_repo: create: payment must not be nil")
	}
	const q = `INSERT INTO payments (id, order_id, method, status, amount, currency, provider_ref, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`
	var ref sql.NullString
	if p.ProviderRef != "" {
		ref = sql.NullString{String: p.ProviderRef, Valid: true}
	}
	_, err := r.db.ExecContext(ctx, q,
		p.ID, p.OrderID, string(p.Method), string(p.Status()),
		p.Amount.Amount(), p.Amount.Currency(), ref,
		p.CreatedAt, p.UpdatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return apperror.Conflict("payment for this order already exists")
		}
		return fmt.Errorf("payment_repo: create: %w", err)
	}
	return nil
}

// UpdateStatus updates the status, provider_ref, and updated_at of a payment.
// Uses optimistic locking via updated_at to detect concurrent modifications.
func (r *PaymentRepo) UpdateStatus(ctx context.Context, p *payment.Payment, prevUpdatedAt time.Time) error {
	if p == nil {
		return fmt.Errorf("payment_repo: update status: payment must not be nil")
	}
	const q = `UPDATE payments SET status = $1, provider_ref = $2, updated_at = $3 WHERE id = $4 AND updated_at = $5`
	var ref sql.NullString
	if p.ProviderRef != "" {
		ref = sql.NullString{String: p.ProviderRef, Valid: true}
	}
	res, err := r.db.ExecContext(ctx, q, string(p.Status()), ref, p.UpdatedAt, p.ID, prevUpdatedAt)
	if err != nil {
		return fmt.Errorf("payment_repo: update status: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("payment_repo: rows affected: %w", err)
	}
	if n == 0 {
		return apperror.Conflict("payment was modified concurrently")
	}
	return nil
}

// List returns payments ordered by created_at desc with optional status filter.
func (r *PaymentRepo) List(ctx context.Context, filter payment.ListFilter) ([]payment.Payment, error) {
	if filter.Offset < 0 {
		return nil, fmt.Errorf("payment_repo: list: negative offset")
	}
	if filter.Limit <= 0 {
		return nil, fmt.Errorf("payment_repo: list: limit must be positive")
	}

	args := []interface{}{filter.Offset, filter.Limit}
	q := `SELECT ` + paymentColumns + ` FROM payments`
	if filter.Status != "" {
		q += ` WHERE status = $3`
		args = append(args, string(filter.Status))
	}
	q += ` ORDER BY created_at DESC OFFSET $1 LIMIT $2`

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("payment_repo: list: %w", err)
	}
	defer rows.Close()

	var out []payment.Payment
	for rows.Next() {
		p, err := hydratePaymentFromScanner(rows)
		if err != nil {
			return nil, fmt.Errorf("payment_repo: list scan: %w", err)
		}
		out = append(out, *p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("payment_repo: list rows: %w", err)
	}
	return out, nil
}
