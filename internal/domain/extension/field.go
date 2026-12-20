package extension

import (
	"regexp"
	"strings"

	"github.com/akarso/shopanda/internal/domain/translation"
)

// FieldType is the typed payload kind for an extension field.
type FieldType string

const (
	FieldTypeString   FieldType = "string"
	FieldTypeInt      FieldType = "int"
	FieldTypeBool     FieldType = "bool"
	FieldTypeEnum     FieldType = "enum"
	FieldTypeJSON     FieldType = "json"
	FieldTypeMoney    FieldType = "money"
	FieldTypeDate     FieldType = "date"
	FieldTypeDateTime FieldType = "datetime"
)

// IsValid reports whether t is a supported field type.
func (t FieldType) IsValid() bool {
	switch t {
	case FieldTypeString, FieldTypeInt, FieldTypeBool, FieldTypeEnum,
		FieldTypeJSON, FieldTypeMoney, FieldTypeDate, FieldTypeDateTime:
		return true
	}
	return false
}

// StorageMode declares how field values are persisted and propagated.
type StorageMode string

const (
	StorageStored   StorageMode = "stored"
	StorageComputed StorageMode = "computed"
	StorageSnapshot StorageMode = "snapshot"
)

// IsValid reports whether m is a supported storage mode.
func (m StorageMode) IsValid() bool {
	switch m {
	case StorageStored, StorageComputed, StorageSnapshot:
		return true
	}
	return false
}

// Visibility controls default admin and API exposure.
type Visibility string

const (
	VisibilityPublic  Visibility = "public"
	VisibilityPrivate Visibility = "private"
)

// IsValid reports whether v is a supported visibility value.
func (v Visibility) IsValid() bool {
	switch v {
	case VisibilityPublic, VisibilityPrivate:
		return true
	}
	return false
}

// Access declares role-based read/write constraints.
//
// PluginOnlyWrite: values may be written or deleted only by trusted in-process
// code (a context marked via extension.WithPluginWrite naming the field code);
// public/admin/GraphQL writes get 403 forbidden_plugin_only_field. It does NOT
// isolate plugins from each other: field owners are not recorded and any trusted
// code that names the code may write it. Definitions are immutable via the admin API.
// JSON keys use Go field names (ReadRoles, WriteRoles, PluginOnlyWrite) to match persisted definition blobs.
type Access struct {
	ReadRoles       []string
	WriteRoles      []string
	PluginOnlyWrite bool
	// ExclusiveString: once a non-empty string_value is stored, a different
	// string is Conflict (e.g. cart-line design_id). Concurrent writers use a
	// conditional ON CONFLICT upsert so the insert race cannot overwrite.
	// Leave false for updatable notes (gift_note).
	ExclusiveString bool
}

// Validation holds static constraints applied at write time.
type Validation struct {
	Required bool     `json:"required,omitempty"`
	Min      *int64   `json:"min,omitempty"`
	Max      *int64   `json:"max,omitempty"`
	Regex    string   `json:"regex,omitempty"`
	Options  []string `json:"options,omitempty"`
	// OptionLabels are the merchant's texts for enum options, keyed by the
	// option value (PR-1957). Options stays the value list, so plugins and
	// API readers see no change. A value without an entry shows as itself.
	OptionLabels map[string]OptionLabel `json:"option_labels,omitempty"`
}

// OptionLabel is the text of one enum option: Label is the default, Labels
// the text per store language (pl, de, …).
type OptionLabel struct {
	Label  string            `json:"label,omitempty"`
	Labels map[string]string `json:"labels,omitempty"`
}

// OptionText is the shopper text for an enum value in lang: its label for
// that language (or base language), else its default label, else the value.
func (v Validation) OptionText(value, lang string) string {
	ol, ok := v.OptionLabels[value]
	if !ok {
		return value
	}
	if text, ok := translation.LabelFor(ol.Labels, lang); ok {
		return text
	}
	if ol.Label != "" {
		return ol.Label
	}
	return value
}

// normalizeOptionLabels trims texts and keeps entries only for values in
// options that still have a text; nil when none is left.
func normalizeOptionLabels(labels map[string]OptionLabel, options []string) map[string]OptionLabel {
	known := make(map[string]struct{}, len(options))
	for _, o := range options {
		known[o] = struct{}{}
	}
	var out map[string]OptionLabel
	for value, ol := range labels {
		if _, ok := known[value]; !ok {
			continue
		}
		label := strings.TrimSpace(ol.Label)
		if label == value {
			label = ""
		}
		var langs map[string]string
		for k, text := range ol.Labels {
			k, text = strings.TrimSpace(k), strings.TrimSpace(text)
			if k == "" || text == "" {
				continue
			}
			if langs == nil {
				langs = make(map[string]string, len(ol.Labels))
			}
			langs[k] = text
		}
		if label == "" && langs == nil {
			continue
		}
		if out == nil {
			out = make(map[string]OptionLabel, len(labels))
		}
		out[value] = OptionLabel{Label: label, Labels: langs}
	}
	return out
}

