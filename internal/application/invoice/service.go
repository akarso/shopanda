package invoice

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	domainInvoice "github.com/akarso/shopanda/internal/domain/invoice"
	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/translation"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// SellerLoader resolves the invoice PDF seller block for a store at issue time.
type SellerLoader interface {
	InvoiceSeller(ctx context.Context, storeID string) (domainInvoice.SellerBlock, error)
}

// Service orchestrates invoice generation use cases.
type Service struct {
	orders       order.OrderRepository
	invoices     domainInvoice.InvoiceRepository
	renderer     domainInvoice.PDFRenderer
	storage      media.Storage
	bus          *event.Bus
	log          logger.Logger
	seller       SellerLoader
	defaultStore func(context.Context) (*store.Store, error)
	regional     locale.ConfigGetter
}

// NewService creates an invoice application service.
func NewService(
	orders order.OrderRepository,
	invoices domainInvoice.InvoiceRepository,
	renderer domainInvoice.PDFRenderer,
	storage media.Storage,
	bus *event.Bus,
	log logger.Logger,
) *Service {
	if orders == nil {
		panic("invoice.NewService: nil orders")
	}
	if invoices == nil {
		panic("invoice.NewService: nil invoices")
	}
	if renderer == nil {
		panic("invoice.NewService: nil renderer")
	}
	if storage == nil {
		panic("invoice.NewService: nil storage")
	}
	if bus == nil {
		panic("invoice.NewService: nil bus")
	}
	if log == nil {
		panic("invoice.NewService: nil log")
	}
	return &Service{
		orders:   orders,
		invoices: invoices,
		renderer: renderer,
		storage:  storage,
		bus:      bus,
		log:      log,
	}
}

// WithSellerLoader wires store identity for the sealed seller snapshot.
func (s *Service) WithSellerLoader(loader SellerLoader) *Service {
	s.seller = loader
	return s
}

// WithDefaultStoreLookup resolves the store id when orders have no store_id
// (FindDefault until orders carry store scope) for the seller snapshot and
// the format locale (PR-2202). Lookup errors fail generation.
func (s *Service) WithDefaultStoreLookup(fn func(context.Context) (*store.Store, error)) *Service {
	s.defaultStore = fn
	return s
}

// WithRegionalConfig seals the regional settings on new invoices (PR-2211):
// the shop time zone (Q4: the company issues the invoice, whichever store
// sold) and the default store's format locale setting. Without it the date
// is taken in UTC and the format is the order language + store country.
func (s *Service) WithRegionalConfig(cfg locale.ConfigGetter) *Service {
	s.regional = cfg
	return s
}

// GenerateInput holds the parameters for invoice generation.
type GenerateInput struct {
	OrderID   string
	TaxAmount shared.Money
}

// GenerateResult holds the result of invoice generation.
type GenerateResult struct {
	Invoice *domainInvoice.Invoice
	PDFPath string
}

// HandleOrderPaid issues an invoice when an order becomes paid.
// An existing row is not treated as done: ensureIssued repairs a missing PDF
// and re-publishes invoice.created (mail handler dedupes / requeues on a
// stable job id).
func (s *Service) HandleOrderPaid(ctx context.Context, evt event.Event) error {
	data, ok := evt.Data.(order.OrderStatusChangedData)
	if !ok {
		return fmt.Errorf("invoice: unexpected event data type %T", evt.Data)
	}
	orderID := strings.TrimSpace(data.OrderID)
	if orderID == "" {
		return fmt.Errorf("invoice: order.paid missing order id")
	}
	ord, err := s.orders.FindByID(ctx, orderID)
	if err != nil {
		return fmt.Errorf("invoice: find order: %w", err)
	}
	if ord == nil {
		return apperror.NotFound("order not found")
	}
	_, err = s.GenerateFromOrder(ctx, GenerateInput{
		OrderID:   orderID,
		TaxAmount: ord.TaxAmount,
	})
	return err
}

