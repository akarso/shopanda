package invoice_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	appInvoice "github.com/akarso/shopanda/internal/application/invoice"
	domainInvoice "github.com/akarso/shopanda/internal/domain/invoice"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// ── fakes ───────────────────────────────────────────────────────────────

type fakeOrderRepo struct {
	orders map[string]*order.Order
}

func (f *fakeOrderRepo) FindByID(_ context.Context, id string) (*order.Order, error) {
	return f.orders[id], nil
}

func (f *fakeOrderRepo) FindByIDs(ctx context.Context, ids []string) (map[string]*order.Order, error) {
	out := make(map[string]*order.Order, len(ids))
	for _, id := range ids {
		o, err := f.FindByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if o != nil {
			out[o.ID] = o
		}
	}
	return out, nil
}
func (f *fakeOrderRepo) FindByCustomerID(context.Context, string) ([]order.Order, error) {
	return nil, nil
}
func (f *fakeOrderRepo) FindByContactEmail(context.Context, string) ([]order.Order, error) {
	return nil, nil
}
func (f *fakeOrderRepo) List(context.Context, int, int) ([]order.Order, error) {
	return nil, nil
}
func (f *fakeOrderRepo) Save(context.Context, *order.Order) error           { return nil }
func (f *fakeOrderRepo) UpdateStatus(context.Context, *order.Order) error   { return nil }
func (f *fakeOrderRepo) LinkToCustomer(context.Context, *order.Order) error { return nil }
func (f *fakeOrderRepo) LinkToCustomerByContactEmail(context.Context, string, string, time.Time) (int64, error) {
	return 0, nil
}
func (f *fakeOrderRepo) ListPaidTaxSnapshots(context.Context, time.Time, time.Time) ([]order.TaxSnapshotRow, error) {
	return nil, nil
}
func (f *fakeOrderRepo) ListCreatedSince(context.Context, time.Time, string, int) ([]order.Order, error) {
	return nil, nil
}

type fakeInvoiceRepo struct {
	saved     *domainInvoice.Invoice
	byOrder   map[string]*domainInvoice.Invoice
	byID      map[string]*domainInvoice.Invoice
	seq       int64
	deleted   []string
	saveErr   error
	deleteErr error
}

func (f *fakeInvoiceRepo) FindByID(_ context.Context, id string) (*domainInvoice.Invoice, error) {
	if f.byID != nil {
		return f.byID[id], nil
	}
	if f.saved != nil && f.saved.ID() == id {
		return f.saved, nil
	}
	return nil, nil
}
func (f *fakeInvoiceRepo) FindByOrderID(_ context.Context, orderID string) (*domainInvoice.Invoice, error) {
	if f.byOrder != nil {
		return f.byOrder[orderID], nil
	}
	return nil, nil
}
func (f *fakeInvoiceRepo) Save(ctx context.Context, inv *domainInvoice.Invoice) error {
	return f.SavePreparing(ctx, inv, nil)
}
func (f *fakeInvoiceRepo) SavePreparing(_ context.Context, inv *domainInvoice.Invoice, beforeCommit func(*domainInvoice.Invoice) error) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.seq++
	inv.SetInvoiceNumberFromDB(f.seq)
	if beforeCommit != nil {
		if err := beforeCommit(inv); err != nil {
			// Drop the in-memory row so FindByOrderID stays empty. Like
			// Postgres nextval, f.seq already advanced and is not rolled back.
			inv.SetInvoiceNumberFromDB(0)
			return err
		}
	}
	cp := *inv
	f.saved = &cp
	if f.byID == nil {
		f.byID = make(map[string]*domainInvoice.Invoice)
	}
	f.byID[inv.ID()] = &cp
	if f.byOrder == nil {
		f.byOrder = make(map[string]*domainInvoice.Invoice)
	}
	f.byOrder[inv.OrderID()] = &cp
	return nil
}
func (f *fakeInvoiceRepo) Delete(_ context.Context, id string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, id)
	if f.byID != nil {
		delete(f.byID, id)
	}
	if f.saved != nil && f.saved.ID() == id {
		if f.byOrder != nil {
			delete(f.byOrder, f.saved.OrderID())
		}
		f.saved = nil
	}
	return nil
}

type fakeRenderer struct {
	called bool
	err    error
	seller domainInvoice.SellerBlock
	format string
	zone   string
}

func (f *fakeRenderer) Render(inv domainInvoice.Invoice, seller domainInvoice.SellerBlock) ([]byte, error) {
	f.called = true
	f.seller = seller
	f.format = inv.FormatLocale()
	f.zone = inv.TimeZone()
	if f.err != nil {
		return nil, f.err
	}
	return []byte("%PDF-fake"), nil
}

