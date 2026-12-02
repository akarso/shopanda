package catalog

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// MaxConfigurableOptions is the most choice axes one configurable product may have.
// The database CHECK on configurable_options.position uses the same bound.
const MaxConfigurableOptions = 5

// MaxConfigurableOptionValues is the most values one option may have.
// The database CHECK on configurable_option_values.position uses the same bound.
const MaxConfigurableOptionValues = 50

const maxConfigurableLabelRunes = 120

// configurableCodePattern matches a select code that can later be stored on a
// variant attribute map. It is lowercase so "Color" and "color" cannot both exist.
var configurableCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// ConfigurableOption is one shopper-facing choice on a configurable product,
// such as color. Values are the allowed answers. This row does not create a
// variant and does not change price or stock.
//
// ID is a storage key. Replace deletes the rows and inserts new ones, so the
// UUID changes on every save. Code is the stable identity. A later variant
// binding must use (product id, option code, value code), not these UUIDs.
// A label may change. A code that already has a binding may not: that replace
// is refused until the binding is removed.
type ConfigurableOption struct {
	ID        string
	ProductID string
	Code      string
	Label     string
	Position  int
	Values    []ConfigurableOptionValue
}

// ConfigurableOptionValue is one allowed answer for a ConfigurableOption.
// ID is regenerated with the parent option on every replace. Code is stable
// within that option.
type ConfigurableOptionValue struct {
	ID       string
	OptionID string
	Code     string
	Label    string
	Position int
}

// ConfigurableOptionSpec is the operator input for one option, in display order.
type ConfigurableOptionSpec struct {
	Code   string
	Label  string
	Values []ConfigurableOptionValueSpec
}

// ConfigurableOptionValueSpec is the operator input for one option value.
type ConfigurableOptionValueSpec struct {
	Code  string
	Label string
}

// PrepareConfigurableOptions checks a replacement set and assigns positions.
// IDs are left empty; the application service stamps them before persist.
// An empty spec list is a valid clear.
func PrepareConfigurableOptions(productID string, specs []ConfigurableOptionSpec) ([]ConfigurableOption, error) {
	productID = strings.TrimSpace(productID)
	if productID == "" {
		return nil, errors.New("product id must not be empty")
	}
	if len(specs) > MaxConfigurableOptions {
		return nil, fmt.Errorf("a configurable product can have at most %d options", MaxConfigurableOptions)
	}
	out := make([]ConfigurableOption, 0, len(specs))
	seenOption := make(map[string]struct{}, len(specs))
	for i, spec := range specs {
		code := strings.TrimSpace(spec.Code)
		label := strings.TrimSpace(spec.Label)
		if err := validateConfigurableCode(code, "option code"); err != nil {
			return nil, err
		}
		if err := validateConfigurableLabel(label, "option label"); err != nil {
			return nil, err
		}
		if _, ok := seenOption[code]; ok {
			return nil, fmt.Errorf("duplicate option code %q", code)
		}
		seenOption[code] = struct{}{}
		if len(spec.Values) == 0 {
			return nil, fmt.Errorf("option %q needs at least one value", code)
		}
		if len(spec.Values) > MaxConfigurableOptionValues {
			return nil, fmt.Errorf("option %q can have at most %d values", code, MaxConfigurableOptionValues)
		}
		values := make([]ConfigurableOptionValue, 0, len(spec.Values))
		seenValue := make(map[string]struct{}, len(spec.Values))
		for j, value := range spec.Values {
			valueCode := strings.TrimSpace(value.Code)
			valueLabel := strings.TrimSpace(value.Label)
			if err := validateConfigurableCode(valueCode, "option value code"); err != nil {
				return nil, err
			}
			if err := validateConfigurableLabel(valueLabel, "option value label"); err != nil {
				return nil, err
			}
			if _, ok := seenValue[valueCode]; ok {
				return nil, fmt.Errorf("option %q has duplicate value code %q", code, valueCode)
			}
			seenValue[valueCode] = struct{}{}
			values = append(values, ConfigurableOptionValue{
				Code:     valueCode,
				Label:    valueLabel,
				Position: j,
			})
		}
		out = append(out, ConfigurableOption{
			ProductID: productID,
			Code:      code,
			Label:     label,
			Position:  i,
			Values:    values,
		})
	}
	return out, nil
}

// Validate checks a persisted option, including ids. Call it after ids are stamped.
func (o ConfigurableOption) Validate() error {
	if strings.TrimSpace(o.ID) == "" {
		return errors.New("option id must not be empty")
	}
	if strings.TrimSpace(o.ProductID) == "" {
		return errors.New("product id must not be empty")
	}
	if err := validateConfigurableCode(o.Code, "option code"); err != nil {
		return err
	}
	if err := validateConfigurableLabel(o.Label, "option label"); err != nil {
		return err
	}
	if o.Position < 0 || o.Position >= MaxConfigurableOptions {
		return fmt.Errorf("option position must be from 0 to %d", MaxConfigurableOptions-1)
	}
	if len(o.Values) == 0 {
		return fmt.Errorf("option %q needs at least one value", o.Code)
	}
	if len(o.Values) > MaxConfigurableOptionValues {
		return fmt.Errorf("option %q can have at most %d values", o.Code, MaxConfigurableOptionValues)
	}
	seen := make(map[string]struct{}, len(o.Values))
	for _, value := range o.Values {
		if err := value.Validate(); err != nil {
			return err
		}
		if value.OptionID != o.ID {
			return fmt.Errorf("option value %q does not belong to option %q", value.Code, o.Code)
		}
		if _, ok := seen[value.Code]; ok {
			return fmt.Errorf("option %q has duplicate value code %q", o.Code, value.Code)
		}
		seen[value.Code] = struct{}{}
	}
	return nil
}

// Validate checks a persisted option value, including ids.
func (v ConfigurableOptionValue) Validate() error {
	if strings.TrimSpace(v.ID) == "" {
		return errors.New("option value id must not be empty")
	}
	if strings.TrimSpace(v.OptionID) == "" {
		return errors.New("option id must not be empty")
	}
	if err := validateConfigurableCode(v.Code, "option value code"); err != nil {
		return err
	}
	if err := validateConfigurableLabel(v.Label, "option value label"); err != nil {
		return err
	}
	if v.Position < 0 || v.Position >= MaxConfigurableOptionValues {
		return fmt.Errorf("option value position must be from 0 to %d", MaxConfigurableOptionValues-1)
	}
	return nil
}

func validateConfigurableCode(code, what string) error {
	if !configurableCodePattern.MatchString(code) {
		return fmt.Errorf("%s %q must be a lowercase letter followed by lowercase letters, digits, or underscores", what, code)
	}
	return nil
}

func validateConfigurableLabel(label, what string) error {
	if label == "" || utf8.RuneCountInString(label) > maxConfigurableLabelRunes {
		return fmt.Errorf("%s must be 1 to %d characters", what, maxConfigurableLabelRunes)
	}
	return nil
}
