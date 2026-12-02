package exporter_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/exporter"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/download"
)

type scopedGrantRow struct {
	download.GrantSettingsRow
	status catalog.Status
}

type grantSettingsExportList struct {
	rows []scopedGrantRow
}

func (l grantSettingsExportList) FindByProductID(context.Context, string) (*download.GrantSettings, error) {
	return nil, nil
}
func (l grantSettingsExportList) Upsert(context.Context, *download.GrantSettings) error { return nil }
func (l grantSettingsExportList) Remove(context.Context, string) error                  { return nil }
func (l grantSettingsExportList) ListDownloadable(ctx context.Context) ([]download.GrantSettingsRow, error) {
	var out []download.GrantSettingsRow
	for _, row := range l.rows {
		if row.status != "" && row.status != catalog.StatusActive && !catalog.IncludeNonActiveProducts(ctx) {
			continue
		}
		out = append(out, row.GrantSettingsRow)
	}
	return out, nil
}

func TestDownloadableGrantSettingsExport_ListsOverridesOnly(t *testing.T) {
	days := 30
	limit := 2
	src := grantSettingsExportList{rows: []scopedGrantRow{
		{GrantSettingsRow: download.GrantSettingsRow{ProductID: "dl-1", Slug: "ebook", ExpiryDays: &days, DownloadLimit: &limit}, status: catalog.StatusActive},
		{GrantSettingsRow: download.GrantSettingsRow{ProductID: "dl-draft", Slug: "draft-book", ExpiryDays: &days}, status: catalog.StatusDraft},
		{GrantSettingsRow: download.GrantSettingsRow{ProductID: "dl-arch", Slug: "old-book", DownloadLimit: &limit}, status: catalog.StatusArchived},
	}}
	var buf bytes.Buffer
	result, err := exporter.NewDownloadableGrantSettingsExporter(src).Export(context.Background(), &buf)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	body := buf.String()
	if result.Rows != 3 || result.Skipped != 0 || len(result.Errors) != 0 {
		t.Fatalf("rows=%d skipped=%d errors=%v body=%s", result.Rows, result.Skipped, result.Errors, body)
	}
	for _, want := range []string{"ebook,30,2", "draft-book,30,", "old-book,,2"} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %s: %s", want, body)
		}
	}
	if strings.Contains(body, "plain") {
		t.Fatalf("body included a product with no row: %s", body)
	}
}

func TestDownloadableGrantSettingsExport_EmptySlugWritesNothing(t *testing.T) {
	days := 30
	src := grantSettingsExportList{rows: []scopedGrantRow{
		{GrantSettingsRow: download.GrantSettingsRow{ProductID: "dl-1", Slug: "ebook", ExpiryDays: &days}, status: catalog.StatusActive},
		{GrantSettingsRow: download.GrantSettingsRow{ProductID: "no-slug", Slug: "  "}, status: catalog.StatusActive},
	}}
	var buf bytes.Buffer
	result, err := exporter.NewDownloadableGrantSettingsExporter(src).Export(context.Background(), &buf)
	if err == nil || !strings.Contains(err.Error(), "no-slug") || !strings.Contains(err.Error(), "has no slug") {
		t.Fatalf("export err = %v", err)
	}
	if result != nil {
		t.Fatalf("result = %#v", result)
	}
	if buf.Len() != 0 {
		t.Fatalf("export wrote %q before reporting the empty slug", buf.String())
	}
}
