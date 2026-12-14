package pricing

import (
	"context"
	"fmt"
	"time"

	"github.com/akarso/shopanda/internal/domain/catalog"
	domain "github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/store"
)

// newRuleContext builds the cart view a promotion rules tree is evaluated
// against. Lines point at pctx.Items, so a line filter sees the live item.
func newRuleContext(ctx context.Context, pctx *domain.PricingContext, subtotal shared.Money, loader promotion.CatalogLoader, loc *time.Location) *promotion.RuleContext {
	rc := &promotion.RuleContext{
		Currency:    pctx.Currency,
		Subtotal:    subtotal,
		Now:         time.Now().UTC(),
		Location:    loc,
		LoadCatalog: loader,
		Lines:       make([]promotion.RuleLine, len(pctx.Items)),
	}
	for i := range pctx.Items {
		rc.Lines[i] = promotion.RuleLine{
			Item:      &pctx.Items[i],
			VariantID: pctx.Items[i].VariantID,
			Quantity:  pctx.Items[i].Quantity,
		}
	}
	rc.CustomerID, _ = pctx.Meta["customer_id"].(string)
	if st := store.FromContext(ctx); st != nil {
		rc.StoreID = st.ID
		rc.StoreCode = st.Code
	}
	if rc.StoreID == "" {
		rc.StoreID, _ = pctx.Meta["store_id"].(string)
	}
	return rc
}

// itemsRemaining sums lineRemaining over items.
func itemsRemaining(currency string, items []domain.PricingItem) (shared.Money, error) {
	total := shared.MustZero(currency)
	for _, item := range items {
		net, err := lineRemaining(item)
		if err != nil {
			return shared.Money{}, err
		}
		total, err = total.Add(net)
		if err != nil {
			return shared.Money{}, err
		}
	}
	return total, nil
}

// CatalogFacts loads product facts for promotion conditions: SKU, product,
// name, categories (with their parents) and attributes.
type CatalogFacts struct {
	variants    catalog.VariantRepository
	products    catalog.ProductRepository
	assignments catalog.ProductCategoryAssignmentRepository
	categories  catalog.CategoryRepository
}

// NewCatalogFacts returns a CatalogFacts. All repositories are required.
func NewCatalogFacts(
	variants catalog.VariantRepository,
	products catalog.ProductRepository,
	assignments catalog.ProductCategoryAssignmentRepository,
	categories catalog.CategoryRepository,
) *CatalogFacts {
	if variants == nil || products == nil || assignments == nil || categories == nil {
		panic("pricing: catalog facts need variants, products, category assignments and categories")
	}
	return &CatalogFacts{variants: variants, products: products, assignments: assignments, categories: categories}
}

// Load fills product facts on lines. A variant or product that no longer
// exists leaves the line without facts (its conditions do not match).
func (f *CatalogFacts) Load(ctx context.Context, lines []promotion.RuleLine) error {
	ctx = catalog.WithOperatorProductReadScope(ctx)
	products := make(map[string]*catalog.Product)
	productCategories := make(map[string][]string)
	var parents map[string]string
	for i := range lines {
		line := &lines[i]
		v, err := f.variants.FindByID(ctx, line.VariantID)
		if err != nil {
			return fmt.Errorf("variant %s: %w", line.VariantID, err)
		}
		if v == nil {
			continue
		}
		line.SKU = v.SKU
		line.ProductID = v.ProductID
		p, seen := products[v.ProductID]
		if !seen {
			p, err = f.products.FindByID(ctx, v.ProductID)
			if err != nil {
				return fmt.Errorf("product %s: %w", v.ProductID, err)
			}
			products[v.ProductID] = p
			ids, err := f.assignments.ListCategoryIDsByProduct(ctx, v.ProductID)
			if err != nil {
				return fmt.Errorf("product %s categories: %w", v.ProductID, err)
			}
			if len(ids) > 0 && parents == nil {
				if parents, err = f.categoryParents(ctx); err != nil {
					return err
				}
			}
			productCategories[v.ProductID] = withAncestors(ids, parents)
		}
		line.CategoryIDs = productCategories[v.ProductID]
		attrs := make(map[string]interface{})
		if p != nil {
			line.ProductName = p.Name
			for k, val := range p.Attributes {
				attrs[k] = val
			}
		}
		for k, val := range v.Attributes {
			attrs[k] = val
		}
		line.Attributes = attrs
	}
	return nil
}

func (f *CatalogFacts) categoryParents(ctx context.Context) (map[string]string, error) {
	all, err := f.categories.FindAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("categories: %w", err)
	}
	parents := make(map[string]string, len(all))
	for _, c := range all {
		if c.ParentID != nil {
			parents[c.ID] = *c.ParentID
		}
	}
	return parents, nil
}

func withAncestors(ids []string, parents map[string]string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, id := range ids {
		for cur := id; cur != "" && !seen[cur]; cur = parents[cur] {
			seen[cur] = true
			out = append(out, cur)
		}
	}
	return out
}
