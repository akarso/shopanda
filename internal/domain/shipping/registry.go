package shipping

import (
	"fmt"
	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"sync"
)

// ProviderRegistry holds registered shipping providers keyed by method.
type ProviderRegistry struct {
	providers map[ShippingMethod]Provider
	order     []ShippingMethod
	schemas   map[ShippingMethod]checkoutmethod.Schema
	frozen    bool
	mu        sync.Mutex
}

// NewProviderRegistry creates an empty ProviderRegistry.
func NewProviderRegistry() *ProviderRegistry {
	return &ProviderRegistry{
		providers: make(map[ShippingMethod]Provider),
		schemas:   make(map[ShippingMethod]checkoutmethod.Schema),
	}
}

// Register adds a provider and a validated schema during composition.
func (r *ProviderRegistry) Register(p Provider, schema checkoutmethod.Schema) error {
	if r == nil || p == nil {
		return fmt.Errorf("shipping: registry and provider are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen {
		return fmt.Errorf("shipping: provider registry is frozen")
	}
	method := p.Method()
	if !method.IsValid() {
		return fmt.Errorf("shipping: invalid provider method %q", method)
	}
	if _, exists := r.providers[method]; exists {
		return fmt.Errorf("shipping: provider already registered for method %q", method)
	}
	schema = schema.Clone()
	if err := schema.Validate(); err != nil {
		return fmt.Errorf("shipping: invalid schema for %q: %w", method, err)
	}
	r.providers[method] = p
	r.schemas[method] = schema
	r.order = append(r.order, method)
	return nil
}

// Freeze closes registration before publishing the registry to concurrent readers.
func (r *ProviderRegistry) Freeze() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.frozen = true
}

func (r *ProviderRegistry) Schema(method ShippingMethod) (checkoutmethod.Schema, bool) {
	if r == nil {
		return checkoutmethod.Schema{}, false
	}
	schema, ok := r.schemas[method]
	return schema.Clone(), ok
}

func (r *ProviderRegistry) DefaultFields(method ShippingMethod) map[string]any {
	if r == nil {
		return nil
	}
	return checkoutmethod.Resolve(r.schemas[method], nil, nil).Fields
}

// Get returns the provider for method.
func (r *ProviderRegistry) Get(method ShippingMethod) (Provider, bool) {
	if r == nil {
		return nil, false
	}
	p, ok := r.providers[method]
	return p, ok
}

// Providers returns registered providers in registration order.
func (r *ProviderRegistry) Providers() []Provider {
	if r == nil || len(r.order) == 0 {
		return nil
	}
	out := make([]Provider, 0, len(r.order))
	for _, method := range r.order {
		out = append(out, r.providers[method])
	}
	return out
}

// EnabledProviders returns the providers available before checkout reads stored settings.
func (r *ProviderRegistry) EnabledProviders() []Provider {
	if r == nil {
		return nil
	}
	var providers []Provider
	for _, method := range r.order {
		if r.schemas[method].DefaultEnabled {
			providers = append(providers, r.providers[method])
		}
	}
	return providers
}

// Len returns the number of registered providers.
func (r *ProviderRegistry) Len() int {
	if r == nil {
		return 0
	}
	return len(r.order)
}

// DefaultMethod returns the preferred method when checkout input omits shipping_method.
func (r *ProviderRegistry) DefaultMethod() ShippingMethod {
	if r == nil || len(r.order) == 0 {
		return ""
	}
	if r.schemas[MethodFlatRate].DefaultEnabled {
		return MethodFlatRate
	}
	for _, method := range r.order {
		if r.schemas[method].DefaultEnabled {
			return method
		}
	}
	return ""
}

// Resolve selects a provider for the given method string.
// Empty method uses DefaultMethod.
func (r *ProviderRegistry) Resolve(method string) (Provider, error) {
	if r == nil || len(r.order) == 0 {
		return nil, fmt.Errorf("shipping: no providers configured")
	}
	m := ShippingMethod(method)
	if m == "" {
		m = r.DefaultMethod()
	}
	p, ok := r.Get(m)
	if !ok || !r.schemas[m].DefaultEnabled {
		return nil, fmt.Errorf("shipping: method %q is unavailable", method)
	}
	return p, nil
}
