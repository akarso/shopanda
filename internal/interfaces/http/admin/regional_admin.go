package admin

import (
	"context"
	"net/http"
	"strings"

	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/store"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// RegionalAdminHandler serves the resolved shop regional settings to admin
// pages that convert or order values (PR-2214): weight unit for product
// weights and rate tiers, first day of the week. These are shared by all
// stores, so the shop value is used, with defaults from the default
// store's country.
type RegionalAdminHandler struct {
	cfg          locale.ConfigGetter
	defaultStore func(context.Context) (*store.Store, error)
}

// NewRegionalAdminHandler creates a RegionalAdminHandler.
func NewRegionalAdminHandler(cfg locale.ConfigGetter, defaultStore func(context.Context) (*store.Store, error)) *RegionalAdminHandler {
	if cfg == nil {
		panic("http: regional config must not be nil")
	}
	if defaultStore == nil {
		panic("http: regional default store lookup must not be nil")
	}
	return &RegionalAdminHandler{cfg: cfg, defaultStore: defaultStore}
}

// Get handles GET /api/v1/admin/regional.
func (h *RegionalAdminHandler) Get() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		st, err := h.defaultStore(r.Context())
		if err != nil {
			httpshared.JSONError(w, apperror.Wrap(apperror.CodeInternal, "default store lookup failed", err))
			return
		}
		ref := locale.StoreRef{}
		if st != nil {
			ref.Language, ref.Country = st.Language, st.Country
		}
		s, err := locale.ResolveSettings(r.Context(), h.cfg, ref)
		if err != nil {
			httpshared.JSONError(w, apperror.Wrap(apperror.CodeInternal, "regional settings lookup failed", err))
			return
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"format":            s.Format,
			"time_zone":         s.TimeZone.String(),
			"weight_unit":       s.WeightUnit,
			"first_day_of_week": strings.ToLower(s.FirstDayOfWeek.String()),
		})
	}
}
