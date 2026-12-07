package checkoutmethod

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	method "github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/order"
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
	Country       string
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
	shipping   *shipping.ProviderRegistry
	repository method.Repository
	zones      zoneLister
	log        logger.Logger
}

// NewAvailability uses schema defaults when repository is nil. A nil zone
// lister leaves sell-to validation to the caller.
func NewAvailability(registry *shipping.ProviderRegistry, repository method.Repository, zones zoneLister) *Availability {
	if registry == nil || registry.Len() == 0 {
		panic("checkout: shipping registry must not be empty")
	}
	return &Availability{shipping: registry, repository: repository, zones: zones}
}

func (a *Availability) WithLogger(log logger.Logger) *Availability {
	a.log = log
	return a
}

func (a *Availability) Shipping(ctx context.Context, q Query) ([]ShippingOption, error) {
	country := strings.TrimSpace(q.Country)
	if country != "" {
		var err error
		country, err = order.ValidateDestinationCountry(country)
		if err != nil {
			return nil, apperror.Validation("country must be a 2-letter ISO code")
		}
		if a.zones != nil {
			zones, err := a.zones.ListZones(ctx)
			if err != nil {
				return nil, apperror.Wrap(apperror.CodeInternal, "could not load shipping zones", err)
			}
			if !shipping.SellsTo(zones, country) {
				return nil, nil
			}
		}
	}

	rows, err := a.shippingSettings(ctx, q.StoreID)
	if err != nil {
		return nil, err
	}
	var options []ShippingOption
	for _, provider := range a.shipping.Providers() {
		code := provider.Method()
		schema, _ := a.shipping.Schema(code)
		layers := rows[string(code)]
		effective := method.Resolve(schema, layers.global, layers.store)
		if effective.InvalidOrderLimits && a.log != nil {
			logger.WithContext(a.log, ctx).Warn("checkout_method.invalid_order_limits", map[string]interface{}{"kind": method.KindShipping, "code": code, "store_id": q.StoreID})
		}
		if !effective.Enabled || !allowsCountry(effective, country) || !allowsTotal(effective, q) {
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
	return options, nil
}

type settingsLayers struct{ global, store *method.Settings }

func (a *Availability) shippingSettings(ctx context.Context, storeID string) (map[string]settingsLayers, error) {
	if a.repository == nil {
		return nil, nil
	}
	rows, err := a.repository.List(ctx, method.KindShipping)
	if err != nil {
		return nil, apperror.Wrap(apperror.CodeInternal, "could not load shipping method settings", err)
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
