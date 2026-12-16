package theme_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	themeapp "github.com/akarso/shopanda/internal/application/theme"
	"github.com/akarso/shopanda/internal/domain/theme"
	"golang.org/x/net/html"
)

// PR-1907: a status line that scripts fill in is a .status-message, not muted
// grey text. Its data-kind says what the message is (success / info green,
// warning orange, error red).
func TestDefaultTheme_StatusLinesAreMessages(t *testing.T) {
	dir := filepath.Join(defaultThemeDir(t), "templates")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	statusTag := regexp.MustCompile(`<[a-z]+ [^>]*role="status"[^>]*>`)
	seen := 0
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, tag := range statusTag.FindAllString(string(b), -1) {
			seen++
			if strings.Contains(tag, "muted-note") || !isMessageTag(tag) {
				t.Errorf("%s: status line %s must be a message (status-message, account-notice, checkout-form__success or __error), not muted-note", e.Name(), tag)
			}
		}
	}
	if seen < 5 {
		t.Fatalf("found %d status lines, want the layout claim notice, review, assignment and cart lines", seen)
	}
	layout, err := os.ReadFile(filepath.Join(dir, "layout.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(layout), `class="site-shell status-message" data-kind="warning" role="status">{{ .Layout.ClaimNotice }}`) {
		t.Fatal("claim notice must be a warning message")
	}
}

func isMessageTag(tag string) bool {
	for _, class := range []string{"status-message", "account-notice", "checkout-form__success", "checkout-form__error"} {
		if strings.Contains(tag, class) {
			return true
		}
	}
	return false
}

