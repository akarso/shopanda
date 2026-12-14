package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

// ShippingZoneAdminHandler serves admin CRUD for shipping zones and rate tiers.
type ShippingZoneAdminHandler struct {
	zones shipping.ZoneRepository
}

// NewShippingZoneAdminHandler creates a ShippingZoneAdminHandler.
func NewShippingZoneAdminHandler(zones shipping.ZoneRepository) *ShippingZoneAdminHandler {
	if zones == nil {
		panic("ShippingZoneAdminHandler: zone repository must not be nil")
	}
	return &ShippingZoneAdminHandler{zones: zones}
}

// buildFreeShippingMoney creates a Money from threshold amount and currency,
// defaulting currency to "EUR" when empty.
func buildFreeShippingMoney(amount int64, currency string) (shared.Money, error) {
	if currency == "" {
		currency = "EUR"
	}
	return shared.NewMoney(amount, currency)
}

// --- Zone request / response types ---

type createZoneRequest struct {
	Name                  string   `json:"name"`
	Countries             []string `json:"countries"`
	Priority              int      `json:"priority"`
	FreeShippingThreshold *int64   `json:"free_shipping_threshold"`
	FreeShippingCurrency  string   `json:"free_shipping_currency"`
}

type updateZoneRequest struct {
	Name                  *string  `json:"name"`
	Countries             []string `json:"countries"`
	Priority              *int     `json:"priority"`
	Active                *bool    `json:"active"`
	FreeShippingThreshold *int64   `json:"free_shipping_threshold"`
	FreeShippingCurrency  *string  `json:"free_shipping_currency"`
}

type adminZoneResponse struct {
	ID                    string   `json:"id"`
	Name                  string   `json:"name"`
	Countries             []string `json:"countries"`
	Priority              int      `json:"priority"`
	Active                bool     `json:"active"`
	FreeShippingThreshold int64    `json:"free_shipping_threshold"`
	FreeShippingCurrency  string   `json:"free_shipping_currency"`
	CreatedAt             string   `json:"created_at"`
	UpdatedAt             string   `json:"updated_at"`
}

func toAdminZoneResponse(z *shipping.Zone) adminZoneResponse {
	return adminZoneResponse{
		ID:                    z.ID,
		Name:                  z.Name,
		Countries:             z.Countries,
		Priority:              z.Priority,
		Active:                z.Active,
		FreeShippingThreshold: z.FreeShippingThreshold.Amount(),
		FreeShippingCurrency:  z.FreeShippingThreshold.Currency(),
		CreatedAt:             z.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:             z.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

// --- Rate tier request / response types ---

// Tier weights are kilograms on the wire (a number, or a string with a comma or a
// dot, like product weight) and whole grams inside (PR-2011). Blank or null = 0.
type createRateTierRequest struct {
	MinWeight httpshared.WeightField `json:"min_weight"`
	MaxWeight httpshared.WeightField `json:"max_weight"`
	Price     int64                  `json:"price"`
	Currency  string                 `json:"currency"`
}

type updateRateTierRequest struct {
	MinWeight httpshared.WeightField `json:"min_weight"`
	MaxWeight httpshared.WeightField `json:"max_weight"`
	Price     *int64                 `json:"price"`
	Currency  *string                `json:"currency"`
}

func tierGrams(f httpshared.WeightField, current int64) int64 {
	if !f.Set {
		return current
	}
	if f.Grams == nil {
		return 0
	}
	return *f.Grams
}

func decodeRateTierBody(r *http.Request, dst interface{}) error {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		if errors.Is(err, catalog.ErrInvalidWeight) {
			return apperror.Validation(catalog.ErrInvalidWeight.Error())
		}
		return apperror.Validation("invalid request body")
	}
	return nil
}

type adminRateTierResponse struct {
	ID        string  `json:"id"`
	ZoneID    string  `json:"zone_id"`
	MinWeight float64 `json:"min_weight"`
	MaxWeight float64 `json:"max_weight"`
	Price     int64   `json:"price"`
	Currency  string  `json:"currency"`
}

func toAdminRateTierResponse(rt *shipping.RateTier) adminRateTierResponse {
	return adminRateTierResponse{
		ID:        rt.ID,
		ZoneID:    rt.ZoneID,
		MinWeight: float64(rt.MinGrams) / 1000,
		MaxWeight: float64(rt.MaxGrams) / 1000,
		Price:     rt.Price.Amount(),
		Currency:  rt.Price.Currency(),
	}
}

// ---- Zone CRUD ----

// ListZones handles GET /api/v1/admin/shipping/zones.
func (h *ShippingZoneAdminHandler) ListZones() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		zones, err := h.zones.ListZones(r.Context())
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}

		result := make([]adminZoneResponse, 0, len(zones))
		for i := range zones {
			result = append(result, toAdminZoneResponse(&zones[i]))
		}

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"zones": result,
		})
	}
}

