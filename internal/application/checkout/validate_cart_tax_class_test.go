package checkout_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	cartApp "github.com/akarso/shopanda/internal/application/cart"
	"github.com/akarso/shopanda/internal/application/checkout"
	appPricing "github.com/akarso/shopanda/internal/application/pricing"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

func TestValidateCartStep_SetsTaxClassesByProductType(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v-simple":       mustVariant(t, "v-simple", "prod-simple", "SKU-S"),
		"v-virtual":      mustVariant(t, "v-virtual", "prod-virtual", "SKU-V"),
		"v-downloadable": mustVariant(t, "v-downloadable", "prod-downloadable", "SKU-D"),
		"v-bundle":       mustVariant(t, "v-bundle", "prod-bundle", "SKU-B"),
	}}
	products := &mockProductRepo047{products: map[string]*catalog.Product{
		"prod-simple": {
			ID: "prod-simple", Status: catalog.StatusActive, Type: catalog.TypeSimple,
		},
		"prod-virtual": {
			ID: "prod-virtual", Status: catalog.StatusActive, Type: catalog.TypeVirtual,
		},
		"prod-downloadable": {
			ID: "prod-downloadable", Status: catalog.StatusActive, Type: catalog.TypeDownloadable,
		},
		"prod-bundle": {
			ID: "prod-bundle", Status: catalog.StatusActive, Type: catalog.TypeBundle,
		},
	}}
	step := newValidateCartStep(variants, products).
		WithDownloadableFiles(stubCheckoutDownloadableFileCount{n: 1})

	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v-simple", "v-virtual", "v-downloadable", "v-bundle")

	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}

	raw, ok := cctx.GetMeta("tax_classes")
	if !ok {
		t.Fatal("expected tax_classes meta")
	}
	classes, ok := raw.(map[string]string)
	if !ok {
		t.Fatalf("tax_classes type = %T", raw)
	}
	want := map[string]string{
		"v-simple":       tax.TaxClassStandard,
		"v-virtual":      tax.TaxClassStandard,
		"v-downloadable": tax.TaxClassDigital,
		"v-bundle":       tax.TaxClassStandard, // component list loaded and empty
	}
	for vid, class := range want {
		if got := classes[vid]; got != class {
			t.Errorf("tax_classes[%q] = %q, want %q", vid, got, class)
		}
	}
}

func TestValidateCartStep_DownloadableBundleTaxClass(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v-kit":            mustVariant(t, "v-kit", "kit", "SKU-K"),
		"v-mixed":          mustVariant(t, "v-mixed", "mixed", "SKU-M"),
		"v-exploded":       mustVariant(t, "v-exploded", "exploded", "SKU-E"),
		"v-exploded-mixed": mustVariant(t, "v-exploded-mixed", "exploded-mixed", "SKU-EM"),
	}}
	products := &mockProductRepo047{products: map[string]*catalog.Product{
		"kit":            {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle},
		"mixed":          {ID: "mixed", Status: catalog.StatusActive, Type: catalog.TypeBundle},
		"exploded":       {ID: "exploded", Status: catalog.StatusActive, Type: catalog.TypeBundle, ExplodeOrderLines: true},
		"exploded-mixed": {ID: "exploded-mixed", Status: catalog.StatusActive, Type: catalog.TypeBundle, ExplodeOrderLines: true},
		"file":           {ID: "file", Status: catalog.StatusActive, Type: catalog.TypeDownloadable},
		"shirt":          {ID: "shirt", Status: catalog.StatusActive, Type: catalog.TypeSimple},
	}}
	components := qtyComponentRepo{rows: []catalog.BundleComponent{
		{BundleProductID: "kit", ComponentProductID: "file", Quantity: 1, Required: true},
		{BundleProductID: "kit", ComponentProductID: "shirt", Quantity: 1, Required: false},
		{BundleProductID: "mixed", ComponentProductID: "file", Quantity: 1, Required: true},
		{BundleProductID: "mixed", ComponentProductID: "shirt", Quantity: 1, Required: true},
		{BundleProductID: "exploded", ComponentProductID: "file", Quantity: 1, Required: true},
		{BundleProductID: "exploded-mixed", ComponentProductID: "file", Quantity: 1, Required: true},
		{BundleProductID: "exploded-mixed", ComponentProductID: "shirt", Quantity: 1, Required: true},
	}}
	step := checkout.NewValidateCartStep(variants, products, components, cartApp.PermissiveStock()).
		WithDownloadableFiles(stubCheckoutDownloadableFileCount{n: 1})

	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v-kit", "v-mixed", "v-exploded", "v-exploded-mixed")
	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	classes := cctx.Meta["tax_classes"].(map[string]string)
	want := map[string]string{
		"v-kit":            tax.TaxClassDigital,
		"v-mixed":          tax.TaxClassStandard,
		"v-exploded":       tax.TaxClassDigital,
		"v-exploded-mixed": tax.TaxClassStandard,
	}
	for vid, class := range want {
		if got := classes[vid]; got != class {
			t.Errorf("tax_classes[%q] = %q, want %q", vid, got, class)
		}
	}
}