type fakeSellerLoader struct {
	block domainInvoice.SellerBlock
	err   error
	calls int
}

func (f *fakeSellerLoader) InvoiceSeller(context.Context, string) (domainInvoice.SellerBlock, error) {
	f.calls++
	if f.err != nil {
		return domainInvoice.SellerBlock{}, f.err
	}
	return f.block, nil
}

type failingStorage struct {
	fakeStorage
	err error
}

func (f *failingStorage) Save(string, io.Reader) error {
	return f.err
}

type fakeStorage struct {
	saved   map[string][]byte
	deleted []string
}

func (f *fakeStorage) Name() string { return "fake" }
func (f *fakeStorage) Save(path string, file io.Reader) error {
	b, _ := io.ReadAll(file)
	if f.saved == nil {
		f.saved = make(map[string][]byte)
	}
	f.saved[path] = b
	return nil
}
func (f *fakeStorage) Delete(path string) error {
	f.deleted = append(f.deleted, path)
	if f.saved != nil {
		delete(f.saved, path)
	}
	return nil
}
func (f *fakeStorage) URL(path string) string { return "http://fake/" + path }
func (f *fakeStorage) Read(_ context.Context, path string) ([]byte, error) {
	if f.saved == nil {
		return nil, os.ErrNotExist
	}
	b, ok := f.saved[path]
	if !ok {
		return nil, os.ErrNotExist
	}
	return b, nil
}

// ── helpers ─────────────────────────────────────────────────────────────

func paidOrder(t *testing.T) *order.Order {
	t.Helper()
	price := shared.MustNewMoney(1000, "EUR")
	item, err := order.NewItem("v-1", "SKU-001", "Blue Shirt", 2, price)
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	ord, err := order.NewOrder("ord-1", "cust-1", "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := ord.Confirm(); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if err := ord.MarkPaid(); err != nil {
		t.Fatalf("MarkPaid: %v", err)
	}
	return &ord
}

func newService(
	orders *fakeOrderRepo,
	invoices *fakeInvoiceRepo,
	renderer *fakeRenderer,
	storage *fakeStorage,
) *appInvoice.Service {
	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	return appInvoice.NewService(orders, invoices, renderer, storage, bus, log)
}

// ── tests ───────────────────────────────────────────────────────────────

func TestGenerateFromOrder_Success(t *testing.T) {
	ord := paidOrder(t)
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}
	invoices := &fakeInvoiceRepo{}
	renderer := &fakeRenderer{}
	storage := &fakeStorage{}
	svc := newService(orders, invoices, renderer, storage)

	tax := shared.MustNewMoney(380, "EUR")
	result, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
		OrderID:   "ord-1",
		TaxAmount: tax,
	})
	if err != nil {
		t.Fatalf("GenerateFromOrder: %v", err)
	}
	if result.Invoice == nil {
		t.Fatal("expected non-nil invoice")
	}
	if result.Invoice.InvoiceNumber() != 1 {
		t.Errorf("InvoiceNumber = %d, want 1", result.Invoice.InvoiceNumber())
	}
	if result.Invoice.OrderID() != "ord-1" {
		t.Errorf("OrderID = %q, want ord-1", result.Invoice.OrderID())
	}
	// subtotal = 1000*2 = 2000
	if result.Invoice.SubtotalAmount().Amount() != 2000 {
		t.Errorf("SubtotalAmount = %d, want 2000", result.Invoice.SubtotalAmount().Amount())
	}
	if result.Invoice.TotalAmount().Amount() != 2380 {
		t.Errorf("TotalAmount = %d, want 2380", result.Invoice.TotalAmount().Amount())
	}
	if !renderer.called {
		t.Error("expected renderer to be called")
	}
	expectedPath := fmt.Sprintf("invoices/%s/invoice-%d.pdf", result.Invoice.ID(), result.Invoice.InvoiceNumber())
	if result.PDFPath != expectedPath {
		t.Errorf("PDFPath = %q, want %q", result.PDFPath, expectedPath)
	}
	if _, ok := storage.saved[expectedPath]; !ok {
		t.Errorf("storage missing key %q, got keys: %v", expectedPath, storageKeys(storage))
	}
}

