package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/customer"
)

var (
	_ customer.CustomerGridReader  = (*CustomerRepo)(nil)
	_ customer.CustomerBatchWriter = (*CustomerBatchRepo)(nil)
)

// customerGridWhere is the text filter clause and its arguments.
func customerGridWhere(f customer.CustomerGridFilter, args *gridArgs) string {
	var where []string
	if v := strings.TrimSpace(f.Name); v != "" {
		where = append(where, fmt.Sprintf(`concat_ws(' ', first_name, last_name) ILIKE %s ESCAPE '\'`, args.add("%"+escapeLike(v)+"%")))
	}
	if v := strings.TrimSpace(f.Email); v != "" {
		where = append(where, fmt.Sprintf(`email ILIKE %s ESCAPE '\'`, args.add("%"+escapeLike(v)+"%")))
	}
	if len(where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(where, " AND ")
}

// ListCustomerGrid returns one page of the admin customer grid (PR-1997b).
func (r *CustomerRepo) ListCustomerGrid(ctx context.Context, f customer.CustomerGridFilter) ([]customer.Customer, error) {
	if f.Offset < 0 {
		return nil, fmt.Errorf("customer_repo: customer grid: negative offset")
	}
	if f.Limit <= 0 || f.Limit > maxGridLimit {
		return nil, fmt.Errorf("customer_repo: customer grid: limit must be 1..%d", maxGridLimit)
	}
	args := &gridArgs{}
	where := customerGridWhere(f, args)
	dir := " ASC"
	if f.Desc {
		dir = " DESC"
	}
	var order string
	switch f.Sort {
	case customer.SortStatus:
		order = "status" + dir
	case customer.SortEmailVerifiedAt:
		// Unverified (NULL) customers come first ascending, last descending.
		nulls := " NULLS FIRST"
		if f.Desc {
			nulls = " NULLS LAST"
		}
		order = "email_verified_at" + dir + nulls
	default:
		order = "created_at" + dir
	}
	q := `SELECT id, email, first_name, last_name, token_generation, email_verified_at, role, status, created_at, updated_at
		FROM customers` + where + " ORDER BY " + order + ", id" + dir +
		" LIMIT " + args.add(f.Limit) + " OFFSET " + args.add(f.Offset)
	rows, err := r.query(ctx, q, args.vals...)
	if err != nil {
		return nil, fmt.Errorf("customer_repo: customer grid: %w", err)
	}
	defer rows.Close()
	var out []customer.Customer
	for rows.Next() {
		c, err := scanCustomerList(rows)
		if err != nil {
			return nil, fmt.Errorf("customer_repo: customer grid: scan: %w", err)
		}
		out = append(out, *c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("customer_repo: customer grid: rows: %w", err)
	}
	return out, nil
}

// CountCustomerGrid counts the customers the filter matches.
func (r *CustomerRepo) CountCustomerGrid(ctx context.Context, f customer.CustomerGridFilter) (int, error) {
	args := &gridArgs{}
	var n int
	if err := r.queryRow(ctx, "SELECT COUNT(*) FROM customers"+customerGridWhere(f, args), args.vals...).Scan(&n); err != nil {
		return 0, fmt.Errorf("customer_repo: customer grid count: %w", err)
	}
	return n, nil
}

// CustomerBatchRepo writes the customer grid's batch change (PR-1997b).
type CustomerBatchRepo struct {
	db  *sql.DB
	now func() time.Time
}

// NewCustomerBatchRepo returns a CustomerBatchRepo backed by db.
func NewCustomerBatchRepo(db *sql.DB) (*CustomerBatchRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewCustomerBatchRepo: nil *sql.DB")
	}
	return &CustomerBatchRepo{db: db, now: time.Now}, nil
}

// WriteCustomerBatch locks the customers in id order, refuses unknown ids
// and admin-role accounts, then applies each change only where it differs:
// a status change (disabling also bumps the token generation, ending the
// customer's sessions), setting the verification date where it is empty, or
// clearing it. One transaction; any refusal writes nothing.
func (r *CustomerBatchRepo) WriteCustomerBatch(ctx context.Context, ids []string, changes customer.CustomerBatchChanges) (customer.CustomerBatchResult, error) {
	var res customer.CustomerBatchResult
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return res, fmt.Errorf("customer_batch_repo: begin: %w", err)
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `SELECT id, role FROM customers WHERE id = ANY($1::uuid[]) ORDER BY id FOR UPDATE`, ids)
	if err != nil {
		return res, fmt.Errorf("customer_batch_repo: lock: %w", err)
	}
	roles := make(map[string]customer.Role, len(ids))
	for rows.Next() {
		var id, role string
		if err := rows.Scan(&id, &role); err != nil {
			rows.Close()
			return res, fmt.Errorf("customer_batch_repo: scan: %w", err)
		}
		roles[id] = customer.Role(role)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return res, fmt.Errorf("customer_batch_repo: rows: %w", err)
	}
	rows.Close()

	var refused []customer.CustomerBatchRowError
	for _, id := range ids {
		role, ok := roles[id]
		switch {
		case !ok:
			refused = append(refused, customer.CustomerBatchRowError{CustomerID: id, Message: "customer not found"})
		case customer.IsAdminRole(role):
			refused = append(refused, customer.CustomerBatchRowError{CustomerID: id, Message: "admin accounts are changed under Admin users"})
		}
	}
	if len(refused) > 0 {
		return res, &customer.CustomerBatchRefusedError{Rows: refused}
	}

	now := r.now().UTC()
	changed := map[string]bool{}
	collect := func(op, q string, args ...interface{}) error {
		rs, err := tx.QueryContext(ctx, q, args...)
		if err != nil {
			return fmt.Errorf("customer_batch_repo: %s: %w", op, err)
		}
		defer rs.Close()
		for rs.Next() {
			var id string
			if err := rs.Scan(&id); err != nil {
				return fmt.Errorf("customer_batch_repo: %s: scan: %w", op, err)
			}
			changed[id] = true
		}
		return rs.Err()
	}
	if changes.Status != nil {
		if err := collect("status", `UPDATE customers SET status = $1,
			token_generation = token_generation + CASE WHEN $1 = 'disabled' THEN 1 ELSE 0 END,
			updated_at = $2
			WHERE id = ANY($3::uuid[]) AND status <> $1 RETURNING id`, string(*changes.Status), now, ids); err != nil {
			return res, err
		}
	}
	if changes.EmailVerified != nil {
		q := `UPDATE customers SET email_verified_at = $1, updated_at = $1
			WHERE id = ANY($2::uuid[]) AND email_verified_at IS NULL RETURNING id`
		args := []interface{}{now, ids}
		if !*changes.EmailVerified {
			q = `UPDATE customers SET email_verified_at = NULL, updated_at = $1
			WHERE id = ANY($2::uuid[]) AND email_verified_at IS NOT NULL RETURNING id`
		}
		if err := collect("verification", q, args...); err != nil {
			return res, err
		}
	}
	if err := tx.Commit(); err != nil {
		return res, fmt.Errorf("customer_batch_repo: commit: %w", err)
	}
	for _, id := range ids {
		if changed[id] {
			res.Changed = append(res.Changed, id)
		} else {
			res.Unchanged = append(res.Unchanged, id)
		}
	}
	return res, nil
}
