package importer

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	searchApp "github.com/akarso/shopanda/internal/application/search"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/platform/event"
	"golang.org/x/text/currency"
)

// catalogSKUChunk bounds one FindBySKUs call.
const catalogSKUChunk = 500

// catalogRequiredColumns must be in the header of a full catalog file.
var catalogRequiredColumns = []string{"category_name", "category_slug", "name", "slug", "sku", "quantity", "price"}

// catalogOptionalColumns may be in the header. Any other column is rejected:
// attributes, downloadable files and bundle links have their own commands.
var catalogOptionalColumns = []string{"description", "type", "status", "variant_name", "store"}

// catalogProductColumns is the header of the CSV handed to ProductImporter.
var catalogProductColumns = []string{"name", "slug", "sku", "description", "type", "status", "variant_name"}

// CatalogResult holds the summary of a full catalog import run.
type CatalogResult struct {
	Rows              int
	CategoriesCreated int
	ProductsCreated   int
	VariantsCreated   int
	StockUpdated      int
	PricesWritten     int
	CategoryLinks     int
	// Skipped counts rows with at least one error.
	Skipped  int
	Errors   []string
	Warnings []string
}

// CatalogImporter imports one file that carries the category, the product,
// the variant and the stock of each row (products_full.csv). It runs the
// category, product and stock importers on the rows of that file and links
// each product to its row's category.
type CatalogImporter struct {
	categories    catalog.CategoryRepository
	products      catalog.ProductRepository
	variants      catalog.VariantRepository
	stock         inventory.StockRepository
	assignments   catalog.ProductCategoryAssignmentRepository
	stores        store.StoreRepository
	prices        pricing.PriceRepository
	history       pricing.PriceHistoryRepository
	txStarter     TxStarter
	bus           *event.Bus
	reindex       *searchApp.ReindexService
	bundleParents catalog.BundleParentLookup
}

// NewCatalogImporter creates a CatalogImporter. products and variants must
// support WithTx and txStarter must be set (the product and stock importers
// write in transactions).
func NewCatalogImporter(
	categories catalog.CategoryRepository,
	products catalog.ProductRepository,
	variants catalog.VariantRepository,
	stock inventory.StockRepository,
	assignments catalog.ProductCategoryAssignmentRepository,
	txStarter TxStarter,
) *CatalogImporter {
	return &CatalogImporter{
		categories:  categories,
		products:    products,
		variants:    variants,
		stock:       stock,
		assignments: assignments,
		txStarter:   txStarter,
	}
}

// WithPrices wires the stores (store code → currency) and the price and
// price history repositories for the price column. Import fails closed
// without them.
func (imp *CatalogImporter) WithPrices(stores store.StoreRepository, prices pricing.PriceRepository, history pricing.PriceHistoryRepository) *CatalogImporter {
	imp.stores = stores
	imp.prices = prices
	imp.history = history
	return imp
}

// WithBus publishes catalog.EventProductCreated for each created product
// (see ProductImporter.WithBus).
func (imp *CatalogImporter) WithBus(bus *event.Bus) *CatalogImporter {
	imp.bus = bus
	return imp
}

// WithReindex triggers one scoped reindex for every product of a written row.
func (imp *CatalogImporter) WithReindex(reindex *searchApp.ReindexService) *CatalogImporter {
	imp.reindex = reindex
	return imp
}

// WithBundleParents adds parent bundles to that reindex (see StockImporter).
func (imp *CatalogImporter) WithBundleParents(lookup catalog.BundleParentLookup) *CatalogImporter {
	imp.bundleParents = lookup
	return imp
}

type catalogRow struct {
	line         int
	categoryName string
	categorySlug string
	name         string
	slug         string
	sku          string
	description  string
	productType  string
	status       string
	variantName  string
	quantity     string
	price        string
	storeCode    string

	categoryID string
	productID  string
	// storeID, currency and amount are set by resolvePrices when price is
	// not blank.
	storeID  string
	currency string
	amount   int64
}

