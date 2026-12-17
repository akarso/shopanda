package storefront

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	assetsApp "github.com/akarso/shopanda/internal/application/assets"
	appAuth "github.com/akarso/shopanda/internal/application/auth"
	cacheapp "github.com/akarso/shopanda/internal/application/cache"
	cartApp "github.com/akarso/shopanda/internal/application/cart"
	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	checkoutApp "github.com/akarso/shopanda/internal/application/checkout"
	"github.com/akarso/shopanda/internal/application/checkoutmethod"
	cmsApp "github.com/akarso/shopanda/internal/application/cms"
	"github.com/akarso/shopanda/internal/application/composition"
	extensionApp "github.com/akarso/shopanda/internal/application/extension"
	"github.com/akarso/shopanda/internal/application/hooks"
	orderApp "github.com/akarso/shopanda/internal/application/order"
	returnsApp "github.com/akarso/shopanda/internal/application/returns"
	"github.com/akarso/shopanda/internal/application/siteidentity"
	storeidentity "github.com/akarso/shopanda/internal/application/storeidentity"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/domain/legal"
	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/domain/translation"
	"github.com/akarso/shopanda/internal/infrastructure/localcache"
	"github.com/akarso/shopanda/internal/infrastructure/themefs"
	"github.com/akarso/shopanda/internal/platform/apperror"
	platformAuth "github.com/akarso/shopanda/internal/platform/auth"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// StorefrontHandler renders SSR pages using the theme engine.
type StorefrontHandler struct {
	wordingOverrides     wordingOverrides       // PR-2239, storefront_i18n.go
	stockRules           storefrontStockRules   // PR-1982, storefront_stock_rules.go
	inStockFilter        inStockFilterReader    // PR-1983c, storefront_in_stock_filter.go
	backInStock          backInStockService     // PR-1984, storefront_back_in_stock.go
	engine               *theme.Engine          // default store's theme; stores without their own use it
	storeEngines         map[string]storeEngine // PR-2220: stores with their own active theme
	engineMu             sync.RWMutex
	repo                 catalog.ProductRepository
	cats                 catalog.CategoryRepository
	pdp                  *composition.Pipeline[composition.ProductContext]
	plp                  *composition.Pipeline[composition.ListingContext]
	search               search.SearchEngine
	variants             catalog.VariantRepository
	bundleComponents     catalog.BundleComponentRepository
	configurableOptions  catalog.ConfigurableOptionRepository
	configurableBindings configurableVariantResolver
	configurablePrices   configurablePriceLister
	configurableHistory  configurablePriceHistory
	carts                *cartApp.Service
	extensions           extensionApp.ValueAPI
	orderLineHooks       *hooks.Registry
	auth                 *appAuth.Service
	checkout             *checkoutApp.Service
	orders               order.OrderRepository
	returns              *returnsApp.Service
	orderClaim           *orderApp.ClaimService
	emailer              OrderClaimEmailer
	orderLinker          OrderLinker
	guestOrders          GuestOrderAttacher
	account              AccountDeleter
	addresses            customer.AddressRepository
	consents             legal.ConsentRepository
	security             *storefrontAccountSecurityVerifier
	shippingAvailability *checkoutmethod.Availability
	paymentAvailability  *checkoutmethod.Availability
	shippingPreviewWarn  sync.Once
	shippingZones        shipping.ZoneRepository
	payments             *payment.ProviderRegistry
	stripePublishableKey string
	publicBaseURL        string
	checkoutFlashSecret  []byte
	legalConfig          legal.ConfigGetter
	storeIdentity        *storeidentity.Service
	siteIdentity         *siteidentity.Service
	menus                cms.MenuRepository
	menuResolver         *cmsApp.MenuResolver
	pages                cms.PageRepository
	contentBlocks        cms.ContentBlockRepository
	blockResolver        *cmsApp.BlockResolver
	visibilityFacts      catalog.VisibilityFactsSource
	visibilityOpts       catalog.VisibilityOptions
	log                  logger.Logger
	catNav               *localcache.Store[[]catalog.Category]
	layeredNavAttrs      LayeredNavAttributeLister
	advancedSearchAttrs  AdvancedSearchAttributeLister
	productAttrs         ProductAttributeLister
	shelfTax             shelfTaxResolver // PR-1913d: gross price and VAT note on the PDP
	imageRenditions      ImageRenditionLookup
	assets               *assetsApp.Registry
	cspEnabled           bool
	trustedProxies       []*net.IPNet
	fpc                  *fpcConfig
	fpcObs               *cacheapp.FPCObserver // set before or after WithFullPageCache
	fpcMissingCatTags    sync.Once
	fpcThemeMu           sync.RWMutex
	fpcThemeToken        string // process-local theme code; namespaces FPC keys (PR-1220)
	// similar is nil when the similar-products block is not wired (PR-1979).
	similar *catalogapp.SimilarProducts
	// relations is nil when upsells and cross-sells are not wired (PR-1980).
	relations *catalogapp.ProductRelations
	// documents is nil when product documents are not wired (PR-1962c2).
	documents *catalogapp.ProductDocuments
}

// categoryCacheKey is the sole entry catNav ever holds — one category
// tree per process, not one per caller.
const categoryCacheKey = "all"

type StorefrontNavLink struct {
	Label    string
	URL      string
	Children []StorefrontNavLink
}

type StorefrontCategoryNavItem struct {
	Label    string
	URL      string
	ImageURL string // category meta image_url; empty when unset
	// ImageSrcSet/ImageSizes are set on home tiles when sizes are stored (PR-1991).
	ImageSrcSet string
	ImageSizes  string
	Children    []StorefrontCategoryNavItem
	image       imageAttachment
}

type StorefrontBreadcrumb struct {
	Label   string
	URL     string
	Current bool
}

type StorefrontCategorySummary struct {
	Name        string
	URL         string
	Description string
}

// StorefrontFontFace is one file of the display family. URL is the same
// string the browser will request, including the content hash. Family is
// the @font-face name so the template does not hard-code it.
type StorefrontFontFace struct {
	Family       string
	URL          string
	Weight       string
	UnicodeRange string
}

type StorefrontLayoutData struct {
	SiteName            string
	Tagline             string // Site Identity (PR-1223); omit in theme when empty
	LogoURL             string // Site Identity logo; theme falls back to "S" mark
	FaviconURL          string // Site Identity favicon; omit link when empty
	FaviconType         string // optional MIME for <link type=…> (e.g. image/svg+xml)
	SearchAction        string
	SearchQuery         string
	CartURL             string
	CartLabel           string
	StyleCSSURL         string
	CustomCSSURL        string
	DisplayFontURL      string // display-face preload; empty when that file is absent from the theme
	FontFaces           []StorefrontFontFace
	IconsURL            string // Lucide sprite; empty when icons.svg is absent from the theme
	ShellScriptURL      string // header disclosure behavior; empty when the file is absent
	HtmxJSURL           string
	EnableCart          bool
	CSRFToken           string
	UseFragments        bool // PR-1045: cacheable chrome holes (csrf/greeting/cart)
	AccountURL          string
	AccountLabel        string
	AccountName         string
	AccountLoginURL     string
	AccountOrdersURL    string
	AccountProfileURL   string
	AccountSecurityURL  string
	AccountLogoutURL    string
	AccountSignedIn     bool
	CurrentYear         int
	Nav                 []StorefrontNavLink
	Categories          []StorefrontCategoryNavItem
	WeeeFooterEnabled   bool
	WeeeProducerReg     string
	Footer              []StorefrontNavLink // DB footer menu; empty omits the legal column
	LegalName           string
	StoreAddress        string
	StorePhone          string
	TaxIDLine           string
	EmailGeneral        string
	StoreHours          string
	EnableSearchSuggest bool
	Assets              StorefrontAssets
	CSPEnabled          bool
	CSPNonce            string
	ClaimNotice         string
	Locale              StorefrontLocaleData
}

// StorefrontLocaleData is the request store's regional settings for theme
// authors (PR-2216), e.g. to start a calendar on the right day.
type StorefrontLocaleData struct {
	FirstDayOfWeek string // "monday", "sunday" or "saturday"
}

type StorefrontHomePageData struct {
	Layout StorefrontLayoutData
	Theme  theme.Theme
	Blocks []StorefrontContentBlock
}

type StorefrontProductPageData struct {
	*composition.ProductContext
	Layout                    StorefrontLayoutData
	Theme                     theme.Theme
	CartForm                  *StorefrontCartFormData
	ImageURL                  string
	ImageSrcSet               string // stored sizes of ImageURL (PR-1991); empty without
	ImageSizes                string
	ImageZoomURL              string                   // overlay size of ImageURL; empty means ImageURL
	Gallery                   []StorefrontGalleryImage // all images, main first; thumbnails show when len > 1
	PriceText                 string
	Availability              string // display label only
	StockKnown                bool
	InStock                   bool
	Backorder                 bool                  // nothing on hand, but sold on backorder (PR-1982)
	NotifyForm                *StorefrontNotifyForm // "Notify me" at zero stock (PR-1984)
	NeedsAssignmentStamp      bool
	AssignmentAssignLaterOnly bool
	AssignmentLeaves          []StorefrontAssignmentLeaf
	Properties                []StorefrontProductProperty
	TaxDetails                StorefrontPriceTaxDetails   // PR-1913d: VAT note under the price; empty fields are hidden
	SimilarProducts           []StorefrontProductCard     // empty hides the block (PR-1979)
	Upsells                   []StorefrontProductCard     // empty hides the block (PR-1980)
	Documents                 []StorefrontProductDocument // empty hides the section (PR-1962c2)
}

// StorefrontAssignmentLeaf is one required ticket on an exploded kit page.
type StorefrontAssignmentLeaf struct {
	ID   string
	Name string
}

type StorefrontProductCard struct {
	Name             string
	Slug             string
	ImageURL         string
	ImageSrcSet      string // stored sizes for srcset (PR-1991); empty without
	ImageSizes       string
	PriceText        string
	Availability     string // display label only
	StockKnown       bool
	InStock          bool
	Backorder        bool   // nothing on hand, sells on backorder (PR-1983)
	TitleTag         string // "h3" under a section title; empty renders h2
	OmnibusLowest30d string
	OmnibusCurrency  string
	// OmnibusText is OmnibusLowest30d formatted for the store (PR-2202).
	OmnibusText string
	ShowOmnibus bool
	// TaxRateText is "incl. 23% VAT" under the price when Settings → Tax
	// "Show tax rate" is on (PR-1913h); empty otherwise.
	TaxRateText string
	image       imageAttachment
	productID   string
	// The shown amount in minor units, for the gross conversion (PR-1913h).
	priceAmount   int64
	priceCurrency string
}

type StorefrontPaginationLink struct {
	Label   string
	URL     string
	Current bool
}

type StorefrontPaginationData struct {
	Page       int
	PerPage    int
	Total      int
	TotalPages int
	PrevURL    string
	NextURL    string
	HasPrev    bool
	HasNext    bool
	Links      []StorefrontPaginationLink
}

type StorefrontSortOption struct {
	Label    string
	Value    string
	URL      string
	Selected bool
}

type StorefrontFilterValue struct {
	Label    string
	Count    int
	URL      string
	Selected bool
}

type StorefrontFilterField struct {
	Name  string
	Value string
}

// StorefrontFilterRange is a min/max control for price or a number attribute.
type StorefrontFilterRange struct {
	Action   string
	MinName  string
	MaxName  string
	MinLabel string
	MaxLabel string
	BoundMin string
	BoundMax string
	ValueMin string
	ValueMax string
	Step     string
	Active   bool
	ClearURL string
	Fields   []StorefrontFilterField
}

type StorefrontFilterGroup struct {
	Name   string
	Values []StorefrontFilterValue
	Range  *StorefrontFilterRange
}