func TestDefaultTheme_CartStatusKinds(t *testing.T) {
	engine, err := themeapp.Load(defaultThemeDir(t), theme.WithSlotSource(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var page bytes.Buffer
	if err := engine.Render(&page, "en", "product", map[string]interface{}{
		"Layout": map[string]interface{}{
			"SiteName": "Shopanda", "Nav": []interface{}{}, "Assets": map[string]interface{}{},
		},
		"Product": map[string]interface{}{
			"ID": "prod-1", "Name": "Mug", "Slug": "mug", "Status": "active",
		},
		"Blocks": []interface{}{},
		"CartForm": map[string]interface{}{
			"Action": "/cart/add", "VariantID": "var-1", "Quantity": 1, "RedirectTo": "/products/mug",
		},
	}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	handlers := cartFormHandlers(t, page.String())
	dir := t.TempDir()
	in, err := json.Marshal(handlers)
	if err != nil {
		t.Fatal(err)
	}
	handlersPath := filepath.Join(dir, "handlers.json")
	if err := os.WriteFile(handlersPath, in, 0o644); err != nil {
		t.Fatal(err)
	}
	runner := filepath.Join(dir, "run.js")
	if err := os.WriteFile(runner, []byte(cartStatusRunner), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("node", runner, handlersPath).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var got map[string]struct {
		Text string  `json:"text"`
		Kind *string `json:"kind"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decode %s: %v", out, err)
	}
	if k := got["added"].Kind; k == nil || *k != "success" || got["added"].Text != "Added to cart." {
		t.Fatalf("added = %+v, want the added text as success", got["added"])
	}
	if k := got["refused"].Kind; k == nil || *k != "error" {
		t.Fatalf("refused = %+v, want kind error", got["refused"])
	}
	if got["cleared"].Kind != nil || got["cleared"].Text != "" {
		t.Fatalf("cleared = %+v, want empty text and no kind before the next add", got["cleared"])
	}
}

// cartFormHandlers returns the add-to-cart form's htmx handlers, unescaped.
func cartFormHandlers(t *testing.T, page string) map[string]string {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	var found map[string]string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "form" {
			attrs := map[string]string{}
			for _, a := range n.Attr {
				attrs[a.Key] = a.Val
			}
			if strings.Contains(attrs["class"], "product-detail-card__cart") {
				found = map[string]string{
					"addedText":     attrs["data-added-text"],
					"beforeRequest": attrs["hx-on::before-request"],
					"beforeSwap":    attrs["hx-on::before-swap"],
					"afterRequest":  attrs["hx-on::after-request"],
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if found == nil {
		t.Fatal("add-to-cart form not found")
	}
	for k, v := range found {
		if v == "" {
			t.Fatalf("add-to-cart form missing %s", k)
		}
	}
	return found
}

const cartStatusRunner = `
const fs = require("fs");
const h = JSON.parse(fs.readFileSync(process.argv[2], "utf8"));
const status = {
  attrs: {},
  textContent: "",
  getAttribute(n) { return Object.prototype.hasOwnProperty.call(this.attrs, n) ? this.attrs[n] : null; },
  setAttribute(n, v) { this.attrs[n] = String(v); },
  removeAttribute(n) { delete this.attrs[n]; },
};
global.document = {
  body: {},
  getElementById(id) { return id === "product-cart-status" ? status : null; },
};
global.htmx = { trigger() {} };
const form = {
  getAttribute(n) { return n === "data-added-text" ? h.addedText : null; },
};
function run(code, detail) {
  new Function("event", code).call(form, { detail: detail });
}
function snap() { return { text: status.textContent, kind: status.getAttribute("data-kind") }; }
const out = {};
run(h.beforeRequest, {});
run(h.beforeSwap, { xhr: { status: 200 } });
run(h.afterRequest, { xhr: { status: 200 } });
out.added = snap();
run(h.beforeRequest, {});
const swap = { xhr: { status: 422 } };
run(h.beforeSwap, swap);
swap.target.textContent = "Out of stock.";
run(h.afterRequest, swap);
out.refused = snap();
run(h.beforeRequest, {});
out.cleared = snap();
process.stdout.write(JSON.stringify(out));
`

// The review form says Submitted in green and a refusal or failure in red.
func TestDefaultTheme_ReviewStatusKinds(t *testing.T) {
	script := filepath.Join(defaultThemeDir(t), "static", "js", "pdp-reviews.js")
	runner := filepath.Join(t.TempDir(), "run.js")
	if err := os.WriteFile(runner, []byte(reviewStatusRunner), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("node", runner, script).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var got map[string]struct {
		Text string `json:"text"`
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decode %s: %v", out, err)
	}
	want := map[string][2]string{
		"ok":      {"success", "Submitted. It appears here after it is approved."},
		"refused": {"error", "Rating is required."},
		"failed":  {"error", "The review could not be submitted."},
	}
	for name, w := range want {
		if got[name].Kind != w[0] || got[name].Text != w[1] {
			t.Errorf("%s = %+v, want kind %s and %q", name, got[name], w[0], w[1])
		}
	}
}

const reviewStatusRunner = `
const fs = require("fs");
const script = fs.readFileSync(process.argv[2], "utf8");
function status() {
  return {
    attrs: {},
    textContent: "",
    getAttribute(n) { return Object.prototype.hasOwnProperty.call(this.attrs, n) ? this.attrs[n] : null; },
    setAttribute(n, v) { this.attrs[n] = String(v); },
  };
}
function mount() {
  const line = status();
  const form = {
    action: "/products/mug/reviews",
    elements: { rating: { value: "5" }, title: { value: "t" }, body: { value: "b" } },
    listener: null,
    addEventListener(type, fn) { if (type === "submit") this.listener = fn; },
    querySelector(sel) { return sel === "[data-review-status]" ? line : null; },
    reset() {},
  };
  global.document = { querySelector(sel) { return sel === "[data-review-form]" ? form : null; } };
  eval(script);
  return { form: form, line: line };
}
function submit(reply) {
  const box = mount();
  global.fetch = function (url) {
    if (url === "/storefront/csrf") {
      return Promise.resolve({ json: function () { return Promise.resolve({ data: { csrf_token: "x" } }); } });
    }
    return reply();
  };
  box.form.listener({ preventDefault() {} });
  let p = Promise.resolve();
  for (let i = 0; i < 10; i++) p = p.then(function () {});
  return p.then(function () { return { text: box.line.textContent, kind: box.line.getAttribute("data-kind") }; });
}
const out = {};
submit(function () { return Promise.resolve({ ok: true }); }).then(function (r) {
  out.ok = r;
  return submit(function () {
    return Promise.resolve({ ok: false, json: function () { return Promise.resolve({ error: { message: "Rating is required." } }); } });
  });
}).then(function (r) {
  out.refused = r;
  return submit(function () { return Promise.reject(new Error("offline")); });
}).then(function (r) {
  out.failed = r;
  process.stdout.write(JSON.stringify(out));
}).catch(function (err) {
  console.error(err);
  process.exit(1);
});
`