// catalogRun is the state of one Import call.
type catalogRun struct {
	rows   []*catalogRow
	failed map[int]struct{}
	result *CatalogResult
}

func (run *catalogRun) fail(line int, format string, args ...interface{}) {
	run.result.Errors = append(run.result.Errors, fmt.Sprintf("line %d: ", line)+fmt.Sprintf(format, args...))
	run.failed[line] = struct{}{}
}

func (run *catalogRun) isFailed(row *catalogRow) bool {
	_, ok := run.failed[row.line]
	return ok
}

// live returns the rows without an error.
func (run *catalogRun) live() []*catalogRow {
	out := make([]*catalogRow, 0, len(run.rows))
	for _, row := range run.rows {
		if !run.isFailed(row) {
			out = append(out, row)
		}
	}
	return out
}

// addErrors adds a sub-importer's errors; each "line N:" prefix is already a
// line of the catalog file and marks that row failed.
func (run *catalogRun) addErrors(errs []string) {
	for _, msg := range errs {
		run.result.Errors = append(run.result.Errors, msg)
		if line, ok := errorLine(msg); ok {
			run.failed[line] = struct{}{}
		}
	}
}

// skipSlugSiblings skips the other rows of a product whose row failed, as
// import:products skips a slug group.
func (run *catalogRun) skipSlugSiblings() {
	failedSlugs := make(map[string]struct{})
	for _, row := range run.rows {
		if run.isFailed(row) {
			failedSlugs[row.slug] = struct{}{}
		}
	}
	for _, row := range run.rows {
		if _, ok := failedSlugs[row.slug]; ok && !run.isFailed(row) {
			run.fail(row.line, "skipped because another row for slug %q failed", row.slug)
		}
	}
}

// Import reads a full catalog CSV from r.
//
// Required columns: category_name, category_slug, name, slug, sku, quantity,
// price. Optional columns: description, type, status, variant_name, store.
// Other columns are rejected.
//
// Each row is one variant. A missing category is created (name and slug);
// an existing one is reused and not changed. Rows with the same slug are
// variants of one product, created as by import:products (create-only: an
// existing product or SKU is not changed). quantity is the stock in units
// not yet sold, written as by import:stock. price is a decimal in the
// currency of the row's store ("12.50" or "12,50"); store is a store code and
// blank means the default store (the price is stored under the default
// store's id, which its storefront reads first). A blank price writes no
// price. Each product is linked to the category of each of its rows.
//
// A row error names the file line and skips that row; an error before the
// product is written also skips the other rows of that product (as
// import:products). The import continues. Running the same file again creates
// nothing new: it sets the stock and the prices again and keeps the links.
func (imp *CatalogImporter) Import(ctx context.Context, r io.Reader) (*CatalogResult, error) {
	if err := imp.validateWiring(); err != nil {
		return nil, err
	}
	ctx = catalog.WithOperatorProductReadScope(ctx)
	run := &catalogRun{failed: make(map[int]struct{}), result: &CatalogResult{}}
	if err := run.read(r); err != nil {
		return nil, err
	}
	run.checkRows()
	if err := imp.resolvePrices(ctx, run); err != nil {
		return run.finish(), err
	}
	run.skipSlugSiblings()

	if err := imp.ensureCategories(ctx, run); err != nil {
		return run.finish(), err
	}
	run.skipSlugSiblings()

	if err := imp.ensureProducts(ctx, run); err != nil {
		return run.finish(), err
	}
	if err := imp.setStock(ctx, run); err != nil {
		return run.finish(), err
	}
	if err := imp.setPrices(ctx, run); err != nil {
		return run.finish(), err
	}
	touched := imp.linkCategories(ctx, run)
	if err := triggerTouchedReindex(imp.reindex, imp.bundleParents, touched, "catalog import"); err != nil {
		return run.finish(), err
	}
	return run.finish(), nil
}