type StorefrontListingPageData struct {
	Layout        StorefrontLayoutData
	Theme         theme.Theme
	Title         string
	Eyebrow       string
	View          string
	GridURL       string
	ListURL       string
	Query         string
	ResultSummary string
	EmptyMessage  string
	Products      []StorefrontProductCard
	Pagination    StorefrontPaginationData
	SortOptions   []StorefrontSortOption
	Filters       []StorefrontFilterGroup
	Blocks        []composition.Block
	Meta          map[string]interface{}
}

type StorefrontCategoryPageData struct {
	StorefrontListingPageData
	Category      StorefrontCategorySummary
	Breadcrumbs   []StorefrontBreadcrumb
	Subcategories []StorefrontCategorySummary
}

type storefrontListingParams struct {
	Page             int
	PerPage          int
	Sort             string
	View             string
	Query            string
	CategoryID       string
	AttributeFilters map[string]string
	PriceMin         string
	PriceMax         string
	PriceMinSet      bool
	PriceMinMinor    int64
	PriceMaxSet      bool
	PriceMaxMinor    int64
	RangeFilters     map[string]storefrontRangeBound
	// InStockOnly is the "In stock only" filter (PR-1983b), in_stock=1.
	InStockOnly bool
	// inStockRaw is the in_stock URL value; InStockDefaultOn and
	// InStockHidden come from the shop setting (PR-1983c, see
	// applyInStockFilterMode).
	inStockRaw       string
	InStockDefaultOn bool
	InStockHidden    bool
}

var storefrontSortOptions = []struct {
	Value      string
	Label      string
	SearchSort string
}{
	{Value: "newest", Label: "Newest", SearchSort: "-created_at"},
	{Value: "oldest", Label: "Oldest", SearchSort: "created_at"},
	{Value: "name_asc", Label: "Name A-Z", SearchSort: "name"},
	{Value: "name_desc", Label: "Name Z-A", SearchSort: "-name"},
}

// sortLabel is the shopper's label of a sort option: msgids are listed
// here for i18n extract.
func sortLabel(tx storefrontText, value, fallback string) string {
	switch value {
	case "newest":
		return tx.T("Newest")
	case "oldest":
		return tx.T("Oldest")
	case "name_asc":
		return tx.T("Name A-Z")
	case "name_desc":
		return tx.T("Name Z-A")
	}
	return fallback
}

const storefrontCategoryCacheTTL = 45 * time.Second

const storefrontDefaultPerPage = 12

// NewStorefrontHandler creates a StorefrontHandler.
func NewStorefrontHandler(
	engine *theme.Engine,
	repo catalog.ProductRepository,
	categories catalog.CategoryRepository,
	pdp *composition.Pipeline[composition.ProductContext],
	plp *composition.Pipeline[composition.ListingContext],
	searchEngine search.SearchEngine,
) *StorefrontHandler {
	return &StorefrontHandler{
		engine: engine,
		repo:   repo,
		cats:   categories,
		pdp:    pdp,
		plp:    plp,
		search: searchEngine,
		log:    logger.New("warn"),
		catNav: localcache.New[[]catalog.Category](1, storefrontCategoryCacheTTL),
	}
}

// CategoryNavCacheSnapshot returns L1 occupancy and hit/miss counters
// for the storefront category-tree store (PR-1042 cache admin).
func (h *StorefrontHandler) CategoryNavCacheSnapshot() localcache.Snapshot {
	if h == nil || h.catNav == nil {
		return localcache.Snapshot{}
	}
	return h.catNav.Snapshot()
}

// ClearCategoryNavCache drops the storefront category-tree L1 entry.
// Used by cache-admin FlushAll in this process.
func (h *StorefrontHandler) ClearCategoryNavCache() {
	if h == nil || h.catNav == nil {
		return
	}
	h.catNav.Clear()
}

// WithVisibilityFacts enables four-axis visibility gating on HTML/SSR reads (PR-1057).
// opts is the shared VisibilityOptions used by AllowWithFacts / post-filters.
func (h *StorefrontHandler) WithVisibilityFacts(facts catalog.VisibilityFactsSource, opts catalog.VisibilityOptions) *StorefrontHandler {
	h.visibilityFacts = facts
	h.visibilityOpts = opts
	return h
}

// WithCart enables storefront cart rendering and mutations using the provided
// variant repository and cart application service.
func (h *StorefrontHandler) WithCart(variants catalog.VariantRepository, carts *cartApp.Service) *StorefrontHandler {
	h.variants = variants
	h.carts = carts
	return h
}

// WithBundleComponents lets the product page see a required leaf that needs
// a linked-parent stamp. The bundle product itself stays unflagged.
func (h *StorefrontHandler) WithBundleComponents(components catalog.BundleComponentRepository) *StorefrontHandler {
	h.bundleComponents = components
	return h
}

// configurableVariantResolver turns a shopper's option selection into a variant id
// and lists the combinations the product page is allowed to offer.
type configurableVariantResolver interface {
	Resolve(ctx context.Context, productID string, selections []catalog.ConfigurableSelection) (string, error)
	List(ctx context.Context, productID string) ([]catalog.ConfigurableVariantBinding, error)
}

// configurablePriceLister reads the prices of the variants a combination sells.
type configurablePriceLister interface {
	FindByVariantsCurrencyAndStore(ctx context.Context, variantIDs []string, currency, storeID string) (map[string]*pricing.Price, error)
}

// WithConfigurable wires option rows and variant resolution for the product page.
// A configurable product that has options posts those codes instead of a hidden variant id.
func (h *StorefrontHandler) WithConfigurable(options catalog.ConfigurableOptionRepository, bindings configurableVariantResolver) *StorefrontHandler {
	h.configurableOptions = options
	h.configurableBindings = bindings
	return h
}

// WithConfigurablePrices lets the product page price the bound variants.
// A single price is shown as that amount. Different prices are shown as a range.
func (h *StorefrontHandler) WithConfigurablePrices(prices configurablePriceLister) *StorefrontHandler {
	h.configurablePrices = prices
	return h
}

// configurablePriceHistory reads the 30-day low for the variants a combination sells.
type configurablePriceHistory interface {
	LowestSinceByVariants(ctx context.Context, variantIDs []string, currency, storeID string, since time.Time) (map[string]*pricing.PriceSnapshot, error)
}

// WithConfigurablePriceHistory lets the product page take the 30-day low
// from the priced bindings instead of the catalog offer variant.
func (h *StorefrontHandler) WithConfigurablePriceHistory(history configurablePriceHistory) *StorefrontHandler {
	h.configurableHistory = history
	return h
}

// leafAssignmentStamp reports whether an unflagged bundle must show the
// linked-card choice, and whether that choice is Assign later only.
// Assign later only applies when two or more required leaves have the
// flag and the kit stays one order line, including a bundle that is
// itself flagged. An exploded kit with two or more required flagged
// leaves returns one entry per ticket. One flagged leaf may still name
// an owned card on the kit. A missing component repository leaves both
// flags off.
func (h *StorefrontHandler) leafAssignmentStamp(ctx context.Context, product *catalog.Product) (needs bool, laterOnly bool, leaves []StorefrontAssignmentLeaf, err error) {
	if h == nil || product == nil || product.Type != catalog.TypeBundle || h.bundleComponents == nil {
		return false, false, nil, nil
	}
	if h.repo == nil {
		return false, false, nil, nil
	}
	rows, err := h.bundleComponents.ListByBundleID(ctx, product.ID)
	if err != nil {
		return false, false, nil, err
	}
	byID, err := catalogapp.BundleComponentProducts(ctx, h.repo, rows)
	if err != nil {
		return false, false, nil, err
	}
	ids, err := catalogapp.RequiredFlaggedLeafIDsFromProducts(product, rows, byID)
	if err != nil {
		return false, false, nil, err
	}
	laterOnly = len(ids) > 1
	if product.RequiresLinkedParent {
		return false, laterOnly, nil, nil
	}
	if len(ids) > 1 && product.ExplodeOrderLines {
		return true, false, assignmentLeavesFromProducts(ids, byID), nil
	}
	return len(ids) > 0, laterOnly, nil, nil
}

func assignmentLeavesFromProducts(ids []string, byID map[string]*catalog.Product) []StorefrontAssignmentLeaf {
	leaves := make([]StorefrontAssignmentLeaf, 0, len(ids))
	seen := map[string]struct{}{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		name := id
		if byID[id] != nil && strings.TrimSpace(byID[id].Name) != "" {
			name = strings.TrimSpace(byID[id].Name)
		}
		leaves = append(leaves, StorefrontAssignmentLeaf{ID: id, Name: name})
	}
	sort.Slice(leaves, func(i, j int) bool {
		if leaves[i].Name == leaves[j].Name {
			return leaves[i].ID < leaves[j].ID
		}
		return leaves[i].Name < leaves[j].Name
	})
	return leaves
}

// WithExtensions enables cart line extension capture and storefront display.
func (h *StorefrontHandler) WithExtensions(extensions extensionApp.ValueAPI) *StorefrontHandler {
	h.extensions = extensions
	return h
}

// WithOrderLineHooks wires order.line.display enrich for account/confirm lines.
func (h *StorefrontHandler) WithOrderLineHooks(reg *hooks.Registry) *StorefrontHandler {
	h.orderLineHooks = reg
	return h
}

// WithLegalConfig enables store-scoped legal/compliance settings on storefront pages.
func (h *StorefrontHandler) WithLegalConfig(cfg legal.ConfigGetter) *StorefrontHandler {
	h.legalConfig = cfg
	return h
}

// WithStoreIdentity fills layout imprint fields from store identity.
func (h *StorefrontHandler) WithStoreIdentity(svc *storeidentity.Service) *StorefrontHandler {
	h.storeIdentity = svc
	return h
}

// WithSiteIdentity fills layout branding (title, tagline, logo, favicon) from
// Appearance Site Identity (PR-1223). Failures are best-effort.
func (h *StorefrontHandler) WithSiteIdentity(svc *siteidentity.Service) *StorefrontHandler {
	h.siteIdentity = svc
	return h
}

// WithMenus enables DB-backed header navigation with URL resolution.
func (h *StorefrontHandler) WithMenus(menus cms.MenuRepository, resolver *cmsApp.MenuResolver) *StorefrontHandler {
	h.menus = menus
	h.menuResolver = resolver
	return h
}

// WithBus wires the category-tree L1 cache (PR-1040) to evict
// immediately on any category create/update/delete published in THIS
// process — see localcache.InvalidateOnEvent's own doc comment for why
// that eviction is synchronous, and cache.EventInvalidated's own doc
// comment for why this does not reach other server replicas (the
// unchanged storefrontCategoryCacheTTL above remains the actual
// cross-replica staleness bound — same 45s window this cache already
// had before PR-1040). Left unset (the default), cachedCategories still
// works, relying solely on that TTL — this call is optional, not
// required for correctness, only for freshness in this one process.
func (h *StorefrontHandler) WithBus(bus *event.Bus) *StorefrontHandler {
	if bus == nil {
		return h
	}
	// notAssignmentSource excludes catalog.EventCategoryUpdated publishes
	// from category_product_assignment_admin.go (source
	// "category.assignment"): that handler republishes the event on
	// every single product↔category Assign/Unassign call, not on an
	// actual category edit, and the nav tree doesn't depend on product
	// membership at all — clearing on it would mean a bulk assignment
	// operation (or just ordinary catalog management) repeatedly forces
	// a full DB refetch of the category tree for no reason, exactly the
	// "tag that changes more than a few times a minute" case this
	// package's own denylist rule exists to keep out of L1.
	notAssignmentSource := localcache.NotSourcedBy("category.assignment")
	localcache.InvalidateOnEvent(bus, h.catNav, catalog.EventCategoryCreated, notAssignmentSource)
	localcache.InvalidateOnEvent(bus, h.catNav, catalog.EventCategoryUpdated, notAssignmentSource)
	localcache.InvalidateOnEvent(bus, h.catNav, catalog.EventCategoryDeleted, notAssignmentSource)
	return h
}

