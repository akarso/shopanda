package customer_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/customer"
)

func TestParseCustomerSort(t *testing.T) {
	for _, c := range []struct {
		in   string
		want customer.CustomerSort
		desc bool
	}{
		{"", customer.SortCreatedAt, true},
		{"created_at", customer.SortCreatedAt, false},
		{"-status", customer.SortStatus, true},
		{"email_verified_at", customer.SortEmailVerifiedAt, false},
	} {
		got, desc, err := customer.ParseCustomerSort(c.in)
		if err != nil || got != c.want || desc != c.desc {
			t.Errorf("ParseCustomerSort(%q) = %q, %v, %v", c.in, got, desc, err)
		}
	}
	for _, bad := range []string{"-", "email", "--status"} {
		if _, _, err := customer.ParseCustomerSort(bad); err == nil {
			t.Errorf("ParseCustomerSort(%q) must fail", bad)
		}
	}
}

func TestCustomerBatchRefusedError(t *testing.T) {
	one := &customer.CustomerBatchRefusedError{Rows: []customer.CustomerBatchRowError{{CustomerID: "a"}}}
	two := &customer.CustomerBatchRefusedError{Rows: []customer.CustomerBatchRowError{{CustomerID: "a"}, {CustomerID: "b"}}}
	if one.Error() != "1 customer could not be changed; nothing was changed" || two.Error() != "2 customers could not be changed; nothing was changed" {
		t.Fatalf("%q / %q", one.Error(), two.Error())
	}
}
