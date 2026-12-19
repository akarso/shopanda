package admin_test

import (
	"strings"
	"testing"
)

// PR-2155: the shared admin form layout. Fields flow in columns with a
// minimum width that scale up to an even share of the form's max width;
// blocks take a row; inputs are capped by kind; buttons keep their width.
func TestAdminFormLayout_CSS(t *testing.T) {
	css := readAdminDist(t, "admin.css")
	grid := cssRuleBody(t, css, ".admin-form-section > fieldset")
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
	if !strings.Contains(css, "\n.admin-form,\n.admin-form > fieldset,\n.admin-form-section,\n.admin-form-section > fieldset {") {
		t.Error("a fieldset or a section in an admin form lays out its fields like the form (PR-2156 sections)")
	}
	if !strings.Contains(css, "\n.admin-form > fieldset,\n.admin-form-section > fieldset {\n    margin: 0;") {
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
		`:is(.admin-form, .admin-form > fieldset, .admin-form-section, .admin-form-section > fieldset, .admin-field) > :is(p, small, .admin-form-hint, .settings-scope-note)`: "max-width: 75ch;",
		".product-grid-picker-filters label": "flex: 0 1 20rem;",
		".product-visibility-row":            "grid-template-columns: minmax(8rem, 10rem) minmax(12rem, 24rem);",
	} {
		if !strings.Contains(cssRuleBody(t, css, sel), want) {
			t.Errorf("%s missing %q", sel, want)
		}
	}
	wide := cssRuleBody(t, css, `:is(.admin-form, .admin-form > fieldset, .admin-form-section, .admin-form-section > fieldset) > :is(fieldset, section, details, div:not(.admin-field), p, h3, h4, small, button, .admin-form-hint, .settings-scope-note, .admin-form-wide, label:has(textarea), label:has(input[type="checkbox"]), label:has(input[type="file"]))`)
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
