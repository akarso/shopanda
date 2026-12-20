package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/akarso/shopanda/internal/interfaces/http/storefront"

	"github.com/akarso/shopanda/internal/interfaces/http/admin"

	accountApp "github.com/akarso/shopanda/internal/application/account"
	adminApp "github.com/akarso/shopanda/internal/application/admin"
	adminroleApp "github.com/akarso/shopanda/internal/application/adminrole"
	adminuserApp "github.com/akarso/shopanda/internal/application/adminuser"
	assetsApp "github.com/akarso/shopanda/internal/application/assets"
	assignmentApp "github.com/akarso/shopanda/internal/application/assignment"
	authApp "github.com/akarso/shopanda/internal/application/auth"
	"github.com/akarso/shopanda/internal/application/backinstock"
	cacheApp "github.com/akarso/shopanda/internal/application/cache"
	cartApp "github.com/akarso/shopanda/internal/application/cart"
	catalogApp "github.com/akarso/shopanda/internal/application/catalog"
	checkoutApp "github.com/akarso/shopanda/internal/application/checkout"
	checkoutMethodApp "github.com/akarso/shopanda/internal/application/checkoutmethod"
	cmsApp "github.com/akarso/shopanda/internal/application/cms"
	"github.com/akarso/shopanda/internal/application/composition"
	downloadApp "github.com/akarso/shopanda/internal/application/download"
	exportctxApp "github.com/akarso/shopanda/internal/application/exportctx"
	"github.com/akarso/shopanda/internal/application/exporter"
	extensionApp "github.com/akarso/shopanda/internal/application/extension"
	hooksApp "github.com/akarso/shopanda/internal/application/hooks"
	importctxApp "github.com/akarso/shopanda/internal/application/importctx"
	integrationApp "github.com/akarso/shopanda/internal/application/integration"
	inventoryApp "github.com/akarso/shopanda/internal/application/inventory"
	invoiceapp "github.com/akarso/shopanda/internal/application/invoice"
	jobsApp "github.com/akarso/shopanda/internal/application/jobs"
	mediaApp "github.com/akarso/shopanda/internal/application/media"
	mfaApp "github.com/akarso/shopanda/internal/application/mfa"
	"github.com/akarso/shopanda/internal/application/notification"
	orderApp "github.com/akarso/shopanda/internal/application/order"
	"github.com/akarso/shopanda/internal/application/paymentsettle"
	"github.com/akarso/shopanda/internal/application/pluginreport"
	portsapp "github.com/akarso/shopanda/internal/application/ports"
	appPricing "github.com/akarso/shopanda/internal/application/pricing"
	refundApp "github.com/akarso/shopanda/internal/application/refund"
	returnsApp "github.com/akarso/shopanda/internal/application/returns"
	reviewsApp "github.com/akarso/shopanda/internal/application/reviews"
	"github.com/akarso/shopanda/internal/application/rewrite"
	schedulerApp "github.com/akarso/shopanda/internal/application/scheduler"
	searchApp "github.com/akarso/shopanda/internal/application/search"
	setupApp "github.com/akarso/shopanda/internal/application/setup"
	shippingApp "github.com/akarso/shopanda/internal/application/shipping"
	"github.com/akarso/shopanda/internal/application/siteidentity"
	slotsApp "github.com/akarso/shopanda/internal/application/slots"
	storecreditApp "github.com/akarso/shopanda/internal/application/storecredit"
	storeidentity "github.com/akarso/shopanda/internal/application/storeidentity"
	taxapp "github.com/akarso/shopanda/internal/application/tax"
	themeapp "github.com/akarso/shopanda/internal/application/theme"
	voucherApp "github.com/akarso/shopanda/internal/application/voucher"
	webhookApp "github.com/akarso/shopanda/internal/application/webhook"
	wordingapp "github.com/akarso/shopanda/internal/application/wording"
	domainadmin "github.com/akarso/shopanda/internal/domain/admin"
	"github.com/akarso/shopanda/internal/domain/cache"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/customer"
	domaindownload "github.com/akarso/shopanda/internal/domain/download"
	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/domain/invoice"
	"github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/domain/mail"
	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/domain/rbac"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/domain/shipping"
	domainTax "github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/domain/translation"
	domainvoucher "github.com/akarso/shopanda/internal/domain/voucher"
	"github.com/akarso/shopanda/internal/infrastructure/imaging"
	"github.com/akarso/shopanda/internal/infrastructure/invoicepdf"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	smtpmail "github.com/akarso/shopanda/internal/infrastructure/smtp"
	"github.com/akarso/shopanda/internal/infrastructure/voucherpdf"
	"github.com/akarso/shopanda/internal/infrastructure/webhook"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/jwt"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/platform/metrics"
	"github.com/akarso/shopanda/internal/platform/plugin"
	"github.com/akarso/shopanda/internal/platform/ratelimit"
	"github.com/akarso/shopanda/internal/seed"
	"github.com/akarso/shopanda/pkg/pluginsdk"

	shophttp "github.com/akarso/shopanda/internal/interfaces/http"
)

type serveRuntime struct {
	repos *serveRepos
	db    *sql.DB

	pluginApp *plugin.App
	bus       *event.Bus
	registry  *plugin.Registry

	jobWorker *jobs.Worker
	jobQueue  jobs.Queue
	appCache  cache.Cache

	rateLimitFactory ratelimit.Factory
	rateLimitClose   func()

	metricsRecorder metrics.Recorder

	// messageCatalog is the shop wording catalog (PR-2231): installed packs
	// above the core packs. Templates and emails read it from PR-2232.
	messageCatalog *i18n.Catalog
	// wording is the merchant's wording overrides (PR-2239), the top layer
	// of messageCatalog; serve reloads it every wording.ReloadInterval.
	wording      *wordingapp.Service
	wordingAdmin *admin.WordingAdminHandler

	searchEngine search.SearchEngine

	tokenParser  *authApp.ValidatingTokenParser
	jwtIssuer    *jwt.Issuer
	jwtSecretStr string

	// claimAPIOrders / claimAPIAuther override repos.orderRepo and authService for
	// attachStorefrontClaimAPI in tests (production leaves both nil). Claim and
	// link services are still constructed unconditionally.
	claimAPIOrders order.OrderRepository
	claimAPIAuther orderApp.OrderAuther

	pdp *composition.Pipeline[composition.ProductContext]
	plp *composition.Pipeline[composition.ListingContext]

	cartService                *cartApp.Service
	checkoutService            *checkoutApp.Service
	authService                *authApp.Service
	accountService             *accountApp.Service
	returnService              *returnsApp.Service
	hookRegistry               *hooksApp.Registry
	extensionValueService      *extensionApp.ValueService
	setupService               *setupApp.Service
	bundleService              *catalogApp.BundleService
	groupedService             *catalogApp.GroupedService
	configurableBindingService *catalogApp.ConfigurableVariantBindingService
	linkedEligibilityService   *catalogApp.LinkedEligibilityService
	productAssignmentService   *assignmentApp.Service
	assignmentFlow             *assignmentApp.Flow
	downloadGrantService       *downloadApp.Service
	voucherService             *voucherApp.Service

	menuResolver       *cmsApp.MenuResolver
	blockResolver      *cmsApp.BlockResolver
	visibilityFacts    catalog.VisibilityFactsSource
	visibilityOpts     catalog.VisibilityOptions
	methodAvailability *checkoutMethodApp.Availability
	payRegistry        *payment.ProviderRegistry
	slotRegistry       *slotsApp.Registry
	assetRegistry      *assetsApp.Registry
	attributeStore     *adminApp.AttributeStore

	log logger.Logger

	productHandler                 *storefront.ProductHandler
	productAdmin                   *admin.ProductAdminHandler
	productBatchAttributesAdmin    *admin.ProductBatchAttributesHandler
	productCompositionAdmin        *admin.ProductCompositionAdminHandler
	linkedEligibilityAdmin         *admin.LinkedEligibilityAdminHandler
	productRelations               *catalogApp.ProductRelations
	productRelationsAdmin          *admin.ProductRelationsAdminHandler
	productDocuments               *catalogApp.ProductDocuments
	productDocumentsAdmin          *admin.ProductDocumentsAdminHandler
	downloadableFileAdmin          *admin.DownloadableFileAdminHandler
	downloadGrantAdmin             *admin.DownloadGrantAdminHandler
	voucherAdmin                   *admin.VoucherAdminHandler
	voucherSettingsAdmin           *admin.VoucherSettingsAdminHandler
	downloadableFileService        *catalogApp.DownloadableFileService
	productTranslationAdmin        *admin.ProductTranslationAdminHandler
	productPriceAdmin              *admin.ProductPriceAdminHandler
	priceCurrencyAdmin             *admin.PriceCurrencyAdminHandler
	priceGridAdmin                 *admin.PriceGridAdminHandler
	variantHandler                 *storefront.VariantHandler
	cartHandler                    *storefront.CartHandler
	orderHandler                   *storefront.OrderHandler
	orderAdmin                     *admin.OrderAdminHandler
	invoiceAdmin                   *admin.InvoiceAdminHandler
	statsAdmin                     *admin.StatsAdminHandler
	authHandler                    *storefront.AuthHandler
	adminMFAHandler                *admin.AdminMFAHandler
	paymentWebhook                 *shophttp.PaymentWebhookHandler
	stripeWebhook                  *shophttp.StripeWebhookHandler
	refundHandler                  *admin.RefundHandler
	returnAdmin                    *admin.ReturnAdminHandler
	returnAccount                  *storefront.ReturnAccountHandler
	assignmentAccount              *storefront.AssignmentAccountHandler
	downloadAccount                *storefront.DownloadAccountHandler
	assignmentAdmin                *admin.AssignmentAdminHandler
	reviewHandler                  *storefront.ReviewHandler
	reviewAccount                  *storefront.ReviewAccountHandler
	reviewAdmin                    *admin.ReviewAdminHandler
	eprReportAdmin                 *admin.EprReportHandler
	ossReportAdmin                 *admin.OssReportHandler
	paymentAdmin                   *admin.PaymentAdminHandler
	shippingRates                  *storefront.ShippingRatesHandler
	categoryHandler                *storefront.CategoryHandler
	categoryAdmin                  *admin.CategoryAdminHandler
	categoryProductAssignmentAdmin *admin.CategoryProductAssignmentAdminHandler
	searchHandler                  *storefront.SearchHandler
	mediaHandler                   *admin.MediaHandler
	mediaStorage                   media.Storage
	configAdmin                    *admin.ConfigAdminHandler
	regionalAdmin                  *admin.RegionalAdminHandler
	schemaHandler                  *admin.SchemaHandler
	pageHandler                    *storefront.PageHandler
	pageAdmin                      *admin.PageAdminHandler
	menuHandler                    *storefront.MenuHandler
	menuAdmin                      *admin.MenuAdminHandler
	contentBlockHandler            *storefront.ContentBlockHandler
	contentBlockAdmin              *admin.ContentBlockAdminHandler
	couponAdmin                    *admin.CouponAdminHandler
	promotionAdmin                 *admin.PromotionAdminHandler
	attributeAdmin                 *admin.AttributeAdminHandler
	extensionFieldAdmin            *admin.ExtensionFieldAdminHandler
	extensionValueAdmin            *admin.ExtensionValueAdminHandler
	extensionHookAdmin             *admin.ExtensionHookAdminHandler
	extensionSlotAdmin             *admin.ExtensionSlotAdminHandler
	extensionPortAdmin             *admin.ExtensionPortAdminHandler
	inventoryAdmin                 *admin.InventoryAdminHandler
	stockSettingsAdmin             *admin.StockSettingsAdminHandler
	backInStockAdmin               *admin.BackInStockAdminHandler // PR-2114
	stockRules                     *inventoryApp.StockRules
	backInStock                    *backinstock.Service // PR-1984
	storeAdmin                     *admin.StoreAdminHandler
	storeIdentitySvc               *storeidentity.Service
	storeIdentityAdmin             *admin.StoreIdentityAdminHandler
	storeIdentityHandler           *storefront.StoreIdentityHandler
	siteIdentitySvc                *siteidentity.Service
	mediaService                   *mediaApp.Service
	siteIdentityAdmin              *admin.SiteIdentityAdminHandler
	taxRateAdmin                   *admin.TaxRateAdminHandler
	themeCatalog                   *themeapp.Catalog
	themesAdmin                    *admin.ThemesAdminHandler
	resolvedThemePath              string
	defaultStoreID                 string
	emailTemplateAdmin             *admin.EmailTemplateAdminHandler
	mailTemplates                  *mail.Templates
	emailLayout                    mail.Layout
	mailer                         mail.Mailer
	auditLogAdmin                  *admin.AuditLogAdminHandler
	webhookEndpointAdmin           *admin.WebhookEndpointAdminHandler
	integrationIdempotencyAdmin    *admin.IntegrationIdempotencyAdminHandler
	shippingZoneAdmin              *admin.ShippingZoneAdminHandler
	checkoutMethodAdmin            *admin.CheckoutMethodAdminHandler
	customerAdmin                  *admin.CustomerAdminHandler
	adminUserHandler               *admin.AdminUserHandler
	setupHandler                   *shophttp.SetupHandler
	adminRoleHandler               *admin.AdminRoleHandler
	adminRoleService               *adminroleApp.Service
	pendingPaymentExpiry           *paymentsettle.PendingExpiry
	extensionFieldService          *extensionApp.FieldService
	storeCreditAdmin               *admin.StoreCreditAdminHandler
	storeCreditAccount             *storefront.StoreCreditAccountHandler
	jobAdmin                       *admin.JobAdminHandler
	cacheAdmin                     *admin.CacheAdminHandler
	cacheAdminService              *cacheApp.AdminService
	fpcObs                         *cacheApp.FPCObserver
	searchAdmin                    *admin.SearchAdminHandler
	scheduleAdmin                  *admin.ScheduleAdminHandler
	schedulerStore                 *postgres.SchedulerStore
	accountHandler                 *storefront.AccountHandler
	sitemapHandler                 *storefront.SitemapHandler
	robotsHandler                  *storefront.RobotsHandler
	docsHandler                    *shophttp.DocsHandler
	checkoutHandler                *storefront.CheckoutHandler
}