// WithLog overrides the storefront logger. Useful for tests and custom wiring.
func (h *StorefrontHandler) WithLog(log logger.Logger) *StorefrontHandler {
	if log != nil {
		h.log = log
	}
	return h
}

// WithCheckout enables storefront checkout rendering and order placement using
// the provided shipping providers, payment registry, and checkout service.
func (h *StorefrontHandler) WithCheckout(shippingAvailability *checkoutmethod.Availability, payments *payment.ProviderRegistry, checkout *checkoutApp.Service) *StorefrontHandler {
	h.shippingAvailability = shippingAvailability
	h.payments = payments
	h.checkout = checkout
	return h
}

// WithShippingZones makes checkout and saved-address country lists follow
// active shipping zones. A nil repository keeps the built-in country list.
func (h *StorefrontHandler) WithShippingZones(zones shipping.ZoneRepository) *StorefrontHandler {
	h.shippingZones = zones
	return h
}

// WithPaymentAvailability resolves payment settings for each checkout request.
func (h *StorefrontHandler) WithPaymentAvailability(availability *checkoutmethod.Availability) *StorefrontHandler {
	h.paymentAvailability = availability
	return h
}

// WithStripePublishableKey sets the fallback Stripe.js key for standalone SSR checkout
// confirmation without a payment availability service.
func (h *StorefrontHandler) WithStripePublishableKey(key string) *StorefrontHandler {
	h.stripePublishableKey = strings.TrimSpace(key)
	return h
}

// WithPublicBaseURL sets the absolute public origin used for Stripe return_url
// (server.public_base_url). Never derived from request Host / X-Forwarded-Proto.
func (h *StorefrontHandler) WithPublicBaseURL(base string) *StorefrontHandler {
	h.publicBaseURL = strings.TrimRight(strings.TrimSpace(base), "/")
	return h
}

// WithCheckoutFlashSecret sets the HMAC key for the post-checkout confirm flash
// cookie (typically the JWT signing secret).
func (h *StorefrontHandler) WithCheckoutFlashSecret(secret string) *StorefrontHandler {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		h.checkoutFlashSecret = nil
		return h
	}
	h.checkoutFlashSecret = []byte("storefront-checkout-flash:" + secret)
	return h
}

// WithAccount enables storefront account pages using the auth service,
// order repository, and account deletion service.
func (h *StorefrontHandler) WithAccount(authService *appAuth.Service, orders order.OrderRepository, account AccountDeleter) *StorefrontHandler {
	h.auth = authService
	h.orders = orders
	h.account = account
	return h
}

// WithTrustedProxies configures proxy-aware client IP extraction for login lockout.
func (h *StorefrontHandler) WithTrustedProxies(proxies ...string) *StorefrontHandler {
	h.trustedProxies = httpshared.ParseTrustedProxies(proxies)
	return h
}

// WithAccountProfile enables profile-side account surfaces: saved addresses and
// marketing preferences. These pages are gated by an authenticated session only
// (no step-up), consistent with /account/profile.
func (h *StorefrontHandler) WithAccountProfile(addresses customer.AddressRepository, consents legal.ConsentRepository) *StorefrontHandler {
	h.addresses = addresses
	h.consents = consents
	return h
}

// WithReturns enables storefront return request and tracking pages.
func (h *StorefrontHandler) WithReturns(returns *returnsApp.Service) *StorefrontHandler {
	h.returns = returns
	return h
}

// WithOrderClaim enables guest order claim operations using the claim service.
func (h *StorefrontHandler) WithOrderClaim(claimService *orderApp.ClaimService) *StorefrontHandler {
	h.orderClaim = claimService
	return h
}

// WithOrderClaimEmailer enables claim-link email delivery for guest order claim flows.
func (h *StorefrontHandler) WithOrderClaimEmailer(emailer OrderClaimEmailer) *StorefrontHandler {
	h.emailer = emailer
	return h
}

// OrderClaimEmailer returns the configured claim emailer, if any.
func (h *StorefrontHandler) OrderClaimEmailer() OrderClaimEmailer {
	if h == nil {
		return nil
	}
	return h.emailer
}

// WithOrderLinker enables guest account registration and order linking operations.
func (h *StorefrontHandler) WithOrderLinker(linker OrderLinker) *StorefrontHandler {
	h.orderLinker = linker
	return h
}

// WithAccountSecurity enables a short-lived step-up verification checkpoint
// for sensitive storefront account routes.
func (h *StorefrontHandler) WithAccountSecurity(secret string, ttl time.Duration) *StorefrontHandler {
	secret = strings.TrimSpace(secret)
	switch {
	case secret == "" && ttl <= 0:
		panic("storefront account security misconfigured: secret must not be empty and ttl must be positive")
	case secret == "":
		panic("storefront account security misconfigured: secret must not be empty")
	case ttl <= 0:
		panic("storefront account security misconfigured: ttl must be positive")
	}
	h.security = newStorefrontAccountSecurityVerifier(secret, ttl)
	return h
}

// WithAccountSecurityEmailLinks configures trusted absolute-link generation for
// storefront security email verification links.
func (h *StorefrontHandler) WithAccountSecurityEmailLinks(storeBaseURL string, emailTokenTTL time.Duration) *StorefrontHandler {
	if h.security == nil {
		panic("storefront account security email links require WithAccountSecurity to be configured first")
	}
	baseURL, err := normalizeStorefrontBaseURL(storeBaseURL)
	if err != nil {
		panic(err.Error())
	}
	h.security.storeBaseURL = baseURL
	if emailTokenTTL > 0 {
		h.security.emailTokenTTL = emailTokenTTL
	}
	return h
}

// SecurityEmailTokenTTL returns the lifetime orderClaimToken writes into
// ExpiresAt (and that claim mail should advertise).
func (h *StorefrontHandler) SecurityEmailTokenTTL() time.Duration {
	if h == nil || h.security == nil || h.security.emailTokenTTL <= 0 {
		return DefaultSecurityEmailTokenTTL
	}
	return h.security.emailTokenTTL
}

// Home handles GET / and renders the storefront landing page.
func (h *StorefrontHandler) Home() http.HandlerFunc {
	return h.withFullPageCache(cacheapp.RouteHome, func(w http.ResponseWriter, r *http.Request) {
		if !h.hasTemplate(r.Context(), "home") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}

		page := StorefrontHomePageData{
			Layout: h.layoutForCacheablePage(w, r, nil),
			Theme:  h.themeMeta(r.Context()),
		}
		blocks, tags, err := h.loadStorefrontBlocks(r.Context(), cms.TargetTypeLayout, "home")
		if err != nil {
			h.log.Warn("storefront.content_blocks.load_failed", map[string]interface{}{
				"path":  r.URL.Path,
				"error": err.Error(),
			})
			cacheapp.SkipStore(r.Context())
		} else {
			page.Blocks = blocks
			cacheapp.AddPageTags(r.Context(), tags...)
		}
		if len(page.Blocks) == 0 {
			h.withCategoryTileImages(r.Context(), page.Layout.Categories)
		}
		h.renderPage(w, r, "home", page)
	})
}

// Categories handles GET /categories and renders the root category landing page.
func (h *StorefrontHandler) Categories() http.HandlerFunc {
	return h.withFullPageCache(cacheapp.RouteCategories, h.renderCategory(true))
}

// Category handles GET /categories/{slug} and renders a category page.
func (h *StorefrontHandler) Category() http.HandlerFunc {
	return h.withFullPageCache(cacheapp.RouteCategory, h.renderCategory(false))
}

// Products handles GET /products and renders the storefront listing page.
func (h *StorefrontHandler) Products() http.HandlerFunc {
	return h.withFullPageCache(cacheapp.RoutePLP, h.renderListing(false))
}

// Search handles GET /search and renders the storefront search results page.
func (h *StorefrontHandler) Search() http.HandlerFunc {
	return h.withFullPageCache(cacheapp.RouteSearch, h.renderListing(true))
}

// Product handles GET /products/{slug} and renders the product page via SSR.
func (h *StorefrontHandler) Product() http.HandlerFunc {
	return h.withFullPageCache(cacheapp.RoutePDP, func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		if slug == "" {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}

		product, err := h.repo.FindBySlug(r.Context(), slug)
		if err != nil {
			var appErr *apperror.Error
			if errors.As(err, &appErr) && appErr.Code == apperror.CodeNotFound {
				http.Error(w, "Not Found", http.StatusNotFound)
				return
			}
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		if product == nil {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		if h.visibilityFacts != nil {
			ok, err := catalog.AllowWithFacts(r.Context(), product, catalog.VisibilitySurfaceIndividually, h.visibilityFacts, h.visibilityOpts)
			if err != nil {
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}
			if !ok {
				http.Error(w, "Not Found", http.StatusNotFound)
				return
			}
		}

		ctx := composition.NewProductContext(product)
		ctx.Ctx = r.Context()
		if s := store.FromContext(r.Context()); s != nil {
			ctx.StoreID = s.ID
			if ctx.Currency == "" {
				ctx.Currency = s.Currency
			}
			if ctx.Country == "" {
				ctx.Country = s.Country
			}
		}
		if err := h.pdp.Execute(ctx); err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}

		needsStamp, assignLaterOnly, assignmentLeaves, err := h.leafAssignmentStamp(r.Context(), product)
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		form := h.cartFormForProduct(r, product)
		h.applyConfigurableSellPrice(r, form, ctx)
		ctx.Meta = composition.PublicMeta(ctx.Meta)
		shelf, shelfOK := h.productShelfTax(r, product)
		if shelfOK {
			applyShelfGross(storefrontLocale(r.Context()), form, ctx, shelf)
		}
		withOmnibusText(storefrontLocale(r.Context()), ctx.Blocks)
		imageURL, priceText, availability, stockKnown, inStock := storefrontProductPurchaseSummary(h.text(r.Context()), storefrontLocale(r.Context()), product, form, ctx)
		backorder := storefrontOfferBackorder(stockKnown, inStock, ctx)
		if backorder {
			availability = h.T(r.Context(), "Available on backorder")
		}
		if stockKnown && !inStock && !backorder && h.showsZeroQuantity(r.Context(), product.ID) {
			availability = h.T(r.Context(), "0 in stock") // PR-1983
		}
		gallery := h.storefrontProductGallery(r.Context(), product.Attributes)
		imageZoomURL, imageSrcSet, imageSizes := "", "", ""
		if len(gallery) > 0 {
			imageURL, imageZoomURL = gallery[0].URL, gallery[0].ZoomURL
			imageSrcSet, imageSizes = gallery[0].SrcSet, gallery[0].Sizes
		}
		layout := h.layoutForCacheablePage(w, r, nil)
		var attrDefs []catalog.Attribute
		if h.productAttrs != nil {
			if listed, attrErr := h.productAttrs.ListAttributes(r.Context(), ""); attrErr == nil {
				attrDefs = listed
			}
		}
		page := StorefrontProductPageData{
			ProductContext:            ctx,
			Layout:                    layout,
			Theme:                     h.themeMeta(r.Context()),
			CartForm:                  form,
			ImageURL:                  imageURL,
			ImageSrcSet:               imageSrcSet,
			ImageSizes:                imageSizes,
			ImageZoomURL:              imageZoomURL,
			Gallery:                   gallery,
			PriceText:                 priceText,
			Availability:              availability,
			StockKnown:                stockKnown,
			InStock:                   inStock,
			Backorder:                 backorder,
			NotifyForm:                h.notifyForm(r, product.ID, stockKnown, inStock, backorder),
			NeedsAssignmentStamp:      needsStamp,
			AssignmentAssignLaterOnly: assignLaterOnly,
			AssignmentLeaves:          assignmentLeaves,
			TaxDetails:                h.productTaxDetails(r, form, ctx, shelf, shelfOK),
			Properties:                withStorefrontProductWeight(h.text(r.Context()), storefrontLocale(r.Context()), storefrontProductProperties(h.text(r.Context()), product.Attributes, attrDefs), product),
		}
		cacheapp.AddPageTags(r.Context(), cacheapp.ProductTag(product.ID))
		cacheapp.AddPageTags(r.Context(), cacheapp.StockRulesTag()) // PR-1982
		h.addProductCategoryTags(r.Context(), product.ID)
		page.SimilarProducts = h.similarProductCards(r, product)
		page.Upsells = h.upsellCards(r, product)
		page.Documents = h.productDocuments(r, product)
		h.renderPage(w, r, "product", page)
	})
}

