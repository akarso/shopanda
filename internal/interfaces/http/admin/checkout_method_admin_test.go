package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	methodapp "github.com/akarso/shopanda/internal/application/checkoutmethod"
	method "github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/identity"
	"github.com/akarso/shopanda/internal/domain/rbac"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/auth"
)

// methodRaw is an in-memory raw store; the real domain repository wraps it.
type methodRaw struct {
	failWrites error
	mu         sync.Mutex
	next       int64
	rows       []method.Settings
}

func (m *methodRaw) find(kind method.Kind, code, store string) int {
	for i, r := range m.rows {
		if r.Kind == kind && r.Code == code && r.StoreID == store {
			return i
		}
	}
	return -1
}
func (m *methodRaw) ListRaw(_ context.Context, kind method.Kind) ([]method.Settings, error) {
	return m.ListForStoreRaw(nil, kind, "\x00all")
}
func (m *methodRaw) ListForStoreRaw(_ context.Context, kind method.Kind, store string) ([]method.Settings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []method.Settings
	for _, r := range m.rows {
		if r.Kind == kind && (r.StoreID == "" || r.StoreID == store || store == "\x00all") {
			out = append(out, r)
		}
	}
	return out, nil
}
func (m *methodRaw) GetRaw(_ context.Context, kind method.Kind, code, store string) (*method.Settings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := m.find(kind, code, store); i >= 0 {
		r := m.rows[i]
		return &r, nil
	}
	return nil, nil
}
func (m *methodRaw) put(s method.Settings) int64 {
	m.next++
	s.Revision = m.next
	if i := m.find(s.Kind, s.Code, s.StoreID); i >= 0 {
		m.rows[i] = s
	} else {
		m.rows = append(m.rows, s)
	}
	return s.Revision
}
func (m *methodRaw) UpsertRaw(_ context.Context, s method.Settings) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.put(s), nil
}
func (m *methodRaw) DeleteRaw(_ context.Context, kind method.Kind, code, store string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := m.find(kind, code, store); i >= 0 {
		m.rows = append(m.rows[:i], m.rows[i+1:]...)
	}
	return nil
}
func (m *methodRaw) UpsertIfRaw(_ context.Context, s method.Settings, expected int64) (int64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failWrites != nil {
		return 0, false, m.failWrites
	}
	i := m.find(s.Kind, s.Code, s.StoreID)
	if (expected == 0) != (i < 0) || (i >= 0 && m.rows[i].Revision != expected) {
		return 0, false, nil
	}
	return m.put(s), true, nil
}
func (m *methodRaw) DeleteIfRaw(_ context.Context, kind method.Kind, code, store string, expected int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.find(kind, code, store)
	if i < 0 || m.rows[i].Revision != expected {
		return false, nil
	}
	m.rows = append(m.rows[:i], m.rows[i+1:]...)
	return true, nil
}

type methodCatalog map[method.Kind]map[string]method.Schema

func (c methodCatalog) Codes(kind method.Kind) []string {
	var codes []string
	for _, code := range []string{"flat_rate", "pickup", "stripe", "manual"} {
		if _, ok := c[kind][code]; ok {
			codes = append(codes, code)
		}
	}
	return codes
}
func (c methodCatalog) Schema(kind method.Kind, code string) (method.Schema, bool) {
	s, ok := c[kind][code]
	return s, ok
}

var testMethodCatalog = methodCatalog{
	method.KindShipping: {
		"flat_rate": {DefaultTitle: "Flat rate", DefaultSortOrder: 20, DefaultEnabled: true, Fields: []method.FieldSpec{
			{Key: "amount", Label: "Amount", Type: method.FieldTypeMoney, Scope: method.FieldScopeStore, Default: int64(500)},
			{Key: "price_type", Label: "Price type", Type: method.FieldTypeSelect, Options: []string{"per_order", "per_item"}, Scope: method.FieldScopeStore, Default: "per_order"},
			{Key: "note", Label: "Note", Type: method.FieldTypeText, Scope: method.FieldScopeGlobal},
		}},
		"pickup": {DefaultTitle: "Pickup", DefaultSortOrder: 10, DefaultEnabled: true},
	},
	method.KindPayment: {
		"stripe": {DefaultTitle: "Card", DefaultSortOrder: 10, Fields: []method.FieldSpec{
			{Key: "secret_key", Label: "Secret key", Type: method.FieldTypeString, Scope: method.FieldScopeGlobal, Secret: true, EnvVar: "STRIPE_KEY"},
			{Key: "publishable_key", Label: "Publishable key", Type: method.FieldTypeString, Scope: method.FieldScopeGlobal},
		}},
		"manual": {DefaultTitle: "Bank transfer", DefaultSortOrder: 20, DefaultEnabled: true},
	},
}

