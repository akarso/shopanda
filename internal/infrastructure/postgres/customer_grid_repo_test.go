package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// gridCustomer inserts a customer with the given names, role, status,
// verification and creation time; it returns the id.
func gridCustomer(t *testing.T, repo *postgres.CustomerRepo, email, first, last string, role customer.Role, status customer.Status, verified *time.Time, created time.Time) string {
	t.Helper()
	c := mustNewCustomer(t, email)
	c.FirstName, c.LastName, c.Role, c.Status = first, last, role, status
	c.EmailVerifiedAt = verified
	c.CreatedAt, c.UpdatedAt = created, created
	if err := repo.Create(context.Background(), &c); err != nil {
		t.Fatalf("Create %s: %v", email, err)
	}
	return c.ID
}

// PR-1997b: name and email filters, every sort both ways, stable ties.
func TestCustomerRepo_CustomerGrid(t *testing.T) {
	repo, ctx := newCustomerRepoForTest(t)
	tag := id.New()[:8]
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	v1 := base.Add(time.Hour)
	v2 := base.Add(2 * time.Hour)
	a := gridCustomer(t, repo, "ada-"+tag+"@example.com", "Ada", "Lovelace", customer.RoleCustomer, customer.StatusActive, &v2, base)
	b := gridCustomer(t, repo, "bob-"+tag+"@example.com", "Bob", "Stone", customer.RoleCustomer, customer.StatusDisabled, nil, base.Add(24*time.Hour))
	c := gridCustomer(t, repo, "cy-"+tag+"@shop.test", "Cy", "Ada_Ng", customer.RoleCustomer, customer.StatusActive, &v1, base.Add(48*time.Hour))
	d := gridCustomer(t, repo, "dee-"+tag+"@shop.test", "Dee", "", customer.RoleManager, customer.StatusActive, nil, base.Add(48*time.Hour))
	lo, hi := c, d // c and d share created_at: the tie breaks by id
	if hi < lo {
		lo, hi = hi, lo
	}

	list := func(f customer.CustomerGridFilter) []string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 100
		}
		if f.Email == "" {
			f.Email = tag
		}
		items, err := repo.ListCustomerGrid(ctx, f)
		if err != nil {
			t.Fatalf("ListCustomerGrid(%+v): %v", f, err)
		}
		n, err := repo.CountCustomerGrid(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		if f.Offset == 0 && n != len(items) {
			t.Fatalf("Count(%+v) = %d, List = %d", f, n, len(items))
		}
		var ids []string
		for _, it := range items {
			ids = append(ids, it.ID)
		}
		return ids
	}
	eq := func(label string, got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s = %v, want %v", label, got, want)
			}
		}
	}

	eq("created", list(customer.CustomerGridFilter{Sort: customer.SortCreatedAt}), a, b, lo, hi)
	eq("created desc", list(customer.CustomerGridFilter{Sort: customer.SortCreatedAt, Desc: true}), hi, lo, b, a)
	status := list(customer.CustomerGridFilter{Sort: customer.SortStatus})
	eq("status: disabled last", status[3:], b)
	eq("status desc: disabled first", list(customer.CustomerGridFilter{Sort: customer.SortStatus, Desc: true})[:1], b)
	verified := list(customer.CustomerGridFilter{Sort: customer.SortEmailVerifiedAt})
	if verified[2] != c || verified[3] != a {
		t.Fatalf("verified ascending: unverified first, then oldest verification: %v", verified)
	}
	verifiedDesc := list(customer.CustomerGridFilter{Sort: customer.SortEmailVerifiedAt, Desc: true})
	if verifiedDesc[0] != a || verifiedDesc[1] != c {
		t.Fatalf("verified descending: newest verification first, unverified last: %v", verifiedDesc)
	}
	eq("name, newest first by default", list(customer.CustomerGridFilter{Name: "ada", Desc: true}), c, a)
	eq("full name", list(customer.CustomerGridFilter{Name: "ada love", Sort: customer.SortCreatedAt}), a)
	eq("literal _", list(customer.CustomerGridFilter{Name: "ada_", Sort: customer.SortCreatedAt}), c)
	eq("email", list(customer.CustomerGridFilter{Email: tag + "@SHOP", Sort: customer.SortCreatedAt}), lo, hi)
	eq("page", list(customer.CustomerGridFilter{Sort: customer.SortCreatedAt, Offset: 1, Limit: 2}), b, lo)
	if _, err := repo.ListCustomerGrid(ctx, customer.CustomerGridFilter{Limit: 201}); err == nil {
		t.Fatal("limit over 200 must be refused")
	}
	// PR-2152: admin grids page up to 200.
	if _, err := repo.ListCustomerGrid(ctx, customer.CustomerGridFilter{Limit: 200}); err != nil {
		t.Fatalf("limit 200: %v", err)
	}
}

