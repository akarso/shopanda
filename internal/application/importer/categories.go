package importer

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	importctx "github.com/akarso/shopanda/internal/application/importctx"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/platform/id"
)

// CategoryResult holds the summary of a category import run.
type CategoryResult struct {
	Created   int
	Updated   int
	Skipped   int
	Errors    []string
	RowErrors []importctx.ImportError
	Warnings  []string
}

// CategoryImporter imports categories from CSV.
type CategoryImporter struct {
	categories catalog.CategoryRepository
	rowHooks   *RowHookRunner
	// sourceLines is set by CatalogImporter (see sourceLine).
	sourceLines []int
}

// NewCategoryImporter creates a CategoryImporter.
func NewCategoryImporter(categories catalog.CategoryRepository) *CategoryImporter {
	return &CategoryImporter{categories: categories}
}

// WithRowHooks wires import row hooks invoked after header validation and before persist.
func (imp *CategoryImporter) WithRowHooks(registry *importctx.Registry) *CategoryImporter {
	imp.rowHooks = NewRowHookRunner(registry)
	return imp
}

type catRow struct {
	lineNum    int
	name       string
	slug       string
	parentSlug string
	position   int
}

// Import reads CSV rows from r and persists categories.
//
// Required columns: name, slug.
// Optional columns: parent_slug, position.
//
// parent_slug references another category by slug (from the same file or
// already existing in the database). Categories are inserted in topological
// order so that parents are created before their children.
// When a slug already exists in the database the row updates the category
// instead of creating a new one.
func (imp *CategoryImporter) Import(ctx context.Context, r io.Reader) (*CategoryResult, error) {
	reader := csv.NewReader(r)
	reader.TrimLeadingSpace = true

	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("category import: read header: %w", err)
	}

	colIdx := make(map[string]int, len(header))
	for i, h := range header {
		colIdx[strings.TrimSpace(strings.ToLower(h))] = i
	}

	_, hasName := colIdx["name"]
	_, hasSlug := colIdx["slug"]
	if !hasName || !hasSlug {
		return nil, fmt.Errorf("category import: CSV must have 'name' and 'slug' columns")
	}

	_, hasParentSlug := colIdx["parent_slug"]
	_, hasPosition := colIdx["position"]

	// Parse all rows.
	var rows []catRow
	csvLine := 1 // header is line 1

	result := &CategoryResult{}
	var parseErrors []string

	var parseWarnings []string

	for {
		csvLine++
		lineNum := sourceLine(imp.sourceLines, csvLine)
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil && !errors.Is(err, csv.ErrFieldCount) {
			parseErrors = append(parseErrors, fmt.Sprintf("line %d: %v", lineNum, err))
			continue
		}
		if errors.Is(err, csv.ErrFieldCount) {
			parseWarnings = append(parseWarnings, fmt.Sprintf("line %d: %v", lineNum, err))
		}

		rowMap := RecordToRow(record, colIdx)
		if imp.rowHooks != nil {
			var cont bool
			rowMap, cont = HandleRowHookOutcome(lineNum, imp.rowHooks.Invoke(ctx, importctx.EntityCategory, lineNum, rowMap), &result.Skipped, &result.Errors, &result.RowErrors)
			if !cont {
				continue
			}
		}

		name := colValRow(rowMap, "name")
		slug := colValRow(rowMap, "slug")

		parentSlug := ""
		if hasParentSlug {
			parentSlug = colValRow(rowMap, "parent_slug")
		}

		position := 0
		if hasPosition {
			posStr := colValRow(rowMap, "position")
			if posStr != "" {
				p, pErr := strconv.Atoi(posStr)
				if pErr != nil {
					parseErrors = append(parseErrors, fmt.Sprintf("line %d: invalid position %q", lineNum, posStr))
					continue
				}
				position = p
			}
		}

		rows = append(rows, catRow{
			lineNum:    lineNum,
			name:       name,
			slug:       slug,
			parentSlug: parentSlug,
			position:   position,
		})
	}

	result.Errors = append(result.Errors, parseErrors...)
	result.Skipped += len(parseErrors)
	result.Warnings = append(result.Warnings, parseWarnings...)

	// Track slugs that failed so dependents are rejected.
	failedSlugs := make(map[string]struct{})

	// Deduplicate first: last row wins for the same slug.
	bySlug := make(map[string]catRow)
	var order []string
	for _, row := range rows {
		if _, exists := bySlug[row.slug]; !exists {
			order = append(order, row.slug)
		}
		bySlug[row.slug] = row
	}

	// Validate required fields on the final (deduplicated) rows.
	validBySlug := make(map[string]catRow)
	var validOrder []string
	for _, slug := range order {
		row := bySlug[slug]
		if row.name == "" || row.slug == "" {
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: name and slug are required", row.lineNum))
			result.Skipped++
			failedSlugs[slug] = struct{}{}
			continue
		}
		validBySlug[slug] = row
		validOrder = append(validOrder, slug)
	}

	// Topological sort: parents before children.
	sorted, err := catTopoSort(validOrder, validBySlug)
	if err != nil {
		return nil, fmt.Errorf("category import: %w", err)
	}

	// Resolve parent slugs and upsert.
	slugToID := make(map[string]string)

	for _, slug := range sorted {
		row := validBySlug[slug]

		// Resolve parent.
		var parentID *string
		if row.parentSlug != "" {
			if _, failed := failedSlugs[row.parentSlug]; failed {
				result.Errors = append(result.Errors, fmt.Sprintf("line %d: parent slug %q failed earlier", row.lineNum, row.parentSlug))
				result.Skipped++
				failedSlugs[slug] = struct{}{}
				continue
			}
			if pid, ok := slugToID[row.parentSlug]; ok {
				parentID = &pid
			} else {
				parent, fErr := imp.categories.FindBySlug(ctx, row.parentSlug)
				if fErr != nil {
					result.Errors = append(result.Errors, fmt.Sprintf("line %d: find parent %q: %v", row.lineNum, row.parentSlug, fErr))
					result.Skipped++
					failedSlugs[slug] = struct{}{}
					continue
				}
				if parent == nil {
					result.Errors = append(result.Errors, fmt.Sprintf("line %d: parent slug %q not found", row.lineNum, row.parentSlug))
					result.Skipped++
					failedSlugs[slug] = struct{}{}
					continue
				}
				pid := parent.ID
				parentID = &pid
				slugToID[row.parentSlug] = parent.ID
			}
		}

		// Check if category already exists.
		existing, fErr := imp.categories.FindBySlug(ctx, slug)
		if fErr != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: find category: %v", row.lineNum, fErr))
			result.Skipped++
			failedSlugs[slug] = struct{}{}
			continue
		}

		if existing != nil {
			// Detect cycle: ensure the new parent is not a descendant of this category.
			if parentID != nil {
				if cycle, cErr := imp.isDescendant(ctx, *parentID, existing.ID); cErr != nil {
					result.Errors = append(result.Errors, fmt.Sprintf("line %d: cycle check: %v", row.lineNum, cErr))
					result.Skipped++
					failedSlugs[slug] = struct{}{}
					continue
				} else if cycle {
					result.Errors = append(result.Errors, fmt.Sprintf("line %d: would create cycle by reparenting %q under its descendant %q", row.lineNum, slug, row.parentSlug))
					result.Skipped++
					failedSlugs[slug] = struct{}{}
					continue
				}
			}
			existing.Name = row.name
			existing.ParentID = parentID
			existing.Position = row.position
			if uErr := imp.categories.Update(ctx, existing); uErr != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("line %d: update category: %v", row.lineNum, uErr))
				result.Skipped++
				failedSlugs[slug] = struct{}{}
				continue
			}
			slugToID[slug] = existing.ID
			result.Updated++
		} else {
			cat, cErr := catalog.NewCategory(id.New(), row.name, slug)
			if cErr != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("line %d: new category: %v", row.lineNum, cErr))
				result.Skipped++
				failedSlugs[slug] = struct{}{}
				continue
			}
			cat.ParentID = parentID
			cat.Position = row.position
			if crErr := imp.categories.Create(ctx, &cat); crErr != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("line %d: create category: %v", row.lineNum, crErr))
				result.Skipped++
				failedSlugs[slug] = struct{}{}
				continue
			}
			slugToID[slug] = cat.ID
			result.Created++
		}
	}

	return result, nil
}