func TestValidateCartStep_UnexplodedBundleLoadsComponentProductsOnce(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v-kit": mustVariant(t, "v-kit", "kit", "SKU-K"),
	}}
	products := &countingProductRepo{mockProductRepo047: &mockProductRepo047{products: map[string]*catalog.Product{
		"kit":  {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle},
		"file": {ID: "file", Status: catalog.StatusActive, Type: catalog.TypeDownloadable},
	}}}
	components := qtyComponentRepo{rows: []catalog.BundleComponent{{
		BundleProductID: "kit", ComponentProductID: "file", Quantity: 1, Required: true,
	}}}
	step := checkout.NewValidateCartStep(variants, products, components, cartApp.PermissiveStock()).
		WithDownloadableFiles(stubCheckoutDownloadableFileCount{n: 1})
	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v-kit")
	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := cctx.Meta["tax_classes"].(map[string]string)["v-kit"]; got != tax.TaxClassDigital {
		t.Fatalf("tax class = %q", got)
	}
	if products.n["file"] != 1 {
		t.Fatalf("component FindByID calls = %d, want 1", products.n["file"])
	}
}

type countingProductRepo struct {
	*mockProductRepo047
	n map[string]int
}

func (r *countingProductRepo) FindByID(ctx context.Context, id string) (*catalog.Product, error) {
	if r.n == nil {
		r.n = map[string]int{}
	}
	r.n[id]++
	return r.mockProductRepo047.FindByID(ctx, id)
}

func TestValidateCartStep_MissingBundleComponentDoesNotUseStandard(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v-kit": mustVariant(t, "v-kit", "kit", "SKU-K"),
	}}
	products := &mockProductRepo047{
		missingNil: true,
		products: map[string]*catalog.Product{
			"kit": {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle},
		},
	}
	components := qtyComponentRepo{rows: []catalog.BundleComponent{{
		BundleProductID: "kit", ComponentProductID: "gone", Quantity: 1, Required: true,
	}}}
	step := checkout.NewValidateCartStep(variants, products, components, cartApp.PermissiveStock())
	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v-kit")
	err := step.Execute(context.Background(), cctx)
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("Execute = %v", err)
	}
	assertTaxClassNotStandard(t, cctx, "v-kit")
}

func TestValidateCartStep_ExplodedMissingBundleComponentDoesNotUseStandard(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v-kit": mustVariant(t, "v-kit", "kit", "SKU-K"),
	}}
	products := &mockProductRepo047{
		missingNil: true,
		products: map[string]*catalog.Product{
			"kit": {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle, ExplodeOrderLines: true},
		},
	}
	components := qtyComponentRepo{rows: []catalog.BundleComponent{{
		BundleProductID: "kit", ComponentProductID: "gone", Quantity: 1, Required: true,
	}}}
	step := checkout.NewValidateCartStep(variants, products, components, cartApp.PermissiveStock())
	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v-kit")
	err := step.Execute(context.Background(), cctx)
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("Execute = %v", err)
	}
	assertTaxClassNotStandard(t, cctx, "v-kit")
}