// PR-1997b: all or nothing; admin roles and unknown ids refused; disabling
// bumps the token generation; verification keeps an existing date.
func TestCustomerBatchRepo_WriteCustomerBatch(t *testing.T) {
	repo, ctx := newCustomerRepoForTest(t)
	db := testDB(t)
	batch, err := postgres.NewCustomerBatchRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	tag := id.New()[:8]
	old := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	now := time.Now().UTC()
	a := gridCustomer(t, repo, "a-"+tag+"@example.com", "A", "", customer.RoleCustomer, customer.StatusActive, nil, now)
	b := gridCustomer(t, repo, "b-"+tag+"@example.com", "B", "", customer.RoleCustomer, customer.StatusDisabled, &old, now)
	admin := gridCustomer(t, repo, "m-"+tag+"@example.com", "M", "", customer.RoleManager, customer.StatusActive, nil, now)
	missing := id.New()
	disabled, active := customer.StatusDisabled, customer.StatusActive
	yes, no := true, false

	_, err = batch.WriteCustomerBatch(ctx, []string{a, admin, missing}, customer.CustomerBatchChanges{Status: &disabled})
	var refused *customer.CustomerBatchRefusedError
	if !errors.As(err, &refused) || len(refused.Rows) != 2 ||
		refused.Rows[0] != (customer.CustomerBatchRowError{CustomerID: admin, Message: "admin accounts are changed under Admin users"}) ||
		refused.Rows[1] != (customer.CustomerBatchRowError{CustomerID: missing, Message: "customer not found"}) {
		t.Fatalf("refusal = %v", err)
	}
	if got := mustFindCustomer(t, repo, a); got.Status != customer.StatusActive || got.TokenGeneration != 0 {
		t.Fatalf("refused batch wrote: %+v", got)
	}

	res, err := batch.WriteCustomerBatch(ctx, []string{b, a}, customer.CustomerBatchChanges{Status: &disabled, EmailVerified: &yes})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changed) != 1 || res.Changed[0] != a || len(res.Unchanged) != 1 || res.Unchanged[0] != b {
		t.Fatalf("result = %+v", res)
	}
	ga, gb := mustFindCustomer(t, repo, a), mustFindCustomer(t, repo, b)
	if ga.Status != customer.StatusDisabled || ga.TokenGeneration != 1 || ga.EmailVerifiedAt == nil {
		t.Fatalf("a = %+v", ga)
	}
	if gb.TokenGeneration != 0 || gb.EmailVerifiedAt == nil || !gb.EmailVerifiedAt.Equal(old) {
		t.Fatalf("b (already disabled and verified) = %+v", gb)
	}

	res, err = batch.WriteCustomerBatch(ctx, []string{a, b}, customer.CustomerBatchChanges{Status: &disabled})
	if err != nil || len(res.Changed) != 0 || len(res.Unchanged) != 2 {
		t.Fatalf("already disabled: %v %+v", err, res)
	}
	if mustFindCustomer(t, repo, a).TokenGeneration != 1 {
		t.Fatal("an unchanged customer must not lose its sessions again")
	}

	res, err = batch.WriteCustomerBatch(ctx, []string{a}, customer.CustomerBatchChanges{Status: &active, EmailVerified: &no})
	if err != nil || len(res.Changed) != 1 {
		t.Fatalf("enable: %v %+v", err, res)
	}
	if ga = mustFindCustomer(t, repo, a); ga.Status != customer.StatusActive || ga.TokenGeneration != 1 || ga.EmailVerifiedAt != nil {
		t.Fatalf("enabled and unverified a = %+v", ga)
	}
	res, err = batch.WriteCustomerBatch(ctx, []string{a, b}, customer.CustomerBatchChanges{EmailVerified: &no})
	if err != nil || len(res.Changed) != 1 || res.Changed[0] != b || len(res.Unchanged) != 1 || res.Unchanged[0] != a {
		t.Fatalf("clear verification: %v %+v", err, res)
	}
}
