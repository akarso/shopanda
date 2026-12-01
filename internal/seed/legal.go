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
// the old slug is not created again. A deleted page is replaced and that reserved
// row's link_target is updated when no other page link already uses the new id.
// Other stale page links are left alone. A reserved id that lives on another
// menu is ignored. A row whose link type is no longer page does not grow a new
// slug. A deleted menu row is inserted again.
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
		if deps.Logger != nil {
			deps.Logger.Info("seed.legal.store.skip", map[string]interface{}{
				"reason": "default store not found",
			})
		}
		return nil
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
	item, err := findFooterMenuItem(ctx, tx, menuID, spec.menuItemID)
	if err != nil {
		return err
	}
	if item != nil && item.LinkType() != cms.LinkTypePage {
		logLegal(deps, "seed.legal.menu.skip", map[string]interface{}{
			"slug":   spec.slug,
			"reason": "link type changed",
		})
		return nil
	}
	if item != nil {
		if !id.IsUUID(item.LinkTarget()) {
			logLegal(deps, "seed.legal.menu.skip", map[string]interface{}{
				"slug":   spec.slug,
				"reason": "target is not a page id",
			})
			return nil
		}
		target, err := findPageByID(ctx, tx, item.LinkTarget())
		if err != nil {
			return err
		}
		if target != nil {
			if target.Slug() != spec.slug {
				logLegal(deps, "seed.legal.page.slug_moved", map[string]interface{}{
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
		return retargetFooterPageLink(ctx, tx, deps, menuID, item.ID(), page.ID(), spec.slug, true)
	}

	page, created, err := ensureLegalPage(ctx, tx, spec, language)
	if err != nil {
		return err
	}
	if existingID, ok, err := footerPageLinkByTarget(ctx, tx, menuID, page.ID(), ""); err != nil {
		return err
	} else if ok {
		logLegal(deps, "seed.legal.menu.keep", map[string]interface{}{
			"slug":    spec.slug,
			"item_id": existingID,
		})
		return nil
	}

	insertID, err := footerInsertID(ctx, tx, spec.menuItemID)
	if err != nil {
		return err
	}
	lifted, err := liftChildrenOfDeadPageLinks(ctx, tx, menuID)
	if err != nil {
		return err
	}
	if lifted > 0 {
		logLegal(deps, "seed.legal.menu.lift", map[string]interface{}{
			"slug":  spec.slug,
			"count": lifted,
		})
	}
	label := spec.title
	if !created {
		if title := strings.TrimSpace(page.Title()); title != "" {
			label = title
		}
	}
	inserted, err := insertFooterPageLink(ctx, tx, menuID, insertID, label, page.ID())
	if err != nil {
		return fmt.Errorf("legal pages: footer link %s: %w", spec.slug, err)
	}
	logLegal(deps, "seed.legal.menu", map[string]interface{}{
		"slug":     spec.slug,
		"inserted": inserted,
	})
	return nil
}

func retargetFooterPageLink(ctx context.Context, tx *sql.Tx, deps Deps, menuID, itemID, pageID, slug string, dropIfBlocked bool) error {
	pageID = canonicalPageTarget(pageID)
	if !id.IsUUID(pageID) {
		logLegal(deps, "seed.legal.menu.skip", map[string]interface{}{
			"slug":   slug,
			"reason": "replacement page id is not a uuid",
		})
		return nil
	}
	otherID, blocked, err := footerPageLinkByTarget(ctx, tx, menuID, pageID, itemID)
	if err != nil {
		return err
	}
	if blocked {
		if dropIfBlocked {
			under, err := menuItemUnder(ctx, tx, itemID, otherID)
			if err != nil {
				return err
			}
			if under {
				if _, err := tx.ExecContext(ctx, `
					UPDATE menu_items
					SET parent_id = (SELECT parent_id FROM menu_items WHERE id = $1),
					    updated_at = now()
					WHERE parent_id = $1 AND menu_id = $2`, itemID, menuID); err != nil {
					return fmt.Errorf("legal pages: reparent %s: %w", slug, err)
				}
			} else if _, err := tx.ExecContext(ctx, `
				UPDATE menu_items AS child
				SET parent_id = CASE
				        WHEN child.id = $2 THEN (SELECT parent_id FROM menu_items WHERE id = $1)
				        ELSE $2
				    END,
				    updated_at = now()
				WHERE child.parent_id = $1 AND child.menu_id = $3`, itemID, otherID, menuID); err != nil {
				return fmt.Errorf("legal pages: reparent %s: %w", slug, err)
			}
			if _, err := tx.ExecContext(ctx, `
				DELETE FROM menu_items WHERE id = $1 AND menu_id = $2`, itemID, menuID); err != nil {
				return fmt.Errorf("legal pages: drop dangling %s: %w", slug, err)
			}
		}
		logLegal(deps, "seed.legal.menu.skip", map[string]interface{}{
			"slug":    slug,
			"reason":  "page link already exists",
			"item_id": otherID,
		})
		return nil
	}

	if _, err := tx.ExecContext(ctx, "SAVEPOINT legal_retarget"); err != nil {
		return fmt.Errorf("legal pages: retarget savepoint: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE menu_items
		SET link_target = $2, updated_at = now()
		WHERE id = $1 AND menu_id = $3`, itemID, pageID, menuID)
	if err != nil {
		if _, rbErr := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT legal_retarget"); rbErr != nil {
			return fmt.Errorf("legal pages: retarget rollback: %w", rbErr)
		}
		if _, rbErr := tx.ExecContext(ctx, "RELEASE SAVEPOINT legal_retarget"); rbErr != nil {
			return fmt.Errorf("legal pages: retarget release: %w", rbErr)
		}
		if isUniqueViolation(err) {
			logLegal(deps, "seed.legal.menu.skip", map[string]interface{}{
				"slug":   slug,
				"reason": "page link already exists",
			})
			return nil
		}
		return fmt.Errorf("legal pages: retarget %s: %w", slug, err)
	}
	if _, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT legal_retarget"); err != nil {
		return fmt.Errorf("legal pages: retarget release: %w", err)
	}
	logLegal(deps, "seed.legal.menu.retarget", map[string]interface{}{
		"slug":    slug,
		"page_id": pageID,
		"item_id": itemID,
	})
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

func insertFooterPageLink(ctx context.Context, tx *sql.Tx, menuID, itemID, label, pageID string) (bool, error) {
	pageID = canonicalPageTarget(pageID)
	if _, err := cms.NewMenuItem(itemID, menuID, "", label, cms.LinkTypePage, pageID, 0); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO menu_items (
			id, menu_id, parent_id, label, link_type, link_target, position, is_active, created_at, updated_at
		)
		SELECT $1, $2, NULL, $3, 'page', $4,
			COALESCE((SELECT MAX(position) FROM menu_items WHERE menu_id = $2), -1) + 1,
			true, now(), now()
		ON CONFLICT DO NOTHING`, itemID, menuID, label, pageID)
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
	if !id.IsUUID(pageID) {
		return nil, nil
	}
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

func findFooterMenuItem(ctx context.Context, tx *sql.Tx, menuID, itemID string) (*cms.MenuItem, error) {
	var itemIDOut, gotMenuID, label, linkType, linkTarget string
	var parent sql.NullString
	var position int
	var active bool
	var createdAt, updatedAt time.Time
	err := tx.QueryRowContext(ctx, `
		SELECT id, menu_id, parent_id, label, link_type, link_target, position, is_active, created_at, updated_at
		FROM menu_items WHERE id = $1 AND menu_id = $2`, itemID, menuID).Scan(
		&itemIDOut, &gotMenuID, &parent, &label, &linkType, &linkTarget, &position, &active, &createdAt, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("legal pages: menu item %s: %w", itemID, err)
	}
	return cms.NewMenuItemFromDB(itemIDOut, gotMenuID, parent.String, label, cms.LinkType(linkType), linkTarget, position, active, createdAt, updatedAt), nil
}

func footerPageLinkByTarget(ctx context.Context, tx *sql.Tx, menuID, pageID, excludeID string) (string, bool, error) {
	if !id.IsUUID(pageID) {
		return "", false, nil
	}
	var itemID string
	err := tx.QueryRowContext(ctx, `
		SELECT id::text
		FROM menu_items
		WHERE menu_id = $1
		  AND link_type = 'page'
		  AND lower(link_target) = lower($2)
		  AND id::text <> $3
		ORDER BY position ASC, created_at ASC, id ASC
		LIMIT 1`, menuID, canonicalPageTarget(pageID), excludeID).Scan(&itemID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("legal pages: page link lookup: %w", err)
	}
	return itemID, true, nil
}

func menuItemUnder(ctx context.Context, tx *sql.Tx, rootID, nodeID string) (bool, error) {
	current := nodeID
	seen := map[string]struct{}{}
	for current != "" {
		if _, ok := seen[current]; ok {
			return false, nil
		}
		seen[current] = struct{}{}
		if current == rootID {
			return true, nil
		}
		var parent sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT parent_id::text FROM menu_items WHERE id = $1`, current).Scan(&parent)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("legal pages: parent of %s: %w", current, err)
		}
		current = parent.String
	}
	return false, nil
}

func liftChildrenOfDeadPageLinks(ctx context.Context, tx *sql.Tx, menuID string) (int, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, parent_id::text, link_type, link_target
		FROM menu_items
		WHERE menu_id = $1`, menuID)
	if err != nil {
		return 0, fmt.Errorf("legal pages: dead page links: %w", err)
	}
	type menuNode struct {
		id, parent, linkType, target string
	}
	var nodes []menuNode
	for rows.Next() {
		var item menuNode
		var parent sql.NullString
		if err := rows.Scan(&item.id, &parent, &item.linkType, &item.target); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("legal pages: dead page links: %w", err)
		}
		item.parent = parent.String
		nodes = append(nodes, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, fmt.Errorf("legal pages: dead page links: %w", err)
	}
	if err := rows.Close(); err != nil {
		return 0, fmt.Errorf("legal pages: dead page links: %w", err)
	}

	reserved := map[string]struct{}{}
	for _, spec := range legalPageSpecs() {
		reserved[spec.menuItemID] = struct{}{}
	}
	dead := map[string]string{}
	for _, item := range nodes {
		if item.linkType != string(cms.LinkTypePage) {
			continue
		}
		if _, ok := reserved[item.id]; ok || !id.IsUUID(item.target) {
			continue
		}
		page, err := findPageByID(ctx, tx, item.target)
		if err != nil {
			return 0, err
		}
		if page == nil {
			dead[item.id] = item.parent
		}
	}
	if len(dead) == 0 {
		return 0, nil
	}

	lifted := 0
	for _, item := range nodes {
		if _, ok := dead[item.parent]; !ok || item.id == item.parent {
			continue
		}
		next := anchorAboveDead(dead, item.parent)
		if next == item.id {
			continue
		}
		var parentArg any
		if next != "" {
			parentArg = next
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE menu_items
			SET parent_id = $2, updated_at = now()
			WHERE id = $1 AND menu_id = $3`, item.id, parentArg, menuID); err != nil {
			return lifted, fmt.Errorf("legal pages: lift %s: %w", item.id, err)
		}
		lifted++
	}
	return lifted, nil
}

func anchorAboveDead(dead map[string]string, parent string) string {
	current := parent
	seen := map[string]struct{}{}
	for {
		if current == "" {
			return ""
		}
		if _, ok := seen[current]; ok {
			return ""
		}
		seen[current] = struct{}{}
		next, isDead := dead[current]
		if !isDead {
			return current
		}
		current = next
	}
}

func footerInsertID(ctx context.Context, tx *sql.Tx, reservedID string) (string, error) {
	var exists bool
	err := tx.QueryRowContext(ctx, `SELECT true FROM menu_items WHERE id = $1`, reservedID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return reservedID, nil
	}
	if err != nil {
		return "", fmt.Errorf("legal pages: reserved item %s: %w", reservedID, err)
	}
	return id.New(), nil
}

func canonicalPageTarget(pageID string) string {
	pageID = strings.TrimSpace(pageID)
	if id.IsUUID(pageID) {
		return strings.ToLower(pageID)
	}
	return pageID
}

func logLegal(deps Deps, event string, fields map[string]interface{}) {
	if deps.Logger != nil {
		deps.Logger.Info(event, fields)
	}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