func TestValidateCartStep_InactiveBundleComponentDoesNotUseStandard(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v-kit": mustVariant(t, "v-kit", "kit", "SKU-K"),
	}}
	products := &mockProductRepo047{products: map[string]*catalog.Product{
		"kit":  {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle},
		"file": {ID: "file", Status: catalog.StatusDraft, Type: catalog.TypeDownloadable},
	}}
	components := qtyComponentRepo{rows: []catalog.BundleComponent{{
		BundleProductID: "kit", ComponentProductID: "file", Quantity: 1, Required: true,
	}}}
	step := checkout.NewValidateCartStep(variants, products, components, cartApp.PermissiveStock()).
		WithDownloadableFiles(stubCheckoutDownloadableFileCount{n: 1})
	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v-kit")
	err := step.Execute(context.Background(), cctx)
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "is not active") {
		t.Fatalf("Execute = %v", err)
	}
	assertTaxClassNotStandard(t, cctx, "v-kit")
}

func TestValidateCartStep_OnlyOptionalDownloadableDoesNotUseStandard(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v-kit": mustVariant(t, "v-kit", "kit", "SKU-K"),
	}}
	products := &mockProductRepo047{products: map[string]*catalog.Product{
		"kit":  {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle},
		"file": {ID: "file", Status: catalog.StatusActive, Type: catalog.TypeDownloadable},
	}}
	components := qtyComponentRepo{rows: []catalog.BundleComponent{{
		BundleProductID: "kit", ComponentProductID: "file", Quantity: 1, Required: false,
	}}}
	step := checkout.NewValidateCartStep(variants, products, components, cartApp.PermissiveStock()).
		WithDownloadableFiles(stubCheckoutDownloadableFileCount{n: 1})
	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v-kit")
	err := step.Execute(context.Background(), cctx)
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "optional downloadable") {
		t.Fatalf("Execute = %v", err)
	}
	assertTaxClassNotStandard(t, cctx, "v-kit")
}

func TestValidateCartStep_MissingOptionalComponentDoesNotUseStandard(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v-kit": mustVariant(t, "v-kit", "kit", "SKU-K"),
	}}
	products := &mockProductRepo047{
		missingNil: true,
		products: map[string]*catalog.Product{
			"kit": {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle},
		},
	}
	components := qtyComponentRepo{rows: []catalog.BundleComponent{{
		BundleProductID: "kit", ComponentProductID: "gone", Quantity: 1, Required: false,
	}}}
	step := checkout.NewValidateCartStep(variants, products, components, cartApp.PermissiveStock())
	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v-kit")
	err := step.Execute(context.Background(), cctx)
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("Execute = %v", err)
	}
	assertTaxClassNotStandard(t, cctx, "v-kit")
}

func TestValidateCartStep_NestedBundleComponentDoesNotUseStandard(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v-kit": mustVariant(t, "v-kit", "kit", "SKU-K"),
	}}
	products := &mockProductRepo047{products: map[string]*catalog.Product{
		"kit":   {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle},
		"child": {ID: "child", Status: catalog.StatusActive, Type: catalog.TypeBundle},
	}}
	components := qtyComponentRepo{rows: []catalog.BundleComponent{{
		BundleProductID: "kit", ComponentProductID: "child", Quantity: 1, Required: true,
	}}}
	step := checkout.NewValidateCartStep(variants, products, components, cartApp.PermissiveStock())
	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v-kit")
	err := step.Execute(context.Background(), cctx)
	if !apperror.Is(err, apperror.CodeValidation) || !errors.Is(err, catalog.ErrBundleTaxTypeNotLeaf) {
		t.Fatalf("Execute = %v", err)
	}
	assertTaxClassNotStandard(t, cctx, "v-kit")
}

