package importer

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	importctx "github.com/akarso/shopanda/internal/application/importctx"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/config"
)

// AttributeResult holds the summary of an attribute import run.
type AttributeResult struct {
	Attributes int
	Groups     int
	Skipped    int
	Errors     []string
	RowErrors  []importctx.ImportError
}

// AttributeImporter imports attribute and group definitions from CSV.
type AttributeImporter struct {
	config    config.Repository
	rowHooks  *RowHookRunner
	languages AttributeLanguages
}

// AttributeLanguages lists the store languages option labels may use.
// wording.StoreLanguages implements it.
type AttributeLanguages interface {
	Languages(ctx context.Context) ([]string, error)
}

// WithLanguages makes the import refuse option labels for a language no
// store offers (keeping ones the option already had) and spell each key as
// the store does, like the admin (PR-1948c). Without it, keys are kept.
func (imp *AttributeImporter) WithLanguages(l AttributeLanguages) *AttributeImporter {
	imp.languages = l
	return imp
}

// NewAttributeImporter creates an AttributeImporter.
func NewAttributeImporter(config config.Repository) *AttributeImporter {
	return &AttributeImporter{config: config}
}

// WithRowHooks wires import row hooks invoked after header validation and before persist.
func (imp *AttributeImporter) WithRowHooks(registry *importctx.Registry) *AttributeImporter {
	imp.rowHooks = NewRowHookRunner(registry)
	return imp
}

