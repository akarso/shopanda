package exporter_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/exporter"
	"github.com/akarso/shopanda/internal/domain/inventory"
)

type pagedBackInStock struct {
	rows  []inventory.BackInStockListRow
	calls []inventory.BackInStockListFilter
	err   error
}

func (p *pagedBackInStock) ListBackInStock(_ context.Context, f inventory.BackInStockListFilter) ([]inventory.BackInStockListRow, error) {
	p.calls = append(p.calls, f)
	if p.err != nil {
		return nil, p.err
	}
	if f.Offset >= len(p.rows) {
		return nil, nil
	}
	end := f.Offset + f.Limit
	if end > len(p.rows) {
		end = len(p.rows)
	}
	return p.rows[f.Offset:end], nil
}

func bisRow(i int) inventory.BackInStockListRow {
	created := time.Date(2026, 12, 1, 10, 0, i, 0, time.UTC)
	return inventory.BackInStockListRow{
		BackInStockSubscription: inventory.BackInStockSubscription{
			ID: fmt.Sprintf("s%d", i), ProductID: "p1", Email: fmt.Sprintf("u%d@example.test", i),
			Status: inventory.SubscriptionConfirmed, ConsentText: "Email me", CreatedAt: created,
		},
		ProductName: "Boot", ProductSlug: "boot",
	}
}

// PR-2114: every matching sign-up, in pages, one CSV row each.
func TestBackInStockExport_AllPages(t *testing.T) {
	src := &pagedBackInStock{}
	for i := 0; i < 1201; i++ {
		src.rows = append(src.rows, bisRow(i))
	}
	var buf bytes.Buffer
	n, err := exporter.NewBackInStockExporter(src).Export(context.Background(), &buf, inventory.BackInStockListFilter{Email: "u1@example.test", Status: inventory.SubscriptionConfirmed})
	if err != nil {
		t.Fatal(err)
	}
	if n != 1201 {
		t.Errorf("count = %d, want 1201", n)
	}
	if len(src.calls) != 3 {
		t.Errorf("pages = %d, want 3 (500, 500, 201)", len(src.calls))
	}
	for i, c := range src.calls {
		if c.Offset != i*500 || c.Limit != 500 || c.Email != "u1@example.test" || c.Status != inventory.SubscriptionConfirmed {
			t.Errorf("call %d = %+v", i, c)
		}
	}
	records, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1202 {
		t.Fatalf("records = %d, want header + 1201", len(records))
	}
	wantHeader := []string{"created_at", "status", "email", "customer_id", "product_id", "product_slug", "product_name", "confirmed_at", "notified_at", "unsubscribed_at", "consent_text"}
	if fmt.Sprint(records[0]) != fmt.Sprint(wantHeader) {
		t.Errorf("header = %v", records[0])
	}
	if got := records[1]; got[0] != "2026-12-01T10:00:00Z" || got[1] != "confirmed" || got[2] != "u0@example.test" || got[7] != "" {
		t.Errorf("row = %v", got)
	}
}

func TestBackInStockExport_TimesAndFormulaCells(t *testing.T) {
	row := bisRow(0)
	at := time.Date(2026, 12, 2, 8, 30, 0, 0, time.FixedZone("CET", 3600))
	row.ConfirmedAt, row.NotifiedAt, row.UnsubscribedAt = &at, &at, &at
	row.ProductName = "=HYPERLINK(\"x\")"
	row.ConsentText = "+1 deal"
	row.CustomerID = "c1"
	var buf bytes.Buffer
	if _, err := exporter.NewBackInStockExporter(&pagedBackInStock{rows: []inventory.BackInStockListRow{row}}).Export(context.Background(), &buf, inventory.BackInStockListFilter{}); err != nil {
		t.Fatal(err)
	}
	records, _ := csv.NewReader(&buf).ReadAll()
	got := records[1]
	if got[3] != "c1" || got[7] != "2026-12-02T07:30:00Z" || got[8] != got[7] || got[9] != got[7] {
		t.Errorf("customer/times = %v", got)
	}
	if got[6] != "'=HYPERLINK(\"x\")" || got[10] != "'+1 deal" {
		t.Errorf("formula cells not neutralised: %q %q", got[6], got[10])
	}
}

func TestBackInStockExport_ListError(t *testing.T) {
	var buf bytes.Buffer
	_, err := exporter.NewBackInStockExporter(&pagedBackInStock{err: errors.New("db down")}).Export(context.Background(), &buf, inventory.BackInStockListFilter{})
	if err == nil {
		t.Fatal("want error")
	}
}