func TestGenerateFromOrder_GuestOrder(t *testing.T) {
	price := shared.MustNewMoney(1000, "EUR")
	item, err := order.NewItem("v-1", "SKU-001", "Blue Shirt", 2, price)
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	ord, err := order.NewOrder("ord-guest", "", "guest@example.com", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder guest: %v", err)
	}
	if err := ord.Confirm(); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if err := ord.MarkPaid(); err != nil {
		t.Fatalf("MarkPaid: %v", err)
	}

	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-guest": &ord}}
	invoices := &fakeInvoiceRepo{}
	svc := newService(orders, invoices, &fakeRenderer{}, &fakeStorage{})

	result, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
		OrderID:   "ord-guest",
		TaxAmount: shared.MustNewMoney(380, "EUR"),
	})
	if err != nil {
		t.Fatalf("GenerateFromOrder guest: %v", err)
	}
	if result.Invoice.CustomerID() != "" {
		t.Errorf("CustomerID = %q, want empty for guest invoice", result.Invoice.CustomerID())
	}
	if invoices.saved == nil {
		t.Fatal("expected guest invoice to be saved")
	}
}

func TestGenerateFromOrder_EmptyOrderID(t *testing.T) {
	svc := newService(
		&fakeOrderRepo{},
		&fakeInvoiceRepo{},
		&fakeRenderer{},
		&fakeStorage{},
	)
	_, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{})
	if err == nil {
		t.Fatal("expected error for empty order id")
	}
}

func TestGenerateFromOrder_OrderNotFound(t *testing.T) {
	svc := newService(
		&fakeOrderRepo{orders: map[string]*order.Order{}},
		&fakeInvoiceRepo{},
		&fakeRenderer{},
		&fakeStorage{},
	)
	tax := shared.MustNewMoney(0, "EUR")
	_, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
		OrderID:   "missing",
		TaxAmount: tax,
	})
	if err == nil {
		t.Fatal("expected error for missing order")
	}
}

func TestGenerateFromOrder_OrderNotPaid(t *testing.T) {
	price := shared.MustNewMoney(1000, "EUR")
	item, _ := order.NewItem("v-1", "SKU", "Shirt", 1, price)
	ord, _ := order.NewOrder("ord-1", "cust-1", "", "EUR", []order.Item{item})
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": &ord}}
	svc := newService(orders, &fakeInvoiceRepo{}, &fakeRenderer{}, &fakeStorage{})

	tax := shared.MustNewMoney(0, "EUR")
	_, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
		OrderID:   "ord-1",
		TaxAmount: tax,
	})
	if err == nil {
		t.Fatal("expected error for unpaid order")
	}
}

func TestGenerateFromOrder_ExistingRepairsMissingPDFAndPublishes(t *testing.T) {
	ord := paidOrder(t)
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}

	existingInv, _ := domainInvoice.NewInvoice(
		"inv-1", "ord-1", "cust-1", "EUR",
		[]domainInvoice.Item{mustInvoiceItem(t)},
		shared.MustNewMoney(380, "EUR"),
	)
	existingInv.SetInvoiceNumberFromDB(7)
	existingInv.SetSellerSnapshot(domainInvoice.SellerBlock{LegalName: "Acme"})
	invoices := &fakeInvoiceRepo{
		byOrder: map[string]*domainInvoice.Invoice{"ord-1": &existingInv},
		byID:    map[string]*domainInvoice.Invoice{"inv-1": &existingInv},
	}
	renderer := &fakeRenderer{}
	storage := &fakeStorage{}
	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	var published int
	bus.On(domainInvoice.EventInvoiceCreated, func(context.Context, event.Event) error {
		published++
		return nil
	})
	svc := appInvoice.NewService(orders, invoices, renderer, storage, bus, log)

	result, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
		OrderID:   "ord-1",
		TaxAmount: shared.MustNewMoney(380, "EUR"),
	})
	if err != nil {
		t.Fatalf("GenerateFromOrder repair: %v", err)
	}
	if !renderer.called {
		t.Fatal("expected repair to render PDF from sealed seller")
	}
	if renderer.seller.LegalName != "Acme" {
		t.Errorf("repair seller = %#v", renderer.seller)
	}
	wantPath := fmt.Sprintf("invoices/%s/invoice-%d.pdf", existingInv.ID(), existingInv.InvoiceNumber())
	if result.PDFPath != wantPath {
		t.Errorf("PDFPath = %q, want %q", result.PDFPath, wantPath)
	}
	if _, ok := storage.saved[wantPath]; !ok {
		t.Fatalf("PDF not stored at %q", wantPath)
	}
	if published != 1 {
		t.Fatalf("published invoice.created = %d, want 1", published)
	}

	// Second call: PDF present — still re-publishes (mail dedupes).
	renderer.called = false
	if _, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
		OrderID:   "ord-1",
		TaxAmount: shared.MustNewMoney(380, "EUR"),
	}); err != nil {
		t.Fatalf("second GenerateFromOrder: %v", err)
	}
	if renderer.called {
		t.Fatal("must not re-render when PDF already stored")
	}
	if published != 2 {
		t.Fatalf("published invoice.created = %d, want 2", published)
	}
}

