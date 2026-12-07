package payment

import (
	"fmt"
	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"sync"
)

// ProviderRegistry holds registered payment providers keyed by method.
// Multiple methods may be active at once (e.g. manual and stripe).
type ProviderRegistry struct {
	providers map[PaymentMethod]Provider
	order     []PaymentMethod
	schemas   map[PaymentMethod]checkoutmethod.Schema
	frozen    bool
	mu        sync.Mutex
}

// NewProviderRegistry creates an empty ProviderRegistry.
func NewProviderRegistry() *ProviderRegistry {
	return &ProviderRegistry{
		providers: make(map[PaymentMethod]Provider),
		schemas:   make(map[PaymentMethod]checkoutmethod.Schema),
	}
}

// Register adds a provider and a validated schema during composition.
func (r *ProviderRegistry) Register(p Provider, schema checkoutmethod.Schema) error {
	if r == nil || p == nil {
		return fmt.Errorf("payment: registry and provider are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen {
		return fmt.Errorf("payment: provider registry is frozen")
	}
	method := p.Method()
	if !method.IsValid() {
		return fmt.Errorf("payment: invalid provider method %q", method)
	}
	if _, exists := r.providers[method]; exists {
		return fmt.Errorf("payment: provider already registered for method %q", method)
	}
	schema = schema.Clone()
	if err := schema.Validate(); err != nil {
		return fmt.Errorf("payment: invalid schema for %q: %w", method, err)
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

func (r *ProviderRegistry) Schema(method PaymentMethod) (checkoutmethod.Schema, bool) {
	if r == nil {
		return checkoutmethod.Schema{}, false
	}
	schema, ok := r.schemas[method]
	return schema.Clone(), ok
}

func (r *ProviderRegistry) DefaultFields(method PaymentMethod) map[string]any {
	if r == nil {
		return nil
	}
	return checkoutmethod.Resolve(r.schemas[method], nil, nil).Fields
}

// Get returns the provider for method.
func (r *ProviderRegistry) Get(method PaymentMethod) (Provider, bool) {
	if r == nil {
		return nil, false
	}
	p, ok := r.providers[method]
	return p, ok
}

// Methods returns registered methods in registration order.
func (r *ProviderRegistry) Methods() []PaymentMethod {
	if r == nil || len(r.order) == 0 {
		return nil
	}
	out := make([]PaymentMethod, len(r.order))
	copy(out, r.order)
	return out
}

// EnabledMethods returns methods offered in checkout before stored settings are applied.
func (r *ProviderRegistry) EnabledMethods() []PaymentMethod {
	if r == nil {
		return nil
	}
	var methods []PaymentMethod
	for _, method := range r.order {
		if r.schemas[method].DefaultEnabled {
			methods = append(methods, method)
		}
	}
	return methods
}

// Len returns the number of registered providers.
func (r *ProviderRegistry) Len() int {
	if r == nil {
		return 0
	}
	return len(r.order)
}

// DefaultMethod returns the preferred method when checkout input omits payment_method.
// Manual is preferred when registered; otherwise the first registered method is used.
func (r *ProviderRegistry) DefaultMethod() PaymentMethod {
	if r == nil || len(r.order) == 0 {
		return ""
	}
	if r.schemas[MethodManual].DefaultEnabled {
		return MethodManual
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
		return nil, fmt.Errorf("payment: no providers configured")
	}
	m := PaymentMethod(method)
	if m == "" {
		m = r.DefaultMethod()
	}
	p, ok := r.Get(m)
	if !ok || !r.schemas[m].DefaultEnabled {
		return nil, fmt.Errorf("payment: method %q is unavailable", method)
	}
	return p, nil
}

// Refunder returns a Refunder for method when the provider implements it.
func (r *ProviderRegistry) Refunder(method PaymentMethod) (Refunder, bool) {
	p, ok := r.Get(method)
	if !ok {
		return nil, false
	}
	ref, ok := p.(Refunder)
	return ref, ok
}

// RefundCapability reports whether the method is registered and returns its
// refunder when available. Disabled checkout methods can still refund.
func (r *ProviderRegistry) RefundCapability(method PaymentMethod) (Refunder, bool) {
	p, registered := r.Get(method)
	refunder, _ := p.(Refunder)
	return refunder, registered
}
