package invoice

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/translation"
)

// InvoiceStatus represents the state of an invoice.
type InvoiceStatus string

const (
	InvoiceStatusIssued InvoiceStatus = "issued"
)

// IsValid returns true if s is a recognised invoice status.
func (s InvoiceStatus) IsValid() bool {
	switch s {
	case InvoiceStatusIssued:
		return true
	}
	return false
}

// Invoice is an immutable financial document that snapshots an order.
type Invoice struct {
	id             string
	invoiceNumber  int64 // assigned by DB sequence on save
	orderID        string
	customerID     string
	status         InvoiceStatus
	currency       string
	items          []Item
	subtotalAmount shared.Money
	taxAmount      shared.Money
	totalAmount    shared.Money
	createdAt      time.Time
	seller         SellerBlock // sealed at issue; empty for pre-PR-1205 rows
	formatLocale   string      // sealed at issue (PR-2202); "" for older rows
	timeZone       string      // IANA name sealed at issue (PR-2211); "" = UTC
	labelLanguage  string      // label language sealed at issue (PR-2237b); "" for older rows
}

// NewInvoice creates an issued invoice with validation.
// InvoiceNumber is left as 0; it is assigned by the repository on save.
// An empty customerID denotes a guest order invoice; the recoverable guest
// identity (contact email) lives on the referenced order.
func NewInvoice(id, orderID, customerID, currency string, items []Item, taxAmount shared.Money) (Invoice, error) {
	if id == "" {
		return Invoice{}, errors.New("invoice: id must not be empty")
	}
	if orderID == "" {
		return Invoice{}, errors.New("invoice: order id must not be empty")
	}
	if !shared.IsValidCurrency(currency) {
		return Invoice{}, errors.New("invoice: invalid currency code")
	}
	if len(items) == 0 {
		return Invoice{}, errors.New("invoice: must contain at least one item")
	}
	if taxAmount.Currency() != currency {
		return Invoice{}, errors.New("invoice: tax amount currency mismatch")
	}
	if taxAmount.IsNegative() {
		return Invoice{}, errors.New("invoice: tax amount must be non-negative")
	}
	for i := range items {
		if err := items[i].Validate(currency); err != nil {
			return Invoice{}, fmt.Errorf("invoice: invalid item: %w", err)
		}
	}

	subtotal, err := computeSubtotal(items, currency)
	if err != nil {
		return Invoice{}, err
	}

	total, err := subtotal.AddChecked(taxAmount)
	if err != nil {
		return Invoice{}, errors.New("invoice: total overflow")
	}

	cp := make([]Item, len(items))
	copy(cp, items)

	return Invoice{
		id:             id,
		orderID:        orderID,
		customerID:     customerID,
		status:         InvoiceStatusIssued,
		currency:       currency,
		items:          cp,
		subtotalAmount: subtotal,
		taxAmount:      taxAmount,
		totalAmount:    total,
		createdAt:      time.Now().UTC(),
	}, nil
}

// Items returns a defensive copy of the invoice's line items.
func (inv Invoice) Items() []Item {
	cp := make([]Item, len(inv.items))
	copy(cp, inv.items)
	return cp
}

// ID returns the invoice identifier.
func (inv Invoice) ID() string { return inv.id }

// InvoiceNumber returns the sequential number assigned by the DB.
func (inv Invoice) InvoiceNumber() int64 { return inv.invoiceNumber }

// OrderID returns the associated order identifier.
func (inv Invoice) OrderID() string { return inv.orderID }

// CustomerID returns the associated customer identifier.
func (inv Invoice) CustomerID() string { return inv.customerID }

// Status returns the current invoice status.
func (inv Invoice) Status() InvoiceStatus {
	return inv.status
}

// Currency returns the invoice currency code.
func (inv Invoice) Currency() string { return inv.currency }

// SubtotalAmount returns the invoice subtotal (sum of line net totals).
func (inv Invoice) SubtotalAmount() shared.Money { return inv.subtotalAmount }

// TaxAmount returns the invoice tax amount.
func (inv Invoice) TaxAmount() shared.Money { return inv.taxAmount }

// TotalAmount returns the invoice grand total (subtotal + tax).
func (inv Invoice) TotalAmount() shared.Money { return inv.totalAmount }

// CreatedAt returns the invoice creation timestamp.
func (inv Invoice) CreatedAt() time.Time { return inv.createdAt }

// Seller returns the sealed seller identity snapshot (may be empty).
func (inv Invoice) Seller() SellerBlock { return inv.seller }

// SetSellerSnapshot seals the seller block before Save (issue time only).
func (inv *Invoice) SetSellerSnapshot(s SellerBlock) {
	inv.seller = s.SanitizeForPDF()
}

// FormatLocale returns the BCP 47 tag the PDF formats money with ("pl-PL"),
// sealed at issue. "" (invoices issued before PR-2202) formats like English.
func (inv Invoice) FormatLocale() string { return inv.formatLocale }