// "Available on backorder" is the PDP availability text for a product sold
// on backorder (PR-1982).

// storefrontOfferBackorder reports that the PDP offer has nothing on hand
// but sells on backorder, so Add to cart stays enabled.
func storefrontOfferBackorder(stockKnown, inStock bool, ctx *composition.ProductContext) bool {
	if !stockKnown || inStock || ctx == nil {
		return false
	}
	offer, ok := composition.OfferFromMeta(ctx.Meta)
	return ok && offer.Backorder
}

// storefrontProductPurchaseSummary is the photo, price, and stock the buy box shows.
// A configurable range clears the cart-form price; storefrontSellPriceText copies
// the 30-day sell_price back so the offer row matches Omnibus.
// HideCatalogPrice drops the price and the stock badge after a failed bound-price load.
func storefrontProductPurchaseSummary(tx storefrontText, money locale.Formatter, product *catalog.Product, form *StorefrontCartFormData, ctx *composition.ProductContext) (imageURL, priceText, availability string, stockKnown, inStock bool) {
	if product != nil {
		imageURL = imageURLFromAttrs(product.Attributes)
	}
	if form != nil && !form.HideCatalogPrice {
		priceText = form.PriceText
	}
	if ctx == nil || (form != nil && form.HideCatalogPrice) {
		return imageURL, priceText, "", false, false
	}
	if priceText == "" {
		priceText = storefrontSellPriceText(ctx)
	}
	offer, ok := composition.OfferFromMeta(ctx.Meta)
	if !ok {
		return imageURL, priceText, "", false, false
	}
	stockKnown = true
	inStock = offer.InStock
	availability = tx.T("Out of stock")
	if inStock {
		availability = tx.T("In stock")
	}
	if priceText == "" && offer.Amount != nil {
		currency := offer.Currency
		if currency == "" {
			currency = ctx.Currency
		}
		priceText = formatStorefrontMoney(money, *offer.Amount, currency)
	}
	return imageURL, priceText, availability, stockKnown, inStock
}

// storefrontSellPriceText is the range string the 30-day block kept after
// applyConfigurableSellPrice cleared the cart form. The buy box shows that
// same string, so the regulatory line and the offer row cannot name different money.
func storefrontSellPriceText(ctx *composition.ProductContext) string {
	if ctx == nil {
		return ""
	}
	for _, block := range ctx.Blocks {
		if block.Type != "price_indication" || block.Data == nil {
			continue
		}
		sell, _ := block.Data["sell_price"].(string)
		if strings.TrimSpace(sell) != "" {
			return sell
		}
	}
	return ""
}

// applyConfigurableSellPrice replaces a single first-variant price with the
// price of the bound variants. A range keeps the 30-day line and names the
// range as the current price. The cart form field is cleared so a theme that
// prints CartForm.PriceText does not repeat it; the page buy box copies the
// same sell_price string back. A failed price load removes that block.
func (h *StorefrontHandler) applyConfigurableSellPrice(r *http.Request, form *StorefrontCartFormData, ctx *composition.ProductContext) {
	if ctx == nil {
		return
	}
	if form != nil && form.HideCatalogPrice {
		suppressConfigurableCatalogPrice(ctx)
		return
	}
	if form == nil || !form.HasSellPrice {
		return
	}
	if ctx.Meta != nil {
		if offer, ok := composition.OfferFromMeta(ctx.Meta); ok {
			if form.SellPriceMin == form.SellPriceMax {
				amount := form.SellPriceMin
				offer.Amount = &amount
				offer.Currency = form.SellPriceCurrency
				offer.VariantID = form.SellPriceVariantID
			} else {
				offer.Amount = nil
				offer.Currency = ""
				offer.VariantID = ""
			}
			ctx.Meta[composition.MetaOffer] = offer
		}
	}
	major := locale.MajorUnits(form.SellPriceMin, form.SellPriceCurrency) // PR-2205: ISO decimals
	rewriteConfigurableJSONLD(ctx, form, major)
	if h.configurableHistory != nil {
		h.applyBoundOmnibus(r, form, ctx, major)
		return
	}
	for i := range ctx.Blocks {
		data := ctx.Blocks[i].Data
		if data == nil || ctx.Blocks[i].Type != "price_indication" {
			continue
		}
		data["reference_offer"] = true
		if form.SellPriceMin != form.SellPriceMax {
			data["sell_price"] = form.PriceText
			form.PriceText = ""
			continue
		}
		delete(data, "sell_price")
		data["current_price"] = major
	}
}

func rewriteConfigurableJSONLD(ctx *composition.ProductContext, form *StorefrontCartFormData, major string) {
	for i := range ctx.Blocks {
		data := ctx.Blocks[i].Data
		if data == nil || ctx.Blocks[i].Type != "jsonld" {
			continue
		}
		raw, _ := data["jsonld"].(map[string]interface{})
		if raw == nil {
			continue
		}
		if form.SellPriceMin != form.SellPriceMax {
			delete(raw, "offers")
			continue
		}
		offers, _ := raw["offers"].(map[string]interface{})
		if offers == nil {
			continue
		}
		offers["price"] = major
		if form.SellPriceCurrency != "" {
			offers["priceCurrency"] = form.SellPriceCurrency
		}
	}
}

// applyBoundOmnibus replaces the catalog offer's 30-day line with the lowest
// prior price among priced bindings that is below that variant's current price.
// A history error drops the line instead of leaving the other variant's amount.
func (h *StorefrontHandler) applyBoundOmnibus(r *http.Request, form *StorefrontCartFormData, ctx *composition.ProductContext, major string) {
	lowest, ok, err := h.boundOmnibusLowest(r, form)
	if err != nil {
		path := ""
		if r != nil && r.URL != nil {
			path = r.URL.Path
		}
		h.log.Warn("storefront.cart.configurable_history_failed", map[string]interface{}{
			"path":       path,
			"product_id": form.ProductID,
			"error":      err.Error(),
		})
		ctx.Blocks = withoutPriceIndication(ctx.Blocks)
		return
	}
	ctx.Blocks = withoutPriceIndication(ctx.Blocks)
	if !ok {
		return
	}
	data := map[string]interface{}{
		"lowest_30d_price": lowest,
		"currency":         form.SellPriceCurrency,
	}
	if form.SellPriceMin != form.SellPriceMax {
		data["sell_price"] = form.PriceText
		form.PriceText = ""
	} else {
		data["current_price"] = major
	}
	ctx.Blocks = append(ctx.Blocks, composition.Block{Type: "price_indication", Data: data})
}

func (h *StorefrontHandler) boundOmnibusLowest(r *http.Request, form *StorefrontCartFormData) (string, bool, error) {
	if r == nil || len(form.boundPrices) == 0 {
		return "", false, nil
	}
	current := make(map[string]int64, len(form.boundPrices))
	ids := make([]string, 0, len(form.boundPrices))
	for _, row := range form.boundPrices {
		if row.VariantID == "" {
			continue
		}
		if _, seen := current[row.VariantID]; seen {
			continue
		}
		current[row.VariantID] = row.Amount
		ids = append(ids, row.VariantID)
	}
	if len(ids) == 0 {
		return "", false, nil
	}
	storeID := ""
	if s := store.FromContext(r.Context()); s != nil {
		storeID = s.ID
	}
	since := time.Now().UTC().AddDate(0, 0, -30)
	snaps, err := h.configurableHistory.LowestSinceByVariants(r.Context(), ids, form.SellPriceCurrency, storeID, since)
	if err != nil {
		return "", false, err
	}
	var lowest int64
	found := false
	for id, amount := range current {
		snap := snaps[id]
		if snap == nil || snap.Amount.Amount() >= amount {
			continue
		}
		prior := snap.Amount.Amount()
		if !found || prior < lowest {
			lowest = prior
			found = true
		}
	}
	if !found {
		return "", false, nil
	}
	return locale.MajorUnits(lowest, form.SellPriceCurrency), true, nil
}

func withoutPriceIndication(blocks []composition.Block) []composition.Block {
	kept := make([]composition.Block, 0, len(blocks))
	for _, block := range blocks {
		if block.Type == "price_indication" {
			continue
		}
		kept = append(kept, block)
	}
	return kept
}

// suppressConfigurableCatalogPrice removes the PDP amount when bound prices
// could not be loaded. The form already says the product is not for sale.
func suppressConfigurableCatalogPrice(ctx *composition.ProductContext) {
	if ctx.Meta != nil {
		if offer, ok := composition.OfferFromMeta(ctx.Meta); ok {
			offer.Amount = nil
			offer.Currency = ""
			offer.VariantID = ""
			ctx.Meta[composition.MetaOffer] = offer
		}
	}
	kept := make([]composition.Block, 0, len(ctx.Blocks))
	for _, block := range ctx.Blocks {
		if block.Type == "price_indication" {
			continue
		}
		if block.Type == "jsonld" && block.Data != nil {
			if raw, ok := block.Data["jsonld"].(map[string]interface{}); ok {
				delete(raw, "offers")
			}
		}
		kept = append(kept, block)
	}
	ctx.Blocks = kept
}

func (h *StorefrontHandler) renderPage(w http.ResponseWriter, r *http.Request, name string, data interface{}) {
	h.renderPageStatus(w, r, name, data, http.StatusOK)
}

// renderPageStatus renders name with the request store's theme (PR-2220).
func (h *StorefrontHandler) renderPageStatus(w http.ResponseWriter, r *http.Request, name string, data interface{}, status int) {
	if layout, ok := storefrontLayoutFromData(data); ok && layout.CSPEnabled && layout.CSPNonce != "" {
		w.Header().Set("Content-Security-Policy", storefrontCSPHeader(layout.CSPNonce, storefrontAllowsStripeCSP(data)))
	}
	var buf bytes.Buffer
	if err := h.theme(r.Context()).Render(&buf, translation.LanguageFromContext(r.Context()), name, data); err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func storefrontAllowsStripeCSP(data interface{}) bool {
	switch d := data.(type) {
	case StorefrontCheckoutPageData:
		return d.AllowStripeCSP
	case *StorefrontCheckoutPageData:
		return d != nil && d.AllowStripeCSP
	default:
		return false
	}
}

func (h *StorefrontHandler) renderListing(searchMode bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.hasTemplate(r.Context(), "product_list") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}

		params, err := parseStorefrontListingParams(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		h.applyInStockFilterMode(r.Context(), &params)

		result := search.SearchResult{Products: []search.Product{}, Facets: map[string][]search.FacetValue{}}
		allCategories, catErr := h.cachedCategories(r.Context())
		if catErr != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		layeredNavAttrs, attrErr := h.layeredNavAttributes(r.Context())
		if attrErr != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		var advancedSearchAttrs []catalog.Attribute
		if searchMode {
			advancedSearchAttrs, attrErr = h.advancedSearchAttributes(r.Context())
			if attrErr != nil {
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}
		}
		filterAttrs := layeredNavAttrs
		if searchMode {
			filterAttrs = storefrontMergeAttributes(layeredNavAttrs, advancedSearchAttrs)
		}
		if !searchMode || params.Query != "" {
			query := storefrontBuildSearchQuery(params, filterAttrs)
			storefrontApplyStoreScope(&query, r)
			if h.visibilityFacts != nil {
				axis := search.VisibilityFilterCatalog
				if searchMode {
					axis = search.VisibilityFilterSearch
				}
				search.ApplyVisibilityAxisFilter(&query, axis)
			}
			result, err = h.search.Search(r.Context(), query)
			if err != nil {
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}
		}

		// Fail-closed post-filter when enforce is on (facts!=nil is not proof
		// the engine honored visibility filter keys).
		if h.visibilityFacts != nil {
			surface := catalog.VisibilitySurfaceCatalog
			if searchMode {
				surface = catalog.VisibilitySurfaceSearch
			}
			result, err = h.filterSearchResultVisibility(r, result, surface)
			if err != nil {
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}
		}

		ctx := composition.NewListingContext(searchProductsToCatalog(result.Products))
		ctx.Ctx = r.Context()
		if s := store.FromContext(r.Context()); s != nil {
			if ctx.Currency == "" {
				ctx.Currency = s.Currency
			}
			if ctx.Country == "" {
				ctx.Country = s.Country
			}
			ctx.StoreID = s.ID
		}
		if err := h.plp.Execute(ctx); err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}

		h.addSearchResultTags(r.Context(), result)
		h.renderPage(w, r, "product_list", h.buildListingPageData(r, h.layoutForCacheablePage(w, r, allCategories), ctx, result, params, searchMode, allCategories, nil, layeredNavAttrs, advancedSearchAttrs))
	}
}

