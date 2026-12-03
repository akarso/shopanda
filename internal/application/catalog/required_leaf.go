package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"

	assignmentdomain "github.com/akarso/shopanda/internal/domain/assignment"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// ComponentVariantProbe is how many variants we load to decide that a required
// component has exactly one. Two is enough to reject a multi-variant component
// without paging the whole catalog. The visibility and search SQL checks
// COUNT(*) = 1 for the same rule; keep those queries in sync with this probe.
const ComponentVariantProbe = 2

// RequiredLeaf is one required bundle component that passed the shared
// active-leaf and exactly-one-variant checks.
type RequiredLeaf struct {
	Component catalog.BundleComponent
	Product   *catalog.Product
	Variant   catalog.Variant
}

// productIDLister is an optional batch read. ProductRepository does not
// require it; postgres implements it so a dynamic bundle does not FindByID
// once per component. Callers that only have FindByID still work.
type productIDLister interface {
	ListByIDs(ctx context.Context, ids []string) (map[string]*catalog.Product, error)
}

// RequiredLeafVariants loads the required components of bundleProductID and
// returns each one with its single leaf variant.
//
// Optional components are ignored. An empty required set, a required quantity
// below 1, more than catalog.MaxBundleRequiredComponents required rows, a
// missing product, an inactive product (unless ctx includes non-active
// products), a non-leaf type, or any component that does not have exactly one
// variant is a validation error. Repository failures are returned wrapped.
//
// Pricing, checkout reservation, and available-quantity resolution all use
// this walk so those checks cannot drift.
func RequiredLeafVariants(
	ctx context.Context,
	products catalog.ProductRepository,
	variants catalog.VariantRepository,
	components catalog.BundleComponentRepository,
	bundleProductID string,
) ([]RequiredLeaf, error) {
	if products == nil || variants == nil {
		return nil, apperror.Validation("catalog repositories are required")
	}
	if components == nil {
		return nil, apperror.Validation("bundle component repository is required")
	}
	rows, err := components.ListByBundleID(ctx, bundleProductID)
	if err != nil {
		return nil, fmt.Errorf("bundle %s components: %w", bundleProductID, err)
	}

	required := make([]catalog.BundleComponent, 0)
	for _, component := range rows {
		if !component.Required {
			continue
		}
		if component.Quantity < 1 {
			return nil, BundleCustomerError(apperror.Validation(fmt.Sprintf("dynamic bundle component %s has invalid quantity", component.ComponentProductID)))
		}
		required = append(required, component)
	}
	if len(required) == 0 {
		return nil, BundleCustomerError(apperror.Validation(fmt.Sprintf("dynamic bundle %s has no required components", bundleProductID)))
	}
	if len(required) > catalog.MaxBundleRequiredComponents {
		return nil, BundleCustomerError(apperror.Validation(fmt.Sprintf(
			"dynamic bundle %s has %d required components; the maximum is %d",
			bundleProductID, len(required), catalog.MaxBundleRequiredComponents,
		)))
	}

	loadCtx := ctx
	if !catalog.IncludeNonActiveProducts(ctx) {
		loadCtx = catalog.WithIncludeNonActiveProducts(ctx)
	}
	allowInactive := catalog.IncludeNonActiveProducts(ctx)
	productIDs := make([]string, len(required))
	for i, component := range required {
		productIDs[i] = component.ComponentProductID
	}
	byID, err := loadProductsByID(loadCtx, products, productIDs)
	if err != nil {
		return nil, err
	}
	for _, component := range required {
		product := byID[component.ComponentProductID]
		if product == nil {
			return nil, BundleCustomerError(apperror.Validation(fmt.Sprintf("dynamic bundle component %s was not found", component.ComponentProductID)))
		}
		if !allowInactive && product.Status != catalog.StatusActive {
			return nil, BundleCustomerError(apperror.Validation(fmt.Sprintf("dynamic bundle component %s is not active", component.ComponentProductID)))
		}
		if !product.Type.IsBundleComponentLeafType() {
			return nil, BundleCustomerError(apperror.Validation(fmt.Sprintf(
				"dynamic bundle component %s must be a simple, virtual, or downloadable product",
				component.ComponentProductID,
			)))
		}
		if catalog.LinkedParentBlocksPurchase(product, catalog.AssignmentContextFrom(ctx)) {
			return nil, apperror.Validation(catalog.RequiresLinkedParentNotPurchasableMessage)
		}
	}

	variantsByProduct, err := variants.ListByProductIDs(ctx, productIDs, ComponentVariantProbe)
	if err != nil {
		return nil, fmt.Errorf("bundle %s component variants: %w", bundleProductID, err)
	}
	leaves := make([]RequiredLeaf, len(required))
	for i, component := range required {
		found := variantsByProduct[component.ComponentProductID]
		if len(found) != 1 {
			return nil, BundleCustomerError(apperror.Validation(fmt.Sprintf(
				"dynamic bundle component %s must have exactly one variant",
				component.ComponentProductID,
			)))
		}
		leaves[i] = RequiredLeaf{
			Component: component,
			Product:   byID[component.ComponentProductID],
			Variant:   found[0],
		}
	}
	return leaves, nil
}

