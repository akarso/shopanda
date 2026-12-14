package plugin

import (
	"database/sql"
	"fmt"
	"reflect"
	"sort"

	"github.com/akarso/shopanda/internal/domain/cache"
	"github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/domain/mail"
	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/tax"
)

// Bootstrap holds handles plugins need during Init.
// Populated by the application before InitAll.
// Domain repositories are injected by the composition root so plugins do not
// import internal/infrastructure adapters.
type Bootstrap struct {
	DB           *sql.DB
	Customers    customer.CustomerRepository
	Variants     catalog.VariantRepository
	Products     catalog.ProductRepository
	Prices       pricing.PriceRepository
	PriceHistory pricing.PriceHistoryRepository
	Stock        inventory.StockRepository
	Orders       order.OrderRepository
	Carts        cart.CartRepository
}

// RegisterSearchProvider registers the active search backend implementation.
func (a *App) RegisterSearchProvider(provider search.SearchEngine) {
	if provider == nil {
		panic("plugin: search provider must not be nil")
	}
	if a.searchProvider != nil {
		panic("plugin: search provider already registered")
	}
	a.searchProvider = provider
}

// RegisterCache registers the active cache backend implementation.
func (a *App) RegisterCache(c cache.Cache) {
	if c == nil {
		panic("plugin: cache must not be nil")
	}
	if a.cache != nil {
		panic("plugin: cache already registered")
	}
	a.cache = c
}

// RegisterQueue registers the active job queue backend implementation.
func (a *App) RegisterQueue(queue jobs.Queue) {
	if queue == nil {
		panic("plugin: queue must not be nil")
	}
	if a.queue != nil {
		panic("plugin: queue already registered")
	}
	a.queue = queue
}

// BindQueue attaches the composition-root-resolved jobs.Queue for
// Integration.Enqueue. Distinct from RegisterQueue (plugin provider slot):
// Enqueue reads only the bound queue, so calls during Init always fail with
// ErrSyncJobQueueUnbound until the composition root binds after InitAll.
// When a plugin already RegisterQueue'd, queue must be that instance or a
// wrapper that UnwrapQueue-walks to it (OnQueueBound / OnRequeued notify
// wrap) — so a mistaken second NewJobQueue cannot silently split
// cron/Enqueue from the worker. Idempotent when the same instance is
// already bound.
func (a *App) BindQueue(queue jobs.Queue) error {
	if a == nil {
		return fmt.Errorf("plugin: BindQueue: app is nil")
	}
	if queue == nil {
		return fmt.Errorf("plugin: BindQueue: queue must not be nil")
	}
	if a.queue != nil && !queueChainContains(queue, a.queue) {
		return fmt.Errorf("plugin: BindQueue: enqueue queue must match plugin-registered queue")
	}
	if a.boundQueue != nil && a.boundQueue != queue && !queueChainContains(queue, a.boundQueue) && !queueChainContains(a.boundQueue, queue) {
		return fmt.Errorf("plugin: BindQueue: enqueue queue already bound to a different instance")
	}
	a.boundQueue = queue
	return nil
}

// queueSame compares two Queue values without panicking on incomparable
// dynamic types (value wrappers holding funcs). Pointer identity is used
// when either side is not comparable.
func queueSame(a, b jobs.Queue) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	if va.Type() != vb.Type() {
		return false
	}
	if !va.Type().Comparable() {
		if va.Kind() == reflect.Ptr && vb.Kind() == reflect.Ptr {
			return va.Pointer() == vb.Pointer()
		}
		return false
	}
	return a == b
}

// queueChainContains reports whether want is outer or reachable via
// UnwrapQueue (notify / fence wrappers). Depth-bounded — do not key a map
// with jobs.Queue (unhashable value wrappers panic).
func queueChainContains(outer, want jobs.Queue) bool {
	if outer == nil || want == nil {
		return false
	}
	for depth := 0; outer != nil && depth < maxQueueUnwrapDepth; depth++ {
		if queueSame(outer, want) {
			return true
		}
		u, ok := outer.(queueUnwrapper)
		if !ok {
			return false
		}
		next := u.UnwrapQueue()
		if next == nil || queueSame(next, outer) {
			return false
		}
		outer = next
	}
	return false
}

