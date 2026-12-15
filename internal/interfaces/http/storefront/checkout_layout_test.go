package storefront_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

func TestStorefrontCart_LineAndSummary(t *testing.T) {
	body := renderCartPage(t, storefront.StorefrontCartPageData{
		Items: []storefront.StorefrontCartItem{{
			ProductName:   "Wireless Mouse",
			ProductSlug:   "wireless-mouse",
			VariantName:   "Black",
			VariantSKU:    "MOUSE-BLK",
			VariantID:     "v1",
			Quantity:      2,
			UnitPriceText: "PLN 49.99",
			LineTotalText: "PLN 99.98",
		}},
		Summary: storefront.StorefrontCartSummary{ItemCount: 1, TotalQuantity: 2, SubtotalText: "PLN 99.98"},
	})
	for _, needle := range []string{
		"<h1>Shopping Cart</h1>",
		`href="/products/wireless-mouse"`,
		"Wireless Mouse",
		"Black",
		"MOUSE-BLK",
		`name="quantity" type="number" min="1" step="1"`,
		`hx-post="/cart/update"`,
		`hx-post="/cart/remove"`,
		"PLN 99.98",
		`href="/checkout/address"`,
		">Checkout</a>",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("cart missing %q", needle)
		}
	}
	for _, gone := range []string{"Basket", "Distinct items", "ready for checkout", "Nothing to show"} {
		if strings.Contains(body, gone) {
			t.Fatalf("cart still has %q", gone)
		}
	}
}

func TestStorefrontCart_Empty(t *testing.T) {
	body := renderCartPage(t, storefront.StorefrontCartPageData{EmptyMessage: "Your cart is empty."})
	if !strings.Contains(body, "Your cart is empty.") || strings.Contains(body, `href="/checkout/address"`) || strings.Contains(body, "cart-page--filled") {
		t.Fatalf("empty cart:\n%s", body)
	}
}

func TestStorefrontCheckout_AddressError(t *testing.T) {
	body := renderCheckout(t, "checkout_address", storefront.StorefrontCheckoutPageData{
		CSRFToken:     "tok",
		PrimaryAction: "/checkout/shipping",
		ErrorMessage:  "Street is required.",
		ContactEmail:  "ada@example.com",
		Address:       storefront.StorefrontCheckoutAddress{FirstName: "Ada", LastName: "Lovelace"},
		Progress: []storefront.StorefrontCheckoutProgressStep{
			{Label: "Address", Current: true},
			{Label: "Shipping"},
			{Label: "Payment"},
			{Label: "Confirm"},
		},
		Summary: storefront.StorefrontCartSummary{SubtotalText: "PLN 49.99", TotalQuantity: 1},
	})
	for _, needle := range []string{
		"<h1>Address</h1>",
		`aria-current="step"`,
		"Address",
		`role="alert"`,
		"Street is required.",
		`name="csrf_token" value="tok"`,
		`name="contact_email"`,
		`name="street"`,
		"PLN 49.99",
		"<h2>Order summary</h2>",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("address missing %q", needle)
		}
	}
	if strings.Contains(body, "Confirm who this order is for") {
		t.Fatal("address still has the checkout intro")
	}
	summary := strings.Index(body, "Order summary")
	street := strings.Index(body, `name="street"`)
	if summary < 0 || street < 0 || summary < street {
		t.Fatal("summary is not after the address form")
	}
}

