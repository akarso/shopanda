package admin

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/google/uuid"
)

// MaxBatchAttributeProducts caps how many products one batch attribute
// update may touch (PR-1985).
const MaxBatchAttributeProducts = 500

// attributeDefinitions lists the attribute definitions the product form uses.
type attributeDefinitions interface {
	ListAttributes(ctx context.Context, groupCode string) ([]catalog.Attribute, error)
}

// ProductAttributeBatch writes chosen attribute values onto many products in
// one all-or-nothing step (PR-1985). Only the attributes in the request are
// written; every other attribute on each product stays as it is.
type ProductAttributeBatch struct {
	attrs  attributeDefinitions
	writer catalog.ProductAttributeBatchWriter
	groups attributeGroupLister
}

// attributeGroupLister lists the attribute groups (AttributeStore).
type attributeGroupLister interface {
	ListGroups(ctx context.Context) ([]catalog.AttributeGroup, error)
}

// WithGroups wires the attribute groups a batch attribute group is checked
// against (PR-2157b). Without it, a batch that sets a group is refused.
func (b *ProductAttributeBatch) WithGroups(groups attributeGroupLister) *ProductAttributeBatch {
	b.groups = groups
	return b
}

// ChoosableGroups returns the groups a product chooses (PerProduct), sorted
// by code; none when the groups are not wired.
func (b *ProductAttributeBatch) ChoosableGroups(ctx context.Context) ([]catalog.AttributeGroup, error) {
	if b.groups == nil {
		return nil, nil
	}
	groups, err := b.groups.ListGroups(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]catalog.AttributeGroup, 0, len(groups))
	for _, g := range groups {
		if g.PerProduct {
			out = append(out, g)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, nil
}

// NewProductAttributeBatch creates the batch service.
func NewProductAttributeBatch(attrs attributeDefinitions, writer catalog.ProductAttributeBatchWriter) *ProductAttributeBatch {
	if attrs == nil {
		panic("ProductAttributeBatch: attribute definitions must not be nil")
	}
	if writer == nil {
		panic("ProductAttributeBatch: writer must not be nil")
	}
	return &ProductAttributeBatch{attrs: attrs, writer: writer}
}

// Attributes returns the attribute definitions a batch may set, sorted by code.
func (b *ProductAttributeBatch) Attributes(ctx context.Context) ([]catalog.Attribute, error) {
	return b.attrs.ListAttributes(ctx, "")
}

// Apply validates ids, values, the tax class and the attribute group, then
// writes them onto every product. Ids are normalized to canonical UUID
// form, deduplicated (first occurrence order kept) and returned. Each value
// is checked against its attribute definition (type, select options,
// required). taxClass nil leaves each product's class; "" sets the shop
// default (PR-1913j). attributeGroup nil leaves each product's group; ""
// clears it; another code must be a group a product chooses (PR-2157b).
// One bad value rejects the whole request and nothing is written.
func (b *ProductAttributeBatch) Apply(ctx context.Context, ids []string, values map[string]interface{}, taxClass, attributeGroup *string) ([]string, error) {
	unique, err := normalizeBatchProductIDs(ids)
	if err != nil {
		return nil, err
	}
	if len(values) == 0 && taxClass == nil && attributeGroup == nil {
		return nil, apperror.Validation("choose at least one attribute, the tax class or the attribute group to change")
	}
	change := catalog.ProductBatchChange{Attributes: values}
	if taxClass != nil {
		class, err := catalog.NormalizeProductTaxClass(*taxClass)
		if err != nil {
			return nil, apperror.Validation(err.Error())
		}
		change.TaxClass = &class
	}
	if attributeGroup != nil {
		code, err := b.checkGroup(ctx, *attributeGroup)
		if err != nil {
			return nil, err
		}
		change.AttributeGroup = &code
	}
	defs, err := b.attrs.ListAttributes(ctx, "")
	if err != nil {
		return nil, err
	}
	byCode := make(map[string]catalog.Attribute, len(defs))
	for _, d := range defs {
		byCode[d.Code] = d
	}
	codes := make([]string, 0, len(values))
	for code := range values {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		def, ok := byCode[code]
		if !ok {
			return nil, apperror.Validation(fmt.Sprintf("unknown attribute %q", code))
		}
		if err := def.Validate(values[code]); err != nil {
			return nil, apperror.Validation(err.Error())
		}
	}
	if err := b.writer.SetBatch(ctx, unique, change); err != nil {
		return nil, err
	}
	return unique, nil
}

// checkGroup trims code and checks it is "" or a group a product chooses.
func (b *ProductAttributeBatch) checkGroup(ctx context.Context, raw string) (string, error) {
	code := strings.TrimSpace(raw)
	if code == "" {
		return "", nil
	}
	if b.groups == nil {
		return "", apperror.Internal("product attribute batch: attribute groups are not configured")
	}
	groups, err := b.groups.ListGroups(ctx)
	if err != nil {
		return "", err
	}
	if err := catalog.ValidateChosenAttributeGroup(groups, code); err != nil {
		return "", apperror.Validation(err.Error())
	}
	return code, nil
}

func normalizeBatchProductIDs(ids []string) ([]string, error) {
	seen := make(map[string]struct{}, len(ids))
	unique := make([]string, 0, len(ids))
	for _, raw := range ids {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			return nil, apperror.Validation(fmt.Sprintf("invalid product id %q", raw))
		}
		id := parsed.String()
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return nil, apperror.Validation("select at least one product")
	}
	if len(unique) > MaxBatchAttributeProducts {
		return nil, apperror.Validation(fmt.Sprintf("select at most %d products at once", MaxBatchAttributeProducts))
	}
	return unique, nil
}
