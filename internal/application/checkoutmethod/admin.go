package checkoutmethod

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	method "github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// Catalog lists the registered methods and their schemas for admin screens.
type Catalog interface {
	// Codes returns registered codes in registration order.
	Codes(kind method.Kind) []string
	Schema(kind method.Kind, code string) (method.Schema, bool)
}

// RegistryCatalog adapts the frozen shipping and payment registries.
type RegistryCatalog struct {
	Shipping *shipping.ProviderRegistry
	Payments *payment.ProviderRegistry
}

func (c RegistryCatalog) Codes(kind method.Kind) []string {
	var codes []string
	switch kind {
	case method.KindShipping:
		for _, p := range c.Shipping.Providers() {
			codes = append(codes, string(p.Method()))
		}
	case method.KindPayment:
		for _, m := range c.Payments.Methods() {
			codes = append(codes, string(m))
		}
	}
	return codes
}

func (c RegistryCatalog) Schema(kind method.Kind, code string) (method.Schema, bool) {
	switch kind {
	case method.KindShipping:
		return c.Shipping.Schema(shipping.ShippingMethod(code))
	case method.KindPayment:
		return c.Payments.Schema(payment.PaymentMethod(code))
	}
	return method.Schema{}, false
}

// AdminRepository is the schema-aware settings repository with conditional writes.
type AdminRepository interface {
	method.Repository
	method.ConditionalRepository
}

// Admin lists and edits checkout method settings for the admin API.
type Admin struct {
	repo    AdminRepository
	catalog Catalog
	stores  store.StoreRepository
	getenv  func(string) string
}

// NewAdmin builds the service. stores may be nil, which skips the store existence check.
func NewAdmin(repo AdminRepository, catalog Catalog, stores store.StoreRepository, getenv func(string) string) *Admin {
	if repo == nil || catalog == nil || getenv == nil {
		panic("checkoutmethod: admin requires repository, catalog and getenv")
	}
	return &Admin{repo: repo, catalog: catalog, stores: stores, getenv: getenv}
}

// SecretStatus reports whether a secret field's environment variable is set.
type SecretStatus struct {
	EnvVar string
	Set    bool
}

// MethodView is one row of the admin method list.
type MethodView struct {
	Code       string
	Kind       method.Kind
	Registered bool
	Schema     method.Schema
	Global     *method.Settings
	Store      *method.Settings
	Effective  method.Effective
	Secrets    map[string]SecretStatus
}

func (a *Admin) checkStore(ctx context.Context, storeID string) error {
	if storeID == "" || a.stores == nil {
		return nil
	}
	st, err := a.stores.FindByID(ctx, storeID)
	if err != nil {
		return err
	}
	if st == nil {
		return apperror.NotFound("store not found")
	}
	return nil
}

// List returns registered methods first (effective sort order, then code), then
// rows whose method is no longer installed.
func (a *Admin) List(ctx context.Context, kind method.Kind, storeID string) ([]MethodView, error) {
	if !kind.IsValid() {
		return nil, apperror.Validation("kind must be shipping or payment")
	}
	if err := a.checkStore(ctx, storeID); err != nil {
		return nil, err
	}
	rows, err := a.repo.ListForStore(ctx, kind, storeID)
	if err != nil {
		return nil, err
	}
	globals := map[string]*method.Settings{}
	stores := map[string]*method.Settings{}
	for i := range rows {
		row := rows[i]
		switch {
		case row.StoreID == "":
			globals[row.Code] = &row
		case row.StoreID == storeID:
			stores[row.Code] = &row
		}
	}

	registered := a.catalog.Codes(kind)
	var views, orphans []MethodView
	for _, code := range registered {
		schema, _ := a.catalog.Schema(kind, code)
		views = append(views, a.view(kind, code, true, schema, globals[code], stores[code]))
	}
	slices.SortStableFunc(views, func(x, y MethodView) int {
		if c := cmp.Compare(x.Effective.SortOrder, y.Effective.SortOrder); c != 0 {
			return c
		}
		return strings.Compare(x.Code, y.Code)
	})
	known := map[string]struct{}{}
	for _, code := range registered {
		known[code] = struct{}{}
	}
	codes := map[string]struct{}{}
	for code := range globals {
		codes[code] = struct{}{}
	}
	for code := range stores {
		codes[code] = struct{}{}
	}
	for _, code := range slices.Sorted(maps.Keys(codes)) {
		if _, ok := known[code]; !ok {
			orphans = append(orphans, a.view(kind, code, false, method.Schema{}, globals[code], stores[code]))
		}
	}
	return append(views, orphans...), nil
}