// CreateZone handles POST /api/v1/admin/shipping/zones.
func (h *ShippingZoneAdminHandler) CreateZone() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req createZoneRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpshared.JSONError(w, apperror.Validation("invalid request body"))
			return
		}

		zone, err := shipping.NewZone(id.New(), req.Name, req.Countries, req.Priority)
		if err != nil {
			httpshared.JSONError(w, apperror.Validation(err.Error()))
			return
		}

		if req.FreeShippingThreshold != nil && *req.FreeShippingThreshold != 0 {
			m, err := buildFreeShippingMoney(*req.FreeShippingThreshold, req.FreeShippingCurrency)
			if err != nil {
				httpshared.JSONError(w, apperror.Validation(err.Error()))
				return
			}
			if m.Amount() < 0 {
				httpshared.JSONError(w, apperror.Validation("free_shipping_threshold must be >= 0"))
				return
			}
			zone.FreeShippingThreshold = m
		}

		if err := h.zones.CreateZone(r.Context(), &zone); err != nil {
			httpshared.JSONError(w, err)
			return
		}

		httpshared.JSON(w, http.StatusCreated, map[string]interface{}{
			"zone": toAdminZoneResponse(&zone),
		})
	}
}

// UpdateZone handles PUT /api/v1/admin/shipping/zones/{id}.
func (h *ShippingZoneAdminHandler) UpdateZone() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		zid := r.PathValue("id")
		if zid == "" {
			httpshared.JSONError(w, apperror.Validation("zone id is required"))
			return
		}

		var req updateZoneRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpshared.JSONError(w, apperror.Validation("invalid request body"))
			return
		}

		zone, err := h.zones.FindZoneByID(r.Context(), zid)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		if zone == nil {
			httpshared.JSONError(w, apperror.NotFound("shipping zone not found"))
			return
		}

		if req.Name != nil {
			if *req.Name == "" {
				httpshared.JSONError(w, apperror.Validation("name must not be empty"))
				return
			}
			zone.Name = *req.Name
		}
		if req.Countries != nil {
			if len(req.Countries) == 0 {
				httpshared.JSONError(w, apperror.Validation("countries must not be empty"))
				return
			}
			for _, c := range req.Countries {
				if len(c) != 2 {
					httpshared.JSONError(w, apperror.Validation("country code must be 2 characters: "+c))
					return
				}
			}
			zone.Countries = req.Countries
		}
		if req.Priority != nil {
			zone.Priority = *req.Priority
		}
		if req.Active != nil {
			zone.Active = *req.Active
		}

		if req.FreeShippingThreshold != nil {
			if *req.FreeShippingThreshold == 0 {
				zone.FreeShippingThreshold = shared.Money{}
			} else {
				cur := zone.FreeShippingThreshold.Currency()
				if req.FreeShippingCurrency != nil {
					cur = *req.FreeShippingCurrency
				}
				m, err := buildFreeShippingMoney(*req.FreeShippingThreshold, cur)
				if err != nil {
					httpshared.JSONError(w, apperror.Validation(err.Error()))
					return
				}
				if m.Amount() < 0 {
					httpshared.JSONError(w, apperror.Validation("free_shipping_threshold must be >= 0"))
					return
				}
				zone.FreeShippingThreshold = m
			}
		} else if req.FreeShippingCurrency != nil && zone.FreeShippingThreshold.Amount() > 0 {
			m, err := buildFreeShippingMoney(zone.FreeShippingThreshold.Amount(), *req.FreeShippingCurrency)
			if err != nil {
				httpshared.JSONError(w, apperror.Validation(err.Error()))
				return
			}
			zone.FreeShippingThreshold = m
		}

		zone.UpdatedAt = time.Now().UTC()

		if err := h.zones.UpdateZone(r.Context(), zone); err != nil {
			httpshared.JSONError(w, err)
			return
		}

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"zone": toAdminZoneResponse(zone),
		})
	}
}

// DeleteZone handles DELETE /api/v1/admin/shipping/zones/{id}.
func (h *ShippingZoneAdminHandler) DeleteZone() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		zid := r.PathValue("id")
		if zid == "" {
			httpshared.JSONError(w, apperror.Validation("zone id is required"))
			return
		}

		zone, err := h.zones.FindZoneByID(r.Context(), zid)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		if zone == nil {
			httpshared.JSONError(w, apperror.NotFound("shipping zone not found"))
			return
		}

		if err := h.zones.DeleteZone(r.Context(), zid); err != nil {
			httpshared.JSONError(w, err)
			return
		}

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"deleted": true,
		})
	}
}

// ---- Rate Tier CRUD ----

