package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	domainReview "github.com/akarso/shopanda/internal/domain/review"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

type reviewGridFixture struct {
	db   *sql.DB
	repo *postgres.ReviewRepo
	tag  string
}

func newReviewGridFixture(t *testing.T) *reviewGridFixture {
	t.Helper()
	db := testDB(t)
	ensureMigrations(t, db)
	repo, err := postgres.NewReviewRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	return &reviewGridFixture{db: db, repo: repo, tag: id.New()[:8]}
}

func (fx *reviewGridFixture) product(t *testing.T, name string) string {
	t.Helper()
	pid := id.New()
	if _, err := fx.db.Exec(`INSERT INTO products (id, name, slug) VALUES ($1, $2, $3)`, pid, name+" "+fx.tag, "rg-"+pid); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { fx.db.Exec(`DELETE FROM products WHERE id = $1`, pid) })
	return pid
}

func (fx *reviewGridFixture) customer(t *testing.T, email, first, last string) string {
	t.Helper()
	cid := id.New()
	if _, err := fx.db.Exec(`INSERT INTO customers (id, email, first_name, last_name) VALUES ($1, $2, $3, $4)`, cid, fx.tag+"-"+email, first, last); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { fx.db.Exec(`DELETE FROM customers WHERE id = $1`, cid) })
	return cid
}

func (fx *reviewGridFixture) review(t *testing.T, product, cust string, rating int, status string, created time.Time) string {
	t.Helper()
	rid := id.New()
	if _, err := fx.db.Exec(`INSERT INTO product_reviews (id, product_id, customer_id, rating, title, body, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 't', 'b', $5, $6, $6)`, rid, product, cust, rating, status, created); err != nil {
		t.Fatal(err)
	}
	return rid
}

// PR-1918c: product, author (email only when allowed), status and rating
// filters, both sorts both ways, stable ties, product and author on rows.
func TestReviewRepo_ReviewGrid(t *testing.T) {
	fx := newReviewGridFixture(t)
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mug := fx.product(t, "Blue Mug")
	tee := fx.product(t, "100% Tee")
	ada := fx.customer(t, "ada@example.com", "Ada", "Lovelace")
	bob := fx.customer(t, "bob@shop.test", "Bob", "")
	a := fx.review(t, mug, ada, 5, "pending", base)
	b := fx.review(t, mug, bob, 2, "approved", base.Add(time.Hour))
	c := fx.review(t, tee, ada, 2, "pending", base.Add(2*time.Hour))
	d := fx.review(t, tee, bob, 4, "rejected", base.Add(2*time.Hour))
	lo, hi := c, d // same created_at: the tie breaks by id
	if hi < lo {
		lo, hi = hi, lo
	}

	list := func(f domainReview.GridFilter) []string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 100
		}
		if f.Product == "" {
			f.Product = fx.tag
		}
		rows, err := fx.repo.ListReviewGrid(ctx, f)
		if err != nil {
			t.Fatalf("ListReviewGrid(%+v): %v", f, err)
		}
		n, err := fx.repo.CountReviewGrid(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		if f.Offset == 0 && n != len(rows) {
			t.Fatalf("Count(%+v) = %d, List = %d", f, n, len(rows))
		}
		var ids []string
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		return ids
	}
	eq := func(label string, got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s = %v, want %v", label, got, want)
			}
		}
	}

	eq("created asc", list(domainReview.GridFilter{}), a, b, lo, hi)
	eq("created desc", list(domainReview.GridFilter{Desc: true}), hi, lo, b, a)
	eq("rating asc", list(domainReview.GridFilter{Sort: domainReview.SortRating}), b, c, d, a)
	eq("rating desc", list(domainReview.GridFilter{Sort: domainReview.SortRating, Desc: true}), a, d, c, b)
	eq("page", list(domainReview.GridFilter{Offset: 1, Limit: 2}), b, lo)
	eq("product", list(domainReview.GridFilter{Product: "blue mug " + fx.tag}), a, b)
	eq("product %", list(domainReview.GridFilter{Product: "100% tee " + fx.tag}), lo, hi)
	eq("product_id", list(domainReview.GridFilter{ProductID: tee}), lo, hi)
	eq("product % is literal", list(domainReview.GridFilter{ProductID: tee, Product: "0%t"}))
	eq("author % is literal", list(domainReview.GridFilter{ProductID: mug, Author: "a%e"}))
	eq("status", list(domainReview.GridFilter{Status: domainReview.StatusPending}), a, c)
	eq("rating", list(domainReview.GridFilter{Rating: 2}), b, c)
	eq("author name", list(domainReview.GridFilter{Author: "ada love"}), a, c)
	eq("author email hidden", list(domainReview.GridFilter{Author: "shop.test"}))
	eq("author email", list(domainReview.GridFilter{Author: "SHOP.TEST", AuthorEmail: true}), b, d)
	eq("author name with email", list(domainReview.GridFilter{Author: "bob", AuthorEmail: true}), b, d)
	eq("combined", list(domainReview.GridFilter{ProductID: mug, Status: domainReview.StatusApproved, Rating: 2, Author: "bob"}), b)

	rows, err := fx.repo.ListReviewGrid(ctx, domainReview.GridFilter{ProductID: mug, Author: "ada", Limit: 10})
	if err != nil || len(rows) != 1 {
		t.Fatalf("row: %v %v", rows, err)
	}
	r := rows[0]
	if r.ID != a || r.ProductName != "Blue Mug "+fx.tag || r.AuthorName != "Ada Lovelace" || r.AuthorEmail != fx.tag+"-ada@example.com" ||
		r.Status() != domainReview.StatusPending || r.Rating != 5 || r.CustomerID != ada || !r.CreatedAt.Equal(base) {
		t.Fatalf("row = %+v", r)
	}

	for _, f := range []domainReview.GridFilter{{Limit: 0}, {Limit: 201}, {Limit: 1, Offset: -1}, {Limit: 1, Status: "gone"}} {
		if _, err := fx.repo.ListReviewGrid(ctx, f); err == nil {
			t.Errorf("%+v: want error", f)
		}
	}
	// PR-2152: admin grids page up to 200.
	if _, err := fx.repo.ListReviewGrid(ctx, domainReview.GridFilter{Limit: 200}); err != nil {
		t.Errorf("limit 200: %v", err)
	}
}

