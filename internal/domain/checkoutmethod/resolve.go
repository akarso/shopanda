package checkoutmethod

import (
	"maps"
	"slices"
)

type Effective struct {
	InvalidOrderLimits bool // A malformed store row disabled the method.
	Enabled            bool
	Title              string
	SortOrder          int
	AllowedCountries   []string // Empty permits all sell-to countries.
	MinOrderTotal      *int64
	MaxOrderTotal      *int64
	Fields             map[string]any // Registered non-secret fields only.
}

// Resolve applies schema defaults, then global and store overrides per field.
func Resolve(schema Schema, global, store *Settings) Effective {
	result := Effective{
		Enabled:   schema.DefaultEnabled,
		Title:     schema.DefaultTitle,
		SortOrder: schema.DefaultSortOrder,
		Fields:    make(map[string]any),
	}
	if global != nil && global.StoreID == "" {
		result.applyCommon(global)
	}
	if store != nil && store.StoreID != "" {
		result.applyCommon(store)
		if validOrderLimits(store.MinOrderTotal, store.MaxOrderTotal) {
			result.MinOrderTotal = cloneSetting(store.MinOrderTotal)
			result.MaxOrderTotal = cloneSetting(store.MaxOrderTotal)
		} else {
			result.Enabled = false
			result.InvalidOrderLimits = true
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
	if global != nil && global.StoreID == "" {
		maps.Copy(result.Fields, schema.PublicFields(global))
	}
	if store != nil && store.StoreID != "" {
		maps.Copy(result.Fields, schema.PublicFields(store))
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

func cloneSetting[T any](setting *T) *T {
	if setting == nil {
		return nil
	}
	value := *setting
	return &value
}