func (h *StorefrontHandler) renderCategory(root bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.hasTemplate(r.Context(), "category") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}

		params, err := parseStorefrontListingParams(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		h.applyInStockFilterMode(r.Context(), &params)

		allCategories, err := h.cachedCategories(r.Context())
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}

		var category *catalog.Category
		if !root {
			slug := r.PathValue("slug")
			if slug == "" {
				http.Error(w, "Not Found", http.StatusNotFound)
				return
			}
			category = storefrontCategoryBySlug(allCategories, slug)
			if category == nil {
				http.Error(w, "Not Found", http.StatusNotFound)
				return
			}
		}

		layeredNavAttrs, attrErr := h.layeredNavAttributes(r.Context())
		if attrErr != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}

		query := storefrontBuildSearchQuery(params, layeredNavAttrs)
		storefrontApplyStoreScope(&query, r)
		if category != nil {
			query.Filters["category"] = category.ID
		}
		if h.visibilityFacts != nil {
			search.ApplyVisibilityAxisFilter(&query, search.VisibilityFilterCatalog)
		}

		result, err := h.search.Search(r.Context(), query)
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		if h.visibilityFacts != nil {
			result, err = h.filterSearchResultVisibility(r, result, catalog.VisibilitySurfaceCatalog)
			if err != nil {
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}
		}

		ctx := composition.NewListingContext(searchProductsToCatalog(result.Products))
		ctx.Ctx = r.Context()
		if s := store.FromContext(r.Context()); s != nil {
			if ctx.Currency == "" {
				ctx.Currency = s.Currency
			}
			if ctx.Country == "" {
				ctx.Country = s.Country
			}
			ctx.StoreID = s.ID
		}
		if err := h.plp.Execute(ctx); err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}

		layout := h.layoutForCacheablePage(w, r, allCategories)
		if category != nil {
			cacheapp.AddPageTags(r.Context(), cacheapp.CategoryTag(category.ID))
		}
		h.addSearchResultTags(r.Context(), result)

		page := h.buildCategoryPageData(r, layout, ctx, result, params, category, allCategories, layeredNavAttrs)
		h.renderPage(w, r, "category", page)
	}
}

func (h *StorefrontHandler) filterSearchResultVisibility(r *http.Request, result search.SearchResult, surface catalog.VisibilitySurface) (search.SearchResult, error) {
	return filterSearchHitsByVisibility(r, result, surface, h.visibilityFacts, h.visibilityOpts)
}

type productCategoryIDReader interface {
	ListCategoryIDsByProduct(ctx context.Context, productID string) ([]string, error)
}

func addCategoryTreeTags(ctx context.Context, categories []catalog.Category) {
	if cacheapp.HasPageTagBag(ctx) {
		cacheapp.AddPageTags(ctx, cacheapp.NavigationTag())
	}
	for i := range categories {
		cacheapp.AddPageTags(ctx, cacheapp.CategoryTag(categories[i].ID))
	}
}

func (h *StorefrontHandler) addProductCategoryTags(ctx context.Context, productID string) {
	if !cacheapp.HasPageTagBag(ctx) {
		return
	}
	reader, ok := h.repo.(productCategoryIDReader)
	if !ok {
		h.fpcMissingCatTags.Do(func() {
			h.log.Warn("storefront.fpc.pdp_category_tags_unavailable", map[string]interface{}{
				"message": "product repository does not implement ListCategoryIDsByProduct; PDP full-page entries will lack category: tags",
			})
		})
		return
	}
	ids, err := reader.ListCategoryIDsByProduct(ctx, productID)
	if err != nil {
		h.log.Warn("storefront.fpc.category_tags_failed", map[string]interface{}{
			"product_id": productID,
			"error":      err.Error(),
		})
		return
	}
	for _, id := range ids {
		cacheapp.AddPageTags(ctx, cacheapp.CategoryTag(id))
	}
}

func (h *StorefrontHandler) addSearchResultTags(ctx context.Context, result search.SearchResult) {
	if cacheapp.HasPageTagBag(ctx) {
		cacheapp.AddPageTags(ctx, cacheapp.ListingTag())
		cacheapp.AddPageTags(ctx, cacheapp.StockRulesTag()) // PR-1983: zero stock display
	}
	for i := range result.Products {
		cacheapp.AddPageTags(ctx, cacheapp.ProductTag(result.Products[i].ID))
		for _, catID := range result.Products[i].CategoryIDs {
			cacheapp.AddPageTags(ctx, cacheapp.CategoryTag(catID))
		}
	}
}

func (h *StorefrontHandler) layoutData(r *http.Request, categories []catalog.Category) (StorefrontLayoutData, error) {
	if categories == nil {
		allCategories, err := h.cachedCategories(r.Context())
		if err != nil {
			return StorefrontLayoutData{}, err
		}
		categories = allCategories
	}
	return h.buildLayoutData(r, categories, false), nil
}

func (h *StorefrontHandler) layoutDataBestEffort(w http.ResponseWriter, r *http.Request) StorefrontLayoutData {
	layout := h.layoutWithoutClaimNotice(r)
	return h.applyClaimNotice(w, r, layout)
}

func (h *StorefrontHandler) layoutWithoutClaimNotice(r *http.Request) StorefrontLayoutData {
	layout, err := h.layoutData(r, nil)
	if err == nil {
		return layout
	}
	h.log.Warn("storefront.categories.load_failed", map[string]interface{}{
		"path":  r.URL.Path,
		"error": err.Error(),
	})
	return h.buildLayoutData(r, nil, false)
}

func (h *StorefrontHandler) applyClaimNotice(w http.ResponseWriter, r *http.Request, layout StorefrontLayoutData) StorefrontLayoutData {
	if w == nil || r == nil || layout.ClaimNotice != "" {
		return layout
	}
	layout.ClaimNotice = h.takeClaimNotice(w, r)
	return layout
}

// Display-face files shipped with the default theme. They are resolved
// whenever those files are visible on the inherited static roots, including
// for a child theme. The tags appear only if layout.html prints
// DisplayFontURL and FontFaces. Changing --font-display does not drop them.
const (
	storefrontDisplayFamily  = "Newsreader"
	storefrontFontLatinRange = "U+0000-00FF, U+0131, U+0152-0153, U+02BB-02BC, U+02C6, U+02DA, U+02DC, U+2000-206F, U+20AC, U+2122, U+2191, U+2193, U+2212, U+2215, U+FEFF, U+FFFD"
	storefrontFontExtRange   = "U+0100-024F, U+0259, U+1E00-1EFF, U+2020, U+20A0-20AB, U+20AD-20CF, U+2113, U+2C60-2C7F, U+A720-A7FF"
)

func storefrontDisplayFonts(roots []string) (string, []StorefrontFontFace) {
	type faceFile struct {
		rel     string
		weight  string
		ranges  string
		preload bool
	}
	files := []faceFile{
		{"fonts/newsreader-400.woff2", "400", storefrontFontLatinRange, false},
		{"fonts/newsreader-ext-400.woff2", "400", storefrontFontExtRange, false},
		{"fonts/newsreader-600.woff2", "600", storefrontFontLatinRange, true},
		{"fonts/newsreader-ext-600.woff2", "600", storefrontFontExtRange, false},
	}
	var faces []StorefrontFontFace
	var preload string
	for _, file := range files {
		if _, err := themefs.ResolveStaticFile(roots, file.rel); err != nil {
			continue
		}
		url := themefs.StaticURL(roots, file.rel)
		faces = append(faces, StorefrontFontFace{
			Family:       storefrontDisplayFamily,
			URL:          url,
			Weight:       file.weight,
			UnicodeRange: file.ranges,
		})
		if file.preload {
			preload = url
		}
	}
	return preload, faces
}

