package admin_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

func newAdminHandler(t *testing.T) *admin.AdminHandler {
	t.Helper()
	h, err := admin.NewAdminHandler()
	if err != nil {
		t.Fatalf("NewAdminHandler: %v", err)
	}
	return h
}

func TestAdminHandler_IndexHTML(t *testing.T) {
	h := newAdminHandler(t)

	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	ct := rec.Header().Get("Content-Type")
	if !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("expected text/html, got %s", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "admin-layout") {
		t.Fatalf("expected admin-layout in body")
	}
	if !strings.Contains(body, `id="admin-toasts"`) || !strings.Contains(body, `id="admin-confirm"`) || !strings.Contains(body, `aria-live="polite"`) {
		t.Fatal("index.html must host the toast region and the confirm dialog")
	}
	if !strings.Contains(body, "admin-context-store") || !strings.Contains(body, "admin-context-language") || !strings.Contains(body, "admin-context-currency") {
		t.Fatalf("expected context switcher controls in index html")
	}
	if !strings.Contains(body, `id="admin-nav-toggle"`) || !strings.Contains(body, `id="admin-sidebar"`) || !strings.Contains(body, "/admin/icons.svg#shopping-bag") {
		t.Fatalf("expected nav toggle, sidebar id, and a nav icon")
	}
	if !strings.Contains(body, "Sales") || !strings.Contains(body, "Catalog") {
		t.Fatalf("expected grouped domain navigation labels in index html")
	}
	if !strings.Contains(body, "/admin/store") || !strings.Contains(body, "/admin/integrations") {
		t.Fatalf("expected store management and integrations links in index html")
	}
	if !strings.Contains(body, "/admin/catalog/prices") || !strings.Contains(body, "Bulk Prices") {
		t.Fatalf("expected bulk prices nav link in index html")
	}
	if !strings.Contains(body, "/admin/catalog/reviews") || !strings.Contains(body, "Reviews") {
		t.Fatalf("expected reviews nav link in index html")
	}
	if !strings.Contains(body, "/admin/marketing/abandoned-cart") || !strings.Contains(body, "Abandoned Cart") {
		t.Fatalf("expected abandoned cart nav link in index html")
	}
	if !strings.Contains(body, "/admin/content/email-templates") || !strings.Contains(body, "Email Templates") {
		t.Fatalf("expected email templates nav link in index html")
	}
	if strings.Contains(body, "cdn.jsdelivr") {
		t.Fatalf("expected no jsDelivr reference in index html")
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.Contains(line, "<link") && strings.Contains(line, "https:") {
			t.Fatalf("expected no remote stylesheet, got %s", strings.TrimSpace(line))
		}
	}
	if !strings.Contains(body, "/admin/vendor/pico.min.css") {
		t.Fatalf("expected vendored Pico stylesheet in index html")
	}
	if !strings.Contains(body, "/admin/icons.svg#layout-dashboard") {
		t.Fatalf("expected icon sprite smoke usage in index html")
	}
	statusPos := strings.Index(body, `src="/admin/admin_status.js"`)
	feedbackPos := strings.Index(body, `src="/admin/admin_feedback.js"`)
	adminPos := strings.Index(body, `src="/admin/admin.js"`)
	listPos := strings.Index(body, `src="/admin/assignment_admin_ui.js"`)
	if statusPos < 0 || adminPos < 0 || listPos < 0 || statusPos > listPos || statusPos > adminPos {
		t.Fatal("index.html must load admin_status.js before the list UI scripts and admin.js")
	}
	if feedbackPos < 0 || feedbackPos > adminPos {
		t.Fatal("index.html must load admin_feedback.js before admin.js")
	}
	if moneyPos := strings.Index(body, `src="/admin/admin_money.js"`); moneyPos < 0 || moneyPos > adminPos {
		t.Fatal("index.html must load admin_money.js before admin.js (PR-2204)")
	}
}

func TestAdminHandler_VendoredAssets(t *testing.T) {
	h := newAdminHandler(t)

	cssReq := httptest.NewRequest(http.MethodGet, "/admin/vendor/pico.min.css", nil)
	cssRec := httptest.NewRecorder()
	h.ServeHTTP(cssRec, cssReq)
	if cssRec.Code != http.StatusOK {
		t.Fatalf("pico css: expected 200, got %d", cssRec.Code)
	}
	if !strings.Contains(cssRec.Header().Get("Content-Type"), "css") {
		t.Fatalf("pico css: expected css content-type, got %s", cssRec.Header().Get("Content-Type"))
	}
	picoBody := cssRec.Body.String()
	if strings.Contains(picoBody, "<!DOCTYPE html") || !strings.Contains(picoBody, "--pico-primary") {
		t.Fatalf("pico css: expected the stylesheet, not the SPA fallback")
	}

	iconReq := httptest.NewRequest(http.MethodGet, "/admin/icons.svg", nil)
	iconRec := httptest.NewRecorder()
	h.ServeHTTP(iconRec, iconReq)
	if iconRec.Code != http.StatusOK {
		t.Fatalf("icons: expected 200, got %d", iconRec.Code)
	}
	if !strings.Contains(iconRec.Header().Get("Content-Type"), "svg") {
		t.Fatalf("icons: expected svg content-type, got %s", iconRec.Header().Get("Content-Type"))
	}
	sprite := iconRec.Body.String()
	if !strings.Contains(sprite, `id="layout-dashboard"`) {
		t.Fatalf("icons: expected layout-dashboard symbol")
	}
	indexReq := httptest.NewRequest(http.MethodGet, "/admin", nil)
	indexRec := httptest.NewRecorder()
	h.ServeHTTP(indexRec, indexReq)
	iconRefs := regexp.MustCompile(`/admin/icons\.svg#([A-Za-z0-9-]+)`).FindAllStringSubmatch(indexRec.Body.String(), -1)
	if len(iconRefs) == 0 {
		t.Fatal("expected icon sprite references in index html")
	}
	for _, ref := range iconRefs {
		if !strings.Contains(sprite, `id="`+ref[1]+`"`) {
			t.Fatalf("index references icons.svg#%s with no symbol", ref[1])
		}
	}

	jsReq := httptest.NewRequest(http.MethodGet, "/admin/admin.js", nil)
	jsRec := httptest.NewRecorder()
	h.ServeHTTP(jsRec, jsReq)
	jsBody := jsRec.Body.String()
	for _, needle := range []string{
		"function bindNavDrawer",
		"function setNavOpen",
		"function setDrawerBlocked",
		"function drawerFocusable",
		"closeAndReturn",
		`setAttribute("aria-expanded"`,
		`setAttribute("inert"`,
		"content.style.overflow",
		"--admin-header-offset",
		"function statusBadge",
		"function statusTone",
		"function emptyStateCell",
	} {
		if !strings.Contains(jsBody, needle) {
			t.Fatalf("admin.js missing drawer behavior %q", needle)
		}
	}

	for _, path := range []string{"/admin/vendor/LICENSE.txt", "/admin/icons-LICENSE.txt"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", path, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "<!DOCTYPE html") {
			t.Fatalf("%s: license fell through to the SPA", path)
		}
	}

	missing := httptest.NewRequest(http.MethodGet, "/admin/vendor/missing.css", nil)
	missingRec := httptest.NewRecorder()
	h.ServeHTTP(missingRec, missing)
	if missingRec.Code != http.StatusOK || !strings.Contains(missingRec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("missing vendor file: expected SPA html fallback, got %d %s", missingRec.Code, missingRec.Header().Get("Content-Type"))
	}
}

