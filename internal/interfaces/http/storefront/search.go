package storefront

import (
	"net/http"
	"strconv"
	"strings"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// SearchHandler serves the public search endpoint.
type SearchHandler struct {
	engine              search.SearchEngine
	advancedSearchAttrs AdvancedSearchAttributeLister
	visibilityFacts     catalog.VisibilityFactsSource
	visibilityOpts      catalog.VisibilityOptions
}

// NewSearchHandler creates a SearchHandler with the given search engine.
func NewSearchHandler(engine search.SearchEngine) *SearchHandler {
	if engine == nil {
		panic("SearchHandler: search engine must not be nil")
	}
	return &SearchHandler{engine: engine}
}

// WithAdvancedSearchAttributes enables attr_* query params for flagged catalog attributes.
func (h *SearchHandler) WithAdvancedSearchAttributes(lister AdvancedSearchAttributeLister) *SearchHandler {
	h.advancedSearchAttrs = lister
	return h
}

// WithVisibilityFacts enables index filters + fail-closed post-filter when
// enforce is on (facts non-nil). Passes the same VisibleInSearch filter
// Search uses into Suggest only when facts are wired — engines do not bake
// visibility into Suggest semantics (PR-1079 review).
func (h *SearchHandler) WithVisibilityFacts(facts catalog.VisibilityFactsSource, opts catalog.VisibilityOptions) *SearchHandler {
	h.visibilityFacts = facts
	h.visibilityOpts = opts
	return h
}

// Search handles GET /api/v1/search.
func (h *SearchHandler) Search() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()

		query := search.SearchQuery{
			Text:    q.Get("q"),
			Sort:    q.Get("sort"),
			Filters: map[string]interface{}{},
		}
		if s := store.FromContext(r.Context()); s != nil {
			query.StoreID = s.ID
			query.Currency = s.Currency
		}

		if v := q.Get("limit"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				httpshared.JSONError(w, apperror.Validation("limit must be a non-negative integer"))
				return
			}
			query.Limit = n
		}

		if v := q.Get("offset"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				httpshared.JSONError(w, apperror.Validation("offset must be a non-negative integer"))
				return
			}
			query.Offset = n
		}

		if v := q.Get("category"); v != "" {
			query.Filters["category"] = v
		}

		if h.advancedSearchAttrs != nil {
			allowed, err := h.advancedSearchAttrs.ListAdvancedSearchAttributes(r.Context())
			if err != nil {
				httpshared.JSONError(w, err)
				return
			}
			searchApplyAttributeFilters(&query, q, allowed)
		}

		if h.visibilityFacts != nil {
			search.ApplyVisibilityAxisFilter(&query, search.VisibilityFilterSearch)
		}
		search.HideZeroStock(&query) // PR-1983

		result, err := h.engine.Search(r.Context(), query)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		// Fail-closed post-filter when enforce is on: facts!=nil is not proof
		// the engine honored new filter keys (stale Meili schema / ignored keys).
		if h.visibilityFacts != nil {
			result, err = filterSearchHitsByVisibility(r, result, catalog.VisibilitySurfaceSearch, h.visibilityFacts, h.visibilityOpts)
			if err != nil {
				httpshared.JSONError(w, err)
				return
			}
		}

		httpshared.JSON(w, http.StatusOK, searchResponse(result))
	}
}

// Suggest handles GET /api/v1/search/suggest.
func (h *SearchHandler) Suggest() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()

		prefix := strings.TrimSpace(q.Get("q"))
		if prefix == "" {
			httpshared.JSON(w, http.StatusOK, map[string]interface{}{"suggestions": []interface{}{}})
			return
		}

		limit := search.DefaultSuggestLimit
		if v := q.Get("limit"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				httpshared.JSONError(w, apperror.Validation("limit must be a positive integer"))
				return
			}
			if n < 1 {
				httpshared.JSONError(w, apperror.Validation("limit must be a positive integer"))
				return
			}
			if n > search.MaxSuggestLimit {
				n = search.MaxSuggestLimit
			}
			limit = n
		}

		sq := search.SuggestQuery{Prefix: prefix, Limit: limit}
		if h.visibilityFacts != nil {
			search.ApplySuggestVisibilityAxisFilter(&sq, search.VisibilityFilterSearch)
		}
		search.HideZeroStockSuggest(&sq) // PR-1983

		suggestions, err := h.engine.Suggest(r.Context(), sq)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		if h.visibilityFacts != nil {
			suggestions, err = filterSuggestionsByVisibility(r, suggestions, h.visibilityFacts, h.visibilityOpts)
			if err != nil {
				httpshared.JSONError(w, err)
				return
			}
		}

		items := make([]map[string]interface{}, len(suggestions))
		for i, s := range suggestions {
			items[i] = map[string]interface{}{
				"text": s.Text,
				"type": s.Type,
				"url":  s.URL,
			}
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{"suggestions": items})
	}
}

// searchResponse builds the response body for a search result.
func searchResponse(r search.SearchResult) map[string]interface{} {
	products := make([]map[string]interface{}, len(r.Products))
	for i, p := range r.Products {
		products[i] = map[string]interface{}{
			"id":          p.ID,
			"name":        p.Name,
			"slug":        p.Slug,
			"description": p.Description,
			"attributes":  p.Attributes,
		}
	}

	facets := map[string]interface{}{}
	for k, vals := range r.Facets {
		items := make([]map[string]interface{}, len(vals))
		for i, fv := range vals {
			items[i] = map[string]interface{}{
				"value": fv.Value,
				"count": fv.Count,
			}
		}
		facets[k] = items
	}

	return map[string]interface{}{
		"products": products,
		"total":    r.Total,
		"facets":   facets,
	}
}
