package checkoutmethod

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	method "github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/payment"
)

type PaymentOption struct {
	Code      payment.PaymentMethod
	Title     string
	SortOrder int
	Provider  payment.Provider
	Fields    map[string]any
}

// Instructions returns shopper-facing paragraphs for manual payment only.
func (p PaymentOption) Instructions() []string {
	if p.Code != payment.MethodManual {
		return nil
	}
	return ManualInstructions(p.Fields)
}

func ManualInstructions(fields map[string]any) []string {
	text, _ := fields["instructions"].(string)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var paragraphs []string
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			if len(lines) > 0 {
				paragraphs = append(paragraphs, strings.Join(lines, "\n"))
				lines = nil
			}
		} else {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	if len(lines) > 0 {
		paragraphs = append(paragraphs, strings.Join(lines, "\n"))
	}
	return paragraphs
}

// PublishableKeyMatchesMode validates the key for providers that check key mode.
func PublishableKeyMatchesMode(provider payment.Provider, key string) bool {
	checker, ok := provider.(payment.PublishableKeyModeChecker)
	return !ok || checker.PublishableKeyMatchesMode(strings.TrimSpace(key))
}

func (a *Availability) HasPayments() bool {
	return a != nil && a.payments.Len() > 0
}

func (a *Availability) Payment(ctx context.Context, q Query) ([]PaymentOption, error) {
	if !a.HasPayments() {
		return nil, fmt.Errorf("payment registry is not configured")
	}
	country, allowed, err := a.destination(ctx, q.Country)
	if err != nil || !allowed {
		return nil, err
	}
	rows, err := a.settings(ctx, method.KindPayment, q.StoreID)
	if err != nil {
		return nil, err
	}
	var options []PaymentOption
	for _, code := range a.payments.Methods() {
		schema, _ := a.payments.Schema(code)
		effective := a.resolve(ctx, method.KindPayment, schema, rows[string(code)], q)
		if !effective.Enabled || !allowsCountry(effective, country) || !allowsTotal(effective, q) {
			continue
		}
		provider, _ := a.payments.Get(code)
		if _, checksMode := provider.(payment.PublishableKeyModeChecker); checksMode {
			const event = "checkout_method.publishable_key_unavailable"
			row := rows[string(code)].global
			if row == nil {
				row = &method.Settings{Code: string(code)}
			}
			key, _ := effective.Fields["publishable_key"].(string)
			if !PublishableKeyMatchesMode(provider, key) {
				a.warnSettings(ctx, method.KindPayment, event, row)
				continue
			}
			warning := [4]string{string(method.KindPayment), event, row.StoreID, row.Code}
			if revision, reported := a.reportedSettings.Load(warning); reported && revision.(int64) <= row.Revision {
				a.reportedSettings.CompareAndDelete(warning, revision)
			}
		}
		options = append(options, PaymentOption{Code: code, Title: effective.Title, SortOrder: effective.SortOrder, Provider: provider, Fields: effective.Fields})
	}
	slices.SortFunc(options, func(a, b PaymentOption) int {
		if compared := cmp.Compare(a.SortOrder, b.SortOrder); compared != 0 {
			return compared
		}
		return cmp.Compare(a.Code, b.Code)
	})
	return options, nil
}

// PaymentSettings returns settings for an existing order. Destination and
// amount rules apply when selecting a new payment, not when reading its instructions.
func (a *Availability) PaymentSettings(ctx context.Context, q Query, code payment.PaymentMethod) (method.Effective, bool, error) {
	if !a.HasPayments() {
		return method.Effective{}, false, fmt.Errorf("payment registry is not configured")
	}
	schema, registered := a.payments.Schema(code)
	if !registered {
		return method.Effective{}, false, nil
	}
	rows, err := a.settings(ctx, method.KindPayment, q.StoreID)
	if err != nil {
		return method.Effective{}, false, err
	}
	layers := rows[string(code)]
	if layers.store != nil {
		settings := *layers.store
		settings.MinOrderTotal = nil
		settings.MaxOrderTotal = nil
		layers.store = &settings
	}
	return a.resolve(ctx, method.KindPayment, schema, layers, q), true, nil
}

// ManualInstructions returns the current manual-payment paragraphs for a store.
// An empty storeID reads the default-scope text. Confirmation email passes the
// default store the message is already branded with, because orders do not
// record a store.
func (a *Availability) ManualInstructions(ctx context.Context, storeID string) ([]string, error) {
	if a == nil {
		return nil, fmt.Errorf("payment availability is not configured")
	}
	settings, ok, err := a.PaymentSettings(ctx, Query{StoreID: storeID}, payment.MethodManual)
	if err != nil || !ok {
		return nil, err
	}
	return ManualInstructions(settings.Fields), nil
}
