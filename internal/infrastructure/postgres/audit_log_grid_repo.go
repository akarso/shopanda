package postgres

import (
	"context"
	"fmt"
	"strings"

	domainadmin "github.com/akarso/shopanda/internal/domain/admin"
	"github.com/akarso/shopanda/internal/platform/id"
)

var _ domainadmin.AuditLogGridReader = (*AuditLogRepo)(nil)

// viewActionPattern matches the actions Hide views leaves out.
var viewActionPattern = `\.(` + strings.Join(domainadmin.ViewActionSuffixes, "|") + `)$`

// auditLogWhere is the WHERE clause of the list and its count (PR-1918i),
// over admin_audit_log a; "" without filters.
func auditLogWhere(f domainadmin.AuditLogFilter, args *gridArgs) string {
	var conds []string
	if v := strings.TrimSpace(f.Action); v != "" {
		conds = append(conds, "a.action = "+args.add(v))
	}
	if v := strings.TrimSpace(f.ResourceType); v != "" {
		conds = append(conds, "a.resource_type = "+args.add(v))
	}
	if v := strings.TrimSpace(f.ResourceID); v != "" {
		conds = append(conds, "a.resource_id = "+args.add(v))
	}
	if f.From != nil {
		conds = append(conds, "a.created_at >= "+args.add(f.From.UTC()))
	}
	if f.To != nil {
		conds = append(conds, "a.created_at <= "+args.add(f.To.UTC()))
	}
	if v := strings.TrimSpace(f.ActionSearch); v != "" {
		conds = append(conds, "(a.action ILIKE "+args.add("%"+escapeLike(v)+"%")+` ESCAPE '\'`+
			" OR a.action = ANY("+args.add(f.ActionCodes)+"::text[]))")
	}
	if v := strings.TrimSpace(f.Resource); v != "" {
		conds = append(conds, auditResourceWhere(v, args))
	}
	if v := strings.TrimSpace(f.Admin); v != "" {
		p := args.add("%" + escapeLike(v) + "%")
		conds = append(conds, "(a.admin_id ILIKE "+p+` ESCAPE '\'`+
			" OR a.admin_id IN (SELECT id::text FROM customers WHERE email ILIKE "+p+` ESCAPE '\'`+
			" OR (first_name || ' ' || last_name) ILIKE "+p+` ESCAPE '\'))`)
	}
	if f.Result != "" {
		conds = append(conds, "a.result = "+args.add(f.Result))
	}
	if f.ExcludeReads {
		conds = append(conds, "a.action !~ "+args.add(viewActionPattern))
	}
	if len(conds) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(conds, " AND ")
}

// auditLogOrder is the ORDER BY: the sort key, then newest first and id.
// Sorting by admin needs customers joined as c.
func auditLogOrder(f domainadmin.AuditLogFilter) string {
	dir := " ASC"
	if f.Desc {
		dir = " DESC"
	}
	switch f.Sort {
	case domainadmin.AuditSortAction:
		return " ORDER BY a.action" + dir + ", a.created_at DESC, a.id DESC"
	case domainadmin.AuditSortAdmin:
		return " ORDER BY lower(coalesce(c.email, a.admin_id))" + dir + ", a.created_at DESC, a.id DESC"
	case domainadmin.AuditSortResult:
		return " ORDER BY a.result" + dir + ", a.created_at DESC, a.id DESC"
	case domainadmin.AuditSortCreatedAt:
		return " ORDER BY a.created_at" + dir + ", a.id" + dir
	}
	return " ORDER BY a.created_at DESC, a.id DESC"
}

// CountAuditLog counts the entries the filter keeps (paging ignored).
func (r *AuditLogRepo) CountAuditLog(ctx context.Context, f domainadmin.AuditLogFilter) (int, error) {
	var args gridArgs
	var n int
	q := "SELECT count(*) FROM admin_audit_log a" + auditLogWhere(f, &args)
	if err := r.db.QueryRowContext(ctx, q, args.vals...).Scan(&n); err != nil {
		return 0, fmt.Errorf("audit_log_repo: count: %w", err)
	}
	return n, nil
}

// ListAuditFacets lists the distinct actions and resource types in the log,
// up to limit each, in order. Loose index scans over the action and
// resource indexes: one probe per value, not a read of the table.
func (r *AuditLogRepo) ListAuditFacets(ctx context.Context, limit int) (domainadmin.AuditFacets, error) {
	out := domainadmin.AuditFacets{Actions: []string{}, ResourceTypes: []string{}}
	if limit <= 0 {
		return out, nil
	}
	var err error
	if out.Actions, err = r.distinct(ctx, "action", limit); err != nil {
		return domainadmin.AuditFacets{}, err
	}
	if out.ResourceTypes, err = r.distinct(ctx, "resource_type", limit); err != nil {
		return domainadmin.AuditFacets{}, err
	}
	return out, nil
}

