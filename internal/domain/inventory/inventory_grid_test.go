package inventory_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/inventory"
)

// PR-1972c: status boundaries around 0 and the low threshold.
func TestStatusOf(t *testing.T) {
	for _, c := range []struct {
		available int
		want      inventory.StockStatus
	}{
		{-1, inventory.StockStatusBackorder},
		{0, inventory.StockStatusOut},
		{1, inventory.StockStatusLow},
		{9, inventory.StockStatusLow},
		{10, inventory.StockStatusInStock},
	} {
		if got := inventory.StatusOf(c.available, 10); got != c.want {
			t.Errorf("StatusOf(%d, 10) = %q, want %q", c.available, got, c.want)
		}
	}
}

func TestParseInventorySort(t *testing.T) {
	for _, c := range []struct {
		in   string
		want inventory.InventorySort
		desc bool
	}{
		{"", inventory.SortSKU, false},
		{"status", inventory.SortStatus, false},
		{"-on_hand", inventory.SortOnHand, true},
	} {
		got, desc, err := inventory.ParseInventorySort(c.in)
		if err != nil || got != c.want || desc != c.desc {
			t.Errorf("ParseInventorySort(%q) = %q, %v, %v", c.in, got, desc, err)
		}
	}
	for _, bad := range []string{"-", "price", "--sku"} {
		if _, _, err := inventory.ParseInventorySort(bad); err == nil {
			t.Errorf("ParseInventorySort(%q) must fail", bad)
		}
	}
	if _, err := inventory.ParseStockStatus("sold"); err == nil {
		t.Error("unknown status must fail")
	}
}

func TestStockBatchRefusedError(t *testing.T) {
	n := 4
	one := &inventory.StockBatchRefusedError{Rows: []inventory.StockBatchRowError{{VariantID: "a", Message: "variant not found"}}}
	if one.Error() != "1 stock change could not be saved; nothing was saved" || one.Conflict() {
		t.Fatalf("one = %q conflict=%v", one.Error(), one.Conflict())
	}
	two := &inventory.StockBatchRefusedError{Rows: []inventory.StockBatchRowError{{VariantID: "a"}, {VariantID: "b", CurrentOnHand: &n}}}
	if two.Error() != "2 stock changes could not be saved; nothing was saved" || !two.Conflict() {
		t.Fatalf("two = %q conflict=%v", two.Error(), two.Conflict())
	}
}

// PR-1982c: an untracked variant has only the untracked status.
func TestInventoryListItem_StatusUntracked(t *testing.T) {
	if s, err := inventory.ParseStockStatus("untracked"); err != nil || s != inventory.StockStatusUntracked {
		t.Fatalf("ParseStockStatus(untracked) = %q, %v", s, err)
	}
	for _, q := range []int{-2, 0, 3, 50} {
		item := inventory.InventoryListItem{Quantity: q, Untracked: true}
		if got := item.Status(10); got != inventory.StockStatusUntracked {
			t.Errorf("untracked at %d: %q", q, got)
		}
		item.Untracked = false
		if got := item.Status(10); got != inventory.StatusOf(q, 10) {
			t.Errorf("tracked at %d: %q, want %q", q, got, inventory.StatusOf(q, 10))
		}
	}
	if got := (inventory.InventoryListItem{Quantity: 5, Reserved: 5}).Status(10); got != inventory.StockStatusOut {
		t.Errorf("held units: %q, want out", got)
	}
}