func purgeStorefrontTag(ctx context.Context, backend cache.Cache, obs *cacheApp.FPCObserver, log logger.Logger, tag, event string, fields map[string]interface{}) error {
	n, err := cacheApp.DeleteTagRetry(ctx, backend, tag)
	if tag == "" || backend == nil {
		return nil
	}
	if fields == nil {
		fields = map[string]interface{}{}
	}
	fields["tag"] = tag
	if err != nil {
		log.Error(event+".failed", err, fields)
		return err
	}
	if n > 0 {
		if obs != nil {
			obs.Purge(metrics.FPCPurgeTagInvalidation, n)
		}
		fields["deleted"] = n
		log.Info(event, fields)
	}
	return nil
}

func newProviderRefundHandler(payments payment.PaymentRepository, registry *payment.ProviderRegistry, bus *event.Bus) *admin.RefundHandler {
	for _, method := range registry.Methods() {
		if _, ok := registry.Refunder(method); ok {
			return admin.NewRefundHandler(payments, registry.Refunder, bus)
		}
	}
	return nil
}

func wireServeRuntime(cfg *config.Config, log logger.Logger, conn *sql.DB, repos *serveRepos, metricsRecorder metrics.Recorder, initCtx context.Context) (rt *serveRuntime, err error) {
	if metricsRecorder == nil {
		metricsRecorder = metrics.Noop()
	}
	if initCtx == nil {
		initCtx = context.Background()
	}
	messageCatalog, err := loadMessageCatalog(cfg.I18n.PacksDir, log)
	if err != nil {
		return nil, err
	}
	// Event bus (created early for plugin init and later handlers).
	bus := event.NewBus(log)

	// Core plugin registry — infrastructure providers register during Init.
	registry := plugin.NewRegistry(log)
	registerPlugins(registry, cfg)
	extensionRegistry := extensionApp.NewRegistry()
	hookRegistry := hooksApp.NewRegistry(log)
	importRegistry := importctxApp.NewRegistry(log)
	exportRegistry := exportctxApp.NewRegistry(log)
	promotionEvaluators := promotion.NewEvaluatorRegistry()
	slotRegistry := slotsApp.NewRegistry(log)
	themeCatalog := &themeapp.Catalog{
		ThemesDir: cfg.Frontend.ThemesDir,
		ThemePath: cfg.Frontend.ThemePath,
		Config:    repos.configRepo,
		Log:       log,
		ProbeLoad: func(path string) error {
			if _, err := themeapp.Load(path); err != nil {
				return err
			}
			if !cfg.Frontend.StrictSlotMarkers {
				return nil
			}
			anchors, err := themeapp.DeclaredAnchorsFromDir(path)
			if err != nil {
				return err
			}
			_, err = themeapp.ValidateDeclaredAnchors(anchors, true)
			return err
		},
	}
	themeLoadPath := cfg.Frontend.ThemePath
	var bootDefaultStoreID string
	if cfg.Frontend.Enabled {
		st, storeErr := repos.storeRepo.FindDefault(initCtx)
		if storeErr != nil {
			return nil, fmt.Errorf("theme resolve: default store: %w", storeErr)
		}
		if st != nil {
			bootDefaultStoreID = st.ID
			active, resolveErr := themeCatalog.Resolve(initCtx, st.ID)
			if resolveErr != nil {
				return nil, fmt.Errorf("theme resolve: %w", resolveErr)
			}
			themeLoadPath = active.Path
			if active.Warning != "" {
				log.Warn("theme.resolve.fallback", map[string]interface{}{
					"code":    active.Code,
					"path":    active.Path,
					"warning": active.Warning,
				})
			}
		}
	}
	if cfg.Frontend.Enabled && themeLoadPath != "" {
		if anchors, anchorErr := themeapp.DeclaredAnchorsFromDir(themeLoadPath); anchorErr != nil {
			log.Warn("slots.theme_markers.load_failed", map[string]interface{}{
				"theme_path": themeLoadPath,
				"error":      anchorErr.Error(),
			})
		} else {
			unknown, valErr := themeapp.ValidateDeclaredAnchors(anchors, cfg.Frontend.StrictSlotMarkers)
			for _, anchor := range unknown {
				log.Warn("slots.theme.unknown_anchor", map[string]interface{}{
					"anchor":     anchor,
					"theme_path": themeLoadPath,
				})
			}
			if valErr != nil {
				return nil, fmt.Errorf("theme slot markers: %w", valErr)
			}
			slotRegistry.SetThemeMarkers(anchors)
		}
	}
	if config.DevModeEnabled() {
		slotRegistry.SetDevMode(true)
	}
	assetRegistry := assetsApp.NewRegistry()
	pluginApp := &plugin.App{
		Logger: log,
		Bus:    bus,
		Config: cfg,
		Bootstrap: &plugin.Bootstrap{
			DB:        conn,
			Customers: repos.customerRepo,
			Variants:  repos.variantRepo,
			Products:  repos.productRepo,
			Orders:    repos.orderRepo,
			Carts:     repos.cartRepo,
		},
	}
	if err := bindProductPorts(pluginApp, pluginApp.Bootstrap); err != nil {
		return nil, err
	}
	pluginApp.SetExtensionRegistry(extensionRegistry)
	pluginApp.SetHookRegistry(hookRegistry)
	pluginApp.SetImportRegistry(importRegistry)
	pluginApp.SetExportRegistry(exportRegistry)
	pluginApp.SetPromotionEvaluatorRegistry(promotionEvaluators)
	pluginApp.SetSlotRegistry(slotRegistry)
	pluginApp.SetAssetRegistry(assetRegistry)
	pluginApp.SetIntegrationIdempotencyStore(repos.integrationIdempotencyRepo)
	orderStatusService := orderApp.NewStatusService(repos.orderRepo).WithEventBus(bus)
	pluginApp.SetIntegrationOrderStatusUpdater(plugin.NewIntegrationOrderStatusUpdater(orderStatusService))
	shipmentStatusService := shippingApp.NewStatusService(repos.shippingRepo).
		WithOrders(repos.orderRepo).
		WithEventBus(bus).
		WithLogger(log)
	pluginApp.SetIntegrationShipmentStatusUpdater(plugin.NewIntegrationShipmentStatusUpdater(shipmentStatusService))
	stockSyncSvc := wireIntegrationStockSyncer(pluginApp, repos.variantRepo, repos.productRepo, repos.stockRepo, conn)
	permReg := preparePermissionRegistry(pluginApp)
	summary := registry.InitAllContext(initCtx, pluginApp)
	sealPermissionRegistry(pluginApp) // serve: freeze + BindRuntime for HTTP auth/catalog
	defer func() {
		if err != nil {
			rbac.UnbindRuntime()
		}
	}()
	if err := plugin.InitSummaryError(summary); err != nil {
		return nil, err
	}
	// Refuse only when boot was canceled before some plugins started. Ordinary
	// Init errors stay logged/skipped so serve continues (worker/scheduler differ).
	if summary.Canceled > 0 {
		return nil, fmt.Errorf("plugin init interrupted: boot canceled (%d plugin(s) not started)", summary.Canceled)
	}
	if err = extensionRegistry.LoadPersisted(context.Background(), repos.extensionFieldRepo, log); err != nil {
		return nil, fmt.Errorf("load extension fields: %w", err)
	}
	pluginApp.WarnUnownedPluginOnlyFields()
	// Enum option labels may only use store languages (PR-1957).
	extensionFieldService := extensionApp.NewFieldService(extensionRegistry, repos.extensionFieldRepo).
		WithLanguages(wordingapp.StoreLanguages{Stores: repos.storeRepo})
	extensionValueService := extensionApp.NewValueService(extensionRegistry, repos.extensionValueRepo)
	if ordersPort, ok := pluginApp.OrdersPort(); ok {
		// Same Attach as runWorker (attachOrderLineExtensions); serve already
		// loaded fields above so we only wire the value reader here.
		pluginsdk.AttachOrderLineExtensions(ordersPort, extensionValueService)
	}
	if err := plugin.LoadPersisted(context.Background(), repos.configRepo, cfg, registry.ConfigRegistry()); err != nil {
		return nil, fmt.Errorf("load plugin config: %w", err)
	}
	plugin.LogStartup(log, registry, cfg)
	pluginreport.LogSummary(log, pluginreport.Build(registry, pluginApp, cfg))
	log.Info("plugin.init.summary", map[string]interface{}{
		"registered":     summary.Registered,
		"initialized":    summary.Initialized,
		"failed":         summary.Failed,
		"migrate_failed": summary.MigrateFailed,
	})

	adminRoleService := adminroleApp.NewService(repos.rolePermRepo, permReg)
	if err := adminRoleService.SyncPluginDefaults(context.Background()); err != nil {
		return nil, fmt.Errorf("sync role permissions: %w", err)
	}

	// Search engine.
	searchEngine, err := resolveSearchEngine(pluginApp, conn, cfg)
	if err != nil {
		return nil, err
	}

	// PR-2239: merchant wording above every pack; saving purges the cached
	// pages of that language. The cache comes from setupWorker, which
	// already needs the catalog, so the purge binds it afterwards.
	var purgeLanguage func(ctx context.Context, lang string)
	wordingSvc, servingCatalog, err := newWording(initCtx, messageCatalog, repos.translationRepo, repos.storeRepo,
		func(ctx context.Context, lang string) {
			if purgeLanguage != nil {
				purgeLanguage(ctx, lang)
			}
		}, log)
	if err != nil {
		return nil, err
	}
	messageCatalog = servingCatalog

	// Job queue, worker, mailer, cache — shared setup.
	jobWorker, jobQueue, appCache, fpcObs, err := setupWorker(conn, cfg, log, pluginApp, metricsRecorder, messageCatalog)
	if err != nil {
		return nil, err
	}
	rateLimitFactory, rateLimitClose, err := resolveRateLimitFactory(cfg, log, metricsRecorder)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil && rateLimitClose != nil {
			rateLimitClose()
		}
	}()
	purgeLanguage = func(ctx context.Context, lang string) {
		// A failed purge is logged; those pages expire with their TTL.
		_ = purgeStorefrontTag(ctx, appCache, fpcObs, log, cacheApp.LanguageTag(lang), "wording.fpc_purged",
			map[string]interface{}{"language": lang})
	}
	if err := integrationApp.RegisterSyncJobEventTriggers(pluginApp, bus, jobQueue, log); err != nil {
		return nil, fmt.Errorf("sync job event triggers: %w", err)
	}

	// Search reindex admin API (PR-1035) — same RunStore/ProductSource
	// implementations setupWorker gives the ReindexHandler that actually
	// processes the queued job; this ReindexService only ever calls
	// Enqueue, so it doesn't need setupWorker's own instance.
	searchIndexRunRepo, err := postgres.NewSearchIndexRunRepo(conn)
	if err != nil {
		return nil, err
	}
	searchProductSource, err := postgres.NewSearchProductSource(conn)
	if err != nil {
		return nil, err
	}
	searchCategorySource, err := postgres.NewSearchCategorySource(conn)
	if err != nil {
		return nil, err
	}
	categoryLock, err := postgres.NewAdvisoryLock(conn)
	if err != nil {
		return nil, err
	}
	reindexService, err := searchApp.NewReindexService(searchIndexRunRepo, searchProductSource, jobQueue, log, cfg.Search.ReindexFullScanThreshold)
	if err != nil {
		return nil, err
	}
	// PR-1049: wire the ERP stock syncer's batched reindex trigger now
	// that reindexService exists — wireIntegrationStockSyncer ran earlier,
	// before registry.InitAll (plugins consume the syncer during their own
	// Init), well before reindexService's own dependencies (jobQueue) are
	// even constructed. See runWorker's own PR-1049 wiring for the same
	// two-step reasoning applied to the standalone worker process.
	stockSyncSvc.SetReindexService(reindexService)
	stockSyncSvc.SetBundleParents(repos.bundleComponentRepo) // PR-1080: bulk ERP stock → parent kit reindex

	// Job admin introspection/retry/cancel (PR-1028/PR-1029) — Postgres-queue-
	// only, same constraint as resolveCache's ExpiredDeleter assertion above:
	// a broker-backed Queue driver has no queryable/updatable job table, so
	// fail startup clearly rather than silently omitting the admin routes.
	jobsReader, ok := jobQueue.(jobs.Reader)
	if !ok {
		return nil, fmt.Errorf("queue driver %q does not support job admin introspection", cfg.Queue.Driver)
	}
	jobsAdminPort, ok := jobQueue.(jobs.Admin)
	if !ok {
		return nil, fmt.Errorf("queue driver %q does not support job admin actions", cfg.Queue.Driver)
	}
	jobsGridPort, ok := jobQueue.(jobs.GridAdmin) // PR-1918g
	if !ok {
		return nil, fmt.Errorf("queue driver %q does not support the jobs grid", cfg.Queue.Driver)
	}
	jobsService, err := jobsApp.NewService(jobsReader, jobsAdminPort)
	if err != nil {
		return nil, fmt.Errorf("jobs service: %w", err)
	}
	jobsService.WithGrid(jobsGridPort)

	// Scheduler admin (PR-1030) — always Postgres-backed (List/SetEnabled
	// work regardless of which process registered/runs the scheduler; see
	// domainscheduler.Catalog's doc comment for why). Trigger additionally
	// needs a live embedded scheduler, attached via SetLocalTrigger from
	// runServe's embedScheduler wiring in main.go when applicable — nil
	// here in a process with no embedded scheduler (production default),
	// where Trigger correctly returns a conflict rather than silently
	// no-op'ing.
	schedulerStore, err := postgres.NewSchedulerStore(conn)
	if err != nil {
		return nil, fmt.Errorf("scheduler store: %w", err)
	}
	schedulerService, err := schedulerApp.NewService(schedulerStore)
	if err != nil {
		return nil, fmt.Errorf("scheduler service: %w", err)
	}

	// Email notifications (needs jobQueue from setupWorker).
	mailTemplates := mail.NewTemplates()
	mailTemplates.SetMessages(messageCatalog) // PR-2237: t / tn in emails
	notification.RegisterTemplates(mailTemplates)
	backinstock.RegisterTemplates(mailTemplates) // PR-1984
	emailLayout, err := loadFileEmailTemplates(mailTemplates, defaultEmailTemplatesDir, log)
	if err != nil {
		return nil, fmt.Errorf("email templates: %w", err)
	}
	mailer, err := resolveMailer(pluginApp, cfg)
	if err != nil {
		return nil, fmt.Errorf("mailer: %w", err)
	}

	invoicePDFRenderer := invoicepdf.NewRenderer(invoicepdf.WithMessages(messageCatalog)) // PR-2237b
	voucherPDFRenderer := voucherpdf.NewRenderer()

	storeIdentitySvc := storeidentity.NewService(
		repos.storeIdentityRepo,
		repos.storeRepo,
		pluginApp.TaxIdentifierTypes(),
	).WithWarn(func(msg string, fields map[string]interface{}) {
		log.Warn(msg, fields)
	})
	// Media storage (resolve + bind so BoundMediaStorage matches this instance).
	mediaStorage, err := resolveAndBindMediaStorage(pluginApp, cfg)
	if err != nil {
		return nil, err
	}
	invoicePDFReadable, _ := mediaStorage.(media.ReadableStorage)

	notifOpts := []notification.Option{
		notification.WithStoreURL(cfg.Server.PublicBaseURL),
		notification.WithResetBaseURL(cfg.Server.PublicBaseURL + "/auth/reset-password"),
		notification.WithInvoices(repos.invoiceRepo),
		notification.WithPDFRenderer(invoicePDFRenderer),
		notification.WithEmailDedupe(repos.notificationDedupeRepo),
		notification.WithOrderExtensions(extensionApp.AsValueAPI(extensionValueService)),
		notification.WithOrderLineHooks(hookRegistry),
		notification.WithVouchers(repos.voucherRepo),
		notification.WithVoucherPDF(voucherPDFRenderer),
		notification.WithStoreIdentity(storeIdentitySvc, repos.storeRepo),
		notification.WithConfig(repos.configRepo),
		notification.WithLayout(emailLayout),
		notification.WithEmailTemplateOverrides(mail.RepoOverrideSource{Repo: repos.emailTemplateRepo}),
		notification.WithStoreLanguageLookup(func(ctx context.Context) (string, error) {
			st, err := repos.storeRepo.FindDefault(ctx)
			if err != nil {
				return "", err
			}
			if st == nil {
				return "", nil
			}
			return translation.PrimaryLanguage(st.Language), nil
		}),
	}
	if invoicePDFReadable != nil {
		notifOpts = append(notifOpts, notification.WithInvoicePDFStorage(invoicePDFReadable))
	}
	notifSvc := notification.New(mailTemplates, repos.customerRepo, repos.orderRepo, jobQueue, log, notifOpts...)

	menuResolver := cmsApp.NewMenuResolver(repos.categoryRepo, repos.pageRepo)

	// visibilityOpts is the shared VisibilityOptions for every AutoBasis
	// caller (public gate, admin GUI, cart/checkout, search index).
	visibilityOpts := catalogVisibilityOptions(cfg)

	// Axis gates stay off until catalog.visibility.enforce (default false).
	var visibilityFacts catalog.VisibilityFactsSource
	var visibilityFactsRepo *postgres.VisibilityFactsRepo
	if cfg.Catalog.Visibility.Enforce {
		factsRepo, err := postgres.NewVisibilityFactsRepo(conn)
		if err != nil {
			return nil, fmt.Errorf("visibility facts: %w", err)
		}
		visibilityFactsRepo = factsRepo
		visibilityFacts = factsRepo
		log.Info("catalog.visibility.enforce_enabled", nil)
	}

	// Admin visibility facts (PR-1059): informational (the "why hidden"
	// explanation on the product edit form), not a gate — wired unconditionally
	// so merchants can audit modes before enabling enforce. Reuse the repo
	// above when enforce already created one; otherwise construct a second
	// instance (same underlying SQL, different method called per caller).
	adminVisibilityFacts := visibilityFactsRepo
	if adminVisibilityFacts == nil {
		factsRepo, err := postgres.NewVisibilityFactsRepo(conn)
		if err != nil {
			return nil, fmt.Errorf("admin visibility facts: %w", err)
		}
		adminVisibilityFacts = factsRepo
	}
	// Index-time visibility for search reindex (PR-1079): always resolve
	// axes when a facts repo exists, even if enforce is off, so denormalized
	// search fields stay accurate. Zero VisibilityOptions matches storefront.
	searchProductSource.WithVisibility(adminVisibilityFacts, visibilityOpts)
	blockResolver := cmsApp.NewBlockResolver(repos.productRepo)
	blockResolver.WithZeroStockHide(repos.productStockSettingsRepo) // PR-1983
	if visibilityFacts != nil {
		blockResolver = blockResolver.WithVisibilityFacts(visibilityFacts)
	}

	contentTranslator := translation.NewContentTranslator(repos.contentTranslationRepo, log)

	// Providers.
	shippingReg, err := resolveShippingRegistry(pluginApp, repos.zoneRepo)
	if err != nil {
		return nil, err
	}

	payRegistry, err := resolvePaymentRegistry(pluginApp)
	if err != nil {
		return nil, err
	}

	rawMethodSettings, err := postgres.NewCheckoutMethodSettingsRepo(conn)
	if err != nil {
		return nil, err
	}
	methodSettings, err := checkoutmethod.NewConditionalSchemaRepository(rawMethodSettings, func(kind checkoutmethod.Kind, code string) checkoutmethod.Schema {
		switch kind {
		case checkoutmethod.KindShipping:
			schema, _ := shippingReg.Schema(shipping.ShippingMethod(code))
			return schema
		case checkoutmethod.KindPayment:
			schema, _ := payRegistry.Schema(payment.PaymentMethod(code))
			return schema
		default:
			return checkoutmethod.Schema{}
		}
	}, func(ctx context.Context, kind checkoutmethod.Kind, code string, err error) {
		logger.WithContext(log, ctx).Warn("checkout_method.invalid_schema", map[string]interface{}{"kind": kind, "code": code, "error": err.Error()})
	})
	if err != nil {
		return nil, err
	}
	methodAvailability := checkoutMethodApp.NewAvailability(shippingReg, methodSettings, repos.zoneRepo).WithPayments(payRegistry).WithLogger(log)
	notifSvc.SetManualPaymentInstructions(repos.paymentRepo, methodAvailability.ManualInstructions)

	// Dev-only: log password reset tokens when explicitly opted in.
	// Requires SHOPANDA_DEV_MODE and SHOPANDA_DEV_LOG_RESET_TOKENS both truthy.
	if config.ShouldLogPasswordResetTokens() {
		bus.On(customer.EventPasswordResetRequested, func(_ context.Context, evt event.Event) error {
			if data, ok := evt.Data.(customer.PasswordResetRequestedData); ok {
				log.Info("dev.password_reset.token", map[string]interface{}{
					"customer_id": data.CustomerID,
					"token":       data.Token,
				})
			}
			return nil
		})
	}

	// Wire order.paid → email notification.
	bus.OnAsync(order.EventOrderPaid, notifSvc.HandleOrderPaid)

	// Wire password reset → email notification.
	bus.OnAsync(customer.EventPasswordResetRequested, notifSvc.HandlePasswordReset)
	bus.OnAsync(customer.EventEmailVerificationRequested, notifSvc.HandleEmailVerification)

	// Wire storefront security verification → email notification.
	bus.OnAsync(customer.EventSecurityVerificationRequested, notifSvc.HandleSecurityVerification)

	// Wire account email change → verification link (new address) + notice (old address).
	bus.OnAsync(customer.EventEmailChangeRequested, notifSvc.HandleEmailChangeRequested)
	bus.OnAsync(customer.EventEmailChangeNotified, notifSvc.HandleEmailChangeNotified)

	// Wire shipment.shipped → email notification.
	bus.OnAsync(shipping.EventShipmentShipped, notifSvc.HandleShipmentShipped)

	// Wire invoice.created → email notification with PDF attachment.
	bus.OnAsync(invoice.EventInvoiceCreated, notifSvc.HandleInvoiceCreated)
	bus.OnAsync(domainvoucher.EventVoucherIssued, notifSvc.HandleVoucherIssued)

	// Wire catalog events → URL rewrites.
	rewriteSub := rewrite.NewSubscriber(repos.rewriteRepo, log)
	rewriteSub.Register(bus)

	// Wire product/price changes → cache invalidation.
	cacheInvalidation := cacheApp.NewInvalidationSubscriber(appCache, log).
		WithBundleParents(repos.bundleComponentRepo) // PR-1080: leaf → parent kit product-cache
	cacheInvalidation.Register(bus)

	// Wire product/price/stock/category/CMS changes → full-page cache tag purge (PR-1046).
	// Reuse setupWorker's FPCObserver so reindex listing invalidation, this
	// bus subscriber, storefront, and admin stats share one process mirror (PR-1047).
	fpcInvalidation := cacheApp.NewFPCInvalidationSubscriber(appCache, log).
		WithObserver(fpcObs).
		WithVisibilityListingPurge(cfg.Catalog.Visibility.Enforce).
		// PR-1983: stock changes of "hide at zero stock" products purge listings.
		WithZeroStockListingPurge(inventoryApp.NewStockRules(repos.configRepo, repos.productStockSettingsRepo).HidesAtZeroStock).
		WithBundleParents(repos.bundleComponentRepo). // PR-1080: leaf → parent kit PDP purge
		WithMenus(repos.menuRepo)
	fpcInvalidation.Register(bus)

	// Wire product/price/stock/category-assignment/variant changes → search index
	// updates (PR-1036 / PR-1080), queued and debounced via reindexService.Trigger —
	// replaces the previous inline bus.OnAsync(catalog.EventProduct*, ...)
	// handlers that called searchEngine.IndexProduct directly: those bypassed
	// the job queue entirely (no retry, no search_index_runs record), and ran
	// once per event with no debouncing. See PR-1036.md's "Design decisions"
	// for why this replacement, not an addition alongside the old handlers.
	indexUpdateSubscriber := searchApp.NewIndexUpdateSubscriber(reindexService, searchEngine, searchCategorySource, categoryLock, log).
		WithBundleParents(repos.bundleComponentRepo) // PR-1080: leaf product/stock/price/variant → parent bundle reindex
	indexUpdateSubscriber.Register(bus)

	// Base URL for SEO (sitemap, canonical, robots).
	// Normalized at config load time (scheme defaulted, trailing slash stripped).
	baseURL := cfg.Server.PublicBaseURL

	// Composition pipelines (core SEO steps + plugin steps).
	bundleService := catalogApp.NewBundleService(repos.productRepo, repos.bundleComponentRepo, conn)
	groupedService := catalogApp.NewGroupedService(repos.productRepo, repos.groupedMemberRepo, conn)
	configurableOptionService := catalogApp.NewConfigurableOptionService(repos.productRepo, repos.configurableOptionRepo, repos.configurableVariantBindingRepo, conn)
	configurableBindingService := catalogApp.NewConfigurableVariantBindingService(
		repos.productRepo, repos.variantRepo, repos.configurableOptionRepo, repos.configurableVariantBindingRepo, conn,
	)
	linkedEligibilityService := catalogApp.NewLinkedEligibilityService(
		repos.productRepo, repos.categoryRepo, repos.linkedEligibilityRepo, conn,
	)
	// DownloadableFileService + admin grant HTTP (PR-1078). Sell path and
	// media.Delete also use the repo via WithDownloadableFiles /
	// WithAssetAttachments.
	downloadableFileService := catalogApp.NewDownloadableFileService(
		repos.productRepo, repos.downloadableFileRepo, repos.assetRepo, conn,
	).WithGrantRetarget(func(ctx context.Context, tx *sql.Tx, oldAssetID, newAssetID string) (catalogApp.GrantRetargetOutcome, error) {
		bound := repos.downloadGrantRepo.WithTx(tx)
		rt, ok := bound.(interface {
			RetargetAsset(context.Context, string, string) (int, []domaindownload.DownloadGrant, error)
		})
		if !ok {
			return catalogApp.GrantRetargetOutcome{}, fmt.Errorf("download grant repo does not support asset retarget")
		}
		moved, revoked, err := rt.RetargetAsset(ctx, oldAssetID, newAssetID)
		if err != nil {
			return catalogApp.GrantRetargetOutcome{}, err
		}
		out := make([]catalogApp.GrantConflictRevoked, 0, len(revoked))
		for _, g := range revoked {
			out = append(out, catalogApp.GrantConflictRevoked{
				ID: g.ID, OrderItemID: g.OrderItemID, CustomerID: g.CustomerID, AssetID: g.AssetID,
			})
		}
		return catalogApp.GrantRetargetOutcome{Moved: moved, Revoked: out}, nil
	}).WithGrantConflictRevokeNotifier(func(ctx context.Context, revoked []catalogApp.GrantConflictRevoked) {
		for _, g := range revoked {
			_ = bus.Publish(ctx, event.New(domaindownload.EventDownloadGrantRevoked, "catalog.downloadable_file", domaindownload.GrantRevokedData{
				GrantID: g.ID, OrderItemID: g.OrderItemID, CustomerID: g.CustomerID, AssetID: g.AssetID,
				Reason: "replace_asset_conflict",
			}))
		}
	})
	downloadGrantService := downloadApp.NewService(repos.downloadGrantRepo, bus).
		WithSettings(repos.downloadableGrantSettingsRepo).
		WithSettingsProduct(repos.productRepo).
		WithTxStarter(conn).
		WithProductExists(downloadApp.ProductExistsFunc(func(ctx context.Context, productID string) (bool, error) {
			p, err := repos.productRepo.FindByID(ctx, productID)
			if err != nil {
				return false, err
			}
			return p != nil, nil
		}))
	downloadGrantExpiry, err := time.ParseDuration(cfg.Catalog.Downloadable.DefaultExpiry)
	if err != nil {
		return nil, fmt.Errorf("wire services: catalog.downloadable.default_expiry: %w", err)
	}
	downloadGrantIssuer := downloadApp.NewIssuer(
		repos.orderRepo,
		repos.variantRepo,
		repos.productRepo,
		repos.downloadableFileRepo,
		repos.downloadableGrantSettingsRepo,
		downloadGrantService,
		domaindownload.Defaults{
			Expiry:        downloadGrantExpiry,
			DownloadLimit: cfg.Catalog.Downloadable.DefaultDownloadLimit,
		},
		log,
	).WithPayments(repos.paymentRepo).
		WithBundleComponents(repos.bundleComponentRepo).
		WithTxStarter(conn)
	// Wire order.paid → DownloadGrant issuance (PR-1075). Delivery is PR-1077.
	// order.paid is published from sync payment success, $0 payment_skipped,
	// payment.completed webhooks, and admin/integration ApplyStatus(paid).
	bus.OnAsync(order.EventOrderPaid, downloadGrantIssuer.HandleOrderPaid)

	voucherService := voucherApp.NewService(repos.voucherRepo, bus, log).
		WithSettings(repos.voucherSettingsRepo).
		WithRedemptions(repos.voucherRedemptionRepo).
		WithTxStarter(conn)
	voucherIssuer := voucherApp.NewIssuer(
		repos.orderRepo,
		repos.variantRepo,
		repos.productRepo,
		repos.voucherSettingsRepo,
		voucherService,
		log,
	).WithPayments(repos.paymentRepo).
		WithTxStarter(conn)
	bus.OnAsync(order.EventOrderPaid, voucherIssuer.HandleOrderPaid)

	// PR-1925 (F27, D5): a full refund outside the returns flow (admin
	// refund, Stripe charge.refunded) revokes the order's download grants
	// and voids its unused vouchers. Async like the order.paid handlers so
	// an error never reaches the refund response; idempotent, so a repeated
	// payment.refunded changes nothing.
	fullRefundRevoker := refundApp.NewRevokeOnFullRefund(
		repos.paymentRepo,
		repos.orderRepo,
		downloadGrantService,
		voucherService,
		conn,
		bus,
		log,
	)
	bus.OnAsync(payment.EventPaymentRefunded, fullRefundRevoker.HandlePaymentRefunded)

	productAssignmentService := assignmentApp.NewService(repos.productAssignmentRepo)
	assignmentFlow := assignmentApp.NewFlow(
		productAssignmentService,
		repos.productAssignmentRepo,
		linkedEligibilityService,
		repos.orderRepo,
		repos.variantRepo,
		repos.paymentRepo,
	).WithLinkedLeaves(repos.productRepo, repos.bundleComponentRepo)
	reviewService := reviewsApp.NewService(repos.reviewRepo, repos.productRepo)
	// PR-1982: shop + product stock rules (backorders).
	stockRules := inventoryApp.NewStockRules(repos.configRepo, repos.productStockSettingsRepo).
		WithBus(bus).
		WithAfterShopSave(func(ctx context.Context) {
			if appCache == nil {
				return
			}
			n, err := cacheApp.DeleteTagRetry(ctx, appCache, cacheApp.StockRulesTag())
			if err != nil {
				log.Error("stock_rules.fpc_purge_failed", err, nil)
				return
			}
			if n > 0 && fpcObs != nil {
				fpcObs.Purge(metrics.FPCPurgeTagInvalidation, n)
			}
		})
	catalogOffers := composition.OfferSources{
		Variants:   repos.variantRepo,
		Prices:     repos.priceRepo,
		Stock:      repos.stockRepo,
		Stocks:     repos.stockRepo,
		Products:   repos.productRepo,
		Components: repos.bundleComponentRepo,
		Log:        log,
		Backorders: stockRules,
	}
	if err := catalogOffers.Validate(); err != nil {
		return nil, err
	}
	pdp := composition.NewPipeline[composition.ProductContext]()
	pdp.AddStep(composition.ProductMetaStep{})
	pdp.AddStep(composition.NewProductOfferStep(catalogOffers))
	pdp.AddStep(composition.NewJSONLDProductStep())
	pdp.AddStep(composition.NewCanonicalURLStep(baseURL))
	pdp.AddStep(composition.NewPriceIndicationStep(repos.variantRepo, repos.priceRepo, repos.priceHistoryRepo, repos.configRepo))
	pdp.AddStep(composition.NewWeeeStep(repos.configRepo))
	pdp.AddStep(composition.NewGpsrStep(repos.configRepo))
	pdp.AddStep(composition.NewReviewsStep(reviewService))
	plp := composition.NewPipeline[composition.ListingContext]()
	plp.AddStep(composition.ListingMetaStep{})
	plp.AddStep(composition.NewListingCanonicalURLStep(baseURL))
	plp.AddStep(composition.NewListingOfferStep(catalogOffers))
	plp.AddStep(composition.NewListingPriceIndicationStep(repos.variantRepo, repos.priceRepo, repos.priceHistoryRepo, repos.configRepo))
	for _, s := range pluginApp.CompositionSteps("pdp") {
		if v, ok := s.(composition.Step[composition.ProductContext]); ok {
			pdp.AddStep(v)
		} else {
			log.Error("plugin.step.invalid_type", fmt.Errorf("expected composition.Step[ProductContext], got %T", s), map[string]interface{}{
				"pipeline": "pdp",
			})
		}
	}
	for _, s := range pluginApp.CompositionSteps("plp") {
		if v, ok := s.(composition.Step[composition.ListingContext]); ok {
			plp.AddStep(v)
		} else {
			log.Error("plugin.step.invalid_type", fmt.Errorf("expected composition.Step[ListingContext], got %T", s), map[string]interface{}{
				"pipeline": "plp",
			})
		}
	}

	// Pricing pipeline (core + positioned plugin steps).
	taxCalculator, err := resolveTaxCalculator(pluginApp, repos.taxRateRepo)
	if err != nil {
		return nil, fmt.Errorf("tax calculator: %w", err)
	}
	unitPrices := appPricing.UnitPriceSources{
		Prices:     repos.priceRepo,
		Variants:   repos.variantRepo,
		Products:   repos.productRepo,
		Components: repos.bundleComponentRepo,
	}
	if unitPrices.Prices == nil || unitPrices.Variants == nil || unitPrices.Products == nil || unitPrices.Components == nil {
		return nil, fmt.Errorf("pricing: catalog-aware base price requires prices, variants, products, and bundle components")
	}
	promotionFacts := appPricing.NewCatalogFacts(repos.variantRepo, repos.productRepo, repos.productRepo, repos.categoryRepo)
	promotionZone := appPricing.PromotionTimeZone(repos.configRepo)
	corePricingSteps := []pricing.PricingStep{
		appPricing.NewBasePriceStep(unitPrices),
		appPricing.NewCatalogPromotionStep(repos.promotionRepo, repos.couponRepo, promotionEvaluators).WithCatalogFacts(promotionFacts.Load).WithTimeZone(promotionZone),
		appPricing.NewCartPromotionStep(repos.promotionRepo, repos.couponRepo, promotionEvaluators).WithCatalogFacts(promotionFacts.Load).WithTimeZone(promotionZone),
		pricing.NewCartDiscountSplitStep(),
		appPricing.NewTaxStep(taxCalculator),
		pricing.NewFinalizeStep(),
	}
	pluginPricingRegs := make([]appPricing.PluginStepRegistration, 0)
	for _, reg := range pluginApp.PricingStepRegistrations() {
		step, ok := reg.Step.(pricing.PricingStep)
		if !ok {
			log.Error("plugin.step.invalid_type", fmt.Errorf("expected pricing.PricingStep, got %T", reg.Step), map[string]interface{}{
				"pipeline": "pricing",
			})
			continue
		}
		pluginPricingRegs = append(pluginPricingRegs, appPricing.PluginStepRegistration{
			Step:     step,
			Position: reg.Position,
		})
	}
	pricingSteps, err := appPricing.MergePluginSteps(corePricingSteps, pluginPricingRegs)
	if err != nil {
		return nil, fmt.Errorf("pricing pipeline: %w", err)
	}
	pricingPipeline := pricing.NewPipeline(pricingSteps...)

	// Application services.
	cartService := cartApp.NewService(repos.cartRepo, repos.priceRepo, repos.promotionRepo, repos.couponRepo, repos.variantRepo, repos.productRepo, repos.bundleComponentRepo, repos.stockRepo, pricingPipeline, log, bus, extensionValueService, hookRegistry).
		WithVisibilityFacts(visibilityFacts, visibilityOpts).
		WithAssignmentFlow(assignmentFlow).
		WithDownloadableFiles(repos.downloadableFileRepo).
		WithBackorders(stockRules).
		WithTaxConfig(repos.configRepo)
	if err := pluginApp.BindCartPort(pluginsdk.NewCartPort(cartService)); err != nil {
		return nil, err
	}
	storeCreditService := storecreditApp.NewService(repos.storeCreditRepo, repos.customerRepo).
		WithMaxIssueAmount(cfg.StoreCredit.MaxIssueAmount)

	// Checkout workflow.
	validateCartStep := checkoutApp.NewValidateCartStep(repos.variantRepo, repos.productRepo, repos.bundleComponentRepo, repos.stockRepo).
		WithVisibilityFacts(visibilityFacts, visibilityOpts).
		WithAssignmentFlow(assignmentFlow).
		WithDownloadableFiles(repos.downloadableFileRepo).
		WithBackorders(stockRules).
		WithTaxConfig(repos.configRepo)
	recalculatePricingStep := checkoutApp.NewRecalculatePricingStep(pricingPipeline)
	// PR-1913: price shipping + VAT before create_order so the order charges it.
	quoteShippingStep := checkoutApp.NewQuoteShippingStep(methodAvailability)
	reserveInventoryStep := checkoutApp.NewReserveInventoryStep(repos.reservationRepo, repos.productRepo, repos.variantRepo, repos.bundleComponentRepo,
		checkoutApp.WithStockEventPublishing(bus), checkoutApp.WithLogger(log), checkoutApp.WithBackorders(stockRules))
	createOrderStep := checkoutApp.NewCreateOrderStep(repos.orderRepo, repos.variantRepo, storeCreditService, extensionValueService, repos.productRepo, repos.bundleComponentRepo, repos.priceRepo).
		WithReservations(repos.reservationRepo).
		WithOrderReservations(repos.reservationRepo).
		WithStockEventPublishing(bus, log).
		WithAssignmentFlow(assignmentFlow, conn).
		WithCouponUsage(repos.couponRepo, conn).
		WithVoucherSettings(repos.voucherSettingsRepo).
		WithBackorders(stockRules)
	selectShippingStep := checkoutApp.NewSelectShippingStep(shippingReg, repos.shippingRepo)
	// Settled money marks the order paid (pending/confirmed → paid) and
	// publishes order.paid; shared by checkout and payment webhooks.
	paymentSettler := orderApp.NewPaymentSettler(repos.orderRepo, repos.orderRepo, bus, log)
	initiatePaymentStep := checkoutApp.NewCheckedInitiatePaymentStep(repos.paymentRepo).
		WithAssignmentFlow(assignmentFlow).
		WithEventBus(bus).
		WithPaymentSettler(paymentSettler).
		WithLogger(log)
	checkoutSteps := []checkoutApp.Step{
		validateCartStep,
		recalculatePricingStep,
		checkoutApp.NewCheckPaymentMethodStep(methodAvailability),
		quoteShippingStep,
		reserveInventoryStep,
		createOrderStep,
		selectShippingStep,
		initiatePaymentStep,
	}
	pluginCheckoutRegs := make([]checkoutApp.PluginStepRegistration, 0)
	for _, reg := range pluginApp.CheckoutStepRegistrations() {
		step, ok := reg.Step.(checkoutApp.Step)
		if !ok {
			log.Error("plugin.step.invalid_type", fmt.Errorf("expected checkout.Step, got %T", reg.Step), map[string]interface{}{
				"pipeline": "checkout",
			})
			continue
		}
		if mode, anchor, err := checkoutApp.ParseStepPosition(reg.Position); err == nil && mode == checkoutApp.StepPositionBefore && anchor == "quote_shipping" {
			log.Info("plugin.checkout_step.position_remapped", map[string]interface{}{
				"step": step.Name(), "original_position": reg.Position, "effective_position": "before:check_payment_method",
			})
		}
		pluginCheckoutRegs = append(pluginCheckoutRegs, checkoutApp.PluginStepRegistration{
			Step:     step,
			Position: reg.Position,
		})
	}
	checkoutSteps, err = checkoutApp.MergePluginSteps(checkoutSteps, pluginCheckoutRegs)
	if err != nil {
		return nil, fmt.Errorf("checkout workflow: %w", err)
	}
	checkoutWorkflow := checkoutApp.NewWorkflow(checkoutSteps, bus, log).
		WithMetrics(metricsRecorder).
		WithUnpaidOrderCompensation(repos.orderRepo, assignmentFlow, repos.paymentRepo, storeCreditService)
	checkoutApp.RegisterPaymentFailedCompensation(bus, repos.orderRepo, storeCreditService, assignmentFlow, log)
	// PR-1904: order.paid confirms the order's reservations; order.failed
	// releases them and restores stock. Async so a handler error never
	// reaches PublishPaid / PublishFailed callers. The expiry sweep confirms
	// an expired hold of a paid order if order.paid was missed. Only this
	// runtime publishes order.paid / order.failed (checkout, webhooks, admin,
	// integration status updates); the standalone worker does not.
	orderReservationHandler := inventoryApp.NewOrderReservationHandler(repos.reservationRepo, log)
	orderReservationHandler.SetEventPublishing(repos.variantRepo, bus)
	bus.OnAsync(order.EventOrderPaid, orderReservationHandler.HandleOrderPaid)
	bus.OnAsync(order.EventOrderFailed, orderReservationHandler.HandleOrderFailed)
	// PR-1912: create_order counts one coupon use with the order; order.failed
	// gives it back once (idempotent in the repository).
	couponUseReleaser := checkoutApp.NewCouponUseReleaser(repos.couponRepo, log)
	bus.OnAsync(order.EventOrderFailed, couponUseReleaser.HandleOrderFailed)
	checkoutService := checkoutApp.NewService(repos.cartRepo, repos.cartRepo, checkoutWorkflow, log).
		WithPricingPreview(recalculatePricingStep, cartService.ResolvePricingTaxClasses).
		WithShippingZones(repos.zoneRepo).
		WithTaxConfig(repos.configRepo)
	checkoutHandler := storefront.NewCheckoutHandler(checkoutService, extensionApp.AsValueAPI(extensionValueService))

	// JWT.
	jwtTTL, err := time.ParseDuration(cfg.Auth.JWTTTL)
	if err != nil {
		return nil, fmt.Errorf("invalid auth.jwt_ttl: %w", err)
	}
	jwtKey, err := jwt.ParseSecret(cfg.Auth.JWTSecret)
	if err != nil {
		return nil, fmt.Errorf("jwt secret: %w", err)
	}
	jwtIssuer, err := jwt.NewIssuerFromKey(jwtKey, jwtTTL)
	if err != nil {
		return nil, fmt.Errorf("jwt issuer: %w", err)
	}
	tokenParser := authApp.NewValidatingTokenParser(jwtIssuer, repos.customerRepo, 30*time.Second)

	authService := authApp.NewService(repos.customerRepo, repos.resetTokenRepo, jwtIssuer, bus, log, time.Hour)
	if cfg.Auth.Lockout.Enabled {
		lockoutWindow, err := time.ParseDuration(cfg.Auth.Lockout.Window)
		if err != nil {
			return nil, fmt.Errorf("invalid auth.lockout.window: %w", err)
		}
		attemptStore, err := authApp.NewAttemptStore(cfg.Auth.Lockout.Store, appCache, log)
		if err != nil {
			return nil, fmt.Errorf("auth lockout store: %w", err)
		}
		if cfg.Auth.Lockout.Store == "memory" {
			log.Warn("auth.lockout.store_memory", map[string]interface{}{
				"message": "auth.lockout.store=memory is single-instance only; use store=cache for multi-instance",
			})
		}
		authService.SetLockout(authApp.LockoutSettings{
			Enabled:     true,
			MaxFailures: cfg.Auth.Lockout.MaxFailures,
			Window:      lockoutWindow,
		}, attemptStore)
	}
	// Same trimmed key material as jwt issuer (64-hex kept as ASCII, not decoded).
	jwtSecretStr := string(jwtKey)
	mfaService := mfaApp.NewService(repos.mfaRepo, repos.customerRepo, repos.configRepo, jwtSecretStr, cfg.Auth.MFAEnabled)
	if cfg.Auth.MFAEnabled {
		authService.SetMFAClient(mfaService)
	}

	// Admin schema registry.
	adminRegistry := domainadmin.NewRegistry()
	adminApp.RegisterProductSchemas(adminRegistry)
	adminApp.RegisterPageSchemas(adminRegistry)

	// Visibility axes section (PR-1059): type-agnostic — Types: nil, so it
	// is always visible regardless of product type.
	if err := adminApp.RegisterProductFormSection(adminRegistry, domainadmin.FormSection{
		ID: "visibility", Title: "Visibility", Types: nil,
	}); err != nil {
		return nil, fmt.Errorf("register visibility form section: %w", err)
	}
	if err := adminApp.RegisterProductFormSection(adminRegistry, domainadmin.FormSection{
		ID: "bundle", Title: "Bundle", Types: []string{"bundle"},
	}); err != nil {
		return nil, fmt.Errorf("register bundle form section: %w", err)
	}
	if err := adminApp.RegisterProductFormSection(adminRegistry, domainadmin.FormSection{
		ID: "grouped", Title: "Grouped", Types: []string{"grouped"},
	}); err != nil {
		return nil, fmt.Errorf("register grouped form section: %w", err)
	}
	// Linked eligibility (PR-1073): type-agnostic — any product may declare
	// parent/category rules (eligibility is not a product type).
	if err := adminApp.RegisterProductFormSection(adminRegistry, domainadmin.FormSection{
		ID: "linked", Title: "Linked eligibility", Types: nil,
	}); err != nil {
		return nil, fmt.Errorf("register linked form section: %w", err)
	}
	// Downloadable files + grant settings (PR-1078).
	if err := adminApp.RegisterProductFormSection(adminRegistry, domainadmin.FormSection{
		ID: "downloadable", Title: "Downloadable files", Types: []string{"downloadable"},
	}); err != nil {
		return nil, fmt.Errorf("register downloadable form section: %w", err)
	}

	// Option labels may only use store languages (PR-1948).
	attributeStore := adminApp.NewAttributeStore(repos.configRepo).WithLanguages(wordingSvc)

	discoveryFacetSync := newDiscoveryFacetSyncer(attributeStore, searchEngine)
	if err := discoveryFacetSync.Sync(context.Background()); err != nil {
		return nil, fmt.Errorf("configure search attribute facets: %w", err)
	}

	// Associate permissions with schemas so the schema handler can
	// filter access per role. Fail closed if any wiring is broken.
	for _, sp := range []struct {
		kind string
		name string
		err  error
	}{
		{"form", "product.form", adminRegistry.SetFormPermission("product.form", rbac.ProductsWrite)},
		{"grid", "product.grid", adminRegistry.SetGridPermission("product.grid", rbac.ProductsRead)},
		{"form", "page.form", adminRegistry.SetFormPermission("page.form", rbac.ContentWrite)},
		{"grid", "page.grid", adminRegistry.SetGridPermission("page.grid", rbac.ContentRead)},
	} {
		if sp.err != nil {
			return nil, fmt.Errorf("admin schema permission wiring failed for %s %q: %w", sp.kind, sp.name, sp.err)
		}
	}

	// Shared admin auditor with optional persistent audit log.
	sharedAuditor := adminApp.NewAuditor(log)
	sharedAuditor.SetAuditLogRepository(repos.auditLogRepo)

	// Handlers.
	productHandler := storefront.NewProductHandler(repos.productRepo, pdp, plp, contentTranslator).
		WithVisibilityFacts(visibilityFacts)
	productAdmin := admin.NewProductAdminHandlerWithAuditor(repos.productRepo, bus, sharedAuditor, log).
		WithVisibilityFacts(adminVisibilityFacts, visibilityOpts, cfg.Catalog.Visibility.Enforce).
		WithBundleComponents(repos.bundleComponentRepo).
		WithGroupedMembers(repos.groupedMemberRepo).
		WithDownloadableFiles(repos.downloadableFileRepo).
		WithConfigurableOptions(repos.configurableOptionRepo).
		WithConfigurableVariantBindings(repos.configurableVariantBindingRepo).
		WithGrantSettings(repos.downloadableGrantSettingsRepo).
		WithVariantPrices(repos.variantRepo, repos.priceRepo).
		WithVariantStock(repos.stockRepo).
		WithVariantSKUs(repos.variantRepo).
		WithProductCounter(repos.productRepo).
		WithAttributeGroups(attributeStore).
		WithTxStarter(conn)
	productBatchAttributesAdmin := admin.NewProductBatchAttributesHandler(
		adminApp.NewProductAttributeBatch(attributeStore, repos.productRepo).WithGroups(attributeStore), bus, sharedAuditor)
	productCompositionAdmin := admin.NewProductCompositionAdminHandler(repos.productRepo, bundleService, groupedService, sharedAuditor)
	productCompositionAdmin.WithConfigurableOptions(configurableOptionService)
	productCompositionAdmin.WithConfigurableVariantBindings(configurableBindingService)
	productCompositionAdmin.SetBus(bus) // PR-1080: bundle component add/remove → search reindex
	linkedEligibilityAdmin := admin.NewLinkedEligibilityAdminHandler(repos.productRepo, repos.categoryRepo, linkedEligibilityService, sharedAuditor)
	productRelations := catalogApp.NewProductRelations(repos.productRelationRepo, repos.productRepo, repos.configRepo).WithVisibility(visibilityFacts, visibilityOpts)
	productRelationsAdmin := admin.NewProductRelationsAdminHandler(productRelations, repos.productRepo, bus, sharedAuditor)
	downloadableFileAdmin := admin.NewDownloadableFileAdminHandler(downloadableFileService, downloadGrantService, repos.assetRepo, sharedAuditor)
	downloadableFileAdmin.SetProducts(repos.productRepo) // PR-1080: enrich ProductUpdatedData like composition
	downloadableFileAdmin.SetBus(bus)                    // PR-1080: downloadable file attach/remove → search reindex
	downloadGrantAdmin := admin.NewDownloadGrantAdminHandler(downloadGrantService, repos.orderRepo, sharedAuditor)
	voucherAdmin := admin.NewVoucherAdminHandler(voucherService, sharedAuditor).
		WithPDFRenderer(voucherPDFRenderer).
		WithIssuer(voucherIssuer).
		WithEmailResender(notifSvc).
		WithGrid(repos.voucherRepo)
	voucherSettingsAdmin := admin.NewVoucherSettingsAdminHandler(voucherService, repos.productRepo, sharedAuditor)
	productTranslationAdmin := admin.NewProductTranslationAdminHandler(repos.productRepo, repos.contentTranslationRepo, sharedAuditor, log)
	productPriceAdmin := admin.NewProductPriceAdminHandler(repos.productRepo, repos.variantRepo, repos.priceRepo, sharedAuditor, log)
	productPriceAdmin.SetBus(bus) // PR-1036: price edits → search index update
	productPriceAdmin.WithTxStarter(conn)
	productPriceAdmin.WithHistory(repos.priceHistoryRepo) // catalog price change → price_history (same as CSV import)
	priceCurrencyAdmin := admin.NewPriceCurrencyAdminHandler(repos.storeRepo, repos.priceCurrencyRepo, sharedAuditor)
	priceCurrencyAdmin.SetBus(bus) // PR-1972: moved rows → search index / cache update
	// PR-1972b: Bulk Prices grid (one read per page, one batch save).
	priceGridAdmin := admin.NewPriceGridAdminHandler(repos.priceGridRepo, adminApp.NewPriceBatch(repos.priceGridRepo), sharedAuditor, bus)
	variantHandler := storefront.NewVariantHandler(repos.productRepo, repos.variantRepo, bus).
		WithVisibilityFacts(visibilityFacts).
		WithOffers(catalogOffers)
	cartHandler := storefront.NewCartHandler(cartService, extensionApp.AsValueAPI(extensionValueService))
	orderHandler := storefront.NewOrderHandler(repos.orderRepo, extensionApp.AsValueAPI(extensionValueService)).WithLog(log)
	orderAdmin := admin.NewOrderAdminHandlerWithAuditor(repos.orderRepo, sharedAuditor, extensionApp.AsValueAPI(extensionValueService)).
		WithEventBus(bus).
		WithShipmentStatusService(shipmentStatusService).
		WithGrid(repos.orderRepo)
	invoiceAdmin := admin.NewInvoiceAdminHandler(repos.invoiceRepo, repos.orderRepo, invoicePDFRenderer, mediaStorage).
		WithLog(log)
	invoiceSvc := invoiceapp.NewService(repos.orderRepo, repos.invoiceRepo, invoicePDFRenderer, mediaStorage, bus, log).
		WithSellerLoader(storeIdentitySvc).
		WithDefaultStoreLookup(repos.storeRepo.FindDefault).
		WithRegionalConfig(repos.configRepo)
	// Seal seller_snapshot + store PDF on order.paid; invoice.created → email attachment.
	bus.OnAsync(order.EventOrderPaid, invoiceSvc.HandleOrderPaid)

	statsAdmin := admin.NewStatsAdminHandler(repos.statsRepo).WithRegionalConfig(repos.configRepo)
	authHandler := storefront.NewAuthHandler(authService, cfg.RateLimit.TrustedProxies...)
	adminMFAHandler := admin.NewAdminMFAHandler(mfaService)
	var verifierOpts []webhook.Option
	if cfg.Webhooks.AllowUnsignedManual {
		verifierOpts = append(verifierOpts, webhook.AllowUnsignedManual())
		log.Warn("payment.webhook.unsigned_manual_allowed", map[string]interface{}{
			"message": "webhooks.allow_unsigned_manual is on: unsigned manual payment webhooks are accepted",
		})
	}
	webhookVerifier := webhook.NewHMACVerifier(cfg.Webhooks.Secrets, verifierOpts...)
	// PR-1920: a success for a failed payment revives the failed order
	// (stock, store credit, coupon taken back in one transaction) or
	// refunds the payment through the provider.
	lateRevivals, err := postgres.NewLatePaymentRepo(conn)
	if err != nil {
		return nil, fmt.Errorf("late payment repo: %w", err)
	}
	latePayment := checkoutApp.NewLatePayment(repos.paymentRepo, repos.orderRepo, lateRevivals, paymentSettler, payRegistry.Refunder, bus, log)
	// Plugin payments (CapPayments) settle through the same service as the webhooks.
	// Bound here, late like the cart, then the plugin Needs are asserted.
	paymentSettle := paymentsettle.New(repos.paymentRepo, bus).WithPaymentSettler(paymentSettler).WithLatePayment(latePayment)
	if err := pluginApp.BindPaymentsPort(pluginsdk.NewPaymentsBackend(paymentSettle, log)); err != nil {
		return nil, err
	}
	pendingPaymentExpiry := paymentsettle.NewPendingExpiry(repos.paymentRepo, paymentSettle, pluginApp.PluginPaymentMethods, log)
	if err := assertServeNeedsMet(pluginApp); err != nil {
		return nil, err
	}
	paymentWebhook := shophttp.NewPaymentWebhookHandler(repos.paymentRepo, bus, webhookVerifier).
		WithPaymentSettler(paymentSettler).
		WithLatePayment(latePayment)

	// Stripe-specific webhook handler: verifies Stripe-Signature and parses
	// Stripe event types (payment_intent.succeeded / payment_failed).
	// The webhook secret is sourced exclusively from the
	// SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET environment variable.
	var stripeWebhook *shophttp.StripeWebhookHandler
	webhookSecret, err := stripeWebhookSecret(cfg.Payment.Stripe.Enabled, os.Getenv)
	if err != nil {
		return nil, err
	}
	if webhookSecret == "" && cfg.Payment.Stripe.WebhookSecret != "" {
		log.Warn("payment.stripe.webhook_secret_ignored", map[string]interface{}{
			"message": "Stripe webhook_secret in YAML is ignored; set SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET env var",
		})
	}
	if webhookSecret != "" {
		stripeWebhook = shophttp.NewStripeWebhookHandler(repos.paymentRepo, bus, webhookSecret).
			WithPaymentSettler(paymentSettler).
			WithLatePayment(latePayment)
		_, canRefundStripe := payRegistry.Refunder(payment.MethodStripe)
		log.Info("payment.stripe.webhook_handler_enabled", map[string]interface{}{
			"reason":                     "signing_secret_configured",
			"checkout_enabled":           cfg.Payment.Stripe.Enabled,
			"refund_provider_registered": canRefundStripe,
		})
		if !canRefundStripe {
			log.Warn("payment.stripe.webhook_refunds_unavailable", map[string]interface{}{"reason": "stripe_provider_not_registered"})
		}
	}

	// Refund handler: only available when the payment provider supports refunds.
	refundHandler := newProviderRefundHandler(repos.paymentRepo, payRegistry, bus)
	if refundHandler != nil {
		log.Info("payment.refund_handler_enabled", nil)
	}

	returnService := returnsApp.NewService(repos.returnRepo, repos.orderRepo, repos.stockRepo, repos.variantRepo, repos.paymentRepo, nil, bus, log).
		WithRefunders(payRegistry.RefundCapability).
		WithTxStarter(conn).
		WithAssignmentFlow(assignmentFlow).
		WithDownloadGrants(downloadGrantService).
		WithDownloadGrantIssuer(downloadGrantIssuer).
		WithVouchers(voucherService).
		WithVoucherIssuer(voucherIssuer).
		WithVoucherSettings(repos.voucherSettingsRepo).
		WithProducts(repos.productRepo).
		WithStoreCredit(storeCreditService) // PR-1929: store credit part of return refunds
	if refundHandler != nil {
		refundHandler.WithStoreCredit(returnService) // PR-2104: full refund gives store credit back
	}
	assignmentFlow.WithTxStarter(conn).WithOpenReturnChecker(returnService)
	// Skip grant issuance for lines on open/refunded returns (order.paid heal).
	downloadGrantIssuer.WithBlockingReturnChecker(returnService)
	voucherIssuer.WithBlockingReturnChecker(returnService)
	voucherService.WithBlockingReturnChecker(returnService)
	returnAdmin := admin.NewReturnAdminHandler(returnService, sharedAuditor).WithGrid(repos.returnRepo)
	returnAccount := storefront.NewReturnAccountHandler(returnService)
	assignmentAccount := storefront.NewAssignmentAccountHandler(assignmentFlow)
	downloadAccount := storefront.NewDownloadAccountHandler(downloadGrantService, repos.assetRepo, mediaStorage, log)
	assignmentAdmin := admin.NewAssignmentAdminHandler(assignmentFlow, productAssignmentService, sharedAuditor)
	reviewHandler := storefront.NewReviewHandler(reviewService).
		WithVisibilityGate(repos.productRepo, visibilityFacts)
	reviewAccount := storefront.NewReviewAccountHandler(reviewService).
		WithVisibilityGate(repos.productRepo, visibilityFacts)
	reviewAdmin := admin.NewReviewAdminHandler(reviewService, sharedAuditor).
		WithGrid(repos.reviewRepo, adminApp.NewReviewModeration(repos.reviewModerationRepo))
	eprExporter := exporter.NewEprExporter(repos.productRepo, repos.variantRepo, repos.configRepo)
	eprReportAdmin := admin.NewEprReportHandler(eprExporter)
	ossExporter := exporter.NewOssExporter(repos.orderRepo, repos.configRepo)
	ossReportAdmin := admin.NewOssReportHandler(ossExporter).WithRegionalConfig(repos.configRepo)
	paymentAdmin := admin.NewPaymentAdminHandler(repos.paymentRepo, sharedAuditor).
		WithGrid(repos.paymentRepo).
		WithStaffSettle(paymentsettle.NewStaff(repos.paymentRepo, repos.orderRepo, paymentSettle))

	shippingRates := storefront.NewShippingRatesHandler(methodAvailability).
		WithCartWeight(cartService, repos.productRepo, repos.variantRepo)
	categoryHandler := storefront.NewCategoryHandler(repos.categoryRepo, repos.productRepo).
		WithVisibilityFacts(visibilityFacts).
		WithOffers(catalogOffers)
	categoryAdmin := admin.NewCategoryAdminHandlerWithAuditor(repos.categoryRepo, bus, sharedAuditor)
	categoryProductAssignmentAdmin := admin.NewCategoryProductAssignmentAdminHandlerWithAuditor(repos.categoryRepo, repos.productRepo, repos.productRepo, sharedAuditor)
	categoryProductAssignmentAdmin.SetBus(bus) // PR-1036: category assignment change → search index update
	searchHandler := storefront.NewSearchHandler(searchEngine).
		WithAdvancedSearchAttributes(attributeStore).
		WithVisibilityFacts(visibilityFacts, visibilityOpts)
	mediaService := mediaApp.NewService(mediaStorage, repos.assetRepo, bus, log).
		WithAssetAttachments(repos.downloadableFileRepo).
		WithAssetGrants(downloadGrantService).
		WithProductImages(repos.productRepo).
		WithAssetUses(repos.mediaUsageRepo).
		WithTxStarter(conn)
	productDocuments := catalogApp.NewProductDocuments(repos.productDocumentRepo, repos.productRepo, mediaService)
	productDocumentsAdmin := admin.NewProductDocumentsAdminHandler(productDocuments, repos.productRepo, bus, sharedAuditor)
	if thumbCfg := cfg.Media.Thumbnails; len(thumbCfg) > 0 {
		names := make([]string, 0, len(thumbCfg))
		for name := range thumbCfg {
			names = append(names, name)
		}
		sort.Strings(names)
		presets := make([]media.ThumbnailPreset, 0, len(names))
		for _, name := range names {
			tc := thumbCfg[name]
			presets = append(presets, media.ThumbnailPreset{
				Name:   name,
				Width:  tc.Width,
				Height: tc.Height,
				Fit:    tc.Fit,
			})
		}
		mediaService.SetImageProcessor(imaging.New(), presets)
	}
	if cfg.Media.WebP.Enabled {
		mediaService.SetWebPConfig(cfg.Media.WebP.Enabled, cfg.Media.WebP.Quality)
		if len(cfg.Media.Thumbnails) == 0 {
			log.Warn("media.webp.no_thumbnails", map[string]interface{}{
				"hint": "webp is enabled but no thumbnail presets are configured; webp variants will not be generated",
			})
		}
	}
	mediaHandler := admin.NewMediaHandlerWithAuditor(mediaService, sharedAuditor).WithGrid(repos.assetRepo)
	mediaHandler.SetMaxUploadBytes(cfg.HTTP.MediaUploadBodyBytes())
	mediaService.SetFileLimits(cfg.HTTP.MediaMaxBodyBytes, cfg.HTTP.MediaPDFMaxBytes)

	siteIdentitySvc := siteidentity.NewService(
		repos.siteIdentityRepo,
		repos.storeRepo,
		mediaService,
	).WithConfig(repos.configRepo).WithPublicBaseURL(cfg.Server.PublicBaseURL)
	siteIdentitySvc.WithAfterApply(func(ctx context.Context, storeID string) {
		tag := cacheApp.BrandingTag(storeID)
		if tag == "" || appCache == nil {
			return
		}
		n, err := appCache.DeleteByTag(ctx, tag)
		if err != nil {
			log.Error("site_identity.fpc_purge_failed", err, map[string]interface{}{
				"store_id": storeID,
				"tag":      tag,
			})
			return
		}
		if n > 0 {
			if fpcObs != nil {
				fpcObs.Purge(metrics.FPCPurgeTagInvalidation, n)
			}
			log.Info("site_identity.fpc_purged", map[string]interface{}{
				"store_id": storeID,
				"tag":      tag,
				"deleted":  n,
			})
		}
	})
	storeIdentitySvc.WithBranding(siteidentity.BrandingAdapter{Svc: siteIdentitySvc})
	storeIdentitySvc.WithAfterChange(func(ctx context.Context, storeID string) error {
		return purgeStorefrontTag(ctx, appCache, fpcObs, log, cacheApp.IdentityTag(storeID), "store_identity.fpc_purged", map[string]interface{}{
			"store_id": storeID,
		})
	})
	notifSvc.SetSiteLogo(siteIdentitySvc)
	siteIdentityAdmin := admin.NewSiteIdentityAdminHandlerWithAuditor(siteIdentitySvc, sharedAuditor)
	taxRateAdmin := admin.NewTaxRateAdminHandlerWithAuditor(taxapp.NewService(repos.taxRateRepo, repos.storeRepo), sharedAuditor).
		WithAfterWrite(func(ctx context.Context) error {
			return purgeStorefrontTag(ctx, appCache, fpcObs, log, cacheApp.TaxDisplayTag(), "tax_rate.tax_display.fpc_purged", nil)
		})

	configAdmin := admin.NewConfigAdminHandler(repos.configRepo, cfg, func(ctx context.Context, smtpCfg admin.SMTPTestConfig, to string) error {
		mailer := smtpmail.New(smtpmail.Config{
			Host:     smtpCfg.Host,
			Port:     smtpCfg.Port,
			User:     smtpCfg.User,
			Password: smtpCfg.Password,
			From:     smtpCfg.From,
		})
		return mailer.Send(ctx, mail.Message{
			To:      to,
			Subject: "Shopanda SMTP test",
			Body:    "<p>This is a test email from Shopanda admin settings.</p>",
		})
	}, sharedAuditor, registry.ConfigRegistry()).
		WithAfterSave(func(ctx context.Context, keys []string) error {
			var recommendations, taxDisplay bool
			for _, key := range keys {
				recommendations = recommendations || catalogApp.IsRecommendationSwitchKey(key)
				taxDisplay = taxDisplay || domainTax.IsShelfSettingKey(key)
			}
			if recommendations {
				if err := purgeStorefrontTag(ctx, appCache, fpcObs, log, cacheApp.RecommendationsTag(), "config.recommendations.fpc_purged", nil); err != nil {
					return err
				}
			}
			if taxDisplay {
				return purgeStorefrontTag(ctx, appCache, fpcObs, log, cacheApp.TaxDisplayTag(), "config.tax_display.fpc_purged", nil)
			}
			return nil
		})
	schemaHandler := admin.NewSchemaHandler(adminRegistry, attributeStore)
	pageHandler := storefront.NewPageHandler(repos.pageRepo, contentTranslator)
	pageAdmin := admin.NewPageAdminHandlerWithAuditor(repos.pageRepo, bus, sharedAuditor).
		WithGrid(repos.pageRepo, adminApp.NewPageBatch(repos.pageRepo))
	menuHandler := storefront.NewMenuHandler(repos.menuRepo, menuResolver)
	menuAdmin := admin.NewMenuAdminHandler(repos.menuRepo, sharedAuditor).
		WithAfterSave(func(ctx context.Context, code string) error {
			// Only header and footer have a tag; other codes return before logging.
			return purgeStorefrontTag(ctx, appCache, fpcObs, log, cacheApp.MenuSaveTag(code), "menu."+code+".fpc_purged", map[string]interface{}{
				"code": code,
			})
		})
	contentBlockHandler := storefront.NewContentBlockHandler(repos.contentBlockRepo, repos.pageRepo, blockResolver)
	contentBlockAdmin := admin.NewContentBlockAdminHandler(repos.contentBlockRepo, sharedAuditor).
		WithGrid(repos.contentBlockRepo, adminApp.NewBlockBatch(repos.contentBlockRepo))
	couponAdmin := admin.NewCouponAdminHandlerWithAuditor(repos.couponRepo, repos.promotionRepo, sharedAuditor).
		WithGrid(repos.couponRepo, adminApp.NewCouponBatch(repos.couponRepo))
	promotionAdmin := admin.NewPromotionAdminHandlerWithAuditor(repos.promotionRepo, sharedAuditor).WithEvaluators(promotionEvaluators).WithRegionalConfig(repos.configRepo).
		WithGrid(repos.promotionRepo, adminApp.NewPromotionBatch(repos.promotionRepo))
	attributeAdmin := admin.NewAttributeAdminHandlerWithAuditor(attributeStore, sharedAuditor).
		WithDiscoveryFacetSync(discoveryFacetSync)
	extensionFieldAdmin := admin.NewExtensionFieldAdminHandlerWithAuditor(extensionFieldService, sharedAuditor)
	extensionValueAdmin := admin.NewExtensionValueAdminHandlerWithAuditor(extensionApp.AsValueAPI(extensionValueService), sharedAuditor)
	extensionHookAdmin := admin.NewExtensionHookAdminHandler(hookRegistry)
	extensionSlotAdmin := admin.NewExtensionSlotAdminHandler(slotRegistry)
	portSnapshot := portsapp.BuildSnapshot(pluginApp, cfg)
	extensionPortAdmin := admin.NewExtensionPortAdminHandler(portSnapshot)
	inventoryAdmin := admin.NewInventoryAdminHandlerWithAuditor(repos.stockRepo, repos.variantRepo, sharedAuditor).
		WithProducts(repos.productRepo).
		WithTxStarter(conn).
		WithLogger(log)
	inventoryAdmin.SetBus(bus) // PR-1036: stock adjustment → search index update
	// PR-1972c: paged Inventory grid and its batch save.
	inventoryAdmin.WithGrid(repos.stockRepo, adminApp.NewStockBatch(repos.inventoryBatchRepo))
	storeAdmin := admin.NewStoreAdminHandlerWithAuditor(repos.storeRepo, bus, sharedAuditor)
	storeAdmin.SetCopier(repos.storeRepo) // PR-1986: copy a store's settings
	storeIdentityAdmin := admin.NewStoreIdentityAdminHandlerWithAuditor(storeIdentitySvc, sharedAuditor)
	storeIdentityHandler := storefront.NewStoreIdentityHandler(storeIdentitySvc)
	themesAdmin := admin.NewThemesAdminHandlerWithAuditor(themeCatalog, sharedAuditor)
	emailTemplateAdmin := admin.NewEmailTemplateAdminHandler(admin.EmailTemplateAdminConfig{
		Templates: mailTemplates,
		Layout:    emailLayout,
		Repo:      repos.emailTemplateRepo,
		Mailer:    mailer,
		Stores:    repos.storeRepo,
		Brand: storeidentity.EmailBrandSource{
			Identity: storeIdentitySvc,
			Stores:   repos.storeRepo,
			Config:   repos.configRepo,
			Site:     siteIdentitySvc,
		},
		StoreURL: cfg.Server.PublicBaseURL,
		Auditor:  sharedAuditor,
	})
	// PR-1984: back-in-stock alerts (storefront sign-up, admin counts,
	// stock events → notify job; the worker sends).
	backInStockSvc, backInStockRepo, err := newBackInStockService(backInStockDeps{
		Conn: conn, Cfg: cfg, Log: log, Queue: jobQueue,
		Templates: mailTemplates, Layout: emailLayout, Stores: repos.storeRepo,
		Brand: storeidentity.EmailBrandSource{
			Identity: storeIdentitySvc,
			Stores:   repos.storeRepo,
			Config:   repos.configRepo,
			Site:     siteIdentitySvc,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("back in stock: %w", err)
	}
	backinstock.NewStockSubscriber(backInStockRepo, jobQueue, log).Register(bus)
	auditLogAdmin := admin.NewAuditLogAdminHandler(repos.auditLogRepo, sharedAuditor).WithGrid(repos.auditLogRepo, repos.configRepo)
	webhookService := webhookApp.NewService(repos.webhookEndpointRepo)
	webhookEndpointAdmin := admin.NewWebhookEndpointAdminHandler(webhookService)
	integrationIdempotencyAdmin := admin.NewIntegrationIdempotencyAdminHandler(repos.integrationIdempotencyRepo)
	webhookApp.NewDispatcher(repos.webhookEndpointRepo, jobQueue, log).Register(bus)
	shippingZoneAdmin := admin.NewShippingZoneAdminHandler(repos.zoneRepo)
	checkoutMethodAdmin := admin.NewCheckoutMethodAdminHandler(
		checkoutMethodApp.NewAdmin(methodSettings, checkoutMethodApp.RegistryCatalog{Shipping: shippingReg, Payments: payRegistry}, repos.storeRepo, os.Getenv),
		sharedAuditor)
	accountService := accountApp.NewService(repos.customerRepo, repos.consentRepo, bus, log, conn)
	customerAdmin := admin.NewCustomerAdminHandlerWithAuditorAndDeleter(repos.customerRepo, accountService, sharedAuditor).
		WithGrid(repos.customerRepo, adminApp.NewCustomerBatch(repos.customerBatchRepo))
	adminUserService := adminuserApp.NewService(repos.customerRepo)
	adminUserHandler := admin.NewAdminUserHandler(adminUserService, sharedAuditor)
	setupService := setupApp.NewService(
		conn,
		"migrations",
		repos.customerRepo,
		repos.storeRepo,
		setupAdminUserCreator{svc: adminUserService},
		func(ctx context.Context, deps seed.Deps) (*seed.Result, error) {
			reg := seed.NewRegistry()
			registerDefaultSeeders(reg)
			return reg.Run(ctx, deps)
		},
		log,
	)
	setupHandler := shophttp.NewSetupHandler(setupService, log)
	adminRoleHandler := admin.NewAdminRoleHandler(adminRoleService, sharedAuditor)
	storeCreditAdmin := admin.NewStoreCreditAdminHandler(storeCreditService, sharedAuditor)
	storeCreditAccount := storefront.NewStoreCreditAccountHandler(storeCreditService)
	jobAdmin := admin.NewJobAdminHandler(jobsService, sharedAuditor)
	cacheAdminService := cacheApp.NewAdminService(appCache, []cacheApp.L1Source{{
		Name: "rbac.catalog",
		Snap: func() (int, int64, int64) {
			s := adminRoleService.CatalogCacheSnapshot()
			return s.Entries, s.Hits, s.Misses
		},
		Clear: adminRoleService.ClearCatalogCache,
	}}).WithFPCObserver(fpcObs)
	cacheAdmin := admin.NewCacheAdminHandler(cacheAdminService, sharedAuditor).WithStores(repos.storeRepo)
	searchAdmin := admin.NewSearchAdminHandler(reindexService, searchIndexRunRepo, searchProductSource, searchCategorySource, searchEngine, sharedAuditor).WithGrid(searchIndexRunRepo)
	scheduleAdmin := admin.NewScheduleAdminHandler(schedulerService, sharedAuditor)
	accountHandler := storefront.NewAccountHandler(repos.customerRepo, repos.orderRepo, repos.consentRepo, accountService)
	sitemapHandler := storefront.NewSitemapHandler(baseURL, repos.productRepo, repos.categoryRepo, repos.pageRepo).
		WithVisibilityFacts(visibilityFacts)
	robotsHandler := storefront.NewRobotsHandler(baseURL)

	specPath := filepath.Join(filepath.Dir(config.FindConfigFile()), "openapi.yaml")
	specBytes, err := os.ReadFile(specPath)
	if err != nil {
		var fallbackErr error
		specBytes, fallbackErr = os.ReadFile("openapi.yaml")
		if fallbackErr != nil {
			log.Warn("openapi.spec.load_failed", map[string]interface{}{
				"configured_path":  specPath,
				"configured_error": err.Error(),
				"fallback_path":    "openapi.yaml",
				"fallback_error":   fallbackErr.Error(),
			})
		}
	}
	docsHandler := shophttp.NewDocsHandler(specBytes)

	return &serveRuntime{
		repos:                          repos,
		db:                             conn,
		pluginApp:                      pluginApp,
		bus:                            bus,
		registry:                       registry,
		jobWorker:                      jobWorker,
		jobQueue:                       jobQueue,
		appCache:                       appCache,
		rateLimitFactory:               rateLimitFactory,
		rateLimitClose:                 rateLimitClose,
		metricsRecorder:                metricsRecorder,
		messageCatalog:                 messageCatalog,
		wording:                        wordingSvc,
		wordingAdmin:                   admin.NewWordingAdminHandler(wordingSvc, sharedAuditor), // PR-2239
		searchEngine:                   searchEngine,
		tokenParser:                    tokenParser,
		jwtIssuer:                      jwtIssuer,
		jwtSecretStr:                   jwtSecretStr,
		pdp:                            pdp,
		plp:                            plp,
		cartService:                    cartService,
		checkoutService:                checkoutService,
		authService:                    authService,
		accountService:                 accountService,
		returnService:                  returnService,
		hookRegistry:                   hookRegistry,
		extensionValueService:          extensionValueService,
		setupService:                   setupService,
		bundleService:                  bundleService,
		groupedService:                 groupedService,
		configurableBindingService:     configurableBindingService,
		linkedEligibilityService:       linkedEligibilityService,
		productAssignmentService:       productAssignmentService,
		assignmentFlow:                 assignmentFlow,
		downloadGrantService:           downloadGrantService,
		voucherService:                 voucherService,
		menuResolver:                   menuResolver,
		blockResolver:                  blockResolver,
		visibilityFacts:                visibilityFacts,
		visibilityOpts:                 visibilityOpts,
		methodAvailability:             methodAvailability,
		payRegistry:                    payRegistry,
		slotRegistry:                   slotRegistry,
		assetRegistry:                  assetRegistry,
		attributeStore:                 attributeStore,
		log:                            log,
		productHandler:                 productHandler,
		productAdmin:                   productAdmin,
		productBatchAttributesAdmin:    productBatchAttributesAdmin,
		productCompositionAdmin:        productCompositionAdmin,
		linkedEligibilityAdmin:         linkedEligibilityAdmin,
		productRelations:               productRelations,
		productRelationsAdmin:          productRelationsAdmin,
		productDocuments:               productDocuments,
		productDocumentsAdmin:          productDocumentsAdmin,
		downloadableFileAdmin:          downloadableFileAdmin,
		downloadGrantAdmin:             downloadGrantAdmin,
		voucherAdmin:                   voucherAdmin,
		voucherSettingsAdmin:           voucherSettingsAdmin,
		downloadableFileService:        downloadableFileService,
		productTranslationAdmin:        productTranslationAdmin,
		productPriceAdmin:              productPriceAdmin,
		priceCurrencyAdmin:             priceCurrencyAdmin,
		priceGridAdmin:                 priceGridAdmin,
		variantHandler:                 variantHandler,
		cartHandler:                    cartHandler,
		orderHandler:                   orderHandler,
		orderAdmin:                     orderAdmin,
		invoiceAdmin:                   invoiceAdmin,
		statsAdmin:                     statsAdmin,
		authHandler:                    authHandler,
		adminMFAHandler:                adminMFAHandler,
		paymentWebhook:                 paymentWebhook,
		stripeWebhook:                  stripeWebhook,
		refundHandler:                  refundHandler,
		returnAdmin:                    returnAdmin,
		returnAccount:                  returnAccount,
		assignmentAccount:              assignmentAccount,
		downloadAccount:                downloadAccount,
		assignmentAdmin:                assignmentAdmin,
		reviewHandler:                  reviewHandler,
		reviewAccount:                  reviewAccount,
		reviewAdmin:                    reviewAdmin,
		eprReportAdmin:                 eprReportAdmin,
		ossReportAdmin:                 ossReportAdmin,
		paymentAdmin:                   paymentAdmin,
		shippingRates:                  shippingRates,
		categoryHandler:                categoryHandler,
		categoryAdmin:                  categoryAdmin,
		categoryProductAssignmentAdmin: categoryProductAssignmentAdmin,
		searchHandler:                  searchHandler,
		mediaHandler:                   mediaHandler,
		mediaStorage:                   mediaStorage,
		configAdmin:                    configAdmin,
		regionalAdmin:                  admin.NewRegionalAdminHandler(repos.configRepo, repos.storeRepo.FindDefault),
		schemaHandler:                  schemaHandler,
		pageHandler:                    pageHandler,
		pageAdmin:                      pageAdmin,
		menuHandler:                    menuHandler,
		menuAdmin:                      menuAdmin,
		contentBlockHandler:            contentBlockHandler,
		contentBlockAdmin:              contentBlockAdmin,
		couponAdmin:                    couponAdmin,
		promotionAdmin:                 promotionAdmin,
		attributeAdmin:                 attributeAdmin,
		extensionFieldAdmin:            extensionFieldAdmin,
		extensionValueAdmin:            extensionValueAdmin,
		extensionHookAdmin:             extensionHookAdmin,
		extensionSlotAdmin:             extensionSlotAdmin,
		extensionPortAdmin:             extensionPortAdmin,
		inventoryAdmin:                 inventoryAdmin,
		stockSettingsAdmin:             admin.NewStockSettingsAdminHandler(stockRules, repos.productRepo, sharedAuditor).WithBackInStockWaiting(backInStockSvc),
		backInStockAdmin:               admin.NewBackInStockAdminHandler(backInStockRepo, adminApp.NewBackInStockUnsubscribe(backInStockRepo), sharedAuditor),
		backInStock:                    backInStockSvc,
		stockRules:                     stockRules,
		storeAdmin:                     storeAdmin,
		storeIdentitySvc:               storeIdentitySvc,
		storeIdentityAdmin:             storeIdentityAdmin,
		storeIdentityHandler:           storeIdentityHandler,
		siteIdentitySvc:                siteIdentitySvc,
		mediaService:                   mediaService,
		siteIdentityAdmin:              siteIdentityAdmin,
		taxRateAdmin:                   taxRateAdmin,
		themeCatalog:                   themeCatalog,
		themesAdmin:                    themesAdmin,
		resolvedThemePath:              themeLoadPath,
		defaultStoreID:                 bootDefaultStoreID,
		emailTemplateAdmin:             emailTemplateAdmin,
		mailTemplates:                  mailTemplates,
		emailLayout:                    emailLayout,
		mailer:                         mailer,
		auditLogAdmin:                  auditLogAdmin,
		webhookEndpointAdmin:           webhookEndpointAdmin,
		integrationIdempotencyAdmin:    integrationIdempotencyAdmin,
		shippingZoneAdmin:              shippingZoneAdmin,
		checkoutMethodAdmin:            checkoutMethodAdmin,
		customerAdmin:                  customerAdmin,
		adminUserHandler:               adminUserHandler,
		setupHandler:                   setupHandler,
		adminRoleHandler:               adminRoleHandler,
		adminRoleService:               adminRoleService,
		pendingPaymentExpiry:           pendingPaymentExpiry,
		extensionFieldService:          extensionFieldService,
		storeCreditAdmin:               storeCreditAdmin,
		storeCreditAccount:             storeCreditAccount,
		jobAdmin:                       jobAdmin,
		cacheAdmin:                     cacheAdmin,
		cacheAdminService:              cacheAdminService,
		fpcObs:                         fpcObs,
		searchAdmin:                    searchAdmin,
		scheduleAdmin:                  scheduleAdmin,
		schedulerStore:                 schedulerStore,
		accountHandler:                 accountHandler,
		sitemapHandler:                 sitemapHandler,
		robotsHandler:                  robotsHandler,
		docsHandler:                    docsHandler,
		checkoutHandler:                checkoutHandler,
	}, nil
}
