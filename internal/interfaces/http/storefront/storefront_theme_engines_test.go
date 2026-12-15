package storefront

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/theme"
)

// PR-2220: full-page cache keys carry the theme code of the request store.
func TestFPCThemeToken_PerStore(t *testing.T) {
	h := NewStorefrontHandler(&theme.Engine{}, nil, nil, composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), nil)
	h.SetFPCThemeToken("alpha")
	h.SetStoreEngine("de", &theme.Engine{}, "beta")
	for _, c := range []struct {
		ctx  context.Context
		want string
	}{
		{context.Background(), "alpha"},
		{store.WithStore(context.Background(), &store.Store{ID: "pl"}), "alpha"},
		{store.WithStore(context.Background(), &store.Store{ID: "de"}), "beta"},
	} {
		if got := h.fpcThemeTokenValue(c.ctx); got != c.want {
			t.Errorf("token = %q, want %q", got, c.want)
		}
	}
}
