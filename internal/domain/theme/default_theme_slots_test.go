package theme_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/slots"
	themeapp "github.com/akarso/shopanda/internal/application/theme"
	"github.com/akarso/shopanda/internal/domain/theme"
	"golang.org/x/net/html"
)

func defaultThemeDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dir := filepath.Join(filepath.Dir(file), "..", "..", "..", "themes", "default")
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("default theme dir: %v", err)
	}
	return dir
}

func TestDefaultTheme_StandardLayoutSlotsRender(t *testing.T) {
	reg := slots.NewRegistry(nil)
	for _, anchor := range slots.StandardAnchorNames() {
		anchor := anchor
		_ = reg.RegisterRenderer(anchor, slots.PlacementAppend, 100, "test", func(ctx *slots.RenderContext) string {
			return "<!--" + anchor + "-->"
		})
	}

	engine, err := themeapp.Load(defaultThemeDir(t), theme.WithSlotSource(slotSource(reg)))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	t.Run("home layout anchors", func(t *testing.T) {
		var buf bytes.Buffer
		if err := engine.Render(&buf, "en", "home", map[string]interface{}{
			"Layout": map[string]interface{}{
				"SiteName":   "Shopanda",
				"Nav":        []interface{}{},
				"Categories": nil,
				"Assets":     map[string]interface{}{},
			},
		}); err != nil {
			t.Fatalf("Render: %v", err)
		}
		assertSlotMarkers(t, buf.String(), []string{
			"layout.head", "layout.body_start", "layout.header", "layout.nav",
			"layout.main", "layout.footer", "layout.body_end", "home.hero",
		})
	})

	t.Run("product page anchors", func(t *testing.T) {
		var buf bytes.Buffer
		if err := engine.Render(&buf, "en", "product", map[string]interface{}{
			"Layout":  map[string]interface{}{"SiteName": "Shopanda", "Nav": []interface{}{}, "Assets": map[string]interface{}{}},
			"Product": map[string]interface{}{"Name": "Demo", "Slug": "demo", "Status": "active"},
			"Blocks":  []interface{}{},
		}); err != nil {
			t.Fatalf("Render: %v", err)
		}
		assertSlotMarkers(t, buf.String(), []string{"pdp.gallery", "pdp.info", "pdp.actions"})
	})

	t.Run("plp page anchors", func(t *testing.T) {
		var buf bytes.Buffer
		if err := engine.Render(&buf, "en", "product_list", map[string]interface{}{
			"Layout":        map[string]interface{}{"SiteName": "Shopanda", "Nav": []interface{}{}, "Assets": map[string]interface{}{}},
			"Title":         "Products",
			"Eyebrow":       "Catalog",
			"ResultSummary": "1 result",
			"View":          "grid",
			"GridURL":       "/products?view=grid",
			"ListURL":       "/products?view=list",
			"SortOptions":   []interface{}{},
		}); err != nil {
			t.Fatalf("Render: %v", err)
		}
		assertSlotMarkers(t, buf.String(), []string{"plp.toolbar"})
	})

	t.Run("cart page anchors", func(t *testing.T) {
		var buf bytes.Buffer
		if err := engine.Render(&buf, "en", "cart", map[string]interface{}{
			"Layout": map[string]interface{}{"SiteName": "Shopanda", "Nav": []interface{}{}, "Assets": map[string]interface{}{}},
			"Items": []interface{}{
				map[string]interface{}{
					"ProductName": "Demo", "VariantID": "v1", "VariantSKU": "SKU",
					"Quantity": 1, "UnitPriceText": "$1", "LineTotalText": "$1",
				},
			},
			"Summary": map[string]interface{}{"ItemCount": 1, "TotalQuantity": 1, "SubtotalText": "$1"},
		}); err != nil {
			t.Fatalf("Render: %v", err)
		}
		assertSlotMarkers(t, buf.String(), []string{"cart.items", "cart.summary"})
	})

	t.Run("checkout page anchors", func(t *testing.T) {
		checkoutAnchors := []string{"checkout.progress", "checkout.panel", "checkout.summary"}
		layout := map[string]interface{}{"SiteName": "Shopanda", "Nav": []interface{}{}, "Assets": map[string]interface{}{}}
		address := map[string]interface{}{}
		pages := []struct {
			name string
			data map[string]interface{}
		}{
			{
				name: "checkout_address",
				data: map[string]interface{}{
					"Layout": layout, "CSRFToken": "tok",
					"Progress": []interface{}{map[string]interface{}{"Label": "Address", "Current": true}},
					"Items":    []interface{}{}, "Summary": map[string]interface{}{"TotalQuantity": 0, "SubtotalText": "$0"},
					"Countries": []interface{}{}, "Address": address,
				},
			},
			{
				name: "checkout_shipping",
				data: map[string]interface{}{
					"Layout": layout, "CSRFToken": "tok", "ContactEmail": "buyer@example.com",
					"Progress": []interface{}{map[string]interface{}{"Label": "Shipping", "Current": true}},
					"Address":  address,
					"Rates": []interface{}{
						map[string]interface{}{"Method": "flat", "Label": "Standard", "CostText": "$5", "Selected": true},
					},
					"Summary": map[string]interface{}{"SubtotalText": "$0"},
				},
			},
		}
		for _, page := range pages {
			page := page
			t.Run(page.name, func(t *testing.T) {
				var buf bytes.Buffer
				if err := engine.Render(&buf, "en", page.name, page.data); err != nil {
					t.Fatalf("Render: %v", err)
				}
				assertSlotMarkers(t, buf.String(), checkoutAnchors)
			})
		}
	})

	t.Run("account page anchors", func(t *testing.T) {
		layout := map[string]interface{}{"SiteName": "Shopanda", "Nav": []interface{}{}, "Assets": map[string]interface{}{}}
		accountNav := func(current string) map[string]interface{} {
			return map[string]interface{}{
				"OrdersURL": "/account/orders", "ReturnsURL": "/account/returns",
				"ProfileURL": "/account/profile", "AddressesURL": "/account/addresses",
				"PreferencesURL": "/account/preferences", "SecurityURL": "/account/security",
				"Current": current,
			}
		}
		pages := []struct {
			name string
			data map[string]interface{}
		}{
			{
				name: "account_orders",
				data: map[string]interface{}{
					"Layout": layout, "AccountNav": accountNav("orders"),
					"Orders": []interface{}{}, "EmptyMessage": "No orders",
				},
			},
			{
				name: "account_profile",
				data: map[string]interface{}{
					"Layout": layout, "AccountNav": accountNav("profile"),
					"CSRFToken": "tok", "Email": "buyer@example.com",
					"FirstName": "Ada", "LastName": "Lovelace",
				},
			},
		}
		for _, page := range pages {
			page := page
			t.Run(page.name, func(t *testing.T) {
				var buf bytes.Buffer
				if err := engine.Render(&buf, "en", page.name, page.data); err != nil {
					t.Fatalf("Render: %v", err)
				}
				assertSlotMarkers(t, buf.String(), []string{"account.nav"})
			})
		}
	})
}