func (imp *CatalogImporter) validateWiring() error {
	if imp.categories == nil || imp.products == nil || imp.variants == nil || imp.stock == nil || imp.assignments == nil {
		return fmt.Errorf("catalog import: categories, products, variants, stock and assignments are required")
	}
	if imp.txStarter == nil {
		return fmt.Errorf("catalog import: transaction starter is required")
	}
	if imp.stores == nil || imp.prices == nil {
		return fmt.Errorf("catalog import: stores and prices are required (WithPrices)")
	}
	return nil
}

func (run *catalogRun) read(r io.Reader) error {
	reader := csv.NewReader(r)
	reader.TrimLeadingSpace = true
	header, err := reader.Read()
	if err != nil {
		return fmt.Errorf("catalog import: read header: %w", err)
	}
	colIdx := make(map[string]int, len(header))
	for i, h := range header {
		colIdx[strings.TrimSpace(strings.ToLower(h))] = i
	}
	allowed := make(map[string]struct{})
	for _, col := range append(append([]string(nil), catalogRequiredColumns...), catalogOptionalColumns...) {
		allowed[col] = struct{}{}
	}
	for col := range colIdx {
		if _, ok := allowed[col]; !ok {
			return fmt.Errorf("catalog import: unknown column %q (attributes, downloadable files and bundles use their own commands)", col)
		}
	}
	for _, col := range catalogRequiredColumns {
		if _, ok := colIdx[col]; !ok {
			return fmt.Errorf("catalog import: missing required column %q", col)
		}
	}

	line := 1 // header
	for {
		line++
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		run.result.Rows++
		if err != nil && !errors.Is(err, csv.ErrFieldCount) {
			run.fail(line, "%v", err)
			continue
		}
		row := RecordToRow(record, colIdx)
		run.rows = append(run.rows, &catalogRow{
			line:         line,
			categoryName: colValRow(row, "category_name"),
			categorySlug: colValRow(row, "category_slug"),
			name:         colValRow(row, "name"),
			slug:         colValRow(row, "slug"),
			sku:          colValRow(row, "sku"),
			description:  colValRow(row, "description"),
			productType:  colValRow(row, "type"),
			status:       colValRow(row, "status"),
			variantName:  colValRow(row, "variant_name"),
			quantity:     colValRow(row, "quantity"),
			price:        colValRow(row, "price"),
			storeCode:    colValRow(row, "store"),
		})
	}
	return nil
}

// checkRows rejects rows the sub-importers would not catch before a write.
func (run *catalogRun) checkRows() {
	seenSKU := make(map[string]int)
	for _, row := range run.rows {
		if row.name == "" || row.slug == "" || row.sku == "" {
			run.fail(row.line, "name, slug, and sku are required")
			continue
		}
		if row.categorySlug == "" {
			run.fail(row.line, "category_slug is required")
			continue
		}
		qty, err := strconv.Atoi(row.quantity)
		if err != nil {
			run.fail(row.line, "invalid quantity %q", row.quantity)
			continue
		}
		if qty < 0 {
			run.fail(row.line, "negative quantity %d", qty)
			continue
		}
		if first, dup := seenSKU[row.sku]; dup {
			run.fail(row.line, "sku %q repeats line %d", row.sku, first)
			continue
		}
		seenSKU[row.sku] = row.line
	}
}