// PR-1918c: all or nothing; only pending reviews move.
func TestReviewModerationRepo_ModerateReviews(t *testing.T) {
	fx := newReviewGridFixture(t)
	ctx := context.Background()
	w, err := postgres.NewReviewModerationRepo(fx.db)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p := fx.product(t, "Lamp")
	c1 := fx.customer(t, "c1@x.test", "C", "One")
	c2 := fx.customer(t, "c2@x.test", "C", "Two")
	c3 := fx.customer(t, "c3@x.test", "C", "Three")
	a := fx.review(t, p, c1, 5, "pending", base)
	b := fx.review(t, p, c2, 3, "pending", base)
	done := fx.review(t, p, c3, 1, "approved", base)
	missing := id.New()
	status := func(rid string) (string, time.Time) {
		t.Helper()
		var s string
		var at time.Time
		if err := fx.db.QueryRow(`SELECT status, updated_at FROM product_reviews WHERE id = $1`, rid).Scan(&s, &at); err != nil {
			t.Fatal(err)
		}
		return s, at
	}

	err = w.ModerateReviews(ctx, []string{a, done, missing}, domainReview.ModerationReject)
	var refused *domainReview.ModerationRefusedError
	if !errors.As(err, &refused) || len(refused.Rows) != 2 ||
		refused.Rows[0] != (domainReview.ModerationRowError{ReviewID: done, Message: "review: can only reject a pending review"}) ||
		refused.Rows[1] != (domainReview.ModerationRowError{ReviewID: missing, Message: "review not found"}) {
		t.Fatalf("refusal = %v", err)
	}
	if s, at := status(a); s != "pending" || !at.Equal(base) {
		t.Fatalf("refused batch wrote: %s %v", s, at)
	}

	if err := w.ModerateReviews(ctx, []string{a, b}, domainReview.ModerationApprove); err != nil {
		t.Fatal(err)
	}
	for _, rid := range []string{a, b} {
		if s, at := status(rid); s != "approved" || !at.After(base) {
			t.Fatalf("%s: %s %v", rid, s, at)
		}
	}
	if s, _ := status(done); s != "approved" {
		t.Fatalf("untouched review: %s", s)
	}
	err = w.ModerateReviews(ctx, []string{a}, domainReview.ModerationApprove)
	if !errors.As(err, &refused) || refused.Rows[0].Message != "review: can only approve a pending review" {
		t.Fatalf("second approve = %v", err)
	}
}