func TestGenerateFromOrder_SaveConflictRepairs(t *testing.T) {
	ord := paidOrder(t)
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}

	existingInv, _ := domainInvoice.NewInvoice(
		"inv-race", "ord-1", "cust-1", "EUR",
		[]domainInvoice.Item{mustInvoiceItem(t)},
		shared.MustNewMoney(380, "EUR"),
	)
	existingInv.SetInvoiceNumberFromDB(3)
	invoices := &fakeInvoiceRepo{
		saveErr: apperror.Conflict("invoice already exists for this order"),
		byOrder: map[string]*domainInvoice.Invoice{"ord-1": &existingInv},
		byID:    map[string]*domainInvoice.Invoice{"inv-race": &existingInv},
	}
	storage := &fakeStorage{}
	svc := newService(orders, invoices, &fakeRenderer{}, storage)

	result, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
		OrderID:   "ord-1",
		TaxAmount: shared.MustNewMoney(380, "EUR"),
	})
	if err != nil {
		t.Fatalf("Save conflict repair: %v", err)
	}
	wantPath := fmt.Sprintf("invoices/%s/invoice-%d.pdf", existingInv.ID(), existingInv.InvoiceNumber())
	if result.PDFPath != wantPath {
		t.Errorf("PDFPath = %q", result.PDFPath)
	}
	if _, ok := storage.saved[wantPath]; !ok {
		t.Fatal("expected repaired PDF stored")
	}
}

func mustInvoiceItem(t *testing.T) domainInvoice.Item {
	t.Helper()
	item, err := domainInvoice.NewItem("v-1", "SKU-001", "Blue Shirt", 2, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	return item
}

func storageKeys(s *fakeStorage) []string {
	keys := make([]string, 0, len(s.saved))
	for k := range s.saved {
		keys = append(keys, k)
	}
	return keys
}

func TestGenerateFromOrder_SealsSellerSnapshot(t *testing.T) {
	ord := paidOrder(t)
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}
	invoices := &fakeInvoiceRepo{}
	renderer := &fakeRenderer{}
	loader := &fakeSellerLoader{
		block: domainInvoice.SellerBlock{
			LegalName: "Spółka\nŁódź",
			TaxIDs:    []domainInvoice.SellerTaxLine{{Label: "NIP", Value: "5252344022"}},
		},
	}
	svc := newService(orders, invoices, renderer, &fakeStorage{}).
		WithSellerLoader(loader).
		WithDefaultStoreLookup(func(context.Context) (*store.Store, error) { return &store.Store{ID: "store-1"}, nil })

	result, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
		OrderID:   "ord-1",
		TaxAmount: shared.MustNewMoney(380, "EUR"),
	})
	if err != nil {
		t.Fatalf("GenerateFromOrder: %v", err)
	}
	if loader.calls != 1 {
		t.Fatalf("loader calls = %d, want 1", loader.calls)
	}
	got := result.Invoice.Seller()
	// SetSellerSnapshot sanitizes CR/LF before seal.
	if got.LegalName != "Spółka Łódź" {
		t.Errorf("saved LegalName = %q, want sanitized Polish name", got.LegalName)
	}
	if renderer.seller.LegalName != "Spółka Łódź" {
		t.Errorf("render seller LegalName = %q", renderer.seller.LegalName)
	}
	if invoices.saved == nil || invoices.saved.Seller().LegalName != "Spółka Łódź" {
		t.Fatal("repo saved invoice missing seller snapshot")
	}
	if len(got.TaxIDs) != 1 || got.TaxIDs[0].Value != "5252344022" {
		t.Errorf("TaxIDs = %#v", got.TaxIDs)
	}
}

func TestGenerateFromOrder_SellerLoaderErrorSkipsSave(t *testing.T) {
	ord := paidOrder(t)
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}
	invoices := &fakeInvoiceRepo{}
	renderer := &fakeRenderer{}
	loader := &fakeSellerLoader{err: fmt.Errorf("db down")}
	svc := newService(orders, invoices, renderer, &fakeStorage{}).
		WithSellerLoader(loader).
		WithDefaultStoreLookup(func(context.Context) (*store.Store, error) { return &store.Store{ID: "store-1"}, nil })

	_, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
		OrderID:   "ord-1",
		TaxAmount: shared.MustNewMoney(380, "EUR"),
	})
	if err == nil {
		t.Fatal("expected seller loader error")
	}
	if invoices.saved != nil {
		t.Fatal("Save must not run when InvoiceSeller fails")
	}
	if renderer.called {
		t.Fatal("renderer must not run when InvoiceSeller fails")
	}
}

