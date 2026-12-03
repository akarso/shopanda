package cart

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/shared"
)

// Item represents a line item in a cart.
type Item struct {
	VariantID string
	Quantity  int
	UnitPrice shared.Money
	CreatedAt time.Time
	UpdatedAt time.Time
	// AssignmentParentProductID, AssignmentParentUnitID, and
	// AssignmentDeferred persist the purchase-time assignment context
	// on the line (PR-1068 / PR-1070). Empty means the line has no
	// stored context; callers then fall back to the request context.
	// AssignmentLeaves is one choice per ticket on an exploded kit.
	// The key is the leaf product id.
	AssignmentParentProductID string
	AssignmentParentUnitID    string
	AssignmentDeferred        bool
	AssignmentLeaves          map[string]LeafAssignment
}

// LeafAssignment is one ticket's choice on an exploded kit line.
// Deferred with an empty unit is Assign later. A unit names one owned card.
type LeafAssignment struct {
	ParentUnitID string
	Deferred     bool
}

// NewItem creates an Item with validation.
func NewItem(variantID string, quantity int, unitPrice shared.Money) (Item, error) {
	if variantID == "" {
		return Item{}, errors.New("cart item: variant id must not be empty")
	}
	if quantity <= 0 {
		return Item{}, errors.New("cart item: quantity must be positive")
	}
	if unitPrice.IsNegative() {
		return Item{}, errors.New("cart item: unit price must be non-negative")
	}
	now := time.Now().UTC()
	return Item{
		VariantID: variantID,
		Quantity:  quantity,
		UnitPrice: unitPrice,
		CreatedAt: now,
		UpdatedAt: now,
	}, nil
}

// LineTotal returns the total price for this line item (unit_price * quantity).
func (i Item) LineTotal() (shared.Money, error) {
	return i.UnitPrice.MulChecked(int64(i.Quantity))
}

// AssignmentParent returns the trimmed stored parent product id.
func (i Item) AssignmentParent() string {
	return strings.TrimSpace(i.AssignmentParentProductID)
}

// AssignmentUnit returns the trimmed stored parent unit id.
func (i Item) AssignmentUnit() string {
	return strings.TrimSpace(i.AssignmentParentUnitID)
}

// PurchaseAssignment is the catalog context stored on this line.
// Checkout and cart add both read the line through this method.
func (i Item) PurchaseAssignment() catalog.AssignmentContext {
	ac := catalog.AssignmentContext{
		ParentProductID: i.AssignmentParentProductID,
		ParentUnitID:    i.AssignmentParentUnitID,
		Deferred:        i.AssignmentDeferred,
	}
	if len(i.AssignmentLeaves) == 0 {
		return ac
	}
	ac.Leaves = make(map[string]catalog.AssignmentContext, len(i.AssignmentLeaves))
	for id, leaf := range i.AssignmentLeaves {
		id = strings.TrimSpace(id)
		unit := strings.TrimSpace(leaf.ParentUnitID)
		if id == "" || (!leaf.Deferred && unit == "") {
			continue
		}
		ac.Leaves[id] = catalog.AssignmentContext{ParentUnitID: unit, Deferred: leaf.Deferred}
	}
	return ac
}

// HasStoredAssignment reports whether the line carries a parent, unit, deferred flag, or per-ticket choice.
func (i Item) HasStoredAssignment() bool {
	if i.AssignmentDeferred || i.AssignmentParent() != "" || i.AssignmentUnit() != "" {
		return true
	}
	for _, leaf := range i.AssignmentLeaves {
		if leaf.Deferred || strings.TrimSpace(leaf.ParentUnitID) != "" {
			return true
		}
	}
	return false
}

type storedLeafAssignment struct {
	Deferred     bool   `json:"deferred,omitempty"`
	ParentUnitID string `json:"parent_unit_id,omitempty"`
}

// EncodeAssignmentLeaves serializes a per-ticket map for cart_items.assignment_leaves.
// An empty map encodes as an empty string.
func EncodeAssignmentLeaves(leaves map[string]LeafAssignment) (string, error) {
	cloned := cloneLeafAssignments(leaves)
	if len(cloned) == 0 {
		return "", nil
	}
	out := make(map[string]storedLeafAssignment, len(cloned))
	for id, leaf := range cloned {
		out[id] = storedLeafAssignment{Deferred: leaf.Deferred, ParentUnitID: leaf.ParentUnitID}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return "", fmt.Errorf("cart: encode assignment leaves: %w", err)
	}
	return string(raw), nil
}

// DecodeAssignmentLeaves parses cart_items.assignment_leaves.
// An empty string is an empty map. Invalid JSON is an error.
func DecodeAssignmentLeaves(raw string) (map[string]LeafAssignment, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var stored map[string]storedLeafAssignment
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return nil, fmt.Errorf("cart: decode assignment leaves: %w", err)
	}
	leaves := make(map[string]LeafAssignment, len(stored))
	for id, leaf := range stored {
		leaves[id] = LeafAssignment{Deferred: leaf.Deferred, ParentUnitID: leaf.ParentUnitID}
	}
	return cloneLeafAssignments(leaves), nil
}