func (h *StorefrontHandler) buildLayoutData(r *http.Request, categories []catalog.Category, cacheable bool) StorefrontLayoutData {
	themeCfg := h.themeMeta(r.Context()).Storefront
	siteName := h.themeMeta(r.Context()).Name
	if s := store.FromContext(r.Context()); s != nil && s.Name != "" {
		siteName = s.Name
	}
	searchAction := themeCfg.SearchAction
	if searchAction == "" {
		searchAction = "/search"
	}
	cartURL := themeCfg.CartURL
	if cartURL == "" {
		cartURL = "/cart"
	}
	cartLabel := themeCfg.CartLabel
	if cartLabel == "" {
		cartLabel = h.T(r.Context(), "Cart ({count})", "count", 0)
	}
	if cacheable {
		if themeCfg.CartLabel == "" || strings.HasPrefix(strings.ToLower(cartLabel), "cart") {
			cartLabel = h.T(r.Context(), "Cart")
		}
	} else {
		cartLabel = h.cartLabelBestEffort(r, cartLabel)
	}
	customerID := storefrontCustomerID(r)
	identity := platformAuth.IdentityFrom(r.Context())
	accountLoginURL := "/account/login"
	accountOrdersURL := "/account/orders"
	accountProfileURL := "/account/profile"
	accountSecurityURL := "/account/security"
	accountLogoutURL := "/account/logout"
	csrfToken := httpshared.CSRFToken(r)
	if cacheable {
		// Token and display name load via PR-1045 fragments; logout form stays
		// in the shell with an empty csrf_token skeleton so FPC can store it.
		csrfToken = ""
	}
	accountSignedIn := customerID != ""
	accountURL := accountLoginURL
	accountLabel := h.T(r.Context(), "Account")
	accountName := h.T(r.Context(), "Sign in")
	if accountSignedIn {
		accountURL = accountProfileURL
		if cacheable {
			accountName = h.T(r.Context(), "Account")
		} else {
			accountName = h.storefrontAccountDisplayName(r.Context(), customerID, identity.DisplayName)
		}
	} else if cacheable {
		accountLogoutURL = ""
	}
	nav := h.buildPrimaryNav(r, themeCfg, accountURL)
	storeID := ""
	if s := store.FromContext(r.Context()); s != nil {
		storeID = s.ID
	}
	weeeFooterEnabled, weeeProducerReg := h.weeeFooterData(r, storeID)
	cspNonce := h.newCSPNonce()
	styleCSS, customCSS, htmxJS := "/static/css/style.css", "/static/css/custom.css", "/static/js/htmx.min.js"
	var roots []string
	if e := h.theme(r.Context()); e != nil {
		roots = e.StaticRoots()
		styleCSS = themefs.StaticURL(roots, "css/style.css")
		customCSS = themefs.StaticURL(roots, "css/custom.css")
		htmxJS = themefs.StaticURL(roots, "js/htmx.min.js")
	}
	displayFont, fontFaces := storefrontDisplayFonts(roots)
	iconsURL := ""
	if _, err := themefs.ResolveStaticFile(roots, "icons.svg"); err == nil {
		iconsURL = themefs.StaticURL(roots, "icons.svg")
	}
	shellScript := ""
	if _, err := themefs.ResolveStaticFile(roots, "js/nav-disclosure.js"); err == nil {
		shellScript = themefs.StaticURL(roots, "js/nav-disclosure.js")
	}
	tagline, logoURL, faviconURL, faviconType := "", "", "", ""
	if h.siteIdentity != nil && storeID != "" {
		if brand, brandErr := h.siteIdentity.ResolvePublic(r.Context(), storeID); brandErr != nil {
			h.log.Warn("storefront.site_identity.load_failed", map[string]interface{}{
				"store_id": storeID,
				"path":     r.URL.Path,
				"error":    brandErr.Error(),
			})
			// Do not cache the store-name / "S" fallback — same as category
			// and content-block best-effort failures. Tag only on success so
			// Apply still purges pages that rendered real branding.
			cacheapp.SkipStore(r.Context())
		} else {
			cacheapp.AddPageTags(r.Context(), cacheapp.BrandingTag(storeID))
			if brand.Title != "" {
				siteName = brand.Title
			}
			tagline = brand.Tagline
			logoURL = brand.LogoURL
			faviconURL = brand.FaviconURL
			faviconType = faviconMIMEFromURL(faviconURL)
		}
		if httpshared.IsRequestSecure(r, h.trustedProxies) {
			logoURL = dropInsecureHTTPURL(logoURL)
			faviconURL = dropInsecureHTTPURL(faviconURL)
			if faviconURL == "" {
				faviconType = ""
			}
		}
	}
	imprint := h.layoutIdentity(r, storeID)
	footer := h.buildFooterNav(r, accountURL)
	return StorefrontLayoutData{
		SiteName:            siteName,
		Tagline:             tagline,
		LogoURL:             logoURL,
		FaviconURL:          faviconURL,
		FaviconType:         faviconType,
		SearchAction:        searchAction,
		SearchQuery:         strings.TrimSpace(r.URL.Query().Get("q")),
		CartURL:             cartURL,
		CartLabel:           cartLabel,
		StyleCSSURL:         styleCSS,
		CustomCSSURL:        customCSS,
		DisplayFontURL:      displayFont,
		FontFaces:           fontFaces,
		IconsURL:            iconsURL,
		ShellScriptURL:      shellScript,
		HtmxJSURL:           htmxJS,
		EnableCart:          h.carts != nil,
		CSRFToken:           csrfToken,
		UseFragments:        cacheable,
		AccountURL:          accountURL,
		AccountLabel:        accountLabel,
		AccountName:         accountName,
		AccountLoginURL:     accountLoginURL,
		AccountOrdersURL:    accountOrdersURL,
		AccountProfileURL:   accountProfileURL,
		AccountSecurityURL:  accountSecurityURL,
		AccountLogoutURL:    accountLogoutURL,
		AccountSignedIn:     accountSignedIn,
		CurrentYear:         time.Now().UTC().Year(),
		Nav:                 nav,
		Categories:          storefrontCategoryTree(categories),
		WeeeFooterEnabled:   weeeFooterEnabled,
		WeeeProducerReg:     weeeProducerReg,
		Footer:              footer,
		LegalName:           imprint.LegalName,
		StoreAddress:        imprint.StoreAddress,
		StorePhone:          imprint.StorePhone,
		TaxIDLine:           imprint.TaxIDLine,
		EmailGeneral:        imprint.EmailGeneral,
		StoreHours:          imprint.Hours,
		EnableSearchSuggest: h.search != nil,
		Assets:              h.resolveStorefrontAssets(r),
		CSPEnabled:          h.cspEnabled && cspNonce != "",
		CSPNonce:            cspNonce,
		Locale:              storefrontLocaleData(r.Context()),
	}
}

// headerMenuNav returns the nav from the header menu; ok is false when the
// theme nav is to be used. A load failure keeps the page out of the full-page
// cache: the fallback nav must not be stored under fpc:header.
func (h *StorefrontHandler) headerMenuNav(r *http.Request, accountURL string) ([]StorefrontNavLink, bool) {
	data, err := h.menus.FindByCode(r.Context(), "header")
	if err != nil {
		h.headerMenuFailed(r, err)
		return nil, false
	}
	cacheapp.AddPageTags(r.Context(), cacheapp.HeaderMenuTag())
	if data == nil || data.Menu == nil || !data.Menu.IsActive() || len(data.Items) == 0 {
		return nil, false
	}
	tree, err := h.menuResolver.ResolveTree(r.Context(), data.Items)
	if err != nil {
		h.headerMenuFailed(r, err)
		return nil, false
	}
	if menuShowsCategoryTree(data.Items) {
		// The nav lists categories: a category write must purge this page.
		cacheapp.AddPageTags(r.Context(), cacheapp.NavigationTag())
	}
	return storefrontNavFromResolved(tree, accountURL), true
}

func (h *StorefrontHandler) headerMenuFailed(r *http.Request, err error) {
	h.log.Warn("storefront.header_menu.load_failed", map[string]interface{}{
		"path":  r.URL.Path,
		"error": err.Error(),
	})
	cacheapp.SkipStore(r.Context())
}

func (h *StorefrontHandler) buildPrimaryNav(r *http.Request, themeCfg theme.StorefrontConfig, accountURL string) []StorefrontNavLink {
	if h.menus != nil && h.menuResolver != nil {
		if nav, ok := h.headerMenuNav(r, accountURL); ok {
			return nav
		}
	}
	nav := make([]StorefrontNavLink, 0, len(themeCfg.Nav))
	if len(themeCfg.Nav) > 0 {
		for _, item := range themeCfg.Nav {
			if item.Label == "" || item.URL == "" {
				continue
			}
			url := storefrontSubstituteAccountURL(item.URL, accountURL)
			nav = append(nav, StorefrontNavLink{Label: item.Label, URL: url})
		}
	}
	if len(nav) == 0 {
		nav = []StorefrontNavLink{
			{Label: h.T(r.Context(), "Home"), URL: "/"},
			{Label: h.T(r.Context(), "Categories"), URL: "/categories"},
			{Label: h.T(r.Context(), "Account"), URL: accountURL},
		}
	}
	return nav
}

func menuShowsCategoryTree(items []*cms.MenuItem) bool {
	for _, item := range items {
		if item != nil && item.IsActive() && item.ShowCategoryTree() {
			return true
		}
	}
	return false
}

func storefrontNavFromResolved(items []cmsApp.ResolvedMenuItem, accountURL string) []StorefrontNavLink {
	out := make([]StorefrontNavLink, 0, len(items))
	for _, item := range items {
		link := StorefrontNavLink{
			Label: item.Label,
			URL:   storefrontSubstituteAccountURL(item.URL, accountURL),
		}
		if len(item.Children) > 0 {
			link.Children = storefrontNavFromResolved(item.Children, accountURL)
		}
		out = append(out, link)
	}
	return out
}

func storefrontSubstituteAccountURL(url, accountURL string) string {
	if url == "/account" || url == "/account/" {
		return accountURL
	}
	return url
}

func (h *StorefrontHandler) layoutIdentity(r *http.Request, storeID string) storeidentity.LayoutIdentityFields {
	if h.storeIdentity == nil || storeID == "" {
		return storeidentity.LayoutIdentityFields{}
	}
	fields, err := h.storeIdentity.LayoutFields(r.Context(), storeID)
	if err != nil {
		h.log.Warn("storefront.identity.load_failed", map[string]interface{}{
			"store_id": storeID,
			"path":     r.URL.Path,
			"error":    err.Error(),
		})
		cacheapp.SkipStore(r.Context())
		return storeidentity.LayoutIdentityFields{}
	}
	cacheapp.AddPageTags(r.Context(), cacheapp.IdentityTag(storeID))
	return fields
}

func (h *StorefrontHandler) buildFooterNav(r *http.Request, accountURL string) []StorefrontNavLink {
	if h.menus == nil || h.menuResolver == nil {
		return nil
	}
	data, err := h.menus.FindByCode(r.Context(), "footer")
	if err != nil {
		h.log.Warn("storefront.footer_menu.load_failed", map[string]interface{}{
			"path":  r.URL.Path,
			"error": err.Error(),
		})
		cacheapp.SkipStore(r.Context())
		return nil
	}
	cacheapp.AddPageTags(r.Context(), cacheapp.FooterMenuTag())
	if data == nil || data.Menu == nil || !data.Menu.IsActive() || len(data.Items) == 0 {
		return nil
	}
	tree, resolveErr := h.menuResolver.ResolveTree(r.Context(), data.Items)
	if resolveErr != nil {
		h.log.Warn("storefront.footer_menu.load_failed", map[string]interface{}{
			"path":  r.URL.Path,
			"error": resolveErr.Error(),
		})
		cacheapp.SkipStore(r.Context())
		return nil
	}
	if len(tree) == 0 {
		return nil
	}
	return storefrontNavFromResolved(tree, accountURL)
}

func (h *StorefrontHandler) weeeFooterData(r *http.Request, storeID string) (enabled bool, producerReg string) {
	if h.legalConfig == nil {
		return false, ""
	}
	ok, err := legal.WeeeEnabled(r.Context(), h.legalConfig, storeID)
	if err != nil || !ok {
		return false, ""
	}
	reg, err := legal.StoreProducerRegistration(r.Context(), h.legalConfig, storeID)
	if err != nil {
		return false, ""
	}
	reg = strings.TrimSpace(reg)
	if reg == "" {
		return false, ""
	}
	return true, reg
}

func (h *StorefrontHandler) storefrontAccountDisplayName(ctx context.Context, customerID, displayName string) string {
	if customerID == "" {
		return h.T(ctx, "Sign in")
	}
	if strings.TrimSpace(displayName) != "" {
		return strings.TrimSpace(displayName)
	}
	return h.T(ctx, "Signed in")
}

// cachedCategories returns the full category tree, served from an L1
// cache (PR-1040) bounded by storefrontCategoryCacheTTL — see WithBus's
// own doc comment for how (and how immediately) that cache gets
// invalidated on a category write. Always returns a copy independent of
// both the cache's own storage and of any other caller's copy.
func (h *StorefrontHandler) cachedCategories(ctx context.Context) ([]catalog.Category, error) {
	categories, err := h.catNav.GetOrLoad(categoryCacheKey, func() ([]catalog.Category, error) {
		return h.cats.FindAll(ctx)
	})
	if err != nil {
		return nil, err
	}
	return cloneCategories(categories), nil
}

// cloneCategories deep-copies each Category, not just the top-level
// slice — a plain append([]catalog.Category(nil), categories...) copies
// each struct's ParentID *string and Meta map by reference, so a caller
// mutating *result[i].ParentID or writing into result[i].Meta in place
// would still corrupt the cached entry, the same aliasing bug already
// fixed for adminrole.Service.Catalog()'s Defaults slice.
func cloneCategories(categories []catalog.Category) []catalog.Category {
	out := make([]catalog.Category, len(categories))
	for i, c := range categories {
		out[i] = c
		if c.ParentID != nil {
			parentID := *c.ParentID
			out[i].ParentID = &parentID
		}
		if c.Meta != nil {
			meta := make(map[string]interface{}, len(c.Meta))
			for k, v := range c.Meta {
				meta[k] = v
			}
			out[i].Meta = meta
		}
	}
	return out
}

