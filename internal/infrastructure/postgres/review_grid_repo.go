package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	domainReview "github.com/akarso/shopanda/internal/domain/review"
)

var (
	_ domainReview.GridReader       = (*ReviewRepo)(nil)
	_ domainReview.ModerationWriter = (*ReviewModerationRepo)(nil)
)

const reviewGridFrom = ` FROM product_reviews r
	JOIN products p ON p.id = r.product_id
	JOIN customers c ON c.id = r.customer_id`

// reviewGridWhere is the filter clause and its arguments.
func reviewGridWhere(f domainReview.GridFilter, args *gridArgs) string {
	var where []string
	if f.ProductID != "" {
		where = append(where, "r.product_id = "+args.add(f.ProductID))
	}
	if f.Status != "" {
		where = append(where, "r.status = "+args.add(string(f.Status)))
	}
	if f.Rating != 0 {
		where = append(where, "r.rating = "+args.add(f.Rating))
	}
	if v := strings.TrimSpace(f.Product); v != "" {
		where = append(where, fmt.Sprintf(`p.name ILIKE %s ESCAPE '\'`, args.add("%"+escapeLike(v)+"%")))
	}
	if v := strings.TrimSpace(f.Author); v != "" {
		p := args.add("%" + escapeLike(v) + "%")
		clause := fmt.Sprintf(`concat_ws(' ', c.first_name, c.last_name) ILIKE %s ESCAPE '\'`, p)
		if f.AuthorEmail {
			clause = "(" + clause + fmt.Sprintf(` OR c.email ILIKE %s ESCAPE '\')`, p)
		}
		where = append(where, clause)
	}
	if len(where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(where, " AND ")
}

// ListReviewGrid returns one page of the admin review grid (PR-1918c).
func (r *ReviewRepo) ListReviewGrid(ctx context.Context, f domainReview.GridFilter) ([]domainReview.GridRow, error) {
	if f.Offset < 0 {
		return nil, fmt.Errorf("review_repo: review grid: negative offset")
	}
	if f.Limit <= 0 || f.Limit > maxGridLimit {
		return nil, fmt.Errorf("review_repo: review grid: limit must be 1..%d", maxGridLimit)
	}
	if f.Status != "" && !f.Status.IsValid() {
		return nil, fmt.Errorf("review_repo: review grid: invalid status %q", f.Status)
	}
	args := &gridArgs{}
	where := reviewGridWhere(f, args)
	dir := " ASC"
	if f.Desc {
		dir = " DESC"
	}
	order := "r.created_at" + dir
	if f.Sort == domainReview.SortRating {
		order = "r.rating" + dir + ", r.created_at" + dir
	}
	q := `SELECT ` + reviewCols + `, p.name, concat_ws(' ', c.first_name, c.last_name), c.email` +
		reviewGridFrom + where + " ORDER BY " + order + ", r.id" + dir +
		" LIMIT " + args.add(f.Limit) + " OFFSET " + args.add(f.Offset)
	rows, err := r.db.QueryContext(ctx, q, args.vals...)
	if err != nil {
		return nil, fmt.Errorf("review_repo: review grid: %w", err)
	}
	defer rows.Close()
	var out []domainReview.GridRow
	for rows.Next() {
		var row domainReview.GridRow
		var status string
		if err := rows.Scan(
			&row.ID, &row.ProductID, &row.CustomerID, &row.Rating, &row.Title, &row.Body,
			&status, &row.CreatedAt, &row.UpdatedAt,
			&row.ProductName, &row.AuthorName, &row.AuthorEmail,
		); err != nil {
			return nil, fmt.Errorf("review_repo: review grid: scan: %w", err)
		}
		if err := row.SetStatusFromDB(status); err != nil {
			return nil, fmt.Errorf("review_repo: review grid: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("review_repo: review grid: rows: %w", err)
	}
	return out, nil
}

// CountReviewGrid counts the reviews the filter matches.
func (r *ReviewRepo) CountReviewGrid(ctx context.Context, f domainReview.GridFilter) (int, error) {
	args := &gridArgs{}
	var n int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*)"+reviewGridFrom+reviewGridWhere(f, args), args.vals...).Scan(&n); err != nil {
		return 0, fmt.Errorf("review_repo: review grid count: %w", err)
	}
	return n, nil
}

// ReviewModerationRepo writes the review grid's batch approve or reject
// (PR-1918c).
type ReviewModerationRepo struct {
	db  *sql.DB
	now func() time.Time
}

// NewReviewModerationRepo returns a ReviewModerationRepo backed by db.
func NewReviewModerationRepo(db *sql.DB) (*ReviewModerationRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewReviewModerationRepo: nil *sql.DB")
	}
	return &ReviewModerationRepo{db: db, now: time.Now}, nil
}

// ModerateReviews locks the reviews in id order and puts each through the
// domain transition, so only pending reviews move; unknown or already
// moderated reviews refuse the whole batch. One transaction.
func (r *ReviewModerationRepo) ModerateReviews(ctx context.Context, ids []string, action domainReview.Moderation) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("review_moderation_repo: begin: %w", err)
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `SELECT `+reviewCols+` FROM product_reviews r WHERE r.id = ANY($1::uuid[]) ORDER BY r.id FOR UPDATE`, ids)
	if err != nil {
		return fmt.Errorf("review_moderation_repo: lock: %w", err)
	}
	found := make(map[string]*domainReview.Review, len(ids))
	for rows.Next() {
		rev, err := hydrateReview(rows)
		if err != nil {
			rows.Close()
			return fmt.Errorf("review_moderation_repo: scan: %w", err)
		}
		found[rev.ID] = rev
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("review_moderation_repo: rows: %w", err)
	}
	rows.Close()

	var refused []domainReview.ModerationRowError
	var target domainReview.Status
	for _, id := range ids {
		rev, ok := found[id]
		if !ok {
			refused = append(refused, domainReview.ModerationRowError{ReviewID: id, Message: "review not found"})
			continue
		}
		var err error
		if action == domainReview.ModerationReject {
			err = rev.Reject()
		} else {
			err = rev.Approve()
		}
		if err != nil {
			refused = append(refused, domainReview.ModerationRowError{ReviewID: id, Message: err.Error()})
			continue
		}
		target = rev.Status()
	}
	if len(refused) > 0 {
		return &domainReview.ModerationRefusedError{Rows: refused}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE product_reviews SET status = $2, updated_at = $3 WHERE id = ANY($1::uuid[])`,
		ids, string(target), r.now().UTC()); err != nil {
		return fmt.Errorf("review_moderation_repo: update: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("review_moderation_repo: commit: %w", err)
	}
	return nil
}
