package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1918e: name search, active and window filters, every sort both ways
// with missing dates placed and stable ties, and batch activate/deactivate.
func TestPromotionRepo_Grid(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	repo, err := postgres.NewPromotionRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tag := id.New()[:8]
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	at := func(d time.Duration) *time.Time { v := now.Add(d); return &v }
	add := func(name string, active bool, start, end *time.Time, created time.Time) string {
		t.Helper()
		pid := id.New()
		if _, err := db.Exec(`INSERT INTO promotions (id, name, type, active, start_at, end_at, created_at, updated_at) VALUES ($1, $2, 'cart', $3, $4, $5, $6, $6)`,
			pid, name+" "+tag, active, start, end, created); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec(`DELETE FROM promotions WHERE id = $1`, pid) })
		return pid
	}
	a := add("Alpha", true, nil, nil, base)
	b := add("beta_%", false, at(day), nil, base.Add(time.Hour))
	c := add("Gamma", true, at(-2*day), at(-day), base.Add(2*time.Hour))
	d := add("delta", true, at(-day), at(day), base.Add(2*time.Hour))
	order := func(x, y string) (string, string) {
		if y < x {
			return y, x
		}
		return x, y
	}
	cdLo, cdHi := order(c, d) // same created_at
	abLo, abHi := order(a, b) // both without an end

	list := func(f promotion.GridFilter) []string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 100
		}
		if f.Name == "" {
			f.Name = tag
		}
		if f.Now.IsZero() {
			f.Now = now
		}
		rows, err := repo.ListPromotionGrid(ctx, f)
		if err != nil {
			t.Fatalf("ListPromotionGrid(%+v): %v", f, err)
		}
		n, err := repo.CountPromotionGrid(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		if f.Offset == 0 && n != len(rows) {
			t.Fatalf("Count(%+v) = %d, List = %d", f, n, len(rows))
		}
		out := []string{}
		for _, r := range rows {
			out = append(out, r.ID)
		}
		return out
	}
	eq := func(label string, got []string, want ...string) {
		t.Helper()
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
	}
	yes, no := true, false

	eq("created asc", list(promotion.GridFilter{}), a, b, cdLo, cdHi)
	eq("created desc", list(promotion.GridFilter{Desc: true}), cdHi, cdLo, b, a)
	eq("name asc (case ignored)", list(promotion.GridFilter{Sort: promotion.SortName}), a, b, d, c)
	eq("name desc", list(promotion.GridFilter{Sort: promotion.SortName, Desc: true}), c, d, b, a)
	eq("start asc: none first", list(promotion.GridFilter{Sort: promotion.SortStartAt}), a, c, d, b)
	eq("start desc: none last", list(promotion.GridFilter{Sort: promotion.SortStartAt, Desc: true}), b, d, c, a)
	eq("end asc: none last", list(promotion.GridFilter{Sort: promotion.SortEndAt}), c, d, abLo, abHi)
	eq("end desc: none first", list(promotion.GridFilter{Sort: promotion.SortEndAt, Desc: true}), abHi, abLo, d, c)
	eq("page", list(promotion.GridFilter{Offset: 1, Limit: 2}), b, cdLo)
	eq("name part, case ignored", list(promotion.GridFilter{Name: "BETA_% " + tag}), b)
	eq("name _ literal", list(promotion.GridFilter{Name: "ha_" + tag}))
	eq("active", list(promotion.GridFilter{Active: &yes}), a, cdLo, cdHi)
	eq("inactive", list(promotion.GridFilter{Active: &no}), b)
	eq("current", list(promotion.GridFilter{Window: promotion.WindowCurrent}), a, d)
	eq("scheduled", list(promotion.GridFilter{Window: promotion.WindowScheduled}), b)
	eq("expired", list(promotion.GridFilter{Window: promotion.WindowExpired}), c)
	eq("ends now: still current", list(promotion.GridFilter{Window: promotion.WindowCurrent, Now: now.Add(day)}), a, b, d)
	eq("starts now: current (c ends then: still current)", list(promotion.GridFilter{Window: promotion.WindowCurrent, Now: now.Add(-day)}), a, cdLo, cdHi)
	eq("starts now: not scheduled", list(promotion.GridFilter{Window: promotion.WindowScheduled, Now: now.Add(day)}))
	eq("name trimmed", list(promotion.GridFilter{Name: "  alpha " + tag + "  "}), a)
	eq("active and current", list(promotion.GridFilter{Active: &yes, Window: promotion.WindowCurrent}), a, d)

	rows, err := repo.ListPromotionGrid(ctx, promotion.GridFilter{Name: "alpha " + tag, Limit: 10})
	if err != nil || len(rows) != 1 || rows[0].Name != "Alpha "+tag || !rows[0].Active || rows[0].Type != "cart" || rows[0].StartAt != nil || !rows[0].CreatedAt.Equal(base) {
		t.Fatalf("row: %+v %v", rows, err)
	}
	for _, f := range []promotion.GridFilter{{Limit: 0}, {Limit: 201}, {Limit: 1, Offset: -1}} {
		if _, err := repo.ListPromotionGrid(ctx, f); err == nil {
			t.Errorf("%+v: want error", f)
		}
	}
	// PR-2152: admin grids page up to 200.
	if _, err := repo.ListPromotionGrid(ctx, promotion.GridFilter{Limit: 200}); err != nil {
		t.Errorf("limit 200: %v", err)
	}

	// Batch: an unknown id refuses the batch and nothing is written.
	unknown := id.New()
	err = repo.SetPromotionsActive(ctx, []string{c, unknown}, false)
	var refused *promotion.BatchRefusedError
	if !errors.As(err, &refused) || len(refused.Rows) != 1 || refused.Rows[0] != (promotion.BatchRowError{PromotionID: unknown, Message: "promotion not found"}) {
		t.Fatalf("unknown: %v", err)
	}
	eq("nothing written", list(promotion.GridFilter{Active: &no}), b)

	updated := func(pid string) time.Time {
		t.Helper()
		var u time.Time
		if err := db.QueryRow(`SELECT updated_at FROM promotions WHERE id = $1`, pid).Scan(&u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	if err := repo.SetPromotionsActive(ctx, []string{a, b}, false); err != nil {
		t.Fatal(err)
	}
	eq("deactivated", list(promotion.GridFilter{Active: &no}), a, b)
	if !updated(b).Equal(base.Add(time.Hour)) || updated(a).Equal(base) {
		t.Fatalf("only the changed row is touched: a %v, b %v", updated(a), updated(b))
	}
	if err := repo.SetPromotionsActive(ctx, []string{b, c}, true); err != nil {
		t.Fatal(err)
	}
	eq("activated", list(promotion.GridFilter{Active: &yes}), b, cdLo, cdHi)
}