func TestAdminHandler_StaticCSS(t *testing.T) {
	h := newAdminHandler(t)

	req := httptest.NewRequest(http.MethodGet, "/admin/admin.css", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	ct := rec.Header().Get("Content-Type")
	if !strings.Contains(ct, "css") {
		t.Fatalf("expected css content-type, got %s", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "admin-sidebar") {
		t.Fatalf("expected admin-sidebar in CSS")
	}
	for _, needle := range []string{".admin-table {", ".admin-toolbar {", ".admin-pagination {", ".empty-state {", ".badge-warning {", ".badge-success {", ".badge-danger {"} {
		if !strings.Contains(body, needle) {
			t.Fatalf("admin.css missing list style %q", needle)
		}
	}
	for _, needle := range []string{
		".admin-form-actions,",
		".admin-form-actions button,",
		".admin-button-danger:focus-visible",
		`#product-form > label:has([name="description"])`,
		"#product-form > .product-media-field",
		"#product-form label:has(:required)::before",
		"#tax-rates-save",
		"--pico-form-element-selected-background-color:",
		"--pico-contrast-hover-background: var(--surface-wash)",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("admin.css missing form style %q", needle)
		}
	}
	if strings.Contains(body, ".admin-content button,") {
		t.Fatal("button width must stay on .admin-form-actions, not every content button")
	}
	if strings.Contains(body, ".admin-content form :disabled") || strings.Contains(body, ".admin-content form label:has(:required)") {
		t.Fatal("disabled dimming and required asterisks must stay on the forms this PR lays out")
	}
	for _, needle := range []string{".stat-card-primary p", ".admin-section-title", ".admin-alert-danger", ".admin-toast", "dialog.admin-confirm > article", "dialog.admin-confirm::backdrop", ".admin-skeleton span"} {
		if !strings.Contains(body, needle) {
			t.Fatalf("admin.css missing dashboard style %q", needle)
		}
	}
	if !strings.Contains(body, "admin-context-switcher") {
		t.Fatalf("expected context switcher styles in CSS")
	}
	if !strings.Contains(body, "settings-scope-badge") || !strings.Contains(body, "settings-scope-banner") {
		t.Fatalf("expected settings scope affordance styles in CSS")
	}
	if !strings.Contains(body, "admin-tree-list") || !strings.Contains(body, "product-category-picker") {
		t.Fatalf("expected category tree picker styles in CSS")
	}
	if !strings.Contains(body, `max-width: 640px`) || !strings.Contains(body, `[data-nav="open"]`) || !strings.Contains(body, "--accent-soft") || !strings.Contains(body, "order: 1") || !strings.Contains(body, "order: 2") {
		t.Fatalf("expected the mobile drawer, two-row header, and active nav token")
	}
	if !strings.Contains(body, "nav-group") {
		t.Fatalf("expected grouped nav styles in CSS")
	}
	if !strings.Contains(body, "--surface:") || !strings.Contains(body, "--pico-primary-background: var(--accent)") {
		t.Fatalf("expected admin tokens mapped onto Pico variables")
	}
	if !strings.Contains(body, "--shadow-popover:") || !strings.Contains(body, "--danger-soft: #f2e2e2") || !strings.Contains(body, "--overlay:") || !strings.Contains(body, "--surface-wash: #ededee") {
		t.Fatalf("expected recorded shadow, soft, and overlay tokens")
	}
	root := body[:strings.Index(body, `:root:not([data-theme="dark"])`)]
	if !strings.Contains(root, "--admin-sidebar-width:") || !strings.Contains(root, "--admin-header-height:") {
		t.Fatalf("expected shell geometry on plain :root, before the light-only selector")
	}
}

func TestAdminDashboard_Feedback(t *testing.T) {
	js, err := os.ReadFile("dist/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	body := string(js)
	for _, needle := range []string{
		"stat-card-primary",
		"stat-card-attention",
		"adminSkeletonRows",
		"showAdminToast",
		"function confirmAdmin",
		"adminAlertHTML",
		"ShopandaAdminFeedback.confirmAdmin",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("admin.js missing %q", needle)
		}
	}
	if strings.Contains(body, "window.confirm") || strings.Contains(body, "stat-card-secondary") || strings.Contains(body, "dialog.open") {
		t.Fatal("admin.js must use the feedback dialog, not window.confirm or a forced dialog close")
	}
	if !strings.Contains(body, `if (choice !== "confirm" && choice !== "cancel")`) {
		t.Fatal("downloadable replace must ignore an empty confirm choice")
	}
	feedback, err := os.ReadFile("dist/admin_feedback.js")
	if err != nil {
		t.Fatal(err)
	}
	feedbackJS := string(feedback)
	if !strings.Contains(feedbackJS, "browserWindow.confirm") || !strings.Contains(feedbackJS, "dialog.returnValue = \"\"") || strings.Contains(feedbackJS, "dialog.open") {
		t.Fatal("admin_feedback.js must reset returnValue, fall back through window.confirm, and not force-close an open dialog")
	}
}

func TestAdminA11y_Scheme(t *testing.T) {
	h := newAdminHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body := rec.Body.String()
	for _, needle := range []string{
		`class="admin-skip" href="#admin-content"`,
		`id="admin-theme-toggle"`,
		`id="admin-theme-value"`,
		`Color scheme`,
		`aria-label="Admin"`,
		`id="admin-content" class="admin-content" tabindex="-1"`,
		`aria-labelledby="admin-confirm-message"`,
		`name="theme-color"`,
		`localStorage.getItem("shopanda-admin-theme")`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("index.html missing %q", needle)
		}
	}
	if strings.Contains(body, `id="admin-theme-toggle" aria-pressed`) || strings.Contains(body, `aria-label="Switch to`) {
		t.Fatal("scheme control must not mix an action name with aria-pressed")
	}
	if !strings.Contains(body, `id="admin-theme-value">System<`) {
		t.Fatal("scheme label must start as System, not a false Light")
	}
	bootPos := strings.Index(body, `window.ShopandaAdminThemeBoot`)
	picoPos := strings.Index(body, `/admin/vendor/pico.min.css`)
	togglePos := strings.Index(body, `id="admin-theme-toggle"`)
	themePos := strings.Index(body, `src="/admin/admin_theme.js"`)
	if bootPos < 0 || picoPos < 0 || bootPos > picoPos {
		t.Fatal("inline scheme boot must run before stylesheets")
	}
	headerEnd := strings.Index(body, "</header>")
	bodyPos := strings.Index(body, `class="admin-body"`)
	if strings.Count(body, "window.ShopandaAdminThemeBoot =") != 1 {
		t.Fatal("ShopandaAdminThemeBoot must be assigned once in index.html")
	}
	if togglePos < 0 || headerEnd < togglePos || themePos < headerEnd || bodyPos < themePos {
		t.Fatal("admin_theme.js must run just after the header, before the sidebar and main")
	}
	themeReq := httptest.NewRequest(http.MethodGet, "/admin/admin_theme.js", nil)
	themeRec := httptest.NewRecorder()
	h.ServeHTTP(themeRec, themeReq)
	if themeRec.Code != http.StatusOK {
		t.Fatalf("admin_theme.js: expected 200, got %d", themeRec.Code)
	}
	themeBody := themeRec.Body.String()
	if strings.Contains(themeBody, "<!DOCTYPE html") || !strings.Contains(themeBody, "ShopandaAdminTheme") || !strings.Contains(themeBody, "bootAdminTheme") || !strings.Contains(themeBody, "activateSkipLink") || !strings.Contains(themeBody, "bindAdminSkipLink()") || !strings.Contains(themeBody, "ShopandaAdminThemeBoot(stored, !!systemDark)") {
		t.Fatal("admin_theme.js was not served, or it does not call ShopandaAdminThemeBoot")
	}
	css, err := os.ReadFile("dist/admin.css")
	if err != nil {
		t.Fatal(err)
	}
	sheet := string(css)
	for _, needle := range []string{
		`:root[data-theme="dark"]`,
		"--surface: #101418",
		"--link: #7eb6d6",
		"--focus-ring: #7eb6d6",
		"color-scheme: dark",
		".admin-skip:focus",
		".admin-content a:focus-visible",
		".admin-nav-scrim:focus-visible",
		".admin-theme-toggle {\n    position: relative;",
		"rgb(92, 111, 130)",
		"overscroll-behavior: contain",
	} {
		if !strings.Contains(sheet, needle) {
			t.Fatalf("admin.css missing %q", needle)
		}
	}
	js, err := os.ReadFile("dist/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), "ShopandaAdminTheme.bindAdminThemeToggle") || !strings.Contains(string(js), "ShopandaAdminTheme.bindAdminSkipLink") {
		t.Fatal("admin.js must bind the scheme control and the skip link")
	}
}