// ensureCategories creates the missing categories with CategoryImporter and
// sets each live row's categoryID. An existing category is not changed.
func (imp *CatalogImporter) ensureCategories(ctx context.Context, run *catalogRun) error {
	ids := make(map[string]string)
	missing := make(map[string]*catalogRow) // slug → first row
	var missingOrder []string
	for _, row := range run.live() {
		if _, seen := ids[row.categorySlug]; seen {
			continue
		}
		if _, seen := missing[row.categorySlug]; seen {
			continue
		}
		cat, err := imp.categories.FindBySlug(ctx, row.categorySlug)
		if err != nil {
			return fmt.Errorf("catalog import: find category %q: %w", row.categorySlug, err)
		}
		if cat != nil {
			ids[row.categorySlug] = cat.ID
			continue
		}
		missing[row.categorySlug] = row
		missingOrder = append(missingOrder, row.categorySlug)
	}

	if len(missingOrder) > 0 {
		var lines []int
		var records [][]string
		for _, slug := range missingOrder {
			row := missing[slug]
			lines = append(lines, row.line)
			records = append(records, []string{row.categoryName, slug})
		}
		sub := NewCategoryImporter(imp.categories)
		sub.sourceLines = lines
		res, err := sub.Import(ctx, catalogCSV([]string{"name", "slug"}, records))
		if err != nil {
			return fmt.Errorf("catalog import: categories: %w", err)
		}
		run.result.CategoriesCreated += res.Created
		run.addErrors(res.Errors)
		run.result.Warnings = append(run.result.Warnings, res.Warnings...)
		for _, slug := range missingOrder {
			cat, err := imp.categories.FindBySlug(ctx, slug)
			if err != nil {
				return fmt.Errorf("catalog import: find category %q: %w", slug, err)
			}
			if cat != nil {
				ids[slug] = cat.ID
			}
		}
	}

	for _, row := range run.live() {
		id, ok := ids[row.categorySlug]
		if !ok {
			run.fail(row.line, "category %q was not created", row.categorySlug)
			continue
		}
		row.categoryID = id
	}
	return nil
}

// ensureProducts creates new products and variants with ProductImporter and
// sets each live row's productID. A SKU already on the row's product is
// kept as is; a SKU on another product is a row error.
func (imp *CatalogImporter) ensureProducts(ctx context.Context, run *catalogRun) error {
	productBySlug := make(map[string]*catalog.Product)
	findProduct := func(slug string) (*catalog.Product, error) {
		if p, ok := productBySlug[slug]; ok && p != nil {
			return p, nil
		}
		p, err := imp.products.FindBySlug(ctx, slug)
		if err != nil {
			return nil, fmt.Errorf("catalog import: find product %q: %w", slug, err)
		}
		productBySlug[slug] = p
		return p, nil
	}

	existing, err := imp.findVariants(ctx, run.live())
	if err != nil {
		return err
	}
	for _, row := range run.live() {
		v := existing[row.sku]
		if v == nil {
			continue
		}
		p, err := findProduct(row.slug)
		if err != nil {
			return err
		}
		if p == nil || p.ID != v.ProductID {
			run.fail(row.line, "sku %q belongs to another product", row.sku)
		}
	}
	run.skipSlugSiblings()

	var lines []int
	var records [][]string
	for _, row := range run.live() {
		if existing[row.sku] != nil {
			continue
		}
		lines = append(lines, row.line)
		records = append(records, []string{row.name, row.slug, row.sku, row.description, row.productType, row.status, row.variantName})
	}

	if len(records) > 0 {
		sub := NewProductImporter(imp.products, imp.variants, imp.txStarter).WithBus(imp.bus)
		sub.sourceLines = lines
		res, err := sub.Import(ctx, catalogCSV(catalogProductColumns, records))
		if err != nil {
			return fmt.Errorf("catalog import: products: %w", err)
		}
		run.result.ProductsCreated += res.Products
		run.result.VariantsCreated += res.Variants
		run.addErrors(res.Errors)
	}

	saved, err := imp.findVariants(ctx, run.live())
	if err != nil {
		return err
	}
	for _, row := range run.live() {
		v := saved[row.sku]
		p, err := findProduct(row.slug)
		if err != nil {
			return err
		}
		if v == nil || p == nil || v.ProductID != p.ID {
			run.fail(row.line, "variant %q was not saved", row.sku)
			continue
		}
		row.productID = p.ID
	}
	return nil
}

