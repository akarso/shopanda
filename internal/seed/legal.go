package seed

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

const legalPagePlaceholder = "<p>Replace this with your legal text.</p>"

// footerMenuID is the row migration 053 inserts for code=footer.
const footerMenuID = "00000000-0000-4000-8000-000000000512"

type legalPageSpec struct {
	slug       string
	title      string
	menuItemID string
}

func legalPageSpecs() []legalPageSpec {
	return []legalPageSpec{
		{slug: "about", title: "About", menuItemID: "00000000-0000-4000-8000-000000000521"},
		{slug: "privacy", title: "Privacy", menuItemID: "00000000-0000-4000-8000-000000000522"},
		{slug: "terms", title: "Terms", menuItemID: "00000000-0000-4000-8000-000000000523"},
		{slug: "imprint", title: "Imprint", menuItemID: "00000000-0000-4000-8000-000000000524"},
	}
}

// LegalPagesSeeder inserts four inactive placeholder CMS pages and one footer
// menu row each. The menu row id is stable. Re-seed does not change an existing
// page or an existing row's label, position, parent, link type, or active flag.
// A slug rename is left in place: the footer row still points at that page, and
// the old slug is not created again. A deleted page is replaced and the same
// menu row's link_target is updated. A deleted menu row is inserted again.
type LegalPagesSeeder struct{}

func (s *LegalPagesSeeder) Name() string { return "legal-pages" }

func (s *LegalPagesSeeder) Seed(ctx context.Context, deps Deps) error {
	stores, err := postgres.NewStoreRepo(deps.DB)
	if err != nil {
		return fmt.Errorf("legal pages: %w", err)
	}
	store, err := stores.FindDefault(ctx)
	if err != nil {
		return fmt.Errorf("legal pages: default store: %w", err)
	}
	if store == nil {
		return fmt.Errorf("legal pages: default store not found")
	}

	tx, err := deps.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("legal pages: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := insertReservedFooter(ctx, tx); err != nil {
		if isUniqueViolation(err) {
			if deps.Logger != nil {
				deps.Logger.Info("seed.legal.footer.skip", map[string]interface{}{
					"reason": "reserved footer id already used",
				})
			}
			return nil
		}
		return fmt.Errorf("legal pages: footer menu: %w", err)
	}

	var menuID string
	err = tx.QueryRowContext(ctx, `SELECT id FROM menus WHERE code = 'footer' FOR UPDATE`).Scan(&menuID)
	if errors.Is(err, sql.ErrNoRows) {
		if deps.Logger != nil {
			deps.Logger.Info("seed.legal.footer.skip", map[string]interface{}{
				"reason": "footer menu not found",
			})
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("legal pages: footer menu: %w", err)
	}

	for _, spec := range legalPageSpecs() {
		if err := seedLegalPage(ctx, tx, deps, menuID, spec, store.Language); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("legal pages: commit: %w", err)
	}
	return nil
}

func insertReservedFooter(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO menus (id, code, title)
		VALUES ($1, 'footer', 'Footer Navigation')
		ON CONFLICT (code) DO NOTHING`, footerMenuID)
	return err
}

func seedLegalPage(ctx context.Context, tx *sql.Tx, deps Deps, menuID string, spec legalPageSpec, language string) error {
	item, err := findMenuItem(ctx, tx, spec.menuItemID)
	if err != nil {
		return err
	}
	if item != nil && item.LinkType() == cms.LinkTypePage {
		target, err := findPageByID(ctx, tx, item.LinkTarget())
		if err != nil {
			return err
		}
		if target != nil {
			if target.Slug() != spec.slug && deps.Logger != nil {
				deps.Logger.Info("seed.legal.page.slug_moved", map[string]interface{}{
					"slug":    spec.slug,
					"page_id": target.ID(),
				})
			}
			return nil
		}
		page, _, err := ensureLegalPage(ctx, tx, spec, language)
		if err != nil {
			return err
		}
		if page.ID() == item.LinkTarget() {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE menu_items
			SET link_target = $2, updated_at = now()
			WHERE id = $1`, spec.menuItemID, page.ID()); err != nil {
			return fmt.Errorf("legal pages: retarget %s: %w", spec.slug, err)
		}
		if deps.Logger != nil {
			deps.Logger.Info("seed.legal.menu.retarget", map[string]interface{}{
				"slug":    spec.slug,
				"page_id": page.ID(),
			})
		}
		return nil
	}

	page, created, err := ensureLegalPage(ctx, tx, spec, language)
	if err != nil {
		return err
	}
	if item != nil {
		return nil
	}

	label := spec.title
	if !created {
		if title := strings.TrimSpace(page.Title()); title != "" {
			label = title
		}
	}
	inserted, err := insertFooterPageLink(ctx, tx, menuID, spec, label, page.ID())
	if err != nil {
		return fmt.Errorf("legal pages: footer link %s: %w", spec.slug, err)
	}
	if deps.Logger != nil {
		deps.Logger.Info("seed.legal.menu", map[string]interface{}{
			"slug":     spec.slug,
			"inserted": inserted,
		})
	}
	return nil
}

