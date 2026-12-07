package checkoutmethod

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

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

func TestSchemaNormalizesNumericFields(t *testing.T) {
	for _, fieldType := range []FieldType{FieldTypeInt, FieldTypeMoney} {
		schema := Schema{Fields: []FieldSpec{{Key: "amount", Type: fieldType, Scope: FieldScopeStore, Default: int64(500)}}}
		for _, value := range []any{int(700), int8(70), int16(700), int32(700), int64(700), uint(700), uint8(70), uint16(700), uint32(700), uint64(700), uintptr(700), float32(700), float64(700), json.Number("700.0"), json.Number("7e2")} {
			want := int64(700)
			switch value.(type) {
			case int8, uint8:
				want = 70
			}
			got, err := schema.NormalizeFields(&Settings{Fields: map[string]any{"amount": value}})
			if err != nil || got["amount"] != want {
				t.Errorf("%s %T(%v): got %v, %v; want %d", fieldType, value, value, got, err, want)
			}
		}
		for _, tc := range []struct {
			input any
			want  int64
		}{
			{float64(1 << 53), 1 << 53},
			{json.Number("1e3"), 1000},
			{json.Number("9007199254740993.0"), 9007199254740993},
			{json.Number("9223372036854775807"), math.MaxInt64},
			{uint64(math.MaxInt64), math.MaxInt64},
		} {
			got := Resolve(schema, &Settings{Fields: map[string]any{"amount": tc.input}}, nil).Fields["amount"]
			if got != tc.want {
				t.Errorf("%T(%v): got %v, want %d", tc.input, tc.input, got, tc.want)
			}
		}
		for _, value := range []any{int32(-1), uint64(math.MaxInt64) + 1, float64(1<<53) + 2, 700.5,
			math.NaN(), math.Inf(1), json.Number("700.5"), json.Number("1e-3"), json.Number("1e99"),
			json.Number("9223372036854775808"), json.Number("2/2"), "700"} {
			settings := &Settings{Fields: map[string]any{"amount": value}}
			if _, err := schema.NormalizeFields(settings); err == nil {
				t.Errorf("unexpected write acceptance of %T(%v)", value, value)
			}
			if got := Resolve(schema, settings, nil).Fields["amount"]; got != int64(500) {
				t.Errorf("expected fallback for %T(%v), got %v", value, value, got)
			}
		}
	}
}

func TestSchemaTextLimit(t *testing.T) {
	for _, fieldType := range []FieldType{FieldTypeString, FieldTypeText} {
		schema := Schema{Fields: []FieldSpec{{Key: "note", Type: fieldType, Scope: FieldScopeGlobal}}}
		settings := &Settings{Fields: map[string]any{"note": strings.Repeat("ą", 2000)}}
		if _, err := schema.NormalizeFields(settings); err != nil {
			t.Fatal(err)
		}
		settings.Fields["note"] = strings.Repeat("ą", 2001)
		if _, err := schema.NormalizeFields(settings); err == nil {
			t.Fatal("expected long text rejection")
		}
		if _, ok := schema.PublicFields(settings)["note"]; ok {
			t.Fatal("expected long stored text to be omitted")
		}
	}
}
