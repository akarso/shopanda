package exporter

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	exportctx "github.com/akarso/shopanda/internal/application/exportctx"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

// productCSVBaseHeader is the fixed product/variant identity columns. Attribute
// keys that collide with these names (case-insensitive, trimmed — matching
// import header normalization) are omitted from the CSV (PR-1052).
var productCSVBaseHeader = []string{
	"name", "slug", "sku", "description", "type", "status",
	"pricing_mode", "stock_mode", "explode_order_lines", "requires_linked_parent",
	"visibility_catalog", "visibility_search", "visibility_individually", "visibility_purchasable",
	"has_weight", "weight_kg", "tax_class", "attribute_group", "image_url", "gallery_images", "upsells", "cross_sells",
	"documents", "track_stock", "variant_name", "variant_weight_kg",
}

// productCSVLbColumns are the pound weight columns (PR-2215). They replace
// weight_kg and variant_weight_kg in an export WithWeightUnit("lb"), and are
// reserved (never attribute columns) either way, like the import.
var productCSVLbColumns = map[string]string{
	"weight_kg":         "weight_lb",
	"variant_weight_kg": "variant_weight_lb",
}

func productCSVHeaderKey(s string) string {
	return strings.TrimSpace(strings.ToLower(s))
}

func isReservedProductCSVColumn(baseColumns map[string]struct{}, key string) bool {
	_, ok := baseColumns[productCSVHeaderKey(key)]
	return ok
}

// Result holds the summary of an export run.
type Result struct {
	Products  int
	Variants  int
	Skipped   int
	Errors    []string
	Warnings  []string
	RowErrors []exportctx.ExportError
}

// ProductExporter writes products and their variants to CSV.
type ProductExporter struct {
	products   catalog.ProductRepository
	variants   catalog.VariantRepository
	rowHooks   *RowHookRunner
	relations  RelationLister
	documents  DocumentLister
	stock      StockSettingsLister
	weightUnit string
}

// WithWeightUnit writes weights in the shop unit (PR-2215): "lb" writes
// weight_lb and variant_weight_lb in pounds with up to 3 decimals; anything
// else keeps weight_kg and variant_weight_kg.
func (exp *ProductExporter) WithWeightUnit(unit string) *ProductExporter {
	exp.weightUnit = unit
	return exp
}

// RelationLister reads related-product lists for many products.
// *postgres.ProductRelationRepo implements it.
type RelationLister interface {
	ListRelatedForProducts(ctx context.Context, productIDs []string, kind catalog.RelationKind) (map[string][]string, error)
}

// WithRelations fills the upsells and cross_sells columns (PR-2132). Without
// it they are empty.
func (exp *ProductExporter) WithRelations(relations RelationLister) *ProductExporter {
	exp.relations = relations
	return exp
}

// NewProductExporter creates a ProductExporter.
func NewProductExporter(products catalog.ProductRepository, variants catalog.VariantRepository) *ProductExporter {
	return &ProductExporter{products: products, variants: variants}
}

// WithRowHooks wires export row hooks invoked before CSV write.
func (exp *ProductExporter) WithRowHooks(registry *exportctx.Registry) *ProductExporter {
	exp.rowHooks = NewRowHookRunner(registry)
	return exp
}

// pageSize controls how many products are fetched per page.
const pageSize = 100