// ListRates handles GET /api/v1/admin/shipping/zones/{id}/rates.
func (h *ShippingZoneAdminHandler) ListRates() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		zoneID := r.PathValue("id")
		if zoneID == "" {
			httpshared.JSONError(w, apperror.Validation("zone id is required"))
			return
		}

		// Verify zone exists.
		zone, err := h.zones.FindZoneByID(r.Context(), zoneID)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		if zone == nil {
			httpshared.JSONError(w, apperror.NotFound("shipping zone not found"))
			return
		}

		tiers, err := h.zones.ListRateTiers(r.Context(), zoneID)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}

		result := make([]adminRateTierResponse, 0, len(tiers))
		for i := range tiers {
			result = append(result, toAdminRateTierResponse(&tiers[i]))
		}

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"rates": result,
		})
	}
}

// CreateRate handles POST /api/v1/admin/shipping/zones/{id}/rates.
func (h *ShippingZoneAdminHandler) CreateRate() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		zoneID := r.PathValue("id")
		if zoneID == "" {
			httpshared.JSONError(w, apperror.Validation("zone id is required"))
			return
		}

		var req createRateTierRequest
		if err := decodeRateTierBody(r, &req); err != nil {
			httpshared.JSONError(w, err)
			return
		}

		if req.Currency == "" {
			req.Currency = "EUR"
		}

		price, err := shared.NewMoney(req.Price, req.Currency)
		if err != nil {
			httpshared.JSONError(w, apperror.Validation(err.Error()))
			return
		}

		rt, err := shipping.NewRateTier(id.New(), zoneID, tierGrams(req.MinWeight, 0), tierGrams(req.MaxWeight, 0), price)
		if err != nil {
			httpshared.JSONError(w, apperror.Validation(err.Error()))
			return
		}

		if err := h.zones.CreateRateTier(r.Context(), &rt); err != nil {
			httpshared.JSONError(w, err)
			return
		}

		httpshared.JSON(w, http.StatusCreated, map[string]interface{}{
			"rate": toAdminRateTierResponse(&rt),
		})
	}
}

// UpdateRate handles PUT /api/v1/admin/shipping/zones/{zoneId}/rates/{rateId}.
func (h *ShippingZoneAdminHandler) UpdateRate() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		zoneID := r.PathValue("zoneId")
		rateID := r.PathValue("rateId")
		if zoneID == "" || rateID == "" {
			httpshared.JSONError(w, apperror.Validation("zone id and rate id are required"))
			return
		}

		var req updateRateTierRequest
		if err := decodeRateTierBody(r, &req); err != nil {
			httpshared.JSONError(w, err)
			return
		}

		// Fetch existing tier by ID and verify zone scoping.
		tier, err := h.zones.FindRateTierByID(r.Context(), rateID)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		if tier == nil {
			httpshared.JSONError(w, apperror.NotFound("rate tier not found"))
			return
		}
		if tier.ZoneID != zoneID {
			httpshared.JSONError(w, apperror.NotFound("rate tier not found in this zone"))
			return
		}

		// Overlay requested values onto existing tier defaults.
		newMinGrams := tierGrams(req.MinWeight, tier.MinGrams)
		newMaxGrams := tierGrams(req.MaxWeight, tier.MaxGrams)

		amount := tier.Price.Amount()
		currency := tier.Price.Currency()
		if req.Price != nil {
			amount = *req.Price
		}
		if req.Currency != nil {
			currency = *req.Currency
		}
		price, err := shared.NewMoney(amount, currency)
		if err != nil {
			httpshared.JSONError(w, apperror.Validation(err.Error()))
			return
		}

		// Re-validate through domain constructor to enforce invariants.
		updated, err := shipping.NewRateTier(tier.ID, tier.ZoneID, newMinGrams, newMaxGrams, price)
		if err != nil {
			httpshared.JSONError(w, apperror.Validation(err.Error()))
			return
		}

		if err := h.zones.UpdateRateTier(r.Context(), &updated); err != nil {
			httpshared.JSONError(w, err)
			return
		}

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"rate": toAdminRateTierResponse(&updated),
		})
	}
}

// DeleteRate handles DELETE /api/v1/admin/shipping/zones/{zoneId}/rates/{rateId}.
func (h *ShippingZoneAdminHandler) DeleteRate() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		zoneID := r.PathValue("zoneId")
		rateID := r.PathValue("rateId")
		if zoneID == "" || rateID == "" {
			httpshared.JSONError(w, apperror.Validation("zone id and rate id are required"))
			return
		}

		tier, err := h.zones.FindRateTierByID(r.Context(), rateID)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		if tier == nil {
			httpshared.JSONError(w, apperror.NotFound("rate tier not found"))
			return
		}
		if tier.ZoneID != zoneID {
			httpshared.JSONError(w, apperror.NotFound("rate tier not found in this zone"))
			return
		}

		if err := h.zones.DeleteRateTier(r.Context(), rateID); err != nil {
			httpshared.JSONError(w, err)
			return
		}

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"deleted": true,
		})
	}
}