func TestValidateCartStep_BundleComponentListErrorDoesNotUseStandard(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v-kit": mustVariant(t, "v-kit", "kit", "SKU-K"),
	}}
	products := &mockProductRepo047{products: map[string]*catalog.Product{
		"kit": {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle},
	}}
	step := checkout.NewValidateCartStep(variants, products, taxListErrComponents{err: errors.New("list down")}, cartApp.PermissiveStock())
	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v-kit")
	err := step.Execute(context.Background(), cctx)
	if err == nil || apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("Execute = %v, want list error", err)
	}
	assertTaxClassNotStandard(t, cctx, "v-kit")
}

func TestValidateCartStep_GroupedAndConfigurableSkipComponentLoad(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v-grouped":      mustVariant(t, "v-grouped", "grouped", "SKU-G"),
		"v-configurable": mustVariant(t, "v-configurable", "configurable", "SKU-C"),
	}}
	products := &mockProductRepo047{products: map[string]*catalog.Product{
		"grouped":      {ID: "grouped", Status: catalog.StatusActive, Type: catalog.TypeGrouped},
		"configurable": {ID: "configurable", Status: catalog.StatusActive, Type: catalog.TypeConfigurable},
	}}

	grouped := &taxCountComponents{}
	groupedStep := checkout.NewValidateCartStep(variants, products, grouped, cartApp.PermissiveStock())
	groupedCtx := checkout.NewContext("cart-1", "cust-1", "EUR")
	groupedCtx.Cart = cartWithItems(t, "cust-1", "v-grouped")
	err := groupedStep.Execute(context.Background(), groupedCtx)
	if err == nil || !strings.Contains(err.Error(), "only 0 available") {
		t.Fatalf("grouped Execute = %v", err)
	}
	if grouped.n != 0 {
		t.Fatalf("grouped ListByBundleID calls = %d, want 0", grouped.n)
	}
	assertTaxClassNotStandard(t, groupedCtx, "v-grouped")

	configurable := &taxCountComponents{}
	step := checkout.NewValidateCartStep(variants, products, configurable, cartApp.PermissiveStock())
	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v-configurable")
	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("configurable Execute: %v", err)
	}
	if configurable.n != 0 {
		t.Fatalf("configurable ListByBundleID calls = %d, want 0", configurable.n)
	}
	if got := cctx.Meta["tax_classes"].(map[string]string)["v-configurable"]; got != tax.TaxClassStandard {
		t.Fatalf("configurable tax class = %q", got)
	}
}

func assertTaxClassNotStandard(t *testing.T, cctx *checkout.Context, variantID string) {
	t.Helper()
	raw, ok := cctx.GetMeta("tax_classes")
	if !ok {
		return
	}
	classes, ok := raw.(map[string]string)
	if !ok {
		t.Fatalf("tax_classes has type %T, want map[string]string or absent", raw)
	}
	if classes[variantID] == tax.TaxClassStandard {
		t.Fatalf("tax_classes[%s] = standard", variantID)
	}
}

type taxListErrComponents struct{ err error }

func (c taxListErrComponents) ListByBundleID(context.Context, string) ([]catalog.BundleComponent, error) {
	return nil, c.err
}
func (taxListErrComponents) CountByBundleID(context.Context, string) (int, error) { return 0, nil }
func (taxListErrComponents) CountByComponentID(context.Context, string) (int, error) {
	return 0, nil
}
func (taxListErrComponents) Upsert(context.Context, *catalog.BundleComponent) error { return nil }
func (taxListErrComponents) Remove(context.Context, string, string) error           { return nil }

type taxCountComponents struct{ n int }