// Export writes all products and their variants to w in CSV format.
//
// CSV columns: name, slug, sku, description, type, status, pricing_mode, stock_mode,
// explode_order_lines, requires_linked_parent, visibility_catalog/search/
// individually/purchasable, has_weight, weight_kg, tax_class (empty = shop
// default, PR-1913j), attribute_group (empty = none, PR-2157b), image_url, gallery_images
// ("|"-separated URLs), upsells, cross_sells ("|"-separated related product
// slugs), documents (PR-1962c3: "|"-separated PDF URLs, each with
// "::Title" when it has a default title), track_stock (PR-1982d: on, off or
// empty when the product follows the shop), variant_name, variant_weight_kg (kg with a dot, empty = none;
// weight_lb / variant_weight_lb instead WithWeightUnit("lb")), plus
// any attribute keys found across all
// variants. Attribute columns are sorted alphabetically. Mode columns export
// the stored values (empty pricing/stock → fixed, empty explode → false,
// empty visibility axis → auto, empty status → draft). Attribute keys that match
// those headers are omitted.
func (exp *ProductExporter) Export(ctx context.Context, w io.Writer) (*Result, error) {
	ctx = catalog.WithOperatorProductReadScope(ctx)
	// 1. Collect all products and variants.
	type row struct {
		product catalog.Product
		variant catalog.Variant
	}
	var rows []row
	var listed []catalog.Product
	attrKeys := make(map[string]struct{})

	offset := 0
	for {
		products, err := exp.products.List(ctx, catalog.ListFilter{Offset: offset, Limit: pageSize})
		if err != nil {
			return nil, fmt.Errorf("export: list products: %w", err)
		}
		if len(products) == 0 {
			break
		}
		listed = append(listed, products...)
		for _, p := range products {
			vOffset := 0
			for {
				variants, err := exp.variants.ListByProductID(ctx, p.ID, vOffset, pageSize)
				if err != nil {
					return nil, fmt.Errorf("export: list variants for product %q: %w", p.Slug, err)
				}
				for _, v := range variants {
					rows = append(rows, row{product: p, variant: v})
					for k := range v.Attributes {
						attrKeys[k] = struct{}{}
					}
				}
				if len(variants) < pageSize {
					break
				}
				vOffset += len(variants)
			}
		}
		if len(products) < pageSize {
			break
		}
		offset += len(products)
	}

	related, err := exp.relationCells(ctx, listed)
	if err != nil {
		return nil, err
	}
	documents, err := exp.documentCells(ctx, listed)
	if err != nil {
		return nil, err
	}
	trackStock, err := exp.trackStockCells(ctx, listed)
	if err != nil {
		return nil, err
	}

	// 2. Sort attribute keys for deterministic column order.
	// Keys that collide with productCSVBaseHeader are omitted so they cannot
	// overwrite taxonomy/identity cells or duplicate header names (PR-1052).
	baseColumns := make(map[string]struct{}, len(productCSVBaseHeader)+len(productCSVLbColumns))
	for _, col := range productCSVBaseHeader {
		baseColumns[productCSVHeaderKey(col)] = struct{}{}
	}
	for _, col := range productCSVLbColumns {
		baseColumns[col] = struct{}{}
	}
	var omittedReserved []string
	sortedAttrs := make([]string, 0, len(attrKeys))
	for k := range attrKeys {
		if isReservedProductCSVColumn(baseColumns, k) {
			omittedReserved = append(omittedReserved, k) // original spelling for operators
			continue
		}
		sortedAttrs = append(sortedAttrs, k)
	}
	sort.Strings(sortedAttrs)
	sort.Strings(omittedReserved)

	inLb := exp.weightUnit == "lb"
	baseHeader := make([]string, 0, len(productCSVBaseHeader)+len(sortedAttrs))
	for _, col := range productCSVBaseHeader {
		if lb, ok := productCSVLbColumns[col]; ok && inLb {
			col = lb
		}
		baseHeader = append(baseHeader, col)
	}
	baseHeader = append(baseHeader, sortedAttrs...)

	// 3. Run row hooks and collect processed rows.
	type exportRow struct {
		productID string
		row       map[string]string
	}
	processed := make([]exportRow, 0, len(rows))
	result := &Result{}
	if len(omittedReserved) > 0 {
		// Non-fatal: CSV was written; operators must rename attrs to round-trip them.
		result.Warnings = append(result.Warnings, fmt.Sprintf(
			"omitted reserved attribute keys from CSV (rename attributes to export them): %s",
			strings.Join(omittedReserved, ", "),
		))
	}
	rowIndex := 0
	for _, r := range rows {
		productType := string(r.product.Type)
		if productType == "" {
			productType = string(catalog.TypeSimple)
		}
		// Invalid Type/Status are emitted as-is so re-import fails closed rather
		// than silently rewriting unexpected values to simple/draft.
		vis := r.product.VisibilityModes
		rowMap := map[string]string{
			"name":                    r.product.Name,
			"slug":                    r.product.Slug,
			"sku":                     r.variant.SKU,
			"description":             r.product.Description,
			"type":                    productType,
			"status":                  exportMode(string(r.product.Status), string(catalog.StatusDraft)),
			"pricing_mode":            exportMode(string(r.product.PricingMode), string(catalog.PricingModeFixed)),
			"stock_mode":              exportMode(string(r.product.StockMode), string(catalog.StockModeFixed)),
			"explode_order_lines":     strconv.FormatBool(r.product.ExplodeOrderLines),
			"requires_linked_parent":  strconv.FormatBool(r.product.RequiresLinkedParent),
			"visibility_catalog":      exportMode(string(vis.Catalog), string(catalog.VisibilityModeAuto)),
			"visibility_search":       exportMode(string(vis.Search), string(catalog.VisibilityModeAuto)),
			"visibility_individually": exportMode(string(vis.Individually), string(catalog.VisibilityModeAuto)),
			"visibility_purchasable":  exportMode(string(vis.Purchasable), string(catalog.VisibilityModeAuto)),
			"has_weight":              strconv.FormatBool(r.product.HasWeight),
			"weight_kg":               exportWeightKg(r.product.WeightGrams),
			"tax_class":               r.product.TaxClass,
			"attribute_group":         r.product.AttributeGroup,
			"image_url":               catalog.ProductImageURL(r.product.Attributes),
			"gallery_images":          exportGalleryURLs(r.product.Attributes),
			"upsells":                 related[r.product.ID][0],
			"cross_sells":             related[r.product.ID][1],
			"documents":               documents[r.product.ID],
			"track_stock":             trackStock[r.product.ID],
			"variant_name":            r.variant.Name,
			"variant_weight_kg":       exportWeightKg(r.variant.WeightGrams),
		}
		if inLb {
			delete(rowMap, "weight_kg")
			delete(rowMap, "variant_weight_kg")
			rowMap["weight_lb"] = exportWeightLb(r.product.WeightGrams)
			rowMap["variant_weight_lb"] = exportWeightLb(r.variant.WeightGrams)
		}
		for k := range attrKeys {
			if isReservedProductCSVColumn(baseColumns, k) {
				continue
			}
			rowMap[k] = formatAttrValue(r.variant.Attributes[k])
		}
		rowIndex++
		if exp.rowHooks != nil && exp.rowHooks.Enabled() {
			var cont bool
			rowMap, cont = HandleRowHookOutcome(rowIndex, exp.rowHooks.Invoke(ctx, exportctx.EntityProduct, rowIndex, rowMap), &result.Skipped, &result.Errors, &result.RowErrors)
			if !cont {
				continue
			}
		}
		processed = append(processed, exportRow{productID: r.product.ID, row: rowMap})
	}

	rowMaps := make([]map[string]string, len(processed))
	for i, p := range processed {
		rowMaps[i] = p.row
	}
	header := MergeExtraColumns(baseHeader, rowMaps)

	// 4. Write CSV.
	writer := csv.NewWriter(w)
	if err := writer.Write(header); err != nil {
		return nil, fmt.Errorf("export: write header: %w", err)
	}

	seen := make(map[string]struct{})
	for _, p := range processed {
		if err := writer.Write(RowToRecord(header, p.row)); err != nil {
			return nil, fmt.Errorf("export: write row: %w", err)
		}
		if _, ok := seen[p.productID]; !ok {
			seen[p.productID] = struct{}{}
			result.Products++
		}
		result.Variants++
	}

	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, fmt.Errorf("export: flush csv: %w", err)
	}

	return result, nil
}