func TestStorefrontCheckout_ShippingHidesMethodCode(t *testing.T) {
	body := renderCheckout(t, "checkout_shipping", storefront.StorefrontCheckoutPageData{
		CSRFToken:    "tok",
		ContactEmail: "ada@example.com",
		Address:      storefront.StorefrontCheckoutAddress{FirstName: "Ada", LastName: "Lovelace", Street: "1 Road", City: "Krakow", Postcode: "30-001", Country: "PL"},
		Progress: []storefront.StorefrontCheckoutProgressStep{
			{Label: "Address", Complete: true},
			{Label: "Shipping", Current: true},
			{Label: "Payment"},
			{Label: "Confirm"},
		},
		Rates: []storefront.StorefrontCheckoutRate{{
			Method: "FLAT_RATE", Label: "Flat rate", CostText: "PLN 15.00", Selected: true,
		}},
		Summary: storefront.StorefrontCartSummary{SubtotalText: "PLN 49.99"},
	})
	if !strings.Contains(body, `value="FLAT_RATE"`) || !strings.Contains(body, "Flat rate") || !strings.Contains(body, "PLN 15.00") {
		t.Fatalf("shipping rate:\n%s", body)
	}
	if strings.Contains(body, ">FLAT_RATE<") || strings.Contains(body, "<small>") {
		t.Fatal("shipping method code is visible")
	}
	if !strings.Contains(body, `<label class="checkout-rate checkout-rate--selected">`) || !strings.Contains(body, `<fieldset class="checkout-fieldset">`) {
		t.Fatal("shipping rate is not a label inside the fieldset")
	}
	css := readDefaultCSS(t)
	rate := cssPath(
		cssNode{tag: "form", classes: []string{"checkout-form"}},
		cssNode{tag: "fieldset", classes: []string{"checkout-fieldset"}},
		cssNode{tag: "label", classes: []string{"checkout-rate", "checkout-rate--selected"}},
	)
	if got := winningCSSDisplay(css, rate); got != "flex" {
		t.Fatalf("shipping rate display = %q, want flex", got)
	}
	field := cssPath(
		cssNode{tag: "form", classes: []string{"checkout-form"}},
		cssNode{tag: "label"},
	)
	if got := winningCSSDisplay(css, field); got != "grid" {
		t.Fatalf("checkout field label display = %q, want grid", got)
	}
	pay := cssPath(
		cssNode{tag: "form", classes: []string{"checkout-form"}},
		cssNode{tag: "fieldset", classes: []string{"checkout-payment-options"}},
		cssNode{tag: "label", classes: []string{"checkout-payment-option"}},
	)
	if got := winningCSSDisplay(css, pay); got == "grid" {
		t.Fatal("payment option label is forced to grid")
	}
}

func TestStorefrontCheckout_PaymentCopy(t *testing.T) {
	body := renderCheckout(t, "checkout_payment", storefront.StorefrontCheckoutPageData{
		CSRFToken: "tok",
		Payment: storefront.StorefrontCheckoutPayment{
			Method:       "manual",
			Label:        "Manual payment",
			Instructions: []string{"Place the order. The confirmation page has the bank transfer details."},
		},
		Progress: []storefront.StorefrontCheckoutProgressStep{
			{Label: "Address", Complete: true},
			{Label: "Shipping", Complete: true},
			{Label: "Payment", Current: true},
			{Label: "Confirm"},
		},
		SelectedRate: &storefront.StorefrontCheckoutRate{Label: "Flat rate", CostText: "PLN 15.00"},
		Summary:      storefront.StorefrontCartSummary{SubtotalText: "PLN 49.99"},
	})
	if strings.Contains(body, "server-rendered") || strings.Contains(body, "client-side") || strings.Contains(body, "orchestration") {
		t.Fatalf("payment copy:\n%s", body)
	}
	if !strings.Contains(body, "bank transfer details") || !strings.Contains(body, `name="payment_method" value="manual"`) {
		t.Fatalf("payment form:\n%s", body)
	}
}

func TestStorefrontCheckout_ConfirmLineTitle(t *testing.T) {
	body := renderCheckout(t, "checkout_confirm", storefront.StorefrontCheckoutPageData{
		Confirmation: &storefront.StorefrontCheckoutConfirmation{
			OrderID:   "11111111-2222-3333-4444-555555555555",
			TotalText: "PLN 64.99",
			Notice:    "Your order has been placed and manual payment instructions are ready.",
			Items: []storefront.StorefrontAccountOrderItem{{
				ProductName:   "Wireless Mouse",
				Name:          "Black",
				SKU:           "MOUSE-BLK",
				Quantity:      1,
				LineTotalText: "PLN 49.99",
			}},
			ContinueURL: "/products",
		},
	})
	if !strings.Contains(body, "<h1>Order Placed</h1>") || !strings.Contains(body, "PLN 64.99") {
		t.Fatalf("confirm heading:\n%s", body)
	}
	total := strings.Index(body, `class="checkout-confirmation__total"`)
	title := strings.Index(body, "<strong>Wireless Mouse</strong>")
	variant := strings.Index(body, "Black · Qty 1")
	ref := strings.Index(body, "Reference 11111111-2222-3333-4444-555555555555")
	if total < 0 || ref < total || title < 0 || variant < title {
		t.Fatalf("confirm line:\n%s", body)
	}
	if strings.Contains(body, "Order #11111111") || strings.Contains(body, "MOUSE-BLK") {
		t.Fatal("confirm still leads with the order id or the SKU")
	}
}

