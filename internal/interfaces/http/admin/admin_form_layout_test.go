package admin_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// PR-2155: the shared admin form layout. Fields flow in columns with a
// minimum width that scale up to an even share of the form's max width;
// blocks take a row; inputs are capped by kind; buttons keep their width.
func TestAdminFormLayout_CSS(t *testing.T) {
	css := readAdminDist(t, "admin.css")
	grid := cssRuleBody(t, css, ".admin-form-fields > fieldset")
	for _, want := range []string{
		"--admin-form-col-min: 15rem;",
		"display: grid;",
		"grid-template-columns: repeat(auto-fill, minmax(min(100%, var(--admin-form-col-min)), 1fr));",
		"gap: var(--space-4) var(--space-5);",
	} {
		if !strings.Contains(grid, want) {
			t.Errorf(".admin-form grid missing %q", want)
		}
	}
	if !strings.Contains(css, "\n.admin-form,\n.admin-form > fieldset,\n.admin-form-section,\n.admin-form-section > fieldset,\n.admin-form-fields,\n.admin-form-fields > fieldset {") {
		t.Error("a fieldset or a section in an admin form lays out its fields like the form (PR-2156 sections)")
	}
	if !strings.Contains(css, "\n.admin-form > fieldset,\n.admin-form-section > fieldset,\n.admin-form-fields > fieldset {\n    margin: 0;") {
		t.Error("a fieldset in a form or form section keeps no outer margin; the grid gap spaces it")
	}
	if !strings.Contains(cssRuleBody(t, css, ".admin-form"), "max-width: 72rem;") {
		t.Error(".admin-form needs its max width")
	}
	for sel, want := range map[string]string{
		`.admin-form :is(input:not([type="checkbox"], [type="radio"], [type="file"]), select)`:          "max-width: 40ch;",
		`.admin-form :is(input[type="number"], input[inputmode="decimal"], input[inputmode="numeric"])`: "max-width: 12rem;",
		".admin-form textarea": "max-width: 75ch;",
		`.admin-form :is(button, [type="submit"], [type="button"], [type="reset"])`:               "width: auto;",
		`.admin-form label > :is(input:not([type="checkbox"], [type="radio"]), select, textarea)`: "display: block;",
		".admin-field": "display: grid;",
		`:is(.admin-form, .admin-form > fieldset, .admin-form-section, .admin-form-section > fieldset, .admin-form-fields, .admin-form-fields > fieldset, .admin-field) > :is(p, small, .admin-form-hint, .settings-scope-note)`: "max-width: 75ch;",
		".product-grid-picker-filters label": "flex: 0 1 20rem;",
		".product-visibility-row":            "grid-template-columns: minmax(8rem, 10rem) minmax(12rem, 24rem);",
	} {
		if !strings.Contains(cssRuleBody(t, css, sel), want) {
			t.Errorf("%s missing %q", sel, want)
		}
	}
	wide := cssRuleBody(t, css, `:is(.admin-form, .admin-form > fieldset, .admin-form-section, .admin-form-section > fieldset, .admin-form-fields, .admin-form-fields > fieldset) > :is(fieldset, section, details, div:not(.admin-field), p, h3, h4, small, button, .admin-form-hint, .settings-scope-note, .admin-form-wide, label:has(textarea), label:has(input[type="checkbox"]), label:has(input[type="file"]))`)
	if !strings.Contains(wide, "grid-column: 1 / -1;") {
		t.Error("blocks, buttons, hints, check boxes and text areas take a whole row")
	}
	// The product page forms left the old two-column list.
	for _, old := range []string{"\n#product-form,\n", "\n    #product-form,\n", "\n.product-bundle-modes,\n", "#product-form > label:has(textarea)"} {
		if strings.Contains(css, old) {
			t.Errorf("admin.css still lays out a product form the old way: %q", old)
		}
	}
}

// Every form on the product page uses the layout; a field and its hint
// share a cell.
func TestAdminFormLayout_ProductPageForms(t *testing.T) {
	for file, wants := range map[string][]string{
		"admin.js": {
			`<form id="product-form" class="admin-form">`,
			`<form id="variant-create-form" class="admin-form"`,
			`<form id="product-extensions-form" class="admin-form">`,
			`<div class="admin-form"><label>Filter categories`,
		},
		"stock_rules_admin_ui.js":         {`<form data-stock-rules-form class="admin-form">`, `<div class="admin-field admin-form-wide"><label>Track stock`, `<div class="admin-field"><label>Backorders`},
		"product_tax_class_field.js":      {`<div class="admin-field admin-form-wide"><label>Tax class`, `(Reduced).</small></div>`},
		"product_downloadable_section.js": {`<form data-attach-file-form class="admin-form">`, `<form data-private-upload-form class="admin-form">`, `<form data-grant-settings-form class="admin-form">`},
		"product_linked_section.js":       {`<form data-add-parent-form class="admin-form">`, `<form data-add-category-form class="admin-form">`},
		"product_composition_section.js":  {`<div class="product-bundle-modes admin-form">`},
		"product_relations_section.js":    {`<div class="admin-form"><label>Add a product`},
	} {
		src := readAdminDist(t, file)
		for _, want := range wants {
			if !strings.Contains(src, want) {
				t.Errorf("%s missing %q", file, want)
			}
		}
	}
}