// relationCells returns each exported product's upsells and cross_sells as
// "|"-joined slugs. Related ids outside the export are left out.
func (exp *ProductExporter) relationCells(ctx context.Context, products []catalog.Product) (map[string][2]string, error) {
	out := map[string][2]string{}
	if exp.relations == nil || len(products) == 0 {
		return out, nil
	}
	slugByID := make(map[string]string, len(products))
	ids := make([]string, 0, len(products))
	for _, p := range products {
		if _, ok := slugByID[p.ID]; !ok {
			slugByID[p.ID] = p.Slug
			ids = append(ids, p.ID)
		}
	}
	for i, kind := range []catalog.RelationKind{catalog.RelationUpsell, catalog.RelationCrossSell} {
		lists, err := exp.relations.ListRelatedForProducts(ctx, ids, kind)
		if err != nil {
			return nil, fmt.Errorf("export: list %s: %w", kind, err)
		}
		for productID, related := range lists {
			slugs := make([]string, 0, len(related))
			for _, id := range related {
				if slug, ok := slugByID[id]; ok {
					slugs = append(slugs, slug)
				}
			}
			cells := out[productID]
			cells[i] = strings.Join(slugs, "|")
			out[productID] = cells
		}
	}
	return out, nil
}

// DocumentLister reads a product's documents with their file URLs.
// *catalog.ProductDocuments (application) implements it.
type DocumentLister interface {
	List(ctx context.Context, productID string) ([]catalogapp.ProductDocumentView, error)
}