// Import reads CSV rows from r and persists attribute definitions.
//
// Required columns: code, label, type.
// Optional columns: required, options, use_in_advanced_search, use_in_layered_nav,
// use_in_promo_rules, group, group_label, group_hidden, group_per_product.
//
// Each row defines one attribute. When group and group_label are present,
// the attribute is also added to the named group. group_hidden (true/false)
// sets the group's "Hide on product form" flag (PR-2133); group_per_product
// (true/false) makes it a group a product chooses, false = on every product
// (PR-2157b). For both, a missing column or blank cells keep the stored
// flag, and a new group is shown and on every product. Rows of one group
// must not disagree.
func (imp *AttributeImporter) Import(ctx context.Context, r io.Reader) (*AttributeResult, error) {
	reader := csv.NewReader(r)
	reader.TrimLeadingSpace = true
	reader.FieldsPerRecord = -1 // allow rows with fewer fields than header

	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("attribute import: read header: %w", err)
	}

	colIdx := make(map[string]int, len(header))
	for i, h := range header {
		colIdx[strings.TrimSpace(strings.ToLower(h))] = i
	}

	_, hasCode := colIdx["code"]
	if !hasCode {
		return nil, fmt.Errorf("attribute import: CSV must have 'code' column")
	}
	_, hasLabel := colIdx["label"]
	if !hasLabel {
		return nil, fmt.Errorf("attribute import: CSV must have 'label' column")
	}
	_, hasType := colIdx["type"]
	if !hasType {
		return nil, fmt.Errorf("attribute import: CSV must have 'type' column")
	}

	_, hasRequired := colIdx["required"]
	_, hasOptions := colIdx["options"]
	_, hasAdvancedSearch := colIdx["use_in_advanced_search"]
	_, hasLayeredNav := colIdx["use_in_layered_nav"]
	_, hasPromoRules := colIdx["use_in_promo_rules"]
	_, hasGroup := colIdx["group"]
	_, hasGroupLabel := colIdx["group_label"]
	_, hasGroupHidden := colIdx["group_hidden"]
	_, hasGroupPerProduct := colIdx["group_per_product"]

	// Collect attributes and group memberships.
	attrs := make(map[string]catalog.Attribute) // code → Attribute
	type groupInfo struct {
		label      string
		attrs      []string  // ordered attribute codes
		hidden     groupFlag // group_hidden
		perProduct groupFlag // group_per_product (PR-2157b)
	}
	groups := make(map[string]*groupInfo) // group code → info

	storedOpts, err := imp.storedOptions(ctx)
	if err != nil {
		return nil, err
	}
	var langs []string
	if imp.languages != nil {
		if langs, err = imp.languages.Languages(ctx); err != nil {
			return nil, fmt.Errorf("attribute import: store languages: %w", err)
		}
		if langs == nil {
			langs = []string{} // no store: every language label is refused
		}
	}

	result := &AttributeResult{}
	lineNum := 1 // header is line 1

	for {
		lineNum++
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: %v", lineNum, err))
			result.Skipped++
			continue
		}

		rowMap := RecordToRow(record, colIdx)
		if imp.rowHooks != nil {
			var cont bool
			rowMap, cont = HandleRowHookOutcome(lineNum, imp.rowHooks.Invoke(ctx, importctx.EntityAttribute, lineNum, rowMap), &result.Skipped, &result.Errors, &result.RowErrors)
			if !cont {
				continue
			}
		}

		code := colValRow(rowMap, "code")
		if code == "" {
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: empty code", lineNum))
			result.Skipped++
			continue
		}

		label := colValRow(rowMap, "label")
		if label == "" {
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: empty label", lineNum))
			result.Skipped++
			continue
		}

		attrType := catalog.AttributeType(strings.ToLower(colValRow(rowMap, "type")))
		if !attrType.IsValid() {
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: invalid type %q", lineNum, rowMap["type"]))
			result.Skipped++
			continue
		}

		attr, err := catalog.NewAttribute(code, label, attrType)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: %v", lineNum, err))
			result.Skipped++
			continue
		}

		if hasRequired {
			attr.Required = parseAttributeCSVBool(colValRow(rowMap, "required"))
		}

		if hasAdvancedSearch {
			attr.UseInAdvancedSearch = parseAttributeCSVBool(colValRow(rowMap, "use_in_advanced_search"))
		}
		if hasLayeredNav {
			attr.UseInLayeredNav = parseAttributeCSVBool(colValRow(rowMap, "use_in_layered_nav"))
		}
		if hasPromoRules {
			attr.UseInPromoRules = parseAttributeCSVBool(colValRow(rowMap, "use_in_promo_rules"))
		}

		if hasOptions {
			if raw := colValRow(rowMap, "options"); raw != "" {
				opts, err := importOptions(raw, storedOpts[code], langs)
				if err != nil {
					result.Errors = append(result.Errors, fmt.Sprintf("line %d: options: %v", lineNum, err))
					result.Skipped++
					continue
				}
				attr.Options = opts
			}
		}

		gc := ""
		if hasGroup {
			gc = colValRow(rowMap, "group")
		}
		hidden, perProduct := "", ""
		if gc != "" {
			var bad string
			if hasGroupHidden {
				v, ok := normalizeBoolCell(colValRow(rowMap, "group_hidden"))
				if !ok {
					bad = fmt.Sprintf("line %d: invalid group_hidden %q (use true or false)", lineNum, v)
				}
				hidden = v
			}
			if hasGroupPerProduct && bad == "" {
				v, ok := normalizeBoolCell(colValRow(rowMap, "group_per_product"))
				if !ok {
					bad = fmt.Sprintf("line %d: invalid group_per_product %q (use true or false)", lineNum, v)
				}
				perProduct = v
			}
			if bad != "" {
				result.Errors = append(result.Errors, bad)
				result.Skipped++
				continue
			}
		}

		attrs[code] = attr

		// Collect group membership.
		if hasGroup {
			if gc != "" {
				gi, exists := groups[gc]
				if !exists {
					gl := gc // default label = code
					if hasGroupLabel {
						v := colValRow(rowMap, "group_label")
						if v != "" {
							gl = v
						}
					}
					gi = &groupInfo{label: gl}
					groups[gc] = gi
				} else if hasGroupLabel {
					v := colValRow(rowMap, "group_label")
					if v != "" {
						gi.label = v
					}
				}
				gi.hidden.note(hidden)
				gi.perProduct.note(perProduct)
				// Add attribute to group if not already present.
				found := false
				for _, a := range gi.attrs {
					if a == code {
						found = true
						break
					}
				}
				if !found {
					gi.attrs = append(gi.attrs, code)
				}
			}
		}
	}

	// Build domain objects.
	attrSlice := make([]catalog.Attribute, 0, len(attrs))
	for _, a := range attrs {
		attrSlice = append(attrSlice, a)
	}
	sort.Slice(attrSlice, func(i, j int) bool { return attrSlice[i].Code < attrSlice[j].Code })

	stored, err := imp.storedGroups(ctx)
	if err != nil {
		return nil, err
	}
	groupSlice := make([]catalog.AttributeGroup, 0, len(groups))
	for code, gi := range groups {
		if conflict := gi.hidden.conflict(code, "group_hidden"); conflict != "" {
			result.Errors = append(result.Errors, conflict)
			result.Skipped++
			continue
		}
		if conflict := gi.perProduct.conflict(code, "group_per_product"); conflict != "" {
			result.Errors = append(result.Errors, conflict)
			result.Skipped++
			continue
		}
		g, err := catalog.NewAttributeGroup(code, gi.label)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("group %q: %v", code, err))
			result.Skipped++
			continue
		}
		g.Attributes = gi.attrs
		g.Hidden = gi.hidden.or(stored[code].Hidden)
		g.PerProduct = gi.perProduct.or(stored[code].PerProduct)
		groupSlice = append(groupSlice, g)
	}
	sort.Slice(groupSlice, func(i, j int) bool { return groupSlice[i].Code < groupSlice[j].Code })

	// Validate groups reference only known attributes.
	registry := catalog.NewAttributeRegistry()
	for _, a := range attrSlice {
		registry.RegisterAttribute(a)
	}
	validGroups := make([]catalog.AttributeGroup, 0, len(groupSlice))
	for _, g := range groupSlice {
		if err := registry.RegisterGroup(g); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("group %q: %v", g.Code, err))
			result.Skipped++
			continue
		}
		validGroups = append(validGroups, g)
	}

	// Persist to config store.
	if err := imp.config.Set(ctx, "catalog.attributes", attrSlice); err != nil {
		return nil, fmt.Errorf("attribute import: persist attributes: %w", err)
	}
	if err := imp.config.Set(ctx, "catalog.attribute_groups", validGroups); err != nil {
		return nil, fmt.Errorf("attribute import: persist groups: %w", err)
	}

	result.Attributes = len(attrSlice)
	result.Groups = len(validGroups)
	return result, nil
}