// PR-2155b: the settings screens and the catalog and content editors use
// the layout, and the old two-column list is gone.
func TestAdminFormLayout_SettingsAndEditors(t *testing.T) {
	for file, wants := range map[string][]string{
		"admin.js": {
			// Settings screens (the forms the old list laid out).
			`<form id="abandoned-cart-form" class="admin-form">`,
			`<form id="recommendations-form" class="admin-form">`,
			`<form id="settings-legal-form" class="admin-form">`,
			`<form id="settings-email-form" class="admin-form">`,
			`<form id="settings-media-form" class="admin-form">`,
			`<form id="settings-regional-form" class="admin-form">`,
			`<form id="store-identity-form" class="admin-form">`,
			`<form id="store-tax-form" class="admin-form">`,
			`<form id="store-address-role-form" class="admin-form"`,
			`<form id="integrations-plugin-form" class="settings-form admin-form">`,
			// A field and its hint share a cell.
			`<div class="admin-field admin-form-wide"><label><input type="checkbox" name="cart_recovery_enabled"`,
			`<div class="admin-field"><label>Delay (hours)`,
			`<div class="admin-field admin-form-wide"><label><input type="checkbox" name="similar_products_enabled"`,
			`<div class="admin-field admin-form-wide"><label><input type="checkbox" name="omnibus_enabled"`,
			`<div class="admin-field admin-form-wide"><label>Default producer registration number`,
			`<div class="admin-field admin-form-wide"><label>Default Currency`,
			`<div class="admin-field admin-form-wide"><label>Time zone`,
			`<div class="admin-field"><label>SMTP Password`,
			`<div class="admin-field admin-form-wide"><label for="plugin-`,
			// Catalog and content editors.
			`<form id="category-form" class="admin-form">`,
			`<form id="attribute-form" class="admin-form">`,
			`<form id="attribute-group-form" class="admin-form">`,
			`<form id="page-form" class="admin-form">`,
			`<form id=\"block-form\" class=\"admin-form\">`,
			`<form id="coupon-form" class="admin-form">`,
			`<form id="promotion-form" class="admin-form">`,
			`<div id=\"block-config-fields\" class=\"admin-form-fields\">`,
			`<div id="promotion-guided-panel" class="admin-form-fields">`,
			`<div class="admin-field"><label>Code<input name="code"`,
			`<div class="admin-field"><label>End at`,
			// Titled panels outside a form.
			`<section id="category-products-panel" class="admin-section" style="display:none;">`,
			`<section class="admin-section"><h3>Content blocks</h3>`,
			`<section class="admin-section"><h3>Members</h3>`,
		},
		"stock_rules_admin_ui.js":      {`<form data-stock-settings-form class="admin-form">`, `<div class="admin-field admin-form-wide"><label><input type="checkbox" name="back_in_stock"`},
		"tax_rates_admin_ui.js":        {`<form id="tax-rates-save" class="admin-form">`},
		"checkout_methods_admin_ui.js": {`<form class="checkout-method-form admin-form"`, `<div class="form-row admin-field"><label for=`},
		"download_grant_admin_ui.js":   {`<section class="admin-section" data-download-grants-panel>`},
		"voucher_admin_ui.js":          {`<section class="admin-section" data-vouchers-panel>`},
		"email_templates_admin_ui.js":  {`<section class="admin-section">`},
	} {
		src := readAdminDist(t, file)
		for _, want := range wants {
			if !strings.Contains(src, want) {
				t.Errorf("%s missing %q", file, want)
			}
		}
	}
	for _, file := range []string{"admin.js", "download_grant_admin_ui.js", "voucher_admin_ui.js", "email_templates_admin_ui.js"} {
		if strings.Contains(readAdminDist(t, file), `<section style="margin-top:2rem"`) {
			t.Errorf("%s: a titled panel still sets its own margin; use .admin-section", file)
		}
	}
	editors := readAdminDist(t, "admin.js")
	for _, fn := range []string{"renderBlockFormBaseFields", "renderPromotionFormFields", "renderCouponFormFields", "renderAttributeFormFields", "renderAttributeGroupForm", "renderPageFormFields"} {
		i := strings.Index(editors, "function "+fn+"(")
		if i < 0 {
			t.Fatalf("admin.js: %s not found", fn)
		}
		body := editors[i:]
		if j := strings.Index(body[1:], "\n    function "); j > 0 {
			body = body[:j+1]
		}
		if strings.Contains(body, `margin-top:1rem\"><button`) || strings.Contains(body, `margin-top:1rem"><button`) {
			t.Errorf("%s: the Save row sets its own margin; use .admin-form-actions", fn)
		}
	}
	css := readAdminDist(t, "admin.css")
	if !strings.Contains(cssRuleBody(t, css, ".admin-field > button.password-toggle"), "margin: 0;") {
		t.Error("the Show password button in a field cell must not pull up over its field")
	}
	for _, old := range []string{".settings-grid form", "#tax-rates-save", "#store-identity-form", "#store-address-role-form", "#settings-legal-form"} {
		if strings.Contains(css, old) {
			t.Errorf("admin.css still lays out a settings form by name: %q", old)
		}
	}
}