func TestGenerateFromOrder_MissingDefaultStoreErrors(t *testing.T) {
	ord := paidOrder(t)
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}
	invoices := &fakeInvoiceRepo{}
	svc := newService(orders, invoices, &fakeRenderer{}, &fakeStorage{}).
		WithSellerLoader(&fakeSellerLoader{}).
		WithDefaultStoreLookup(func(context.Context) (*store.Store, error) { return nil, nil })

	_, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
		OrderID:   "ord-1",
		TaxAmount: shared.MustNewMoney(380, "EUR"),
	})
	if err == nil {
		t.Fatal("expected error when default store id is empty")
	}
	if invoices.saved != nil {
		t.Fatal("Save must not run without a store")
	}
}

func TestGenerateFromOrder_RenderFailureRollsBackRow(t *testing.T) {
	ord := paidOrder(t)
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}
	invoices := &fakeInvoiceRepo{}
	renderer := &fakeRenderer{err: fmt.Errorf("font boom")}
	storage := &fakeStorage{}
	svc := newService(orders, invoices, renderer, storage)

	_, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
		OrderID:   "ord-1",
		TaxAmount: shared.MustNewMoney(380, "EUR"),
	})
	if err == nil {
		t.Fatal("expected render error")
	}
	if invoices.saved != nil {
		t.Fatal("SavePreparing must roll back the row when Render fails")
	}

	renderer.err = nil
	if _, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
		OrderID:   "ord-1",
		TaxAmount: shared.MustNewMoney(380, "EUR"),
	}); err != nil {
		t.Fatalf("retry after render failure: %v", err)
	}
	if len(storage.saved) == 0 {
		t.Fatal("expected PDF stored on retry")
	}
}

func TestGenerateFromOrder_StoreFailureLeavesRowForRepair(t *testing.T) {
	ord := paidOrder(t)
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}
	invoices := &fakeInvoiceRepo{}
	storage := &failingStorage{err: fmt.Errorf("disk full")}
	svc := appInvoice.NewService(orders, invoices, &fakeRenderer{}, storage,
		event.NewBus(logger.NewWithWriter(io.Discard, "error")),
		logger.NewWithWriter(io.Discard, "error"),
	)

	_, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
		OrderID:   "ord-1",
		TaxAmount: shared.MustNewMoney(380, "EUR"),
	})
	if err == nil {
		t.Fatal("expected store error")
	}
	if len(invoices.deleted) != 0 {
		t.Fatalf("must not delete row on store failure: %v", invoices.deleted)
	}
	if invoices.saved == nil {
		t.Fatal("row must remain for ensureIssued")
	}

	okStorage := &fakeStorage{}
	svc = appInvoice.NewService(orders, invoices, &fakeRenderer{}, okStorage,
		event.NewBus(logger.NewWithWriter(io.Discard, "error")),
		logger.NewWithWriter(io.Discard, "error"),
	)
	if _, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
		OrderID:   "ord-1",
		TaxAmount: shared.MustNewMoney(380, "EUR"),
	}); err != nil {
		t.Fatalf("repair after store failure: %v", err)
	}
	if len(okStorage.saved) == 0 {
		t.Fatal("expected PDF stored on repair")
	}
}

func TestGenerateFromOrder_UnprobeableStorageErrors(t *testing.T) {
	ord := paidOrder(t)
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}
	existingInv, _ := domainInvoice.NewInvoice(
		"inv-1", "ord-1", "cust-1", "EUR",
		[]domainInvoice.Item{mustInvoiceItem(t)},
		shared.MustNewMoney(380, "EUR"),
	)
	existingInv.SetInvoiceNumberFromDB(1)
	invoices := &fakeInvoiceRepo{
		byOrder: map[string]*domainInvoice.Invoice{"ord-1": &existingInv},
		byID:    map[string]*domainInvoice.Invoice{"inv-1": &existingInv},
	}
	svc := appInvoice.NewService(orders, invoices, &fakeRenderer{}, probeBlindStorage{},
		event.NewBus(logger.NewWithWriter(io.Discard, "error")),
		logger.NewWithWriter(io.Discard, "error"),
	)
	_, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
		OrderID:   "ord-1",
		TaxAmount: shared.MustNewMoney(380, "EUR"),
	})
	if err == nil || !strings.Contains(err.Error(), "cannot probe") {
		t.Fatalf("err = %v, want cannot probe", err)
	}
}