// distinct is the loose index scan of one column (action or
// resource_type); blank values are left out.
func (r *AuditLogRepo) distinct(ctx context.Context, col string, limit int) ([]string, error) {
	q := `WITH RECURSIVE t(v) AS (
			(SELECT ` + col + ` FROM admin_audit_log WHERE ` + col + ` > '' ORDER BY ` + col + ` LIMIT 1)
			UNION ALL
			SELECT (SELECT a.` + col + ` FROM admin_audit_log a WHERE a.` + col + ` > t.v ORDER BY a.` + col + ` LIMIT 1)
			FROM t WHERE t.v IS NOT NULL
		)
		SELECT v FROM t WHERE v IS NOT NULL LIMIT $1`
	rows, err := r.db.QueryContext(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("audit_log_repo: list %s values: %w", col, err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("audit_log_repo: list %s values scan: %w", col, err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("audit_log_repo: list %s values rows: %w", col, err)
	}
	return out, nil
}

// AdminNames returns the name and email of the account behind each admin
// id. Ids that are not UUIDs ("system", "unknown") are skipped; they are
// joined into an array literal, so only UUIDs may reach it.
func (r *AuditLogRepo) AdminNames(ctx context.Context, ids []string) (map[string]domainadmin.AdminName, error) {
	out := map[string]domainadmin.AdminName{}
	var list []string
	for _, v := range ids {
		if id.IsUUID(v) {
			list = append(list, v)
		}
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT id::text, first_name, last_name, email FROM customers WHERE id = ANY($1::uuid[])`,
		"{"+strings.Join(list, ",")+"}")
	if err != nil {
		return nil, fmt.Errorf("audit_log_repo: admin names: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, first, last, email string
		if err := rows.Scan(&key, &first, &last, &email); err != nil {
			return nil, fmt.Errorf("audit_log_repo: admin names scan: %w", err)
		}
		out[key] = domainadmin.AdminName{Name: strings.TrimSpace(first + " " + last), Email: email}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("audit_log_repo: admin names rows: %w", err)
	}
	return out, nil
}

// auditResourceTable is where the objects of one resource type live
// (PR-1918i2): the table, the name column ("" = none) and whether the id
// is a UUID.
type auditResourceTable struct {
	table string
	name  string
	uuid  bool
}

// auditResourceTables holds domainadmin.LinkedResourceTypes; the types
// with a name are domainadmin.NamedResourceTypes (TestAuditResourceTables).
var auditResourceTables = map[string]auditResourceTable{
	"product":       {"products", "name", true},
	"category":      {"categories", "name", false},
	"order":         {"orders", "", true},
	"page":          {"pages", "title", true},
	"promotion":     {"promotions", "name", true},
	"coupon":        {"coupons", "code", true},
	"content_block": {"content_blocks", "title", true},
	"return":        {"order_returns", "", true},
	"customer":      {"customers", "", true},
	"job":           {"jobs", "", true},
}

// auditResourceWhere keeps entries whose resource id is v, or whose
// resource of a named type has a name containing v (case ignored).
func auditResourceWhere(v string, args *gridArgs) string {
	or := []string{"a.resource_id = " + args.add(v)}
	p := args.add("%" + escapeLike(v) + "%")
	for _, typ := range domainadmin.NamedResourceTypes {
		t := auditResourceTables[typ]
		or = append(or, "(a.resource_type = '"+typ+"' AND a.resource_id IN (SELECT id::text FROM "+t.table+
			" WHERE "+t.name+" ILIKE "+p+` ESCAPE '\'))`)
	}
	return "(" + strings.Join(or, " OR ") + ")"
}

// ResourceNames returns the objects of LinkedResourceTypes that still
// exist, with their names; one query per type on the page.
func (r *AuditLogRepo) ResourceNames(ctx context.Context, refs []domainadmin.ResourceRef) (map[domainadmin.ResourceRef]string, error) {
	out := map[domainadmin.ResourceRef]string{}
	byType := map[string][]string{}
	for _, ref := range refs {
		t, ok := auditResourceTables[ref.Type]
		if !ok || (t.uuid && !id.IsUUID(ref.ID)) {
			continue
		}
		byType[ref.Type] = append(byType[ref.Type], ref.ID)
	}
	for typ, ids := range byType {
		t := auditResourceTables[typ]
		name, cast := "''", "::text[]"
		if t.name != "" {
			name = t.name
		}
		if t.uuid {
			cast = "::uuid[]"
		}
		rows, err := r.db.QueryContext(ctx, "SELECT id::text, "+name+" FROM "+t.table+" WHERE id = ANY($1"+cast+")", ids)
		if err != nil {
			return nil, fmt.Errorf("audit_log_repo: %s names: %w", typ, err)
		}
		for rows.Next() {
			var key, label string
			if err := rows.Scan(&key, &label); err != nil {
				rows.Close()
				return nil, fmt.Errorf("audit_log_repo: %s names scan: %w", typ, err)
			}
			out[domainadmin.ResourceRef{Type: typ, ID: key}] = label
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, fmt.Errorf("audit_log_repo: %s names rows: %w", typ, err)
		}
	}
	return out, nil
}