func (h *StorefrontHandler) buildListingPageData(r *http.Request, layout StorefrontLayoutData, ctx *composition.ListingContext, result search.SearchResult, params storefrontListingParams, searchMode bool, allCategories []catalog.Category, activeCategory *catalog.Category, layeredNavAttrs []catalog.Attribute, advancedSearchAttrs []catalog.Attribute) StorefrontListingPageData {
	ctxR := r.Context()
	title := h.T(ctxR, "All Products")
	eyebrow := h.T(ctxR, "Catalog")
	resultSummary := h.Tn(ctxR, "Showing {count} product", result.Total)
	emptyMessage := h.T(ctxR, "No products are available yet.")
	if searchMode {
		title = h.T(ctxR, "Search")
		eyebrow = h.T(ctxR, "Search results")
		if params.Query != "" {
			title = h.T(ctxR, "Search results for \"{query}\"", "query", params.Query)
			resultSummary = h.Tn(ctxR, "{count} result for \"{query}\"", result.Total, "query", params.Query)
			emptyMessage = h.T(ctxR, "No products matched your search.")
		} else {
			resultSummary = h.T(ctxR, "Enter a search term to browse matching products.")
			emptyMessage = h.T(ctxR, "Try a product name or keyword.")
		}
	}

	return StorefrontListingPageData{
		Layout:        layout,
		Theme:         h.themeMeta(r.Context()),
		Title:         title,
		Eyebrow:       eyebrow,
		View:          params.View,
		GridURL:       storefrontURL(r, params, map[string]string{"view": "grid", "page": "1"}),
		ListURL:       storefrontURL(r, params, map[string]string{"view": "list", "page": "1"}),
		Query:         params.Query,
		ResultSummary: resultSummary,
		EmptyMessage:  emptyMessage,
		Products:      h.withZeroStockLabels(r.Context(), h.withCardImages(r.Context(), h.withCardShelfTax(r.Context(), storefrontCards(h.text(r.Context()), storefrontLocale(r.Context()), ctx.Products, result.Products, ctx.Currency, composition.PriceIndicationsFromMeta(ctx.Meta), composition.OffersFromMeta(ctx.Meta)), h.withCatalogTaxClasses(r.Context(), ctx.Products)))),
		Pagination:    storefrontPagination(r, params, result.Total),
		SortOptions:   storefrontSortLinks(h.text(r.Context()), r, params),
		Filters:       storefrontInteractiveFilters(h.text(r.Context()), r, params, result, allCategories, activeCategory, layeredNavAttrs, searchMode, advancedSearchAttrs, listingCurrency(r, ctx)),
		Blocks:        ctx.Blocks,
		Meta:          ctx.Meta,
	}
}

func (h *StorefrontHandler) buildCategoryPageData(r *http.Request, layout StorefrontLayoutData, ctx *composition.ListingContext, result search.SearchResult, params storefrontListingParams, category *catalog.Category, allCategories []catalog.Category, layeredNavAttrs []catalog.Attribute) StorefrontCategoryPageData {
	listing := h.buildListingPageData(r, layout, ctx, result, params, false, allCategories, category, layeredNavAttrs, nil)
	page := StorefrontCategoryPageData{
		StorefrontListingPageData: listing,
		Category: StorefrontCategorySummary{
			Name: h.T(r.Context(), "Categories"),
			URL:  "/categories",
		},
		Breadcrumbs:   []StorefrontBreadcrumb{{Label: h.T(r.Context(), "Home"), URL: "/"}, {Label: h.T(r.Context(), "Categories"), URL: "/categories", Current: true}},
		Subcategories: storefrontSubcategories(allCategories, nil, params),
	}
	page.Title = h.T(r.Context(), "Categories")
	page.Eyebrow = h.T(r.Context(), "Browse categories")
	page.ResultSummary = h.Tn(r.Context(), "Showing {count} product across all categories", result.Total)
	page.EmptyMessage = h.T(r.Context(), "No products are available yet.")
	if category != nil {
		page.Category = storefrontCategorySummary(*category)
		page.Breadcrumbs = storefrontBreadcrumbs(h.text(r.Context()), allCategories, category)
		page.Subcategories = storefrontSubcategories(allCategories, category, params)
		page.Title = category.Name
		page.Eyebrow = h.T(r.Context(), "Category")
		page.ResultSummary = h.Tn(r.Context(), "Showing {count} product in {category}", result.Total, "category", category.Name)
		page.EmptyMessage = h.T(r.Context(), "No products are available in {category} yet.", "category", category.Name)
	}
	return page
}

func parseStorefrontListingParams(r *http.Request) (storefrontListingParams, error) {
	q := r.URL.Query()
	page := 1
	if raw := strings.TrimSpace(q.Get("page")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			return storefrontListingParams{}, fmt.Errorf("page must be a positive integer")
		}
		page = parsed
	}
	perPage := storefrontDefaultPerPage
	if raw := strings.TrimSpace(q.Get("per_page")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			return storefrontListingParams{}, fmt.Errorf("per_page must be a positive integer")
		}
		if parsed > 48 {
			parsed = 48
		}
		perPage = parsed
	}
	view := strings.TrimSpace(q.Get("view"))
	if view != "list" {
		view = "grid"
	}
	params := storefrontListingParams{
		Page:             page,
		PerPage:          perPage,
		Sort:             storefrontSortValue(strings.TrimSpace(q.Get("sort"))),
		View:             view,
		Query:            strings.TrimSpace(q.Get("q")),
		CategoryID:       strings.TrimSpace(q.Get("category")),
		AttributeFilters: parseStorefrontAttributeFilters(q),
		RangeFilters:     parseStorefrontRangeFilters(q),
		InStockOnly:      search.FilterBoolTrue(q.Get(storefrontInStockParam)),
		inStockRaw:       strings.TrimSpace(q.Get(storefrontInStockParam)),
	}
	applyStorefrontPriceParams(&params, q, storefrontCurrency(r))
	return params, nil
}

// applyStorefrontPriceParams reads price_min / price_max in major units of
// the listing currency, with its ISO decimals (PR-2205: "1235" for JPY).
func applyStorefrontPriceParams(params *storefrontListingParams, q url.Values, currency string) {
	exp := locale.Exponent(currency)
	if minor, raw, ok := parseStorefrontMajorUnits(q.Get("price_min"), exp); ok {
		params.PriceMin = raw
		params.PriceMinSet = true
		params.PriceMinMinor = minor
	}
	if minor, raw, ok := parseStorefrontMajorUnits(q.Get("price_max"), exp); ok {
		params.PriceMax = raw
		params.PriceMaxSet = true
		params.PriceMaxMinor = minor
	}
	if params.PriceMinSet && params.PriceMaxSet && params.PriceMinMinor > params.PriceMaxMinor {
		params.PriceMin, params.PriceMax = params.PriceMax, params.PriceMin
		params.PriceMinMinor, params.PriceMaxMinor = params.PriceMaxMinor, params.PriceMinMinor
	}
}

func storefrontSearchSort(value string) string {
	for _, option := range storefrontSortOptions {
		if option.Value == value {
			return option.SearchSort
		}
	}
	return storefrontSortOptions[0].SearchSort
}

func storefrontSortValue(value string) string {
	for _, option := range storefrontSortOptions {
		if option.Value == value {
			return value
		}
	}
	return storefrontSortOptions[0].Value
}

func searchProductsToCatalog(products []search.Product) []*catalog.Product {
	out := make([]*catalog.Product, 0, len(products))
	for i := range products {
		attrs := products[i].Attributes
		if attrs == nil {
			attrs = map[string]interface{}{}
		}
		status := catalog.StatusActive
		if s := strings.TrimSpace(products[i].Status); s != "" {
			status = catalog.Status(s)
		}
		out = append(out, &catalog.Product{
			ID:          products[i].ID,
			Name:        products[i].Name,
			Slug:        products[i].Slug,
			Description: products[i].Description,
			Type:        catalog.Type(products[i].Type),
			Status:      status,
			Attributes:  attrs,
			CreatedAt:   products[i].CreatedAt,
			UpdatedAt:   products[i].CreatedAt,
		})
	}
	return out
}

func storefrontCards(tx storefrontText, money locale.Formatter, products []*catalog.Product, indexed []search.Product, currency string, indications map[string]map[string]interface{}, offers map[string]composition.PublicOffer) []StorefrontProductCard {
	indexedByID := make(map[string]search.Product, len(indexed))
	for i := range indexed {
		indexedByID[indexed[i].ID] = indexed[i]
	}
	out := make([]StorefrontProductCard, 0, len(products))
	for _, product := range products {
		if product == nil {
			continue
		}
		indexedProduct, hasIndexedProduct := indexedByID[product.ID]
		priceText := ""
		availability := ""
		if hasIndexedProduct {
			priceText = formatStorefrontMoney(money, indexedProduct.Price, currency)
			// PR-1972: no price row in this currency → no amount on the card.
			if offer, ok := offers[product.ID]; ok && offer.Amount == nil {
				priceText = ""
			}
			availability = tx.T("Out of stock")
			if indexedProduct.InStock {
				availability = tx.T("In stock")
			}
		}
		out = append(out, StorefrontProductCard{
			Name:         product.Name,
			Slug:         product.Slug,
			ImageURL:     imageURLFromAttrs(product.Attributes),
			image:        productImageAttachment(product),
			PriceText:    priceText,
			Availability: availability,
			StockKnown:   hasIndexedProduct,
			InStock:      hasIndexedProduct && indexedProduct.InStock,
			productID:    product.ID,
		})
		if priceText != "" {
			out[len(out)-1].priceAmount = indexedProduct.Price
			out[len(out)-1].priceCurrency = currency
		}
		card := &out[len(out)-1]
		if card.StockKnown && !card.InStock && offers[product.ID].Backorder {
			card.Backorder = true
			card.Availability = tx.T("Available on backorder")
		}
		if indications != nil {
			if data, ok := indications[product.ID]; ok && data != nil {
				if lowest, ok := data["lowest_30d_price"].(string); ok && lowest != "" {
					card.ShowOmnibus = true
					card.OmnibusLowest30d = lowest
					if cur, ok := data["currency"].(string); ok {
						card.OmnibusCurrency = cur
					}
					card.OmnibusText = omnibusText(money, lowest, card.OmnibusCurrency)
				}
			}
		}
	}
	return out
}

func imageURLFromAttrs(attrs map[string]interface{}) string {
	if attrs == nil {
		return ""
	}
	if raw, ok := attrs["image_url"].(string); ok {
		return strings.TrimSpace(raw)
	}
	return ""
}

func storefrontPagination(r *http.Request, params storefrontListingParams, total int) StorefrontPaginationData {
	if total <= 0 {
		return StorefrontPaginationData{Page: params.Page, PerPage: params.PerPage}
	}
	totalPages := int(math.Ceil(float64(total) / float64(params.PerPage)))
	if totalPages < 1 {
		totalPages = 1
	}
	if params.Page > totalPages {
		params.Page = totalPages
	}
	start := params.Page - 2
	if start < 1 {
		start = 1
	}
	end := start + 4
	if end > totalPages {
		end = totalPages
	}
	links := make([]StorefrontPaginationLink, 0, end-start+1)
	for page := start; page <= end; page++ {
		links = append(links, StorefrontPaginationLink{
			Label:   strconv.Itoa(page),
			URL:     storefrontURL(r, params, map[string]string{"page": strconv.Itoa(page)}),
			Current: page == params.Page,
		})
	}
	pagination := StorefrontPaginationData{
		Page:       params.Page,
		PerPage:    params.PerPage,
		Total:      total,
		TotalPages: totalPages,
		HasPrev:    params.Page > 1,
		HasNext:    params.Page < totalPages,
		Links:      links,
	}
	if pagination.HasPrev {
		pagination.PrevURL = storefrontURL(r, params, map[string]string{"page": strconv.Itoa(params.Page - 1)})
	}
	if pagination.HasNext {
		pagination.NextURL = storefrontURL(r, params, map[string]string{"page": strconv.Itoa(params.Page + 1)})
	}
	return pagination
}

func storefrontSortLinks(tx storefrontText, r *http.Request, params storefrontListingParams) []StorefrontSortOption {
	out := make([]StorefrontSortOption, 0, len(storefrontSortOptions))
	for _, option := range storefrontSortOptions {
		out = append(out, StorefrontSortOption{
			Label:    sortLabel(tx, option.Value, option.Label),
			Value:    option.Value,
			URL:      storefrontURL(r, params, map[string]string{"sort": option.Value, "page": "1"}),
			Selected: params.Sort == option.Value,
		})
	}
	return out
}

