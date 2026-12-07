package checkoutmethod

import (
	"fmt"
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
		if strings.TrimSpace(field.Key) == "" || reservedField(field.Key) {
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
		default:
			return fmt.Errorf("field %q has unknown type %q", field.Key, field.Type)
		}
		if field.Scope != FieldScopeGlobal && field.Scope != FieldScopeStore {
			return fmt.Errorf("field %q has unknown scope %q", field.Key, field.Scope)
		}
		if field.Secret && (strings.TrimSpace(field.EnvVar) == "" || field.Default != nil) {
			return fmt.Errorf("secret field %q requires an environment variable and cannot have a default", field.Key)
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