// groupFlag is one true/false group column across the rows of a group:
// the first set value, and every distinct set value for the conflict error.
type groupFlag struct {
	value string   // "true", "false" or "" (no row set it: keep stored)
	seen  []string // distinct set values
}

func (f *groupFlag) note(v string) {
	if v == "" || v == f.value {
		return
	}
	if f.value == "" {
		f.value = v
	}
	f.seen = append(f.seen, v)
}

// conflict is the error when rows of group code set different values.
func (f *groupFlag) conflict(code, column string) string {
	if len(f.seen) < 2 {
		return ""
	}
	return fmt.Sprintf("group %q: conflicting %s values (%s)", code, column, strings.Join(f.seen, ", "))
}

// or is the set value, else stored.
func (f *groupFlag) or(stored bool) bool {
	if f.value == "" {
		return stored
	}
	return f.value == "true"
}

// storedGroups returns each stored group by code, for the settings a file
// leaves as they are (Hidden without a group_hidden cell, PerProduct).
func (imp *AttributeImporter) storedGroups(ctx context.Context) (map[string]catalog.AttributeGroup, error) {
	val, err := imp.config.Get(ctx, "catalog.attribute_groups")
	if err != nil {
		return nil, fmt.Errorf("attribute import: read groups: %w", err)
	}
	out := map[string]catalog.AttributeGroup{}
	if val == nil {
		return out, nil
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return nil, fmt.Errorf("attribute import: marshal groups: %w", err)
	}
	var groups []catalog.AttributeGroup
	if err := json.Unmarshal(raw, &groups); err != nil {
		return nil, fmt.Errorf("attribute import: decode groups: %w", err)
	}
	for _, g := range groups {
		out[g.Code] = g
	}
	return out, nil
}

// storedOptions is each stored attribute's options: an option the file
// gives as a bare value keeps its stored labels, and labels of languages a
// store has dropped stay allowed (PR-1948b).
func (imp *AttributeImporter) storedOptions(ctx context.Context) (map[string][]catalog.AttributeOption, error) {
	val, err := imp.config.Get(ctx, "catalog.attributes")
	if err != nil {
		return nil, fmt.Errorf("attribute import: read attributes: %w", err)
	}
	out := map[string][]catalog.AttributeOption{}
	if val == nil {
		return out, nil
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return nil, fmt.Errorf("attribute import: marshal attributes: %w", err)
	}
	var attrs []catalog.Attribute
	if err := json.Unmarshal(raw, &attrs); err != nil {
		return nil, fmt.Errorf("attribute import: decode attributes: %w", err)
	}
	for _, a := range attrs {
		out[a.Code] = a.Options
	}
	return out, nil
}

// importOptions reads an options cell (catalog.ParseAttributeOptionsCell,
// PR-1948c). An option with "::" takes its labels from the file; a bare
// value keeps the stored option's labels. Values must be unique; with store
// languages, label languages are checked like on the admin screen.
func importOptions(raw string, stored []catalog.AttributeOption, langs []string) ([]catalog.AttributeOption, error) {
	cells, err := catalog.ParseAttributeOptionsCell(raw)
	if err != nil {
		return nil, err
	}
	opts := make([]catalog.AttributeOption, 0, len(cells))
	for _, c := range cells {
		o := c.Option
		if !c.Labeled {
			for _, prev := range stored {
				if prev.Value == o.Value {
					o = prev
				}
			}
		}
		opts = append(opts, o)
	}
	opts = catalog.NormalizeAttributeOptions(opts)
	if err := catalog.ValidateAttributeOptions(opts); err != nil {
		return nil, err
	}
	if langs != nil {
		if err := catalog.ResolveOptionLanguages(opts, langs, stored); err != nil {
			return nil, err
		}
	}
	return opts, nil
}

func parseAttributeCSVBool(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "1", "yes":
		return true
	default:
		return false
	}
}
