package catalog

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// txConfigurableBindingRepo is a repository that can bind to a transaction.
// WithTx lives on the postgres adapter only.
type txConfigurableBindingRepo interface {
	catalog.ConfigurableVariantBindingRepository
	WithTx(tx *sql.Tx) catalog.ConfigurableVariantBindingRepository
}

// txVariantRepo binds variant reads to the product lock transaction.
type txVariantRepo interface {
	catalog.VariantRepository
	WithTx(tx *sql.Tx) catalog.VariantRepository
}

// ConfigurableVariantBindingService stores which variant a full option
// combination sells, and resolves a shopper's selection to that variant.
type ConfigurableVariantBindingService struct {
	products  catalog.ProductRepository
	variants  catalog.VariantRepository
	options   catalog.ConfigurableOptionRepository
	bindings  catalog.ConfigurableVariantBindingRepository
	txStarter TxStarter
}

// NewConfigurableVariantBindingService creates the service.
func NewConfigurableVariantBindingService(
	products catalog.ProductRepository,
	variants catalog.VariantRepository,
	options catalog.ConfigurableOptionRepository,
	bindings catalog.ConfigurableVariantBindingRepository,
	txStarter TxStarter,
) *ConfigurableVariantBindingService {
	if products == nil || variants == nil || options == nil || bindings == nil || txStarter == nil {
		panic("catalog.NewConfigurableVariantBindingService: nil dependency")
	}
	return &ConfigurableVariantBindingService{
		products: products, variants: variants, options: options, bindings: bindings, txStarter: txStarter,
	}
}

// List returns the product's variant bindings.
func (s *ConfigurableVariantBindingService) List(ctx context.Context, productID string) ([]catalog.ConfigurableVariantBinding, error) {
	productID = strings.TrimSpace(productID)
	if _, err := s.loadConfigurable(ctx, productID); err != nil {
		return nil, err
	}
	rows, err := s.bindings.ListByProductID(ctx, productID)
	if err != nil {
		return nil, fmt.Errorf("configurable bindings: list: %w", err)
	}
	if rows == nil {
		rows = []catalog.ConfigurableVariantBinding{}
	}
	return rows, nil
}

// Replace stores the full binding set. An empty set clears the bindings.
// Each binding must name one variant of this product and one value for
// every current option. Two variants cannot share a combination.
func (s *ConfigurableVariantBindingService) Replace(ctx context.Context, productID string, bindings []catalog.ConfigurableVariantBinding) ([]catalog.ConfigurableVariantBinding, error) {
	productID = strings.TrimSpace(productID)
	prepared := make([]catalog.ConfigurableVariantBinding, 0, len(bindings))
	seenVariant := map[string]struct{}{}
	seenKey := map[string]struct{}{}
	for _, binding := range bindings {
		variantID := strings.TrimSpace(binding.VariantID)
		if variantID == "" {
			return nil, apperror.Validation("variant id must not be empty")
		}
		if _, ok := seenVariant[variantID]; ok {
			return nil, apperror.Validation("variant " + variantID + " is repeated")
		}
		seenVariant[variantID] = struct{}{}
		key, err := catalog.CombinationKey(binding.Selections)
		if err != nil {
			return nil, apperror.Validation(err.Error())
		}
		if _, ok := seenKey[key]; ok {
			return nil, apperror.Validation("two variants cannot share a combination")
		}
		seenKey[key] = struct{}{}
		prepared = append(prepared, catalog.ConfigurableVariantBinding{
			ProductID:  productID,
			VariantID:  variantID,
			Selections: normalizeSelections(binding.Selections),
		})
	}

	tx, err := s.txStarter.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("configurable bindings: begin: %w", err)
	}
	defer tx.Rollback()

	products, ok := s.products.(txProductRepo)
	if !ok {
		return nil, fmt.Errorf("configurable bindings: product repository does not support transactions")
	}
	locker, ok := products.WithTx(tx).(lockingProductRepo)
	if !ok {
		return nil, fmt.Errorf("configurable bindings: product repository cannot lock rows")
	}
	typ, err := locker.LockForUpdate(ctx, productID)
	if err != nil {
		return nil, err
	}
	if typ != catalog.TypeConfigurable {
		return nil, apperror.Validation(fmt.Sprintf("only products with type %q can bind configurable variants", catalog.TypeConfigurable))
	}

	optionRepo, ok := s.options.(txConfigurableOptionRepo)
	if !ok {
		return nil, fmt.Errorf("configurable bindings: option repository does not support transactions")
	}
	options, err := optionRepo.WithTx(tx).ListByProductID(ctx, productID)
	if err != nil {
		return nil, fmt.Errorf("configurable bindings: list options: %w", err)
	}
	if len(prepared) > 0 && len(options) == 0 {
		return nil, apperror.Validation("define options before binding variants")
	}
	variantRepo, ok := s.variants.(txVariantRepo)
	if !ok {
		return nil, fmt.Errorf("configurable bindings: variant repository does not support transactions")
	}
	variants := variantRepo.WithTx(tx)
	for i := range prepared {
		variant, err := variants.FindByID(ctx, prepared[i].VariantID)
		if err != nil {
			return nil, fmt.Errorf("configurable bindings: find variant: %w", err)
		}
		if variant == nil || variant.ProductID != productID {
			return nil, apperror.Validation("variant does not belong to this product")
		}
		if err := catalog.ValidateBindingSelections(options, prepared[i].Selections); err != nil {
			return nil, apperror.Validation(err.Error())
		}
	}

	bindingRepo, ok := s.bindings.(txConfigurableBindingRepo)
	if !ok {
		return nil, fmt.Errorf("configurable bindings: repository does not support transactions")
	}
	if err := bindingRepo.WithTx(tx).Replace(ctx, productID, prepared); err != nil {
		return nil, fmt.Errorf("configurable bindings: replace: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("configurable bindings: commit: %w", err)
	}
	return prepared, nil
}

