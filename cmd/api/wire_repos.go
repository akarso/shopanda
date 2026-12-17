package main

import (
	"database/sql"
	"fmt"

	"github.com/akarso/shopanda/internal/infrastructure/postgres"
)

// serveRepos holds every postgres repository opened for the HTTP serve path.
type serveRepos struct {
	productRepo                    *postgres.ProductRepo
	variantRepo                    *postgres.VariantRepo
	cartRepo                       *postgres.CartRepo
	priceRepo                      *postgres.PriceRepo
	priceHistoryRepo               *postgres.PriceHistoryRepo
	priceCurrencyRepo              *postgres.PriceCurrencyRepo
	priceGridRepo                  *postgres.PriceGridRepo
	customerRepo                   *postgres.CustomerRepo
	customerBatchRepo              *postgres.CustomerBatchRepo
	resetTokenRepo                 *postgres.ResetTokenRepo
	reservationRepo                *postgres.ReservationRepo
	stockRepo                      *postgres.StockRepo
	inventoryBatchRepo             *postgres.InventoryBatchRepo
	productStockSettingsRepo       *postgres.ProductStockSettingsRepo
	orderRepo                      *postgres.OrderRepo
	storeCreditRepo                *postgres.StoreCreditRepo
	returnRepo                     *postgres.ReturnRepo
	reviewRepo                     *postgres.ReviewRepo
	reviewModerationRepo           *postgres.ReviewModerationRepo
	statsRepo                      *postgres.StatsRepo
	paymentRepo                    *postgres.PaymentRepo
	shippingRepo                   *postgres.ShippingRepo
	configRepo                     *postgres.ConfigRepo
	zoneRepo                       *postgres.ZoneRepo
	categoryRepo                   *postgres.CategoryRepo
	collectionRepo                 *postgres.CollectionRepo
	bundleComponentRepo            *postgres.BundleComponentRepo
	groupedMemberRepo              *postgres.GroupedMemberRepo
	productRelationRepo            *postgres.ProductRelationRepo
	productDocumentRepo            *postgres.ProductDocumentRepo
	configurableOptionRepo         *postgres.ConfigurableOptionRepo
	configurableVariantBindingRepo *postgres.ConfigurableVariantBindingRepo
	linkedEligibilityRepo          *postgres.LinkedEligibilityRepo
	downloadableFileRepo           *postgres.DownloadableFileRepo
	downloadGrantRepo              *postgres.DownloadGrantRepo
	downloadableGrantSettingsRepo  *postgres.DownloadableGrantSettingsRepo
	voucherRepo                    *postgres.VoucherRepo
	voucherSettingsRepo            *postgres.VoucherSettingsRepo
	voucherRedemptionRepo          *postgres.VoucherRedemptionRepo
	notificationDedupeRepo         *postgres.NotificationDedupeRepo
	productAssignmentRepo          *postgres.ProductAssignmentRepo
	taxRateRepo                    *postgres.TaxRateRepo
	promotionRepo                  *postgres.PromotionRepo
	couponRepo                     *postgres.CouponRepo
	invoiceRepo                    *postgres.InvoiceRepo
	assetRepo                      *postgres.AssetRepo
	rewriteRepo                    *postgres.RewriteRepo
	pageRepo                       *postgres.PageRepo
	menuRepo                       *postgres.MenuRepo
	contentBlockRepo               *postgres.ContentBlockRepo
	storeRepo                      *postgres.StoreRepo
	storeIdentityRepo              *postgres.StoreIdentityRepo
	siteIdentityRepo               *postgres.SiteIdentityRepo
	mediaUsageRepo                 *postgres.MediaUsageRepo // PR-1918f3
	emailTemplateRepo              *postgres.EmailTemplateRepo
	translationRepo                *postgres.TranslationRepo
	contentTranslationRepo         *postgres.ContentTranslationRepo
	consentRepo                    *postgres.ConsentRepo
	customerAddressRepo            *postgres.CustomerAddressRepo
	mfaRepo                        *postgres.MFARepo
	auditLogRepo                   *postgres.AuditLogRepo
	webhookEndpointRepo            *postgres.WebhookEndpointRepo
	integrationIdempotencyRepo     *postgres.IntegrationIdempotencyRepo
	extensionFieldRepo             *postgres.ExtensionFieldRepo
	extensionValueRepo             *postgres.ExtensionValueRepo
	rolePermRepo                   *postgres.RolePermissionRepo
}

func wrapRepoOpen(name string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("open %s: %w", name, err)
}

