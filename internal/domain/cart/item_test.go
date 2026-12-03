package cart_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/shared"
)

func TestSetItemAssignmentClearsLeafChoices(t *testing.T) {
	c, err := cart.NewCart("cust", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.AddItem("var-1", 1, shared.MustNewMoney(100, "EUR")); err != nil {
		t.Fatal(err)
	}
	c.SetItemLeafAssignments("var-1", map[string]cart.LeafAssignment{
		"ticket-1": {Deferred: true},
		"ticket-2": {ParentUnitID: "ord/card"},
	})
	if c.Items[0].AssignmentDeferred || c.Items[0].AssignmentParent() != "" || c.Items[0].AssignmentUnit() != "" {
		t.Fatalf("leaf write left a kit stamp: %+v", c.Items[0])
	}
	c.SetItemAssignment("var-1", "card", "ord/card", true)
	if len(c.Items[0].AssignmentLeaves) != 0 {
		t.Fatalf("kit write left leaves %+v", c.Items[0].AssignmentLeaves)
	}
	if !c.Items[0].AssignmentDeferred || c.Items[0].AssignmentParent() != "card" {
		t.Fatalf("kit stamp = %+v", c.Items[0])
	}
}

func TestEncodeAssignmentLeavesKeepsDeferredAndUnit(t *testing.T) {
	both := map[string]cart.LeafAssignment{
		"ticket-1": {Deferred: true, ParentUnitID: "ord/card"},
	}
	raw, err := cart.EncodeAssignmentLeaves(both)
	if err != nil {
		t.Fatal(err)
	}
	got, err := cart.DecodeAssignmentLeaves(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !got["ticket-1"].Deferred || got["ticket-1"].ParentUnitID != "ord/card" {
		t.Fatalf("round trip = %+v, want deferred and unit", got["ticket-1"])
	}
}

func TestNewItem_Valid(t *testing.T) {
	price := shared.MustNewMoney(1500, "EUR")
	item, err := cart.NewItem("var-1", 2, price)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if item.VariantID != "var-1" {
		t.Errorf("VariantID = %q, want %q", item.VariantID, "var-1")
	}
	if item.Quantity != 2 {
		t.Errorf("Quantity = %d, want 2", item.Quantity)
	}
	if item.UnitPrice.Amount() != 1500 {
		t.Errorf("UnitPrice.Amount = %d, want 1500", item.UnitPrice.Amount())
	}
	if item.CreatedAt.IsZero() {
		t.Error("CreatedAt should not be zero")
	}
}

func TestNewItem_EmptyVariantID(t *testing.T) {
	price := shared.MustNewMoney(1000, "EUR")
	_, err := cart.NewItem("", 1, price)
	if err == nil {
		t.Fatal("expected error for empty variant id")
	}
}

func TestNewItem_ZeroQuantity(t *testing.T) {
	price := shared.MustNewMoney(1000, "EUR")
	_, err := cart.NewItem("var-1", 0, price)
	if err == nil {
		t.Fatal("expected error for zero quantity")
	}
}

func TestNewItem_NegativeQuantity(t *testing.T) {
	price := shared.MustNewMoney(1000, "EUR")
	_, err := cart.NewItem("var-1", -1, price)
	if err == nil {
		t.Fatal("expected error for negative quantity")
	}
}

func TestItem_LineTotal(t *testing.T) {
	price := shared.MustNewMoney(1500, "EUR")
	item, err := cart.NewItem("var-1", 3, price)
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	total, err := item.LineTotal()
	if err != nil {
		t.Fatalf("LineTotal: %v", err)
	}
	if total.Amount() != 4500 {
		t.Errorf("LineTotal = %d, want 4500", total.Amount())
	}
	if total.Currency() != "EUR" {
		t.Errorf("Currency = %q, want %q", total.Currency(), "EUR")
	}
}

func TestItem_LineTotal_Overflow(t *testing.T) {
	price := shared.MustNewMoney(9223372036854775807, "EUR") // math.MaxInt64
	item, err := cart.NewItem("var-1", 2, price)
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	_, err = item.LineTotal()
	if err == nil {
		t.Fatal("expected overflow error")
	}
}

func TestNewItem_NegativePrice(t *testing.T) {
	price := shared.MustNewMoney(-100, "EUR")
	_, err := cart.NewItem("var-1", 1, price)
	if err == nil {
		t.Fatal("expected error for negative price")
	}
}

func TestItem_AssignmentHelpers(t *testing.T) {
	item, err := cart.NewItem("var-1", 1, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	if item.HasStoredAssignment() || item.AssignmentParent() != "" {
		t.Fatalf("new item has assignment: %+v", item)
	}
	item.AssignmentParentProductID = "  card-1  "
	if item.AssignmentParent() != "card-1" || !item.HasStoredAssignment() {
		t.Fatalf("parent trim = %+v", item)
	}
	item.AssignmentParentProductID = ""
	item.AssignmentParentUnitID = "  order/var  "
	if item.AssignmentUnit() != "order/var" || !item.HasStoredAssignment() {
		t.Fatalf("unit trim = %+v", item)
	}
	item.AssignmentParentUnitID = ""
	item.AssignmentDeferred = true
	if !item.HasStoredAssignment() {
		t.Fatal("deferred should count as stored assignment")
	}
}
