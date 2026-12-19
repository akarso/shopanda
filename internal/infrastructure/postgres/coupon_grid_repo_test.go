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

// PR-1918e2: code search, active filter, both sorts both ways with stable
// ties, the promotion name, and batch activate/deactivate/delete.
func TestCouponRepo_Grid(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	repo, err := postgres.NewCouponRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	promoID := seedPromotion(t, db)
	t.Cleanup(func() { db.Exec(`DELETE FROM promotions WHERE id = $1`, promoID) })
	var promoName string
	if err := db.QueryRow(`SELECT name FROM promotions WHERE id = $1`, promoID).Scan(&promoName); err != nil {
		t.Fatal(err)
	}
	tag := strings.ToUpper(id.New()[:8])
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	add := func(cid, prefix string, active bool, uses int, created time.Time) string {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO coupons (id, code, promotion_id, usage_limit, usage_count, active, created_at, updated_at) VALUES ($1, $2, $3, 10, $4, $5, $6, $6)`,
			cid, prefix+"-"+tag, promoID, uses, active, created); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec(`DELETE FROM coupons WHERE id = $1`, cid) })
		return cid
	}
	// a and c share their uses; a is older but has the larger id, so only
	// the created_at tie-break puts a first.
	acLo, acHi := id.New(), id.New()
	if acHi < acLo {
		acLo, acHi = acHi, acLo
	}
	a := add(acHi, "SPRING", true, 5, base)
	b := add(id.New(), "SUMMER", false, 0, base.Add(time.Hour))
	c := add(acLo, "AUTUMN", true, 5, base.Add(2*time.Hour))
	d := add(id.New(), "WINTER", true, 2, base.Add(2*time.Hour))
	order := func(x, y string) (string, string) {
		if y < x {
			return y, x
		}
		return x, y
	}
	cdLo, cdHi := order(c, d) // same created_at

	list := func(f promotion.CouponGridFilter) []string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 100
		}
		if f.Code == "" {
			f.Code = tag
		}
		rows, err := repo.ListCouponGrid(ctx, f)
		if err != nil {
			t.Fatalf("ListCouponGrid(%+v): %v", f, err)
		}
		n, err := repo.CountCouponGrid(ctx, f)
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

	eq("created asc", list(promotion.CouponGridFilter{}), a, b, cdLo, cdHi)
	eq("created desc", list(promotion.CouponGridFilter{Desc: true}), cdHi, cdLo, b, a)
	eq("uses asc: ties by created", list(promotion.CouponGridFilter{Sort: promotion.CouponSortUses}), b, d, a, c)
	eq("uses desc", list(promotion.CouponGridFilter{Sort: promotion.CouponSortUses, Desc: true}), c, a, d, b)
	eq("page", list(promotion.CouponGridFilter{Offset: 1, Limit: 2}), b, cdLo)
	eq("code part, case ignored", list(promotion.CouponGridFilter{Code: "summer-" + strings.ToLower(tag)}), b)
	eq("code trimmed", list(promotion.CouponGridFilter{Code: "  spring-" + tag + "  "}), a)
	eq("code _ literal", list(promotion.CouponGridFilter{Code: "G_" + tag}))
	eq("active", list(promotion.CouponGridFilter{Active: &yes}), a, cdLo, cdHi)
	eq("inactive", list(promotion.CouponGridFilter{Active: &no}), b)

	rows, err := repo.ListCouponGrid(ctx, promotion.CouponGridFilter{Code: "SPRING-" + tag, Limit: 10})
	if err != nil || len(rows) != 1 || rows[0].Code != "SPRING-"+tag || rows[0].PromotionID != promoID || rows[0].PromotionName != promoName ||
		rows[0].UsageLimit != 10 || rows[0].UsageCount != 5 || !rows[0].Active || !rows[0].CreatedAt.Equal(base) || !rows[0].UpdatedAt.Equal(base) {
		t.Fatalf("row: %+v %v", rows, err)
	}
	for _, f := range []promotion.CouponGridFilter{{Limit: 0}, {Limit: 201}, {Limit: 1, Offset: -1}} {
		if _, err := repo.ListCouponGrid(ctx, f); err == nil {
			t.Errorf("%+v: want error", f)
		}
	}
	// PR-2152: admin grids page up to 200.
	if _, err := repo.ListCouponGrid(ctx, promotion.CouponGridFilter{Limit: 200}); err != nil {
		t.Errorf("limit 200: %v", err)
	}

	// Batch: an unknown id refuses the batch and nothing is written.
	unknown := id.New()
	var refused *promotion.CouponBatchRefusedError
	_, err = repo.SetCouponsActive(ctx, []string{c, unknown}, false)
	if !errors.As(err, &refused) || len(refused.Rows) != 1 || refused.Rows[0] != (promotion.CouponBatchRowError{CouponID: unknown, Message: "coupon not found"}) {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := repo.DeleteCoupons(ctx, []string{a, unknown}); !errors.As(err, &refused) {
		t.Fatalf("unknown delete: %v", err)
	}
	eq("nothing written", list(promotion.CouponGridFilter{Active: &no}), b)
	eq("nothing deleted", list(promotion.CouponGridFilter{}), a, b, cdLo, cdHi)

	updated := func(cid string) time.Time {
		t.Helper()
		var u time.Time
		if err := db.QueryRow(`SELECT updated_at FROM coupons WHERE id = $1`, cid).Scan(&u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	codes, err := repo.SetCouponsActive(ctx, []string{b, a}, false)
	if err != nil || strings.Join(codes, ",") != "SUMMER-"+tag+",SPRING-"+tag {
		t.Fatalf("deactivate: %v %v", codes, err)
	}
	eq("deactivated", list(promotion.CouponGridFilter{Active: &no}), a, b)
	if !updated(b).Equal(base.Add(time.Hour)) || updated(a).Equal(base) {
		t.Fatalf("only the changed row is touched: a %v, b %v", updated(a), updated(b))
	}
	if _, err := repo.SetCouponsActive(ctx, []string{b, c}, true); err != nil {
		t.Fatal(err)
	}
	eq("activated", list(promotion.CouponGridFilter{Active: &yes}), b, cdLo, cdHi)

	codes, err = repo.DeleteCoupons(ctx, []string{d, a})
	if err != nil || strings.Join(codes, ",") != "WINTER-"+tag+",SPRING-"+tag {
		t.Fatalf("delete: %v %v", codes, err)
	}
	eq("deleted", list(promotion.CouponGridFilter{}), b, c)

	// A failed write rolls the batch back. A trigger refuses deleting this
	// test's c only.
	if _, err := db.Exec(`CREATE OR REPLACE FUNCTION coupon_grid_test_block() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'blocked'; END $$`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec(`DROP FUNCTION IF EXISTS coupon_grid_test_block()`) })
	if _, err := db.Exec(`CREATE TRIGGER coupon_grid_test_block_` + strings.ToLower(tag) + ` BEFORE DELETE ON coupons FOR EACH ROW
		WHEN (OLD.code = 'AUTUMN-` + tag + `') EXECUTE FUNCTION coupon_grid_test_block()`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Exec(`DROP TRIGGER IF EXISTS coupon_grid_test_block_` + strings.ToLower(tag) + ` ON coupons`)
	})
	if codes, err := repo.DeleteCoupons(ctx, []string{b, c}); err == nil || codes != nil {
		t.Fatalf("blocked delete: %v %v", codes, err)
	}
	eq("rolled back", list(promotion.CouponGridFilter{}), b, c)
}