// PR-2155c: every admin form uses the layout. The exceptions are not page
// forms: the login page, dialogs, the media picker search bar and the two
// bulk edit tables (one row per field, laid out by the table).
func TestAdminFormLayout_EveryForm(t *testing.T) {
	exceptions := []string{
		`<form id="login-form"`,
		`<form method="dialog"`,
		`<form class="media-picker-search"`,
		`<form data-cust-form>`,
		`<form data-batch-attributes-form>`,
	}
	entries, err := os.ReadDir("dist")
	if err != nil {
		t.Fatal(err)
	}
	tag := regexp.MustCompile(`<form[^>]*>`)
	seen := 0
	for _, e := range entries {
		name := e.Name()
		if !(strings.HasSuffix(name, ".js") || strings.HasSuffix(name, ".html")) || strings.HasSuffix(name, "_test.js") {
			continue
		}
		for _, form := range tag.FindAllString(readAdminDist(t, name), -1) {
			seen++
			if strings.Contains(form, "admin-form") {
				continue
			}
			allowed := false
			for _, ex := range exceptions {
				if strings.HasPrefix(strings.ReplaceAll(form, `\"`, `"`), ex) {
					allowed = true
				}
			}
			if !allowed {
				t.Errorf("%s: %s does not use .admin-form", name, form)
			}
		}
	}
	if seen < 60 {
		t.Fatalf("found %d form tags; the scan is not reading the admin files", seen)
	}
}

// PR-2155c: the remaining forms, their field cells and Save rows.
func TestAdminFormLayout_RemainingForms(t *testing.T) {
	for file, wants := range map[string][]string{
		"admin.js": {
			`<div class="admin-field"><label>Code<input name="code" required pattern=`,
			`<div class="admin-field"><label>Current Password`,
			`<div class="admin-field"><label>New Password`,
			`"<div class=\"admin-field admin-form-wide\"><label>Code<input name=\"code\" value=\"\" required placeholder=\"acme.gift.wrap_level\">`,
			`<div class=\"admin-field admin-form-wide\"><label>Storage mode`,
			`EXTENSION_FIELD_HINTS.storage + "</small></div>"`,
			`'<div class="admin-form-actions"><button type="submit">Add rate</button></div>'`,
			`'<div class="admin-form-actions"><button type="submit">Save menu</button></div>'`,
			`"<div class=\"admin-form-actions\"><button type=\"submit\">Issue credit</button></div>"`,
		},
		"tax_rates_admin_ui.js":         {`<div class="admin-field admin-form-wide"><label>Default tax class`, `<div class="admin-field admin-form-wide"><label><input type="checkbox" name="tax_included"`},
		"store_information_admin_ui.js": {`<div class="admin-field admin-form-wide"><label>Other languages`},
		"email_templates_admin_ui.js":   {`<div class="admin-form-actions" id="email-template-write-actions">`},
		"assignment_admin_ui.js":        {`<label class="admin-form-wide">Parent unit id <input name="parent_unit_id" required placeholder=`, `<section class="admin-section">`},
	} {
		src := readAdminDist(t, file)
		for _, want := range wants {
			if !strings.Contains(src, want) {
				t.Errorf("%s missing %q", file, want)
			}
		}
	}
	for file, bad := range map[string][]string{
		"admin.js":               {`<div style="margin-top:0.75rem">`, `<div style=\"margin-top:0.75rem\">`, `<div style="margin-top:1rem"><button type="submit">Save`, `<div style=\"margin-top:1rem\"><button type=\"submit\">Save`},
		"assignment_admin_ui.js": {`min-width:28rem`, `<section style=`},
		"voucher_admin_ui.js":    {`<p><label>`},
	} {
		src := readAdminDist(t, file)
		for _, b := range bad {
			if strings.Contains(src, b) {
				t.Errorf("%s still has %q", file, b)
			}
		}
	}
	css := readAdminDist(t, "admin.css")
	if !strings.Contains(cssRuleBody(t, css, `.admin-form label.admin-form-wide > input:not([type="checkbox"], [type="radio"], [type="file"])`), "max-width: 75ch;") {
		t.Error("a long one-line value on its own row gets 75 characters")
	}
	if !strings.Contains(cssRuleBody(t, css, ".order-detail-side"), "grid-template-columns: minmax(0, 1fr);") {
		t.Error("the order side column must not grow to the shipment form's columns")
	}
}