// RejectRequiredLinkedParentLeaves denies a bundle whose required child has
// RequiresLinkedParent set and assignment empty. Used by cart and checkout
// for every bundle type, not only dynamic explode. Optional components are
// ignored. A missing products or components repo is a no-op.
func RejectRequiredLinkedParentLeaves(
	ctx context.Context,
	products catalog.ProductRepository,
	components catalog.BundleComponentRepository,
	bundleProductID string,
	assignment catalog.AssignmentContext,
) error {
	if products == nil || components == nil {
		return nil
	}
	bundleProductID = strings.TrimSpace(bundleProductID)
	if bundleProductID == "" {
		return nil
	}
	rows, err := components.ListByBundleID(ctx, bundleProductID)
	if err != nil {
		return fmt.Errorf("bundle %s components: %w", bundleProductID, err)
	}
	return RejectRequiredLinkedParentLeavesFromRows(ctx, products, rows, assignment)
}

// RejectRequiredLinkedParentLeavesFromRows is RejectRequiredLinkedParentLeaves
// for component rows the caller already loaded.
func RejectRequiredLinkedParentLeavesFromRows(
	ctx context.Context,
	products productByID,
	rows []catalog.BundleComponent,
	assignment catalog.AssignmentContext,
) error {
	if products == nil {
		return nil
	}
	byID, err := BundleComponentProducts(ctx, products, rows)
	if err != nil {
		return err
	}
	return RejectRequiredLinkedParentLeavesFromProducts(rows, byID, assignment)
}

// RejectRequiredLinkedParentLeavesFromProducts is
// RejectRequiredLinkedParentLeaves for component rows and products the
// caller already loaded.
func RejectRequiredLinkedParentLeavesFromProducts(
	rows []catalog.BundleComponent,
	byID map[string]*catalog.Product,
	assignment catalog.AssignmentContext,
) error {
	for _, id := range requiredComponentIDs(rows) {
		if catalog.LinkedParentBlocksPurchase(byID[id], assignment) {
			return apperror.Validation(catalog.RequiresLinkedParentNotPurchasableMessage)
		}
	}
	return nil
}

// DownloadableFileCounter counts product → asset attachments for sell-path
// gates (PR-1074). Cart, checkout, and RejectRequiredMissingDownloadableFileLeaves
// share this shape so the counter cannot drift.
type DownloadableFileCounter interface {
	CountByProductID(ctx context.Context, productID string) (int, error)
}