// SetFormatLocale seals the format locale before Save, or restores it when
// loading from persistence.
func (inv *Invoice) SetFormatLocale(tag string) {
	inv.formatLocale = strings.TrimSpace(tag)
}

// LabelLanguage returns the language of the PDF labels sealed at issue
// (PR-2237b): the order language, else the store's; "" for older rows.
func (inv Invoice) LabelLanguage() string { return inv.labelLanguage }

// SetLabelLanguage seals the label language before Save, or restores it when
// loading from the database.
func (inv *Invoice) SetLabelLanguage(lang string) {
	inv.labelLanguage = strings.TrimSpace(lang)
}

// TextLanguage is the language the PDF labels are looked up in: the sealed
// label language; for older invoices the language of the format locale
// ("pl-PL" → "pl"), else English.
func (inv Invoice) TextLanguage() string {
	if inv.labelLanguage != "" {
		return inv.labelLanguage
	}
	if lang := translation.PrimaryLanguage(inv.formatLocale); lang != "" {
		return lang
	}
	return "en"
}

// TimeZone returns the IANA time zone the PDF date is taken in, sealed at
// issue from the shop setting (PR-2211). "" (older invoices) means UTC.
func (inv Invoice) TimeZone() string { return inv.timeZone }

// SetTimeZone seals the time zone before Save, or restores it when loading
// from persistence.
func (inv *Invoice) SetTimeZone(name string) {
	inv.timeZone = strings.TrimSpace(name)
}

// SetSellerSnapshotFromDB restores the seller snapshot when loading from persistence.
func (inv *Invoice) SetSellerSnapshotFromDB(s SellerBlock) {
	inv.seller = s
}

// NewInvoiceFromDB reconstructs an Invoice from persisted data.
// Status must be set separately via SetStatusFromDB, and items via SetItemsFromDB.
func NewInvoiceFromDB(id string, invoiceNumber int64, orderID, customerID, currency string,
	subtotalAmount, taxAmount, totalAmount shared.Money, createdAt time.Time) Invoice {
	return Invoice{
		id:             id,
		invoiceNumber:  invoiceNumber,
		orderID:        orderID,
		customerID:     customerID,
		currency:       currency,
		subtotalAmount: subtotalAmount,
		taxAmount:      taxAmount,
		totalAmount:    totalAmount,
		createdAt:      createdAt,
	}
}

// SetInvoiceNumberFromDB assigns the DB-generated invoice number after save.
func (inv *Invoice) SetInvoiceNumberFromDB(n int64) {
	inv.invoiceNumber = n
}

// SetStatusFromDB restores the status when loading from persistence.
func (inv *Invoice) SetStatusFromDB(s string) error {
	status := InvoiceStatus(s)
	if !status.IsValid() {
		return errors.New("invoice: invalid status from db: " + s)
	}
	inv.status = status
	return nil
}

// SetItemsFromDB sets the items when loading from persistence.
// Returns an error if items are empty, if any item is malformed, if the items
// subtotal doesn't match, or if the header amounts are inconsistent.
func (inv *Invoice) SetItemsFromDB(items []Item) error {
	if len(items) == 0 {
		return errors.New("invoice: items must not be empty")
	}
	for i := range items {
		if err := items[i].Validate(inv.currency); err != nil {
			return fmt.Errorf("invoice: invalid item: %w", err)
		}
	}
	subtotal, err := computeSubtotal(items, inv.currency)
	if err != nil {
		return err
	}
	if !subtotal.Equal(inv.subtotalAmount) {
		return errors.New("invoice: items subtotal does not match invoice header")
	}
	var expectedTotal shared.Money
	addErr := func() (retErr error) {
		defer func() {
			if r := recover(); r != nil {
				retErr = fmt.Errorf("invoice: SetItemsFromDB: subtotal.AddChecked panicked: %v", r)
			}
		}()
		var err error
		expectedTotal, err = subtotal.AddChecked(inv.taxAmount)
		if err != nil {
			return errors.New("invoice: header total overflow during validation")
		}
		return nil
	}()
	if addErr != nil {
		return addErr
	}
	if !expectedTotal.Equal(inv.totalAmount) {
		return errors.New("invoice: subtotal + tax does not equal total")
	}
	cp := make([]Item, len(items))
	copy(cp, items)
	inv.items = cp
	return nil
}

// computeSubtotal sums item line net totals with overflow checking.
func computeSubtotal(items []Item, currency string) (shared.Money, error) {
	total, err := shared.Zero(currency)
	if err != nil {
		return shared.Money{}, err
	}
	for i := range items {
		if items[i].UnitPrice.Currency() != currency {
			return shared.Money{}, fmt.Errorf("invoice: item %q currency %s does not match %s",
				items[i].VariantID, items[i].UnitPrice.Currency(), currency)
		}
		lt, err := items[i].LineTotal()
		if err != nil {
			return shared.Money{}, err
		}
		total, err = total.AddChecked(lt)
		if err != nil {
			return shared.Money{}, err
		}
	}
	return total, nil
}
