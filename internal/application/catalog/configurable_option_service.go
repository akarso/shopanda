package catalog

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

// txConfigurableOptionRepo is a repository that can bind to a transaction.
// WithTx lives on the postgres adapter only.
type txConfigurableOptionRepo interface {
	catalog.ConfigurableOptionRepository
	WithTx(tx *sql.Tx) catalog.ConfigurableOptionRepository
}

// ConfigurableOptionService stores shopper-facing choices on a configurable product.
// Replacing options does not create variants and does not change price or stock.
// Each replace mints new row ids. Callers identify an option by code.
type ConfigurableOptionService struct {
	products  catalog.ProductRepository
	options   catalog.ConfigurableOptionRepository
	bindings  catalog.ConfigurableVariantBindingRepository
	txStarter TxStarter
}

// NewConfigurableOptionService creates the service.
// txStarter is required so Replace can lock the product in the same
// transaction as the option write. Pass *sql.DB from process wiring.
// bindings is required so Replace cannot drop a bound option set by accident.
func NewConfigurableOptionService(products catalog.ProductRepository, options catalog.ConfigurableOptionRepository, bindings catalog.ConfigurableVariantBindingRepository, txStarter TxStarter) *ConfigurableOptionService {
	if products == nil {
		panic("catalog.NewConfigurableOptionService: nil products repository")
	}
	if options == nil {
		panic("catalog.NewConfigurableOptionService: nil options repository")
	}
	if bindings == nil {
		panic("catalog.NewConfigurableOptionService: nil bindings repository")
	}
	if txStarter == nil {
		panic("catalog.NewConfigurableOptionService: nil tx starter")
	}
	return &ConfigurableOptionService{products: products, options: options, bindings: bindings, txStarter: txStarter}
}

// WithVariantBindings replaces the binding repository Replace consults.
func (s *ConfigurableOptionService) WithVariantBindings(bindings catalog.ConfigurableVariantBindingRepository) *ConfigurableOptionService {
	if bindings == nil {
		panic("catalog.ConfigurableOptionService.WithVariantBindings: nil bindings repository")
	}
	s.bindings = bindings
	return s
}

// List returns the product's options. The product must be configurable.
// A non-active product is NotFound unless the context includes non-active
// products (catalog.WithOperatorProductReadScope).
func (s *ConfigurableOptionService) List(ctx context.Context, productID string) ([]catalog.ConfigurableOption, error) {
	productID = strings.TrimSpace(productID)
	if _, err := s.loadConfigurable(ctx, productID); err != nil {
		return nil, err
	}
	rows, err := s.options.ListByProductID(ctx, productID)
	if err != nil {
		return nil, fmt.Errorf("configurable options: list: %w", err)
	}
	if rows == nil {
		rows = []catalog.ConfigurableOption{}
	}
	return rows, nil
}

// Replace stores the full option set for a configurable product.
// An empty set clears the options. The product row is locked before the write.
func (s *ConfigurableOptionService) Replace(ctx context.Context, productID string, specs []catalog.ConfigurableOptionSpec) ([]catalog.ConfigurableOption, error) {
	productID = strings.TrimSpace(productID)
	prepared, err := catalog.PrepareConfigurableOptions(productID, specs)
	if err != nil {
		return nil, apperror.Validation(err.Error())
	}
	for i := range prepared {
		prepared[i].ID = id.New()
		for j := range prepared[i].Values {
			prepared[i].Values[j].ID = id.New()
			prepared[i].Values[j].OptionID = prepared[i].ID
		}
		if err := prepared[i].Validate(); err != nil {
			return nil, apperror.Validation(err.Error())
		}
	}

	tx, err := s.txStarter.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("configurable options: begin: %w", err)
	}
	defer tx.Rollback()

	products, ok := s.products.(txProductRepo)
	if !ok {
		return nil, fmt.Errorf("configurable options: product repository does not support transactions")
	}
	locker, ok := products.WithTx(tx).(lockingProductRepo)
	if !ok {
		return nil, fmt.Errorf("configurable options: product repository cannot lock rows")
	}
	typ, err := locker.LockForUpdate(ctx, productID)
	if err != nil {
		return nil, err
	}
	if typ != catalog.TypeConfigurable {
		return nil, apperror.Validation(fmt.Sprintf("only products with type %q can have configurable options", catalog.TypeConfigurable))
	}
	bindingRepo, ok := s.bindings.(txConfigurableBindingRepo)
	if !ok {
		return nil, fmt.Errorf("configurable options: binding repository does not support transactions")
	}
	existing, err := bindingRepo.WithTx(tx).ListByProductID(ctx, productID)
	if err != nil {
		return nil, fmt.Errorf("configurable options: list bindings: %w", err)
	}
	if err := catalog.RejectBoundOptionChange(existing, prepared); err != nil {
		return nil, apperror.Validation(err.Error())
	}

	optionRepo, ok := s.options.(txConfigurableOptionRepo)
	if !ok {
		return nil, fmt.Errorf("configurable options: option repository does not support transactions")
	}
	if err := optionRepo.WithTx(tx).Replace(ctx, productID, prepared); err != nil {
		return nil, fmt.Errorf("configurable options: replace: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("configurable options: commit: %w", err)
	}
	return prepared, nil
}

func (s *ConfigurableOptionService) loadConfigurable(ctx context.Context, productID string) (*catalog.Product, error) {
	if productID == "" {
		return nil, apperror.Validation("product id must not be empty")
	}
	product, err := s.products.FindByID(ctx, productID)
	if err != nil {
		return nil, fmt.Errorf("configurable options: find product: %w", err)
	}
	if product == nil {
		return nil, apperror.NotFound("product not found")
	}
	if product.Type != catalog.TypeConfigurable {
		return nil, apperror.Validation(fmt.Sprintf("only products with type %q can have configurable options", catalog.TypeConfigurable))
	}
	return product, nil
}
