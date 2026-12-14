package importer

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
)

// RelationStore reads and replaces a product's related-product lists.
// *postgres.ProductRelationRepo implements it.
type RelationStore interface {
	ListRelated(ctx context.Context, productID string, kind catalog.RelationKind) ([]string, error)
	ReplaceRelated(ctx context.Context, productID string, kind catalog.RelationKind, relatedIDs []string) error
}

// WithRelations lets upsells and cross_sells set the related products of new
// products (PR-2132). Without it a row that sets either column fails.
func (imp *ProductImporter) WithRelations(store RelationStore) *ProductImporter {
	imp.relations = store
	return imp
}

// relationColumns maps the CSV columns to relation kinds, in column order.
var relationColumns = []struct {
	column string
	kind   catalog.RelationKind
}{
	{"upsells", catalog.RelationUpsell},
	{"cross_sells", catalog.RelationCrossSell},
}

// parseRelated splits a relation cell on "|" (blank parts dropped). The row's
// own slug, a repeat or more than catalog.MaxRelatedProducts is a row error.
func (row *productImportRow) parseRelated(column, raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, "|") {
		s := strings.TrimSpace(part)
		switch {
		case s == "":
			continue
		case s == row.slug:
			row.relationErrs = append(row.relationErrs, column+" lists the product itself")
		case seen[s]:
			row.relationErrs = append(row.relationErrs, column+" repeats "+s)
		default:
			seen[s] = true
			out = append(out, s)
		}
	}
	if len(out) > catalog.MaxRelatedProducts {
		row.relationErrs = append(row.relationErrs, fmt.Sprintf("%s has %d products (at most %d)", column, len(out), catalog.MaxRelatedProducts))
	}
	return out
}

// groupRelations agrees upsells and cross_sells for a slug group: a set cell
// wins, blanks count as no list. Returns the lists ("|"-joined slugs).
func groupRelations(slug string, rows []productImportRow) (lists [2]string, errs []string) {
	for i, rc := range relationColumns {
		i := i
		key := func(r productImportRow) string { return strings.Join(r.related[i], "|") }
		value, conflict, seen := slugGroupConsensus(rows, key, "")
		if conflict {
			errs = append(errs, fmt.Sprintf("conflicting %s values for slug %q: %s (empty cells count as no list when any %s is set)", rc.column, slug, strings.Join(seen, ", "), rc.column))
		}
		lists[i] = value
	}
	return lists, errs
}

// slugLookup finds shop products by slug once per import run.
type slugLookup struct {
	products catalog.ProductRepository
	cache    map[string]*catalog.Product
}

func (l *slugLookup) find(ctx context.Context, slug string) (*catalog.Product, error) {
	if p, ok := l.cache[slug]; ok {
		return p, nil
	}
	p, err := l.products.FindBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	l.cache[slug] = p
	return p, nil
}

// checkRelationRefs requires the relation store and that every listed slug
// is a product in the shop or in this file.
func (imp *ProductImporter) checkRelationRefs(ctx context.Context, lists [2]string, groups map[string][]productImportRow, lookup *slugLookup) []string {
	if lists == [2]string{} {
		return nil
	}
	if imp.relations == nil {
		return []string{"upsells and cross_sells need the product relations store (not available to this import)"}
	}
	var errs []string
	for i, rc := range relationColumns {
		for _, s := range splitList(lists[i]) {
			if _, inFile := groups[s]; inFile {
				continue
			}
			p, err := lookup.find(ctx, s)
			if err != nil {
				errs = append(errs, fmt.Sprintf("%s: find product %q: %v", rc.column, s, err))
			} else if p == nil {
				errs = append(errs, fmt.Sprintf("%s: product %q is not in the shop or this file", rc.column, s))
			}
		}
	}
	return errs
}

// existingRelationMismatches compares set lists with the stored ones of an
// existing product; CSV does not update relations.
func (imp *ProductImporter) existingRelationMismatches(ctx context.Context, existing *catalog.Product, lists [2]string, lookup *slugLookup) []string {
	var out []string
	for i, rc := range relationColumns {
		if lists[i] == "" {
			continue
		}
		stored, err := imp.relations.ListRelated(ctx, existing.ID, rc.kind)
		if err != nil {
			out = append(out, fmt.Sprintf("%s: load stored list: %v", rc.column, err))
			continue
		}
		ids, err := shopIDs(ctx, splitList(lists[i]), lookup)
		if err != nil {
			out = append(out, fmt.Sprintf("%s: %v", rc.column, err))
			continue
		}
		if strings.Join(ids, "|") != strings.Join(stored, "|") {
			out = append(out, fmt.Sprintf("%s updates via CSV are not supported (product %q has a different %s list)", rc.column, existing.Slug, rc.column))
		}
	}
	return out
}

// shopIDs maps slugs to ids of shop products; a slug not in the shop maps to
// "" (it cannot be in a stored list).
func shopIDs(ctx context.Context, slugs []string, lookup *slugLookup) ([]string, error) {
	ids := make([]string, len(slugs))
	for i, s := range slugs {
		p, err := lookup.find(ctx, s)
		if err != nil {
			return nil, fmt.Errorf("find product %q: %w", s, err)
		}
		if p != nil {
			ids[i] = p.ID
		}
	}
	return ids, nil
}

// pendingRelations are the lists of a product created in this run, saved
// after every product of the file is created.
type pendingRelations struct {
	slug  string
	lines []int
	lists [2]string
}

// saveRelations replaces the lists of each created product. A listed slug
// that is neither created in this run nor in the shop skips that list.
func (imp *ProductImporter) saveRelations(ctx context.Context, pending []pendingRelations, created map[string]string, lookup *slugLookup, result *Result) {
	report := func(lines []int, msg string) {
		for _, line := range lines {
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: %s", line, msg))
		}
	}
	for _, pr := range pending {
		productID, ok := created[pr.slug]
		if !ok {
			continue
		}
		for i, rc := range relationColumns {
			if pr.lists[i] == "" {
				continue
			}
			ids, msg := relatedIDs(ctx, rc.column, splitList(pr.lists[i]), created, lookup)
			if msg != "" {
				report(pr.lines, msg)
				continue
			}
			if err := imp.relations.ReplaceRelated(ctx, productID, rc.kind, ids); err != nil {
				report(pr.lines, fmt.Sprintf("%s: save: %v", rc.column, err))
			}
		}
	}
}

func relatedIDs(ctx context.Context, column string, slugs []string, created map[string]string, lookup *slugLookup) ([]string, string) {
	ids := make([]string, 0, len(slugs))
	for _, s := range slugs {
		if id, ok := created[s]; ok {
			ids = append(ids, id)
			continue
		}
		p, err := lookup.find(ctx, s)
		if err != nil {
			return nil, fmt.Sprintf("%s: find product %q: %v", column, s, err)
		}
		if p == nil {
			return nil, fmt.Sprintf("%s: product %q was not imported; %s not saved", column, s, column)
		}
		ids = append(ids, p.ID)
	}
	return ids, ""
}

func splitList(joined string) []string {
	if joined == "" {
		return nil
	}
	return strings.Split(joined, "|")
}
