package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/platform/id"
)

var (
	_ inventory.BackInStockRepository = (*BackInStockRepo)(nil)
	_ inventory.BackInStockLister     = (*BackInStockRepo)(nil)
)

// BackInStockRepo stores back-in-stock subscriptions (PR-1984).
type BackInStockRepo struct {
	db *sql.DB
}

// NewBackInStockRepo returns a repo backed by db.
func NewBackInStockRepo(db *sql.DB) (*BackInStockRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewBackInStockRepo: nil *sql.DB")
	}
	return &BackInStockRepo{db: db}, nil
}

const backInStockColumns = `id, product_id, email, COALESCE(customer_id::text, ''), status, consent_text,
	created_at, confirmed_at, notified_at, COALESCE(store_id, ''), COALESCE(language, '')`

func scanBackInStock(scan func(dest ...interface{}) error) (inventory.BackInStockSubscription, error) {
	var s inventory.BackInStockSubscription
	var status string
	var confirmed, notified sql.NullTime
	if err := scan(&s.ID, &s.ProductID, &s.Email, &s.CustomerID, &status, &s.ConsentText, &s.CreatedAt, &confirmed, &notified, &s.StoreID, &s.Language); err != nil {
		return s, err
	}
	s.Status = inventory.SubscriptionStatus(status)
	if confirmed.Valid {
		t := confirmed.Time
		s.ConfirmedAt = &t
	}
	if notified.Valid {
		t := notified.Time
		s.NotifiedAt = &t
	}
	return s, nil
}

