package catalog

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// ConfigurableSelection is one chosen option code and value code.
// Codes are the stable identity from configurable options. Option row
// UUIDs are not used.
type ConfigurableSelection struct {
	OptionCode string
	ValueCode  string
}

// ConfigurableVariantBinding ties one variant of a configurable product to
// one full combination of option values. Two variants of the same product
// cannot share a combination.
type ConfigurableVariantBinding struct {
	ProductID  string
	VariantID  string
	Selections []ConfigurableSelection
}

// CombinationKey returns a stable key for a full selection set.
// Option codes are sorted. The key uses option=value lines.
func CombinationKey(selections []ConfigurableSelection) (string, error) {
	if len(selections) == 0 {
		return "", errors.New("choose each option")
	}
	pairs := make([]ConfigurableSelection, len(selections))
	seen := make(map[string]struct{}, len(selections))
	for i, sel := range selections {
		code := strings.TrimSpace(sel.OptionCode)
		value := strings.TrimSpace(sel.ValueCode)
		if code == "" || value == "" {
			return "", errors.New("choose each option")
		}
		if !configurableCodePattern.MatchString(code) {
			return "", fmt.Errorf("option code %q is invalid", code)
		}
		if !configurableCodePattern.MatchString(value) {
			return "", fmt.Errorf("value code %q is invalid", value)
		}
		if _, ok := seen[code]; ok {
			return "", fmt.Errorf("option %q is repeated", code)
		}
		seen[code] = struct{}{}
		pairs[i] = ConfigurableSelection{OptionCode: code, ValueCode: value}
	}
	sort.Slice(pairs, func(i, j int) bool {
		return pairs[i].OptionCode < pairs[j].OptionCode
	})
	var b strings.Builder
	for i, pair := range pairs {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(pair.OptionCode)
		b.WriteByte('=')
		b.WriteString(pair.ValueCode)
	}
	return b.String(), nil
}

// ValidateBindingSelections checks that selections name every option once
// and that each value belongs to that option.
func ValidateBindingSelections(options []ConfigurableOption, selections []ConfigurableSelection) error {
	if _, err := CombinationKey(selections); err != nil {
		return err
	}
	if len(options) == 0 {
		return errors.New("configurable product has no options")
	}
	byCode := make(map[string]ConfigurableOption, len(options))
	for _, option := range options {
		byCode[option.Code] = option
	}
	seen := make(map[string]struct{}, len(selections))
	for _, sel := range selections {
		code := strings.TrimSpace(sel.OptionCode)
		value := strings.TrimSpace(sel.ValueCode)
		option, ok := byCode[code]
		if !ok {
			return fmt.Errorf("option %q is not on this product", code)
		}
		found := false
		for _, allowed := range option.Values {
			if allowed.Code == value {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("option %q has no value %q", code, value)
		}
		seen[code] = struct{}{}
	}
	if len(seen) != len(byCode) {
		return errors.New("choose each option")
	}
	return nil
}

// RejectBoundOptionChange refuses an option replace that would drop, rename,
// or add an option, or drop a value, while a variant binding still uses the
// previous set. A label change is allowed.
func RejectBoundOptionChange(bindings []ConfigurableVariantBinding, next []ConfigurableOption) error {
	if len(bindings) == 0 {
		return nil
	}
	nextValues := make(map[string]map[string]struct{}, len(next))
	for _, option := range next {
		values := make(map[string]struct{}, len(option.Values))
		for _, value := range option.Values {
			values[value.Code] = struct{}{}
		}
		nextValues[option.Code] = values
	}
	for _, binding := range bindings {
		seen := make(map[string]struct{}, len(binding.Selections))
		for _, sel := range binding.Selections {
			values, ok := nextValues[sel.OptionCode]
			if !ok {
				return errors.New("remove variant bindings before changing configurable options")
			}
			if _, ok := values[sel.ValueCode]; !ok {
				return fmt.Errorf("option %q value %q is bound to a variant", sel.OptionCode, sel.ValueCode)
			}
			seen[sel.OptionCode] = struct{}{}
		}
		if len(seen) != len(nextValues) {
			return errors.New("remove variant bindings before changing configurable options")
		}
	}
	return nil
}
