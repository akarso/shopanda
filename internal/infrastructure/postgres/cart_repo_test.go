package postgres_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

func mustNewCart(t *testing.T, currency string) cart.Cart {
	t.Helper()
	c, err := cart.NewCart(id.New(), currency)
	if err != nil {
		t.Fatalf("NewCart: %v", err)
	}
	return c
}

func TestCartRepo_SaveAndFindByID(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM cart_items")
		db.Exec("DELETE FROM carts")
	})

	repo, err := postgres.NewCartRepo(db)
	if err != nil {
		t.Fatalf("NewCartRepo: %v", err)
	}
	ctx := context.Background()

	c := mustNewCart(t, "EUR")
	price := shared.MustNewMoney(1500, "EUR")
	variantID := id.New()
	if err := c.AddItem(variantID, 2, price); err != nil {
		t.Fatalf("AddItem: %v", err)
	}

	if err := repo.Save(ctx, &c); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.FindByID(ctx, c.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got == nil {
		t.Fatal("FindByID returned nil")
	}
	if got.ID != c.ID {
		t.Errorf("ID = %q, want %q", got.ID, c.ID)
	}
	if got.Currency != "EUR" {
		t.Errorf("Currency = %q, want EUR", got.Currency)
	}
	if got.Status() != cart.CartStatusActive {
		t.Errorf("Status = %q, want active", got.Status())
	}
	if len(got.Items) != 1 {
		t.Fatalf("len(Items) = %d, want 1", len(got.Items))
	}
	if got.Items[0].VariantID != variantID {
		t.Errorf("Items[0].VariantID = %q, want %q", got.Items[0].VariantID, variantID)
	}
	if got.Items[0].Quantity != 2 {
		t.Errorf("Items[0].Quantity = %d, want 2", got.Items[0].Quantity)
	}
	if got.Items[0].UnitPrice.Amount() != 1500 {
		t.Errorf("Items[0].UnitPrice = %d, want 1500", got.Items[0].UnitPrice.Amount())
	}
}

func TestCartRepo_AssignmentRoundTrip(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM cart_items")
		db.Exec("DELETE FROM carts")
	})

	repo, err := postgres.NewCartRepo(db)
	if err != nil {
		t.Fatalf("NewCartRepo: %v", err)
	}
	ctx := context.Background()

	c := mustNewCart(t, "EUR")
	price := shared.MustNewMoney(1500, "EUR")
	variantID := id.New()
	if err := c.AddItem(variantID, 1, price); err != nil {
		t.Fatalf("AddItem: %v", err)
	}
	c.SetItemAssignment(variantID, " card-1 ", " order-1/var-card ", true)
	leafVariant := id.New()
	if err := c.AddItem(leafVariant, 1, price); err != nil {
		t.Fatalf("AddItem leaves: %v", err)
	}
	c.SetItemLeafAssignments(leafVariant, map[string]cart.LeafAssignment{
		"ticket-1": {Deferred: true},
		"ticket-2": {ParentUnitID: "order-2/var-card"},
	})

	if err := repo.Save(ctx, &c); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := repo.FindByID(ctx, c.ID)
	if err != nil || got == nil || len(got.Items) != 2 {
		t.Fatalf("FindByID: got=%v err=%v", got, err)
	}
	var kit, leaves cart.Item
	for _, item := range got.Items {
		switch item.VariantID {
		case variantID:
			kit = item
		case leafVariant:
			leaves = item
		}
	}
	if kit.AssignmentParent() != "card-1" || kit.AssignmentUnit() != "order-1/var-card" || !kit.AssignmentDeferred || len(kit.AssignmentLeaves) != 0 {
		t.Fatalf("kit assignment = %+v, want parent card-1 unit order-1/var-card deferred and no leaves", kit)
	}
	if leaves.AssignmentDeferred || leaves.AssignmentParent() != "" || leaves.AssignmentUnit() != "" {
		t.Fatalf("leaf line kept a kit stamp: %+v", leaves)
	}
	if !leaves.AssignmentLeaves["ticket-1"].Deferred || leaves.AssignmentLeaves["ticket-2"].ParentUnitID != "order-2/var-card" {
		t.Fatalf("leaves = %+v", leaves.AssignmentLeaves)
	}
}

func TestCartRepo_SaveAndFindByID_PersistsMergedGuestID(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM cart_items")
		db.Exec("DELETE FROM carts")
	})

	repo, err := postgres.NewCartRepo(db)
	if err != nil {
		t.Fatalf("NewCartRepo: %v", err)
	}
	ctx := context.Background()

	c := mustNewCart(t, "EUR")
	c.MergedGuestID = id.New()

	if err := repo.Save(ctx, &c); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.FindByID(ctx, c.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got == nil {
		t.Fatal("FindByID returned nil")
	}
	if got.MergedGuestID != c.MergedGuestID {
		t.Errorf("MergedGuestID = %q, want %q", got.MergedGuestID, c.MergedGuestID)
	}
}

