package admin

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/store"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
)

// PriceCurrencyAdminHandler shows price rows whose currency is not the
// store currency and moves them onto it (label only, amount unchanged).
// A store's own rows are checked; global rows (empty store_id) are checked
// against the default store's currency.
type PriceCurrencyAdminHandler struct {
	stores    store.StoreRepository
	relabeler pricing.CurrencyRelabeler
	auditor   *admin.Auditor
	bus       *event.Bus // optional; nil skips the price events
}

// NewPriceCurrencyAdminHandler creates a PriceCurrencyAdminHandler.
func NewPriceCurrencyAdminHandler(stores store.StoreRepository, relabeler pricing.CurrencyRelabeler, auditor *admin.Auditor) *PriceCurrencyAdminHandler {
	if stores == nil {
		panic("http: price currency handler: store repository must not be nil")
	}
	if relabeler == nil {
		panic("http: price currency handler: relabeler must not be nil")
	}
	if auditor == nil {
		panic("http: price currency handler: auditor must not be nil")
	}
	return &PriceCurrencyAdminHandler{stores: stores, relabeler: relabeler, auditor: auditor}
}

// SetBus publishes pricing.EventPriceUpserted for each moved row so search
// and caches pick up the new currency.
func (h *PriceCurrencyAdminHandler) SetBus(bus *event.Bus) {
	h.bus = bus
}

type relabelCurrencyRequest struct {
	Currency string `json:"currency"`
}

func (h *PriceCurrencyAdminHandler) loadStore(r *http.Request) (*store.Store, pricing.CurrencyRelabelScope, error) {
	storeID := strings.TrimSpace(r.PathValue("id"))
	if storeID == "" {
		return nil, pricing.CurrencyRelabelScope{}, apperror.Validation("store id is required")
	}
	st, err := h.stores.FindByID(r.Context(), storeID)
	if err != nil {
		return nil, pricing.CurrencyRelabelScope{}, err
	}
	if st == nil {
		return nil, pricing.CurrencyRelabelScope{}, apperror.NotFound("store not found")
	}
	return st, pricing.CurrencyRelabelScope{StoreID: st.ID, Currency: st.Currency, IncludeGlobal: st.IsDefault}, nil
}

// Mix handles GET /api/v1/admin/stores/{id}/price-currency.
func (h *PriceCurrencyAdminHandler) Mix() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		st, scope, err := h.loadStore(r)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		mix, err := h.relabeler.CurrencyMix(r.Context(), scope)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		rows := make([]map[string]interface{}, 0, len(mix))
		total, movable := 0, 0
		for _, m := range mix {
			n := m.StoreRows + m.GlobalRows
			total += n
			movable += m.Movable
			rows = append(rows, map[string]interface{}{
				"currency":    m.Currency,
				"rows":        n,
				"store_rows":  m.StoreRows,
				"global_rows": m.GlobalRows,
				"movable":     m.Movable,
			})
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"store_id":        st.ID,
			"store_currency":  st.Currency,
			"includes_global": scope.IncludeGlobal,
			"currencies":      rows,
			"total_rows":      total,
			"movable_rows":    movable,
		})
	}
}

// Relabel handles POST /api/v1/admin/stores/{id}/price-currency/relabel.
// The body names the store currency the admin confirmed; a different value
// (the store currency changed meanwhile) is a conflict.
func (h *PriceCurrencyAdminHandler) Relabel() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		storeID := strings.TrimSpace(r.PathValue("id"))
		var req relabelCurrencyRequest
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			h.audit(r, storeID, nil, apperror.Validation("invalid request body"))
			httpshared.JSONError(w, apperror.Validation("invalid request body"))
			return
		}
		st, scope, err := h.loadStore(r)
		if err != nil {
			h.audit(r, storeID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		if strings.ToUpper(strings.TrimSpace(req.Currency)) != st.Currency {
			err := apperror.Conflict("the store currency is now " + st.Currency + "; reload and confirm again")
			h.audit(r, st.ID, map[string]interface{}{"currency": req.Currency}, err)
			httpshared.JSONError(w, err)
			return
		}

		res, err := h.relabeler.RelabelCurrency(r.Context(), scope)
		if err != nil {
			h.audit(r, st.ID, map[string]interface{}{"currency": st.Currency}, err)
			httpshared.JSONError(w, err)
			return
		}

		byCurrency := map[string]int{}
		for _, m := range res.Moved {
			byCurrency[m.FromCurrency]++
		}
		skippedSKUs := res.SkippedSKUs
		if skippedSKUs == nil {
			skippedSKUs = []string{}
		}
		h.audit(r, st.ID, map[string]interface{}{
			"currency":        st.Currency,
			"includes_global": scope.IncludeGlobal,
			"moved":           len(res.Moved),
			"moved_from":      byCurrency,
			"skipped":         res.Skipped,
			"skipped_skus":    skippedSKUs,
		}, nil)

		if h.bus != nil {
			for _, m := range res.Moved {
				_ = h.bus.Publish(r.Context(), event.New(pricing.EventPriceUpserted, "price.currency_relabel", pricing.PriceUpsertedData{
					PriceID:   m.PriceID,
					VariantID: m.VariantID,
					ProductID: m.ProductID,
					StoreID:   m.StoreID,
					Currency:  st.Currency,
					Amount:    m.Amount,
				}))
			}
		}

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"store_id":     st.ID,
			"currency":     st.Currency,
			"moved":        len(res.Moved),
			"moved_from":   byCurrency,
			"skipped":      res.Skipped,
			"skipped_skus": skippedSKUs,
		})
	}
}

func (h *PriceCurrencyAdminHandler) audit(r *http.Request, storeID string, details map[string]interface{}, err error) {
	result := "success"
	errMsg := ""
	if err != nil {
		result = "error"
		errMsg = err.Error()
	}
	h.auditor.LogAction(r.Context(), admin.AuditEntry{
		AdminID:      adminIDFromRequest(r),
		Action:       admin.AuditPriceCurrencyRelabel,
		ResourceType: "store_prices",
		ResourceID:   storeID,
		Details:      details,
		Result:       result,
		Error:        errMsg,
	})
}