func (c *taxCountComponents) ListByBundleID(context.Context, string) ([]catalog.BundleComponent, error) {
	c.n++
	return []catalog.BundleComponent{}, nil
}
func (taxCountComponents) CountByBundleID(context.Context, string) (int, error) { return 0, nil }
func (taxCountComponents) CountByComponentID(context.Context, string) (int, error) {
	return 0, nil
}
func (taxCountComponents) Upsert(context.Context, *catalog.BundleComponent) error { return nil }
func (taxCountComponents) Remove(context.Context, string, string) error           { return nil }

func TestValidateCartStep_TaxClassesPreservesExistingKeys(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v1": mustVariant(t, "v1", "prod-1", "SKU-1"),
		"v2": mustVariant(t, "v2", "prod-2", "SKU-2"),
	}}
	products := &mockProductRepo047{products: map[string]*catalog.Product{
		"prod-1": {ID: "prod-1", Status: catalog.StatusActive, Type: catalog.TypeSimple},
		"prod-2": {ID: "prod-2", Status: catalog.StatusActive, Type: catalog.TypeDownloadable},
	}}
	step := newValidateCartStep(variants, products).
		WithDownloadableFiles(stubCheckoutDownloadableFileCount{n: 1})

	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v1", "v2")
	cctx.SetMeta("tax_classes", map[string]string{"v1": tax.TaxClassReduced})

	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}

	classes := cctx.Meta["tax_classes"].(map[string]string)
	if classes["v1"] != tax.TaxClassReduced {
		t.Errorf("v1 = %q, want reduced (pre-set preserved)", classes["v1"])
	}
	if classes["v2"] != tax.TaxClassDigital {
		t.Errorf("v2 = %q, want digital (filled for missing)", classes["v2"])
	}
}

func TestValidateCartStep_TaxClassesRejectsWrongTypedMap(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v1": mustVariant(t, "v1", "prod-1", "SKU-1"),
	}}
	products := &mockProductRepo047{products: map[string]*catalog.Product{
		"prod-1": {ID: "prod-1", Status: catalog.StatusActive, Type: catalog.TypeSimple},
	}}
	step := newValidateCartStep(variants, products)

	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v1")
	cctx.SetMeta("tax_classes", []string{"bogus"})

	err := step.Execute(context.Background(), cctx)
	if err == nil {
		t.Fatal("expected error for wrong-typed tax_classes")
	}
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("want validation error, got %v", err)
	}
}

func TestValidateThenRecalculate_AppliesDigitalRate(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v-dig": mustVariant(t, "v-dig", "prod-dig", "SKU-D"),
	}}
	products := &mockProductRepo047{products: map[string]*catalog.Product{
		"prod-dig": {ID: "prod-dig", Status: catalog.StatusActive, Type: catalog.TypeDownloadable},
	}}
	validate := newValidateCartStep(variants, products).
		WithDownloadableFiles(stubCheckoutDownloadableFileCount{n: 1})

	repo := &checkoutTaxRateRepo{rates: map[string]*tax.TaxRate{
		"FR:digital:": {ID: "r1", Country: "FR", Class: tax.TaxClassDigital, Rate: 2000},
	}}
	pipeline := pricing.NewPipeline(
		appPricing.NewTaxStep(appPricing.NewRateTableTaxCalculator(repo, "standard")),
		pricing.NewFinalizeStep(),
	)
	recalc := checkout.NewRecalculatePricingStep(pipeline)

	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v-dig")
	cctx.Cart.Items[0].UnitPrice = shared.MustNewMoney(10000, "EUR")
	cctx.SetMeta("tax_country", "FR")
	cctx.SetMeta("tax_mode", string(tax.ModeExclusive))

	if err := validate.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("validate: %v", err)
	}
	classes := cctx.Meta["tax_classes"].(map[string]string)
	if classes["v-dig"] != tax.TaxClassDigital {
		t.Fatalf("tax_classes[v-dig] = %q, want digital", classes["v-dig"])
	}

	if err := recalc.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("recalculate: %v", err)
	}
	raw, ok := cctx.GetMeta("pricing")
	if !ok {
		t.Fatal("expected pricing meta")
	}
	pctx := raw.(*pricing.PricingContext)
	if pctx.TaxTotal.Amount() != 2000 {
		t.Errorf("TaxTotal = %d, want 2000 (20%% digital FR)", pctx.TaxTotal.Amount())
	}
	if got := pctx.Items[0].Adjustments[0].Code; got != "tax.FR.digital" {
		t.Errorf("adjustment code = %q, want tax.FR.digital", got)
	}
}