// catTopoSort returns slugs in topological order (parents before children).
// Only in-file parent references participate in the ordering; external parents
// are resolved at insert time.
func catTopoSort(order []string, bySlug map[string]catRow) ([]string, error) {
	inDegree := make(map[string]int, len(order))
	children := make(map[string][]string)

	for _, slug := range order {
		inDegree[slug] = 0
	}

	for _, slug := range order {
		row := bySlug[slug]
		if row.parentSlug != "" {
			if _, inFile := bySlug[row.parentSlug]; inFile {
				inDegree[slug]++
				children[row.parentSlug] = append(children[row.parentSlug], slug)
			}
		}
	}

	// Kahn's algorithm.
	var queue []string
	for _, slug := range order {
		if inDegree[slug] == 0 {
			queue = append(queue, slug)
		}
	}

	var sorted []string
	for len(queue) > 0 {
		slug := queue[0]
		queue = queue[1:]
		sorted = append(sorted, slug)

		for _, child := range children[slug] {
			inDegree[child]--
			if inDegree[child] == 0 {
				queue = append(queue, child)
			}
		}
	}

	if len(sorted) != len(order) {
		return nil, fmt.Errorf("cycle detected in category parent references")
	}

	return sorted, nil
}

// isDescendant walks the parent chain starting from startID and returns true
// if it encounters targetID, indicating that targetID is an ancestor of startID
// (or they are the same). This prevents creating cycles when reparenting.
func (imp *CategoryImporter) isDescendant(ctx context.Context, startID, targetID string) (bool, error) {
	seen := make(map[string]struct{})
	cur := startID
	for {
		if cur == targetID {
			return true, nil
		}
		if _, ok := seen[cur]; ok {
			return false, nil // existing cycle in DB, stop
		}
		seen[cur] = struct{}{}

		cat, err := imp.categories.FindByID(ctx, cur)
		if err != nil {
			return false, err
		}
		if cat == nil || cat.ParentID == nil {
			return false, nil
		}
		cur = *cat.ParentID
	}
}
