package checkoutmethod

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	method "github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// Query describes what is known about the checkout destination and amount.
type Query struct {
	StoreID       string
	StoreCurrency string
	Country       string // Empty is permitted for quote previews without a destination.
	Currency      string
	Total         *shared.Money
}

func QueryFromContext(ctx context.Context, country, currency string, total *shared.Money) Query {
	q := Query{Country: country, Currency: currency, Total: total}
	if st := store.FromContext(ctx); st != nil {
		q.StoreID = st.ID
		q.StoreCurrency = st.Currency
	}
	return q
}

type ShippingOption struct {
	Code      shipping.ShippingMethod
	Title     string
	SortOrder int
	Provider  shipping.Provider
	Fields    map[string]any
}

// Quote prices this option with its effective fields and merchant-facing title.
func (o ShippingOption) Quote(ctx context.Context, req shipping.QuoteRequest) (shipping.ShippingRate, error) {
	req.Fields = o.Fields
	rate, err := o.Provider.CalculateRate(ctx, req)
	if err != nil {
		return shipping.ShippingRate{}, err
	}
	if rate.Cost.Currency() != req.Currency {
		return shipping.ShippingRate{}, fmt.Errorf("rate currency %q does not match checkout currency %q", rate.Cost.Currency(), req.Currency)
	}
	if rate.Cost.IsNegative() {
		return shipping.ShippingRate{}, fmt.Errorf("rate cost must be non-negative")
	}
	if o.Title != "" {
		rate.Label = o.Title
	}
	return rate, nil
}

type zoneLister interface {
	ListZones(context.Context) ([]shipping.Zone, error)
}

type Availability struct {
	shipping         *shipping.ProviderRegistry
	payments         *payment.ProviderRegistry
	repository       method.Repository
	zones            zoneLister
	log              logger.Logger
	reportedSettings sync.Map // warning and scope -> newest reported settings revision
}

// NewAvailability uses schema defaults when repository is nil. A nil zone
// lister leaves sell-to validation to the caller.
func NewAvailability(registry *shipping.ProviderRegistry, repository method.Repository, zones zoneLister) *Availability {
	if registry == nil || registry.Len() == 0 {
		panic("checkout: shipping registry must not be empty")
	}
	return &Availability{shipping: registry, repository: repository, zones: zones}
}

// WithPayments binds the frozen payment registry to the same settings service.
func (a *Availability) WithPayments(registry *payment.ProviderRegistry) *Availability {
	a.payments = registry
	return a
}

func (a *Availability) WithLogger(log logger.Logger) *Availability {
	a.log = log
	return a
}

func (a *Availability) Shipping(ctx context.Context, q Query) ([]ShippingOption, error) {
	options, _, err := a.shippingOptions(ctx, q, "")
	return options, err
}

// SelectShipping quotes the requested option or the first option that can quote.
func (a *Availability) SelectShipping(ctx context.Context, q Query, requested string, req shipping.QuoteRequest) (ShippingOption, shipping.ShippingRate, error) {
	options, belowOrAboveLimit, err := a.shippingOptions(ctx, q, requested)
	if err != nil {
		return ShippingOption{}, shipping.ShippingRate{}, err
	}
	if belowOrAboveLimit {
		message := "No shipping method is available for this order total. Review your cart or choose a different address."
		if requested != "" {
			message = "Your order total is outside the limits for the selected shipping method. Choose another method or review your cart."
		}
		return ShippingOption{}, shipping.ShippingRate{}, selectionError(message)
	}
	var quoteErr error
	for _, option := range options {
		if requested != "" && string(option.Code) != requested {
			continue
		}
		rate, err := a.Quote(ctx, q, option, req)
		if err == nil {
			return option, rate, nil
		}
		if !errors.Is(err, shipping.ErrNoRate) {
			quoteErr = err
		}
	}
	if quoteErr != nil && requested == "" {
		return ShippingOption{}, shipping.ShippingRate{}, fmt.Errorf("quote_shipping: calculate rate: %w", quoteErr)
	}
	message := "No shipping method is available for this order."
	if requested != "" {
		message = "The selected shipping method is unavailable. Choose another method."
	}
	return ShippingOption{}, shipping.ShippingRate{}, selectionError(message)
}