func (a *Admin) view(kind method.Kind, code string, registered bool, schema method.Schema, global, st *method.Settings) MethodView {
	v := MethodView{
		Code: code, Kind: kind, Registered: registered,
		Schema: schema, Global: global, Store: st,
		Effective: method.Resolve(schema, global, st),
		Secrets:   map[string]SecretStatus{},
	}
	for _, f := range schema.Fields {
		if f.Secret {
			v.Secrets[f.Key] = SecretStatus{EnvVar: f.EnvVar, Set: strings.TrimSpace(a.getenv(f.EnvVar)) != ""}
		}
	}
	return v
}

// UpdateInput is a scoped edit. ExpectedRevision is the revision of the row the
// caller read; 0 means the row must not exist yet.
type UpdateInput struct {
	Kind             method.Kind
	Code             string
	StoreID          string
	Values           map[string]any
	Inherit          []string
	ExpectedRevision int64
}

// UpdateResult carries the new revision, or Deleted when the row became empty.
type UpdateResult struct {
	Revision int64
	Deleted  bool
	NoOp     bool // Nothing was written or deleted.
	Changed  []string
}

var commonKeys = []string{"enabled", "title", "sort_order", "allowed_countries", "min_order_total", "max_order_total"}

// Update applies values and inherits to one scope row and saves it conditionally.
func (a *Admin) Update(ctx context.Context, in UpdateInput) (UpdateResult, error) {
	if !in.Kind.IsValid() {
		return UpdateResult{}, apperror.NotFound("unknown checkout method kind")
	}
	schema, installed := a.catalog.Schema(in.Kind, in.Code)
	if !installed && (len(in.Values) > 0 || len(in.Inherit) == 0) {
		// A method that is no longer installed can only be cleaned up with inherit.
		return UpdateResult{}, apperror.NotFound("checkout method is not installed")
	}
	if len(in.Values) == 0 && len(in.Inherit) == 0 {
		return UpdateResult{}, apperror.Validation("nothing to change: send values or inherit")
	}
	if in.ExpectedRevision < 0 {
		return UpdateResult{}, apperror.Validation("revision cannot be negative")
	}
	if err := a.checkStore(ctx, in.StoreID); err != nil {
		return UpdateResult{}, err
	}
	current, err := a.repo.Get(ctx, in.Kind, in.Code, in.StoreID)
	if err != nil {
		return UpdateResult{}, err
	}
	if (current == nil) != (in.ExpectedRevision == 0) || (current != nil && current.Revision != in.ExpectedRevision) {
		return UpdateResult{}, apperror.PreconditionFailed("checkout method settings changed; reload and retry")
	}

	next := method.Settings{Kind: in.Kind, Code: in.Code, StoreID: in.StoreID, Fields: map[string]any{}}
	if current != nil {
		next = *current
		next.Fields = maps.Clone(current.Fields)
		if next.Fields == nil {
			next.Fields = map[string]any{}
		}
	}

	inherit := map[string]struct{}{}
	for _, key := range in.Inherit {
		if err := a.checkKey(schema, in.StoreID, key, true); err != nil {
			return UpdateResult{}, err
		}
		if _, dup := inherit[key]; dup {
			return UpdateResult{}, apperror.Validation(fmt.Sprintf("duplicate inherit key %q", key))
		}
		inherit[key] = struct{}{}
		clearKey(&next, key)
	}
	for _, key := range slices.Sorted(maps.Keys(in.Values)) {
		if _, both := inherit[key]; both {
			return UpdateResult{}, apperror.Validation(fmt.Sprintf("%q cannot be both set and inherited", key))
		}
		if err := a.checkKey(schema, in.StoreID, key, false); err != nil {
			return UpdateResult{}, err
		}
		if in.Values[key] == nil {
			return UpdateResult{}, apperror.Validation(fmt.Sprintf("%q is null; use inherit to remove an override", key))
		}
		if err := setKey(&next, key, in.Values[key]); err != nil {
			return UpdateResult{}, err
		}
	}

	// Canonicalize as the save would (trimmed title, upper-case countries,
	// int64 amounts), so equal values compare equal to the stored row.
	if err := next.Normalize(); err != nil {
		return UpdateResult{}, err
	}
	if next.Fields, err = schema.NormalizeFields(&next); err != nil {
		return UpdateResult{}, err
	}
	changed := changedKeys(current, next)

	if isEmpty(next) {
		if current == nil {
			return UpdateResult{NoOp: true}, nil
		}
		// current is the schema-filtered row: it can look empty while the stored row
		// still holds values the schema hides (e.g. an uninstalled method's fields).
		// Delete it anyway so such rows can be cleaned up.
		if err := a.repo.DeleteIf(ctx, in.Kind, in.Code, in.StoreID, in.ExpectedRevision); err != nil {
			return UpdateResult{}, err
		}
		return UpdateResult{Deleted: true, Changed: changed}, nil
	}
	if len(changed) == 0 {
		return UpdateResult{NoOp: true}, nil
	}
	next.UpdatedAt = time.Time{}
	revision, err := a.repo.UpsertIf(ctx, next, in.ExpectedRevision)
	if err != nil {
		return UpdateResult{}, err
	}
	return UpdateResult{Revision: revision, Changed: changed}, nil
}

