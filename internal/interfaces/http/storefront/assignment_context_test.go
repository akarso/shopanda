package storefront

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/cart"
)

func TestAssignmentDeferredFromForm(t *testing.T) {
	if !assignmentDeferredFromForm("true") || !assignmentDeferredFromForm("1") || !assignmentDeferredFromForm("on") {
		t.Fatal("true tokens")
	}
	if assignmentDeferredFromForm("") || assignmentDeferredFromForm("false") || assignmentDeferredFromForm("no") {
		t.Fatal("false tokens")
	}
}

func TestAssignmentLeavesResponse_BothChoiceIsInvalid(t *testing.T) {
	got := assignmentLeavesResponse(map[string]cart.LeafAssignment{
		"ticket-1": {Deferred: true},
		"ticket-2": {ParentUnitID: "ord/card"},
		"ticket-3": {Deferred: true, ParentUnitID: "ord/card"},
	})
	if got["ticket-1"] != "defer" || got["ticket-2"] != "ord/card" || got["ticket-3"] != assignmentLeafInvalidResponse {
		t.Fatalf("response = %+v", got)
	}
}
