package postgres_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

func mustConfigurableOptionRepo(t *testing.T, db *sql.DB) *postgres.ConfigurableOptionRepo {
	t.Helper()
	repo, err := postgres.NewConfigurableOptionRepo(db)
	if err != nil {
		t.Fatalf("NewConfigurableOptionRepo: %v", err)
	}
	return repo
}

// TestConfigurableOptionRepo_ReplaceRequiresTx checks the unbound guard only.
// It does not open a live database. The guard returns before any query.
func TestConfigurableOptionRepo_ReplaceRequiresTx(t *testing.T) {
	db, err := sql.Open("pgx", "postgres://invalid/invalid")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	repo := mustConfigurableOptionRepo(t, db)
	err = repo.Replace(context.Background(), id.New(), nil)
	if err == nil || !strings.Contains(err.Error(), "transaction required") {
		t.Fatalf("Replace = %v, want transaction required", err)
	}
}

func replaceConfigurableOptions(t *testing.T, db *sql.DB, repo *postgres.ConfigurableOptionRepo, ctx context.Context, productID string, options []catalog.ConfigurableOption) error {
	t.Helper()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	err = repo.WithTx(tx).Replace(ctx, productID, options)
	if err != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			t.Fatalf("rollback: %v (replace: %v)", rbErr, err)
		}
		return err
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return nil
}

func TestConfigurableOptionRepo_ReplaceListClearAndCascade(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	repo := mustConfigurableOptionRepo(t, db)
	productRepo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	ctx := productRepoAdminCtx()
	product := mustNewProduct(t, "Shirt", "shirt-"+id.New())
	product.Type = catalog.TypeConfigurable
	if err := productRepo.Create(ctx, &product); err != nil {
		t.Fatalf("create: %v", err)
	}

	optionID := id.New()
	firstValue := id.New()
	secondValue := id.New()
	sizeID := id.New()
	seed := []catalog.ConfigurableOption{
		{
			ID: optionID, ProductID: product.ID, Code: "color", Label: "Color", Position: 1,
			Values: []catalog.ConfigurableOptionValue{
				{ID: secondValue, OptionID: optionID, Code: "blue", Label: "Blue", Position: 1},
				{ID: firstValue, OptionID: optionID, Code: "red", Label: "Red", Position: 0},
			},
		},
		{
			ID: sizeID, ProductID: product.ID, Code: "size", Label: "Size", Position: 0,
			Values: []catalog.ConfigurableOptionValue{
				{ID: id.New(), OptionID: sizeID, Code: "m", Label: "M", Position: 0},
			},
		},
	}
	if err := replaceConfigurableOptions(t, db, repo, ctx, product.ID, seed); err != nil {
		t.Fatalf("replace: %v", err)
	}
	assertConfigurableSet(t, repo, ctx, product.ID, sizeID, optionID, firstValue, secondValue)

	dupA := id.New()
	dupB := id.New()
	err = replaceConfigurableOptions(t, db, repo, ctx, product.ID, []catalog.ConfigurableOption{
		{ID: dupA, ProductID: product.ID, Code: "color", Label: "Color", Position: 0, Values: []catalog.ConfigurableOptionValue{{ID: id.New(), OptionID: dupA, Code: "red", Label: "Red", Position: 0}}},
		{ID: dupB, ProductID: product.ID, Code: "color", Label: "Again", Position: 1, Values: []catalog.ConfigurableOptionValue{{ID: id.New(), OptionID: dupB, Code: "blue", Label: "Blue", Position: 0}}},
	})
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("duplicate code = %v", err)
	}
	assertConfigurableSet(t, repo, ctx, product.ID, sizeID, optionID, firstValue, secondValue)

	missing := id.New()
	err = replaceConfigurableOptions(t, db, repo, ctx, missing, []catalog.ConfigurableOption{{
		ID: id.New(), ProductID: missing, Code: "color", Label: "Color", Position: 0,
		Values: []catalog.ConfigurableOptionValue{{ID: id.New(), OptionID: id.New(), Code: "red", Label: "Red", Position: 0}},
	}})
	if !apperror.Is(err, apperror.CodeNotFound) || !strings.Contains(err.Error(), "product not found") {
		t.Fatalf("missing product = %v", err)
	}
	assertConfigurableSet(t, repo, ctx, product.ID, sizeID, optionID, firstValue, secondValue)

	badOption := id.New()
	err = replaceConfigurableOptions(t, db, repo, ctx, product.ID, []catalog.ConfigurableOption{{
		ID: id.New(), ProductID: product.ID, Code: "size", Label: "Size", Position: 0,
		Values: []catalog.ConfigurableOptionValue{{ID: id.New(), OptionID: badOption, Code: "m", Label: "M", Position: 0}},
	}})
	if !apperror.Is(err, apperror.CodeValidation) || strings.Contains(err.Error(), "product not found") {
		t.Fatalf("bad value fk = %v", err)
	}
	assertConfigurableSet(t, repo, ctx, product.ID, sizeID, optionID, firstValue, secondValue)

	if err := replaceConfigurableOptions(t, db, repo, ctx, product.ID, nil); err != nil {
		t.Fatalf("clear: %v", err)
	}
	listed, err := repo.ListByProductID(ctx, product.ID)
	if err != nil || len(listed) != 0 {
		t.Fatalf("after clear = %+v %v", listed, err)
	}

	orphan := id.New()
	if _, err := db.ExecContext(ctx, `INSERT INTO configurable_options (id, product_id, code, label, position) VALUES ($1, $2, 'color', 'Color', 0)`, orphan, product.ID); err != nil {
		t.Fatalf("orphan insert: %v", err)
	}
	listed, err = repo.ListByProductID(ctx, product.ID)
	if err != nil || len(listed) != 1 || listed[0].Code != "color" || len(listed[0].Values) != 0 {
		t.Fatalf("orphan list = %+v %v", listed, err)
	}
	n, err := repo.CountByProductID(ctx, product.ID)
	if err != nil || n != 1 {
		t.Fatalf("orphan count = %d %v", n, err)
	}

	if _, err := db.ExecContext(ctx, `DELETE FROM products WHERE id = $1`, product.ID); err != nil {
		t.Fatalf("delete product: %v", err)
	}
	n, err = repo.CountByProductID(ctx, product.ID)
	if err != nil || n != 0 {
		t.Fatalf("after cascade count = %d %v", n, err)
	}
}

func assertConfigurableSet(t *testing.T, repo *postgres.ConfigurableOptionRepo, ctx context.Context, productID, sizeID, optionID, redID, blueID string) {
	t.Helper()
	listed, err := repo.ListByProductID(ctx, productID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(listed) != 2 || listed[0].ID != sizeID || listed[0].Code != "size" || listed[1].ID != optionID || listed[1].Code != "color" {
		t.Fatalf("set = %+v", listed)
	}
	if len(listed[1].Values) != 2 || listed[1].Values[0].ID != redID || listed[1].Values[0].Code != "red" || listed[1].Values[1].ID != blueID || listed[1].Values[1].Code != "blue" {
		t.Fatalf("values = %+v", listed[1].Values)
	}
}