// checkKey validates that key may be edited at this scope.
func (a *Admin) checkKey(schema method.Schema, storeID, key string, inheriting bool) error {
	if slices.Contains(commonKeys, key) {
		if storeID == "" && (key == "min_order_total" || key == "max_order_total") {
			return apperror.Validation("order total limits can only be set in a store")
		}
		return nil
	}
	field, ok := schema.Field(key)
	if !ok {
		return apperror.Validation(fmt.Sprintf("unknown setting %q", key))
	}
	if field.Secret {
		return apperror.Validation(fmt.Sprintf("%q is a secret and is configured in the environment", key))
	}
	if storeID != "" && field.Scope != method.FieldScopeStore {
		return apperror.Validation(fmt.Sprintf("%q is set in the default scope", key))
	}
	if storeID == "" && field.Type == method.FieldTypeMoney && !inheriting {
		return apperror.Validation(fmt.Sprintf("%q is an amount in the store currency; set it in a store", key))
	}
	return nil
}

func clearKey(s *method.Settings, key string) {
	switch key {
	case "enabled":
		s.Enabled = nil
	case "title":
		s.Title = nil
	case "sort_order":
		s.SortOrder = nil
	case "allowed_countries":
		s.AllowedCountries = nil
	case "min_order_total":
		s.MinOrderTotal = nil
	case "max_order_total":
		s.MaxOrderTotal = nil
	default:
		delete(s.Fields, key)
	}
}

func setKey(s *method.Settings, key string, value any) error {
	bad := func() error { return apperror.Validation(fmt.Sprintf("invalid value for %q", key)) }
	switch key {
	case "enabled":
		b, ok := value.(bool)
		if !ok {
			return bad()
		}
		s.Enabled = &b
	case "title":
		str, ok := value.(string)
		if !ok {
			return bad()
		}
		s.Title = &str
	case "sort_order":
		n, ok := wholeNumber(value)
		if !ok || n < -1<<31 || n > 1<<31-1 {
			return bad()
		}
		v := int(n)
		s.SortOrder = &v
	case "allowed_countries":
		list, ok := value.([]any)
		if !ok {
			return bad()
		}
		countries := make([]string, 0, len(list))
		for _, item := range list {
			str, ok := item.(string)
			if !ok {
				return bad()
			}
			countries = append(countries, str)
		}
		s.AllowedCountries = &countries
	case "min_order_total", "max_order_total":
		n, ok := wholeNumber(value)
		if !ok || n < 0 {
			return bad()
		}
		if key == "min_order_total" {
			s.MinOrderTotal = &n
		} else {
			s.MaxOrderTotal = &n
		}
	default:
		// Custom fields are validated by the schema repository on save.
		s.Fields[key] = value
	}
	return nil
}

func wholeNumber(value any) (int64, bool) {
	switch n := value.(type) {
	case json.Number:
		v, err := n.Int64()
		return v, err == nil
	case int:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		if n == float64(int64(n)) {
			return int64(n), true
		}
	}
	return 0, false
}

// changedKeys lists the keys whose override differs between current and next.
// Both must be canonical; a missing row has no overrides.
func changedKeys(current *method.Settings, next method.Settings) []string {
	var cur method.Settings
	if current != nil {
		cur = *current
	}
	var changed []string
	add := func(key string, differs bool) {
		if differs {
			changed = append(changed, key)
		}
	}
	add("enabled", !samePtr(cur.Enabled, next.Enabled))
	add("title", !samePtr(cur.Title, next.Title))
	add("sort_order", !samePtr(cur.SortOrder, next.SortOrder))
	add("allowed_countries", (cur.AllowedCountries == nil) != (next.AllowedCountries == nil) ||
		(cur.AllowedCountries != nil && !slices.Equal(*cur.AllowedCountries, *next.AllowedCountries)))
	add("min_order_total", !samePtr(cur.MinOrderTotal, next.MinOrderTotal))
	add("max_order_total", !samePtr(cur.MaxOrderTotal, next.MaxOrderTotal))
	keys := map[string]struct{}{}
	for key := range cur.Fields {
		keys[key] = struct{}{}
	}
	for key := range next.Fields {
		keys[key] = struct{}{}
	}
	for key := range keys {
		before, hadBefore := cur.Fields[key]
		after, hasAfter := next.Fields[key]
		// Canonical field values are scalars (string, bool, int64), so == is safe.
		add(key, hadBefore != hasAfter || before != after)
	}
	slices.Sort(changed)
	return changed
}

func samePtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func isEmpty(s method.Settings) bool {
	return s.Enabled == nil && s.Title == nil && s.SortOrder == nil && s.AllowedCountries == nil &&
		s.MinOrderTotal == nil && s.MaxOrderTotal == nil && len(s.Fields) == 0
}