type shippingSelectionError struct{ cause *apperror.Error }

func (e *shippingSelectionError) Error() string { return e.cause.Error() }
func (e *shippingSelectionError) Unwrap() error { return e.cause }

func selectionError(message string) error {
	return &shippingSelectionError{cause: apperror.Validation(message)}
}

func IsShippingSelectionError(err error) bool {
	var selection *shippingSelectionError
	return errors.As(err, &selection)
}

// Quote logs quote errors consistently for checkout and both preview surfaces.
func (a *Availability) Quote(ctx context.Context, q Query, option ShippingOption, req shipping.QuoteRequest) (shipping.ShippingRate, error) {
	// One place fills the destination and subtotal for every caller (checkout,
	// storefront preview, rate endpoint), so a plugin sees the same facts everywhere.
	// The query is the source of truth, so caller-set Country/Subtotal fields are
	// overwritten; a caller with better data must put it in the Query instead.
	req.Country = normalizeCountry(q.Country)
	req.SubtotalMinor, req.SubtotalKnown = 0, false
	if q.Total != nil {
		if q.Total.Currency() == req.Currency {
			req.SubtotalMinor, req.SubtotalKnown = q.Total.Amount(), true
		} else if a.log != nil {
			logger.WithContext(a.log, ctx).Warn("checkout_method.quote_currency_mismatch", map[string]interface{}{
				"code": option.Code, "total_currency": q.Total.Currency(), "request_currency": req.Currency,
			})
		}
	}
	rate, err := option.Quote(ctx, req)
	// ErrNoRate is "this method does not apply to the cart" (PR-2011), not a failure:
	// the option is dropped without a warning.
	if err != nil && !errors.Is(err, shipping.ErrNoRate) && a.log != nil {
		logger.WithContext(a.log, ctx).Warn("checkout_method.quote_failed", map[string]interface{}{
			"kind": method.KindShipping, "code": option.Code, "store_id": q.StoreID, "error": err.Error(),
		})
	}
	return rate, err
}

func (a *Availability) shippingOptions(ctx context.Context, q Query, requested string) ([]ShippingOption, bool, error) {
	country, allowed, err := a.destination(ctx, q.Country)
	if err != nil || !allowed {
		return nil, false, err
	}

	rows, err := a.settings(ctx, method.KindShipping, q.StoreID)
	if err != nil {
		return nil, false, err
	}
	var options []ShippingOption
	limitExcluded := false
	for _, provider := range a.shipping.Providers() {
		code := provider.Method()
		schema, _ := a.shipping.Schema(code)
		layers := rows[string(code)]
		effective := a.resolve(ctx, method.KindShipping, schema, layers, q)
		if !effective.Enabled || !allowsCountry(effective, country) {
			continue
		}
		if !allowsTotal(effective, q) {
			if requested == "" || requested == string(code) {
				limitExcluded = true
			}
			continue
		}
		options = append(options, ShippingOption{Code: code, Title: effective.Title, SortOrder: effective.SortOrder, Provider: provider, Fields: effective.Fields})
	}
	slices.SortFunc(options, func(a, b ShippingOption) int {
		if compared := cmp.Compare(a.SortOrder, b.SortOrder); compared != 0 {
			return compared
		}
		return cmp.Compare(a.Code, b.Code)
	})
	return options, limitExcluded && (requested != "" || len(options) == 0), nil
}

func (a *Availability) destination(ctx context.Context, raw string) (string, bool, error) {
	country := strings.TrimSpace(raw)
	if country != "" {
		var err error
		country, err = order.ValidateDestinationCountry(country)
		if err != nil {
			return "", false, apperror.Validation("country must be a 2-letter ISO code")
		}
		if a.zones != nil {
			zones, err := LoadZones(ctx, a.zones)
			if err != nil {
				return "", false, apperror.Wrap(apperror.CodeInternal, "could not load shipping zones", err)
			}
			if !shipping.SellsTo(zones, country) {
				return "", false, nil
			}
		}
	}

	return country, true, nil
}