// RejectRequiredMissingDownloadableFileLeaves denies a bundle whose required
// child is TypeDownloadable with zero attached files. Used by cart and
// checkout for every bundle type (fixed and dynamic), not only explode.
// Optional components are ignored. A missing products or components repo is
// a no-op. A nil files counter fails closed when a required leaf is
// downloadable (same as cart ensureDownloadableHasFile). Draft file-less
// downloadable leaves are rejected too — AutoBasis does not override.
func RejectRequiredMissingDownloadableFileLeaves(
	ctx context.Context,
	products catalog.ProductRepository,
	components catalog.BundleComponentRepository,
	files DownloadableFileCounter,
	bundleProductID string,
) error {
	if products == nil || components == nil {
		return nil
	}
	bundleProductID = strings.TrimSpace(bundleProductID)
	if bundleProductID == "" {
		return nil
	}
	rows, err := components.ListByBundleID(ctx, bundleProductID)
	if err != nil {
		return fmt.Errorf("bundle %s components: %w", bundleProductID, err)
	}
	return RejectRequiredMissingDownloadableFileLeavesFromRows(ctx, products, files, bundleProductID, rows)
}

// RejectRequiredMissingDownloadableFileLeavesFromRows is
// RejectRequiredMissingDownloadableFileLeaves for component rows the caller
// already loaded.
func RejectRequiredMissingDownloadableFileLeavesFromRows(
	ctx context.Context,
	products productByID,
	files DownloadableFileCounter,
	bundleProductID string,
	rows []catalog.BundleComponent,
) error {
	if products == nil {
		return nil
	}
	byID, err := BundleComponentProducts(ctx, products, rows)
	if err != nil {
		return err
	}
	return RejectRequiredMissingDownloadableFileLeavesFromProducts(ctx, files, bundleProductID, rows, byID)
}

// RejectRequiredMissingDownloadableFileLeavesFromProducts is
// RejectRequiredMissingDownloadableFileLeaves for component rows and
// products the caller already loaded.
func RejectRequiredMissingDownloadableFileLeavesFromProducts(
	ctx context.Context,
	files DownloadableFileCounter,
	bundleProductID string,
	rows []catalog.BundleComponent,
	byID map[string]*catalog.Product,
) error {
	for _, id := range requiredComponentIDs(rows) {
		p := byID[id]
		if p == nil || p.Type != catalog.TypeDownloadable {
			continue
		}
		if files == nil {
			return apperror.Internal("downloadable file repository is not configured")
		}
		n, err := files.CountByProductID(ctx, p.ID)
		if err != nil {
			return fmt.Errorf("bundle %s component %s downloadable files: %w", bundleProductID, p.ID, err)
		}
		if catalog.DownloadableMissingFileBlocksPurchase(p, n) {
			return apperror.Validation(catalog.DownloadableMissingFileNotPurchasableMessage)
		}
	}
	return nil
}

// LinkedParentChildProductIDs is the products IsEligible must accept for
// this cart/order line. A RequiresLinkedParent product is itself. A bundle
// contributes each required leaf that has the flag. Other types are empty.
func LinkedParentChildProductIDs(
	ctx context.Context,
	products productByID,
	components bundleComponentsByBundle,
	p *catalog.Product,
) ([]string, error) {
	if p == nil {
		return nil, nil
	}
	if p.RequiresLinkedParent {
		return []string{p.ID}, nil
	}
	return RequiredFlaggedLeafIDs(ctx, products, components, p)
}

// RequiredFlaggedLeafIDs lists required bundle leaves that have
// RequiresLinkedParent. It does not short-circuit when the bundle itself
// is flagged. A non-bundle, or a missing repository, returns an empty list.
func RequiredFlaggedLeafIDs(
	ctx context.Context,
	products productByID,
	components bundleComponentsByBundle,
	p *catalog.Product,
) ([]string, error) {
	if p == nil || p.Type != catalog.TypeBundle || products == nil || components == nil {
		return nil, nil
	}
	rows, err := components.ListByBundleID(ctx, p.ID)
	if err != nil {
		return nil, fmt.Errorf("bundle %s components: %w", p.ID, err)
	}
	return RequiredFlaggedLeafIDsFromRows(ctx, products, p, rows)
}

