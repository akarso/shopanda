package storefront

import (
	"context"

	extensionapp "github.com/akarso/shopanda/internal/application/extension"
	domainext "github.com/akarso/shopanda/internal/domain/extension"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/translation"
)

type cartItemExtensionResponse struct {
	FieldCode string      `json:"field_code"`
	Label     string      `json:"label,omitempty"`
	Type      string      `json:"type"`
	Value     interface{} `json:"value"`
	// ValueLabel is an enum value's option label in the request language
	// (PR-1957b); value stays what is stored. Other types leave it out.
	ValueLabel string `json:"value_label,omitempty"`
}

// extensionValueLanguage is the language for option labels in responses:
// the request language, else the store's.
func extensionValueLanguage(ctx context.Context) string {
	storeLang := ""
	if st := store.FromContext(ctx); st != nil {
		storeLang = st.Language
	}
	preferred, _ := translation.LanguageOK(ctx)
	return translation.DisplayLanguage(preferred, storeLang)
}

func cartItemExtensions(ctx context.Context, values extensionapp.ValueAPI, cartID, variantID string) ([]cartItemExtensionResponse, error) {
	if values == nil {
		return nil, nil
	}
	target := domainext.CartItemTarget(cartID, variantID)
	stored, err := values.List(ctx, target, false)
	if err != nil {
		return nil, err
	}
	if len(stored) == 0 {
		return nil, nil
	}
	apiValues, err := extensionapp.APIValuesForTarget(values.Registry(), stored)
	if err != nil {
		return nil, err
	}
	return extensionResponses(values.Registry(), apiValues, extensionValueLanguage(ctx)), nil
}

func extensionResponses(registry *extensionapp.Registry, apiValues []extensionapp.APIValueItem, lang string) []cartItemExtensionResponse {
	out := make([]cartItemExtensionResponse, 0, len(apiValues))
	for _, item := range apiValues {
		out = append(out, cartItemExtensionResponse{
			FieldCode:  item.FieldCode,
			Label:      item.Label,
			Type:       item.Type,
			Value:      item.Value,
			ValueLabel: extensionapp.EnumValueLabel(registry, item.FieldCode, item.Value, lang),
		})
	}
	return out
}

func extensionInputsFromRequest(items []cartItemExtensionInput) []domainext.ValueInput {
	if len(items) == 0 {
		return nil
	}
	out := make([]domainext.ValueInput, 0, len(items))
	for _, item := range items {
		out = append(out, domainext.ValueInput{
			FieldCode: item.FieldCode,
			Value:     item.Value,
		})
	}
	return out
}

type cartItemExtensionInput struct {
	FieldCode string      `json:"field_code"`
	Value     interface{} `json:"value"`
}