// WithDocuments fills the documents column (PR-1962c3). Without it the
// column stays empty.
func (exp *ProductExporter) WithDocuments(documents DocumentLister) *ProductExporter {
	exp.documents = documents
	return exp
}

// documentCells returns the documents cell of each product that lists any:
// URLs in order, "URL::Title" when the default title is set ("|" in a
// title becomes "/"). A file without a public URL is left out.
func (exp *ProductExporter) documentCells(ctx context.Context, products []catalog.Product) (map[string]string, error) {
	out := map[string]string{}
	if exp.documents == nil {
		return out, nil
	}
	for _, p := range products {
		views, err := exp.documents.List(ctx, p.ID)
		if err != nil {
			return nil, fmt.Errorf("export: list documents of %s: %w", p.Slug, err)
		}
		parts := make([]string, 0, len(views))
		for _, v := range views {
			if v.URL == "" {
				continue
			}
			part := v.URL
			if v.Title != "" {
				part += "::" + catalog.CSVDocumentTitle(v.Title)
			}
			parts = append(parts, part)
		}
		out[p.ID] = strings.Join(parts, "|")
	}
	return out, nil
}

func exportWeightKg(g *int64) string {
	if g == nil {
		return ""
	}
	return catalog.FormatWeightKg(*g)
}

func exportWeightLb(g *int64) string {
	if g == nil {
		return ""
	}
	return catalog.FormatWeightLb(*g)
}

func exportGalleryURLs(attrs map[string]interface{}) string {
	images := catalog.ProductGalleryImages(attrs)
	urls := make([]string, len(images))
	for i, img := range images {
		urls[i] = img.URL
	}
	return strings.Join(urls, "|")
}

func exportMode(stored, fallback string) string {
	if strings.TrimSpace(stored) == "" {
		return fallback
	}
	return stored
}

// formatAttrValue converts an attribute value to its CSV string representation.
func formatAttrValue(v interface{}) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	case int:
		return strconv.Itoa(val)
	case int64:
		return strconv.FormatInt(val, 10)
	case bool:
		if val {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprintf("%v", val)
	}
}