func TestCartRepo_FindByID_NotFound(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)

	repo, err := postgres.NewCartRepo(db)
	if err != nil {
		t.Fatalf("NewCartRepo: %v", err)
	}
	got, err := repo.FindByID(context.Background(), id.New())
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got != nil {
		t.Error("expected nil for non-existent cart")
	}
}

func TestCartRepo_FindActiveByCustomerID(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM cart_items")
		db.Exec("DELETE FROM carts")
	})

	repo, err := postgres.NewCartRepo(db)
	if err != nil {
		t.Fatalf("NewCartRepo: %v", err)
	}
	ctx := context.Background()

	c := mustNewCart(t, "USD")
	customerID := id.New()
	if err := c.SetCustomerID(customerID); err != nil {
		t.Fatalf("SetCustomerID: %v", err)
	}

	if err := repo.Save(ctx, &c); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.FindActiveByCustomerID(ctx, customerID)
	if err != nil {
		t.Fatalf("FindActiveByCustomerID: %v", err)
	}
	if got == nil {
		t.Fatal("expected cart, got nil")
	}
	if got.ID != c.ID {
		t.Errorf("ID = %q, want %q", got.ID, c.ID)
	}
	if got.CustomerID != customerID {
		t.Errorf("CustomerID = %q, want %q", got.CustomerID, customerID)
	}
}

func TestCartRepo_FindActiveByCustomerID_NotFound(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)

	repo, err := postgres.NewCartRepo(db)
	if err != nil {
		t.Fatalf("NewCartRepo: %v", err)
	}
	got, err := repo.FindActiveByCustomerID(context.Background(), id.New())
	if err != nil {
		t.Fatalf("FindActiveByCustomerID: %v", err)
	}
	if got != nil {
		t.Error("expected nil for non-existent customer cart")
	}
}

func TestCartRepo_Save_UpdateItems(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM cart_items")
		db.Exec("DELETE FROM carts")
	})

	repo, err := postgres.NewCartRepo(db)
	if err != nil {
		t.Fatalf("NewCartRepo: %v", err)
	}
	ctx := context.Background()

	c := mustNewCart(t, "EUR")
	price := shared.MustNewMoney(1000, "EUR")
	if err := c.AddItem(id.New(), 1, price); err != nil {
		t.Fatalf("AddItem var-1: %v", err)
	}
	if err := repo.Save(ctx, &c); err != nil {
		t.Fatalf("Save 1: %v", err)
	}

	// Add another item and re-save.
	price2 := shared.MustNewMoney(2000, "EUR")
	if err := c.AddItem(id.New(), 3, price2); err != nil {
		t.Fatalf("AddItem var-2: %v", err)
	}
	if err := repo.Save(ctx, &c); err != nil {
		t.Fatalf("Save 2: %v", err)
	}

	got, err := repo.FindByID(ctx, c.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if len(got.Items) != 2 {
		t.Fatalf("len(Items) = %d, want 2", len(got.Items))
	}
}

func TestCartRepo_Save_EmptyCart(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM cart_items")
		db.Exec("DELETE FROM carts")
	})

	repo, err := postgres.NewCartRepo(db)
	if err != nil {
		t.Fatalf("NewCartRepo: %v", err)
	}
	ctx := context.Background()

	c := mustNewCart(t, "EUR")
	if err := repo.Save(ctx, &c); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.FindByID(ctx, c.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got == nil {
		t.Fatal("expected cart, got nil")
	}
	if len(got.Items) != 0 {
		t.Errorf("len(Items) = %d, want 0", len(got.Items))
	}
}

func TestCartRepo_Delete(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM cart_items")
		db.Exec("DELETE FROM carts")
	})

	repo, err := postgres.NewCartRepo(db)
	if err != nil {
		t.Fatalf("NewCartRepo: %v", err)
	}
	ctx := context.Background()

	c := mustNewCart(t, "EUR")
	price := shared.MustNewMoney(500, "EUR")
	if err := c.AddItem(id.New(), 1, price); err != nil {
		t.Fatalf("AddItem: %v", err)
	}
	if err := repo.Save(ctx, &c); err != nil {
		t.Fatalf("Save: %v", err)
	}

	if err := repo.Delete(ctx, c.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	got, err := repo.FindByID(ctx, c.ID)
	if err != nil {
		t.Fatalf("FindByID after delete: %v", err)
	}
	if got != nil {
		t.Error("expected nil after delete")
	}
}

func TestCartRepo_Save_Nil(t *testing.T) {
	db := testDB(t)
	repo, err := postgres.NewCartRepo(db)
	if err != nil {
		t.Fatalf("NewCartRepo: %v", err)
	}

	err = repo.Save(context.Background(), nil)
	if err == nil {
		t.Fatal("expected error for nil cart")
	}
}