func (imp *CatalogImporter) findVariants(ctx context.Context, rows []*catalogRow) (map[string]*catalog.Variant, error) {
	out := make(map[string]*catalog.Variant, len(rows))
	for start := 0; start < len(rows); start += catalogSKUChunk {
		end := start + catalogSKUChunk
		if end > len(rows) {
			end = len(rows)
		}
		skus := make([]string, 0, end-start)
		for _, row := range rows[start:end] {
			skus = append(skus, row.sku)
		}
		found, err := imp.variants.FindBySKUs(ctx, skus)
		if err != nil {
			return nil, fmt.Errorf("catalog import: find variants: %w", err)
		}
		for sku, v := range found {
			out[sku] = v
		}
	}
	return out, nil
}

// setStock writes each live row's quantity with StockImporter (units not
// yet sold, net of holds).
func (imp *CatalogImporter) setStock(ctx context.Context, run *catalogRun) error {
	var lines []int
	var records [][]string
	for _, row := range run.live() {
		lines = append(lines, row.line)
		records = append(records, []string{row.sku, row.quantity})
	}
	if len(records) == 0 {
		return nil
	}
	sub := NewStockImporter(imp.variants, imp.stock).WithProducts(imp.products).WithTxStarter(imp.txStarter)
	sub.sourceLines = lines
	res, err := sub.Import(ctx, catalogCSV([]string{"sku", "quantity"}, records))
	if res != nil {
		run.result.StockUpdated += res.Updated
		run.addErrors(res.Errors)
	}
	if err != nil {
		return fmt.Errorf("catalog import: %w", err)
	}
	return nil
}

// linkCategories links each written product to its rows' categories and
// returns the touched product IDs. A row whose stock failed is still linked:
// its product and variant exist.
func (imp *CatalogImporter) linkCategories(ctx context.Context, run *catalogRun) map[string]struct{} {
	touched := make(map[string]struct{})
	linked := make(map[[2]string]error)
	for _, row := range run.rows {
		if row.productID == "" || row.categoryID == "" {
			continue
		}
		touched[row.productID] = struct{}{}
		key := [2]string{row.productID, row.categoryID}
		err, done := linked[key]
		if !done {
			err = imp.assignments.AssignCategory(ctx, row.productID, row.categoryID)
			linked[key] = err
			if err == nil {
				run.result.CategoryLinks++
			}
		}
		if err != nil {
			run.fail(row.line, "link category %q: %v", row.categorySlug, err)
		}
	}
	return touched
}

// resolvePrices checks each live row's price before any write: the store
// code (blank = default store) must exist and the price must be a decimal
// in that store's currency. A blank price writes no price.
func (imp *CatalogImporter) resolvePrices(ctx context.Context, run *catalogRun) error {
	byCode := make(map[string]*store.Store)
	var defaultStore *store.Store
	defaultLoaded := false
	for _, row := range run.live() {
		if row.price == "" {
			continue
		}
		var st *store.Store
		if row.storeCode == "" {
			if !defaultLoaded {
				var err error
				defaultStore, err = imp.stores.FindDefault(ctx)
				if err != nil {
					return fmt.Errorf("catalog import: find default store: %w", err)
				}
				defaultLoaded = true
			}
			if defaultStore == nil {
				run.fail(row.line, "store is blank and there is no default store")
				continue
			}
			st = defaultStore
		} else {
			cached, ok := byCode[row.storeCode]
			if !ok {
				var err error
				cached, err = imp.stores.FindByCode(ctx, row.storeCode)
				if err != nil {
					return fmt.Errorf("catalog import: find store %q: %w", row.storeCode, err)
				}
				byCode[row.storeCode] = cached
			}
			if cached == nil {
				run.fail(row.line, "unknown store %q", row.storeCode)
				continue
			}
			st = cached
		}
		amount, err := parseStorePrice(row.price, currencyExponent(st.Currency))
		if err != nil {
			run.fail(row.line, "invalid price %q for currency %s: %v", row.price, st.Currency, err)
			continue
		}
		row.storeID = st.ID
		row.currency = st.Currency
		row.amount = amount
	}
	return nil
}