// RegisterPaymentProvider registers a payment provider for its Method().
// Multiple providers may be registered when they use distinct methods.
//
// Deprecated: use RegisterPaymentMethod and return its error from Init.
func (a *App) RegisterPaymentProvider(provider payment.Provider) {
	if provider == nil {
		panic("plugin: payment provider must not be nil")
	}
	if err := a.RegisterPaymentMethod(provider, checkoutmethod.Schema{DefaultTitle: string(provider.Method()), DefaultEnabled: true, DefaultSortOrder: 100}); err != nil {
		panic(err)
	}
}

// RegisterPaymentMethod registers a provider and its settings schema during plugin init.
func (a *App) RegisterPaymentMethod(provider payment.Provider, schema checkoutmethod.Schema) error {
	if a.paymentRegistry == nil {
		a.paymentRegistry = payment.NewProviderRegistry()
	}
	return a.paymentRegistry.Register(provider, schema)
}

// SetPaymentMethodOwner records which plugin registered a payment method, so the
// payments port can refuse settling another plugin's payments.
func (a *App) SetPaymentMethodOwner(code, owner string) {
	a.paymentOwnersMu.Lock()
	defer a.paymentOwnersMu.Unlock()
	if a.paymentOwners == nil {
		a.paymentOwners = make(map[string]string)
	}
	a.paymentOwners[code] = owner
}

// PaymentMethodOwner returns the plugin that registered a payment method.
func (a *App) PaymentMethodOwner(code string) (string, bool) {
	a.paymentOwnersMu.RLock()
	defer a.paymentOwnersMu.RUnlock()
	owner, ok := a.paymentOwners[code]
	return owner, ok && owner != ""
}