// RequiredFlaggedLeafIDsFromRows is RequiredFlaggedLeafIDs for component rows
// the caller already loaded.
func RequiredFlaggedLeafIDsFromRows(
	ctx context.Context,
	products productByID,
	p *catalog.Product,
	rows []catalog.BundleComponent,
) ([]string, error) {
	if p == nil || p.Type != catalog.TypeBundle || products == nil {
		return nil, nil
	}
	byID, err := BundleComponentProducts(ctx, products, rows)
	if err != nil {
		return nil, err
	}
	return RequiredFlaggedLeafIDsFromProducts(p, rows, byID)
}

// RequiredFlaggedLeafIDsFromProducts is RequiredFlaggedLeafIDs for component
// rows and products the caller already loaded.
func RequiredFlaggedLeafIDsFromProducts(
	p *catalog.Product,
	rows []catalog.BundleComponent,
	byID map[string]*catalog.Product,
) ([]string, error) {
	if p == nil || p.Type != catalog.TypeBundle {
		return nil, nil
	}
	out := make([]string, 0)
	for _, id := range requiredComponentIDs(rows) {
		if byID[id] != nil && byID[id].RequiresLinkedParent {
			out = append(out, id)
		}
	}
	return out, nil
}

// MultiLeafParentUnitMessage is the refusal when one owned card would be
// written onto every required linked ticket in a kit.
const MultiLeafParentUnitMessage = "a card binds one ticket. Choose assign later for a kit with more than one linked ticket."

// RejectMultiLeafParentUnit refuses assignment_parent_unit_id when more
// than one required leaf needs a linked parent. Assign later stays valid.
// A single flagged leaf may still name a parent unit.
func RejectMultiLeafParentUnit(ids []string, assignment catalog.AssignmentContext) error {
	if strings.TrimSpace(assignment.ParentUnitID) == "" {
		return nil
	}
	seen := make(map[string]struct{})
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		seen[id] = struct{}{}
	}
	if len(seen) > 1 {
		return apperror.Validation(MultiLeafParentUnitMessage)
	}
	return nil
}

const (
	// KitOneOrderLineMessage refuses a per-ticket map on a kit that stays one order line.
	KitOneOrderLineMessage = "this kit stays one order line. Choose assign later for each ticket."
	// KitLeafSingleChoiceMessage refuses a per-ticket map when the kit has fewer than two flagged tickets.
	KitLeafSingleChoiceMessage = "this kit has one linked ticket; choose assign later or a card on the kit."
	// KitLeafBothChoiceMessage refuses Assign later and a card on the same ticket.
	KitLeafBothChoiceMessage = "choose assign later or one card for this ticket, not both."
	// KitLeafMissingChoiceMessage refuses a ticket entry that names neither Assign later nor a card.
	KitLeafMissingChoiceMessage = "choose assign later or one card for each ticket."
	// KitLeafNotInKitMessage refuses a ticket id that is not a required linked leaf.
	KitLeafNotInKitMessage = "that ticket is not part of this kit."
	// KitLeafMixedAssignmentMessage refuses a per-ticket map combined with a kit-level stamp.
	KitLeafMixedAssignmentMessage = "choose one assignment for each ticket."
	// KitLeafDuplicateUnitMessage refuses the same owned card on two tickets.
	KitLeafDuplicateUnitMessage = "one card binds one ticket."
)

