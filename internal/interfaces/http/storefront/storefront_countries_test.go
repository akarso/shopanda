package storefront

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/shipping"
)

func TestCheckoutCountryOptions_FromActiveZones(t *testing.T) {
	poland, err := shipping.NewZone("z-pl", "Poland", []string{"PL"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	germany, err := shipping.NewZone("z-de", "Germany", []string{"de"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	paused, err := shipping.NewZone("z-fr", "France", []string{"FR"}, 9)
	if err != nil {
		t.Fatal(err)
	}
	paused.Active = false

	h := NewStorefrontHandler(nil, nil, nil, nil, nil, nil).WithShippingZones(&sellToZoneRepo{
		zones: []shipping.Zone{paused, germany, poland},
	})
	options := h.checkoutCountryOptions(context.Background(), "pl")
	if len(options) != 2 {
		t.Fatalf("options = %+v, want Germany and Poland", options)
	}
	if options[0].Value != "DE" || options[0].Label != "Germany" || options[0].Selected {
		t.Fatalf("first option = %+v", options[0])
	}
	if options[1].Value != "PL" || options[1].Label != "Poland" || !options[1].Selected {
		t.Fatalf("second option = %+v", options[1])
	}
	if h.unsoldCountryMessage(context.Background(), "FR") == "" {
		t.Fatal("inactive-zone country should be refused")
	}
	if h.unsoldCountryMessage(context.Background(), "PL") != "" {
		t.Fatal("Poland is on an active zone")
	}
}

func TestStorefrontCountryName_Poland(t *testing.T) {
	if got := storefrontCountryName("en", "pl"); got != "Poland" {
		t.Fatalf("name = %q, want Poland", got)
	}
	if got := storefrontCountryName("pl", "de"); got != "Niemcy" {
		t.Fatalf("pl name = %q, want Niemcy", got)
	}
	if got := storefrontCountryName("xx-invalid!", "de"); got != "Germany" {
		t.Fatalf("bad lang = %q, want Germany", got)
	}
}

type sellToZoneRepo struct {
	zones []shipping.Zone
}

func (r *sellToZoneRepo) ListZones(context.Context) ([]shipping.Zone, error) {
	return r.zones, nil
}
func (r *sellToZoneRepo) FindZoneByID(context.Context, string) (*shipping.Zone, error) {
	return nil, nil
}
func (r *sellToZoneRepo) CreateZone(context.Context, *shipping.Zone) error { return nil }
func (r *sellToZoneRepo) UpdateZone(context.Context, *shipping.Zone) error { return nil }
func (r *sellToZoneRepo) DeleteZone(context.Context, string) error         { return nil }
func (r *sellToZoneRepo) ListRateTiers(context.Context, string) ([]shipping.RateTier, error) {
	return nil, nil
}
func (r *sellToZoneRepo) CreateRateTier(context.Context, *shipping.RateTier) error { return nil }
func (r *sellToZoneRepo) UpdateRateTier(context.Context, *shipping.RateTier) error { return nil }
func (r *sellToZoneRepo) FindRateTierByID(context.Context, string) (*shipping.RateTier, error) {
	return nil, nil
}
func (r *sellToZoneRepo) DeleteRateTier(context.Context, string) error { return nil }