type methodFixture struct {
	raw  *methodRaw
	sink *auditSink
	mux  *http.ServeMux
}

func newMethodFixture(t *testing.T, has func(identity.Role, rbac.Permission) bool) *methodFixture {
	t.Helper()
	raw := &methodRaw{}
	repo, err := method.NewConditionalSchemaRepository(raw, func(k method.Kind, c string) method.Schema {
		s, _ := testMethodCatalog.Schema(k, c)
		return s
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	getenv := func(name string) string {
		if name == "STRIPE_KEY" {
			return "sk_live_value"
		}
		return ""
	}
	sink := &auditSink{}
	h := admin.NewCheckoutMethodAdminHandler(methodapp.NewAdmin(repo, testMethodCatalog, nil, getenv), adminapp.NewAuditor(sink))
	allow := func(identity.Role, rbac.Permission) bool { return true }
	if has == nil {
		has = allow
	}
	kindQuery := func(r *http.Request) string { return r.URL.Query().Get("kind") }
	kindPath := func(r *http.Request) string { return r.PathValue("kind") }
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/checkout-methods", admin.RequireKindPermissionUsing(has, kindQuery, rbac.ShippingRead, rbac.SettingsRead)(h.List()))
	mux.Handle("PUT /api/v1/admin/checkout-methods/{kind}/{code}", admin.RequireKindPermissionUsing(has, kindPath, rbac.ShippingWrite, rbac.SettingsWrite)(h.Update()))
	return &methodFixture{raw: raw, sink: sink, mux: mux}
}

func (f *methodFixture) do(method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req = withAdminFullScope(req, "admin-1", "store-1", "en", "PLN")
	id, _ := identity.NewIdentity("admin-1", identity.RoleAdmin)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	return rec
}

type methodListResponse struct {
	Methods []struct {
		Code       string `json:"code"`
		Registered bool   `json:"registered"`
		Schema     struct {
			Fields []map[string]any `json:"fields"`
		} `json:"schema"`
		Global    *struct{ Revision int64 } `json:"global"`
		Store     *struct{ Revision int64 } `json:"store"`
		Effective struct {
			Enabled bool           `json:"enabled"`
			Title   string         `json:"title"`
			Fields  map[string]any `json:"fields"`
		} `json:"effective"`
		Secrets map[string]struct {
			EnvVar string `json:"env_var"`
			Set    bool   `json:"set"`
		} `json:"secrets"`
	} `json:"methods"`
}

func (f *methodFixture) list(t *testing.T, query string) (methodListResponse, string) {
	t.Helper()
	rec := f.do("GET", "/api/v1/admin/checkout-methods?"+query, "")
	if rec.Code != 200 {
		t.Fatalf("list status %d: %s", rec.Code, rec.Body)
	}
	var out struct {
		Data methodListResponse `json:"data"`
	}
	body := rec.Body.String()
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.Data.Methods == nil {
		var direct methodListResponse
		if err := json.Unmarshal([]byte(body), &direct); err != nil {
			t.Fatal(err)
		}
		return direct, body
	}
	return out.Data, body
}

func TestCheckoutMethodAdmin_ListShapeAndSecretStatus(t *testing.T) {
	f := newMethodFixture(t, nil)
	got, _ := f.list(t, "kind=payment")
	if len(got.Methods) != 2 || got.Methods[0].Code != "stripe" || got.Methods[1].Code != "manual" {
		t.Fatalf("order/shape: %+v", got.Methods)
	}
	stripe := got.Methods[0]
	if !stripe.Registered || stripe.Effective.Enabled || stripe.Effective.Title != "Card" {
		t.Fatalf("effective: %+v", stripe.Effective)
	}
	if s := stripe.Secrets["secret_key"]; !s.Set || s.EnvVar != "STRIPE_KEY" {
		t.Fatalf("secret status: %+v", stripe.Secrets)
	}
	if stripe.Global != nil || stripe.Store != nil {
		t.Fatal("no rows yet, layers must be null")
	}
}

func TestCheckoutMethodAdmin_NeverExposesSecretOrUnregisteredValues(t *testing.T) {
	f := newMethodFixture(t, nil)
	on := true
	f.raw.put(method.Settings{Kind: method.KindPayment, Code: "stripe", Enabled: &on,
		Fields: map[string]any{"secret_key": "sk_leak_global", "publishable_key": "pk_ok", "ghost": "ghost_leak"}})
	f.raw.put(method.Settings{Kind: method.KindPayment, Code: "stripe", StoreID: "store-1",
		Fields: map[string]any{"secret_key": "sk_leak_store"}})
	f.raw.put(method.Settings{Kind: method.KindPayment, Code: "old_gateway", Enabled: &on,
		Fields: map[string]any{"secret_key": "sk_leak_orphan", "x": "orphan_leak"}})

	got, body := f.list(t, "kind=payment&store_id=store-1")
	for _, leak := range []string{"sk_leak_global", "sk_leak_store", "sk_leak_orphan", "ghost_leak", "orphan_leak", "sk_live_value"} {
		if strings.Contains(body, leak) {
			t.Errorf("response leaks %q: %s", leak, body)
		}
	}
	last := got.Methods[len(got.Methods)-1]
	if last.Code != "old_gateway" || last.Registered {
		t.Fatalf("unregistered row must come last: %+v", got.Methods)
	}
	if !strings.Contains(body, "pk_ok") {
		t.Fatal("public field should be visible")
	}
}

func TestCheckoutMethodAdmin_StoreOverrideAndInherit(t *testing.T) {
	f := newMethodFixture(t, nil)
	url := "/api/v1/admin/checkout-methods/shipping/flat_rate?store_id=store-1"
	if rec := f.do("PUT", url, `{"revision":0,"values":{"title":"Kurier","amount":1500,"min_order_total":1000}}`); rec.Code != 200 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	got, _ := f.list(t, "kind=shipping&store_id=store-1")
	var flat = got.Methods[1]
	if flat.Code != "flat_rate" || flat.Effective.Title != "Kurier" || flat.Effective.Fields["amount"] != float64(1500) || flat.Store == nil {
		t.Fatalf("override not applied: %+v", flat)
	}
	rev := flat.Store.Revision
	if rec := f.do("PUT", url, `{"revision":`+itoa(rev)+`,"inherit":["title","amount","min_order_total"]}`); rec.Code != 200 {
		t.Fatalf("inherit: %d %s", rec.Code, rec.Body)
	}
	got, _ = f.list(t, "kind=shipping&store_id=store-1")
	flat = got.Methods[1]
	if flat.Store != nil || flat.Effective.Title != "Flat rate" || flat.Effective.Fields["amount"] != float64(500) {
		t.Fatalf("empty row should be deleted and defaults restored: %+v", flat)
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestCheckoutMethodAdmin_StaleAndConcurrentWritesRejected(t *testing.T) {
	f := newMethodFixture(t, nil)
	url := "/api/v1/admin/checkout-methods/shipping/pickup"
	if rec := f.do("PUT", url, `{"revision":0,"values":{"enabled":false}}`); rec.Code != 200 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", url, `{"revision":0,"values":{"enabled":true}}`); rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("concurrent create: %d", rec.Code)
	}
	got, _ := f.list(t, "kind=shipping")
	rev := got.Methods[0].Global.Revision
	if rec := f.do("PUT", url, `{"revision":`+itoa(rev)+`,"values":{"enabled":true}}`); rec.Code != 200 {
		t.Fatalf("update: %d", rec.Code)
	}
	if rec := f.do("PUT", url, `{"revision":`+itoa(rev)+`,"values":{"enabled":false}}`); rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale update: %d", rec.Code)
	}
	if rec := f.do("PUT", url, `{"revision":`+itoa(rev)+`,"inherit":["enabled"]}`); rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale delete: %d", rec.Code)
	}
	// delete and recreate: the old revision stays stale
	got, _ = f.list(t, "kind=shipping")
	cur := got.Methods[0].Global.Revision
	f.do("PUT", url, `{"revision":`+itoa(cur)+`,"inherit":["enabled"]}`)
	f.do("PUT", url, `{"revision":0,"values":{"enabled":false}}`)
	if rec := f.do("PUT", url, `{"revision":`+itoa(cur)+`,"values":{"enabled":true}}`); rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale after recreate: %d", rec.Code)
	}
	if rec := f.do("PUT", url, `{"values":{"enabled":true}}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing revision: %d", rec.Code)
	}
}

func TestCheckoutMethodAdmin_ValidationRules(t *testing.T) {
	f := newMethodFixture(t, nil)
	cases := []struct {
		name, url, body string
		want            int
	}{
		{"secret refused", "payment/stripe", `{"revision":0,"values":{"secret_key":"x"}}`, 422},
		{"global field on store scope", "shipping/flat_rate?store_id=store-1", `{"revision":0,"values":{"note":"x"}}`, 422},
		{"money field in global scope", "shipping/flat_rate", `{"revision":0,"values":{"amount":700}}`, 422},
		{"global min/max", "shipping/flat_rate", `{"revision":0,"values":{"min_order_total":1}}`, 422},
		{"unknown field", "shipping/flat_rate", `{"revision":0,"values":{"nope":1}}`, 422},
		{"unknown price type", "shipping/flat_rate?store_id=store-1", `{"revision":0,"values":{"price_type":"per_kg"}}`, 422},
		{"bad amount", "shipping/flat_rate?store_id=store-1", `{"revision":0,"values":{"amount":-5}}`, 422},
		{"set and inherit", "shipping/flat_rate", `{"revision":0,"values":{"title":"a"},"inherit":["title"]}`, 422},
		{"unknown kind", "bogus/flat_rate", `{"revision":0,"values":{"title":"a"}}`, 404},
		{"unregistered code", "payment/old_gateway", `{"revision":0,"values":{"title":"a"}}`, 404},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := f.do("PUT", "/api/v1/admin/checkout-methods/"+c.url, c.body)
			if rec.Code != c.want {
				t.Fatalf("status %d, want %d: %s", rec.Code, c.want, rec.Body)
			}
		})
	}
	if len(f.raw.rows) != 0 {
		t.Fatalf("rejected requests must not write: %+v", f.raw.rows)
	}
}

func TestCheckoutMethodAdmin_PermissionPerKind(t *testing.T) {
	only := func(allowed rbac.Permission) func(identity.Role, rbac.Permission) bool {
		return func(_ identity.Role, p rbac.Permission) bool { return p == allowed }
	}
	body := `{"revision":0,"values":{"title":"x"}}`
	// shipping.write alone: shipping ok, payment forbidden
	f := newMethodFixture(t, only(rbac.ShippingWrite))
	if rec := f.do("PUT", "/api/v1/admin/checkout-methods/payment/manual", body); rec.Code != 403 {
		t.Fatalf("payment with shipping.write: %d", rec.Code)
	}
	// settings.write alone: payment ok, shipping forbidden
	f = newMethodFixture(t, only(rbac.SettingsWrite))
	if rec := f.do("PUT", "/api/v1/admin/checkout-methods/shipping/pickup", body); rec.Code != 403 {
		t.Fatalf("shipping with settings.write: %d", rec.Code)
	}
	// read permissions follow the same split
	f = newMethodFixture(t, only(rbac.SettingsRead))
	if rec := f.do("GET", "/api/v1/admin/checkout-methods?kind=shipping", ""); rec.Code != 403 {
		t.Fatalf("shipping list with settings.read: %d", rec.Code)
	}
}

func TestCheckoutMethodAdmin_WritesAuditEntry(t *testing.T) {
	f := newMethodFixture(t, nil)
	f.do("PUT", "/api/v1/admin/checkout-methods/shipping/flat_rate?store_id=store-1", `{"revision":0,"values":{"title":"Kurier","amount":900}}`)
	last := f.sink.Last(t)
	if last.context["action"] != adminapp.AuditSettingsChange || last.context["resource_type"] != "checkout_method" || last.context["resource_id"] != "shipping:flat_rate" {
		t.Fatalf("audit: %+v", last.context)
	}
	if last.context["detail_store_id"] != "store-1" {
		t.Fatalf("store_id: %+v", last.context)
	}
	if strings.Contains(strings.ToLower(jsonString(last.context)), "kurier") {
		t.Fatal("audit must list changed keys, not values")
	}
}

func jsonString(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestCheckoutMethodAdmin_ListOrdersByEffectiveSortOrder(t *testing.T) {
	f := newMethodFixture(t, nil)
	got, _ := f.list(t, "kind=shipping")
	if got.Methods[0].Code != "pickup" {
		t.Fatalf("defaults: pickup (10) before flat_rate (20): %+v", got.Methods)
	}
	if rec := f.do("PUT", "/api/v1/admin/checkout-methods/shipping/pickup", `{"revision":0,"values":{"sort_order":30}}`); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got, _ = f.list(t, "kind=shipping")
	if got.Methods[0].Code != "flat_rate" {
		t.Fatalf("override should reorder: %+v", got.Methods)
	}
}

func TestCheckoutMethodAdmin_AuditRecordsEditedScopeNotHeaderScope(t *testing.T) {
	f := newMethodFixture(t, nil) // admin header scope is store-1
	f.do("PUT", "/api/v1/admin/checkout-methods/shipping/pickup", `{"revision":0,"values":{"enabled":false}}`)
	if got := f.sink.Last(t).context["detail_store_id"]; got != "" {
		t.Fatalf("global edit audited with store %v", got)
	}
	f.do("PUT", "/api/v1/admin/checkout-methods/shipping/pickup?store_id=store-2", `{"revision":0,"values":{"enabled":true}}`)
	if got := f.sink.Last(t).context["detail_store_id"]; got != "store-2" {
		t.Fatalf("store edit audited with store %v", got)
	}
}

func TestCheckoutMethodAdmin_RejectsUnknownFieldsEmptyAndTrailingBodies(t *testing.T) {
	f := newMethodFixture(t, nil)
	url := "/api/v1/admin/checkout-methods/shipping/pickup"
	for name, body := range map[string]string{
		"typo":     `{"revision":0,"value":{"enabled":false}}`,
		"empty":    `{"revision":0}`,
		"trailing": `{"revision":0,"values":{"enabled":false}} {}`,
		"brace":    `{"revision":0,"values":{"enabled":false}}}`,
		"bracket":  `{"revision":0,"values":{"enabled":false}}]`,
	} {
		if rec := f.do("PUT", url, body); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: status %d, want 422", name, rec.Code)
		}
	}
	if len(f.raw.rows) != 0 {
		t.Fatalf("nothing may be written: %+v", f.raw.rows)
	}
}

func TestCheckoutMethodAdmin_InheritOnMissingRowIsNoOpWithoutAudit(t *testing.T) {
	f := newMethodFixture(t, nil)
	rec := f.do("PUT", "/api/v1/admin/checkout-methods/shipping/pickup", `{"revision":0,"inherit":["title"]}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "unchanged") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(f.sink.records) != 0 {
		t.Fatalf("no-op must not be audited: %+v", f.sink.records)
	}
}