// probeBlindStorage implements media.Storage without Read or Head.
type probeBlindStorage struct{}

func (probeBlindStorage) Name() string                 { return "blind" }
func (probeBlindStorage) Save(string, io.Reader) error { return nil }
func (probeBlindStorage) Delete(string) error          { return nil }
func (probeBlindStorage) URL(string) string            { return "" }

func TestHandleOrderPaid_IssuesAndRepairs(t *testing.T) {
	ord := paidOrder(t)
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}
	invoices := &fakeInvoiceRepo{}
	storage := &fakeStorage{}
	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	var published int
	bus.On(domainInvoice.EventInvoiceCreated, func(context.Context, event.Event) error {
		published++
		return nil
	})
	svc := appInvoice.NewService(orders, invoices, &fakeRenderer{}, storage, bus, log)

	evt := event.New(order.EventOrderPaid, "test", order.OrderStatusChangedData{
		OrderID:   "ord-1",
		OldStatus: "confirmed",
		NewStatus: "paid",
	})
	if err := svc.HandleOrderPaid(context.Background(), evt); err != nil {
		t.Fatalf("HandleOrderPaid: %v", err)
	}
	if invoices.saved == nil {
		t.Fatal("expected invoice saved from order.paid")
	}
	if published != 1 {
		t.Fatalf("published = %d", published)
	}

	for path := range storage.saved {
		delete(storage.saved, path)
	}
	renderer := &fakeRenderer{}
	svc = appInvoice.NewService(orders, invoices, renderer, storage, bus, log)
	if err := svc.HandleOrderPaid(context.Background(), evt); err != nil {
		t.Fatalf("second HandleOrderPaid repair: %v", err)
	}
	if !renderer.called {
		t.Fatal("expected PDF repair on second order.paid")
	}
	if published != 2 {
		t.Fatalf("published after repair = %d, want 2", published)
	}
}

// PR-1913: the invoice carries a shipping line, and its total equals what
// the order costs before store credit (goods + shipping + tax).
func TestHandleOrderPaid_InvoiceIncludesShipping(t *testing.T) {
	ord := paidOrder(t) // goods 2000
	if err := ord.SetShipping(shared.MustNewMoney(500, "EUR"), shared.MustNewMoney(115, "EUR")); err != nil {
		t.Fatalf("SetShipping: %v", err)
	}
	if err := ord.SetTaxSnapshot("PL", shared.MustNewMoney(460+115, "EUR")); err != nil {
		t.Fatalf("SetTaxSnapshot: %v", err)
	}
	if err := ord.ApplyStoreCredit(shared.MustNewMoney(300, "EUR")); err != nil {
		t.Fatalf("ApplyStoreCredit: %v", err)
	}
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}
	invoices := &fakeInvoiceRepo{}
	svc := newService(orders, invoices, &fakeRenderer{}, &fakeStorage{})

	evt := event.New(order.EventOrderPaid, "test", order.OrderStatusChangedData{OrderID: "ord-1", OldStatus: "confirmed", NewStatus: "paid"})
	if err := svc.HandleOrderPaid(context.Background(), evt); err != nil {
		t.Fatalf("HandleOrderPaid: %v", err)
	}
	inv := invoices.saved
	if inv == nil {
		t.Fatal("expected invoice")
	}
	grand, err := ord.GrandTotal()
	if err != nil {
		t.Fatalf("GrandTotal: %v", err)
	}
	pay, err := ord.PayableAmount()
	if err != nil {
		t.Fatalf("PayableAmount: %v", err)
	}
	if !inv.TotalAmount().Equal(grand) || grand.Amount() != 3075 {
		t.Fatalf("invoice total = %d, order total = %d, want 3075", inv.TotalAmount().Amount(), grand.Amount())
	}
	if inv.TotalAmount().Amount() != pay.Amount()+ord.StoreCreditApplied.Amount() {
		t.Fatalf("invoice total %d != payable %d + credit %d", inv.TotalAmount().Amount(), pay.Amount(), ord.StoreCreditApplied.Amount())
	}
	items := inv.Items()
	last := items[len(items)-1]
	if !last.IsShipping() || last.UnitPrice.Amount() != 500 || last.Quantity != 1 {
		t.Fatalf("last line = %+v, want shipping 1 × 500", last)
	}
	if inv.SubtotalAmount().Amount() != 2500 || inv.TaxAmount().Amount() != 575 {
		t.Fatalf("subtotal=%d tax=%d, want 2500/575", inv.SubtotalAmount().Amount(), inv.TaxAmount().Amount())
	}
}

