package importer

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
)

// AttributeGroupLister lists the attribute groups (the admin AttributeStore)
// that the attribute_group column is checked against (PR-2157b).
type AttributeGroupLister interface {
	ListGroups(ctx context.Context) ([]catalog.AttributeGroup, error)
}

// WithAttributeGroups wires the attribute groups for the attribute_group
// column. Without it, a file that sets a group is refused for those rows.
func (imp *ProductImporter) WithAttributeGroups(groups AttributeGroupLister) *ProductImporter {
	imp.attributeGroups = groups
	return imp
}

// groupAttributeGroup is the slug group's attribute group: every row empty,
// or every row the same code (an empty cell counts as none chosen when any
// is set).
func groupAttributeGroup(slug string, rows []productImportRow) (string, []string) {
	code, conflict, seen := slugGroupConsensus(rows, func(r productImportRow) string { return r.attributeGroup }, "")
	if !conflict {
		return code, nil
	}
	shown := make([]string, len(seen))
	for i, v := range seen {
		shown[i] = v
		if v == "" {
			shown[i] = "(none)"
		}
	}
	return "", []string{fmt.Sprintf("conflicting attribute_group values for slug %q: %s (empty cells count as no group when any attribute_group is set)", slug, strings.Join(shown, ", "))}
}

// checkAttributeGroup refuses a code that is not a group a product chooses.
// The groups are read once per import.
func (imp *ProductImporter) checkAttributeGroup(ctx context.Context, code string) []string {
	if code == "" {
		return nil
	}
	if imp.attributeGroups == nil {
		return []string{"attribute_group needs the attribute groups (not available to this import)"}
	}
	if !imp.attributeGroupsLoaded {
		groups, err := imp.attributeGroups.ListGroups(ctx)
		if err != nil {
			return []string{fmt.Sprintf("attribute_group: could not read the attribute groups: %v", err)}
		}
		imp.attributeGroupList = groups
		imp.attributeGroupsLoaded = true
	}
	if err := catalog.ValidateChosenAttributeGroup(imp.attributeGroupList, code); err != nil {
		return []string{"invalid attribute_group: " + err.Error()}
	}
	return nil
}

// existingAttributeGroupMismatches refuses a different group for an
// existing product: CSV creates products, it does not update them.
func existingAttributeGroupMismatches(existing *catalog.Product, code string) []string {
	if code == "" || code == existing.AttributeGroup {
		return nil
	}
	stored := existing.AttributeGroup
	if stored == "" {
		stored = "none"
	}
	return []string{fmt.Sprintf(
		"attribute_group updates via CSV are not supported (product %q has group %s, CSV has %q); change it on the product form or with Update attributes in the product list",
		existing.Slug, stored, code,
	)}
}