func TestValidateThenRecalculate_ExplodedDownloadableBundleUsesDigitalRate(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v-exploded": mustVariant(t, "v-exploded", "exploded", "SKU-E"),
	}}
	products := &mockProductRepo047{products: map[string]*catalog.Product{
		"exploded": {ID: "exploded", Status: catalog.StatusActive, Type: catalog.TypeBundle, ExplodeOrderLines: true},
		"file":     {ID: "file", Status: catalog.StatusActive, Type: catalog.TypeDownloadable},
	}}
	components := qtyComponentRepo{rows: []catalog.BundleComponent{{
		BundleProductID: "exploded", ComponentProductID: "file", Quantity: 1, Required: true,
	}}}
	validate := checkout.NewValidateCartStep(variants, products, components, cartApp.PermissiveStock()).
		WithDownloadableFiles(stubCheckoutDownloadableFileCount{n: 1})

	repo := &checkoutTaxRateRepo{rates: map[string]*tax.TaxRate{
		"FR:digital:":  {ID: "r-digital", Country: "FR", Class: tax.TaxClassDigital, Rate: 2000},
		"FR:standard:": {ID: "r-standard", Country: "FR", Class: tax.TaxClassStandard, Rate: 1900},
	}}
	pipeline := pricing.NewPipeline(
		appPricing.NewTaxStep(appPricing.NewRateTableTaxCalculator(repo, "standard")),
		pricing.NewFinalizeStep(),
	)
	recalc := checkout.NewRecalculatePricingStep(pipeline)

	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v-exploded")
	cctx.Cart.Items[0].UnitPrice = shared.MustNewMoney(10000, "EUR")
	cctx.SetMeta("tax_country", "FR")
	cctx.SetMeta("tax_mode", string(tax.ModeExclusive))

	if err := validate.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if got := cctx.Meta["tax_classes"].(map[string]string)["v-exploded"]; got != tax.TaxClassDigital {
		t.Fatalf("tax class = %q, want digital", got)
	}
	if err := recalc.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("recalculate: %v", err)
	}
	raw, ok := cctx.GetMeta("pricing")
	if !ok {
		t.Fatal("expected pricing meta")
	}
	pctx := raw.(*pricing.PricingContext)
	if pctx.TaxTotal.Amount() != 2000 {
		t.Errorf("TaxTotal = %d, want 2000 (20%% digital FR, not 19%% standard)", pctx.TaxTotal.Amount())
	}
	if got := pctx.Items[0].Adjustments[0].Code; got != "tax.FR.digital" {
		t.Errorf("adjustment code = %q, want tax.FR.digital", got)
	}
}

func TestValidateThenRecalculate_DigitalMissingDestinationRate_FailsClosed(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v-dig": mustVariant(t, "v-dig", "prod-dig", "SKU-D"),
	}}
	products := &mockProductRepo047{products: map[string]*catalog.Product{
		"prod-dig": {ID: "prod-dig", Status: catalog.StatusActive, Type: catalog.TypeDownloadable},
	}}
	validate := newValidateCartStep(variants, products).
		WithDownloadableFiles(stubCheckoutDownloadableFileCount{n: 1})

	repo := &checkoutTaxRateRepo{rates: map[string]*tax.TaxRate{
		"DE:digital:": {ID: "r1", Country: "DE", Class: tax.TaxClassDigital, Rate: 1900},
	}}
	pipeline := pricing.NewPipeline(
		appPricing.NewTaxStep(appPricing.NewRateTableTaxCalculator(repo, "standard")),
		pricing.NewFinalizeStep(),
	)
	recalc := checkout.NewRecalculatePricingStep(pipeline)

	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v-dig")
	cctx.Cart.Items[0].UnitPrice = shared.MustNewMoney(10000, "EUR")
	cctx.SetMeta("tax_country", "FR")
	cctx.SetMeta("tax_mode", string(tax.ModeExclusive))

	if err := validate.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("validate: %v", err)
	}
	err := recalc.Execute(context.Background(), cctx)
	if err == nil {
		t.Fatal("expected recalculate to fail closed when FR digital rate missing")
	}
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("want wrapped validation error (not 0%% VAT), got %v", err)
	}
}

