package checkoutmethod

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

type FieldType string

const (
	FieldTypeString FieldType = "string"
	FieldTypeText   FieldType = "text"
	FieldTypeInt    FieldType = "int"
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
func (s Schema) PublicFields(fields map[string]any, storeScoped bool) map[string]any {
	public := make(map[string]any)
	for _, field := range s.Fields {
		if field.Secret || (storeScoped && field.Scope != FieldScopeStore) {
			continue
		}
		if value, ok := field.normalizeValue(fields[field.Key]); ok {
			public[field.Key] = value
		}
	}
	return public
}

// normalizeValue returns canonical scalar values. Nil and invalid values do not override a lower layer.
func (f FieldSpec) normalizeValue(value any) (any, bool) {
	switch f.Type {
	case FieldTypeString, FieldTypeText:
		text, ok := value.(string)
		return text, ok
	case FieldTypeBool:
		flag, ok := value.(bool)
		return flag, ok
	case FieldTypeSelect:
		option, ok := value.(string)
		return option, ok && slices.Contains(f.Options, option)
	case FieldTypeInt, FieldTypeMoney:
		var number int64
		switch v := value.(type) {
		case int:
			number = int64(v)
		case int64:
			number = v
		case json.Number:
			var err error
			number, err = v.Int64()
			if err != nil {
				return nil, false
			}
		default:
			return nil, false
		}
		return number, f.Type != FieldTypeMoney || number >= 0
	default:
		return nil, false
	}
}