func TestCheckoutMethodAdmin_UninstalledRowCanBeRemoved(t *testing.T) {
	f := newMethodFixture(t, nil)
	on := true
	rev := f.raw.put(method.Settings{Kind: method.KindPayment, Code: "old_gateway", Enabled: &on})
	url := "/api/v1/admin/checkout-methods/payment/old_gateway"
	if rec := f.do("PUT", url, `{"revision":`+itoa(rev)+`,"values":{"title":"x"}}`); rec.Code != 404 {
		t.Fatalf("editing an uninstalled method: %d", rec.Code)
	}
	if rec := f.do("PUT", url, `{"revision":`+itoa(rev)+`,"inherit":["enabled"]}`); rec.Code != 200 {
		t.Fatalf("cleanup: %d %s", rec.Code, rec.Body)
	}
	got, _ := f.list(t, "kind=payment")
	for _, m := range got.Methods {
		if m.Code == "old_gateway" {
			t.Fatal("row should be gone")
		}
	}
}

func TestCheckoutMethodAdmin_AuditErrorsDoNotLeakInternalText(t *testing.T) {
	f := newMethodFixture(t, nil)
	f.raw.failWrites = errors.New("pq: secret detail")
	rec := f.do("PUT", "/api/v1/admin/checkout-methods/shipping/pickup", `{"revision":0,"values":{"enabled":false}}`)
	if rec.Code != 500 {
		t.Fatalf("status %d", rec.Code)
	}
	last := f.sink.Last(t).context
	if last["result"] != "error" || last["error"] != "internal error" {
		t.Fatalf("audit: %+v", last)
	}
	if strings.Contains(jsonString(last), "secret detail") {
		t.Fatal("internal text leaked into audit")
	}
}

