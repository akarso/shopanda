package catalog_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
)

func TestAssignmentContext_Empty(t *testing.T) {
	if !(catalog.AssignmentContext{}).Empty() {
		t.Fatal("zero context should be empty")
	}
	if !(catalog.AssignmentContext{ParentProductID: "  \t"}).Empty() {
		t.Fatal("whitespace parent should be empty")
	}
	if (catalog.AssignmentContext{ParentProductID: " card "}).Empty() {
		t.Fatal("parent id should not be empty")
	}
	if (catalog.AssignmentContext{Deferred: true}).Empty() {
		t.Fatal("deferred should not be empty")
	}
	if (catalog.AssignmentContext{ParentProductID: "  ", Deferred: true}).Empty() {
		t.Fatal("deferred with whitespace parent should not be empty")
	}
	if (catalog.AssignmentContext{ParentUnitID: " order/var "}).Empty() {
		t.Fatal("parent unit id should not be empty")
	}
	if !(catalog.AssignmentContext{ParentUnitID: "  \t"}).Empty() {
		t.Fatal("whitespace unit should be empty")
	}
	if (catalog.AssignmentContext{Leaves: map[string]catalog.AssignmentContext{
		"ticket-1": {Deferred: true},
	}}).Empty() {
		t.Fatal("a leaf choice should not be empty")
	}
}

func TestAssignmentContextFrom_MissingIsEmpty(t *testing.T) {
	if !catalog.AssignmentContextFrom(nil).Empty() {
		t.Fatal("nil ctx should be empty")
	}
	if !catalog.AssignmentContextFrom(context.Background()).Empty() {
		t.Fatal("missing value should be empty")
	}
}

func TestWithAssignmentContext_TrimsParent(t *testing.T) {
	ctx := catalog.WithAssignmentContext(context.Background(), catalog.AssignmentContext{ParentProductID: "  card-1  "})
	got := catalog.AssignmentContextFrom(ctx)
	if got.Empty() || got.ParentProductID != "card-1" {
		t.Fatalf("got %+v, want parent card-1", got)
	}

	blank := catalog.WithAssignmentContext(context.Background(), catalog.AssignmentContext{ParentProductID: " \n "})
	if !catalog.AssignmentContextFrom(blank).Empty() {
		t.Fatal("whitespace parent stored on ctx should read back empty")
	}

	deferred := catalog.WithAssignmentContext(nil, catalog.AssignmentContext{Deferred: true, ParentProductID: "  "})
	got = catalog.AssignmentContextFrom(deferred)
	if got.Empty() || !got.Deferred {
		t.Fatalf("got %+v, want deferred", got)
	}
}

func TestResolvePurchaseAssignment_LineWinsThenRequest(t *testing.T) {
	line := catalog.AssignmentContext{ParentProductID: "card-line"}
	req := catalog.WithAssignmentContext(context.Background(), catalog.AssignmentContext{Deferred: true})
	got := catalog.ResolvePurchaseAssignment(req, line)
	if got.ParentProductID != "card-line" || got.Deferred {
		t.Fatalf("got %+v, want line parent", got)
	}

	emptyLine := catalog.ResolvePurchaseAssignment(req, catalog.AssignmentContext{})
	if emptyLine.Empty() || !emptyLine.Deferred {
		t.Fatalf("got %+v, want request deferred", emptyLine)
	}

	if !catalog.ResolvePurchaseAssignment(context.Background(), catalog.AssignmentContext{}).Empty() {
		t.Fatal("both empty should stay empty")
	}
}

func TestLinkedParentBlocksPurchase(t *testing.T) {
	if catalog.LinkedParentBlocksPurchase(nil, catalog.AssignmentContext{}) {
		t.Fatal("nil product must not block")
	}
	off := &catalog.Product{RequiresLinkedParent: false}
	if catalog.LinkedParentBlocksPurchase(off, catalog.AssignmentContext{}) {
		t.Fatal("flag false must not block")
	}
	on := &catalog.Product{RequiresLinkedParent: true}
	if !catalog.LinkedParentBlocksPurchase(on, catalog.AssignmentContext{}) {
		t.Fatal("flag true + empty assignment must block")
	}
	if catalog.LinkedParentBlocksPurchase(on, catalog.AssignmentContext{Deferred: true}) {
		t.Fatal("deferred must not block")
	}
	if catalog.LinkedParentBlocksPurchase(on, catalog.AssignmentContext{ParentProductID: "card-1"}) {
		t.Fatal("parent id must not block")
	}
	if catalog.LinkedParentBlocksPurchase(on, catalog.AssignmentContext{ParentUnitID: "order/var"}) {
		t.Fatal("parent unit must not block")
	}
	ticket := &catalog.Product{ID: "ticket-1", RequiresLinkedParent: true}
	leaves := catalog.AssignmentContext{Leaves: map[string]catalog.AssignmentContext{
		"ticket-1": {Deferred: true},
		"ticket-2": {ParentUnitID: "ord-1/card"},
	}}
	if catalog.LinkedParentBlocksPurchase(ticket, leaves) {
		t.Fatal("a deferred leaf must not block that ticket")
	}
	other := &catalog.Product{ID: "ticket-3", RequiresLinkedParent: true}
	if !catalog.LinkedParentBlocksPurchase(other, leaves) {
		t.Fatal("a ticket missing from the map must block")
	}
}

func TestPurchaseAssignmentForVariant_DoesNotShare(t *testing.T) {
	ctx := catalog.WithPurchaseAssignments(context.Background(), map[string]catalog.AssignmentContext{
		"v1": {ParentProductID: "card-a"},
		"v2": {Deferred: true},
	})
	got, ok := catalog.PurchaseAssignmentForVariant(ctx, "v1")
	if !ok || got.ParentProductID != "card-a" || got.Deferred {
		t.Fatalf("v1 = %+v ok=%v", got, ok)
	}
	got, ok = catalog.PurchaseAssignmentForVariant(ctx, "v2")
	if !ok || !got.Deferred || got.ParentProductID != "" {
		t.Fatalf("v2 = %+v ok=%v", got, ok)
	}
	if _, ok := catalog.PurchaseAssignmentForVariant(ctx, "v3"); ok {
		t.Fatal("missing variant must not fall back to another line")
	}
}