func listingCurrency(r *http.Request, ctx *composition.ListingContext) string {
	if ctx != nil && ctx.Currency != "" {
		return ctx.Currency
	}
	if s := store.FromContext(r.Context()); s != nil {
		return s.Currency
	}
	return ""
}

func storefrontInteractiveFilters(tx storefrontText, r *http.Request, params storefrontListingParams, result search.SearchResult, allCategories []catalog.Category, activeCategory *catalog.Category, layeredNavAttrs []catalog.Attribute, searchMode bool, advancedSearchAttrs []catalog.Attribute, currency string) []StorefrontFilterGroup {
	var groups []StorefrontFilterGroup
	if stockGroup := storefrontInStockFilterGroup(tx, r, params, result); stockGroup != nil {
		groups = append(groups, *stockGroup)
	}
	if priceGroup := storefrontPriceFilterGroup(tx, r, params, result, currency); priceGroup != nil {
		groups = append(groups, *priceGroup)
	}
	if categoryGroup := storefrontCategoryFilterGroup(tx, r, params, result.Facets, allCategories, activeCategory, searchMode); categoryGroup != nil {
		groups = append(groups, *categoryGroup)
	}
	groups = append(groups, storefrontAttributeFilterGroups(r, params, result.Facets, layeredNavAttrs, result.AttributeRanges)...)
	if searchMode {
		groups = append(groups, storefrontAdvancedSearchOnlyFilterGroups(r, params, result.Facets, layeredNavAttrs, advancedSearchAttrs, result.AttributeRanges)...)
	}
	if len(groups) == 0 {
		return nil
	}
	return groups
}

func storefrontCategoryFilterGroup(tx storefrontText, r *http.Request, params storefrontListingParams, facets map[string][]search.FacetValue, allCategories []catalog.Category, activeCategory *catalog.Category, searchMode bool) *StorefrontFilterGroup {
	values := append([]search.FacetValue(nil), facets["category"]...)
	if extra, ok := facets["category_ids"]; ok {
		values = append(values, extra...)
	}
	if len(values) == 0 {
		return nil
	}

	byID := make(map[string]catalog.Category, len(allCategories))
	byName := make(map[string]catalog.Category, len(allCategories))
	for _, category := range allCategories {
		byID[category.ID] = category
		byName[category.Name] = category
	}

	selectedID := ""
	if activeCategory != nil {
		selectedID = activeCategory.ID
	} else if params.CategoryID != "" {
		selectedID = params.CategoryID
	}

	onCategoryPage := r.URL.Path == "/categories" || strings.HasPrefix(r.URL.Path, "/categories/")
	seen := make(map[string]struct{}, len(values))
	group := StorefrontFilterGroup{Name: tx.T("Category"), Values: make([]StorefrontFilterValue, 0, len(values))}
	for _, facet := range values {
		category, ok := storefrontCategoryFromFacet(facet.Value, byID, byName)
		if !ok {
			continue
		}
		if _, dup := seen[category.ID]; dup {
			continue
		}
		seen[category.ID] = struct{}{}
		selected := category.ID == selectedID
		group.Values = append(group.Values, StorefrontFilterValue{
			Label:    category.Name,
			Count:    facet.Count,
			URL:      storefrontCategoryFacetURL(r, params, category, selected, searchMode, onCategoryPage),
			Selected: selected,
		})
	}
	if len(group.Values) == 0 {
		return nil
	}
	return &group
}

func storefrontCategoryFromFacet(value string, byID, byName map[string]catalog.Category) (catalog.Category, bool) {
	if category, ok := byID[value]; ok {
		return category, true
	}
	if category, ok := byName[value]; ok {
		return category, true
	}
	return catalog.Category{}, false
}

// storefrontCategoryFacetURL: on /search the category stays a query toggle.
// On /products and the category pages a category opens /categories/{slug}
// with the active filters; the selected category on /products clears it.
func storefrontCategoryFacetURL(r *http.Request, params storefrontListingParams, category catalog.Category, selected, searchMode, onCategoryPage bool) string {
	if searchMode || (selected && !onCategoryPage) {
		value := category.ID
		if selected {
			value = ""
		}
		return storefrontURL(r, params, map[string]string{"page": "1", "category": value})
	}
	return storefrontCategoryListingURL(params, category.Slug)
}

// storefrontCategoryListingURL links to /categories/{slug} and keeps the active
// listing filters (query, attributes, price, ranges, sort, view, per page).
// The page resets; the category query is dropped because the path names it.
// Default sort, view and page size are left out so a link without filters
// stays the bare category path.
func storefrontCategoryListingURL(params storefrontListingParams, slug string) string {
	q := storefrontListingQuery(params)
	q.Del("page")
	q.Del("category")
	if params.Sort == "" || params.Sort == storefrontSortOptions[0].Value {
		q.Del("sort")
	}
	if params.View == "" || params.View == "grid" {
		q.Del("view")
	}
	if params.PerPage == storefrontDefaultPerPage {
		q.Del("per_page")
	}
	path := "/categories/" + slug
	if encoded := q.Encode(); encoded != "" {
		return path + "?" + encoded
	}
	return path
}

func storefrontURL(r *http.Request, params storefrontListingParams, overrides map[string]string) string {
	q := storefrontListingQuery(params)
	for key, value := range overrides {
		if value == "" {
			q.Del(key)
			continue
		}
		q.Set(key, value)
	}
	encoded := q.Encode()
	if encoded == "" {
		return r.URL.Path
	}
	return r.URL.Path + "?" + encoded
}

func storefrontListingQuery(params storefrontListingParams) url.Values {
	q := url.Values{}
	q.Set("page", strconv.Itoa(params.Page))
	q.Set("per_page", strconv.Itoa(params.PerPage))
	q.Set("sort", params.Sort)
	q.Set("view", params.View)
	if params.Query != "" {
		q.Set("q", params.Query)
	}
	if params.CategoryID != "" {
		q.Set("category", params.CategoryID)
	}
	for code, value := range params.AttributeFilters {
		if value == "" {
			continue
		}
		q.Set(storefrontAttributeQueryPrefix+code, value)
	}
	if v := inStockURLValue(params.InStockOnly, params.InStockDefaultOn); v != "" {
		q.Set(storefrontInStockParam, v)
	}
	if params.PriceMinSet && params.PriceMin != "" {
		q.Set("price_min", params.PriceMin)
	}
	if params.PriceMaxSet && params.PriceMax != "" {
		q.Set("price_max", params.PriceMax)
	}
	for code, bound := range params.RangeFilters {
		if bound.Min != "" {
			q.Set(storefrontRangeMinKey(code), bound.Min)
		}
		if bound.Max != "" {
			q.Set(storefrontRangeMaxKey(code), bound.Max)
		}
	}
	return q
}

func storefrontCategoryTree(all []catalog.Category) []StorefrontCategoryNavItem {
	type navNode struct {
		id       string
		item     StorefrontCategoryNavItem
		children []*navNode
	}
	nodes := make(map[string]*navNode, len(all))
	roots := make([]string, 0)
	for _, category := range all {
		nodes[category.ID] = &navNode{id: category.ID, item: StorefrontCategoryNavItem{
			Label:    category.Name,
			URL:      "/categories/" + category.Slug,
			ImageURL: storefrontCategoryImageURL(category.Meta),
			image:    attachmentFromMap(category.Meta, "image_url"),
		}}
		if category.ParentID == nil {
			roots = append(roots, category.ID)
		}
	}
	for _, category := range all {
		if category.ParentID == nil {
			continue
		}
		parent, ok := nodes[*category.ParentID]
		if !ok {
			continue
		}
		parent.children = append(parent.children, nodes[category.ID])
	}
	var materialize func(node *navNode, visited map[string]struct{}) StorefrontCategoryNavItem
	materialize = func(node *navNode, visited map[string]struct{}) StorefrontCategoryNavItem {
		item := node.item
		if _, seen := visited[node.id]; seen {
			return item
		}
		visited[node.id] = struct{}{}
		for _, child := range node.children {
			childVisited := make(map[string]struct{}, len(visited))
			for key := range visited {
				childVisited[key] = struct{}{}
			}
			item.Children = append(item.Children, materialize(child, childVisited))
		}
		return item
	}
	tree := make([]StorefrontCategoryNavItem, 0, len(roots))
	for _, rootID := range roots {
		if node, ok := nodes[rootID]; ok {
			tree = append(tree, materialize(node, map[string]struct{}{}))
		}
	}
	return tree
}

func storefrontCategoryBySlug(all []catalog.Category, slug string) *catalog.Category {
	for i := range all {
		if all[i].Slug == slug {
			return &all[i]
		}
	}
	return nil
}

func storefrontBreadcrumbs(tx storefrontText, all []catalog.Category, category *catalog.Category) []StorefrontBreadcrumb {
	byID := make(map[string]catalog.Category, len(all))
	for _, item := range all {
		byID[item.ID] = item
	}
	trail := make([]StorefrontBreadcrumb, 0, len(all)+1)
	trail = append(trail, StorefrontBreadcrumb{Label: tx.T("Home"), URL: "/"})
	chain := make([]catalog.Category, 0)
	current := category
	visited := make(map[string]struct{}, len(all))
	for current != nil {
		if _, seen := visited[current.ID]; seen {
			break
		}
		visited[current.ID] = struct{}{}
		chain = append([]catalog.Category{*current}, chain...)
		if current.ParentID == nil {
			break
		}
		if _, seen := visited[*current.ParentID]; seen {
			break
		}
		parent, ok := byID[*current.ParentID]
		if !ok {
			break
		}
		current = &parent
	}
	for _, item := range chain {
		trail = append(trail, StorefrontBreadcrumb{Label: item.Name, URL: "/categories/" + item.Slug})
	}
	if len(trail) > 0 {
		trail[len(trail)-1].Current = true
	}
	return trail
}

// storefrontSubcategories lists the child chips; each link keeps the active
// listing filters like the Category facet does.
func storefrontSubcategories(all []catalog.Category, parent *catalog.Category, params storefrontListingParams) []StorefrontCategorySummary {
	out := make([]StorefrontCategorySummary, 0)
	for _, category := range all {
		if parent == nil {
			if category.ParentID != nil {
				continue
			}
		} else {
			if category.ParentID == nil || *category.ParentID != parent.ID {
				continue
			}
		}
		summary := storefrontCategorySummary(category)
		summary.URL = storefrontCategoryListingURL(params, category.Slug)
		out = append(out, summary)
	}
	return out
}

func storefrontCategorySummary(category catalog.Category) StorefrontCategorySummary {
	return StorefrontCategorySummary{
		Name:        category.Name,
		URL:         "/categories/" + category.Slug,
		Description: storefrontCategoryDescription(category.Meta),
	}
}

func storefrontCategoryImageURL(meta map[string]interface{}) string {
	if meta == nil {
		return ""
	}
	raw, ok := meta["image_url"].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(raw)
}

func storefrontCategoryDescription(meta map[string]interface{}) string {
	if meta == nil {
		return ""
	}
	if raw, ok := meta["description"].(string); ok {
		return strings.TrimSpace(raw)
	}
	return ""
}

// dropInsecureHTTPURL blanks http:// asset URLs on an https page so the
// theme falls back to the "S" mark instead of a broken mixed-content image.
func dropInsecureHTTPURL(raw string) string {
	u := strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(u), "http://") {
		return ""
	}
	return u
}

// faviconMIMEFromURL derives a <link type> from a common image extension.
func faviconMIMEFromURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	path := u
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	if i := strings.IndexByte(path, '#'); i >= 0 {
		path = path[:i]
	}
	dot := strings.LastIndexByte(path, '.')
	if dot < 0 || dot == len(path)-1 {
		return ""
	}
	switch strings.ToLower(path[dot+1:]) {
	case "svg":
		return "image/svg+xml"
	case "png":
		return "image/png"
	case "ico":
		return "image/x-icon"
	case "jpg", "jpeg":
		return "image/jpeg"
	case "webp":
		return "image/webp"
	case "gif":
		return "image/gif"
	default:
		return ""
	}
}
