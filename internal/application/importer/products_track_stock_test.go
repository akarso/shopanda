package importer_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
)

type memStockSettings struct {
	stored  map[string]inventory.ProductStockSettings
	saved   map[string]inventory.ProductStockSettings
	getErr  error
	saveErr error
}

func (m *memStockSettings) GetProductStockSettings(_ context.Context, productID string) (inventory.ProductStockSettings, error) {
	if m.getErr != nil {
		return inventory.ProductStockSettings{}, m.getErr
	}
	s, ok := m.stored[productID]
	if !ok {
		s.ProductID = productID
	}
	return s, nil
}

func (m *memStockSettings) SaveProductStockSettings(_ context.Context, s inventory.ProductStockSettings) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	if m.saved == nil {
		m.saved = map[string]inventory.ProductStockSettings{}
	}
	m.saved[s.ProductID] = s
	return nil
}

func importTrackStockCSV(t *testing.T, csv string, existing *catalog.Product, store importer.StockSettingsStore) (*importer.Result, *mockProductRepo) {
	t.Helper()
	prodRepo := &mockProductRepo{findBySlugFn: func(_ context.Context, slug string) (*catalog.Product, error) {
		if existing != nil && slug == existing.Slug {
			return existing, nil
		}
		return nil, nil
	}}
	imp := importer.NewProductImporter(prodRepo, &mockVariantRepo{}, nil)
	if store != nil {
		imp = imp.WithStockSettings(store)
	}
	result, err := imp.Import(context.Background(), strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	return result, prodRepo
}

// PR-1982d: track_stock sets a new product's choice (any case, repeated on
// every row); empty everywhere follows the shop and stores nothing.
func TestImport_TrackStockOnCreate(t *testing.T) {
	csv := "name,slug,sku,track_stock\n" +
		"Print,print,P-A4,OFF\n" +
		"Print,print,P-A3,off\n" +
		"Mug,mug,M-1,on\n" +
		"Sock,sock,S-1,\n"
	store := &memStockSettings{}
	result, repo := importTrackStockCSV(t, csv, nil, store)
	if len(result.Errors) > 0 || result.Products != 3 || result.Variants != 4 {
		t.Fatalf("result = %+v", result)
	}
	ids := createdIDs(repo)
	if got := store.saved[ids["print"]]; got.TrackStock != inventory.TrackStockOff || got.ProductID != ids["print"] {
		t.Fatalf("print = %+v", got)
	}
	if got := store.saved[ids["mug"]]; got.TrackStock != inventory.TrackStockOn {
		t.Fatalf("mug = %+v", got)
	}
	if _, ok := store.saved[ids["sock"]]; ok || len(store.saved) != 2 {
		t.Fatalf("saved = %+v", store.saved)
	}
}

// Saving keeps other stock rules already stored for the product, and the
// column is never a variant attribute.
func TestImport_TrackStockKeepsOtherRules(t *testing.T) {
	limit := 3
	store := &memStockSettings{}
	prodRepo := &mockProductRepo{createFn: nil}
	prodRepo.createFn = func(_ context.Context, p *catalog.Product) error {
		prodRepo.products = append(prodRepo.products, p)
		store.stored = map[string]inventory.ProductStockSettings{p.ID: {ProductID: p.ID, Backorders: inventory.BackorderAllow, BackorderLimit: &limit}}
		return nil
	}
	vars := &mockVariantRepo{}
	_, err := importer.NewProductImporter(prodRepo, vars, nil).WithStockSettings(store).
		Import(context.Background(), strings.NewReader("name,slug,sku,colour,track_stock\nPrint,print,P1,red,off\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := store.saved[prodRepo.products[0].ID]
	if got.TrackStock != inventory.TrackStockOff || got.Backorders != inventory.BackorderAllow || got.BackorderLimit != &limit {
		t.Fatalf("saved = %+v", got)
	}
	if attrs := vars.variants[0].Attributes; len(attrs) != 1 || attrs["colour"] != "red" {
		t.Fatalf("attributes = %v", attrs)
	}
}

func TestImport_TrackStockRefused(t *testing.T) {
	for _, c := range []struct {
		name, rows, want string
	}{
		{"unknown", "Print,print,P1,no\n", `line 2: invalid track_stock "no": use on, off or leave it empty to follow the shop setting`},
		{"conflict", "Print,print,P1,on\nPrint,print,P2,off\n", `conflicting track_stock values for slug "print": off, on (empty cells count as the shop setting`},
		{"blank row", "Print,print,P1,off\nPrint,print,P2,\n", `conflicting track_stock values for slug "print": (shop setting), off`},
	} {
		store := &memStockSettings{}
		result, repo := importTrackStockCSV(t, "name,slug,sku,track_stock\n"+c.rows, nil, store)
		if len(repo.products) != 0 || len(store.saved) != 0 || !strings.Contains(strings.Join(result.Errors, "\n"), c.want) {
			t.Errorf("%s: products %d, errors %v", c.name, len(repo.products), result.Errors)
		}
	}
}

func TestImport_TrackStockNeedsStore(t *testing.T) {
	result, repo := importTrackStockCSV(t, "name,slug,sku,track_stock\nPrint,print,P1,off\nSock,sock,S1,\n", nil, nil)
	ids := createdIDs(repo)
	want := "line 2: track_stock needs the product stock settings store (not available to this import)"
	if _, made := ids["print"]; made || ids["sock"] == "" || strings.Join(result.Errors, "\n") != want {
		t.Fatalf("created %v, errors %v", ids, result.Errors)
	}
}

// An existing product keeps its choice: the same value or an empty cell is
// fine, another one is an error.
func TestImport_TrackStockOnExistingProduct(t *testing.T) {
	existing := &catalog.Product{ID: "p-print", Name: "Print", Slug: "print", Type: catalog.TypeSimple, Status: catalog.StatusDraft}
	store := &memStockSettings{stored: map[string]inventory.ProductStockSettings{"p-print": {ProductID: "p-print", TrackStock: inventory.TrackStockOff}}}
	for _, cell := range []string{"off", ""} {
		result, _ := importTrackStockCSV(t, "name,slug,sku,track_stock\nPrint,print,P1,"+cell+"\n", existing, store)
		if strings.Contains(strings.Join(result.Errors, "\n"), "track_stock") {
			t.Fatalf("%q: %v", cell, result.Errors)
		}
	}
	result, _ := importTrackStockCSV(t, "name,slug,sku,track_stock\nPrint,print,P1,on\n", existing, store)
	want := `line 2: track_stock updates via CSV are not supported (product "print" has track_stock off, CSV has "on"); change it in the product's stock settings`
	if strings.Join(result.Errors, "\n") != want || result.Skipped != 1 {
		t.Fatalf("errors %v, skipped %d", result.Errors, result.Skipped)
	}
	store.stored = nil
	result, _ = importTrackStockCSV(t, "name,slug,sku,track_stock\nPrint,print,P1,off\n", existing, store)
	if !strings.Contains(strings.Join(result.Errors, "\n"), `(product "print" follows the shop setting, CSV has "off")`) {
		t.Fatalf("inherit: %v", result.Errors)
	}
	if len(store.saved) != 0 {
		t.Fatalf("existing product written: %+v", store.saved)
	}
	store.getErr = errors.New("db down")
	result, _ = importTrackStockCSV(t, "name,slug,sku,track_stock\nPrint,print,P1,off\n", existing, store)
	if strings.Join(result.Errors, "\n") != "line 2: track_stock: load stored setting: db down" {
		t.Fatalf("get error: %v", result.Errors)
	}
}

// A save failure after create is reported on the product's lines; the
// product stays and follows the shop.
func TestImport_TrackStockSaveFailure(t *testing.T) {
	for name, store := range map[string]*memStockSettings{
		"save": {saveErr: errors.New("db down")},
		"get":  {getErr: errors.New("db down")},
	} {
		result, repo := importTrackStockCSV(t, "name,slug,sku,track_stock\nPrint,print,P1,off\nPrint,print,P2,off\n", nil, store)
		if createdIDs(repo)["print"] == "" {
			t.Fatalf("%s: product must be created", name)
		}
		want := "line 2: track_stock: save: db down\nline 3: track_stock: save: db down"
		if strings.Join(result.Errors, "\n") != want {
			t.Fatalf("%s: errors = %v", name, result.Errors)
		}
	}
}

// A product whose create fails gets no choice saved.
func TestImport_TrackStockCreateFails(t *testing.T) {
	store := &memStockSettings{}
	prodRepo := &mockProductRepo{createFn: func(context.Context, *catalog.Product) error { return errors.New("dup") }}
	if _, err := importer.NewProductImporter(prodRepo, &mockVariantRepo{}, nil).WithStockSettings(store).
		Import(context.Background(), strings.NewReader("name,slug,sku,track_stock\nPrint,print,P1,off\n")); err != nil {
		t.Fatal(err)
	}
	if len(store.saved) != 0 {
		t.Fatalf("saved = %+v", store.saved)
	}
}
