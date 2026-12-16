package admin

import "testing"

func TestParseAuditSort(t *testing.T) {
	cases := map[string]struct {
		sort AuditSort
		desc bool
	}{
		"":            {AuditSortCreatedAt, true},
		"created_at":  {AuditSortCreatedAt, false},
		"-created_at": {AuditSortCreatedAt, true},
		"action":      {AuditSortAction, false},
		"-admin":      {AuditSortAdmin, true},
		"result":      {AuditSortResult, false},
	}
	for raw, want := range cases {
		s, desc, err := ParseAuditSort(raw)
		if err != nil || s != want.sort || desc != want.desc {
			t.Fatalf("ParseAuditSort(%q) = %q %v %v", raw, s, desc, err)
		}
	}
	for _, raw := range []string{"time", "-", "--action", " admin", "resource_type"} {
		if _, _, err := ParseAuditSort(raw); err == nil || err.Error() != "sort must be created_at, action, admin or result (prefix - for descending)" {
			t.Fatalf("ParseAuditSort(%q) err = %v", raw, err)
		}
	}
}

func TestIsViewAction(t *testing.T) {
	for _, a := range []string{"product.read", "order.list", "product.voucher_settings.get", "cache.stats", "x.y.read"} {
		if !IsViewAction(a) {
			t.Fatalf("%q is a view", a)
		}
	}
	for _, a := range []string{"product.update", "audit.export", "read", "product.reader", "stats", "", "product.read.update"} {
		if IsViewAction(a) {
			t.Fatalf("%q is not a view", a)
		}
	}
}