func ensureLegalPage(ctx context.Context, tx *sql.Tx, spec legalPageSpec, language string) (*cms.Page, bool, error) {
	existing, err := findPageBySlug(ctx, tx, spec.slug)
	if err != nil {
		return nil, false, fmt.Errorf("legal pages: find %s: %w", spec.slug, err)
	}
	if existing != nil {
		return existing, false, nil
	}

	page, err := cms.NewPage(id.New(), spec.slug, spec.title, legalPagePlaceholder)
	if err != nil {
		return nil, false, fmt.Errorf("legal pages: new %s: %w", spec.slug, err)
	}
	page.SetLanguage(language)
	page.SetActive(false)

	if _, err := tx.ExecContext(ctx, "SAVEPOINT legal_page"); err != nil {
		return nil, false, fmt.Errorf("legal pages: savepoint: %w", err)
	}
	err = insertLegalPage(ctx, tx, page)
	if err == nil {
		if _, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT legal_page"); err != nil {
			return nil, false, fmt.Errorf("legal pages: release savepoint: %w", err)
		}
		return page, true, nil
	}
	if !isUniqueViolation(err) {
		return nil, false, fmt.Errorf("legal pages: create %s: %w", spec.slug, err)
	}
	if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT legal_page"); err != nil {
		return nil, false, fmt.Errorf("legal pages: rollback savepoint: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT legal_page"); err != nil {
		return nil, false, fmt.Errorf("legal pages: release savepoint: %w", err)
	}
	existing, err = findPageBySlug(ctx, tx, spec.slug)
	if err != nil {
		return nil, false, fmt.Errorf("legal pages: find %s after conflict: %w", spec.slug, err)
	}
	if existing == nil {
		return nil, false, fmt.Errorf("legal pages: slug %s conflict but page missing", spec.slug)
	}
	return existing, false, nil
}

func insertLegalPage(ctx context.Context, tx *sql.Tx, page *cms.Page) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO pages (id, slug, title, content, language, is_active, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		page.ID(), page.Slug(), page.Title(), page.Content(), page.Language(), page.IsActive(), page.CreatedAt(), page.UpdatedAt())
	return err
}

func insertFooterPageLink(ctx context.Context, tx *sql.Tx, menuID string, spec legalPageSpec, label, pageID string) (bool, error) {
	if _, err := cms.NewMenuItem(spec.menuItemID, menuID, "", label, cms.LinkTypePage, pageID, 0); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO menu_items (
			id, menu_id, parent_id, label, link_type, link_target, position, is_active, created_at, updated_at
		)
		SELECT $1, $2, NULL, $3, 'page', $4,
			COALESCE((SELECT MAX(position) FROM menu_items WHERE menu_id = $2), -1) + 1,
			true, now(), now()
		ON CONFLICT DO NOTHING`, spec.menuItemID, menuID, label, pageID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

func findPageBySlug(ctx context.Context, tx *sql.Tx, slug string) (*cms.Page, error) {
	return scanPage(tx.QueryRowContext(ctx, `
		SELECT id, slug, title, content, language, is_active, created_at, updated_at
		FROM pages WHERE slug = $1`, slug))
}

func findPageByID(ctx context.Context, tx *sql.Tx, pageID string) (*cms.Page, error) {
	return scanPage(tx.QueryRowContext(ctx, `
		SELECT id, slug, title, content, language, is_active, created_at, updated_at
		FROM pages WHERE id = $1`, pageID))
}

func scanPage(row *sql.Row) (*cms.Page, error) {
	var pageID, slug, title, content, language string
	var active bool
	var createdAt, updatedAt time.Time
	err := row.Scan(&pageID, &slug, &title, &content, &language, &active, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return cms.NewPageFromDB(pageID, slug, title, content, language, active, createdAt, updatedAt), nil
}

func findMenuItem(ctx context.Context, tx *sql.Tx, itemID string) (*cms.MenuItem, error) {
	var itemIDOut, menuID, label, linkType, linkTarget string
	var parent sql.NullString
	var position int
	var active bool
	var createdAt, updatedAt time.Time
	err := tx.QueryRowContext(ctx, `
		SELECT id, menu_id, parent_id, label, link_type, link_target, position, is_active, created_at, updated_at
		FROM menu_items WHERE id = $1`, itemID).Scan(
		&itemIDOut, &menuID, &parent, &label, &linkType, &linkTarget, &position, &active, &createdAt, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("legal pages: menu item %s: %w", itemID, err)
	}
	return cms.NewMenuItemFromDB(itemIDOut, menuID, parent.String, label, cms.LinkType(linkType), linkTarget, position, active, createdAt, updatedAt), nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