func openServeRepos(conn *sql.DB) (*serveRepos, error) {
	var err error
	repos := &serveRepos{}

	repos.productRepo, err = postgres.NewProductRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("productRepo", err)
	}
	repos.variantRepo, err = postgres.NewVariantRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("variantRepo", err)
	}
	repos.cartRepo, err = postgres.NewCartRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("cartRepo", err)
	}
	repos.priceRepo, err = postgres.NewPriceRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("priceRepo", err)
	}
	repos.priceHistoryRepo, err = postgres.NewPriceHistoryRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("priceHistoryRepo", err)
	}
	repos.priceCurrencyRepo, err = postgres.NewPriceCurrencyRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("priceCurrencyRepo", err)
	}
	repos.priceGridRepo, err = postgres.NewPriceGridRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("priceGridRepo", err)
	}
	repos.customerRepo, err = postgres.NewCustomerRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("customerRepo", err)
	}
	repos.customerBatchRepo, err = postgres.NewCustomerBatchRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("customerBatchRepo", err)
	}
	repos.resetTokenRepo, err = postgres.NewResetTokenRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("resetTokenRepo", err)
	}
	repos.reservationRepo, err = postgres.NewReservationRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("reservationRepo", err)
	}
	repos.inventoryBatchRepo, err = postgres.NewInventoryBatchRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("inventoryBatchRepo", err)
	}
	repos.stockRepo, err = postgres.NewStockRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("stockRepo", err)
	}
	repos.productStockSettingsRepo, err = postgres.NewProductStockSettingsRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("productStockSettingsRepo", err)
	}
	repos.orderRepo, err = postgres.NewOrderRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("orderRepo", err)
	}
	repos.storeCreditRepo, err = postgres.NewStoreCreditRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("storeCreditRepo", err)
	}
	repos.returnRepo, err = postgres.NewReturnRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("returnRepo", err)
	}
	repos.reviewRepo, err = postgres.NewReviewRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("reviewRepo", err)
	}
	repos.reviewModerationRepo, err = postgres.NewReviewModerationRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("reviewModerationRepo", err)
	}
	repos.statsRepo, err = postgres.NewStatsRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("statsRepo", err)
	}
	repos.paymentRepo, err = postgres.NewPaymentRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("paymentRepo", err)
	}
	repos.shippingRepo, err = postgres.NewShippingRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("shippingRepo", err)
	}
	repos.configRepo = postgres.NewConfigRepo(conn)
	repos.zoneRepo, err = postgres.NewZoneRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("zoneRepo", err)
	}
	repos.categoryRepo, err = postgres.NewCategoryRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("categoryRepo", err)
	}
	repos.collectionRepo, err = postgres.NewCollectionRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("collectionRepo", err)
	}
	// collectionRepo: opened at serve start; HTTP handlers not wired yet.

	repos.bundleComponentRepo, err = postgres.NewBundleComponentRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("bundleComponentRepo", err)
	}
	// bundleComponentRepo: opened at serve start. wire_services passes it to
	// ProductAdminHandler.WithBundleComponents for type-change guards.
	// Bundle admin HTTP remains PR-1066.

	repos.groupedMemberRepo, err = postgres.NewGroupedMemberRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("groupedMemberRepo", err)
	}
	// groupedMemberRepo: opened at serve start. wire_services passes it to
	// ProductAdminHandler.WithGroupedMembers for type-change guards.
	// Grouped admin HTTP remains PR-1066.

	repos.productRelationRepo, err = postgres.NewProductRelationRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("productRelationRepo", err)
	}
	repos.productDocumentRepo, err = postgres.NewProductDocumentRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("productDocumentRepo", err)
	}

	repos.configurableOptionRepo, err = postgres.NewConfigurableOptionRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("configurableOptionRepo", err)
	}
	// configurableOptionRepo: opened at serve start (PR-1088). Admin HTTP
	// lists and replaces option rows. The product page reads them when
	// a configurable product has choices (Phase 12 PR-1094).

	repos.configurableVariantBindingRepo, err = postgres.NewConfigurableVariantBindingRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("configurableVariantBindingRepo", err)
	}
	// configurableVariantBindingRepo: opened at serve start (Phase 12 PR-1094).
	// A variant is bound to one full set of option codes.

	repos.linkedEligibilityRepo, err = postgres.NewLinkedEligibilityRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("linkedEligibilityRepo", err)
	}
	// linkedEligibilityRepo: opened at serve start. wire_services constructs
	// LinkedEligibilityService. Admin HTTP / CSV remain PR-1073.

	repos.downloadableFileRepo, err = postgres.NewDownloadableFileRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("downloadableFileRepo", err)
	}
	// downloadableFileRepo: opened at serve start. wire_services wires
	// ProductAdminHandler.WithDownloadableFiles / cart / checkout / media
	// guards. DownloadableFileService HTTP / CSV / GUI remain PR-1078.

	repos.downloadGrantRepo, err = postgres.NewDownloadGrantRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("downloadGrantRepo", err)
	}
	repos.downloadableGrantSettingsRepo, err = postgres.NewDownloadableGrantSettingsRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("downloadableGrantSettingsRepo", err)
	}
	// downloadGrantRepo + settings: opened at serve start. wire_services
	// constructs DownloadGrant Service + order.paid Issuer (PR-1075).
	// Delivery HTTP is PR-1077; admin grant HTTP is PR-1078.

	repos.voucherRepo, err = postgres.NewVoucherRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("voucherRepo", err)
	}
	repos.voucherSettingsRepo, err = postgres.NewVoucherSettingsRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("voucherSettingsRepo", err)
	}
	repos.voucherRedemptionRepo, err = postgres.NewVoucherRedemptionRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("voucherRedemptionRepo", err)
	}

	repos.notificationDedupeRepo, err = postgres.NewNotificationDedupeRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("notificationDedupeRepo", err)
	}
	// notificationDedupeRepo: order confirmation email claim store so
	// order.paid republish does not depend on queue-driver job-id PK.

	repos.productAssignmentRepo, err = postgres.NewProductAssignmentRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("productAssignmentRepo", err)
	}
	// productAssignmentRepo: opened at serve start. wire_services constructs
	// ProductAssignmentService. Cart/checkout writers remain PR-1070;
	// admin HTTP remains PR-1071.

	repos.taxRateRepo, err = postgres.NewTaxRateRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("taxRateRepo", err)
	}

	repos.promotionRepo, err = postgres.NewPromotionRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("promotionRepo", err)
	}

	repos.couponRepo, err = postgres.NewCouponRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("couponRepo", err)
	}

	repos.invoiceRepo, err = postgres.NewInvoiceRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("invoiceRepo", err)
	}

	repos.assetRepo, err = postgres.NewAssetRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("assetRepo", err)
	}

	repos.rewriteRepo, err = postgres.NewRewriteRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("rewriteRepo", err)
	}

	repos.pageRepo, err = postgres.NewPageRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("pageRepo", err)
	}

	repos.menuRepo, err = postgres.NewMenuRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("menuRepo", err)
	}

	repos.contentBlockRepo, err = postgres.NewContentBlockRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("contentBlockRepo", err)
	}

	repos.storeRepo, err = postgres.NewStoreRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("storeRepo", err)
	}

	repos.storeIdentityRepo, err = postgres.NewStoreIdentityRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("storeIdentityRepo", err)
	}

	repos.siteIdentityRepo, err = postgres.NewSiteIdentityRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("siteIdentityRepo", err)
	}

	repos.mediaUsageRepo, err = postgres.NewMediaUsageRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("mediaUsageRepo", err)
	}

	repos.emailTemplateRepo, err = postgres.NewEmailTemplateRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("emailTemplateRepo", err)
	}

	repos.translationRepo, err = postgres.NewTranslationRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("translationRepo", err)
	}
	// translationRepo: opened at serve start; admin handlers not wired yet.

	repos.contentTranslationRepo, err = postgres.NewContentTranslationRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("contentTranslationRepo", err)
	}

	repos.consentRepo, err = postgres.NewConsentRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("consentRepo", err)
	}

	repos.customerAddressRepo, err = postgres.NewCustomerAddressRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("customerAddressRepo", err)
	}

	repos.mfaRepo, err = postgres.NewMFARepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("mfaRepo", err)
	}

	repos.auditLogRepo, err = postgres.NewAuditLogRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("auditLogRepo", err)
	}

	repos.webhookEndpointRepo, err = postgres.NewWebhookEndpointRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("webhookEndpointRepo", err)
	}

	repos.integrationIdempotencyRepo, err = postgres.NewIntegrationIdempotencyRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("integrationIdempotencyRepo", err)
	}

	repos.extensionFieldRepo, err = postgres.NewExtensionFieldRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("extensionFieldRepo", err)
	}

	repos.extensionValueRepo, err = postgres.NewExtensionValueRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("extensionValueRepo", err)
	}

	repos.rolePermRepo, err = postgres.NewRolePermissionRepo(conn)
	if err != nil {
		return nil, wrapRepoOpen("rolePermRepo", err)
	}

	return repos, nil
}
