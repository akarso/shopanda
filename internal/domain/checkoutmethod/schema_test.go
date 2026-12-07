package checkoutmethod

import "testing"

func TestSchemaValidate(t *testing.T) {
	amount := FieldSpec{Key: "amount", Type: FieldTypeMoney, Scope: FieldScopeStore, Default: int64(500)}
	valid := Schema{Fields: []FieldSpec{amount}}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	if field, ok := valid.Field("amount"); !ok || field.Default != int64(500) {
		t.Fatalf("unexpected field: %+v", field)
	}
	for _, tc := range []struct {
		name   string
		fields []FieldSpec
	}{
		{"duplicate", []FieldSpec{amount, amount}},
		{"reserved", []FieldSpec{{Key: "enabled", Type: FieldTypeBool, Scope: FieldScopeGlobal}}},
		{"secret with no env var", []FieldSpec{{Key: "token", Type: FieldTypeString, Scope: FieldScopeGlobal, Secret: true}}},
		{"secret with default", []FieldSpec{{Key: "token", Type: FieldTypeString, Scope: FieldScopeGlobal, Secret: true, EnvVar: "TOKEN", Default: "value"}}},
		{"select with no options", []FieldSpec{{Key: "carrier", Type: FieldTypeSelect, Scope: FieldScopeStore}}},
		{"wrong default type", []FieldSpec{{Key: "amount", Type: FieldTypeMoney, Scope: FieldScopeStore, Default: "500"}}},
		{"invalid select default", []FieldSpec{{Key: "carrier", Type: FieldTypeSelect, Scope: FieldScopeStore, Options: []string{"dpd"}, Default: "other"}}},
		{"duplicate options", []FieldSpec{{Key: "carrier", Type: FieldTypeSelect, Scope: FieldScopeStore, Options: []string{"dpd", "dpd"}}}},
		{"blank option", []FieldSpec{{Key: "carrier", Type: FieldTypeSelect, Scope: FieldScopeStore, Options: []string{" "}}}},
		{"invalid field key", []FieldSpec{{Key: "with space", Type: FieldTypeString, Scope: FieldScopeStore}}},
		{"store secret", []FieldSpec{{Key: "token", Type: FieldTypeString, Scope: FieldScopeStore, Secret: true, EnvVar: "TOKEN"}}},
		{"unknown type", []FieldSpec{{Key: "amount", Type: "decimal", Scope: FieldScopeStore}}},
		{"unknown scope", []FieldSpec{{Key: "amount", Type: FieldTypeMoney, Scope: "zone"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := (Schema{Fields: tc.fields}).Validate(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}