// setPrices writes each live row's price with PriceImporter, under the
// row's store (the default store's id when the store column is blank).
// No per-row price event: the import triggers one reindex at the end.
func (imp *CatalogImporter) setPrices(ctx context.Context, run *catalogRun) error {
	var lines []int
	var records [][]string
	for _, row := range run.live() {
		if row.price == "" {
			continue
		}
		lines = append(lines, row.line)
		records = append(records, []string{row.sku, row.currency, strconv.FormatInt(row.amount, 10), row.storeID})
	}
	if len(records) == 0 {
		return nil
	}
	sub := NewPriceImporter(imp.variants, imp.prices, imp.history, imp.txStarter, nil).WithProducts(imp.products)
	sub.sourceLines = lines
	res, err := sub.Import(ctx, catalogCSV([]string{"sku", "currency", "amount", "store_id"}, records))
	if err != nil {
		return fmt.Errorf("catalog import: prices: %w", err)
	}
	run.result.PricesWritten += res.Created + res.Updated
	run.addErrors(res.Errors)
	return nil
}

// parseStorePrice converts a decimal price ("12.50" or "12,50") to minor
// units: digits with at most one decimal separator and at most exponent
// digits after it. Thousands separators and spaces are rejected, so "1 200,00"
// and "1,200.00" are errors. Zero is allowed (as in import:prices).
func parseStorePrice(s string, exponent int) (int64, error) {
	if strings.Count(s, ".")+strings.Count(s, ",") > 1 {
		return 0, errors.New("use one decimal separator and no thousands separator")
	}
	intPart, frac := s, ""
	if i := strings.IndexAny(s, ".,"); i >= 0 {
		intPart, frac = s[:i], s[i+1:]
		if frac == "" {
			return 0, errors.New("no digits after the decimal separator")
		}
	}
	if intPart == "" {
		return 0, errors.New("no digits before the decimal separator")
	}
	if len(frac) > exponent {
		return 0, fmt.Errorf("at most %d decimal places", exponent)
	}
	digits := intPart + frac + strings.Repeat("0", exponent-len(frac))
	for _, r := range digits {
		if r < '0' || r > '9' {
			return 0, errors.New("only digits and one decimal separator are allowed")
		}
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, errors.New("price is too large")
	}
	return n, nil
}

// currencyExponent returns the ISO 4217 minor-unit digits of code (EUR 2,
// JPY 0, KWD 3). A code the ISO table does not know gets 2, the number of
// decimals the storefront shows.
func currencyExponent(code string) int {
	unit, err := currency.ParseISO(code)
	if err != nil {
		return 2
	}
	scale, _ := currency.Standard.Rounding(unit)
	return scale
}

// finish sorts errors by line and counts skipped rows.
func (run *catalogRun) finish() *CatalogResult {
	sort.SliceStable(run.result.Errors, func(i, j int) bool {
		li, oki := errorLine(run.result.Errors[i])
		lj, okj := errorLine(run.result.Errors[j])
		if oki != okj {
			return oki
		}
		return li < lj
	})
	run.result.Skipped = len(run.failed)
	return run.result
}

// catalogCSV renders records as a CSV with header for a sub-importer.
func catalogCSV(header []string, records [][]string) io.Reader {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write(header)
	_ = w.WriteAll(records) // bytes.Buffer writes do not fail
	return &buf
}

// sourceLine maps line n of a CSV built by CatalogImporter (header = 1) to
// the line of the catalog file its row came from. Without a map (every
// other caller) it returns n.
func sourceLine(lines []int, n int) int {
	if i := n - 2; i >= 0 && i < len(lines) {
		return lines[i]
	}
	return n
}

// errorLine reads the line number of a "line N: ..." row error.
func errorLine(msg string) (int, bool) {
	rest, ok := strings.CutPrefix(msg, "line ")
	if !ok {
		return 0, false
	}
	num, _, ok := strings.Cut(rest, ":")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(num)
	if err != nil {
		return 0, false
	}
	return n, true
}
