package postgres

import (
	"sort"
	"strings"
	"testing"

	domainadmin "github.com/akarso/shopanda/internal/domain/admin"
)

// PR-1918i2: the tables behind the audit links cover exactly the linked
// types, and the ones with a name exactly the named types.
func TestAuditResourceTables(t *testing.T) {
	var all, named []string
	for typ, tbl := range auditResourceTables {
		all = append(all, typ)
		if tbl.name != "" {
			named = append(named, typ)
		}
	}
	sorted := func(s []string) string {
		c := append([]string(nil), s...)
		sort.Strings(c)
		return strings.Join(c, " ")
	}
	if sorted(all) != sorted(domainadmin.LinkedResourceTypes) {
		t.Fatalf("tables %s, linked types %s", sorted(all), sorted(domainadmin.LinkedResourceTypes))
	}
	if sorted(named) != sorted(domainadmin.NamedResourceTypes) {
		t.Fatalf("named tables %s, named types %s", sorted(named), sorted(domainadmin.NamedResourceTypes))
	}
	if auditResourceTables["category"].uuid || !auditResourceTables["product"].uuid {
		t.Fatal("category ids are text, product ids UUIDs")
	}
}
