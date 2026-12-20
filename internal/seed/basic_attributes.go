package seed

import (
	"context"

	adminApp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/config"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// BasicAttributeGroupCode is the code of the seeded "Basic" attribute group.
// Nothing in core reads it; the merchant may edit, hide or delete it.
const BasicAttributeGroupCode = "basic"

// basicAttributesSeededKey marks that the Basic group was offered once.
// Later seed runs do nothing, so a group or attribute the merchant removed
// does not come back.
const basicAttributesSeededKey = "catalog.basic_attribute_group_seeded"

// BasicAttributesSeeder adds the optional "Basic" attribute group (brand,
// EAN, MPN, country of origin, dimensions, warranty, condition) — PR-1993.
type BasicAttributesSeeder struct{}

func (s *BasicAttributesSeeder) Name() string { return "basic-attributes" }

func (s *BasicAttributesSeeder) Seed(ctx context.Context, deps Deps) error {
	return seedBasicAttributes(ctx, postgres.NewConfigRepo(deps.DB), deps.Logger)
}

func basicAttributeDefinitions() []catalog.Attribute {
	return []catalog.Attribute{
		// Options are the merchant's own brands; add them in Attributes.
		{Code: "brand", Label: "Brand", Type: catalog.AttributeTypeSelect},
		{Code: "ean", Label: "EAN / GTIN", Type: catalog.AttributeTypeText},
		{Code: "mpn", Label: "Manufacturer part number", Type: catalog.AttributeTypeText},
		{Code: "country_of_origin", Label: "Country of origin", Type: catalog.AttributeTypeText},
		{Code: "length_cm", Label: "Length (cm)", Type: catalog.AttributeTypeNumber},
		{Code: "width_cm", Label: "Width (cm)", Type: catalog.AttributeTypeNumber},
		{Code: "height_cm", Label: "Height (cm)", Type: catalog.AttributeTypeNumber},
		{Code: "warranty_months", Label: "Warranty (months)", Type: catalog.AttributeTypeNumber},
		{Code: "condition", Label: "Condition", Type: catalog.AttributeTypeSelect, Options: catalog.AttributeOptionsFromValues("new", "used")},
	}
}

func seedBasicAttributes(ctx context.Context, cfg config.Repository, log logger.Logger) error {
	done, err := cfg.Get(ctx, basicAttributesSeededKey)
	if err != nil {
		return err
	}
	if done == true {
		log.Info("seed.basic_attributes.skip", map[string]interface{}{"reason": "already seeded"})
		return nil
	}

	store := adminApp.NewAttributeStore(cfg)
	existing, err := store.ListAttributes(ctx, "")
	if err != nil {
		return err
	}
	known := make(map[string]struct{}, len(existing))
	for _, a := range existing {
		known[a.Code] = struct{}{}
	}
	definitions := basicAttributeDefinitions()
	codes := make([]string, 0, len(definitions))
	for _, attr := range definitions {
		codes = append(codes, attr.Code)
		if _, ok := known[attr.Code]; ok {
			// Keep the merchant's own definition; the group still lists it.
			continue
		}
		if err := store.CreateAttribute(ctx, attr); err != nil {
			return err
		}
	}

	groups, err := store.ListGroups(ctx)
	if err != nil {
		return err
	}
	if !hasAttributeGroup(groups, BasicAttributeGroupCode) {
		group, err := catalog.NewAttributeGroup(BasicAttributeGroupCode, "Basic")
		if err != nil {
			return err
		}
		group.Attributes = codes
		if err := store.CreateGroup(ctx, group); err != nil {
			return err
		}
		log.Info("seed.basic_attributes.created", map[string]interface{}{"group": BasicAttributeGroupCode})
	}
	return cfg.Set(ctx, basicAttributesSeededKey, true)
}

func hasAttributeGroup(groups []catalog.AttributeGroup, code string) bool {
	for _, g := range groups {
		if g.Code == code {
			return true
		}
	}
	return false
}