func TestAdminForms_ActionBars(t *testing.T) {
	js, err := os.ReadFile("dist/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	body := string(js)
	for _, needle := range []string{
		`class="admin-form-actions"><button type="submit">' + (productID ? 'Save Product'`,
		`class="admin-form-actions"><button type="submit">Save Store</button>`,
		`class="admin-form-actions"><button type="submit">Save Store Information</button>`,
		`class="admin-button-danger">Cancel shipment`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("admin.js missing form action markup %q", needle)
		}
	}
	tax, err := os.ReadFile("dist/tax_rates_admin_ui.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tax), `class="admin-form-actions"><button type="submit">Save rate</button>`) {
		t.Fatal("tax rate save is not in .admin-form-actions")
	}
}

func TestAdminHandler_StaticJS(t *testing.T) {
	h := newAdminHandler(t)

	req := httptest.NewRequest(http.MethodGet, "/admin/admin.js", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	body := rec.Body.String()
	normalizedBody := strings.NewReplacer(`\"`, `"`, `\\'`, `'`).Replace(body)
	if !strings.Contains(body, "TOKEN_KEY") {
		t.Fatalf("expected TOKEN_KEY in JS")
	}
	if !strings.Contains(normalizedBody, "default credentials") {
		t.Fatalf("expected login credential guidance in JS")
	}
	// PR-2202: the unused display format setting is gone; prices follow the
	// store's language and country.
	if strings.Contains(normalizedBody, "currency.display_format") || !strings.Contains(normalizedBody, "formatted for the store language and country") {
		t.Fatalf("expected currency format hint without display_format in JS")
	}
	if strings.Contains(normalizedBody, "admin@example.com") {
		t.Fatalf("expected no hardcoded seeded admin email in JS")
	}
	if !strings.Contains(normalizedBody, `autocomplete="off"`) && !strings.Contains(normalizedBody, "autocomplete='off'") && !strings.Contains(normalizedBody, "autocomplete=off") {
		t.Fatalf("expected admin login form to disable autofill in JS")
	}
	if !strings.Contains(normalizedBody, "/admin/account") {
		t.Fatalf("expected admin account route in JS")
	}
	if !strings.Contains(normalizedBody, "/auth/me/profile") || !strings.Contains(normalizedBody, "/auth/me/password") {
		t.Fatalf("expected admin account API wiring in JS")
	}
	if !strings.Contains(normalizedBody, "This account has no admin permissions.") {
		t.Fatalf("expected admin role guard message in JS")
	}
	if !strings.Contains(normalizedBody, "Your account does not have products access.") {
		t.Fatalf("expected products permission error message in JS")
	}
	expectedProductAssignmentWiring := []string{
		"/admin/products/",
		"renderProductCategoryPickerTree",
		"renderProductCategoryPickerBody",
		"bindProductCategoryPickerActions",
		"filterCategoryTreeForSearch",
		"product-category-picker",
		"product-category-tree",
		"data-product-category-toggle",
		"countAssignedCategories",
		"Category removed from product.",
		"Filter categories",
		"categories') + ' assigned.",
		"categories.write",
		"data-product-category-mutation-busy",
		"aria-busy",
		"aria-live=\"polite\"",
		"role=\"status\"",
		"Saving category assignment...",
		"Category assigned.",
		"aria-label=\"Assign category",
		"clampPagedOffset",
		"<th scope=\"col\">SKU</th><th scope=\"col\">Name</th><th scope=\"col\">Weight</th><th scope=\"col\">' + priceHeader + '</th><th scope=\"col\">Action</th>",
		"<th scope=\"col\">ID</th><th scope=\"col\">Customer</th><th scope=\"col\">Total</th><th scope=\"col\">Status</th><th scope=\"col\">Payment</th><th scope=\"col\">Date</th><th scope=\"col\">Action</th>",
		"aria-label=\"Save variant",
	}
	for _, expected := range expectedProductAssignmentWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected product detail assignment wiring in JS normalizedBody to contain %q", expected)
		}
	}
	if !strings.Contains(normalizedBody, "renderCategoriesPage") || !strings.Contains(normalizedBody, "/admin/catalog/categories") || !strings.Contains(normalizedBody, "/admin/categories") {
		t.Fatalf("expected categories admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "renderCategoryForm") || !strings.Contains(normalizedBody, "/admin/categories/new") || !strings.Contains(normalizedBody, "Delete Category") || !strings.Contains(normalizedBody, "Move up") || !strings.Contains(normalizedBody, "Move down") || !strings.Contains(normalizedBody, "'category ' + categoryLabel") || !strings.Contains(normalizedBody, "aria-label=\"Delete category") {
		t.Fatalf("expected category CRUD routing in JS")
	}
	// PR-1977b: categories are dragged into a tree; Move in/out are the keyboard alternative.
	for _, expected := range []string{"bindCategoryTreeMoves", "saveCategoryTreeMove", "ShopandaTreeDrag.flattenTree", `data-tree-id="' + esc(String(node.id`} {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected category drag wiring %q in JS", expected)
		}
	}
	if !strings.Contains(normalizedBody, "renderProductsGrid") || !strings.Contains(normalizedBody, "renderVariants") || !strings.Contains(normalizedBody, "renderOrdersGrid") {
		t.Fatalf("expected product, variant, and orders admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "/admin/categories/") || !strings.Contains(normalizedBody, "/admin/products?offset=") || !strings.Contains(normalizedBody, "Assign Product") || !strings.Contains(normalizedBody, "Product removed from category.") || !strings.Contains(normalizedBody, "Previous Product Page") || !strings.Contains(normalizedBody, "Next Product Page") || !strings.Contains(normalizedBody, "Previous Assigned Page") || !strings.Contains(normalizedBody, "Next Assigned Page") || !strings.Contains(normalizedBody, "Assigned products page") || !strings.Contains(normalizedBody, "loadAllAssignedProducts") || !strings.Contains(normalizedBody, "Filter products") {
		t.Fatalf("expected category product assignment wiring in JS")
	}
	if !strings.Contains(normalizedBody, "Your account does not have categories access.") || !strings.Contains(normalizedBody, "Failed to load categories.") || !strings.Contains(normalizedBody, "Failed to load category form.") || !strings.Contains(normalizedBody, "Category meta must be a JSON object.") || !strings.Contains(normalizedBody, "Category order saved.") || !strings.Contains(normalizedBody, "Failed to save category order.") || !strings.Contains(normalizedBody, "Failed to load assigned products.") || !strings.Contains(normalizedBody, "Failed to assign product.") || !strings.Contains(normalizedBody, "Failed to remove product.") || !strings.Contains(normalizedBody, "Your account does not have products access, so product assignment is unavailable.") || !strings.Contains(normalizedBody, "Failed to load assigned categories.") || !strings.Contains(normalizedBody, "Failed to assign category.") || !strings.Contains(normalizedBody, "Failed to remove category.") || !strings.Contains(normalizedBody, "Your account does not have categories access, so category assignment is unavailable.") {
		t.Fatalf("expected categories admin messages in JS")
	}
	if !strings.Contains(normalizedBody, "Your account does not have customer access.") {
		t.Fatalf("expected customer permission error message in JS")
	}
	if !strings.Contains(normalizedBody, "renderPagesGrid") || !strings.Contains(normalizedBody, "/admin/pages?offset=0&limit=50") {
		t.Fatalf("expected pages admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "renderNavigationGrid") || !strings.Contains(normalizedBody, "/admin/menus") {
		t.Fatalf("expected navigation admin surface wiring in JS")
	}
	expectedNavigationCrudWiring := []string{
		"renderNavigationEdit",
		"/admin/content/navigation/",
		"menu-items-editor",
		// PR-1961 replaced the single "Add item" button with source lists.
		"menu-source-add",
		"add-custom-link",
		"menu-item-remove-btn",
		// PR-1977: drag tree, keyboard moves, and the category tree checkbox.
		"bindMenuItemMoves",
		"window.ShopandaTreeDrag",
		"data-tree-handle",
		`name="show_category_tree"`,
		"Show category tree",
		"Failed to load menus.",
		"Failed to load menu form.",
		"Menu not found.",
		"Menu saved.",
	}
	for _, expected := range expectedNavigationCrudWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected navigation CRUD wiring %q in JS", expected)
		}
	}
	if !strings.Contains(normalizedBody, "renderBlocksGrid") || !strings.Contains(normalizedBody, "/admin/content-blocks?offset=0&limit=50") {
		t.Fatalf("expected content blocks admin surface wiring in JS")
	}
	expectedContentBlockCrudWiring := []string{
		"renderBlockForm",
		"renderBlockCreate",
		"renderBlockEdit",
		"renderBlockConfigFields",
		"readBlockConfigFromForm",
		"/admin/content/blocks/new",
		"new-block-btn",
		"delete-block-btn",
		`value="hero">Hero</option>`,
		`value="rich_text">Rich text</option>`,
		`value="product_carousel">Product carousel</option>`,
		`name="headline"`,
		`name="body"`,
		`name="carousel_title"`,
		`name="product_ids"`,
		"Failed to load content blocks.",
		"Failed to load block form.",
		"Content block not found.",
		"Failed to delete block.",
		"Your account does not have content blocks access.",
		"Block saved.",
	}
	for _, expected := range expectedContentBlockCrudWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected content blocks CRUD wiring %q in JS", expected)
		}
	}
	expectedBlockPlacementWiring := []string{
		"renderHomeBlockPlacements",
		"mountBlockPlacementsPanel",
		"contentBlockTargetPath",
		"/admin/content/home-blocks",
		"home-block-placements-btn",
		"page-block-placements",
		"/admin/content-block-targets/",
		"block_ids",
		"block-placement-move-up",
		"block-placement-move-down",
		"block-placement-remove",
		"Failed to load block placements.",
		"Failed to save block placements.",
		"Block placements saved.",
	}
	for _, expected := range expectedBlockPlacementWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected block placement wiring %q in JS", expected)
		}
	}
	if !strings.Contains(normalizedBody, "renderCouponsGrid") || !strings.Contains(normalizedBody, "/admin/coupons?offset=0&limit=50") {
		t.Fatalf("expected coupons admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "renderPromotionsGrid") || !strings.Contains(normalizedBody, "/admin/promotions?offset=0&limit=50") {
		t.Fatalf("expected promotions admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "renderAttributesGrid") || !strings.Contains(normalizedBody, "/admin/attributes") {
		t.Fatalf("expected attributes admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "Your account does not have categories access.") || !strings.Contains(normalizedBody, "Failed to load attributes.") {
		t.Fatalf("expected attributes admin error messages in JS")
	}
	expectedAttributeCrudWiring := []string{
		"renderAttributeForm",
		"renderAttributeCreate",
		"renderAttributeEdit",
		"/admin/catalog/attributes/new",
		"new-attribute-btn",
		"delete-attribute-btn",
		"Failed to delete attribute.",
		"use_in_advanced_search",
		"use_in_layered_nav",
		"use_in_promo_rules",
		"Use in advanced search",
		"Attribute not found.",
		"renderAttributeGroupForm",
		"/admin/catalog/attribute-groups/new",
		"delete-attribute-group-btn",
	}
	for _, expected := range expectedAttributeCrudWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected attributes CRUD wiring %q in JS", expected)
		}
	}
	if !strings.Contains(normalizedBody, "renderInventoryGrid") || !strings.Contains(normalizedBody, "/admin/inventory?offset=0&limit=50") {
		t.Fatalf("expected inventory admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "Failed to load inventory.") || !strings.Contains(normalizedBody, "inventory-save-btn") {
		t.Fatalf("expected inventory admin error/adjust wiring in JS")
	}
	if !strings.Contains(normalizedBody, "Failed to load promotions.") {
		t.Fatalf("expected promotions admin error messages in JS")
	}
	expectedPromotionCrudWiring := []string{
		"renderPromotionForm",
		"renderPromotionCreate",
		"renderPromotionEdit",
		"/admin/marketing/promotions/new",
		"new-promotion-btn",
		"delete-promotion-btn",
		"Failed to delete promotion.",
		"Promotion not found.",
	}
	for _, expected := range expectedPromotionCrudWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected promotions CRUD wiring %q in JS", expected)
		}
	}
	expectedPromotionHelperWiring := []string{
		"formatPromotionDiscountSummary",
		"detectPromotionTemplate",
		"renderPromotionTierRows",
		"setupPromotionFormInteractions",
		"buildPromotionGuidedPayload",
		"parsePromotionAdvancedPayload",
		"promotion_template",
		"promotion-tiers-editor",
		"promotion-add-tier",
		"promotion-advanced-panel",
		"conditions_json",
		"actions_json",
		"rules_mode",
		"Tiered up to",
		"buy X get Y",
		"Advanced JSON",
		"Sync from guided fields",
	}
	for _, expected := range expectedPromotionHelperWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected promotion helper wiring %q in JS", expected)
		}
	}
	if !strings.Contains(normalizedBody, "<select name=\"promotion_id\" required>") {
		t.Fatalf("expected coupon promotion select in JS")
	}
	if !strings.Contains(normalizedBody, "Your account does not have products access.") || !strings.Contains(normalizedBody, "Failed to load coupons.") {
		t.Fatalf("expected coupons admin error messages in JS")
	}
	expectedCouponCrudWiring := []string{
		"renderCouponForm",
		"renderCouponCreate",
		"renderCouponEdit",
		"/admin/marketing/coupons/new",
		"new-coupon-btn",
		"delete-coupon-btn",
		"Failed to delete coupon.",
		"Coupon not found.",
	}
	for _, expected := range expectedCouponCrudWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected coupons CRUD wiring %q in JS", expected)
		}
	}
	if !strings.Contains(normalizedBody, "Your account does not have pages access.") || !strings.Contains(normalizedBody, "Failed to load pages.") {
		t.Fatalf("expected pages admin error messages in JS")
	}
	expectedPageCrudWiring := []string{
		"renderPageForm",
		"renderPageCreate",
		"renderPageEdit",
		"/admin/content/pages/new",
		"new-page-btn",
		"delete-page-btn",
		"Failed to delete page.",
		"Page not found.",
	}
	for _, expected := range expectedPageCrudWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected pages CRUD wiring %q in JS", expected)
		}
	}
	if !strings.Contains(normalizedBody, "renderStoresGrid") || !strings.Contains(normalizedBody, "/admin/stores") {
		t.Fatalf("expected stores admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "Your account does not have stores access.") || !strings.Contains(normalizedBody, "Failed to load stores.") {
		t.Fatalf("expected stores admin error messages in JS")
	}
	if !strings.Contains(normalizedBody, "renderStoreDomainsPage") || !strings.Contains(normalizedBody, "/admin/store/domains") {
		t.Fatalf("expected store domains admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "Your account does not have stores access.") || !strings.Contains(normalizedBody, "Failed to load store domains.") {
		t.Fatalf("expected store domains admin error messages in JS")
	}
	if !strings.Contains(normalizedBody, "renderStoreLanguagesPage") || !strings.Contains(normalizedBody, "/admin/store/languages") {
		t.Fatalf("expected store languages admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "Your account does not have stores access.") || !strings.Contains(normalizedBody, "Failed to load store languages.") {
		t.Fatalf("expected store languages admin error messages in JS")
	}
	if !strings.Contains(normalizedBody, "renderStoreCurrenciesPage") || !strings.Contains(normalizedBody, "/admin/store/currencies") {
		t.Fatalf("expected store currencies admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "Your account does not have stores access.") || !strings.Contains(normalizedBody, "Failed to load store currencies.") {
		t.Fatalf("expected store currencies admin error messages in JS")
	}
	if !strings.Contains(normalizedBody, "renderUsersRolesPage") || !strings.Contains(normalizedBody, "usersRolesUI.loadAll(api)") {
		t.Fatalf("expected users and roles admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "renderAuditLogPage") || !strings.Contains(normalizedBody, "/admin/audit?offset=0&limit=50") {
		t.Fatalf("expected audit log admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "Failed to load audit log.") {
		t.Fatalf("expected audit log admin messages in JS")
	}
	if !strings.Contains(normalizedBody, "Role capabilities reflect the current core RBAC model.") || !strings.Contains(normalizedBody, "Failed to load users and roles.") {
		t.Fatalf("expected users and roles admin messages in JS")
	}
	if !strings.Contains(normalizedBody, "renderIntegrationsPage") || !strings.Contains(normalizedBody, "/admin/config?group=email") || !strings.Contains(normalizedBody, "/admin/config?group=media") || !strings.Contains(normalizedBody, "/admin/config?group=plugins") {
		t.Fatalf("expected integrations admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "/admin/webhooks") || !strings.Contains(normalizedBody, "Outbound Webhooks") {
		t.Fatalf("expected outbound webhooks admin surface wiring in JS")
	}
	expectedWebhookCrudWiring := []string{
		"renderWebhooksGrid",
		"renderWebhookForm",
		"renderWebhookCreate",
		"renderWebhookEdit",
		"/admin/integrations/webhooks",
		"/admin/integrations/webhooks/new",
		"/admin/webhooks/events",
		"new-webhook-btn",
		"delete-webhook-btn",
		"webhook_event",
		"rotate_secret",
		"renderWebhookSecretNotice",
		"Signing secret (copy now — shown once)",
		"Manage webhooks",
		"Failed to load webhooks.",
		"Failed to load webhook form.",
		"Failed to load webhook events.",
		"Webhook endpoint not found.",
		"Failed to delete webhook.",
		"Webhook saved.",
	}
	for _, expected := range expectedWebhookCrudWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected webhook CRUD wiring %q in JS", expected)
		}
	}
	if !strings.Contains(normalizedBody, "Plugin Settings") || !strings.Contains(normalizedBody, "integrations-plugin-form") || !strings.Contains(normalizedBody, "Failed to load integrations.") {
		t.Fatalf("expected integrations admin messages in JS")
	}
	expectedIdempotencyWiring := []string{
		"renderIntegrationIdempotencyGrid",
		"renderIntegrationIdempotencyDetail",
		"/admin/integrations/idempotency",
		"Inbound Idempotency",
		"View idempotency records",
		"Failed to load idempotency records.",
		"Failed to load idempotency record.",
		"Preview replay response",
		"idempotency-replay-btn",
	}
	for _, expected := range expectedIdempotencyWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected idempotency admin wiring %q in JS", expected)
		}
	}
	if !strings.Contains(normalizedBody, "renderLocalizationSettingsPage") || !strings.Contains(normalizedBody, "/admin/config?group=currency") {
		t.Fatalf("expected localization admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "Your account does not have settings access.") || !strings.Contains(normalizedBody, "Failed to load localization settings.") {
		t.Fatalf("expected localization admin error messages in JS")
	}
	if !strings.Contains(normalizedBody, "renderCustomerDetail") || !strings.Contains(normalizedBody, "/admin/customers/") {
		t.Fatalf("expected customer detail route wiring in JS")
	}
	expectedStoreCreditWiring := []string{
		"mountCustomerStoreCreditPanel",
		"customer-store-credit",
		"customer-store-credit-issue-form",
		"/store-credit/issue",
		"/store-credit?offset=0&limit=20",
		"Issue credit",
		"Store credit issued.",
		"Failed to load store credit.",
		"Failed to issue store credit.",
		"Your account does not have customer access.",
		"Your account does not have permission to issue store credit.",
		"Recent ledger",
	}
	for _, expected := range expectedStoreCreditWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected store credit wiring %q in JS", expected)
		}
	}
	expectedCustomerGroupsWiring := []string{
		"renderCustomerGroupsGrid",
		"renderCustomerGroupForm",
		"mountCustomerGroupMembersPanel",
		"mountCustomerGroupPanel",
		"refreshCustomerGroupsNavVisibility",
		"probeCustomerGroupsApi",
		"/admin/customer-groups",
		"/admin/customers/groups/new",
		"customer-group-assign-form",
		"Customer group saved.",
		"Customer assigned to group.",
		"Failed to load customer groups.",
		"Failed to load customer group form.",
		"Your account does not have B2B groups access.",
		"Your account does not have permission to manage customer groups.",
		"plugins.b2b",
		"plugins/b2b/README.md#group-prices",
	}
	for _, expected := range expectedCustomerGroupsWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected customer groups wiring %q in JS", expected)
		}
	}
	expectedOrderInvoicesWiring := []string{
		"mountOrderInvoicesPanel",
		"order-invoices-panel",
		"order-invoice-download-btn",
		"downloadInvoicePdf",
		"/admin/orders/",
		"/invoices/",
		"/pdf",
		"No invoice has been issued for this order yet.",
		"Failed to load invoices.",
		"Failed to download invoice PDF.",
		"Your account does not have invoice access.",
		"Download PDF",
	}
	for _, expected := range expectedOrderInvoicesWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected order invoices wiring %q in JS", expected)
		}
	}
	expectedVouchersWiring := []string{
		"mountOrderVouchersPanel",
		"order-vouchers-panel",
		"downloadVoucherPdf",
		"refreshVouchersNavVisibility",
		"vouchers.read",
		"vouchers.write",
		"/admin/vouchers/",
		"/vouchers/pdf",
		"/vouchers/reissue",
		"/vouchers/resend-email",
		"Failed to download voucher PDF.",
		"Your account does not have voucher access.",
		"buildHeaders",
		"note == null",
	}
	for _, expected := range expectedVouchersWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected vouchers wiring %q in JS", expected)
		}
	}
	expectedOrderRefundWiring := []string{
		"mountOrderRefundPanel",
		"order-refund-panel",
		"order-refund-btn",
		"findPaymentForOrder",
		"probeRefundRoute",
		"evaluateOrderRefundEligibility",
		"userHasPermission",
		"/admin/orders/",
		"/refund",
		"Issue full refund",
		"Refund issued successfully.",
		"Refund failed.",
		"Only full refunds are supported",
		"Online refunds are only supported for Stripe payments",
		"Your account does not have permission to issue refunds.",
		"Refund API is not available",
	}
	for _, expected := range expectedOrderRefundWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected order refund wiring %q in JS", expected)
		}
	}
	expectedBulkPricesWiring := []string{
		"renderBulkPricesGrid",
		"/admin/catalog/prices",
		"bulk-price-grid",
		"bulk-price-save-btn",
		"bulk-price-scope",
		"renderBulkPriceScopeBadge",
		"applyBulkPriceRowData",
		"loadBulkPriceForRow",
		"Store override",
		"Global fallback",
		"Select a currency context in the header switcher to view and edit prices.",
		"Your account does not have products access.",
		"Failed to load bulk prices.",
		"Save price failed",
	}
	for _, expected := range expectedBulkPricesWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected bulk prices wiring %q in JS", expected)
		}
	}
	expectedReviewsWiring := []string{
		"renderReviewsGrid",
		"/admin/catalog/reviews",
		"setupProductReviewsPanel",
		"product-reviews-panel",
		"moderateReview",
		"review-approve-btn",
		"review-reject-btn",
		"renderReviewStatusBadge",
		"filterReviewsByProduct",
		"adminQueryParam",
		"/admin/reviews",
		`"/" + action`,
		"Visible on storefront",
		"Hidden from storefront",
		"Moderate product reviews",
		"Failed to load reviews.",
		"Failed to load product reviews.",
		"Review approved.",
		"Review rejected.",
		"products.read",
		"products.write",
	}
	for _, expected := range expectedReviewsWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected reviews wiring %q in JS", expected)
		}
	}
	expectedProductExtensionsWiring := []string{
		"setupProductExtensionsPanel",
		"product-extensions-panel",
		"product-extensions-form",
		"renderExtensionFieldWidget",
		"collectExtensionValues",
		"filterProductExtensionFields",
		"buildExtensionValueLookup",
		"/admin/extensions/fields",
		"/admin/products/",
		"/extensions",
		"target_type=product",
		"Save Extensions",
		"Extensions saved.",
		"Failed to load extension fields.",
		"Failed to load extension values.",
		"Failed to save extensions.",
		"extensions.read",
		"extensions.write",
		"Your account can view extensions but cannot save changes without extensions write access.",
	}
	for _, expected := range expectedProductExtensionsWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected product extensions wiring %q in JS", expected)
		}
	}
	expectedVariantExtensionsWiring := []string{
		"bindVariantExtensions",
		"loadVariantExtensionsForm",
		"variant-extensions-toggle-btn",
		"variant-extensions-form",
		"/admin/extensions/fields?target_type=variant",
		"/admin/extensions/values/variant/",
		"filterProductExtensionFields",
		`form.setAttribute("data-loaded", "loading")`,
		"Failed to load variant extension values.",
		"Failed to save variant extensions.",
		"Variant extensions saved.",
	}
	for _, expected := range expectedVariantExtensionsWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected variant extensions wiring %q in JS", expected)
		}
	}
	bindVariantExtensionsIdx := strings.Index(normalizedBody, "function bindVariantExtensions")
	if bindVariantExtensionsIdx < 0 {
		t.Fatal("expected bindVariantExtensions function in JS")
	}
	bindVariantExtensionsSnippet := normalizedBody[bindVariantExtensionsIdx:]
	if end := strings.Index(bindVariantExtensionsSnippet, "function loadVariantExtensionsForm"); end > 0 {
		bindVariantExtensionsSnippet = bindVariantExtensionsSnippet[:end]
	}
	for _, expected := range []string{
		`userHasPermission("extensions.read")`,
		`userHasPermission("extensions.write")`,
	} {
		if !strings.Contains(bindVariantExtensionsSnippet, expected) {
			t.Fatalf("expected bindVariantExtensions to check %s", expected)
		}
	}
	loadVariantsIdx := strings.Index(normalizedBody, "function loadVariants()")
	if loadVariantsIdx < 0 {
		t.Fatal("expected loadVariants function in JS")
	}
	loadVariantsSnippet := normalizedBody[loadVariantsIdx:]
	if end := strings.Index(loadVariantsSnippet, "var createForm = document.getElementById(\"variant-create-form\")"); end > 0 {
		loadVariantsSnippet = loadVariantsSnippet[:end]
	}
	for _, expected := range []string{
		"/admin/extensions/fields?target_type=variant",
		`userHasPermission("extensions.read")`,
		"filterProductExtensionFields",
	} {
		if !strings.Contains(loadVariantsSnippet, expected) {
			t.Fatalf("expected loadVariants variant extension contract %q in JS", expected)
		}
	}
	filterProductExtensionFieldsIdx := strings.Index(normalizedBody, "function filterProductExtensionFields")
	if filterProductExtensionFieldsIdx < 0 {
		t.Fatal("expected filterProductExtensionFields function in JS")
	}
	filterSnippet := normalizedBody[filterProductExtensionFieldsIdx:]
	if end := strings.Index(filterSnippet, "function buildExtensionValueLookup"); end > 0 {
		filterSnippet = filterSnippet[:end]
	}
	if !strings.Contains(filterSnippet, `"private"`) {
		t.Fatal("expected filterProductExtensionFields to exclude private fields")
	}
	if !strings.Contains(filterSnippet, "plugin_only_write") {
		t.Fatal("expected filterProductExtensionFields to exclude plugin-only fields")
	}
	expectedExtensionFieldDefinitionWiring := []string{
		"renderExtensionFieldsGrid",
		"renderExtensionFieldForm",
		"renderExtensionFieldCreate",
		"renderExtensionFieldEdit",
		"/admin/settings/extension-fields",
		"/admin/settings/extension-fields/new",
		"New Extension Field",
		"Failed to load extension fields.",
		"Failed to load extension field.",
		"delete-extension-field-btn",
		"extension-field-scope-filter",
		"include_private=true",
	}
	for _, expected := range expectedExtensionFieldDefinitionWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected extension field definition wiring %q in JS", expected)
		}
	}
	expectedAbandonedCartWiring := []string{
		"renderAbandonedCartSettingsPage",
		"renderAbandonedCartSettingsForm",
		"/admin/marketing/abandoned-cart",
		"/admin/config?group=marketing",
		"marketing.cart_recovery.enabled",
		"marketing.cart_recovery.delay_hours",
		"cart_recovery_enabled",
		"cart_recovery_delay_hours",
		"Send abandoned cart recovery emails",
		"Failed to load abandoned cart settings.",
		"Delay must be between 1 and 720 hours.",
		"cart_recovery",
	}
	for _, expected := range expectedAbandonedCartWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected abandoned cart wiring %q in JS", expected)
		}
	}
	expectedPaymentSettleWiring := []string{
		"/admin/payments?order_id=",
		"settle_by_hand",
		`send("mark-paid"`,
		`send("mark-failed"`,
		"order-settle-reference",
		"Mark payment paid",
		"Mark payment failed",
	}
	for _, expected := range expectedPaymentSettleWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected payment settle wiring %q in JS", expected)
		}
	}
	if strings.Contains(normalizedBody, `api("/admin/payments?offset=0&limit=200")`) {
		t.Fatalf("order page still scans the newest 200 payments for the order's payment")
	}
	expectedRegionalWiring := []string{
		"renderRegionalSettingsForm",
		"/admin/config?group=regional",
		"settings-regional-form",
		"locale.time_zone",
		"locale.weight_unit",
		"locale.first_day_of_week",
		"locale.format",
		"Dates and times are in the time zone of the cart’s store",
	}
	for _, expected := range expectedRegionalWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected regional settings wiring %q in JS", expected)
		}
	}
	if strings.Contains(normalizedBody, "marketing.promotions.time_zone") || strings.Contains(normalizedBody, "promotion-time-zone-form") {
		t.Fatalf("promotions page still edits the Phase 21 time zone key")
	}
	for _, expected := range []string{"promotionLocalTime", "_local", "Start and end are in the shop time zone"} {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected promotion local time wiring %q in JS", expected)
		}
	}
	if strings.Contains(normalizedBody, ":00Z") {
		t.Fatalf("promotion form still sends start/end as UTC (:00Z)")
	}
	if strings.Contains(normalizedBody, "Dates and times are UTC") {
		t.Fatalf("rule builder hint still says dates and times are UTC")
	}
	if strings.Contains(normalizedBody, "free_shipping_threshold") || strings.Contains(normalizedBody, "free-shipping thresholds are stored") {
		t.Fatalf("shipping zones still show the zone free-shipping threshold")
	}
	if !strings.Contains(normalizedBody, "Customer not found.") || !strings.Contains(normalizedBody, "Failed to load customer.") {
		t.Fatalf("expected customer detail error messages in JS")
	}
	if !strings.Contains(normalizedBody, "shopanda_admin_login_message") {
		t.Fatalf("expected admin login flash storage key in JS")
	}
	if !strings.Contains(normalizedBody, "Your session expired. Sign in again to continue.") {
		t.Fatalf("expected admin reauthentication flash message in JS")
	}
	if !strings.Contains(normalizedBody, "Failed to load product grid.") || !strings.Contains(normalizedBody, "Failed to load products.") {
		t.Fatalf("expected granular products loading error messages in JS")
	}
	if !strings.Contains(normalizedBody, "renderCustomersGrid") || !strings.Contains(normalizedBody, "/admin/customers?offset=0&limit=50") || !strings.Contains(normalizedBody, "Failed to load customers.") {
		t.Fatalf("expected customers admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "X-Admin-Store-ID") || !strings.Contains(normalizedBody, "X-Admin-Language") || !strings.Contains(normalizedBody, "X-Admin-Currency") {
		t.Fatalf("expected admin scope headers in JS")
	}
	if !strings.Contains(normalizedBody, "field_scopes") || !strings.Contains(normalizedBody, "Store-scoped") || !strings.Contains(normalizedBody, "Current settings scope") {
		t.Fatalf("expected scope metadata settings UX wiring in JS")
	}
	if !strings.Contains(normalizedBody, "Language: <strong>") || !strings.Contains(normalizedBody, "Currency: <strong>") {
		t.Fatalf("expected scope banner to include language and currency context in JS")
	}
	expectedScopedCatalogWiring := []string{
		"product-scope-banner",
		"renderProductScopeBanner",
		"renderProductFieldScopeBadge",
		"productFieldScope",
		"Current catalog scope:",
		"collectProductTranslationPayload",
		"saveProductTranslations",
		"/translations",
		"loadVariantPrices",
		"bindVariantPriceSave",
		"setVariantPriceScopeHint",
		"variant-price-scope-hint",
		"global_fallback",
		"price_scope",
		"Variant prices edit the",
		"/price",
		"variant-price-save-btn",
		"Price (minor units, ",
		"Select a currency context to edit price.",
	}
	for _, expected := range expectedScopedCatalogWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected scoped catalog editing wiring in JS to contain %q", expected)
		}
	}
	if !strings.Contains(normalizedBody, "renderShippingSettingsPage") || !strings.Contains(normalizedBody, "renderPaymentSettingsPage") {
		t.Fatalf("expected operations settings pages wiring in JS")
	}
	if !strings.Contains(normalizedBody, "/admin/shipping/zones") || !strings.Contains(normalizedBody, "Failed to load shipping zones.") {
		t.Fatalf("expected shipping zones admin surface wiring in JS")
	}
	if !strings.Contains(normalizedBody, "Operational configuration has moved") {
		t.Fatalf("expected settings relocation guidance in JS")
	}
	expectedCacheAdminWiring := []string{
		"renderCacheAdminPage",
		"refreshCacheNavVisibility",
		"ShopandaCacheAdminUI",
		"bindClearForm",
		"/admin/operations/cache",
		"/admin/cache/stats",
		"/admin/cache/clear",
		"CLEAR ALL",
		"Your account does not have cache access.",
		"Cache admin UI failed to load.",
		`userHasPermission("cache.read")`,
		`userHasPermission("cache.write")`,
		`userHasPermission("cache.clear_all")`,
		`'cache.purge_url'`,
	}
	for _, expected := range expectedCacheAdminWiring {
		if !strings.Contains(normalizedBody, expected) {
			t.Fatalf("expected cache admin wiring %q in JS", expected)
		}
	}
}

