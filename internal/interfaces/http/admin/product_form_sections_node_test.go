package admin_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-2156: the product form in titled sections.
func TestProductFormSections_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for product form section tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "product_form_sections_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test product_form_sections_test.js: %v\n%s", err, out)
	}
}

// The page loads the module before admin.js; Save Product's fields go
// through it; the panels after the form come in the planned order, each a
// titled section.
func TestProductFormSections_ProductPage(t *testing.T) {
	index := readAdminDist(t, "index.html")
	modPos := strings.Index(index, `src="/admin/product_form_sections.js"`)
	if modPos < 0 || modPos > strings.Index(index, `src="/admin/admin.js"`) {
		t.Fatal("index.html must load product_form_sections.js before admin.js")
	}
	js := readAdminDist(t, "admin.js")
	start := strings.Index(js, "function renderProductSchemaFields(")
	if start < 0 {
		t.Fatal("admin.js must define renderProductSchemaFields")
	}
	fn := js[start : start+strings.Index(js[start:], "\n    function ")]
	for _, want := range []string{
		"sectionsAPI.formHTML(fields, render, parts)",
		"groupsAPI.fieldsHTML(attrFields, render)",
		"price: productTaxClassFieldHTML(product) + '<p class=\"settings-scope-note\">' + priceNote + '</p>'",
		"shipping: productWeightSectionHTML(product)",
		"media: renderProductMediaField(product) + renderProductGalleryField(product)",
		"return renderAll(fields) + parts.price + parts.shipping + parts.media;",
		"var priceNote = isEdit ?\n            \"Prices are set on each variant, under Variants.\" :\n            \"Prices are set on each variant: save the product, then add its variants.\";",
	} {
		if !strings.Contains(fn, want) {
			t.Errorf("renderProductSchemaFields missing %q", want)
		}
	}
	form := strings.Index(js, `'<form id="product-form" class="admin-form"></form>' +`)
	if form < 0 {
		t.Fatal("product form skeleton not found")
	}
	last := form
	for _, panel := range []string{
		`'<section id="variant-panel" class="admin-section" style="display:none;">' +`,
		`'<section id="product-category-panel" class="admin-section" style="display:none;">' +`,
		`'<div id="product-type-sections-host"></div>' +`,
		`'<section id="product-extensions-panel" class="admin-section" style="display:none;">' +`,
		`'<section id="product-reviews-panel" class="admin-section" style="display:none;">' +`,
	} {
		pos := strings.Index(js[form:], panel)
		if pos < 0 {
			t.Fatalf("product page missing %s", panel)
		}
		if form+pos < last {
			t.Errorf("product page panels out of order at %s", panel)
		}
		last = form + pos
	}
	for _, want := range []string{
		`section.className = "admin-section";`,
		`class="admin-section" style="display:none;">' +` + "\n" + `                "<h3>" + esc(s.title || id) + "</h3>"`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("admin.js missing %q", want)
		}
	}
	if n := strings.Count(js, `host.className = "admin-section";`); n != 3 {
		t.Errorf("relations, documents and voucher hosts must be sections: %d", n)
	}
	page := js[strings.Index(js, "function renderProductForm("):]
	page = page[:strings.Index(page, "\n    function ")]
	if strings.Contains(page, "margin-top:2rem;") {
		t.Error("product page sections space themselves with .admin-section, not inline margins")
	}
}

func TestProductFormSections_CSS(t *testing.T) {
	css := readAdminDist(t, "admin.css")
	for sel, wants := range map[string][]string{
		":is(.admin-section, .admin-form-section)": {"border-top: 1px solid var(--border);", "padding-top: var(--space-5);"},
		".admin-section": {"margin-top: var(--space-6);"},
		".admin-form > .admin-form-section:first-child":                {"border-top: 0;", "padding-top: 0;"},
		".admin-content :is(.admin-section, .admin-form-section) > h3": {"--pico-font-size: 1.125rem;"},
		":is(.admin-section, .admin-form-section) h4":                  {"--pico-font-size: var(--font-size-md);"},
		".admin-form-section > .product-media-field":                   {"margin: 0;"},
		".admin-form-section":                                          {"margin: var(--space-3) 0 0;"},
		".admin-form-section > h3":                                     {"margin: 0;"},
		".admin-section > h3":                                          {"margin: 0 0 var(--space-4);"},
	} {
		body := cssRuleBody(t, css, sel)
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("%s missing %q", sel, want)
			}
		}
	}
}