func TestCartRepo_FindByID_EmptyID(t *testing.T) {
	db := testDB(t)
	repo, err := postgres.NewCartRepo(db)
	if err != nil {
		t.Fatalf("NewCartRepo: %v", err)
	}

	_, err = repo.FindByID(context.Background(), "")
	if err == nil {
		t.Fatal("expected error for empty id")
	}
}

func TestCartRepo_Delete_EmptyID(t *testing.T) {
	db := testDB(t)
	repo, err := postgres.NewCartRepo(db)
	if err != nil {
		t.Fatalf("NewCartRepo: %v", err)
	}

	err = repo.Delete(context.Background(), "")
	if err == nil {
		t.Fatal("expected error for empty id")
	}
}

func TestCartRepo_DeleteEmptyGuestIfUnchanged(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM cart_items")
		db.Exec("DELETE FROM carts")
	})

	repo, err := postgres.NewCartRepo(db)
	if err != nil {
		t.Fatalf("NewCartRepo: %v", err)
	}
	ctx := context.Background()

	empty := mustNewCart(t, "EUR")
	if err := repo.Save(ctx, &empty); err != nil {
		t.Fatalf("Save empty guest: %v", err)
	}
	got, err := repo.FindByID(ctx, empty.ID)
	if err != nil || got == nil {
		t.Fatalf("FindByID empty: %v %+v", err, got)
	}
	ok, err := repo.DeleteEmptyGuestIfUnchanged(ctx, empty.ID, got.Version)
	if err != nil {
		t.Fatalf("DeleteEmptyGuestIfUnchanged empty: %v", err)
	}
	if !ok {
		t.Fatal("empty guest cart must be deleted")
	}
	if again, _ := repo.FindByID(ctx, empty.ID); again != nil {
		t.Fatal("empty guest row must be gone")
	}

	withLine := mustNewCart(t, "EUR")
	if err := withLine.AddItem(id.New(), 1, shared.MustNewMoney(100, "EUR")); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, &withLine); err != nil {
		t.Fatalf("Save with line: %v", err)
	}
	lineGot, err := repo.FindByID(ctx, withLine.ID)
	if err != nil || lineGot == nil {
		t.Fatalf("FindByID line: %v %+v", err, lineGot)
	}
	ok, err = repo.DeleteEmptyGuestIfUnchanged(ctx, withLine.ID, lineGot.Version)
	if err != nil {
		t.Fatalf("DeleteEmptyGuestIfUnchanged with line: %v", err)
	}
	if ok {
		t.Fatal("cart with items must not be deleted")
	}
	if again, _ := repo.FindByID(ctx, withLine.ID); again == nil {
		t.Fatal("cart with items must remain")
	}

	customer := mustNewCart(t, "EUR")
	if err := customer.SetCustomerID(id.New()); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, &customer); err != nil {
		t.Fatalf("Save customer: %v", err)
	}
	custGot, err := repo.FindByID(ctx, customer.ID)
	if err != nil || custGot == nil {
		t.Fatalf("FindByID customer: %v %+v", err, custGot)
	}
	ok, err = repo.DeleteEmptyGuestIfUnchanged(ctx, customer.ID, custGot.Version)
	if err != nil {
		t.Fatalf("DeleteEmptyGuestIfUnchanged customer: %v", err)
	}
	if ok {
		t.Fatal("customer cart must not be deleted")
	}
	if again, _ := repo.FindByID(ctx, customer.ID); again == nil {
		t.Fatal("customer cart must remain")
	}

	stale := mustNewCart(t, "EUR")
	if err := repo.Save(ctx, &stale); err != nil {
		t.Fatalf("Save stale: %v", err)
	}
	staleGot, err := repo.FindByID(ctx, stale.ID)
	if err != nil || staleGot == nil {
		t.Fatalf("FindByID stale: %v %+v", err, staleGot)
	}
	ok, err = repo.DeleteEmptyGuestIfUnchanged(ctx, stale.ID, staleGot.Version+1)
	if err != nil {
		t.Fatalf("DeleteEmptyGuestIfUnchanged stale version: %v", err)
	}
	if ok {
		t.Fatal("stale version must not delete")
	}
	if again, _ := repo.FindByID(ctx, stale.ID); again == nil {
		t.Fatal("stale-version cart must remain")
	}
}

func TestCartRepo_Save_WithStatus(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM cart_items")
		db.Exec("DELETE FROM carts")
	})

	repo, err := postgres.NewCartRepo(db)
	if err != nil {
		t.Fatalf("NewCartRepo: %v", err)
	}
	ctx := context.Background()

	c := mustNewCart(t, "EUR")
	if err := c.Checkout(); err != nil {
		t.Fatalf("Checkout: %v", err)
	}
	if err := repo.Save(ctx, &c); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.FindByID(ctx, c.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.Status() != cart.CartStatusCheckedOut {
		t.Errorf("Status = %q, want checked_out", got.Status())
	}
}
