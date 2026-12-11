package postgres_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1996: returns filed on a guest order without a customer follow the order
// when it is claimed; other returns keep their customer.
func TestOrderRepo_LinkToCustomerByContactEmail_ReturnsFollowOrder(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	cleanup := func() {
		db.Exec("DELETE FROM order_return_items")
		db.Exec("DELETE FROM order_returns")
		db.Exec("DELETE FROM order_items")
		db.Exec("DELETE FROM orders")
	}
	cleanup()
	t.Cleanup(cleanup)

	repo, err := postgres.NewOrderRepo(db)
	if err != nil {
		t.Fatalf("NewOrderRepo: %v", err)
	}
	ctx := context.Background()

	claimed := mustNewGuestOrder(t, "guest@example.com", "EUR")
	other := mustNewGuestOrder(t, "other@example.com", "EUR")
	for _, o := range []*order.Order{&claimed, &other} {
		if err := repo.Save(ctx, o); err != nil {
			t.Fatalf("Save: %v", err)
		}
	}
	noCustomer := insertTestReturn(t, db, claimed.ID, "")
	otherReturn := insertTestReturn(t, db, other.ID, "")

	linked, err := repo.LinkToCustomerByContactEmail(ctx, "guest@example.com", "cust-77", claimed.UpdatedAt)
	if err != nil {
		t.Fatalf("LinkToCustomerByContactEmail: %v", err)
	}
	if linked != 1 {
		t.Fatalf("linked = %d, want 1", linked)
	}
	if got := returnCustomerID(t, db, noCustomer); got != "cust-77" {
		t.Errorf("return on claimed order customer_id = %q, want cust-77", got)
	}
	if got := returnCustomerID(t, db, otherReturn); got != "" {
		t.Errorf("return on unclaimed order customer_id = %q, want empty", got)
	}
}

// PR-1996: the single-order link moves the order's no-customer returns too.
func TestOrderRepo_LinkToCustomer_ReturnsFollowOrder(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	cleanup := func() {
		db.Exec("DELETE FROM order_return_items")
		db.Exec("DELETE FROM order_returns")
		db.Exec("DELETE FROM order_items")
		db.Exec("DELETE FROM orders")
	}
	cleanup()
	t.Cleanup(cleanup)

	repo, err := postgres.NewOrderRepo(db)
	if err != nil {
		t.Fatalf("NewOrderRepo: %v", err)
	}
	ctx := context.Background()

	o := mustNewGuestOrder(t, "guest@example.com", "EUR")
	if err := repo.Save(ctx, &o); err != nil {
		t.Fatalf("Save: %v", err)
	}
	ret := insertTestReturn(t, db, o.ID, "")
	if err := o.LinkToCustomer("cust-9"); err != nil {
		t.Fatalf("domain LinkToCustomer: %v", err)
	}
	if err := repo.LinkToCustomer(ctx, &o); err != nil {
		t.Fatalf("repo LinkToCustomer: %v", err)
	}
	if got := returnCustomerID(t, db, ret); got != "cust-9" {
		t.Errorf("return customer_id = %q, want cust-9", got)
	}
}

func insertTestReturn(t *testing.T, db *sql.DB, orderID, customerID string) string {
	t.Helper()
	rid := id.New()
	if _, err := db.Exec(`INSERT INTO order_returns (id, order_id, customer_id, reason, currency) VALUES ($1, $2, $3, 'damaged', 'EUR')`,
		rid, orderID, customerID); err != nil {
		t.Fatalf("insert return: %v", err)
	}
	return rid
}

func returnCustomerID(t *testing.T, db *sql.DB, returnID string) string {
	t.Helper()
	var got string
	if err := db.QueryRow(`SELECT customer_id FROM order_returns WHERE id = $1`, returnID).Scan(&got); err != nil {
		t.Fatalf("select return: %v", err)
	}
	return got
}
