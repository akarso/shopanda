package inventory

import (
	"context"
	"fmt"

	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
)

// ResolveBackorderPolicies is the nil-safe batch lookup: a nil reader
// returns an empty map (backorders refused, stock tracked).
func ResolveBackorderPolicies(ctx context.Context, r BackorderPolicyReader, productIDs []string) (map[string]inventory.BackorderPolicy, error) {
	if r == nil || len(productIDs) == 0 {
		return map[string]inventory.BackorderPolicy{}, nil
	}
	m, err := r.BackorderPolicies(ctx, productIDs)
	if err != nil {
		return nil, fmt.Errorf("backorder rules: %w", err)
	}
	return m, nil
}

// LeafStock says how a required bundle leaf counts against stock.
type LeafStock int

const (
	// LeafGated: a simple product whose stock is tracked. It lowers the
	// kit count and is reserved.
	LeafGated LeafStock = iota
	// LeafNotGated: virtual or downloadable, or a simple product whose
	// stock is not tracked (PR-1982b). It is skipped.
	LeafNotGated
	// LeafInvalid: any other type. Callers refuse the bundle.
	LeafInvalid
)

// ClassifyLeaf is the one rule ResolveAvailableQty, checkout reserve and
// order creation share for a dynamic bundle's required leaves.
func ClassifyLeaf(product *catalog.Product, policies map[string]inventory.BackorderPolicy) LeafStock {
	if product == nil {
		return LeafInvalid
	}
	switch product.Type {
	case catalog.TypeVirtual, catalog.TypeDownloadable:
		return LeafNotGated
	case catalog.TypeSimple:
		if policies[product.ID].Untracked {
			return LeafNotGated
		}
		return LeafGated
	}
	return LeafInvalid
}

// LeafPolicies resolves the rules of the simple leaves in one batch.
func LeafPolicies(ctx context.Context, r BackorderPolicyReader, leaves []catalogapp.RequiredLeaf) (map[string]inventory.BackorderPolicy, error) {
	ids := make([]string, 0, len(leaves))
	for _, leaf := range leaves {
		if leaf.Product != nil && leaf.Product.Type == catalog.TypeSimple {
			ids = append(ids, leaf.Product.ID)
		}
	}
	return ResolveBackorderPolicies(ctx, r, ids)
}
