package postgres_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	catalogApp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

func mustConfigurableVariantBindingRepo(t *testing.T, db *sql.DB) *postgres.ConfigurableVariantBindingRepo {
	t.Helper()
	repo, err := postgres.NewConfigurableVariantBindingRepo(db)
	if err != nil {
		t.Fatalf("NewConfigurableVariantBindingRepo: %v", err)
	}
	return repo
}

func TestConfigurableVariantBindingRepo_ReplaceRequiresTx(t *testing.T) {
	db, err := sql.Open("pgx", "postgres://invalid/invalid")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	repo := mustConfigurableVariantBindingRepo(t, db)
	err = repo.Replace(context.Background(), id.New(), nil)
	if err == nil || !strings.Contains(err.Error(), "transaction required") {
		t.Fatalf("Replace = %v", err)
	}
}

func TestConfigurableVariantBindingRepo_ReplaceListUniqueAndCascade(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	ctx := productRepoAdminCtx()
	productRepo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	variantRepo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	optionRepo := mustConfigurableOptionRepo(t, db)
	bindingRepo := mustConfigurableVariantBindingRepo(t, db)

	product := mustNewProduct(t, "Shirt", "shirt-"+id.New())
	product.Type = catalog.TypeConfigurable
	product.Status = catalog.StatusActive
	if err := productRepo.Create(ctx, &product); err != nil {
		t.Fatalf("create product: %v", err)
	}
	red := mustNewVariant(t, product.ID, "red-"+id.New())
	blue := mustNewVariant(t, product.ID, "blue-"+id.New())
	if err := variantRepo.Create(ctx, &red); err != nil {
		t.Fatalf("create red: %v", err)
	}
	if err := variantRepo.Create(ctx, &blue); err != nil {
		t.Fatalf("create blue: %v", err)
	}

	optionSvc := catalogApp.NewConfigurableOptionService(productRepo, optionRepo, bindingRepo, db)
	if _, err := optionSvc.Replace(ctx, product.ID, []catalog.ConfigurableOptionSpec{{
		Code: "color", Label: "Color",
		Values: []catalog.ConfigurableOptionValueSpec{{Code: "red", Label: "Red"}, {Code: "blue", Label: "Blue"}},
	}}); err != nil {
		t.Fatalf("options: %v", err)
	}

	bindingSvc := catalogApp.NewConfigurableVariantBindingService(productRepo, variantRepo, optionRepo, bindingRepo, db)
	if _, err := bindingSvc.Replace(ctx, product.ID, []catalog.ConfigurableVariantBinding{{
		VariantID:  red.ID,
		Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "red"}},
	}}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	got, err := bindingRepo.FindByProductIDAndCombinationKey(ctx, product.ID, "color=red")
	if err != nil || got != red.ID {
		t.Fatalf("find = %q %v", got, err)
	}
	listed, err := bindingRepo.ListByProductID(ctx, product.ID)
	if err != nil || len(listed) != 1 || listed[0].VariantID != red.ID {
		t.Fatalf("list = %+v %v", listed, err)
	}
	n, err := bindingRepo.CountByProductID(ctx, product.ID)
	if err != nil || n != 1 {
		t.Fatalf("count = %d %v", n, err)
	}
	other := mustNewProduct(t, "Hat", "hat-"+id.New())
	if err := productRepo.Create(ctx, &other); err != nil {
		t.Fatalf("create other: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE configurable_variant_bindings SET product_id = $1 WHERE variant_id = $2`, other.ID, red.ID); err == nil || !strings.Contains(err.Error(), "configurable_variant_bindings_variant_product_fkey") {
		t.Fatalf("mismatched product = %v", err)
	}

	if _, err := optionSvc.Replace(ctx, product.ID, []catalog.ConfigurableOptionSpec{{
		Code: "size", Label: "Size",
		Values: []catalog.ConfigurableOptionValueSpec{{Code: "m", Label: "M"}},
	}}); !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "remove variant bindings") {
		t.Fatalf("option replace = %v", err)
	}
	options, err := optionRepo.ListByProductID(ctx, product.ID)
	if err != nil || len(options) != 1 || options[0].Code != "color" {
		t.Fatalf("options after refuse = %+v %v", options, err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	err = bindingRepo.WithTx(tx).Replace(ctx, product.ID, []catalog.ConfigurableVariantBinding{
		{ProductID: product.ID, VariantID: red.ID, Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "red"}}},
		{ProductID: product.ID, VariantID: blue.ID, Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "red"}}},
	})
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("unique = %v", err)
	}
	if rbErr := tx.Rollback(); rbErr != nil {
		t.Fatalf("rollback: %v", rbErr)
	}
	n, err = bindingRepo.CountByProductID(ctx, product.ID)
	if err != nil || n != 1 {
		t.Fatalf("count after unique = %d %v", n, err)
	}

	if _, err := db.ExecContext(ctx, `UPDATE configurable_variant_bindings SET combination_key = 'color=blue' WHERE variant_id = $1`, red.ID); err != nil {
		t.Fatalf("corrupt key: %v", err)
	}
	if _, err := bindingRepo.ListByProductID(ctx, product.ID); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("corrupt list = %v", err)
	}
	if _, err := bindingRepo.FindByProductIDAndCombinationKey(ctx, product.ID, "color=blue"); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("corrupt find = %v", err)
	}

	if _, err := db.ExecContext(ctx, `DELETE FROM variants WHERE id = $1`, red.ID); err != nil {
		t.Fatalf("delete variant: %v", err)
	}
	n, err = bindingRepo.CountByProductID(ctx, product.ID)
	if err != nil || n != 0 {
		t.Fatalf("count after variant delete = %d %v", n, err)
	}

	if _, err := bindingSvc.Replace(ctx, product.ID, []catalog.ConfigurableVariantBinding{{
		VariantID:  blue.ID,
		Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "blue"}},
	}}); err != nil {
		t.Fatalf("rebind: %v", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM products WHERE id = $1`, product.ID); err != nil {
		t.Fatalf("delete product: %v", err)
	}
	n, err = bindingRepo.CountByProductID(ctx, product.ID)
	if err != nil || n != 0 {
		t.Fatalf("count after product delete = %d %v", n, err)
	}
}
