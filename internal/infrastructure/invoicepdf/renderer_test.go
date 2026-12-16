package invoicepdf_test

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/domain/invoice"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/infrastructure/invoicepdf"
)

func testInvoice(t *testing.T) invoice.Invoice {
	t.Helper()
	price := shared.MustNewMoney(1000, "EUR")
	item, err := invoice.NewItem("v-1", "SKU-001", "Blue Shirt", 2, price)
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	tax := shared.MustNewMoney(380, "EUR")
	inv, err := invoice.NewInvoice("inv-1", "ord-1", "cust-1", "EUR", []invoice.Item{item}, tax)
	if err != nil {
		t.Fatalf("NewInvoice: %v", err)
	}
	inv.SetInvoiceNumberFromDB(42)
	return inv
}

func TestRenderer_Render_Success(t *testing.T) {
	r := invoicepdf.NewRenderer()
	inv := testInvoice(t)

	pdf, err := r.Render(inv, invoice.SellerBlock{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if len(pdf) == 0 {
		t.Fatal("expected non-empty PDF output")
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Error("output does not start with PDF magic bytes")
	}
}

func TestRenderer_Render_SellerBlockPolishUTF8(t *testing.T) {
	r := invoicepdf.NewRenderer()
	inv := testInvoice(t)
	seller := invoice.SellerBlock{
		LegalName:    "Spółka Łódź Gdańsk Kraków",
		AddressLines: []string{"Ul. Świętokrzyska 1", "00-001 Warszawa", "PL"},
		Phone:        "+48 22 000 00 00",
		Email:        "sales@acme.example",
		TaxIDs: []invoice.SellerTaxLine{
			{Label: "NIP", Value: "5252344022"},
			{Label: "EU VAT", Value: "PL5252344022"},
		},
	}

	pdf, err := r.Render(inv, seller)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatal("missing PDF magic")
	}
	text := extractUTF16PDFStrings(t, pdf)
	for _, want := range []string{"Spółka", "Łódź", "Gdańsk", "Kraków", "Świętokrzyska", "5252344022", "NIP"} {
		if !strings.Contains(text, want) {
			t.Errorf("extracted PDF text missing %q\n---\n%s\n---", want, text)
		}
	}
}

func TestRenderer_Render_MultipleItems(t *testing.T) {
	p1 := shared.MustNewMoney(1000, "EUR")
	p2 := shared.MustNewMoney(500, "EUR")
	i1, err := invoice.NewItem("v-1", "SKU-1", "Shirt", 2, p1)
	if err != nil {
		t.Fatalf("NewItem i1: %v", err)
	}
	i2, err := invoice.NewItem("v-2", "SKU-2", "Hat", 3, p2)
	if err != nil {
		t.Fatalf("NewItem i2: %v", err)
	}
	tax := shared.MustNewMoney(700, "EUR")
	inv, err := invoice.NewInvoice("inv-2", "ord-2", "cust-2", "EUR", []invoice.Item{i1, i2}, tax)
	if err != nil {
		t.Fatalf("NewInvoice: %v", err)
	}
	inv.SetInvoiceNumberFromDB(99)

	r := invoicepdf.NewRenderer()
	pdf, err := r.Render(inv, invoice.SellerBlock{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Error("output does not start with PDF magic bytes")
	}
	if len(pdf) < 100 {
		t.Errorf("PDF suspiciously small: %d bytes", len(pdf))
	}
}

func TestRenderer_Render_PageBreakKeepsRowAndTotals(t *testing.T) {
	price := shared.MustNewMoney(100, "EUR")
	items := make([]invoice.Item, 0, 40)
	for i := 0; i < 40; i++ {
		name := fmt.Sprintf("Wrapped product line %02d with a long Polish name Kraków Gdańsk Spółka enough to wrap", i)
		item, err := invoice.NewItem(fmt.Sprintf("v-%d", i), fmt.Sprintf("SKU-%02d", i), name, 1, price)
		if err != nil {
			t.Fatalf("NewItem %d: %v", i, err)
		}
		items = append(items, item)
	}
	tax := shared.MustNewMoney(920, "EUR")
	inv, err := invoice.NewInvoice("inv-pages", "ord-pages", "cust-1", "EUR", items, tax)
	if err != nil {
		t.Fatalf("NewInvoice: %v", err)
	}
	inv.SetInvoiceNumberFromDB(55)

	pdf, err := invoicepdf.NewRenderer().Render(inv, invoice.SellerBlock{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	text := extractUTF16PDFStrings(t, pdf)
	if !strings.Contains(text, "Wrapped product line 00") {
		t.Errorf("missing first row\n%s", text)
	}
	if !strings.Contains(text, "Wrapped product line 39") {
		t.Errorf("missing last row after page break\n%s", text)
	}
	if !strings.Contains(text, "Kraków") || !strings.Contains(text, "Spółka") {
		t.Errorf("wrapped name glyphs missing\n%s", text)
	}
	for _, want := range []string{"Subtotal", "Tax", "Total"} {
		if !strings.Contains(text, want) {
			t.Errorf("totals missing %q\n%s", want, text)
		}
	}
	// Table header should repeat on later pages.
	if strings.Count(text, "Unit Price") < 2 {
		t.Errorf("expected repeated table header across pages; Unit Price count too low\n%s", text)
	}
}

func TestRenderer_Render_TallRowSplitsAcrossPages(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 200; i++ {
		b.WriteString(fmt.Sprintf("word%d ", i))
	}
	price := shared.MustNewMoney(100, "EUR")
	item, err := invoice.NewItem("v-1", "SKU-TALL", b.String(), 1, price)
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	inv, err := invoice.NewInvoice("inv-tall", "ord-tall", "cust-1", "EUR", []invoice.Item{item}, shared.MustNewMoney(23, "EUR"))
	if err != nil {
		t.Fatalf("NewInvoice: %v", err)
	}
	inv.SetInvoiceNumberFromDB(1)
	pdf, err := invoicepdf.NewRenderer().Render(inv, invoice.SellerBlock{})
	if err != nil {
		t.Fatalf("Render tall row: %v", err)
	}
	text := extractUTF16PDFStrings(t, pdf)
	if !strings.Contains(text, "word0") || !strings.Contains(text, "word199") {
		t.Errorf("split row missing ends\n%s", text)
	}
	if !strings.Contains(text, "SKU-TALL") {
		t.Errorf("SKU missing\n%s", text)
	}
	if strings.Count(text, "Unit Price") < 2 {
		t.Errorf("expected repeated header across pages\n%s", text)
	}
	// Amounts stay on the first fragment only; continuation must not look like a second priced line.
	// (Subtotal is also €1.00 — assert the qty+unit+line cluster once.)
	if n := strings.Count(text, "1 €1.00 €1.00"); n != 1 {
		t.Errorf("priced first fragment count = %d, want 1\n%s", n, text)
	}
	contIdx := strings.LastIndex(text, "Unit Price")
	if contIdx < 0 {
		t.Fatal("missing continued-page header")
	}
	if strings.Contains(text[contIdx:], "1 €1.00 €1.00") {
		t.Errorf("continuation page must not redraw qty/amounts\n%s", text[contIdx:])
	}
}

func TestRenderer_Render_LongItemNameWraps(t *testing.T) {
	longName := "Ręcznie szyte skórzane buty trekkingowe z membraną wodoodporną model Kraków-Gdańsk XL"
	price := shared.MustNewMoney(1000, "EUR")
	item, err := invoice.NewItem("v-1", "SKU-LONG-PRODUCT-CODE-001", longName, 1, price)
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	tax := shared.MustNewMoney(230, "EUR")
	inv, err := invoice.NewInvoice("inv-long", "ord-long", "cust-1", "EUR", []invoice.Item{item}, tax)
	if err != nil {
		t.Fatalf("NewInvoice: %v", err)
	}
	inv.SetInvoiceNumberFromDB(7)

	pdf, err := invoicepdf.NewRenderer().Render(inv, invoice.SellerBlock{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	text := extractUTF16PDFStrings(t, pdf)
	for _, want := range []string{"Ręcznie", "Kraków", "Gdańsk", "SKU-LONG-PROD", "UCT-CODE-001"} {
		if !strings.Contains(text, want) {
			t.Errorf("extracted PDF text missing %q (truncation?)\n---\n%s\n---", want, text)
		}
	}
	// Wrapped SKU may insert a space at the break; compact before asserting full code.
	compact := strings.ReplaceAll(text, " ", "")
	if !strings.Contains(compact, "SKU-LONG-PRODUCT-CODE-001") {
		t.Errorf("full SKU missing after wrap\n---\n%s\n---", text)
	}
	if strings.Contains(text, "…") {
		t.Error("PDF must not truncate item names with ellipsis")
	}
}

func TestRenderer_Render_ZeroTax(t *testing.T) {
	price := shared.MustNewMoney(500, "USD")
	item, err := invoice.NewItem("v-1", "SKU-1", "Widget", 1, price)
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	zeroTax := shared.MustNewMoney(0, "USD")
	inv, err := invoice.NewInvoice("inv-3", "ord-3", "cust-3", "USD", []invoice.Item{item}, zeroTax)
	if err != nil {
		t.Fatalf("NewInvoice: %v", err)
	}
	inv.SetInvoiceNumberFromDB(1)

	r := invoicepdf.NewRenderer()
	pdf, err := r.Render(inv, invoice.SellerBlock{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Error("output does not start with PDF magic bytes")
	}
}

// extractUTF16PDFStrings inflates content streams and decodes fpdf UTF-8 font
// Tj literals (UTF-16BE inside PDF strings), so assertions check drawable text.
func extractUTF16PDFStrings(t *testing.T, pdf []byte) string {
	t.Helper()
	var out strings.Builder
	rest := pdf
	for {
		idx := bytes.Index(rest, []byte("stream"))
		if idx < 0 {
			break
		}
		start := idx + len("stream")
		if start < len(rest) && rest[start] == '\r' {
			start++
		}
		if start < len(rest) && rest[start] == '\n' {
			start++
		}
		end := bytes.Index(rest[start:], []byte("endstream"))
		if end < 0 {
			break
		}
		payload := rest[start : start+end]
		rest = rest[start+end+len("endstream"):]
		r, err := zlib.NewReader(bytes.NewReader(payload))
		if err != nil {
			continue
		}
		decoded, err := io.ReadAll(r)
		_ = r.Close()
		if err != nil || len(decoded) > 50_000 {
			continue // skip font binary blobs
		}
		out.WriteString(decodePDFUTF16Literals(decoded))
		out.WriteByte('\n')
	}
	return out.String()
}

func decodePDFUTF16Literals(stream []byte) string {
	var b strings.Builder
	i := 0
	for i < len(stream) {
		if stream[i] != '(' {
			i++
			continue
		}
		i++
		var lit []byte
		for i < len(stream) {
			if stream[i] == ')' {
				i++
				break
			}
			if stream[i] == '\\' && i+1 < len(stream) {
				i++
				lit = append(lit, stream[i])
				i++
				continue
			}
			lit = append(lit, stream[i])
			i++
		}
		if len(lit) >= 2 && len(lit)%2 == 0 && mostlyLatinUTF16(lit) {
			u16 := make([]uint16, 0, len(lit)/2)
			for j := 0; j+1 < len(lit); j += 2 {
				u16 = append(u16, uint16(lit[j])<<8|uint16(lit[j+1]))
			}
			b.WriteString(string(utf16.Decode(u16)))
			b.WriteByte(' ')
		}
	}
	return b.String()
}

// mostlyLatinUTF16 reports whether most UTF-16BE code units of lit have a
// zero high byte: text literals of the UTF-8 font. Checking every unit, not
// just the first, keeps strings that start with "€" (U+20AC, PR-2202).
func mostlyLatinUTF16(lit []byte) bool {
	zero := 0
	for j := 0; j < len(lit); j += 2 {
		if lit[j] == 0 {
			zero++
		}
	}
	return zero*2 > len(lit)/2
}

// PR-1917: a discounted line shows unit price, its discount and the net.
func TestRenderer_Render_LineDiscount(t *testing.T) {
	item, err := invoice.NewItem("v-1", "SKU-1", "Shirt", 2, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	if err := item.SetDiscount(shared.MustNewMoney(200, "EUR")); err != nil {
		t.Fatalf("SetDiscount: %v", err)
	}
	inv, err := invoice.NewInvoice("inv-d", "ord-d", "cust-1", "EUR", []invoice.Item{item}, shared.MustNewMoney(414, "EUR"))
	if err != nil {
		t.Fatalf("NewInvoice: %v", err)
	}
	pdf, err := invoicepdf.NewRenderer().Render(inv, invoice.SellerBlock{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	text := extractUTF16PDFStrings(t, pdf)
	for _, want := range []string{"Discount", "Net", "2 €10.00 -€2.00 €18.00", "Subtotal: €18.00", "Total: €22.14"} {
		if !strings.Contains(text, want) {
			t.Errorf("PDF text missing %q\n---\n%s\n---", want, text)
		}
	}
}

// PR-2202: money follows the format locale sealed on the invoice and the
// currency's own decimals.
func TestRenderer_Render_MoneyByFormatLocale(t *testing.T) {
	cases := []struct {
		tag, currency string
		unit, tax     int64
		want          []string
	}{
		{"pl-PL", "PLN", 123450, 0, []string{"1234,50 zł", "Total: 2469,00 zł"}},
		{"en-US", "JPY", 1235, 0, []string{"¥1,235", "Total: ¥2,470"}},
		{"", "EUR", 1000, 380, []string{"€10.00", "Total: €23.80"}},
	}
	for _, c := range cases {
		item, err := invoice.NewItem("v-1", "SKU-1", "Shirt", 2, shared.MustNewMoney(c.unit, c.currency))
		if err != nil {
			t.Fatalf("NewItem: %v", err)
		}
		inv, err := invoice.NewInvoice("inv-l", "ord-l", "cust-1", c.currency, []invoice.Item{item}, shared.MustNewMoney(c.tax, c.currency))
		if err != nil {
			t.Fatalf("NewInvoice: %v", err)
		}
		inv.SetFormatLocale(c.tag)
		pdf, err := invoicepdf.NewRenderer().Render(inv, invoice.SellerBlock{})
		if err != nil {
			t.Fatalf("Render: %v", err)
		}
		text := extractUTF16PDFStrings(t, pdf)
		for _, want := range c.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s %s: PDF text missing %q\n---\n%s\n---", c.tag, c.currency, want, text)
			}
		}
	}
}

// PR-2203: the invoice date follows the sealed format locale (UTC day until
// PR-2211); invoices without one stay ISO.
// PR-2211: the date is taken in the sealed time zone; "" (older invoices)
// and an unknown name keep UTC.
func TestRenderer_Render_DateInSealedTimeZone(t *testing.T) {
	for _, c := range []struct{ zone, want string }{
		{"Europe/Warsaw", "Date: 16.12.2026"},
		{"America/New_York", "Date: 15.12.2026"},
		{"", "Date: 15.12.2026"},
		{"Mars/Base", "Date: 15.12.2026"},
	} {
		item, err := invoice.NewItem("v-1", "SKU-1", "Shirt", 1, shared.MustNewMoney(1000, "EUR"))
		if err != nil {
			t.Fatalf("NewItem: %v", err)
		}
		inv := invoice.NewInvoiceFromDB("inv-z", 8, "ord-z", "cust-1", "EUR",
			shared.MustNewMoney(1000, "EUR"), shared.MustNewMoney(0, "EUR"), shared.MustNewMoney(1000, "EUR"),
			time.Date(2026, 12, 15, 23, 30, 0, 0, time.UTC))
		if err := inv.SetItemsFromDB([]invoice.Item{item}); err != nil {
			t.Fatalf("SetItemsFromDB: %v", err)
		}
		inv.SetFormatLocale("pl-PL")
		inv.SetTimeZone(c.zone)
		pdf, err := invoicepdf.NewRenderer().Render(inv, invoice.SellerBlock{})
		if err != nil {
			t.Fatalf("Render: %v", err)
		}
		if text := extractUTF16PDFStrings(t, pdf); !strings.Contains(text, c.want) {
			t.Errorf("%q: PDF text missing %q\n%s", c.zone, c.want, text)
		}
	}
}

func TestRenderer_Render_DateByFormatLocale(t *testing.T) {
	for _, c := range []struct{ tag, want string }{
		{"pl-PL", "Date: 15.12.2026"},
		{"en-US", "Date: 12/15/2026"},
		{"", "Date: 2026-12-15"},
	} {
		item, err := invoice.NewItem("v-1", "SKU-1", "Shirt", 1, shared.MustNewMoney(1000, "EUR"))
		if err != nil {
			t.Fatalf("NewItem: %v", err)
		}
		inv := invoice.NewInvoiceFromDB("inv-d", 7, "ord-d", "cust-1", "EUR",
			shared.MustNewMoney(1000, "EUR"), shared.MustNewMoney(0, "EUR"), shared.MustNewMoney(1000, "EUR"),
			time.Date(2026, 12, 15, 22, 0, 0, 0, time.UTC))
		if err := inv.SetItemsFromDB([]invoice.Item{item}); err != nil {
			t.Fatalf("SetItemsFromDB: %v", err)
		}
		inv.SetFormatLocale(c.tag)
		pdf, err := invoicepdf.NewRenderer().Render(inv, invoice.SellerBlock{})
		if err != nil {
			t.Fatalf("Render: %v", err)
		}
		if text := extractUTF16PDFStrings(t, pdf); !strings.Contains(text, c.want) {
			t.Errorf("%q: PDF text missing %q\n%s", c.tag, c.want, text)
		}
	}
}

// PR-2237b: labels come from the pack in the invoice's sealed language; an
// older invoice uses its format locale's language, and without a pack they
// stay English.
func TestRenderer_Render_LabelsInInvoiceLanguage(t *testing.T) {
	pl, err := i18n.NewPack("pl.yaml", "pl", map[string]i18n.Message{
		"INVOICE":             {Text: "FAKTURA"},
		"Invoice #: {number}": {Text: "Nr faktury: {number}"},
		"Unit Price":          {Text: "Cena jedn."},
		"Total:":              {Text: "Razem:"},
	})
	if err != nil {
		t.Fatal(err)
	}
	withPL := invoicepdf.NewRenderer(invoicepdf.WithMessages(i18n.NewCatalog(i18n.NewPackLayer(pl))))
	for _, c := range []struct {
		name, label, format string
		r                   *invoicepdf.Renderer
		want                []string
	}{
		{"sealed", "pl", "en-GB", withPL, []string{"FAKTURA", "Nr faktury: 42", "Cena jedn.", "Razem:", "Subtotal:"}},
		{"older invoice", "", "pl-PL", withPL, []string{"FAKTURA", "Nr faktury: 42"}},
		{"English", "en", "en-GB", withPL, []string{"INVOICE", "Invoice #: 42", "Unit Price", "Total:"}},
		{"no pack", "pl", "pl-PL", invoicepdf.NewRenderer(), []string{"INVOICE", "Invoice #: 42"}},
	} {
		inv := testInvoice(t)
		inv.SetLabelLanguage(c.label)
		inv.SetFormatLocale(c.format)
		pdf, err := c.r.Render(inv, invoice.SellerBlock{})
		if err != nil {
			t.Fatalf("%s: Render: %v", c.name, err)
		}
		text := extractUTF16PDFStrings(t, pdf)
		for _, want := range c.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s: PDF text missing %q\n%s", c.name, want, text)
			}
		}
	}
}

// PR-1913b: an invoice with tax-inclusive lines says the unit prices
// include VAT; an exclusive invoice does not.
func TestRenderer_Render_IncludedTaxNote(t *testing.T) {
	const note = "Unit prices and discounts include VAT."
	r := invoicepdf.NewRenderer()
	item, err := invoice.NewItem("v-1", "SKU-001", "Book", 1, shared.MustNewMoney(12300, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	if err := item.SetIncludedTax(shared.MustNewMoney(2300, "EUR")); err != nil {
		t.Fatalf("SetIncludedTax: %v", err)
	}
	inv, err := invoice.NewInvoice("inv-1", "ord-1", "cust-1", "EUR", []invoice.Item{item}, shared.MustNewMoney(2300, "EUR"))
	if err != nil {
		t.Fatalf("NewInvoice: %v", err)
	}
	pdf, err := r.Render(inv, invoice.SellerBlock{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if text := extractUTF16PDFStrings(t, pdf); !strings.Contains(text, note) {
		t.Fatalf("inclusive invoice missing %q", note)
	}
	plain, err := r.Render(testInvoice(t), invoice.SellerBlock{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if text := extractUTF16PDFStrings(t, plain); strings.Contains(text, note) {
		t.Fatalf("exclusive invoice must not carry %q", note)
	}
}