// RejectLeafAssignmentSet checks a per-ticket map. An exploded kit with more
// than one required linked ticket must name Assign later or one card for
// each of those tickets, and must not also carry a kit-level stamp. A kit
// that stays one order line cannot store that map. A single flagged leaf
// keeps the kit-level stamp.
func RejectLeafAssignmentSet(product *catalog.Product, ids []string, assignment catalog.AssignmentContext) error {
	if len(assignment.Leaves) == 0 {
		return nil
	}
	if product == nil || !product.ExplodeOrderLines {
		return apperror.Validation(KitOneOrderLineMessage)
	}
	allowed := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		allowed[id] = struct{}{}
	}
	if len(allowed) < 2 {
		return apperror.Validation(KitLeafSingleChoiceMessage)
	}
	if assignment.Deferred || strings.TrimSpace(assignment.ParentProductID) != "" || strings.TrimSpace(assignment.ParentUnitID) != "" {
		return apperror.Validation(KitLeafMixedAssignmentMessage)
	}
	seenUnit := make(map[string]struct{}, len(assignment.Leaves))
	for id, leaf := range assignment.Leaves {
		id = strings.TrimSpace(id)
		if _, ok := allowed[id]; !ok {
			return apperror.Validation(KitLeafNotInKitMessage)
		}
		unit := strings.TrimSpace(leaf.ParentUnitID)
		if leaf.Deferred && unit != "" {
			return apperror.Validation(KitLeafBothChoiceMessage)
		}
		if !leaf.Deferred && unit == "" {
			return apperror.Validation(KitLeafMissingChoiceMessage)
		}
		if unit == "" {
			continue
		}
		key := unit
		if canon, ok := assignmentdomain.CanonicalUnitID(unit); ok {
			key = canon
		}
		if _, dup := seenUnit[key]; dup {
			return apperror.Validation(KitLeafDuplicateUnitMessage)
		}
		seenUnit[key] = struct{}{}
	}
	for id := range allowed {
		if _, ok := assignment.Leaves[id]; !ok {
			return apperror.Validation(catalog.RequiresLinkedParentNotPurchasableMessage)
		}
	}
	return nil
}

// BundleCustomerError returns a validation error whose Message is
// catalog.BundleCannotBeReservedMessage. detail stays available via Unwrap
// for logs. A detail that already uses that message is returned unchanged
// so callers can wrap again without nesting the same customer string.
func BundleCustomerError(detail error) error {
	if detail == nil {
		return nil
	}
	var appErr *apperror.Error
	if errors.As(detail, &appErr) && appErr.Message == catalog.BundleCannotBeReservedMessage {
		return detail
	}
	return apperror.Wrap(apperror.CodeValidation, catalog.BundleCannotBeReservedMessage, detail)
}

type productByID interface {
	FindByID(ctx context.Context, id string) (*catalog.Product, error)
}

type bundleComponentsByBundle interface {
	ListByBundleID(ctx context.Context, bundleProductID string) ([]catalog.BundleComponent, error)
}

// BundleComponentProducts loads every component product in rows once,
// required and optional. Leaf checks and tax classification reuse the map.
// Inactive rows are included so a later check can name them.
func BundleComponentProducts(
	ctx context.Context,
	products productByID,
	rows []catalog.BundleComponent,
) (map[string]*catalog.Product, error) {
	if products == nil {
		return nil, apperror.Validation("bundle tax class requires products and components")
	}
	ids := componentProductIDs(rows)
	if len(ids) == 0 {
		return map[string]*catalog.Product{}, nil
	}
	return loadRequiredComponentProducts(ctx, products, ids)
}

func componentProductIDs(rows []catalog.BundleComponent) []string {
	ids := make([]string, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, component := range rows {
		id := strings.TrimSpace(component.ComponentProductID)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

func requiredComponentIDs(rows []catalog.BundleComponent) []string {
	ids := make([]string, 0)
	for _, component := range rows {
		if component.Required {
			ids = append(ids, component.ComponentProductID)
		}
	}
	return ids
}

func loadRequiredComponentProducts(ctx context.Context, products productByID, ids []string) (map[string]*catalog.Product, error) {
	loadCtx := ctx
	if !catalog.IncludeNonActiveProducts(ctx) {
		loadCtx = catalog.WithIncludeNonActiveProducts(ctx)
	}
	return loadProductsByID(loadCtx, products, ids)
}

func loadProductsByID(ctx context.Context, products productByID, ids []string) (map[string]*catalog.Product, error) {
	if lister, ok := products.(productIDLister); ok {
		byID, err := lister.ListByIDs(ctx, ids)
		if err != nil {
			return nil, fmt.Errorf("bundle components: %w", err)
		}
		if byID == nil {
			return map[string]*catalog.Product{}, nil
		}
		return byID, nil
	}
	byID := make(map[string]*catalog.Product, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		product, err := products.FindByID(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("bundle component %s: %w", id, err)
		}
		if product != nil {
			byID[id] = product
		}
	}
	return byID, nil
}
