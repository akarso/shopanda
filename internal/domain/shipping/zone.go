package shipping

import (
	"errors"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/shared"
)

// Zone represents a geographic shipping zone with associated rate tiers.
type Zone struct {
	ID                    string
	Name                  string
	Countries             []string // ISO 3166-1 alpha-2 codes
	Priority              int      // higher priority wins on overlap
	Active                bool
	FreeShippingThreshold shared.Money // 0 amount = disabled
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// NewZone creates a new active shipping zone.
func NewZone(id, name string, countries []string, priority int) (Zone, error) {
	if id == "" {
		return Zone{}, errors.New("shipping: zone id must not be empty")
	}
	if name == "" {
		return Zone{}, errors.New("shipping: zone name must not be empty")
	}
	if len(countries) == 0 {
		return Zone{}, errors.New("shipping: zone must have at least one country")
	}
	normalized := make([]string, 0, len(countries))
	for _, c := range countries {
		if len(c) != 2 {
			return Zone{}, errors.New("shipping: country code must be 2 characters: " + c)
		}
		normalized = append(normalized, strings.ToUpper(c))
	}

	now := time.Now().UTC()
	return Zone{
		ID:        id,
		Name:      name,
		Countries: normalized,
		Priority:  priority,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
	}, nil
}

// maxTierGrams caps a tier boundary at 1000 t, the same limit as product weight.
const maxTierGrams int64 = 1_000_000_000

// RateTier is a weight band within a zone and its shipping price (PR-2011).
// Weights are whole grams, like product weight (PR-1992).
type RateTier struct {
	ID       string
	ZoneID   string
	MinGrams int64 // 0 = no minimum
	MaxGrams int64 // 0 = no maximum (unlimited); inclusive otherwise
	Price    shared.Money
}

// NewRateTier creates a new rate tier for a zone.
func NewRateTier(id, zoneID string, minGrams, maxGrams int64, price shared.Money) (RateTier, error) {
	if id == "" {
		return RateTier{}, errors.New("shipping: rate tier id must not be empty")
	}
	if zoneID == "" {
		return RateTier{}, errors.New("shipping: rate tier zone id must not be empty")
	}
	if minGrams < 0 || minGrams > maxTierGrams {
		return RateTier{}, errors.New("shipping: min weight must be between 0 and 1000000 kg")
	}
	if maxGrams < 0 || maxGrams > maxTierGrams {
		return RateTier{}, errors.New("shipping: max weight must be between 0 and 1000000 kg")
	}
	if maxGrams > 0 && maxGrams < minGrams {
		return RateTier{}, errors.New("shipping: max weight must be >= min weight")
	}
	if price.Amount() < 0 {
		return RateTier{}, errors.New("shipping: price must not be negative")
	}
	return RateTier{ID: id, ZoneID: zoneID, MinGrams: minGrams, MaxGrams: maxGrams, Price: price}, nil
}
