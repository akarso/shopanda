package checkoutmethod

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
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
		return nil, fmt.Errorf("invalid checkout method kind %q", kind)
	}
	rows, err := r.raw.ListRaw(ctx, kind)
	if err != nil {
		return nil, err
	}
	rows = slices.Clone(rows)
	for i := range rows {
		projected, err := r.project(rows[i])
		if err != nil {
			return nil, err
		}
		rows[i] = projected
	}
	return rows, nil
}

func (r *schemaRepository) Get(ctx context.Context, kind Kind, code, storeID string) (*Settings, error) {
	if err := validateKey(kind, code); err != nil {
		return nil, err
	}
	row, err := r.raw.GetRaw(ctx, kind, code, storeID)
	if err != nil || row == nil {
		return nil, err
	}
	projected, err := r.project(*row)
	if err != nil {
		return nil, err
	}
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
		return 0, fmt.Errorf("checkout method fields exceed 64 KiB")
	}
	return r.raw.UpsertRaw(ctx, settings)
}

func (r *schemaRepository) Delete(ctx context.Context, kind Kind, code, storeID string) error {
	if err := validateKey(kind, code); err != nil {
		return err
	}
	return r.raw.DeleteRaw(ctx, kind, code, storeID)
}

func (r *schemaRepository) project(settings Settings) (Settings, error) {
	schema, err := r.schema(settings.Kind, settings.Code)
	if err != nil {
		return Settings{}, err
	}
	settings.Fields = schema.PublicFields(&settings)
	return settings, nil
}

func (r *schemaRepository) schema(kind Kind, code string) (Schema, error) {
	schema := r.schemaFor(kind, code)
	if err := schema.Validate(); err != nil {
		return Schema{}, fmt.Errorf("invalid checkout method schema for %s/%s: %w", kind, code, err)
	}
	return schema, nil
}