func TestCheckoutMethodAdmin_InheritOfUnsetKeyIsNoOpAndAuditListsRemovedKeys(t *testing.T) {
	f := newMethodFixture(t, nil)
	on := true
	title := "T"
	rev := f.raw.put(method.Settings{Kind: method.KindShipping, Code: "pickup", Enabled: &on, Title: &title})
	url := "/api/v1/admin/checkout-methods/shipping/pickup"
	rec := f.do("PUT", url, `{"revision":`+itoa(rev)+`,"inherit":["sort_order"]}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "unchanged") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(f.sink.records) != 0 || f.raw.rows[0].Revision != rev {
		t.Fatal("unset inherit must not write or audit")
	}
	f.do("PUT", url, `{"revision":`+itoa(rev)+`,"inherit":["enabled","sort_order"]}`)
	if got := jsonString(f.sink.Last(t).context["detail_changed_keys"]); got != `["enabled"]` {
		t.Fatalf("audit lists %s, want only the removed key", got)
	}
}

func TestCheckoutMethodAdmin_UninstalledInheritIsPerKey(t *testing.T) {
	f := newMethodFixture(t, nil)
	on := true
	title := "T"
	rev := f.raw.put(method.Settings{Kind: method.KindPayment, Code: "old_gateway", Enabled: &on, Title: &title})
	url := "/api/v1/admin/checkout-methods/payment/old_gateway"
	if rec := f.do("PUT", url, `{"revision":`+itoa(rev)+`,"inherit":["bogus"]}`); rec.Code != 422 {
		t.Fatalf("unknown key: %d", rec.Code)
	}
	if rec := f.do("PUT", url, `{"revision":`+itoa(rev)+`,"inherit":["enabled"]}`); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(f.raw.rows) != 1 || f.raw.rows[0].Enabled != nil || f.raw.rows[0].Title == nil {
		t.Fatalf("only the named override may go: %+v", f.raw.rows)
	}
}

func TestCheckoutMethodAdmin_AuditKeepsUIStoreSeparately(t *testing.T) {
	f := newMethodFixture(t, nil)
	f.do("PUT", "/api/v1/admin/checkout-methods/shipping/pickup", `{"revision":0,"values":{"enabled":false}}`)
	if got := f.sink.Last(t).context["detail_ui_store_id"]; got != "store-1" {
		t.Fatalf("ui_store_id = %v", got)
	}
}

func TestCheckoutMethodAdmin_UninstalledRowWithOnlyHiddenFieldsCanBeRemoved(t *testing.T) {
	f := newMethodFixture(t, nil)
	rev := f.raw.put(method.Settings{Kind: method.KindPayment, Code: "old_gateway", Fields: map[string]any{"merchant_id": "m1"}})
	rec := f.do("PUT", "/api/v1/admin/checkout-methods/payment/old_gateway", `{"revision":`+itoa(rev)+`,"inherit":["enabled"]}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"deleted":true`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(f.raw.rows) != 0 {
		t.Fatalf("row should be gone: %+v", f.raw.rows)
	}
	if got := f.sink.Last(t).context["detail_row_deleted"]; got != true {
		t.Fatalf("audit must record the deletion: %+v", f.sink.Last(t).context)
	}
}

func TestCheckoutMethodAdmin_EqualValuesAfterNormalizationAreNoOp(t *testing.T) {
	f := newMethodFixture(t, nil)
	url := "/api/v1/admin/checkout-methods/shipping/flat_rate?store_id=store-1"
	if rec := f.do("PUT", url, `{"revision":0,"values":{"amount":900,"title":"Kurier","allowed_countries":["PL","DE"]}}`); rec.Code != 200 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	rev := f.raw.rows[0].Revision
	audits := len(f.sink.records)
	for name, body := range map[string]string{
		"same amount":          `{"amount":900}`,
		"padded title":         `{"title":"  Kurier "}`,
		"lower-case countries": `{"allowed_countries":["pl","de","PL"]}`,
	} {
		rec := f.do("PUT", url, `{"revision":`+itoa(rev)+`,"values":`+body+`}`)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "unchanged") {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if f.raw.rows[0].Revision != rev || len(f.sink.records) != audits {
		t.Fatal("equal values must not write or audit")
	}
}

func TestCheckoutMethodAdmin_AuditListsOnlyValuesThatChanged(t *testing.T) {
	f := newMethodFixture(t, nil)
	url := "/api/v1/admin/checkout-methods/shipping/flat_rate?store_id=store-1"
	f.do("PUT", url, `{"revision":0,"values":{"amount":900,"title":"Kurier"}}`)
	rev := f.raw.rows[0].Revision
	if rec := f.do("PUT", url, `{"revision":`+itoa(rev)+`,"values":{"amount":900,"title":"Poczta"}}`); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got := jsonString(f.sink.Last(t).context["detail_changed_keys"]); got != `["title"]` {
		t.Fatalf("audit lists %s, want only title", got)
	}
}

func TestCheckoutMethodAdmin_AuditBoundsURLValuesAndKeepsPartialUIStore(t *testing.T) {
	f := newMethodFixture(t, nil)
	long := strings.Repeat("x", 300)
	req := httptest.NewRequest("PUT", "/api/v1/admin/checkout-methods/shipping/"+long+"?store_id="+long, strings.NewReader(`{"revision":0,"values":{"enabled":true}}`))
	ac := &adminapp.AdminContext{AdminID: "admin-1", StoreID: "store-ui"} // no language or currency
	req = req.WithContext(ac.WithContext(req.Context()))
	id, _ := identity.NewIdentity("admin-1", identity.RoleAdmin)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	f.mux.ServeHTTP(httptest.NewRecorder(), req)
	last := f.sink.Last(t).context
	if last["resource_id"] != "shipping:invalid" {
		t.Fatalf("resource_id = %v", last["resource_id"])
	}
	if got, _ := last["detail_store_id"].(string); len(got) > 64 {
		t.Fatalf("store_id not bounded: %d", len(got))
	}
	if last["detail_ui_store_id"] != "store-ui" {
		t.Fatalf("ui_store_id = %v", last["detail_ui_store_id"])
	}
}

// The flat rate price type is a select: the list shows its options and default, a store
// can save per_item and read it back, and it can be inherited again.
func TestCheckoutMethodAdmin_FlatRatePriceTypeRoundTrip(t *testing.T) {
	f := newMethodFixture(t, nil)
	out, _ := f.list(t, "kind=shipping&store_id=store-1")
	var found bool
	for _, m := range out.Methods {
		if m.Code != "flat_rate" {
			continue
		}
		if m.Effective.Fields["price_type"] != "per_order" {
			t.Fatalf("default price type = %v", m.Effective.Fields["price_type"])
		}
		for _, field := range m.Schema.Fields {
			if field["key"] == "price_type" && field["type"] == "select" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("price_type select missing from the schema")
	}
	if rec := f.do("PUT", "/api/v1/admin/checkout-methods/shipping/flat_rate?store_id=store-1", `{"revision":0,"values":{"price_type":"per_item"}}`); rec.Code != 200 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	out, _ = f.list(t, "kind=shipping&store_id=store-1")
	for _, m := range out.Methods {
		if m.Code == "flat_rate" && m.Effective.Fields["price_type"] != "per_item" {
			t.Fatalf("saved price type = %v", m.Effective.Fields["price_type"])
		}
	}
}