func TestHandleOrderPaid_ZeroShippingAddsNoLine(t *testing.T) {
	ord := paidOrder(t)
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}
	invoices := &fakeInvoiceRepo{}
	svc := newService(orders, invoices, &fakeRenderer{}, &fakeStorage{})
	evt := event.New(order.EventOrderPaid, "test", order.OrderStatusChangedData{OrderID: "ord-1", OldStatus: "confirmed", NewStatus: "paid"})
	if err := svc.HandleOrderPaid(context.Background(), evt); err != nil {
		t.Fatalf("HandleOrderPaid: %v", err)
	}
	for _, it := range invoices.saved.Items() {
		if it.IsShipping() {
			t.Fatal("zero shipping must not add a shipping line")
		}
	}
}

// PR-1917 (D6): invoice lines show unit price, discount and net; the invoice
// total equals the order total before store credit.
func TestHandleOrderPaid_InvoiceUsesNetLines(t *testing.T) {
	item, err := order.NewItem("v-1", "SKU-001", "Blue Shirt", 2, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	if err := item.SetDiscount(shared.MustNewMoney(200, "EUR")); err != nil {
		t.Fatalf("SetDiscount: %v", err)
	}
	ord, err := order.NewOrder("ord-1", "cust-1", "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := ord.SetShipping(shared.MustNewMoney(500, "EUR"), shared.MustNewMoney(115, "EUR")); err != nil {
		t.Fatalf("SetShipping: %v", err)
	}
	if err := ord.SetTaxSnapshot("DE", shared.MustNewMoney(414+115, "EUR")); err != nil {
		t.Fatalf("SetTaxSnapshot: %v", err)
	}
	if err := ord.ApplyStoreCredit(shared.MustNewMoney(300, "EUR")); err != nil {
		t.Fatalf("ApplyStoreCredit: %v", err)
	}
	if err := ord.Confirm(); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if err := ord.MarkPaid(); err != nil {
		t.Fatalf("MarkPaid: %v", err)
	}
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": &ord}}
	invoices := &fakeInvoiceRepo{}
	svc := newService(orders, invoices, &fakeRenderer{}, &fakeStorage{})

	evt := event.New(order.EventOrderPaid, "test", order.OrderStatusChangedData{OrderID: "ord-1", OldStatus: "confirmed", NewStatus: "paid"})
	if err := svc.HandleOrderPaid(context.Background(), evt); err != nil {
		t.Fatalf("HandleOrderPaid: %v", err)
	}
	inv := invoices.saved
	if inv == nil {
		t.Fatal("expected invoice")
	}
	first := inv.Items()[0]
	net, err := first.LineTotal()
	if err != nil {
		t.Fatalf("LineTotal: %v", err)
	}
	if first.UnitPrice.Amount() != 1000 || first.Discount().Amount() != 200 || net.Amount() != 1800 {
		t.Fatalf("line unit=%d discount=%d net=%d, want 1000/200/1800", first.UnitPrice.Amount(), first.Discount().Amount(), net.Amount())
	}
	if inv.SubtotalAmount().Amount() != 1800+500 || inv.TaxAmount().Amount() != 529 {
		t.Fatalf("subtotal=%d tax=%d, want 2300/529", inv.SubtotalAmount().Amount(), inv.TaxAmount().Amount())
	}
	pay, err := ord.PayableAmount()
	if err != nil {
		t.Fatalf("PayableAmount: %v", err)
	}
	if inv.TotalAmount().Amount() != 2829 || inv.TotalAmount().Amount() != pay.Amount()+ord.StoreCreditApplied.Amount() {
		t.Fatalf("invoice total = %d, want 2829 = payable %d + credit %d", inv.TotalAmount().Amount(), pay.Amount(), ord.StoreCreditApplied.Amount())
	}
}

// PR-2202: the money format is sealed at issue from the order language (else
// the store's) and the default store country, and the first render uses it.
func TestGenerateFromOrder_SealsFormatLocale(t *testing.T) {
	cases := []struct {
		orderLang string
		st        *store.Store
		want      string
	}{
		{"pl", &store.Store{ID: "s1", Language: "en", Country: "PL"}, "pl-PL"},
		{"", &store.Store{ID: "s1", Language: "de", Country: "AT"}, "de-AT"},
		{"en", nil, "en"},
	}
	for _, c := range cases {
		ord := paidOrder(t)
		ord.Language = c.orderLang
		orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}
		invoices := &fakeInvoiceRepo{}
		renderer := &fakeRenderer{}
		st := c.st
		svc := newService(orders, invoices, renderer, &fakeStorage{}).
			WithDefaultStoreLookup(func(context.Context) (*store.Store, error) { return st, nil })
		result, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
			OrderID:   "ord-1",
			TaxAmount: shared.MustNewMoney(380, "EUR"),
		})
		if err != nil {
			t.Fatalf("%q: GenerateFromOrder: %v", c.orderLang, err)
		}
		if got := result.Invoice.FormatLocale(); got != c.want || renderer.format != c.want {
			t.Errorf("order %q store %+v: sealed %q, rendered %q, want %q", c.orderLang, c.st, got, renderer.format, c.want)
		}
	}
}