func TestAdminHandler_SPAFallback(t *testing.T) {
	h := newAdminHandler(t)

	// Unknown sub-path should serve index.html (SPA fallback).
	paths := []string{"/admin/dashboard", "/admin/products", "/admin/orders", "/admin/settings"}
	for _, p := range paths {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", p, rec.Code)
		}
		ct := rec.Header().Get("Content-Type")
		if !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("%s: expected text/html, got %s", p, ct)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "admin-layout") {
			t.Fatalf("%s: expected admin-layout in body", p)
		}
	}
}

// adminNavPlaceholderAllowlist lists sidebar paths temporarily allowed to use
// renderPlaceholder during admin UI migration. Keep empty once the UI PR ships.
var adminNavPlaceholderAllowlist = map[string]struct{}{}

func TestAdminHandler_SidebarNavNotPlaceholder(t *testing.T) {
	h := newAdminHandler(t)

	indexRec := httptest.NewRecorder()
	indexReq := httptest.NewRequest(http.MethodGet, "/admin", nil)
	h.ServeHTTP(indexRec, indexReq)
	if indexRec.Code != http.StatusOK {
		t.Fatalf("index status = %d, want %d", indexRec.Code, http.StatusOK)
	}

	jsRec := httptest.NewRecorder()
	jsReq := httptest.NewRequest(http.MethodGet, "/admin/admin.js", nil)
	h.ServeHTTP(jsRec, jsReq)
	if jsRec.Code != http.StatusOK {
		t.Fatalf("admin.js status = %d, want %d", jsRec.Code, http.StatusOK)
	}

	jsBody := strings.NewReplacer(`\"`, `"`, `\\'`, `'`).Replace(jsRec.Body.String())
	if strings.Contains(jsBody, "renderPlaceholder") {
		t.Fatal("renderPlaceholder must not remain in admin.js")
	}

	navPaths := extractAdminSidebarNavPaths(indexRec.Body.String())
	if len(navPaths) == 0 {
		t.Fatal("expected sidebar nav paths from index.html, got none")
	}

	for _, path := range navPaths {
		if _, allowed := adminNavPlaceholderAllowlist[path]; allowed {
			continue
		}
		assertAdminRouteNotPlaceholder(t, jsBody, path)
	}
}

