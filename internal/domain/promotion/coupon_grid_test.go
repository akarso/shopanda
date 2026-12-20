package promotion

import "testing"

func TestParseCouponGridSort(t *testing.T) {
	for _, tc := range []struct {
		in   string
		sort CouponGridSort
		desc bool
		ok   bool
	}{
		{"", CouponSortCreatedAt, true, true},
		{"created_at", CouponSortCreatedAt, false, true},
		{"-created_at", CouponSortCreatedAt, true, true},
		{"usage_count", CouponSortUses, false, true},
		{"-usage_count", CouponSortUses, true, true},
		{"code", "", false, false},
		{"-", "", false, false},
		{"--usage_count", "", false, false},
	} {
		sort, desc, err := ParseCouponGridSort(tc.in)
		if (err == nil) != tc.ok || sort != tc.sort || desc != tc.desc {
			t.Errorf("ParseCouponGridSort(%q) = %q, %v, %v", tc.in, sort, desc, err)
		}
	}
}

func TestCouponBatchRefusedErrorText(t *testing.T) {
	one := &CouponBatchRefusedError{Rows: []CouponBatchRowError{{CouponID: "a"}}}
	if got, want := one.Error(), "1 coupon could not be changed; nothing was changed"; got != want {
		t.Errorf("one: %q, want %q", got, want)
	}
	two := &CouponBatchRefusedError{Rows: []CouponBatchRowError{{CouponID: "a"}, {CouponID: "b"}}}
	if got, want := two.Error(), "2 coupons could not be changed; nothing was changed"; got != want {
		t.Errorf("two: %q, want %q", got, want)
	}
}
