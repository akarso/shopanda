package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1982: a hold with a backorder floor may take stock below zero, down to
// the floor, and reports how many of its units were backordered.
func TestReservationRepo_Reserve_BackorderFloor(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM reservations")
		db.Exec("DELETE FROM stock")
	})
	ctx := context.Background()

	vid := seedVariant(t, db)
	stockRepo, err := postgres.NewStockRepo(db)
	if err != nil {
		t.Fatalf("NewStockRepo: %v", err)
	}
	seedStock(t, stockRepo, vid, 1)
	repo, err := postgres.NewReservationRepo(db)
	if err != nil {
		t.Fatalf("NewReservationRepo: %v", err)
	}

	res, _ := inventory.NewReservation(id.New(), vid, 3, time.Now().Add(15*time.Minute))
	res.Floor = -2
	if err := repo.Reserve(ctx, &res); err != nil {
		t.Fatalf("Reserve below zero: %v", err)
	}
	if res.Backordered != 2 {
		t.Fatalf("Backordered = %d, want 2", res.Backordered)
	}
	got, _ := stockRepo.GetStock(ctx, vid)
	if got.Quantity != -2 {
		t.Fatalf("stock = %d, want -2", got.Quantity)
	}

	over, _ := inventory.NewReservation(id.New(), vid, 1, time.Now().Add(15*time.Minute))
	over.Floor = -2
	if err := repo.Reserve(ctx, &over); !apperror.Is(err, apperror.CodeConflict) {
		t.Fatalf("Reserve past floor: got %v, want conflict", err)
	}

	if err := repo.Release(ctx, res.ID); err != nil {
		t.Fatalf("Release: %v", err)
	}
	got, _ = stockRepo.GetStock(ctx, vid)
	if got.Quantity != 1 {
		t.Fatalf("stock after release = %d, want 1", got.Quantity)
	}
}

// PR-1982: a variant without a stock row can still be backordered.
func TestReservationRepo_Reserve_BackorderWithoutStockRow(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM reservations")
		db.Exec("DELETE FROM stock")
	})
	ctx := context.Background()
	vid := seedVariant(t, db)
	repo, _ := postgres.NewReservationRepo(db)
	stockRepo, _ := postgres.NewStockRepo(db)

	refused, _ := inventory.NewReservation(id.New(), vid, 1, time.Now().Add(15*time.Minute))
	if err := repo.Reserve(ctx, &refused); !apperror.Is(err, apperror.CodeConflict) {
		t.Fatalf("Reserve without row, no floor: got %v, want conflict", err)
	}

	res, _ := inventory.NewReservation(id.New(), vid, 2, time.Now().Add(15*time.Minute))
	res.Floor = inventory.UnlimitedBackorderFloor
	if err := repo.Reserve(ctx, &res); err != nil {
		t.Fatalf("Reserve without row, unlimited: %v", err)
	}
	got, _ := stockRepo.GetStock(ctx, vid)
	if got.Quantity != -2 || res.Backordered != 2 {
		t.Fatalf("stock=%d backordered=%d, want -2 and 2", got.Quantity, res.Backordered)
	}
}
