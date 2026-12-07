package checkoutmethod

import (
	"maps"
	"slices"
)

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
	if store != nil && store.StoreID != "" {
		if validOrderLimits(store.MinOrderTotal, store.MaxOrderTotal) {
			result.MinOrderTotal = cloneLimit(store.MinOrderTotal)
			result.MaxOrderTotal = cloneLimit(store.MaxOrderTotal)
		} else {
			result.Enabled = false
		}
	}
	for _, field := range schema.Fields {
		if field.Secret {
			continue
		}
		if value, ok := field.normalizeValue(field.Default); ok {
			result.Fields[field.Key] = value
		}
	}
	if global != nil {
		maps.Copy(result.Fields, schema.PublicFields(global.Fields, false))
	}
	if store != nil {
		maps.Copy(result.Fields, schema.PublicFields(store.Fields, true))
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
}

func cloneLimit(limit *int64) *int64 {
	if limit == nil {
		return nil
	}
	value := *limit
	return &value
}