func renderCartPage(t *testing.T, page storefront.StorefrontCartPageData) string {
	t.Helper()
	var buf bytes.Buffer
	if err := loadDefaultTheme(t).Render(&buf, "en", "cart", page); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func renderCheckout(t *testing.T, name string, page storefront.StorefrontCheckoutPageData) string {
	t.Helper()
	var buf bytes.Buffer
	if err := loadDefaultTheme(t).Render(&buf, "en", name, page); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

type cssNode struct {
	tag     string
	classes []string
}

func cssPath(nodes ...cssNode) []cssNode { return nodes }

func readDefaultCSS(t *testing.T) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(repoThemesRoot(t), "default", "static", "css", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	return stripCSSComments(string(body))
}

func winningCSSDisplay(css string, path []cssNode) string {
	bestSpec, bestOrder := -1, -1
	best := ""
	for _, rule := range cssDisplayRules(css) {
		for _, sel := range splitCSSSelectors(rule.sel) {
			comps, ok := parseCSSSelector(sel)
			if !ok {
				if strings.Contains(sel, "checkout-rate") || (strings.Contains(sel, "checkout-form") && strings.Contains(sel, "label")) {
					return "unparsed:" + sel
				}
				continue
			}
			if !cssSelectorMatches(comps, path) {
				continue
			}
			spec := cssSpecificity(comps)
			if spec > bestSpec || (spec == bestSpec && rule.order >= bestOrder) {
				bestSpec, bestOrder, best = spec, rule.order, rule.value
			}
		}
	}
	return best
}

type cssDisplayRule struct {
	sel, value string
	order      int
}

type cssCompound struct {
	tag, combinator string
	classes         []string
}

func cssDisplayRules(css string) []cssDisplayRule {
	var rules []cssDisplayRule
	order := 0
	var walk func(string)
	walk = func(src string) {
		i := 0
		for i < len(src) {
			for i < len(src) && isCSSSpace(src[i]) {
				i++
			}
			start := i
			paren := 0
			for i < len(src) && !(src[i] == '{' && paren == 0) {
				if src[i] == '(' {
					paren++
				} else if src[i] == ')' && paren > 0 {
					paren--
				}
				i++
			}
			if i >= len(src) {
				return
			}
			prelude := strings.TrimSpace(src[start:i])
			i++
			bodyStart := i
			depth := 1
			for i < len(src) && depth > 0 {
				if src[i] == '{' {
					depth++
				} else if src[i] == '}' {
					depth--
				}
				i++
			}
			body := src[bodyStart : i-1]
			if strings.HasPrefix(prelude, "@media") {
				walk(body)
				continue
			}
			if strings.HasPrefix(prelude, "@") || prelude == "" {
				continue
			}
			if value, ok := cssDisplayValue(body); ok {
				rules = append(rules, cssDisplayRule{sel: prelude, value: value, order: order})
				order++
			}
		}
	}
	walk(css)
	return rules
}

func cssDisplayValue(body string) (string, bool) {
	for _, decl := range strings.Split(body, ";") {
		decl = strings.TrimSpace(decl)
		if strings.HasPrefix(decl, "display:") {
			return strings.TrimSpace(strings.TrimPrefix(decl, "display:")), true
		}
	}
	return "", false
}

func splitCSSSelectors(sel string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(sel); i++ {
		switch sel[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(sel[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(sel[start:]))
	return out
}

func parseCSSSelector(sel string) ([]cssCompound, bool) {
	sel = strings.TrimSpace(sel)
	if sel == "" || strings.ContainsAny(sel, `:[]+~*`) {
		return nil, false
	}
	var chunks []string
	var buf strings.Builder
	flush := func() {
		if part := strings.TrimSpace(buf.String()); part != "" {
			chunks = append(chunks, part)
		}
		buf.Reset()
	}
	for i := 0; i < len(sel); i++ {
		if sel[i] == '>' {
			flush()
			chunks = append(chunks, ">")
			continue
		}
		buf.WriteByte(sel[i])
	}
	flush()
	var comps []cssCompound
	comb := ""
	for _, chunk := range chunks {
		if chunk == ">" {
			comb = ">"
			continue
		}
		fields := strings.Fields(chunk)
		for i, field := range fields {
			comp := cssCompound{combinator: comb}
			if i > 0 {
				comp.combinator = " "
			}
			comb = ""
			if !parseCSSCompound(field, &comp) {
				return nil, false
			}
			comps = append(comps, comp)
		}
	}
	return comps, len(comps) > 0
}

func parseCSSCompound(field string, comp *cssCompound) bool {
	rest := field
	if rest == "" {
		return false
	}
	if rest[0] != '.' {
		dot := strings.IndexByte(rest, '.')
		if dot < 0 {
			comp.tag = rest
			return true
		}
		comp.tag = rest[:dot]
		rest = rest[dot:]
	}
	for _, class := range strings.Split(rest, ".") {
		if class == "" {
			continue
		}
		comp.classes = append(comp.classes, class)
	}
	return comp.tag != "" || len(comp.classes) > 0
}

func cssSelectorMatches(comps []cssCompound, path []cssNode) bool {
	i := len(path) - 1
	for ci := len(comps) - 1; ci >= 0; ci-- {
		if ci == len(comps)-1 {
			if i < 0 || !cssNodeMatches(comps[ci], path[i]) {
				return false
			}
			continue
		}
		if comps[ci+1].combinator == ">" {
			i--
			if i < 0 || !cssNodeMatches(comps[ci], path[i]) {
				return false
			}
			continue
		}
		found := false
		for i = i - 1; i >= 0; i-- {
			if cssNodeMatches(comps[ci], path[i]) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func cssNodeMatches(comp cssCompound, node cssNode) bool {
	if comp.tag != "" && comp.tag != node.tag {
		return false
	}
	for _, class := range comp.classes {
		if !cssHasClass(node.classes, class) {
			return false
		}
	}
	return true
}

func cssHasClass(classes []string, want string) bool {
	for _, class := range classes {
		if class == want {
			return true
		}
	}
	return false
}

func cssSpecificity(comps []cssCompound) int {
	spec := 0
	for _, comp := range comps {
		if comp.tag != "" {
			spec++
		}
		spec += len(comp.classes) * 10
	}
	return spec
}

func cssMediaBody(t *testing.T, css, header string) string {
	t.Helper()
	i := strings.Index(css, header)
	if i < 0 {
		t.Fatalf("missing %s", header)
	}
	rest := css[i+len(header):]
	brace := strings.Index(rest, "{")
	if brace < 0 {
		t.Fatalf("%s has no block", header)
	}
	body, _ := cssBalanced(rest[brace+1:])
	return body
}

func cssWithoutMedia(css string) string {
	var b strings.Builder
	for {
		j := strings.Index(css, "@media")
		if j < 0 {
			b.WriteString(css)
			return b.String()
		}
		b.WriteString(css[:j])
		rest := css[j:]
		brace := strings.Index(rest, "{")
		if brace < 0 {
			return b.String()
		}
		_, after := cssBalanced(rest[brace+1:])
		css = after
	}
}

func cssRuleBody(t *testing.T, css, selector string) string {
	t.Helper()
	for css != "" {
		i := 0
		for i < len(css) && isCSSSpace(css[i]) {
			i++
		}
		css = css[i:]
		if css == "" {
			break
		}
		if strings.HasPrefix(css, "@") {
			brace := strings.Index(css, "{")
			semi := strings.Index(css, ";")
			if brace >= 0 && (semi < 0 || brace < semi) {
				_, css = cssBalanced(css[brace+1:])
				continue
			}
			if semi >= 0 {
				css = css[semi+1:]
				continue
			}
			break
		}
		brace := strings.Index(css, "{")
		if brace < 0 {
			break
		}
		prelude := strings.TrimSpace(css[:brace])
		body, after := cssBalanced(css[brace+1:])
		if cssPreludeHas(prelude, selector) {
			return strings.TrimSpace(body)
		}
		css = after
	}
	t.Fatalf("missing rule %s", selector)
	return ""
}

func cssPreludeHas(prelude, selector string) bool {
	for _, part := range strings.Split(prelude, ",") {
		if strings.TrimSpace(part) == selector {
			return true
		}
	}
	return false
}

func cssBalanced(s string) (string, string) {
	depth := 1
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[:i], s[i+1:]
			}
		}
	}
	return s, ""
}

func normalizeCSSDecls(body string) string {
	var decls []string
	for _, decl := range strings.Split(body, ";") {
		decl = strings.Join(strings.Fields(decl), " ")
		if decl != "" {
			decls = append(decls, decl)
		}
	}
	sortStrings(decls)
	return strings.Join(decls, ";")
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		j := i
		for j > 0 && values[j] < values[j-1] {
			values[j], values[j-1] = values[j-1], values[j]
			j--
		}
	}
}

func stripCSSComments(css string) string {
	var b strings.Builder
	for i := 0; i < len(css); i++ {
		if i+1 < len(css) && css[i] == '/' && css[i+1] == '*' {
			end := strings.Index(css[i+2:], "*/")
			if end < 0 {
				break
			}
			i += 2 + end + 1
			continue
		}
		b.WriteByte(css[i])
	}
	return b.String()
}

func isCSSSpace(b byte) bool {
	return b == ' ' || b == '\n' || b == '\t' || b == '\r'
}
