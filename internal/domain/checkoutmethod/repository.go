package checkoutmethod

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"

	"github.com/akarso/shopanda/internal/platform/apperror"
)

type Repository interface {
	// List returns schema-filtered rows ordered by code, then store ID with global first.
	List(ctx context.Context, kind Kind) ([]Settings, error)
	// Get returns a schema-filtered row, or nil on a miss. An empty store ID selects the global row.
	Get(ctx context.Context, kind Kind, code, storeID string) (*Settings, error)
	// Upsert validates and replaces the full row, dropping previous values absent
	// from the replacement. Returns the new revision. Unrecognized or invalid
	// values from a previously stored row are not retained by read-modify-write.
	Upsert(ctx context.Context, settings Settings) (revision int64, err error)
	// Delete succeeds even if the row is already absent.
	Delete(ctx context.Context, kind Kind, code, storeID string) error
}

// RawRepository is the storage boundary. Application callers use Repository.
type RawRepository interface {
	ListRaw(ctx context.Context, kind Kind) ([]Settings, error)
	GetRaw(ctx context.Context, kind Kind, code, storeID string) (*Settings, error)
	UpsertRaw(ctx context.Context, settings Settings) (revision int64, err error)
	DeleteRaw(ctx context.Context, kind Kind, code, storeID string) error
}

type schemaRepository struct {
	raw       RawRepository
	schemaFor func(Kind, string) Schema
}

// NewSchemaRepository applies the same validation and projection to any storage
// adapter. The lookup must support concurrent calls and return an empty schema
// for an unregistered method.
func NewSchemaRepository(raw RawRepository, schemaFor func(Kind, string) Schema) (Repository, error) {
	if raw == nil || schemaFor == nil {
		return nil, fmt.Errorf("checkout method repository requires storage and a schema lookup")
	}
	return &schemaRepository{raw: raw, schemaFor: schemaFor}, nil
}

func (r *schemaRepository) List(ctx context.Context, kind Kind) ([]Settings, error) {
	if !kind.IsValid() {
		return nil, apperror.Validation(fmt.Sprintf("invalid checkout method kind %q", kind))
	}
	rows, err := r.raw.ListRaw(ctx, kind)
	if err != nil {
		return nil, err
	}
	result := slices.Clone(rows)
	schemas := make(map[string]Schema)
	for i, row := range rows {
		schema, ok := schemas[row.Code]
		if !ok {
			schema = r.readSchema(ctx, row.Kind, row.Code)
			schemas[row.Code] = schema
		}
		result[i] = projectSettings(row, schema)
	}
	return result, nil
}

func (r *schemaRepository) Get(ctx context.Context, kind Kind, code, storeID string) (*Settings, error) {
	if err := validateKey(kind, code); err != nil {
		return nil, err
	}
	row, err := r.raw.GetRaw(ctx, kind, code, storeID)
	if err != nil || row == nil {
		return nil, err
	}
	projected := projectSettings(*row, r.readSchema(ctx, row.Kind, row.Code))
	return &projected, nil
}

func (r *schemaRepository) Upsert(ctx context.Context, settings Settings) (int64, error) {
	if err := settings.Normalize(); err != nil {
		return 0, err
	}
	schema, err := r.schema(settings.Kind, settings.Code)
	if err != nil {
		return 0, err
	}
	settings.Fields, err = schema.NormalizeFields(&settings)
	if err != nil {
		return 0, err
	}
	encoded, err := json.Marshal(settings.Fields)
	if err != nil {
		return 0, fmt.Errorf("encode checkout method fields: %w", err)
	}
	if len(encoded) > 64*1024 {
		return 0, apperror.Validation("checkout method fields exceed 64 KiB")
	}
	return r.raw.UpsertRaw(ctx, settings)
}

func (r *schemaRepository) Delete(ctx context.Context, kind Kind, code, storeID string) error {
	if err := validateKey(kind, code); err != nil {
		return err
	}
	return r.raw.DeleteRaw(ctx, kind, code, storeID)
}

func projectSettings(settings Settings, schema Schema) Settings {
	settings.Fields = schema.PublicFields(&settings)
	settings.Enabled = cloneSetting(settings.Enabled)
	settings.Title = cloneSetting(settings.Title)
	settings.SortOrder = cloneSetting(settings.SortOrder)
	settings.MinOrderTotal = cloneSetting(settings.MinOrderTotal)
	settings.MaxOrderTotal = cloneSetting(settings.MaxOrderTotal)
	if settings.AllowedCountries != nil {
		countries := slices.Clone(*settings.AllowedCountries)
		settings.AllowedCountries = &countries
	}
	return settings
}

func (r *schemaRepository) readSchema(ctx context.Context, kind Kind, code string) Schema {
	schema, err := r.schema(kind, code)
	if err != nil {
		slog.WarnContext(ctx, "ignoring custom checkout method fields for invalid schema", "kind", kind, "code", code, "err", err)
	}
	return schema
}

func (r *schemaRepository) schema(kind Kind, code string) (Schema, error) {
	schema := r.schemaFor(kind, code)
	if err := schema.Validate(); err != nil {
		return Schema{}, apperror.Wrap(apperror.CodeInternal, "invalid checkout method schema", err)
	}
	return schema, nil
}
