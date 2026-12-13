package catalog

import (
	"context"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// RelatedProductsShown is the most upsells or cross-sells one block shows.
const RelatedProductsShown = 8

// RelatedProductLister loads products by id (missing or, outside operator
// scope, non-active ids are omitted). The postgres product repository
// implements it.
type RelatedProductLister interface {
	ListByIDs(ctx context.Context, ids []string) (map[string]*catalog.Product, error)
}

// ProductRelations manages merchant-picked upsells and cross-sells (PR-1980)
// and reads them for the storefront with the shop switches and catalog
// visibility applied.
type ProductRelations struct {
	repo     catalog.ProductRelationRepository
	products RelatedProductLister
	config   ConfigGetter
	facts    catalog.VisibilityFactsSource
	opts     catalog.VisibilityOptions
}

// NewProductRelations creates the service. A nil config means both switches on.
func NewProductRelations(repo catalog.ProductRelationRepository, products RelatedProductLister, config ConfigGetter) *ProductRelations {
	if repo == nil || products == nil {
		panic("catalog.NewProductRelations: nil repository")
	}
	return &ProductRelations{repo: repo, products: products, config: config}
}

// WithVisibility applies the catalog visibility gates on storefront reads.
func (s *ProductRelations) WithVisibility(facts catalog.VisibilityFactsSource, opts catalog.VisibilityOptions) *ProductRelations {
	s.facts = facts
	s.opts = opts
	return s
}

// Replace sets the ordered list of kind for productID. The product and every
// related product must exist (any status).
func (s *ProductRelations) Replace(ctx context.Context, productID string, kind catalog.RelationKind, relatedIDs []string) error {
	if !kind.IsValid() {
		return apperror.Validation("invalid relation kind")
	}
	ids, err := catalog.NormalizeRelatedIDs(productID, relatedIDs)
	if err != nil {
		return err
	}
	opCtx := catalog.WithOperatorProductReadScope(ctx)
	found, err := s.products.ListByIDs(opCtx, append([]string{productID}, ids...))
	if err != nil {
		return fmt.Errorf("product relations: load products: %w", err)
	}
	if found[productID] == nil {
		return apperror.NotFound("product not found")
	}
	for _, id := range ids {
		if found[id] == nil {
			return apperror.NotFound("related product not found: " + id)
		}
	}
	return s.repo.ReplaceRelated(ctx, productID, kind, ids)
}

// List returns the related products of kind for the admin, in order, any status.
func (s *ProductRelations) List(ctx context.Context, productID string, kind catalog.RelationKind) ([]catalog.Product, error) {
	if !kind.IsValid() {
		return nil, apperror.Validation("invalid relation kind")
	}
	ids, err := s.repo.ListRelated(ctx, productID, kind)
	if err != nil {
		return nil, err
	}
	return s.load(catalog.WithOperatorProductReadScope(ctx), ids)
}

// UpsellsEnabled reports the upsell switch.
func (s *ProductRelations) UpsellsEnabled(ctx context.Context) (bool, error) {
	return RecommendationSwitchOn(ctx, s.config, ConfigKeyUpsellEnabled)
}

// CrossSellsEnabled reports the cross-sell switch.
func (s *ProductRelations) CrossSellsEnabled(ctx context.Context) (bool, error) {
	return RecommendationSwitchOn(ctx, s.config, ConfigKeyCrossSellEnabled)
}

// Upsells returns the shown upsells of productID: in the merchant's order,
// visible in the catalog and purchasable, at most RelatedProductsShown.
// Empty when the switch is off.
func (s *ProductRelations) Upsells(ctx context.Context, productID string) ([]catalog.Product, error) {
	on, err := s.UpsellsEnabled(ctx)
	if err != nil || !on {
		return nil, err
	}
	ids, err := s.repo.ListRelated(ctx, productID, catalog.RelationUpsell)
	if err != nil {
		return nil, err
	}
	return s.shown(ctx, ids)
}

// CrossSells returns the shown cross-sells for products in a cart, given in
// cart order: each product's list in turn, repeats and products already in
// the cart left out, visible and purchasable, at most RelatedProductsShown.
// Empty when the switch is off.
func (s *ProductRelations) CrossSells(ctx context.Context, cartProductIDs []string) ([]catalog.Product, error) {
	on, err := s.CrossSellsEnabled(ctx)
	if err != nil || !on || len(cartProductIDs) == 0 {
		return nil, err
	}
	byProduct, err := s.repo.ListRelatedForProducts(ctx, cartProductIDs, catalog.RelationCrossSell)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(cartProductIDs))
	for _, id := range cartProductIDs {
		seen[id] = true
	}
	var ids []string
	for _, owner := range cartProductIDs {
		for _, id := range byProduct[owner] {
			if seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return s.shown(ctx, ids)
}

func (s *ProductRelations) shown(ctx context.Context, ids []string) ([]catalog.Product, error) {
	products, err := s.load(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, surface := range []catalog.VisibilitySurface{catalog.VisibilitySurfaceCatalog, catalog.VisibilitySurfacePurchasable} {
		products, err = catalog.FilterWithFacts(ctx, products, surface, s.facts, s.opts)
		if err != nil {
			return nil, fmt.Errorf("product relations: visibility: %w", err)
		}
	}
	if len(products) > RelatedProductsShown {
		products = products[:RelatedProductsShown]
	}
	return products, nil
}

// load returns the products of ids in the same order, skipping missing ones.
func (s *ProductRelations) load(ctx context.Context, ids []string) ([]catalog.Product, error) {
	if len(ids) == 0 {
		return []catalog.Product{}, nil
	}
	found, err := s.products.ListByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("product relations: load products: %w", err)
	}
	out := make([]catalog.Product, 0, len(ids))
	for _, id := range ids {
		if p := found[id]; p != nil {
			out = append(out, *p)
		}
	}
	return out, nil
}