type checkoutTaxRateRepo struct {
	rates map[string]*tax.TaxRate
}

func (m *checkoutTaxRateRepo) FindByCountryClassAndStore(_ context.Context, country, class, storeID string) (*tax.TaxRate, error) {
	return m.rates[country+":"+class+":"+storeID], nil
}
func (m *checkoutTaxRateRepo) ListByCountry(_ context.Context, _ string) ([]tax.TaxRate, error) {
	return nil, nil
}
func (m *checkoutTaxRateRepo) ListByClass(_ context.Context, _ string) ([]tax.TaxRate, error) {
	return nil, nil
}
func (m *checkoutTaxRateRepo) Upsert(_ context.Context, _ *tax.TaxRate) error { return nil }
func (m *checkoutTaxRateRepo) CreateIfNotExists(_ context.Context, _ *tax.TaxRate) (bool, error) {
	return false, nil
}
func (m *checkoutTaxRateRepo) Delete(_ context.Context, _ string) error { return nil }

func mustVariant(t *testing.T, id, productID, sku string) *catalog.Variant {
	t.Helper()
	v, err := catalog.NewVariant(id, productID, sku)
	if err != nil {
		t.Fatalf("NewVariant: %v", err)
	}
	return &v
}

type taxClassConfig map[string]interface{}

func (m taxClassConfig) Get(_ context.Context, key string) (interface{}, error) {
	return m[key], nil
}

// PR-1913c: the store's default tax class replaces standard; digital stays.
func TestValidateCartStep_UsesStoreDefaultTaxClass(t *testing.T) {
	variants := &mockVariantRepo{variants: map[string]*catalog.Variant{
		"v-simple":       mustVariant(t, "v-simple", "prod-simple", "SKU-S"),
		"v-downloadable": mustVariant(t, "v-downloadable", "prod-downloadable", "SKU-D"),
	}}
	products := &mockProductRepo047{products: map[string]*catalog.Product{
		"prod-simple":       {ID: "prod-simple", Status: catalog.StatusActive, Type: catalog.TypeSimple},
		"prod-downloadable": {ID: "prod-downloadable", Status: catalog.StatusActive, Type: catalog.TypeDownloadable},
	}}
	step := newValidateCartStep(variants, products).
		WithDownloadableFiles(stubCheckoutDownloadableFileCount{n: 1}).
		WithTaxClassConfig(taxClassConfig{
			"tax.default_class":                  "zero",
			"store::store-pl::tax.default_class": "reduced",
		})

	cctx := checkout.NewContext("cart-1", "cust-1", "PLN")
	cctx.Cart = cartWithItems(t, "cust-1", "v-simple", "v-downloadable")
	ctx := store.WithStore(context.Background(), &store.Store{ID: "store-pl", Country: "PL"})
	if err := step.Execute(ctx, cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	raw, _ := cctx.GetMeta("tax_classes")
	classes := raw.(map[string]string)
	if classes["v-simple"] != tax.TaxClassReduced || classes["v-downloadable"] != tax.TaxClassDigital {
		t.Fatalf("tax_classes = %v, want simple=reduced (store override), downloadable=digital", classes)
	}
}
