package weightrate_test

import (
	"context"
	"errors"
	"testing"

	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/infrastructure/weightrate"
)

type zoneRepo struct {
	shipping.ZoneRepository
	zones []shipping.Zone
	tiers map[string][]shipping.RateTier
	err   error
}

func (r zoneRepo) ListZones(context.Context) ([]shipping.Zone, error) { return r.zones, r.err }
func (r zoneRepo) ListRateTiers(_ context.Context, zoneID string) ([]shipping.RateTier, error) {
	return r.tiers[zoneID], nil
}

func repo(t *testing.T) zoneRepo {
	t.Helper()
	z, err := shipping.NewZone("pl", "Poland", []string{"PL"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	light, _ := shipping.NewRateTier("light", "pl", 0, 2000, shared.MustNewMoney(1500, "PLN"))
	heavy, _ := shipping.NewRateTier("heavy", "pl", 2001, 0, shared.MustNewMoney(3000, "PLN"))
	return zoneRepo{zones: []shipping.Zone{z}, tiers: map[string][]shipping.RateTier{"pl": {light, heavy}}}
}

func TestCalculateRate_PricesFromZoneTier(t *testing.T) {
	p := weightrate.NewProvider(repo(t))
	rate, err := p.CalculateRate(context.Background(), shipping.QuoteRequest{
		CartID: "c1", Currency: "PLN", Country: "PL", WeightGrams: 1500, WeightKnown: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rate.Cost.Amount() != 1500 || rate.Cost.Currency() != "PLN" || rate.ProviderRef != "weight_based:pl:light" {
		t.Fatalf("rate = %+v", rate)
	}
	rate, err = p.CalculateRate(context.Background(), shipping.QuoteRequest{
		CartID: "c1", Currency: "PLN", Country: "PL", WeightGrams: 2500, WeightKnown: true,
	})
	if err != nil || rate.Cost.Amount() != 3000 {
		t.Fatalf("heavy: %+v %v", rate, err)
	}
}

func TestCalculateRate_UnknownWeightIsNoRateNotZero(t *testing.T) {
	p := weightrate.NewProvider(repo(t))
	_, err := p.CalculateRate(context.Background(), shipping.QuoteRequest{
		CartID: "c1", Currency: "PLN", Country: "PL", WeightGrams: 0, WeightKnown: false,
	})
	if !errors.Is(err, shipping.ErrNoRate) {
		t.Fatalf("err = %v, want ErrNoRate", err)
	}
}

func TestCalculateRate_NoCountryOrZoneIsNoRate(t *testing.T) {
	p := weightrate.NewProvider(repo(t))
	for _, country := range []string{"", "DE"} {
		_, err := p.CalculateRate(context.Background(), shipping.QuoteRequest{
			CartID: "c1", Currency: "PLN", Country: country, WeightGrams: 100, WeightKnown: true,
		})
		if !errors.Is(err, shipping.ErrNoRate) {
			t.Fatalf("country %q: err = %v, want ErrNoRate", country, err)
		}
	}
}

func TestCalculateRate_RepositoryErrorIsSystemError(t *testing.T) {
	r := repo(t)
	r.err = errors.New("db down")
	_, err := weightrate.NewProvider(r).CalculateRate(context.Background(), shipping.QuoteRequest{
		CartID: "c1", Currency: "PLN", Country: "PL", WeightGrams: 100, WeightKnown: true,
	})
	if err == nil || errors.Is(err, shipping.ErrNoRate) {
		t.Fatalf("err = %v, want a system error", err)
	}
}

func TestSchema_DisabledByDefault(t *testing.T) {
	s := weightrate.Schema()
	if s.DefaultEnabled || s.DefaultTitle != "Shipping by weight" || len(s.Fields) != 0 {
		t.Fatalf("schema = %+v", s)
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
}