func TestDefaultTheme_LinkedParentCartForm(t *testing.T) {
	engine, err := themeapp.Load(defaultThemeDir(t), theme.WithSlotSource(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	layout := map[string]interface{}{
		"SiteName": "Shopanda", "Nav": []interface{}{},
		"Assets":     map[string]interface{}{},
		"CSPEnabled": true,
		"CSPNonce":   "nonce-1",
	}
	cart := map[string]interface{}{
		"Action": "/cart/add", "VariantID": "var-1", "Quantity": 1, "RedirectTo": "/products/ticket",
	}

	var flagged bytes.Buffer
	if err := engine.Render(&flagged, "en", "product", map[string]interface{}{
		"Layout": layout,
		"Product": map[string]interface{}{
			"ID": "prod-1", "Name": "Ticket", "Slug": "ticket", "Status": "active",
			"RequiresLinkedParent": true,
		},
		"Blocks":   []interface{}{},
		"CartForm": cart,
	}); err != nil {
		t.Fatalf("Render flagged: %v", err)
	}
	guest := parseCartForm(t, flagged.String())
	if guest.byName["assignment_deferred"] == nil || !guest.byName["assignment_deferred"].disabled {
		t.Fatalf("guest deferred control = %+v, want disabled", guest.byName["assignment_deferred"])
	}
	if guest.byName["assignment_parent_unit_id"] != nil {
		t.Fatalf("guest form must not offer a named parent: %+v", guest.byName["assignment_parent_unit_id"])
	}
	if guest.submit == nil || !guest.submit.disabled {
		t.Fatalf("guest submit = %+v, want disabled until a choice", guest.submit)
	}
	if strings.Contains(flagged.String(), "/api/v1/account/assignment-parents") {
		t.Fatalf("guest HTML must not request owned cards:\n%s", flagged.String())
	}
	if strings.Contains(flagged.String(), "assignment_parent_product_id") {
		t.Fatalf("flagged PDP must not post a catalog parent product id:\n%s", flagged.String())
	}
	assertNoSuccessfulAssignment(t, guest)

	signedIn := map[string]interface{}{}
	for k, v := range layout {
		signedIn[k] = v
	}
	signedIn["AccountSignedIn"] = true
	var signed bytes.Buffer
	if err := engine.Render(&signed, "en", "product", map[string]interface{}{
		"Layout": signedIn,
		"Product": map[string]interface{}{
			"ID": "prod-1", "Name": "Ticket", "Slug": "ticket", "Status": "active",
			"RequiresLinkedParent": true,
		},
		"Blocks":   []interface{}{},
		"CartForm": cart,
	}); err != nil {
		t.Fatalf("Render signed-in: %v", err)
	}
	signedForm := parseCartForm(t, signed.String())
	unit := signedForm.byName["assignment_parent_unit_id"]
	if unit == nil || unit.tag != "select" || !unit.disabled {
		t.Fatalf("signed-in select = %+v, want a disabled named-parent control", unit)
	}
	if signedForm.byName["assignment_deferred"] == nil || !signedForm.byName["assignment_deferred"].disabled {
		t.Fatalf("signed-in deferred = %+v, want disabled", signedForm.byName["assignment_deferred"])
	}
	if signedForm.submit == nil || !signedForm.submit.disabled {
		t.Fatalf("signed-in submit = %+v, want disabled", signedForm.submit)
	}
	assignmentScript := extractInlineScript(t, signed.String())
	if !strings.Contains(assignmentScript, `/api/v1/account/assignment-parents?child_product_id=`) || !strings.Contains(assignmentScript, "limit=20") {
		t.Fatalf("signed-in script must cap the owned-card request:\n%s", assignmentScript)
	}
	if !strings.Contains(signed.String(), `nonce="nonce-1"`) {
		t.Fatalf("script missing CSP nonce:\n%s", signed.String())
	}
	assertNoSuccessfulAssignment(t, signedForm)

	var plain bytes.Buffer
	if err := engine.Render(&plain, "en", "product", map[string]interface{}{
		"Layout": layout,
		"Product": map[string]interface{}{
			"ID": "prod-2", "Name": "Hat", "Slug": "hat", "Status": "active",
		},
		"Blocks":   []interface{}{},
		"CartForm": cart,
	}); err != nil {
		t.Fatalf("Render plain: %v", err)
	}
	plainForm := parseCartForm(t, plain.String())
	if plainForm.byName["assignment_deferred"] != nil || plainForm.byName["assignment_parent_unit_id"] != nil {
		t.Fatalf("plain form posted an assignment: %+v", plainForm.byName)
	}
	if plainForm.submit == nil || plainForm.submit.disabled {
		t.Fatalf("plain submit = %+v, want enabled", plainForm.submit)
	}

	var leaf bytes.Buffer
	if err := engine.Render(&leaf, "en", "product", map[string]interface{}{
		"Layout": layout,
		"Product": map[string]interface{}{
			"ID": "kit-1", "Name": "Kit", "Slug": "kit", "Status": "active", "Type": "bundle",
		},
		"NeedsAssignmentStamp": true,
		"Blocks":               []interface{}{},
		"CartForm":             cart,
	}); err != nil {
		t.Fatalf("Render bundle leaf: %v", err)
	}
	leafForm := parseCartForm(t, leaf.String())
	if leafForm.byName["assignment_deferred"] == nil || !leafForm.byName["assignment_deferred"].disabled {
		t.Fatalf("bundle deferred = %+v, want disabled", leafForm.byName["assignment_deferred"])
	}
	if leafForm.byName["assignment_parent_unit_id"] != nil {
		t.Fatalf("guest bundle form must not offer a named parent: %+v", leafForm.byName["assignment_parent_unit_id"])
	}
	if leafForm.submit == nil || !leafForm.submit.disabled {
		t.Fatalf("bundle submit = %+v, want disabled until a choice", leafForm.submit)
	}
	if strings.Contains(leaf.String(), "assignment_parent_product_id") {
		t.Fatalf("bundle form must not post a catalog parent product id:\n%s", leaf.String())
	}
	if !strings.Contains(leaf.String(), `data-assignment-child="kit-1"`) {
		t.Fatalf("bundle form must stamp the kit id:\n%s", leaf.String())
	}

	var signedKit bytes.Buffer
	if err := engine.Render(&signedKit, "en", "product", map[string]interface{}{
		"Layout": signedIn,
		"Product": map[string]interface{}{
			"ID": "kit-1", "Name": "Kit", "Slug": "kit", "Status": "active", "Type": "bundle",
		},
		"NeedsAssignmentStamp": true,
		"Blocks":               []interface{}{},
		"CartForm":             cart,
	}); err != nil {
		t.Fatalf("Render signed-in kit: %v", err)
	}
	signedKitForm := parseCartForm(t, signedKit.String())
	signedUnit := signedKitForm.byName["assignment_parent_unit_id"]
	if signedUnit == nil || signedUnit.tag != "select" || !signedUnit.disabled {
		t.Fatalf("signed-in kit select = %+v, want a disabled named-parent control", signedUnit)
	}
	if signedKitForm.byName["assignment_deferred"] == nil || !signedKitForm.byName["assignment_deferred"].disabled {
		t.Fatalf("signed-in kit deferred = %+v, want disabled", signedKitForm.byName["assignment_deferred"])
	}
	if signedKitForm.submit == nil || !signedKitForm.submit.disabled {
		t.Fatalf("signed-in kit submit = %+v, want disabled", signedKitForm.submit)
	}
	if !strings.Contains(signedKit.String(), `data-assignment-child="kit-1"`) {
		t.Fatalf("signed-in kit must stamp the kit id:\n%s", signedKit.String())
	}
	kitScript := extractInlineScript(t, signedKit.String())
	if !strings.Contains(kitScript, `/api/v1/account/assignment-parents?child_product_id=`) || !strings.Contains(kitScript, "limit=20") || !strings.Contains(kitScript, "encodeURIComponent(child)") {
		t.Fatalf("signed-in kit script must request parents for the kit id:\n%s", kitScript)
	}
	if strings.Contains(signedKit.String(), "assignment_parent_product_id") {
		t.Fatalf("signed-in kit form must not post a catalog parent product id:\n%s", signedKit.String())
	}

	var laterOnly bytes.Buffer
	if err := engine.Render(&laterOnly, "en", "product", map[string]interface{}{
		"Layout": signedIn,
		"Product": map[string]interface{}{
			"ID": "kit-1", "Name": "Kit", "Slug": "kit", "Status": "active", "Type": "bundle",
		},
		"NeedsAssignmentStamp":      true,
		"AssignmentAssignLaterOnly": true,
		"Blocks":                    []interface{}{},
		"CartForm":                  cart,
	}); err != nil {
		t.Fatalf("Render assign-later kit: %v", err)
	}
	laterForm := parseCartForm(t, laterOnly.String())
	if laterForm.byName["assignment_parent_unit_id"] != nil {
		t.Fatalf("multi-leaf kit must not offer an owned card: %+v", laterForm.byName["assignment_parent_unit_id"])
	}
	if laterForm.byName["assignment_deferred"] == nil || !laterForm.byName["assignment_deferred"].disabled {
		t.Fatalf("multi-leaf deferred = %+v, want disabled", laterForm.byName["assignment_deferred"])
	}
	if laterForm.submit == nil || !laterForm.submit.disabled {
		t.Fatalf("multi-leaf submit = %+v, want disabled", laterForm.submit)
	}
	if strings.Contains(laterOnly.String(), "assignment-parents") {
		t.Fatalf("multi-leaf kit must not request owned cards:\n%s", laterOnly.String())
	}
	if !strings.Contains(laterOnly.String(), "more than one ticket") {
		t.Fatalf("multi-leaf kit must explain Assign later:\n%s", laterOnly.String())
	}

	var perLeaf bytes.Buffer
	if err := engine.Render(&perLeaf, "en", "product", map[string]interface{}{
		"Layout": signedIn,
		"Product": map[string]interface{}{
			"ID": "kit-1", "Name": "Kit", "Slug": "kit", "Status": "active", "Type": "bundle",
		},
		"NeedsAssignmentStamp": true,
		"AssignmentLeaves": []interface{}{
			map[string]interface{}{"ID": "ticket-1", "Name": "Morning"},
			map[string]interface{}{"ID": "ticket-2", "Name": "Evening"},
		},
		"Blocks":   []interface{}{},
		"CartForm": cart,
	}); err != nil {
		t.Fatalf("Render per-ticket kit: %v", err)
	}
	perLeafForm := parseCartForm(t, perLeaf.String())
	if perLeafForm.byName["assignment_parent_unit_id"] != nil || perLeafForm.byName["assignment_deferred"] != nil {
		t.Fatalf("per-ticket kit must not post one kit stamp: %+v %+v", perLeafForm.byName["assignment_parent_unit_id"], perLeafForm.byName["assignment_deferred"])
	}
	for _, name := range []string{"assignment_leaf_deferred_ticket-1", "assignment_leaf_unit_ticket-1", "assignment_leaf_deferred_ticket-2", "assignment_leaf_unit_ticket-2"} {
		ctrl := perLeafForm.byName[name]
		if ctrl == nil || !ctrl.disabled {
			t.Fatalf("%s = %+v, want a disabled per-ticket control", name, ctrl)
		}
	}
	if !strings.Contains(perLeaf.String(), `data-assignment-child="ticket-1"`) || !strings.Contains(perLeaf.String(), `data-assignment-child="ticket-2"`) {
		t.Fatalf("per-ticket kit must stamp each ticket:\n%s", perLeaf.String())
	}
	if !strings.Contains(perLeaf.String(), "Each ticket needs its own choice.") {
		t.Fatalf("per-ticket kit copy:\n%s", perLeaf.String())
	}
}

type cartControl struct {
	tag      string
	disabled bool
	checked  bool
}

type cartForm struct {
	byName map[string]*cartControl
	submit *cartControl
}

func parseCartForm(t *testing.T, page string) cartForm {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var form *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "form" {
			for _, a := range n.Attr {
				if a.Key == "action" && a.Val == "/cart/add" {
					form = n
					return
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if form == nil {
		t.Fatal("product page has no cart form")
	}
	out := cartForm{byName: map[string]*cartControl{}}
	var controls func(*html.Node)
	controls = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "input" || n.Data == "select" || n.Data == "button") {
			ctrl := &cartControl{tag: n.Data}
			name := ""
			for _, a := range n.Attr {
				switch a.Key {
				case "name":
					name = a.Val
				case "disabled":
					ctrl.disabled = true
				case "checked":
					ctrl.checked = true
				}
			}
			if n.Data == "button" {
				out.submit = ctrl
			}
			if name != "" {
				out.byName[name] = ctrl
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			controls(c)
		}
	}
	controls(form)
	return out
}

func TestDefaultTheme_LinkedParentCartScriptChoices(t *testing.T) {
	engine, err := themeapp.Load(defaultThemeDir(t), theme.WithSlotSource(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	layout := map[string]interface{}{
		"SiteName": "Shopanda", "Nav": []interface{}{},
		"Assets": map[string]interface{}{}, "AccountSignedIn": true,
	}
	var page bytes.Buffer
	if err := engine.Render(&page, "en", "product", map[string]interface{}{
		"Layout": layout,
		"Product": map[string]interface{}{
			"ID": "prod-1", "Name": "Ticket", "Slug": "ticket", "Status": "active",
			"RequiresLinkedParent": true,
		},
		"Blocks": []interface{}{},
		"CartForm": map[string]interface{}{
			"Action": "/cart/add", "VariantID": "var-1", "Quantity": 1, "RedirectTo": "/products/ticket",
		},
	}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	html := page.String()
	if !strings.Contains(html, `name="shopanda_assignment_choice-prod-1"`) {
		t.Fatal("assignment radios must be scoped to the product")
	}
	script := extractInlineScript(t, html)
	if strings.Contains(script, "product-cart-status") {
		t.Fatal("owned-card script must not write the cart status line")
	}
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "assignment.js")
	if err := os.WriteFile(scriptPath, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := filepath.Join(dir, "run.js")
	if err := os.WriteFile(runner, []byte(linkedParentScriptRunner), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("node", runner, scriptPath).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var got struct {
		Defer        map[string]bool `json:"defer"`
		UnitEmpty    map[string]bool `json:"unitEmpty"`
		UnitSet      map[string]bool `json:"unitSet"`
		FailedOption string          `json:"failedOption"`
		FailedNote   struct {
			Text string  `json:"text"`
			Kind *string `json:"kind"`
		} `json:"failedNote"`
		EmptyBudget struct {
			Calls int    `json:"calls"`
			Note  string `json:"note"`
			Kind  string `json:"kind"`
		} `json:"emptyBudget"`
		LaterFailure struct {
			Kept  bool   `json:"kept"`
			Note  string `json:"note"`
			Kind  string `json:"kind"`
			Calls int    `json:"calls"`
		} `json:"laterFailure"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decode %s: %v", out, err)
	}
	if got.Defer["deferred"] || !got.Defer["select"] || got.Defer["button"] {
		t.Fatalf("assign later controls = %+v, want only deferred enabled", got.Defer)
	}
	if !got.UnitEmpty["deferred"] || got.UnitEmpty["select"] || !got.UnitEmpty["button"] {
		t.Fatalf("empty card controls = %+v, want select enabled and add disabled", got.UnitEmpty)
	}
	if !got.UnitSet["deferred"] || got.UnitSet["select"] || got.UnitSet["button"] {
		t.Fatalf("chosen card controls = %+v, want only the unit select enabled", got.UnitSet)
	}
	if got.FailedOption != "u-1" {
		t.Fatalf("failed add left the select without the owned card: %q", got.FailedOption)
	}
	// PR-1907: a cleared status line drops its kind, so it takes no space.
	if got.FailedNote.Text != "" || got.FailedNote.Kind != nil {
		t.Fatalf("loaded list note = %+v, want empty text and no kind", got.FailedNote)
	}
	if got.EmptyBudget.Kind != "warning" {
		t.Fatalf("no-cards note kind = %q, want warning", got.EmptyBudget.Kind)
	}
	if got.LaterFailure.Kind != "error" {
		t.Fatalf("later page failure kind = %q, want error", got.LaterFailure.Kind)
	}
	if got.EmptyBudget.Calls != 5 || !strings.Contains(got.EmptyBudget.Note, "No owned cards are available") {
		t.Fatalf("empty budget = %+v, want 5 pages and the no-cards note", got.EmptyBudget)
	}
	if !got.LaterFailure.Kept || got.LaterFailure.Calls != 2 || !strings.Contains(got.LaterFailure.Note, "The rest of the list could not be loaded") {
		t.Fatalf("later page failure = %+v", got.LaterFailure)
	}
}

func TestDefaultTheme_LinkedParentMultiLeafReadyGate(t *testing.T) {
	engine, err := themeapp.Load(defaultThemeDir(t), theme.WithSlotSource(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var page bytes.Buffer
	if err := engine.Render(&page, "en", "product", map[string]interface{}{
		"Layout": map[string]interface{}{
			"SiteName": "Shopanda", "Nav": []interface{}{},
			"Assets": map[string]interface{}{}, "AccountSignedIn": true,
		},
		"Product": map[string]interface{}{
			"ID": "kit-1", "Name": "Kit", "Slug": "kit", "Status": "active", "Type": "bundle",
		},
		"NeedsAssignmentStamp": true,
		"AssignmentLeaves": []interface{}{
			map[string]interface{}{"ID": "ticket-1", "Name": "Morning"},
			map[string]interface{}{"ID": "ticket-2", "Name": "Evening"},
		},
		"Blocks": []interface{}{},
		"CartForm": map[string]interface{}{
			"Action": "/cart/add", "VariantID": "var-kit", "Quantity": 1, "RedirectTo": "/products/kit",
		},
	}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "assignment.js")
	if err := os.WriteFile(scriptPath, []byte(extractInlineScript(t, page.String())), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := filepath.Join(dir, "run.js")
	if err := os.WriteFile(runner, []byte(multiLeafReadyGateRunner), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("node", runner, scriptPath).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var got struct {
		StartDisabled bool `json:"startDisabled"`
		OneReady      bool `json:"oneReady"`
		EmptyCard     bool `json:"emptyCard"`
		BothReady     bool `json:"bothReady"`
		DeferEnabled  bool `json:"deferEnabled"`
		CardEnabled   bool `json:"cardEnabled"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decode %s: %v", out, err)
	}
	if !got.StartDisabled || got.OneReady || got.EmptyCard || !got.BothReady || !got.DeferEnabled || !got.CardEnabled {
		t.Fatalf("ready gate = %+v, want Add off until every ticket is chosen", got)
	}
}

const multiLeafReadyGateRunner = `
const fs = require("fs");
const script = fs.readFileSync(process.argv[2], "utf8");
function el(attrs) {
  const node = {
    attrs: Object.assign({}, attrs),
    children: [],
    listeners: {},
    parent: null,
    form: null,
    disabled: !!(attrs && attrs.disabled),
    required: false,
    value: (attrs && attrs.value) || "",
    checked: false,
    textContent: "",
    options: [],
    getAttribute(name) { return Object.prototype.hasOwnProperty.call(this.attrs, name) ? this.attrs[name] : null; },
    setAttribute(name, value) { this.attrs[name] = String(value); },
    addEventListener(type, fn) {
      this.listeners[type] = this.listeners[type] || [];
      this.listeners[type].push(fn);
    },
    dispatch(type) {
      (this.listeners[type] || []).forEach(function (fn) { fn(); });
      if (this.parent && this.parent !== this) { this.parent.dispatch(type); }
    },
    appendChild(child) { this.children.push(child); child.parent = this; this.options.push(child); },
    closest() { return this.form; },
    querySelector(sel) { return find(this, sel, true); },
    querySelectorAll(sel) { return find(this, sel, false); },
  };
  return node;
}
function matches(node, sel) {
  return sel.split(",").some(function (part) { return matchesOne(node, part.trim()); });
}
function matchesOne(node, sel) {
  if (sel === "[data-assignment-child]") return Object.prototype.hasOwnProperty.call(node.attrs, "data-assignment-child");
  if (sel === "[data-assignment-deferred]") return Object.prototype.hasOwnProperty.call(node.attrs, "data-assignment-deferred");
  if (sel === "[data-assignment-unit]") return Object.prototype.hasOwnProperty.call(node.attrs, "data-assignment-unit");
  if (sel === "[data-assignment-list-status]") return Object.prototype.hasOwnProperty.call(node.attrs, "data-assignment-list-status");
  if (sel === "[data-assignment-choice]:checked") return Object.prototype.hasOwnProperty.call(node.attrs, "data-assignment-choice") && node.checked;
  if (sel === 'button[type="submit"]') return node.attrs && node.attrs.type === "submit";
  return false;
}
function find(node, sel, first) {
  const found = [];
  function walk(current) {
    for (const child of current.children) {
      if (matches(child, sel)) { found.push(child); if (first) { return; } }
      walk(child);
      if (first && found.length) { return; }
    }
  }
  walk(node);
  return first ? (found[0] || null) : found;
}
function fieldset(id) {
  const root = el({"data-assignment-child": id, "data-assignment-signed-in": "1"});
  const defer = el({"data-assignment-choice": "", value: "defer"});
  const unit = el({"data-assignment-choice": "", value: "unit"});
  const deferred = el({"data-assignment-deferred": "", disabled: true, value: "true"});
  const select = el({"data-assignment-unit": "", disabled: true, value: ""});
  const status = el({"data-assignment-list-status": ""});
  root.appendChild(defer);
  root.appendChild(unit);
  root.appendChild(deferred);
  root.appendChild(select);
  root.appendChild(status);
  return { root: root, defer: defer, unit: unit, deferred: deferred, select: select };
}
const form = el({});
const button = el({type: "submit", disabled: true});
const first = fieldset("ticket-1");
const second = fieldset("ticket-2");
form.appendChild(first.root);
form.appendChild(second.root);
form.appendChild(button);
first.root.form = form;
second.root.form = form;
form.form = form;
button.form = form;
const document = {
  querySelectorAll(sel) { return sel === "[data-assignment-child]" ? [first.root, second.root] : []; },
  getElementById() { return el({}); },
  createElement() { return el({}); },
};
global.document = document;
global.fetch = function () {
  return Promise.resolve({ ok: true, json: function () { return Promise.resolve({ parents: [], has_more: false }); } });
};
eval(script);
function choose(box, mode) {
  box.defer.checked = mode === "defer";
  box.unit.checked = mode === "unit";
  box.root.dispatch("change");
}
const startDisabled = button.disabled;
choose(first, "defer");
const oneReady = !button.disabled;
choose(second, "unit");
const emptyCard = !button.disabled;
second.select.value = "ord-1/card";
second.select.dispatch("change");
process.stdout.write(JSON.stringify({
  startDisabled: startDisabled,
  oneReady: oneReady,
  emptyCard: emptyCard,
  bothReady: !button.disabled,
  deferEnabled: !first.deferred.disabled && second.deferred.disabled,
  cardEnabled: !second.select.disabled && first.select.disabled,
}));
`

func TestDefaultTheme_OutOfStockAssignmentKeepsAddDisabled(t *testing.T) {
	engine, err := themeapp.Load(defaultThemeDir(t), theme.WithSlotSource(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var page bytes.Buffer
	if err := engine.Render(&page, "en", "product", map[string]interface{}{
		"Layout": map[string]interface{}{
			"SiteName": "Shopanda", "Nav": []interface{}{},
			"Assets": map[string]interface{}{},
		},
		"Product": map[string]interface{}{
			"ID": "kit-1", "Name": "Kit", "Slug": "kit", "Status": "active", "Type": "bundle",
		},
		"NeedsAssignmentStamp": true,
		"StockKnown":           true,
		"InStock":              false,
		"Availability":         "Out of stock",
		"Blocks":               []interface{}{},
		"CartForm": map[string]interface{}{
			"Action": "/cart/add", "VariantID": "var-kit", "Quantity": 1, "RedirectTo": "/products/kit",
		},
	}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	body := page.String()
	if !strings.Contains(body, `data-out-of-stock="1"`) || !strings.Contains(body, `disabled>Add to cart</button>`) {
		t.Fatal("out-of-stock assignment page did not start with Add disabled")
	}
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "assignment.js")
	if err := os.WriteFile(scriptPath, []byte(extractInlineScript(t, body)), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := filepath.Join(dir, "run.js")
	if err := os.WriteFile(runner, []byte(outOfStockAssignmentRunner), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("node", runner, scriptPath).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var got struct {
		StartDisabled bool `json:"startDisabled"`
		AfterDefer    bool `json:"afterDefer"`
		AfterCard     bool `json:"afterCard"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decode %s: %v", out, err)
	}
	if !got.StartDisabled || !got.AfterDefer || !got.AfterCard {
		t.Fatalf("out of stock add = %+v, want it to stay disabled after Assign later and after a card", got)
	}
}

const outOfStockAssignmentRunner = `
const fs = require("fs");
const script = fs.readFileSync(process.argv[2], "utf8");
function el(attrs) {
  const node = {
    attrs: Object.assign({}, attrs),
    children: [],
    listeners: {},
    disabled: !!(attrs && attrs.disabled),
    required: false,
    value: (attrs && attrs.value) || "",
    checked: false,
    textContent: "",
    options: [],
    getAttribute(name) { return Object.prototype.hasOwnProperty.call(this.attrs, name) ? this.attrs[name] : null; },
    setAttribute(name, value) { this.attrs[name] = String(value); },
    addEventListener(type, fn) {
      this.listeners[type] = this.listeners[type] || [];
      this.listeners[type].push(fn);
    },
    dispatch(type) { (this.listeners[type] || []).forEach(function (fn) { fn(); }); },
    appendChild(child) { this.children.push(child); this.options.push(child); },
    closest() { return this.form; },
    querySelector(sel) { return find(this, sel, true); },
    querySelectorAll(sel) { return find(this, sel, false); },
  };
  return node;
}
function matches(node, sel) {
  if (sel === "[data-assignment-child]") return Object.prototype.hasOwnProperty.call(node.attrs, "data-assignment-child");
  if (sel === "[data-assignment-deferred]") return Object.prototype.hasOwnProperty.call(node.attrs, "data-assignment-deferred");
  if (sel === "[data-assignment-unit]") return Object.prototype.hasOwnProperty.call(node.attrs, "data-assignment-unit");
  if (sel === "[data-assignment-choice]:checked") return Object.prototype.hasOwnProperty.call(node.attrs, "data-assignment-choice") && node.checked;
  if (sel === 'button[type="submit"]') return node.attrs && node.attrs.type === "submit";
  return false;
}
function find(node, sel, first) {
  const found = [];
  function walk(current) {
    for (const child of current.children) {
      if (matches(child, sel)) { found.push(child); if (first) return; }
      walk(child);
      if (first && found.length) return;
    }
  }
  walk(node);
  return first ? (found[0] || null) : found;
}
const form = el({"data-out-of-stock": "1"});
const root = el({"data-assignment-child": "kit-1"});
const defer = el({"data-assignment-choice": "", value: "defer"});
const unit = el({"data-assignment-choice": "", value: "unit"});
const deferred = el({"data-assignment-deferred": "", disabled: true, value: "true"});
const select = el({"data-assignment-unit": "", disabled: true, value: ""});
const button = el({type: "submit", disabled: true});
root.appendChild(defer);
root.appendChild(unit);
root.appendChild(deferred);
root.appendChild(select);
form.appendChild(root);
form.appendChild(button);
root.form = form;
form.form = form;
button.form = form;
const document = {
  querySelectorAll(sel) { return sel === "[data-assignment-child]" ? [root] : []; },
  getElementById() { return el({}); },
  createElement() { return el({}); },
};
global.document = document;
eval(script);
const startDisabled = button.disabled;
defer.checked = true;
root.dispatch("change");
const afterDefer = button.disabled;
defer.checked = false;
unit.checked = true;
select.value = "ord-1/card";
root.dispatch("change");
process.stdout.write(JSON.stringify({
  startDisabled: startDisabled,
  afterDefer: afterDefer,
  afterCard: button.disabled,
}));
`

// extractInlineScript returns the linked-parent assignment script. Since
// PR-1334 it is a static file the page loads through static_url, so check the
// page references it and return the file.
func extractInlineScript(t *testing.T, page string) string {
	t.Helper()
	if !strings.Contains(page, `/static/js/pdp-assignment.js`) {
		t.Fatal("product page must load js/pdp-assignment.js")
	}
	body, err := os.ReadFile(filepath.Join("..", "..", "..", "themes", "default", "static", "js", "pdp-assignment.js"))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

const linkedParentScriptRunner = `
const fs = require("fs");
const script = fs.readFileSync(process.argv[2], "utf8");
function el(attrs) {
  return {
    attrs: Object.assign({}, attrs),
    children: [],
    listeners: {},
    disabled: !!(attrs && attrs.disabled),
    required: false,
    value: (attrs && attrs.value) || "",
    checked: false,
    textContent: "",
    options: [],
    getAttribute(name) { return Object.prototype.hasOwnProperty.call(this.attrs, name) ? this.attrs[name] : null; },
    setAttribute(name, value) { this.attrs[name] = String(value); },
    addEventListener(type, fn) { this.listeners[type] = fn; },
    dispatch(type) { if (this.listeners[type]) this.listeners[type](); },
    appendChild(child) { this.children.push(child); this.options.push(child); },
    closest() { return this.form || null; },
    removeAttribute(name) { delete this.attrs[name]; },
    querySelector(sel) { return find(this, sel); },
  };
}
function matches(node, sel) {
  if (sel === "[data-assignment-deferred]") return Object.prototype.hasOwnProperty.call(node.attrs, "data-assignment-deferred");
  if (sel === "[data-assignment-unit]") return Object.prototype.hasOwnProperty.call(node.attrs, "data-assignment-unit");
  if (sel === "[data-assignment-list-status]") return Object.prototype.hasOwnProperty.call(node.attrs, "data-assignment-list-status");
  if (sel === "[data-assignment-choice]:checked") return Object.prototype.hasOwnProperty.call(node.attrs, "data-assignment-choice") && node.checked;
  if (sel === 'button[type="submit"]') return node.attrs && node.attrs.type === "submit";
  return false;
}
function find(node, sel) {
  if (matches(node, sel)) return node;
  for (const child of node.children) {
    const found = find(child, sel);
    if (found) return found;
  }
  return null;
}
function mount() {
  const form = el({});
  const root = el({"data-assignment-child": "prod-1", "data-assignment-signed-in": "1"});
  const defer = el({"data-assignment-choice": "", value: "defer"});
  const unit = el({"data-assignment-choice": "", value: "unit"});
  const deferred = el({"data-assignment-deferred": "", disabled: true});
  const select = el({"data-assignment-unit": "", disabled: true});
  select.options.push(el({value: ""}));
  const status = el({"data-assignment-list-status": ""});
  const button = el({type: "submit", disabled: true});
  root.children.push(defer, unit, deferred, select, status);
  form.children.push(root, button);
  root.form = form;
  form.form = form;
  return { form: form, root: root, defer: defer, unit: unit, deferred: deferred, select: select, status: status, button: button };
}
let activeRoot = null;
const document = {
  querySelectorAll(sel) {
    if (sel === "[data-assignment-child]" && activeRoot) return [activeRoot];
    return [];
  },
  getElementById() { return el({}); },
  createElement() { return el({}); },
};
global.document = document;
const first = mount();
activeRoot = first.root;
global.fetch = function () {
  return Promise.resolve({ ok: true, json: function () { return Promise.resolve({ parents: [], has_more: false }); } });
};
eval(script);
function flags(box) {
  return { deferred: box.deferred.disabled, select: box.select.disabled, button: box.button.disabled };
}
const second = mount();
let resolveFetch = null;
function runFailure() {
  activeRoot = second.root;
  global.fetch = function () {
    return new Promise(function (resolve) { resolveFetch = resolve; });
  };
  eval(script);
  if (typeof second.form.shopandaFinishAssignmentAdd !== "function") {
    throw new Error("missing finish hook");
  }
  second.form.setAttribute("data-assignment-submitted", "1");
  second.form.shopandaFinishAssignmentAdd(422);
  if (second.form.getAttribute("data-assignment-added") === "1") {
    throw new Error("failed add locked the card list");
  }
  resolveFetch({
    ok: true,
    json: function () { return Promise.resolve({ parents: [{ unit_id: "u-1", name: "Card", order_id: "ord-1" }], has_more: false }); },
  });
  return Promise.resolve().then(function () {
    return Promise.resolve();
  }).then(function () {
    for (const opt of second.select.options) {
      if (opt.value === "u-1") return "u-1";
    }
    return "";
  });
}
function drain(n) {
  let p = Promise.resolve();
  for (let i = 0; i < n; i++) p = p.then(function () {});
  return p;
}
function runEmptyBudget() {
  const box = mount();
  activeRoot = box.root;
  let calls = 0;
  global.fetch = function () {
    calls += 1;
    const n = calls;
    return Promise.resolve({
      ok: true,
      json: function () {
        return Promise.resolve({ parents: [], has_more: true, next_before: "t" + n, next_before_id: "id" + n });
      },
    });
  };
  eval(script);
  return drain(40).then(function () {
    return { calls: calls, note: box.status.textContent, kind: box.status.getAttribute("data-kind") };
  });
}
function runLaterPageFailure() {
  const box = mount();
  activeRoot = box.root;
  let calls = 0;
  global.fetch = function () {
    calls += 1;
    if (calls === 1) {
      return Promise.resolve({
        ok: true,
        json: function () {
          return Promise.resolve({
            parents: [{ unit_id: "u-2", name: "Card", order_id: "ord-2" }],
            has_more: true,
            next_before: "t",
            next_before_id: "id",
          });
        },
      });
    }
    return Promise.resolve({ ok: false, json: function () { return Promise.resolve({}); } });
  };
  eval(script);
  return drain(40).then(function () {
    let kept = false;
    for (const opt of box.select.options) {
      if (opt.value === "u-2") kept = true;
    }
    return { kept: kept, note: box.status.textContent, kind: box.status.getAttribute("data-kind"), calls: calls };
  });
}
Promise.resolve().then(function () {
  first.defer.checked = true;
  first.unit.checked = false;
  first.root.dispatch("change");
  const deferFlags = flags(first);
  first.defer.checked = false;
  first.unit.checked = true;
  first.select.value = "";
  first.root.dispatch("change");
  const unitEmpty = flags(first);
  first.select.value = "ord-1/card";
  first.select.dispatch("change");
  const unitSet = flags(first);
  return runFailure().then(function (failedOption) {
    return runEmptyBudget().then(function (emptyBudget) {
      return runLaterPageFailure().then(function (laterFailure) {
        process.stdout.write(JSON.stringify({
          defer: deferFlags,
          unitEmpty: unitEmpty,
          unitSet: unitSet,
          failedOption: failedOption,
          failedNote: { text: second.status.textContent, kind: second.status.getAttribute("data-kind") },
          emptyBudget: emptyBudget,
          laterFailure: laterFailure,
        }));
      });
    });
  });
}).catch(function (err) {
  console.error(err);
  process.exit(1);
});
`

func assertNoSuccessfulAssignment(t *testing.T, form cartForm) {
	t.Helper()
	for _, name := range []string{"assignment_deferred", "assignment_parent_unit_id", "assignment_parent_product_id"} {
		ctrl := form.byName[name]
		if ctrl != nil && !ctrl.disabled {
			t.Fatalf("%s is a successful control", name)
		}
	}
}

func assertSlotMarkers(t *testing.T, html string, anchors []string) {
	t.Helper()
	for _, anchor := range anchors {
		marker := "<!--" + anchor + "-->"
		if !strings.Contains(html, marker) {
			t.Fatalf("missing slot output %s", marker)
		}
	}
}