func extractAdminSidebarNavPaths(html string) []string {
	start := strings.Index(html, `class="admin-sidebar"`)
	if start == -1 {
		return nil
	}
	rest := html[start:]
	endRel := strings.Index(rest, "</aside>")
	if endRel == -1 {
		return nil
	}
	section := rest[:endRel]

	re := regexp.MustCompile(`href="(/admin[^"]+)"\s+data-link`)
	matches := re.FindAllStringSubmatch(section, -1)
	seen := make(map[string]struct{}, len(matches))
	paths := make([]string, 0, len(matches))
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		path := match[1]
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		paths = append(paths, path)
	}
	return paths
}

func assertAdminRouteNotPlaceholder(t *testing.T, jsBody, path string) {
	t.Helper()
	entry, ok := extractJSRouteObject(jsBody, path)
	if !ok {
		t.Fatalf("sidebar path %q has no routes map entry", path)
	}
	if strings.Contains(entry, "renderPlaceholder") {
		t.Fatalf("sidebar path %q routes to renderPlaceholder", path)
	}
	if !strings.Contains(entry, "render:") {
		t.Fatalf("sidebar path %q missing render handler", path)
	}
}

func extractJSRouteObject(jsBody, path string) (string, bool) {
	needle := `"` + path + `": `
	idx := strings.Index(jsBody, needle)
	if idx == -1 {
		return "", false
	}
	rest := jsBody[idx+len(needle):]
	braceRel := strings.Index(rest, "{")
	if braceRel == -1 {
		return "", false
	}
	start := idx + len(needle) + braceRel
	depth := 0
	for i := start; i < len(jsBody); i++ {
		switch jsBody[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return jsBody[start : i+1], true
			}
		}
	}
	return "", false
}

func TestAdminHandler_TrailingSlash(t *testing.T) {
	h := newAdminHandler(t)

	req := httptest.NewRequest(http.MethodGet, "/admin/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "admin-layout") {
		t.Fatalf("expected admin-layout in body")
	}
}
