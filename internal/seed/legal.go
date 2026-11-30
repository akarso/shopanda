package seed

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

const legalPagePlaceholder = "<p>Replace this with your legal text.</p>"

type legalPageSpec struct {
	slug  string
	title string
}

func legalPageSpecs() []legalPageSpec {
	return []legalPageSpec{
		{slug: "about", title: "About"},
		{slug: "privacy", title: "Privacy"},
		{slug: "terms", title: "Terms"},
		{slug: "imprint", title: "Imprint"},
	}
}

// LegalPagesSeeder inserts the four placeholder CMS pages and footer menu
// links. An existing slug is left unchanged. An existing footer item with
// link_type=page and that page id is left unchanged (label and position
// included). A missing link is inserted, including after a merchant deletes
// the row and runs seed again.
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

	menus, err := postgres.NewMenuRepo(deps.DB)
	if err != nil {
		return fmt.Errorf("legal pages: %w", err)
	}
	footer, err := menus.FindByCode(ctx, "footer")
	if err != nil {
		return fmt.Errorf("legal pages: footer menu: %w", err)
	}
	if footer == nil || footer.Menu == nil {
		return fmt.Errorf("legal pages: footer menu not found")
	}

	next, err := nextMenuPosition(ctx, deps.DB, footer.Menu.ID())
	if err != nil {
		return err
	}

	pages, err := postgres.NewPageRepo(deps.DB)
	if err != nil {
		return fmt.Errorf("legal pages: %w", err)
	}
	for _, spec := range legalPageSpecs() {
		page, created, err := ensureLegalPage(ctx, pages, spec, store.Language)
		if err != nil {
			return err
		}
		if deps.Logger != nil {
			deps.Logger.Info("seed.legal.page", map[string]interface{}{
				"slug":    spec.slug,
				"created": created,
			})
		}

		inserted, err := insertFooterPageLink(ctx, deps.DB, footer.Menu.ID(), spec.title, page.ID(), next)
		if err != nil {
			return fmt.Errorf("legal pages: footer link %s: %w", spec.slug, err)
		}
		if inserted {
			next++
		}
		if deps.Logger != nil {
			deps.Logger.Info("seed.legal.menu", map[string]interface{}{
				"slug":     spec.slug,
				"inserted": inserted,
			})
		}
	}
	return nil
}

func ensureLegalPage(ctx context.Context, pages *postgres.PageRepo, spec legalPageSpec, language string) (*cms.Page, bool, error) {
	existing, err := pages.FindBySlug(ctx, spec.slug)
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
	if err := pages.Create(ctx, page); err != nil {
		var appErr *apperror.Error
		if errors.As(err, &appErr) && appErr.Code == apperror.CodeConflict {
			existing, findErr := pages.FindBySlug(ctx, spec.slug)
			if findErr != nil {
				return nil, false, fmt.Errorf("legal pages: find %s after conflict: %w", spec.slug, findErr)
			}
			if existing == nil {
				return nil, false, fmt.Errorf("legal pages: slug %s conflict but page missing", spec.slug)
			}
			return existing, false, nil
		}
		return nil, false, fmt.Errorf("legal pages: create %s: %w", spec.slug, err)
	}
	return page, true, nil
}

func nextMenuPosition(ctx context.Context, db *sql.DB, menuID string) (int, error) {
	var maxPos sql.NullInt64
	err := db.QueryRowContext(ctx, `SELECT MAX(position) FROM menu_items WHERE menu_id = $1`, menuID).Scan(&maxPos)
	if err != nil {
		return 0, fmt.Errorf("legal pages: footer position: %w", err)
	}
	if !maxPos.Valid {
		return 0, nil
	}
	return int(maxPos.Int64) + 1, nil
}

func insertFooterPageLink(ctx context.Context, db *sql.DB, menuID, label, pageID string, position int) (bool, error) {
	res, err := db.ExecContext(ctx, `
		INSERT INTO menu_items (id, menu_id, parent_id, label, link_type, link_target, position, is_active)
		SELECT $1, $2, NULL, $3, 'page', $4, $5, true
		WHERE NOT EXISTS (
			SELECT 1 FROM menu_items
			WHERE menu_id = $2 AND link_type = 'page' AND link_target = $4
		)`, id.New(), menuID, label, pageID, position)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}