// PluginPaymentMethods returns the payment method codes registered by
// plugins, sorted.
func (a *App) PluginPaymentMethods() []string {
	a.paymentOwnersMu.RLock()
	defer a.paymentOwnersMu.RUnlock()
	codes := make([]string, 0, len(a.paymentOwners))
	for code, owner := range a.paymentOwners {
		if owner != "" {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	return codes
}

// RegisterMediaStorage registers the active media storage backend implementation.
func (a *App) RegisterMediaStorage(storage media.Storage) {
	if storage == nil {
		panic("plugin: media storage must not be nil")
	}
	if a.mediaStorage != nil {
		panic("plugin: media storage already registered")
	}
	a.mediaStorage = storage
}

// BindMediaStorage attaches the composition-root-resolved media.Storage for
// product plugins and late readers. Distinct from RegisterMediaStorage (plugin
// provider slot during Init): Init-time MediaStorage() only sees registered
// backends, while BoundMediaStorage() returns the single instance the root
// resolved (plugin-registered or fallback local/S3). When a plugin already
// RegisterMediaStorage'd, storage must be that same instance. Idempotent when
// the same instance is already bound.
func (a *App) BindMediaStorage(storage media.Storage) error {
	if a == nil {
		return fmt.Errorf("plugin: BindMediaStorage: app is nil")
	}
	if storage == nil {
		return fmt.Errorf("plugin: BindMediaStorage: storage must not be nil")
	}
	if a.mediaStorage != nil && a.mediaStorage != storage {
		return fmt.Errorf("plugin: BindMediaStorage: storage must match plugin-registered media")
	}
	if a.boundMedia != nil && a.boundMedia != storage {
		return fmt.Errorf("plugin: BindMediaStorage: media already bound to a different instance")
	}
	a.boundMedia = storage
	a.MarkCapabilitySatisfied(CapMedia)
	return nil
}

// RegisterTaxCalculator registers the active tax calculation implementation.
func (a *App) RegisterTaxCalculator(calculator tax.Calculator) {
	if calculator == nil {
		panic("plugin: tax calculator must not be nil")
	}
	if a.taxCalculator != nil {
		panic("plugin: tax calculator already registered")
	}
	a.taxCalculator = calculator
}

// RegisterShippingRateProvider registers a shipping rate provider.
//
// Deprecated: use RegisterShippingMethod and return its error from Init.
func (a *App) RegisterShippingRateProvider(provider shipping.Provider) {
	if provider == nil {
		panic("plugin: shipping rate provider must not be nil")
	}
	if err := a.RegisterShippingMethod(provider, checkoutmethod.Schema{DefaultTitle: string(provider.Method()), DefaultEnabled: true, DefaultSortOrder: 100}); err != nil {
		panic(err)
	}
}

// RegisterShippingMethod registers a provider and its settings schema during plugin init.
func (a *App) RegisterShippingMethod(provider shipping.Provider, schema checkoutmethod.Schema) error {
	if a.shippingRegistry == nil {
		a.shippingRegistry = shipping.NewProviderRegistry()
	}
	return a.shippingRegistry.Register(provider, schema)
}

// RegisterMailSender registers the active mail delivery implementation.
func (a *App) RegisterMailSender(mailer mail.Mailer) {
	if mailer == nil {
		panic("plugin: mail sender must not be nil")
	}
	if a.mailSender != nil {
		panic("plugin: mail sender already registered")
	}
	a.mailSender = mailer
}

// SearchProvider returns the registered search backend, if any.
func (a *App) SearchProvider() (search.SearchEngine, bool) {
	if a.searchProvider == nil {
		return nil, false
	}
	return a.searchProvider, true
}

// Cache returns the registered cache backend, if any.
func (a *App) Cache() (cache.Cache, bool) {
	if a.cache == nil {
		return nil, false
	}
	return a.cache, true
}

// Queue returns the registered job queue backend, if any.
func (a *App) Queue() (jobs.Queue, bool) {
	if a.queue == nil {
		return nil, false
	}
	return a.queue, true
}

// BoundQueue returns the composition-root job queue after BindQueue. It does
// not fall back to RegisterQueue — same fail-closed shape as
// BoundMediaStorage and Integration.Enqueue — so health/read paths that need
// the enqueue instance do not silently use a different queue than the worker.
func (a *App) BoundQueue() (jobs.Queue, bool) {
	if a == nil || a.boundQueue == nil {
		return nil, false
	}
	return a.boundQueue, true
}

// PaymentRegistry returns the registered payment providers, if any.
func (a *App) PaymentRegistry() *payment.ProviderRegistry {
	return a.paymentRegistry
}

// MediaStorage returns the registered media storage backend, if any.
func (a *App) MediaStorage() (media.Storage, bool) {
	if a.mediaStorage == nil {
		return nil, false
	}
	return a.mediaStorage, true
}

// BoundMediaStorage returns the composition-root media storage after
// BindMediaStorage. It does not fall back to RegisterMediaStorage — same
// fail-closed shape as Integration.Enqueue requiring BindQueue — so Init-time
// readers cannot silently use a different instance than the root resolved.
func (a *App) BoundMediaStorage() (media.Storage, bool) {
	if a == nil || a.boundMedia == nil {
		return nil, false
	}
	return a.boundMedia, true
}

// TaxCalculator returns the registered tax calculator, if any.
func (a *App) TaxCalculator() (tax.Calculator, bool) {
	if a.taxCalculator == nil {
		return nil, false
	}
	return a.taxCalculator, true
}

// ShippingRegistry returns the registered shipping providers, if any.
func (a *App) ShippingRegistry() *shipping.ProviderRegistry {
	return a.shippingRegistry
}

// MailSender returns the registered mail sender, if any.
func (a *App) MailSender() (mail.Mailer, bool) {
	if a.mailSender == nil {
		return nil, false
	}
	return a.mailSender, true
}
