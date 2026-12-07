package checkoutmethod

import "slices"

type Effective struct {
	Enabled          bool
	Title            string
	SortOrder        int
	AllowedCountries []string // Empty permits all sell-to countries.
	MinOrderTotal    *int64
	MaxOrderTotal    *int64
	Fields           map[string]any // Registered non-secret fields only.
}

// Resolve applies schema defaults, then global and store overrides per field.
func Resolve(schema Schema, global, store *Settings) Effective {
	result := Effective{
		Enabled:   schema.DefaultEnabled,
		Title:     schema.DefaultTitle,
		SortOrder: schema.DefaultSortOrder,
		Fields:    make(map[string]any),
	}
	result.applyCommon(global)
	result.applyCommon(store)
	for _, field := range schema.Fields {
		if field.Secret {
			continue
		}
		value := field.Default
		if global != nil && global.Fields[field.Key] != nil {
			value = global.Fields[field.Key]
		}
		if store != nil && field.Scope == FieldScopeStore && store.Fields[field.Key] != nil {
			value = store.Fields[field.Key]
		}
		if value != nil {
			result.Fields[field.Key] = value
		}
	}
	return result
}

func (e *Effective) applyCommon(layer *Settings) {
	if layer == nil {
		return
	}
	if layer.Enabled != nil {
		e.Enabled = *layer.Enabled
	}
	if layer.Title != nil {
		e.Title = *layer.Title
	}
	if layer.SortOrder != nil {
		e.SortOrder = *layer.SortOrder
	}
	if layer.AllowedCountries != nil {
		e.AllowedCountries = slices.Clone(*layer.AllowedCountries)
	}
	if layer.MinOrderTotal != nil {
		amount := *layer.MinOrderTotal
		e.MinOrderTotal = &amount
	}
	if layer.MaxOrderTotal != nil {
		amount := *layer.MaxOrderTotal
		e.MaxOrderTotal = &amount
	}
}
