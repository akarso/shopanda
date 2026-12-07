package checkoutmethod

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/akarso/shopanda/internal/platform/apperror"
)

type FieldType string

const (
	FieldTypeString FieldType = "string"
	FieldTypeText   FieldType = "text"
	FieldTypeInt    FieldType = "int" // A non-negative whole number stored as int64.
	FieldTypeMoney  FieldType = "money"
	FieldTypeBool   FieldType = "bool"
	FieldTypeSelect FieldType = "select"
)

type FieldScope string

const (
	FieldScopeGlobal FieldScope = "global"
	FieldScopeStore  FieldScope = "store"
)

type FieldSpec struct {
	Key, Label, Description string
	Type                    FieldType
	Options                 []string
	Scope                   FieldScope
	Default                 any
	Secret                  bool
	EnvVar                  string
}

type Schema struct {
	DefaultTitle     string
	DefaultSortOrder int
	DefaultEnabled   bool
	Fields           []FieldSpec
}

// Clone isolates the schema's mutable slices. Field defaults are scalar after validation.
func (s Schema) Clone() Schema {
	s.Fields = slices.Clone(s.Fields)
	for i := range s.Fields {
		s.Fields[i].Options = slices.Clone(s.Fields[i].Options)
	}
	return s
}

func (s Schema) Validate() error {
	keys := make(map[string]struct{}, len(s.Fields))
	for _, field := range s.Fields {
		if !validFieldKey(field.Key) {
			return fmt.Errorf("invalid checkout method schema field key %q", field.Key)
		}
		if _, exists := keys[field.Key]; exists {
			return fmt.Errorf("duplicate checkout method schema field %q", field.Key)
		}
		keys[field.Key] = struct{}{}
		switch field.Type {
		case FieldTypeString, FieldTypeText, FieldTypeInt, FieldTypeMoney, FieldTypeBool:
		case FieldTypeSelect:
			if len(field.Options) == 0 {
				return fmt.Errorf("select field %q needs options", field.Key)
			}
			options := make(map[string]struct{}, len(field.Options))
			for _, option := range field.Options {
				_, duplicate := options[option]
				if strings.TrimSpace(option) == "" || duplicate {
					return fmt.Errorf("select field %q has an empty or duplicate option", field.Key)
				}
				options[option] = struct{}{}
			}
		default:
			return fmt.Errorf("field %q has unknown type %q", field.Key, field.Type)
		}
		if field.Scope != FieldScopeGlobal && field.Scope != FieldScopeStore {
			return fmt.Errorf("field %q has unknown scope %q", field.Key, field.Scope)
		}
		if field.Secret && (strings.TrimSpace(field.EnvVar) == "" || field.Default != nil || field.Scope != FieldScopeGlobal) {
			return fmt.Errorf("secret field %q must be global and requires an environment variable with no default", field.Key)
		}
		if field.Default != nil {
			if _, ok := field.normalizeValue(field.Default); !ok {
				return fmt.Errorf("invalid default for checkout method field %q", field.Key)
			}
		}
	}
	return nil
}

func (s Schema) Field(key string) (FieldSpec, bool) {
	for _, field := range s.Fields {
		if field.Key == key {
			return field, true
		}
	}
	return FieldSpec{}, false
}

// PublicFields projects stored fields through the schema. Use it before exposing
// a settings layer externally, including layers loaded from an untrusted import.
func (s Schema) PublicFields(settings *Settings) map[string]any {
	public := make(map[string]any)
	for _, field := range s.Fields {
		if field.Secret || (settings.StoreID != "" && field.Scope != FieldScopeStore) {
			continue
		}
		if value, ok := field.normalizeValue(settings.Fields[field.Key]); ok {
			public[field.Key] = value
		}
	}
	return public
}

// NormalizeFields validates submitted fields and returns canonical scalar values.
func (s Schema) NormalizeFields(settings *Settings) (map[string]any, error) {
	fields := make(map[string]any, len(settings.Fields))
	for _, key := range slices.Sorted(maps.Keys(settings.Fields)) {
		raw := settings.Fields[key]
		field, exists := s.Field(key)
		if !exists || field.Secret || (settings.StoreID != "" && field.Scope != FieldScopeStore) {
			return nil, apperror.Validation(fmt.Sprintf("checkout method field %q is not writable at this scope", key))
		}
		if raw == nil {
			continue
		}
		value, ok := field.normalizeValue(raw)
		if !ok {
			return nil, apperror.Validation(fmt.Sprintf("invalid value for checkout method field %q (%s)", key, field.Type))
		}
		fields[key] = value
	}
	return fields, nil
}

// normalizeValue returns canonical scalar values. Nil and invalid values do not override a lower layer.
func (f FieldSpec) normalizeValue(value any) (any, bool) {
	switch f.Type {
	case FieldTypeString, FieldTypeText:
		text, ok := value.(string)
		return text, ok && utf8.RuneCountInString(text) <= 2000
	case FieldTypeBool:
		flag, ok := value.(bool)
		return flag, ok
	case FieldTypeSelect:
		option, ok := value.(string)
		return option, ok && slices.Contains(f.Options, option)
	case FieldTypeInt, FieldTypeMoney:
		number, ok := nonNegativeInteger(value)
		return number, ok
	default:
		return nil, false
	}
}

// nonNegativeInteger avoids rounding large JSON integers through float64.
func nonNegativeInteger(value any) (int64, bool) {
	var number int64
	switch v := value.(type) {
	case int:
		number = int64(v)
	case int8:
		number = int64(v)
	case int16:
		number = int64(v)
	case int32:
		number = int64(v)
	case int64:
		number = v
	case uint:
		return boundedUnsigned(uint64(v))
	case uint8:
		number = int64(v)
	case uint16:
		number = int64(v)
	case uint32:
		number = int64(v)
	case uint64:
		return boundedUnsigned(v)
	case float32:
		return wholeFloat(float64(v), 1<<24)
	case float64:
		return wholeFloat(v, 1<<53)
	case json.Number:
		return exactJSONInteger(v)
	default:
		return 0, false
	}
	return number, number >= 0
}

func boundedUnsigned(number uint64) (int64, bool) {
	if number > math.MaxInt64 {
		return 0, false
	}
	return int64(number), true
}

func wholeFloat(number, maxExact float64) (int64, bool) {
	if number >= 0 && number <= maxExact && number == math.Trunc(number) {
		return int64(number), true
	}
	return 0, false
}

func exactJSONInteger(number json.Number) (int64, bool) {
	raw := string(number)
	// Bound the size of decimal/exponent input before allocating a rational.
	if len(raw) == 0 || len(raw) > 128 || (raw[0] != '-' && (raw[0] < '0' || raw[0] > '9')) || !json.Valid([]byte(raw)) {
		return 0, false
	}
	if exponent := strings.IndexAny(raw, "eE"); exponent >= 0 {
		magnitude, err := strconv.Atoi(raw[exponent+1:])
		if err != nil || magnitude < -128 || magnitude > 128 {
			return 0, false
		}
	}
	if integer, err := number.Int64(); err == nil {
		return integer, integer >= 0
	}
	decimal, ok := new(big.Rat).SetString(raw)
	if !ok || !decimal.IsInt() || !decimal.Num().IsInt64() || decimal.Sign() < 0 {
		return 0, false
	}
	return decimal.Num().Int64(), true
}