type mapInvoiceConfig map[string]interface{}

func (c mapInvoiceConfig) Get(_ context.Context, key string) (interface{}, error) { return c[key], nil }

// PR-2211, Q4: the invoice is dated in the shop time zone (not the store's),
// sealed at issue with the format locale, which a locale.format setting of
// the default store decides.
func TestGenerateFromOrder_SealsTimeZoneAndFormatSetting(t *testing.T) {
	cases := []struct {
		name       string
		cfg        mapInvoiceConfig
		wantZone   string
		wantFormat string
	}{
		{"no config wired", nil, "", "pl-PL"},
		{"default shop zone", mapInvoiceConfig{}, "Europe/Warsaw", "pl-PL"},
		{"shop zone, not the store's", mapInvoiceConfig{"locale.time_zone": "Europe/Berlin", "store::s1::locale.time_zone": "America/New_York"}, "Europe/Berlin", "pl-PL"},
		{"store format setting", mapInvoiceConfig{"store::s1::locale.format": "en-GB"}, "Europe/Warsaw", "en-GB"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ord := paidOrder(t)
			ord.Language = "pl"
			orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}
			renderer := &fakeRenderer{}
			svc := newService(orders, &fakeInvoiceRepo{}, renderer, &fakeStorage{}).
				WithDefaultStoreLookup(func(context.Context) (*store.Store, error) {
					return &store.Store{ID: "s1", Language: "pl", Country: "PL"}, nil
				})
			if c.cfg != nil {
				svc = svc.WithRegionalConfig(c.cfg)
			}
			result, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
				OrderID:   "ord-1",
				TaxAmount: shared.MustNewMoney(380, "EUR"),
			})
			if err != nil {
				t.Fatalf("GenerateFromOrder: %v", err)
			}
			if got := result.Invoice.TimeZone(); got != c.wantZone || renderer.zone != c.wantZone {
				t.Errorf("zone sealed %q, rendered %q, want %q", got, renderer.zone, c.wantZone)
			}
			if got := result.Invoice.FormatLocale(); got != c.wantFormat {
				t.Errorf("format = %q, want %q", got, c.wantFormat)
			}
		})
	}
}

// PR-2237b: the label language is the order's (else the store's), sealed at
// issue; a locale.format setting changes only the number format.
func TestGenerateFromOrder_SealsLabelLanguage(t *testing.T) {
	cases := []struct {
		name, orderLang, storeLang, want string
		cfg                              mapInvoiceConfig
	}{
		{"order language", "pl", "en", "pl", nil},
		{"store language", "", "de", "de", nil},
		{"format setting does not change it", "pl", "pl", "pl", mapInvoiceConfig{"store::s1::locale.format": "en-GB"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ord := paidOrder(t)
			ord.Language = c.orderLang
			orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}
			storeLang := c.storeLang
			svc := newService(orders, &fakeInvoiceRepo{}, &fakeRenderer{}, &fakeStorage{}).
				WithDefaultStoreLookup(func(context.Context) (*store.Store, error) {
					return &store.Store{ID: "s1", Language: storeLang, Country: "PL"}, nil
				})
			if c.cfg != nil {
				svc = svc.WithRegionalConfig(c.cfg)
			}
			result, err := svc.GenerateFromOrder(context.Background(), appInvoice.GenerateInput{
				OrderID:   "ord-1",
				TaxAmount: shared.MustNewMoney(380, "EUR"),
			})
			if err != nil {
				t.Fatalf("GenerateFromOrder: %v", err)
			}
			if got := result.Invoice.LabelLanguage(); got != c.want {
				t.Errorf("label language = %q, want %q", got, c.want)
			}
		})
	}
}
