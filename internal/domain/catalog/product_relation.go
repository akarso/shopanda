package catalog

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/platform/apperror"
)

// RelationKind names a merchant-picked link between two products (PR-1980).
type RelationKind string

const (
	// RelationUpsell: shown on the product page ("You may also like").
	RelationUpsell RelationKind = "upsell"
	// RelationCrossSell: shown in the cart when the product is in it.
	RelationCrossSell RelationKind = "cross_sell"
)

// MaxRelatedProducts is the most products one product may link per kind.
const MaxRelatedProducts = 20

// RelationKinds returns every kind in a stable order.
func RelationKinds() []RelationKind {
	return []RelationKind{RelationUpsell, RelationCrossSell}
}

// IsValid reports whether k is a known kind.
func (k RelationKind) IsValid() bool {
	return k == RelationUpsell || k == RelationCrossSell
}

// ProductRelationRepository stores ordered related-product lists.
type ProductRelationRepository interface {
	// ListRelated returns the related product IDs of productID for kind, in
	// position order. No rows returns an empty slice.
	ListRelated(ctx context.Context, productID string, kind RelationKind) ([]string, error)
	// ListRelatedForProducts returns the ordered related IDs for each product
	// in productIDs that has any. Empty input returns an empty map.
	ListRelatedForProducts(ctx context.Context, productIDs []string, kind RelationKind) (map[string][]string, error)
	// ReplaceRelated sets the whole ordered list for productID and kind in
	// one transaction. An empty list removes every link of that kind.
	ReplaceRelated(ctx context.Context, productID string, kind RelationKind, relatedIDs []string) error
}

// NormalizeRelatedIDs trims ids, drops blanks and repeats (first one wins),
// and rejects the product itself or more than MaxRelatedProducts entries.
func NormalizeRelatedIDs(productID string, ids []string) ([]string, error) {
	productID = strings.TrimSpace(productID)
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if id == productID {
			return nil, apperror.Validation("a product cannot be related to itself")
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) > MaxRelatedProducts {
		return nil, apperror.Validation(fmt.Sprintf("at most %d related products per kind", MaxRelatedProducts))
	}
	return out, nil
}