// GenerateFromOrder creates an invoice from a paid order, seals the seller
// snapshot, renders a PDF, stores it, and publishes invoice.created.
//
// On render/storage failure the invoice row is left in place so a concurrent
// repair (UNIQUE loser → ensureIssued) cannot lose the object to a Delete.
// The next order.paid only runs ensureIssued.
func (s *Service) GenerateFromOrder(ctx context.Context, input GenerateInput) (*GenerateResult, error) {
	if input.OrderID == "" {
		return nil, apperror.Validation("order id must not be empty")
	}

	ord, err := s.orders.FindByID(ctx, input.OrderID)
	if err != nil {
		return nil, fmt.Errorf("invoice: find order: %w", err)
	}
	if ord == nil {
		return nil, apperror.NotFound("order not found")
	}

	if ord.Status() != order.OrderStatusPaid {
		return nil, apperror.Validation("order must be paid before invoicing")
	}

	existing, err := s.invoices.FindByOrderID(ctx, input.OrderID)
	if err != nil {
		return nil, fmt.Errorf("invoice: check existing: %w", err)
	}
	if existing != nil {
		return s.ensureIssued(ctx, existing)
	}

	orderItems := ord.Items()
	invoiceItems := make([]domainInvoice.Item, len(orderItems), len(orderItems)+2)
	for i, oi := range orderItems {
		ii, err := domainInvoice.NewItem(oi.VariantID, oi.SKU, oi.Name, oi.Quantity, oi.UnitPrice)
		if err != nil {
			return nil, fmt.Errorf("invoice: convert item %d: %w", i, err)
		}
		// D6: the line shows its gross unit price, its discount and its net.
		if err := ii.SetDiscount(oi.Discount()); err != nil {
			return nil, fmt.Errorf("invoice: convert item %d: %w", i, err)
		}
		// PR-1913b: a tax-inclusive line keeps its shelf price; its VAT is
		// taken out of the line net so the subtotal stays net.
		if oi.TaxIncluded {
			if err := ii.SetIncludedTax(oi.Tax()); err != nil {
				return nil, fmt.Errorf("invoice: convert item %d: %w", i, err)
			}
		}
		invoiceItems[i] = ii
	}
	// D7: shipping is a net line; its VAT is in the order tax amount.
	if ord.ShippingAmount.IsPositive() {
		ship, err := domainInvoice.NewShippingItem(ord.ShippingAmount)
		if err != nil {
			return nil, fmt.Errorf("invoice: shipping line: %w", err)
		}
		invoiceItems = append(invoiceItems, ship)
	}
	// PR-1927: one net line for the plugin pricing fees (the order keeps
	// their total, not each fee code).
	if ord.FeeAmount.IsPositive() {
		fees, err := domainInvoice.NewFeesItem(ord.FeeAmount)
		if err != nil {
			return nil, fmt.Errorf("invoice: fees line: %w", err)
		}
		invoiceItems = append(invoiceItems, fees)
	}

	inv, err := domainInvoice.NewInvoice(
		id.New(), input.OrderID, ord.CustomerID, ord.Currency,
		invoiceItems, input.TaxAmount,
	)
	if err != nil {
		return nil, fmt.Errorf("invoice: create: %w", err)
	}

	st, err := s.lookupDefaultStore(ctx)
	if err != nil {
		return nil, err
	}
	seller, err := s.loadSeller(ctx, st)
	if err != nil {
		return nil, err
	}
	inv.SetSellerSnapshot(seller)
	if err := s.sealRegional(ctx, &inv, ord, st); err != nil {
		return nil, err
	}

	// Render inside SavePreparing so a layout failure rolls the insert back
	// (no stuck row). Storage stays after commit — transient store errors
	// leave the row for ensureIssued.
	var pdfBytes []byte
	err = s.invoices.SavePreparing(ctx, &inv, func(saved *domainInvoice.Invoice) error {
		var renderErr error
		pdfBytes, renderErr = s.renderer.Render(*saved, saved.Seller())
		if renderErr != nil {
			return fmt.Errorf("invoice: render pdf: %w", renderErr)
		}
		return nil
	})
	if err != nil {
		if apperror.Is(err, apperror.CodeConflict) {
			existing, findErr := s.invoices.FindByOrderID(ctx, input.OrderID)
			if findErr != nil {
				return nil, fmt.Errorf("invoice: reload after conflict: %w", findErr)
			}
			if existing == nil {
				return nil, fmt.Errorf("invoice: order_id conflict but no row for order %s", input.OrderID)
			}
			return s.ensureIssued(ctx, existing)
		}
		return nil, err
	}

	pdfPath := invoicePDFPath(inv)
	if err := s.storage.Save(pdfPath, bytes.NewReader(pdfBytes)); err != nil {
		return nil, fmt.Errorf("invoice: store pdf: %w", err)
	}

	if err := s.publishCreated(ctx, &inv); err != nil {
		return nil, err
	}

	s.log.Info("invoice.generated", map[string]interface{}{
		"invoice_id":     inv.ID(),
		"invoice_number": inv.InvoiceNumber(),
		"order_id":       inv.OrderID(),
		"guest":          inv.CustomerID() == "",
		"pdf_path":       pdfPath,
	})

	return &GenerateResult{Invoice: &inv, PDFPath: pdfPath}, nil
}

