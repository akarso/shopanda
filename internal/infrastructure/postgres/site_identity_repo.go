package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/jackc/pgx/v5/pgconn"
)

// Compile-time check that SiteIdentityRepo implements store.SiteIdentityRepository.
var _ store.SiteIdentityRepository = (*SiteIdentityRepo)(nil)

// SiteIdentityRepo persists store branding rows.
type SiteIdentityRepo struct {
	db *sql.DB
}

// NewSiteIdentityRepo returns a SiteIdentityRepo backed by db.
func NewSiteIdentityRepo(db *sql.DB) (*SiteIdentityRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewSiteIdentityRepo: nil *sql.DB")
	}
	return &SiteIdentityRepo{db: db}, nil
}

func mapSiteIdentityExecError(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	switch pgErr.Code {
	case "23503":
		if pgErr.ConstraintName == "store_site_identities_logo_media_id_fkey" ||
			pgErr.ConstraintName == "store_site_identities_favicon_media_id_fkey" {
			return apperror.Validation("media asset not found")
		}
		return apperror.NotFound("store not found")
	case "23514":
		msg := "site identity constraint violation"
		if pgErr.ConstraintName != "" {
			msg = "site identity constraint violation: " + pgErr.ConstraintName
		}
		return apperror.Validation(msg)
	default:
		return err
	}
}

func nullMediaID(id string) interface{} {
	if id == "" {
		return nil
	}
	return id
}

func scanMediaID(ns sql.NullString) string {
	if !ns.Valid {
		return ""
	}
	return ns.String
}

const siteIdentitySelectCols = `store_id, title, tagline, logo_media_id, favicon_media_id, logo_cleared, favicon_cleared, updated_at`

// Get returns the branding row, or (nil, nil) when missing.
func (r *SiteIdentityRepo) Get(ctx context.Context, storeID string) (*store.SiteIdentity, error) {
	if storeID == "" {
		return nil, fmt.Errorf("site_identity_repo: get: empty store id")
	}
	q := `SELECT ` + siteIdentitySelectCols + ` FROM store_site_identities WHERE store_id = $1`
	var (
		sid, title, tagline string
		logoID, faviconID   sql.NullString
		logoCleared         bool
		faviconCleared      bool
		updatedAt           time.Time
	)
	err := r.db.QueryRowContext(ctx, q, storeID).Scan(
		&sid, &title, &tagline, &logoID, &faviconID, &logoCleared, &faviconCleared, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("site_identity_repo: get: %w", err)
	}
	return store.NewSiteIdentityFromDB(
		sid, title, tagline, scanMediaID(logoID), scanMediaID(faviconID),
		logoCleared, faviconCleared, updatedAt,
	), nil
}

type siteIdentityExec interface {
	ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
}

func saveSiteIdentity(ctx context.Context, ex siteIdentityExec, id store.SiteIdentity) error {
	const q = `
INSERT INTO store_site_identities (
    store_id, title, tagline, logo_media_id, favicon_media_id, logo_cleared, favicon_cleared, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (store_id) DO UPDATE SET
    title = EXCLUDED.title,
    tagline = EXCLUDED.tagline,
    logo_media_id = EXCLUDED.logo_media_id,
    favicon_media_id = EXCLUDED.favicon_media_id,
    logo_cleared = EXCLUDED.logo_cleared,
    favicon_cleared = EXCLUDED.favicon_cleared,
    updated_at = EXCLUDED.updated_at`
	_, err := ex.ExecContext(ctx, q,
		id.StoreID, id.Title, id.Tagline,
		nullMediaID(id.LogoMediaID), nullMediaID(id.FaviconMediaID),
		id.LogoCleared, id.FaviconCleared, id.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("site_identity_repo: save: %w", mapSiteIdentityExecError(err))
	}
	return nil
}

// Save upserts the branding row.
func (r *SiteIdentityRepo) Save(ctx context.Context, id store.SiteIdentity) error {
	return saveSiteIdentity(ctx, r.db, id)
}

// Mutate locks the branding row, applies fn, and saves in one transaction.
func (r *SiteIdentityRepo) Mutate(ctx context.Context, storeID string, fn func(current *store.SiteIdentity) (store.SiteIdentity, error)) (store.SiteIdentity, error) {
	if storeID == "" {
		return store.SiteIdentity{}, fmt.Errorf("site_identity_repo: mutate: empty store id")
	}
	if fn == nil {
		return store.SiteIdentity{}, fmt.Errorf("site_identity_repo: mutate: nil fn")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return store.SiteIdentity{}, fmt.Errorf("site_identity_repo: mutate: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var exists string
	err = tx.QueryRowContext(ctx, `SELECT id FROM stores WHERE id = $1 FOR SHARE`, storeID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return store.SiteIdentity{}, apperror.NotFound("store not found")
	}
	if err != nil {
		return store.SiteIdentity{}, fmt.Errorf("site_identity_repo: mutate: store: %w", err)
	}

	q := `SELECT ` + siteIdentitySelectCols + ` FROM store_site_identities WHERE store_id = $1 FOR UPDATE`
	var (
		sid, title, tagline string
		logoID, faviconID   sql.NullString
		logoCleared         bool
		faviconCleared      bool
		updatedAt           time.Time
	)
	err = tx.QueryRowContext(ctx, q, storeID).Scan(
		&sid, &title, &tagline, &logoID, &faviconID, &logoCleared, &faviconCleared, &updatedAt,
	)
	var current *store.SiteIdentity
	if errors.Is(err, sql.ErrNoRows) {
		current = nil
	} else if err != nil {
		return store.SiteIdentity{}, fmt.Errorf("site_identity_repo: mutate: lock: %w", err)
	} else {
		current = store.NewSiteIdentityFromDB(
			sid, title, tagline, scanMediaID(logoID), scanMediaID(faviconID),
			logoCleared, faviconCleared, updatedAt,
		)
	}

	next, err := fn(current)
	if err != nil {
		return store.SiteIdentity{}, err
	}
	if err := saveSiteIdentity(ctx, tx, next); err != nil {
		return store.SiteIdentity{}, err
	}
	if err := tx.Commit(); err != nil {
		return store.SiteIdentity{}, fmt.Errorf("site_identity_repo: mutate: commit: %w", err)
	}
	return next, nil
}