func (a *Availability) resolve(ctx context.Context, kind method.Kind, schema method.Schema, layers settingsLayers, q Query) method.Effective {
	global := withoutMoneyOverrides(schema, layers.global)
	if global != layers.global {
		a.warnSettings(ctx, kind, "checkout_method.global_money_ignored", layers.global)
	}
	stored := layers.store
	if q.StoreCurrency == "" || q.Currency != q.StoreCurrency {
		stored = withoutMoneyOverrides(schema, stored)
	}
	effective := method.Resolve(schema, global, stored)
	if effective.InvalidOrderLimits {
		a.warnSettings(ctx, kind, "checkout_method.invalid_order_limits", layers.store)
	}
	return effective
}

type settingsLayers struct{ global, store *method.Settings }

func (a *Availability) settings(ctx context.Context, kind method.Kind, storeID string) (map[string]settingsLayers, error) {
	if a.repository == nil {
		return nil, nil
	}
	rows, err := a.repository.ListForStore(ctx, kind, storeID)
	if err != nil {
		return nil, apperror.Wrap(apperror.CodeInternal, fmt.Sprintf("could not load %s method settings", kind), err)
	}
	layersByCode := make(map[string]settingsLayers)
	for i := range rows {
		row := &rows[i]
		layers := layersByCode[row.Code]
		switch row.StoreID {
		case "":
			layers.global = row
		case storeID:
			layers.store = row
		default:
			continue
		}
		layersByCode[row.Code] = layers
	}
	return layersByCode, nil
}

func (a *Availability) warnSettings(ctx context.Context, kind method.Kind, event string, row *method.Settings) {
	if a.log == nil || row == nil {
		return
	}
	key := [4]string{string(kind), event, row.StoreID, row.Code}
	for {
		current, loaded := a.reportedSettings.LoadOrStore(key, row.Revision)
		if loaded && current.(int64) >= row.Revision {
			return
		}
		if !loaded || a.reportedSettings.CompareAndSwap(key, current, row.Revision) {
			break
		}
	}
	logger.WithContext(a.log, ctx).Warn(event, map[string]interface{}{
		"kind": kind, "code": row.Code, "store_id": row.StoreID, "revision": row.Revision,
	})
}

// A persisted monetary value has the currency of its store. Global money
// overrides have no currency, so only non-money global fields may override defaults.
func withoutMoneyOverrides(schema method.Schema, row *method.Settings) *method.Settings {
	if row == nil {
		return nil
	}
	var filtered *method.Settings
	for _, field := range schema.Fields {
		if _, exists := row.Fields[field.Key]; !exists || field.Type != method.FieldTypeMoney {
			continue
		}
		if filtered == nil {
			copy := *row
			copy.Fields = maps.Clone(row.Fields)
			filtered = &copy
		}
		delete(filtered.Fields, field.Key)
	}
	if filtered != nil {
		return filtered
	}
	return row
}

func allowsCountry(effective method.Effective, country string) bool {
	return country == "" || len(effective.AllowedCountries) == 0 || slices.Contains(effective.AllowedCountries, country)
}

func allowsTotal(effective method.Effective, q Query) bool {
	if q.Total == nil || (effective.MinOrderTotal == nil && effective.MaxOrderTotal == nil) {
		return true
	}
	if q.StoreCurrency == "" || q.Total.Currency() != q.StoreCurrency || (q.Currency != "" && q.Currency != q.StoreCurrency) {
		return false
	}
	amount := q.Total.Amount()
	return (effective.MinOrderTotal == nil || amount >= *effective.MinOrderTotal) &&
		(effective.MaxOrderTotal == nil || amount <= *effective.MaxOrderTotal)
}

// normalizeCountry returns an upper-case two-letter ASCII code, or "" when the
// value is not one (the input is user-controlled).
func normalizeCountry(c string) string {
	c = strings.ToUpper(strings.TrimSpace(c))
	if len(c) != 2 || c[0] < 'A' || c[0] > 'Z' || c[1] < 'A' || c[1] > 'Z' {
		return ""
	}
	return c
}