// ensureIssued repairs a leftover invoice row: store PDF if missing, then
// (re)publish invoice.created so the email path can run/dedupe/requeue.
func (s *Service) ensureIssued(ctx context.Context, inv *domainInvoice.Invoice) (*GenerateResult, error) {
	if inv == nil {
		return nil, fmt.Errorf("invoice: ensureIssued: nil invoice")
	}
	pdfPath := invoicePDFPath(*inv)
	exists, err := s.pdfStored(ctx, pdfPath)
	if err != nil {
		return nil, err
	}
	if !exists {
		pdfBytes, renderErr := s.renderer.Render(*inv, inv.Seller())
		if renderErr != nil {
			return nil, fmt.Errorf("invoice: repair render pdf: %w", renderErr)
		}
		if storeErr := s.storage.Save(pdfPath, bytes.NewReader(pdfBytes)); storeErr != nil {
			return nil, fmt.Errorf("invoice: repair store pdf: %w", storeErr)
		}
		s.log.Info("invoice.pdf_repaired", map[string]interface{}{
			"invoice_id":     inv.ID(),
			"invoice_number": inv.InvoiceNumber(),
			"order_id":       inv.OrderID(),
			"pdf_path":       pdfPath,
		})
	}
	if err := s.publishCreated(ctx, inv); err != nil {
		return nil, err
	}
	return &GenerateResult{Invoice: inv, PDFPath: pdfPath}, nil
}

func (s *Service) publishCreated(ctx context.Context, inv *domainInvoice.Invoice) error {
	evt := event.New(domainInvoice.EventInvoiceCreated, "invoice.service", domainInvoice.InvoiceCreatedData{
		InvoiceID:     inv.ID(),
		InvoiceNumber: inv.InvoiceNumber(),
		OrderID:       inv.OrderID(),
		CustomerID:    inv.CustomerID(),
		Currency:      inv.Currency(),
	})
	if err := s.bus.Publish(ctx, evt); err != nil {
		s.log.Error("invoice.publish_failed", err, map[string]interface{}{
			"event":      domainInvoice.EventInvoiceCreated,
			"invoice_id": inv.ID(),
		})
		return fmt.Errorf("invoice: publish %s: %w", domainInvoice.EventInvoiceCreated, err)
	}
	return nil
}

func invoicePDFPath(inv domainInvoice.Invoice) string {
	return fmt.Sprintf("invoices/%s/invoice-%d.pdf", inv.ID(), inv.InvoiceNumber())
}

