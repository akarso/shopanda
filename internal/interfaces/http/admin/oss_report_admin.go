package admin

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"time"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	"github.com/akarso/shopanda/internal/application/exporter"
	"github.com/akarso/shopanda/internal/domain/legal"
	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// OssReportHandler serves OSS/IOSS tax CSV exports.
type OssReportHandler struct {
	exporter *exporter.OssExporter
	regional locale.ConfigGetter
}

// NewOssReportHandler creates an OssReportHandler.
func NewOssReportHandler(exp *exporter.OssExporter) *OssReportHandler {
	if exp == nil {
		panic("http: oss exporter must not be nil")
	}
	return &OssReportHandler{exporter: exp}
}

// WithRegionalConfig takes report days in the shop or selected store time
// zone (PR-2212).
func (h *OssReportHandler) WithRegionalConfig(cfg locale.ConfigGetter) *OssReportHandler {
	h.regional = cfg
	return h
}

// Export handles GET /api/v1/admin/reports/oss.
func (h *OssReportHandler) Export() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		storeID := ResolveStoreScopeID(r)
		from, to, err := h.reportRange(r, storeID)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		summary := strings.EqualFold(r.URL.Query().Get("summary"), "true")

		var buf bytes.Buffer
		if _, err := h.exporter.Export(r.Context(), &buf, exporter.OssExportOptions{
			StoreID: storeID,
			From:    from,
			To:      to,
			Summary: summary,
		}); err != nil {
			if errors.Is(err, legal.ErrOssExportDisabled) {
				httpshared.JSONError(w, apperror.Forbidden("OSS export is disabled for this store"))
				return
			}
			httpshared.JSONError(w, apperror.Wrap(apperror.CodeInternal, "oss export failed", err))
			return
		}

		filename := "oss-tax-detail.csv"
		if summary {
			filename = "oss-tax-summary.csv"
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
		_, _ = w.Write(buf.Bytes())
	}
}

// reportRange returns the OSS report instants: calendar days in the time
// zone of the admin's selected store, else the shop (PR-2212); UTC without
// regional config.
func (h *OssReportHandler) reportRange(r *http.Request, storeID string) (from, to time.Time, err error) {
	dates, err := exporter.ParseReportDates(r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		return time.Time{}, time.Time{}, apperror.Validation(err.Error())
	}
	loc := time.UTC
	if h.regional != nil {
		if loc, err = locale.ResolveTimeZone(r.Context(), h.regional, storeID); err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	from, to = dates.Range(time.Now(), loc)
	return from, to, nil
}