// Resolve returns the variant id for a full shopper selection.
// A missing combination is a validation error and is not guessed.
func (s *ConfigurableVariantBindingService) Resolve(ctx context.Context, productID string, selections []catalog.ConfigurableSelection) (string, error) {
	productID = strings.TrimSpace(productID)
	if _, err := s.loadConfigurable(ctx, productID); err != nil {
		return "", err
	}
	options, err := s.options.ListByProductID(ctx, productID)
	if err != nil {
		return "", fmt.Errorf("configurable bindings: list options: %w", err)
	}
	if err := catalog.ValidateBindingSelections(options, selections); err != nil {
		return "", apperror.Validation(err.Error())
	}
	want, err := catalog.CombinationKey(selections)
	if err != nil {
		return "", apperror.Validation(err.Error())
	}
	variantID, err := s.bindings.FindByProductIDAndCombinationKey(ctx, productID, want)
	if err != nil {
		return "", fmt.Errorf("configurable bindings: find combination: %w", err)
	}
	if variantID == "" {
		return "", apperror.Validation("that combination is not available")
	}
	return variantID, nil
}

func (s *ConfigurableVariantBindingService) loadConfigurable(ctx context.Context, productID string) (*catalog.Product, error) {
	if productID == "" {
		return nil, apperror.Validation("product id must not be empty")
	}
	product, err := s.products.FindByID(ctx, productID)
	if err != nil {
		return nil, fmt.Errorf("configurable bindings: find product: %w", err)
	}
	if product == nil {
		return nil, apperror.NotFound("product not found")
	}
	if product.Type != catalog.TypeConfigurable {
		return nil, apperror.Validation(fmt.Sprintf("only products with type %q can bind configurable variants", catalog.TypeConfigurable))
	}
	return product, nil
}

func normalizeSelections(in []catalog.ConfigurableSelection) []catalog.ConfigurableSelection {
	out := make([]catalog.ConfigurableSelection, len(in))
	for i, sel := range in {
		out[i] = catalog.ConfigurableSelection{
			OptionCode: strings.TrimSpace(sel.OptionCode),
			ValueCode:  strings.TrimSpace(sel.ValueCode),
		}
	}
	return out
}
