package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// pgTypeScanner decodes a PostgreSQL array column into dest when scanning.
// pgx's stdlib driver returns array columns as their raw text-literal wire
// form for any type it doesn't recognize as a scalar, so scanning into a
// []string field needs this wrapper; binding a Go slice as a query argument
// needs no such wrapper, since pgx encodes it directly.
//
// A fresh *pgtype.Map per call, not a shared package-level one: Map's
// first-use TypeForValue lazily builds and caches an internal reflect-type
// index with no locking, so a Map shared across concurrent requests would
// race on that first build (confirmed with `go test -race`). An unshared,
// call-local Map never has more than one goroutine touching it, so there's
// nothing to race — at the cost of one small allocation per scan, which is
// negligible next to the query itself.
func pgTypeScanner(dest any) sql.Scanner {
	return pgtype.NewMap().SQLScanner(dest)
}

// Compile-time check.
var _ shipping.ZoneRepository = (*ZoneRepo)(nil)

// ZoneRepo implements shipping.ZoneRepository using PostgreSQL.
type ZoneRepo struct {
	db *sql.DB
}

// NewZoneRepo returns a new ZoneRepo backed by db.
func NewZoneRepo(db *sql.DB) (*ZoneRepo, error) {
	if db == nil {
		return nil, fmt.Errorf("NewZoneRepo: nil *sql.DB")
	}
	return &ZoneRepo{db: db}, nil
}

// ── Zone operations ─────────────────────────────────────────────────────

// ListZones returns all shipping zones ordered by priority descending.
func (r *ZoneRepo) ListZones(ctx context.Context) ([]shipping.Zone, error) {
	const q = `SELECT id, name, countries, priority, active, free_shipping_threshold, free_shipping_currency, created_at, updated_at
		FROM shipping_zones ORDER BY priority DESC, name ASC`
	rows, err := r.db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("zone_repo: list: %w", err)
	}
	defer rows.Close()

	var zones []shipping.Zone
	for rows.Next() {
		var z shipping.Zone
		var thresholdAmount int64
		var thresholdCurrency string
		if err := rows.Scan(&z.ID, &z.Name, pgTypeScanner(&z.Countries),
			&z.Priority, &z.Active, &thresholdAmount, &thresholdCurrency, &z.CreatedAt, &z.UpdatedAt); err != nil {
			return nil, fmt.Errorf("zone_repo: list scan: %w", err)
		}
		if thresholdAmount > 0 && thresholdCurrency != "" {
			m, err := shared.NewMoney(thresholdAmount, thresholdCurrency)
			if err != nil {
				return nil, fmt.Errorf("zone_repo: threshold money: %w", err)
			}
			z.FreeShippingThreshold = m
		}
		zones = append(zones, z)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("zone_repo: list rows: %w", err)
	}
	return zones, nil
}

// FindZoneByID returns a zone by its ID. Returns (nil, nil) when not found.
func (r *ZoneRepo) FindZoneByID(ctx context.Context, id string) (*shipping.Zone, error) {
	if id == "" {
		return nil, fmt.Errorf("zone_repo: find: empty id")
	}
	const q = `SELECT id, name, countries, priority, active, free_shipping_threshold, free_shipping_currency, created_at, updated_at
		FROM shipping_zones WHERE id = $1`
	var z shipping.Zone
	var thresholdAmount int64
	var thresholdCurrency string
	err := r.db.QueryRowContext(ctx, q, id).Scan(&z.ID, &z.Name,
		pgTypeScanner(&z.Countries), &z.Priority, &z.Active, &thresholdAmount, &thresholdCurrency, &z.CreatedAt, &z.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("zone_repo: find by id: %w", err)
	}
	if thresholdAmount > 0 && thresholdCurrency != "" {
		m, err := shared.NewMoney(thresholdAmount, thresholdCurrency)
		if err != nil {
			return nil, fmt.Errorf("zone_repo: threshold money: %w", err)
		}
		z.FreeShippingThreshold = m
	}
	return &z, nil
}

// CreateZone persists a new shipping zone.
func (r *ZoneRepo) CreateZone(ctx context.Context, z *shipping.Zone) error {
	if z == nil {
		return fmt.Errorf("zone_repo: create: zone must not be nil")
	}
	const q = `INSERT INTO shipping_zones (id, name, countries, priority, active, free_shipping_threshold, free_shipping_currency, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`
	_, err := r.db.ExecContext(ctx, q, z.ID, z.Name, z.Countries,
		z.Priority, z.Active, z.FreeShippingThreshold.Amount(), z.FreeShippingThreshold.Currency(),
		z.CreatedAt, z.UpdatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return apperror.Conflict("shipping zone already exists")
		}
		return fmt.Errorf("zone_repo: create: %w", err)
	}
	return nil
}