// pdfStored reports whether the sealed PDF object exists. Prefers Head
// (cheap on S3); falls back to Read. Storage that cannot probe returns an
// error — never "missing".
func (s *Service) pdfStored(ctx context.Context, path string) (bool, error) {
	if headed, ok := s.storage.(media.SignedURLStorage); ok {
		err := headed.Head(ctx, path)
		if err != nil {
			if media.IsNotFound(err) {
				return false, nil
			}
			return false, fmt.Errorf("invoice: head stored pdf: %w", err)
		}
		return true, nil
	}
	if reader, ok := s.storage.(media.ReadableStorage); ok {
		data, err := reader.Read(ctx, path)
		if err != nil {
			if media.IsNotFound(err) {
				return false, nil
			}
			return false, fmt.Errorf("invoice: read stored pdf: %w", err)
		}
		return len(data) > 0, nil
	}
	return false, fmt.Errorf("invoice: storage %T cannot probe PDF existence", s.storage)
}

// lookupDefaultStore returns the default store, or nil when no lookup is
// wired or there is none.
func (s *Service) lookupDefaultStore(ctx context.Context) (*store.Store, error) {
	if s == nil || s.defaultStore == nil {
		return nil, nil
	}
	st, err := s.defaultStore(ctx)
	if err != nil {
		return nil, fmt.Errorf("invoice: default store lookup: %w", err)
	}
	return st, nil
}

// sealRegional seals the format locale and the time zone of a new invoice.
func (s *Service) sealRegional(ctx context.Context, inv *domainInvoice.Invoice, ord *order.Order, st *store.Store) error {
	inv.SetLabelLanguage(issueLabelLanguage(ord, st))
	format := issueFormatLocale(ord, st)
	if s.regional == nil {
		inv.SetFormatLocale(format)
		return nil
	}
	storeID := ""
	if st != nil {
		storeID = st.ID
	}
	set, err := locale.ResolveFormat(ctx, s.regional, storeID)
	if err != nil {
		return fmt.Errorf("invoice: format locale: %w", err)
	}
	if set != "" {
		format = set
	}
	zone, err := locale.ResolveTimeZone(ctx, s.regional, "")
	if err != nil {
		return fmt.Errorf("invoice: time zone: %w", err)
	}
	inv.SetFormatLocale(format)
	inv.SetTimeZone(zone.String())
	return nil
}

// issueLabelLanguage is the label language sealed on a new invoice
// (PR-2237b): the order language, else the store's.
func issueLabelLanguage(ord *order.Order, st *store.Store) string {
	if translation.PrimaryLanguage(ord.Language) != "" {
		return ord.Language
	}
	if st != nil {
		return st.Language
	}
	return ""
}

// issueFormatLocale is the money format sealed on a new invoice: the order
// language (else the store's) and the store country, "pl-PL" (PR-2202).
func issueFormatLocale(ord *order.Order, st *store.Store) string {
	lang, country := ord.Language, ""
	if st != nil {
		if translation.PrimaryLanguage(lang) == "" {
			lang = st.Language
		}
		country = st.Country
	}
	return locale.Tag(lang, country)
}

func (s *Service) loadSeller(ctx context.Context, st *store.Store) (domainInvoice.SellerBlock, error) {
	if s == nil || s.seller == nil {
		return domainInvoice.SellerBlock{}, nil
	}
	if s.defaultStore == nil {
		return domainInvoice.SellerBlock{}, fmt.Errorf("invoice: default store lookup not configured")
	}
	if st == nil || strings.TrimSpace(st.ID) == "" {
		return domainInvoice.SellerBlock{}, fmt.Errorf("invoice: no default store")
	}
	seller, err := s.seller.InvoiceSeller(ctx, st.ID)
	if err != nil {
		return domainInvoice.SellerBlock{}, fmt.Errorf("invoice: load seller: %w", err)
	}
	return seller, nil
}