// EnumOptions builds validation constraints for an enum field.
func EnumOptions(options ...string) Validation {
	cp := make([]string, len(options))
	copy(cp, options)
	return Validation{Options: cp}
}

// FieldDef is the input shape for registering an extension field.
type FieldDef struct {
	Code        string
	Label       string
	Description string
	Type        FieldType
	Scope       TargetType
	StorageMode StorageMode
	Visibility  Visibility
	Access      Access
	Validation  Validation
}

// ExtensionField is a validated extension field definition.
type ExtensionField struct {
	Code        string      `json:"code"`
	Label       string      `json:"label"`
	Description string      `json:"description,omitempty"`
	Type        FieldType   `json:"type"`
	Scope       TargetType  `json:"scope"`
	StorageMode StorageMode `json:"storage_mode"`
	Visibility  Visibility  `json:"visibility"`
	Access      Access      `json:"access"`
	Validation  Validation  `json:"validation"`
}

// ToFieldDef converts a validated field back to registration input.
func (f ExtensionField) ToFieldDef() FieldDef {
	return FieldDef{
		Code:        f.Code,
		Label:       f.Label,
		Description: f.Description,
		Type:        f.Type,
		Scope:       f.Scope,
		StorageMode: f.StorageMode,
		Visibility:  f.Visibility,
		Access:      f.Access,
		Validation:  f.Validation,
	}
}

var codePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)

// NewExtensionField validates def and returns a domain field definition.
func NewExtensionField(def FieldDef) (ExtensionField, error) {
	code := strings.TrimSpace(def.Code)
	if code == "" {
		return ExtensionField{}, ValidationErr("extension field code must not be empty")
	}
	if !codePattern.MatchString(code) {
		return ExtensionField{}, ValidationErrf("extension field code %q must be namespaced (e.g. acme.gift.wrap_level)", code)
	}

	label := strings.TrimSpace(def.Label)
	if label == "" {
		return ExtensionField{}, ValidationErr("extension field label must not be empty")
	}

	if !def.Type.IsValid() {
		return ExtensionField{}, ValidationErrf("extension field type %q is invalid", def.Type)
	}
	if !def.Scope.IsValid() {
		return ExtensionField{}, ValidationErrf("extension field scope %q is invalid", def.Scope)
	}

	storage := def.StorageMode
	if storage == "" {
		if def.Scope.IsContext() {
			storage = StorageComputed
		} else {
			storage = StorageStored
		}
	}
	if !storage.IsValid() {
		return ExtensionField{}, ValidationErrf("extension field storage_mode %q is invalid", storage)
	}

	switch storage {
	case StorageComputed:
		if !def.Scope.IsContext() {
			return ExtensionField{}, ValidationErrf("extension field %q: storage_mode computed requires a context scope", code)
		}
	case StorageStored, StorageSnapshot:
		if !def.Scope.IsEntity() {
			return ExtensionField{}, ValidationErrf("extension field %q: storage_mode %s requires an entity scope", code, storage)
		}
	}

	visibility := def.Visibility
	if visibility == "" {
		visibility = VisibilityPublic
	}
	if !visibility.IsValid() {
		return ExtensionField{}, ValidationErrf("extension field visibility %q is invalid", visibility)
	}

	if def.Type == FieldTypeEnum {
		if len(def.Validation.Options) == 0 {
			return ExtensionField{}, ValidationErrf("extension field %q: enum type requires validation options", code)
		}
		for i, opt := range def.Validation.Options {
			if strings.TrimSpace(opt) == "" {
				return ExtensionField{}, ValidationErrf("extension field %q: enum option at index %d must not be empty", code, i)
			}
		}
	}

	validation := def.Validation
	if validation.Min != nil {
		min := *validation.Min
		validation.Min = &min
	}
	if validation.Max != nil {
		max := *validation.Max
		validation.Max = &max
	}
	if validation.Options != nil {
		opts := make([]string, len(validation.Options))
		copy(opts, validation.Options)
		validation.Options = opts
	}
	validation.OptionLabels = nil
	if def.Type == FieldTypeEnum {
		validation.OptionLabels = normalizeOptionLabels(def.Validation.OptionLabels, validation.Options)
	}

	access := def.Access
	if access.ReadRoles != nil {
		roles := make([]string, len(access.ReadRoles))
		copy(roles, access.ReadRoles)
		access.ReadRoles = roles
	}
	if access.WriteRoles != nil {
		roles := make([]string, len(access.WriteRoles))
		copy(roles, access.WriteRoles)
		access.WriteRoles = roles
	}

	return ExtensionField{
		Code:        code,
		Label:       label,
		Description: strings.TrimSpace(def.Description),
		Type:        def.Type,
		Scope:       def.Scope,
		StorageMode: storage,
		Visibility:  visibility,
		Access:      access,
		Validation:  validation,
	}, nil
}