// UpdateZone updates a shipping zone's mutable fields.
func (r *ZoneRepo) UpdateZone(ctx context.Context, z *shipping.Zone) error {
	if z == nil {
		return fmt.Errorf("zone_repo: update: zone must not be nil")
	}
	const q = `UPDATE shipping_zones SET name = $1, countries = $2, priority = $3, active = $4,
		free_shipping_threshold = $5, free_shipping_currency = $6, updated_at = $7
		WHERE id = $8`
	result, err := r.db.ExecContext(ctx, q, z.Name, z.Countries,
		z.Priority, z.Active, z.FreeShippingThreshold.Amount(), z.FreeShippingThreshold.Currency(),
		z.UpdatedAt, z.ID)
	if err != nil {
		return fmt.Errorf("zone_repo: update: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("zone_repo: update rows: %w", err)
	}
	if rows == 0 {
		return apperror.NotFound("shipping zone not found")
	}
	return nil
}

// DeleteZone removes a zone and its rate tiers (cascaded by FK).
func (r *ZoneRepo) DeleteZone(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("zone_repo: delete: empty id")
	}
	const q = `DELETE FROM shipping_zones WHERE id = $1`
	result, err := r.db.ExecContext(ctx, q, id)
	if err != nil {
		return fmt.Errorf("zone_repo: delete: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("zone_repo: delete rows: %w", err)
	}
	if rows == 0 {
		return apperror.NotFound("shipping zone not found")
	}
	return nil
}

// ── RateTier operations ─────────────────────────────────────────────────

// ListRateTiers returns all rate tiers for a zone ordered by min_grams.
func (r *ZoneRepo) ListRateTiers(ctx context.Context, zoneID string) ([]shipping.RateTier, error) {
	if zoneID == "" {
		return nil, fmt.Errorf("zone_repo: list rates: empty zone id")
	}
	const q = `SELECT id, zone_id, min_grams, max_grams, price, currency
		FROM shipping_rate_tiers WHERE zone_id = $1 ORDER BY min_grams ASC, id ASC`
	rows, err := r.db.QueryContext(ctx, q, zoneID)
	if err != nil {
		return nil, fmt.Errorf("zone_repo: list rates: %w", err)
	}
	defer rows.Close()

	var tiers []shipping.RateTier
	for rows.Next() {
		var rt shipping.RateTier
		var price int64
		var currency string
		if err := rows.Scan(&rt.ID, &rt.ZoneID, &rt.MinGrams, &rt.MaxGrams,
			&price, &currency); err != nil {
			return nil, fmt.Errorf("zone_repo: list rates scan: %w", err)
		}
		m, err := shared.NewMoney(price, currency)
		if err != nil {
			return nil, fmt.Errorf("zone_repo: rate tier money: %w", err)
		}
		rt.Price = m
		tiers = append(tiers, rt)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("zone_repo: list rates rows: %w", err)
	}
	return tiers, nil
}

// CreateRateTier persists a new rate tier.
func (r *ZoneRepo) CreateRateTier(ctx context.Context, rt *shipping.RateTier) error {
	if rt == nil {
		return fmt.Errorf("zone_repo: create rate: rate tier must not be nil")
	}
	// The kg columns are still written for rolling deploys (PR-2011).
	const q = `INSERT INTO shipping_rate_tiers (id, zone_id, min_grams, max_grams, min_weight, max_weight, price, currency)
		VALUES ($1, $2, $3::bigint, $4::bigint, $3::bigint::numeric / 1000, $4::bigint::numeric / 1000, $5, $6)`
	_, err := r.db.ExecContext(ctx, q, rt.ID, rt.ZoneID, rt.MinGrams, rt.MaxGrams,
		rt.Price.Amount(), rt.Price.Currency())
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return apperror.Conflict("rate tier already exists")
		}
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return apperror.Validation("shipping zone not found")
		}
		return fmt.Errorf("zone_repo: create rate: %w", err)
	}
	return nil
}

// UpdateRateTier updates a rate tier's fields.
func (r *ZoneRepo) UpdateRateTier(ctx context.Context, rt *shipping.RateTier) error {
	if rt == nil {
		return fmt.Errorf("zone_repo: update rate: rate tier must not be nil")
	}
	const q = `UPDATE shipping_rate_tiers SET zone_id = $1, min_grams = $2::bigint, max_grams = $3::bigint,
		min_weight = $2::bigint::numeric / 1000, max_weight = $3::bigint::numeric / 1000, price = $4, currency = $5
		WHERE id = $6`
	result, err := r.db.ExecContext(ctx, q, rt.ZoneID, rt.MinGrams, rt.MaxGrams,
		rt.Price.Amount(), rt.Price.Currency(), rt.ID)
	if err != nil {
		return fmt.Errorf("zone_repo: update rate: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("zone_repo: update rate rows: %w", err)
	}
	if rows == 0 {
		return apperror.NotFound("rate tier not found")
	}
	return nil
}

// FindRateTierByID returns a rate tier by its ID. Returns (nil, nil) when not found.
func (r *ZoneRepo) FindRateTierByID(ctx context.Context, id string) (*shipping.RateTier, error) {
	if id == "" {
		return nil, fmt.Errorf("zone_repo: find rate: empty id")
	}
	const q = `SELECT id, zone_id, min_grams, max_grams, price, currency
		FROM shipping_rate_tiers WHERE id = $1`
	var rt shipping.RateTier
	var price int64
	var currency string
	err := r.db.QueryRowContext(ctx, q, id).Scan(&rt.ID, &rt.ZoneID, &rt.MinGrams, &rt.MaxGrams,
		&price, &currency)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("zone_repo: find rate by id: %w", err)
	}
	m, err := shared.NewMoney(price, currency)
	if err != nil {
		return nil, fmt.Errorf("zone_repo: rate tier money: %w", err)
	}
	rt.Price = m
	return &rt, nil
}

// DeleteRateTier removes a rate tier by ID.
func (r *ZoneRepo) DeleteRateTier(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("zone_repo: delete rate: empty id")
	}
	const q = `DELETE FROM shipping_rate_tiers WHERE id = $1`
	result, err := r.db.ExecContext(ctx, q, id)
	if err != nil {
		return fmt.Errorf("zone_repo: delete rate: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("zone_repo: delete rate rows: %w", err)
	}
	if rows == 0 {
		return apperror.NotFound("rate tier not found")
	}
	return nil
}
