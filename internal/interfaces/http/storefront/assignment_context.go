package storefront

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

const (
	assignmentLeafUnitPrefix      = "assignment_leaf_unit_"
	assignmentLeafDeferPrefix     = "assignment_leaf_deferred_"
	assignmentLeafInvalidResponse = "invalid"
)

func assignmentContextFromFields(parentProductID, parentUnitID string, deferred bool) catalog.AssignmentContext {
	return catalog.AssignmentContext{
		ParentProductID: strings.TrimSpace(parentProductID),
		ParentUnitID:    strings.TrimSpace(parentUnitID),
		Deferred:        deferred,
	}
}

func assignmentContextFromRequest(r *http.Request) catalog.AssignmentContext {
	if r == nil {
		return catalog.AssignmentContext{}
	}
	ac := assignmentContextFromFields(
		r.FormValue("assignment_parent_product_id"),
		r.FormValue("assignment_parent_unit_id"),
		assignmentDeferredFromForm(r.FormValue("assignment_deferred")),
	)
	ac.Leaves = leafAssignmentsFromForm(r)
	return ac
}

func leafAssignmentsFromForm(r *http.Request) map[string]catalog.AssignmentContext {
	if r == nil {
		return nil
	}
	units := map[string]string{}
	deferred := map[string]bool{}
	for key, values := range r.Form {
		if len(values) == 0 {
			continue
		}
		raw := strings.TrimSpace(values[len(values)-1])
		switch {
		case strings.HasPrefix(key, assignmentLeafUnitPrefix):
			id := strings.TrimSpace(strings.TrimPrefix(key, assignmentLeafUnitPrefix))
			if id != "" && raw != "" {
				units[id] = raw
			}
		case strings.HasPrefix(key, assignmentLeafDeferPrefix):
			id := strings.TrimSpace(strings.TrimPrefix(key, assignmentLeafDeferPrefix))
			if id != "" && assignmentDeferredFromForm(raw) {
				deferred[id] = true
			}
		}
	}
	return mergeLeafChoices(units, deferred)
}

func assignmentLeavesFromMap(raw map[string]string) map[string]catalog.AssignmentContext {
	units := map[string]string{}
	deferred := map[string]bool{}
	for id, value := range raw {
		id = strings.TrimSpace(id)
		value = strings.TrimSpace(value)
		if id == "" || value == "" {
			continue
		}
		if value == "defer" {
			deferred[id] = true
			continue
		}
		units[id] = value
	}
	return mergeLeafChoices(units, deferred)
}

func mergeLeafChoices(units map[string]string, deferred map[string]bool) map[string]catalog.AssignmentContext {
	if len(units) == 0 && len(deferred) == 0 {
		return nil
	}
	out := map[string]catalog.AssignmentContext{}
	for id, unit := range units {
		leaf := out[id]
		leaf.ParentUnitID = unit
		out[id] = leaf
	}
	for id := range deferred {
		leaf := out[id]
		leaf.Deferred = true
		out[id] = leaf
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func assignmentDeferredFromForm(raw string) bool {
	raw = strings.TrimSpace(strings.ToLower(raw))
	switch raw {
	case "1", "true", "on", "yes":
		return true
	}
	if parsed, err := strconv.ParseBool(raw); err == nil {
		return parsed
	}
	return false
}

func assignmentLeavesResponse(leaves map[string]cart.LeafAssignment) map[string]string {
	if len(leaves) == 0 {
		return nil
	}
	out := make(map[string]string, len(leaves))
	for id, leaf := range leaves {
		id = strings.TrimSpace(id)
		unit := strings.TrimSpace(leaf.ParentUnitID)
		if id == "" {
			continue
		}
		if leaf.Deferred && unit != "" {
			out[id] = assignmentLeafInvalidResponse
			continue
		}
		if leaf.Deferred {
			out[id] = "defer"
			continue
		}
		if unit != "" {
			out[id] = unit
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func withRequestAssignment(r *http.Request, ac catalog.AssignmentContext) *http.Request {
	if ac.Empty() {
		return r
	}
	return r.WithContext(catalog.WithAssignmentContext(r.Context(), ac))
}