// CreateBackInStockSubscription inserts s, or returns the open one.
func (r *BackInStockRepo) CreateBackInStockSubscription(ctx context.Context, s inventory.BackInStockSubscription) (*inventory.BackInStockSubscription, error) {
	var customerID interface{}
	if s.CustomerID != "" {
		customerID = s.CustomerID
	}
	var confirmedAt interface{}
	if s.ConfirmedAt != nil {
		confirmedAt = *s.ConfirmedAt
	}
	res, err := r.db.ExecContext(ctx, `INSERT INTO back_in_stock_subscriptions
		(id, product_id, email, customer_id, status, consent_text, created_at, confirmed_at, store_id, language)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, (SELECT id FROM stores WHERE id = NULLIF($9, '')), NULLIF($10, ''))
		ON CONFLICT (product_id, email) WHERE status IN ('pending', 'confirmed') DO NOTHING`,
		s.ID, s.ProductID, s.Email, customerID, string(s.Status), s.ConsentText, s.CreatedAt, confirmedAt, s.StoreID, s.Language)
	if err != nil {
		return nil, fmt.Errorf("back_in_stock: create: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 1 {
		return nil, nil
	}
	row := r.db.QueryRowContext(ctx, `SELECT `+backInStockColumns+` FROM back_in_stock_subscriptions
		WHERE product_id = $1 AND email = $2 AND status IN ('pending', 'confirmed')`, s.ProductID, s.Email)
	existing, err := scanBackInStock(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		// The open row closed between the insert and this read: try once more.
		return r.CreateBackInStockSubscription(ctx, s)
	}
	if err != nil {
		return nil, fmt.Errorf("back_in_stock: read open: %w", err)
	}
	return &existing, nil
}

// FindBackInStockSubscription returns nil when id is unknown.
func (r *BackInStockRepo) FindBackInStockSubscription(ctx context.Context, subID string) (*inventory.BackInStockSubscription, error) {
	if !id.IsUUID(subID) {
		return nil, nil
	}
	row := r.db.QueryRowContext(ctx, `SELECT `+backInStockColumns+` FROM back_in_stock_subscriptions WHERE id = $1`, subID)
	s, err := scanBackInStock(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("back_in_stock: find: %w", err)
	}
	return &s, nil
}

func (r *BackInStockRepo) update(ctx context.Context, op, q string, args ...interface{}) (bool, error) {
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return false, fmt.Errorf("back_in_stock: %s: %w", op, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("back_in_stock: %s rows: %w", op, err)
	}
	return n == 1, nil
}

// ConfirmBackInStockSubscription moves pending → confirmed.
func (r *BackInStockRepo) ConfirmBackInStockSubscription(ctx context.Context, subID string, at time.Time) (bool, error) {
	if !id.IsUUID(subID) {
		return false, nil
	}
	return r.update(ctx, "confirm", `UPDATE back_in_stock_subscriptions
		SET status = 'confirmed', confirmed_at = $2 WHERE id = $1 AND status = 'pending'`, subID, at)
}

// UnsubscribeBackInStock moves pending or confirmed → unsubscribed.
func (r *BackInStockRepo) UnsubscribeBackInStock(ctx context.Context, subID string, at time.Time) (bool, error) {
	if !id.IsUUID(subID) {
		return false, nil
	}
	return r.update(ctx, "unsubscribe", `UPDATE back_in_stock_subscriptions
		SET status = 'unsubscribed', unsubscribed_at = $2
		WHERE id = $1 AND status IN ('pending', 'confirmed')`, subID, at)
}

// ClaimBackInStockReady marks ready subscriptions notified and returns them.
// Ready: confirmed, product active and in stock (same rule as search
// in_stock, PR-1955).
func (r *BackInStockRepo) ClaimBackInStockReady(ctx context.Context, productID string, limit int, at time.Time) ([]inventory.BackInStockSubscription, error) {
	if limit <= 0 {
		return nil, nil
	}
	productFilter := ""
	args := []interface{}{limit, at}
	if productID != "" {
		if !id.IsUUID(productID) {
			return nil, nil
		}
		productFilter = " AND s.product_id = $3"
		args = append(args, productID)
	}
	q := `UPDATE back_in_stock_subscriptions u
		SET status = 'notified', notified_at = $2
		WHERE u.id IN (
			SELECT s.id FROM back_in_stock_subscriptions s
			JOIN products p ON p.id = s.product_id
			WHERE s.status = 'confirmed' AND p.status = 'active'` + productFilter + `
			  AND ` + searchInStockSQL("p") + `
			ORDER BY s.created_at
			LIMIT $1
			FOR UPDATE OF s SKIP LOCKED
		)
		RETURNING ` + backInStockColumnsAlias("u")
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("back_in_stock: claim: %w", err)
	}
	defer rows.Close()
	var out []inventory.BackInStockSubscription
	for rows.Next() {
		s, err := scanBackInStock(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("back_in_stock: claim scan: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("back_in_stock: claim rows: %w", err)
	}
	return out, nil
}

func backInStockColumnsAlias(a string) string {
	return fmt.Sprintf(`%[1]s.id, %[1]s.product_id, %[1]s.email, COALESCE(%[1]s.customer_id::text, ''), %[1]s.status,
		%[1]s.consent_text, %[1]s.created_at, %[1]s.confirmed_at, %[1]s.notified_at,
		COALESCE(%[1]s.store_id, ''), COALESCE(%[1]s.language, '')`, a)
}

// ReleaseBackInStockClaim moves notified → confirmed.
func (r *BackInStockRepo) ReleaseBackInStockClaim(ctx context.Context, subID string) error {
	if !id.IsUUID(subID) {
		return nil
	}
	_, err := r.update(ctx, "release", `UPDATE back_in_stock_subscriptions
		SET status = 'confirmed', notified_at = NULL WHERE id = $1 AND status = 'notified'`, subID)
	return err
}

// CountBackInStockWaiting counts open subscriptions of a product.
func (r *BackInStockRepo) CountBackInStockWaiting(ctx context.Context, productID string) (inventory.BackInStockWaiting, error) {
	var w inventory.BackInStockWaiting
	if !id.IsUUID(productID) {
		return w, nil
	}
	err := r.db.QueryRowContext(ctx, `SELECT
			COUNT(*) FILTER (WHERE status = 'confirmed'),
			COUNT(*) FILTER (WHERE status = 'pending')
		FROM back_in_stock_subscriptions WHERE product_id = $1 AND status IN ('pending', 'confirmed')`, productID).
		Scan(&w.Confirmed, &w.Pending)
	if err != nil {
		return w, fmt.Errorf("back_in_stock: count waiting: %w", err)
	}
	return w, nil
}

// maxBackInStockListLimit caps one page of ListBackInStock (the CSV export
// reads pages of this size).
const maxBackInStockListLimit = 500

// ListBackInStock returns sign-ups with their product, newest first.
func (r *BackInStockRepo) ListBackInStock(ctx context.Context, f inventory.BackInStockListFilter) ([]inventory.BackInStockListRow, error) {
	if f.Offset < 0 || f.Limit <= 0 {
		return nil, fmt.Errorf("back_in_stock: list: offset must be >= 0 and limit > 0")
	}
	if f.Limit > maxBackInStockListLimit {
		f.Limit = maxBackInStockListLimit
	}
	out := []inventory.BackInStockListRow{}
	var where []string
	var args []interface{}
	arg := func(v interface{}) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if f.ProductID != "" {
		if !id.IsUUID(f.ProductID) {
			return out, nil
		}
		where = append(where, "s.product_id = "+arg(f.ProductID))
	}
	if f.Status != "" {
		where = append(where, "s.status = "+arg(string(f.Status)))
	}
	if email := strings.ToLower(strings.TrimSpace(f.Email)); email != "" {
		where = append(where, "s.email = "+arg(email))
	}
	q := `SELECT ` + backInStockColumnsAlias("s") + `, p.name, p.slug, s.unsubscribed_at
		FROM back_in_stock_subscriptions s
		JOIN products p ON p.id = s.product_id`
	if len(where) > 0 {
		q += ` WHERE ` + strings.Join(where, " AND ")
	}
	q += ` ORDER BY s.created_at DESC, s.id DESC LIMIT ` + arg(f.Limit) + ` OFFSET ` + arg(f.Offset)

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("back_in_stock: list: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var row inventory.BackInStockListRow
		var unsubscribed sql.NullTime
		sub, err := scanBackInStock(func(dest ...interface{}) error {
			return rows.Scan(append(dest, &row.ProductName, &row.ProductSlug, &unsubscribed)...)
		})
		if err != nil {
			return nil, fmt.Errorf("back_in_stock: list scan: %w", err)
		}
		row.BackInStockSubscription = sub
		if unsubscribed.Valid {
			t := unsubscribed.Time
			row.UnsubscribedAt = &t
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("back_in_stock: list rows: %w", err)
	}
	return out, nil
}

// CountBackInStockSince counts sign-ups for email since the given time.
func (r *BackInStockRepo) CountBackInStockSince(ctx context.Context, email string, since time.Time) (int, error) {
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM back_in_stock_subscriptions
		WHERE email = $1 AND created_at >= $2`, email, since).Scan(&n); err != nil {
		return 0, fmt.Errorf("back_in_stock: count since: %w", err)
	}
	return n, nil
}
