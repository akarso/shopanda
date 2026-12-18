package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"time"

	extensionApp "github.com/akarso/shopanda/internal/application/extension"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"

	"github.com/akarso/shopanda/internal/interfaces/http/admin"

	cacheApp "github.com/akarso/shopanda/internal/application/cache"
	catalogApp "github.com/akarso/shopanda/internal/application/catalog"
	orderApp "github.com/akarso/shopanda/internal/application/order"
	appPricing "github.com/akarso/shopanda/internal/application/pricing"
	storeidentity "github.com/akarso/shopanda/internal/application/storeidentity"
	themeapp "github.com/akarso/shopanda/internal/application/theme"
	"github.com/akarso/shopanda/internal/domain/mail"
	domainOrder "github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/rbac"
	domtheme "github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/infrastructure/localfs"
	"github.com/akarso/shopanda/internal/infrastructure/themefs"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/platform/plugin"

	shophttp "github.com/akarso/shopanda/internal/interfaces/http"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
)

func buildServeHandler(cfg *config.Config, log logger.Logger, rt *serveRuntime, conn *sql.DB, serveCtx context.Context) (http.Handler, error) {
	router := shophttp.NewRouter()

	// Middleware: outermost first.
	// Metrics and Tracing are outermost so they capture the final status
	// (after Recovery converts a panic to 500) and the full request
	// duration/span, including every other middleware.
	router.Use(shophttp.MetricsMiddleware(rt.metricsRecorder))
	router.Use(shophttp.TracingMiddleware())
	router.Use(shophttp.RecoveryMiddleware(log))
	router.Use(shophttp.SecurityHeadersMiddleware(cfg.RateLimit.TrustedProxies...))
	router.Use(shophttp.CORSMiddleware(cfg.HTTP.CORS.AllowedOrigins, cfg.HTTP.CORS.AllowCredentials))
	router.Use(shophttp.RequestIDMiddleware())
	router.Use(shophttp.RateLimitMiddlewareWithFactory(cfg.RateLimit, log, rt.rateLimitFactory))
	// Logging wraps BodyLimit so 413 from MaxBytesReader is captured in access logs.
	router.Use(shophttp.LoggingMiddleware(log))
	router.Use(shophttp.BodyLimitMiddleware(cfg.HTTP.MaxBodyBytes, cfg.HTTP.MediaUploadBodyBytes()))
	router.Use(storefront.AuthMiddleware(rt.tokenParser))
	router.Use(admin.AdminContextMiddleware())
	router.Use(shophttp.CSRFMiddleware(cfg.RateLimit.TrustedProxies...))
	router.Use(shophttp.StoreMiddleware(rt.repos.storeRepo, log))
	router.Use(httpshared.RegionalMiddleware(rt.repos.configRepo, log)) // after StoreMiddleware (PR-2211)
	router.Use(shophttp.LanguageMiddleware())
	noCachePrefixes := []string{
		"/setup",
		"/fragments",
		"/storefront",
		"/cart",
		"/checkout",
		"/api/v1/setup",
		"/api/v1/carts",
		"/api/v1/checkout",
		"/api/v1/orders",
		"/api/v1/account",
		"/api/v1/auth",
		"/api/v1/shipping",
		"/api/v1/store",
		"/api/v1/admin",
	}
	noCachePrefixes = append(noCachePrefixes, plugin.NoCachePathPrefixes(rt.pluginApp.PublicRoutes())...)
	router.Use(shophttp.CacheControlMiddleware(noCachePrefixes))

	// Routes. /healthz and /readyz are mounted outside this stack (see MountProbes below)
	// so StoreMiddleware / auth / rate-limit cannot hang probes on a dead DB.
	router.HandleFunc("GET /setup", rt.setupHandler.Page())
	router.HandleFunc("GET /api/v1/setup/status", rt.setupHandler.Status())
	router.HandleFunc("POST /api/v1/setup/install", rt.setupHandler.Install())
	router.HandleFunc("GET /sitemap.xml", rt.sitemapHandler.Serve())
	router.HandleFunc("GET /robots.txt", rt.robotsHandler.Serve())
	router.HandleFunc("GET /docs", rt.docsHandler.UI())
	router.HandleFunc("GET /docs/openapi.yaml", rt.docsHandler.Spec())

	requireAuth := storefront.RequireAuth()

	// Permission-based middleware for admin routes.
	requireProductsRead := admin.RequirePermission(rbac.ProductsRead)
	requireProductsWrite := admin.RequirePermission(rbac.ProductsWrite)
	requireAssignmentsRead := admin.RequirePermission(rbac.AssignmentsRead)
	requireAssignmentsWrite := admin.RequirePermission(rbac.AssignmentsWrite)
	requireDownloadsRead := admin.RequirePermission(rbac.DownloadsRead)
	requireDownloadsWrite := admin.RequirePermission(rbac.DownloadsWrite)
	requireVouchersRead := admin.RequirePermission(rbac.VouchersRead)
	requireVouchersWrite := admin.RequirePermission(rbac.VouchersWrite)
	requireCategoriesRead := admin.RequirePermission(rbac.CategoriesRead)
	requireCategoriesWrite := admin.RequirePermission(rbac.CategoriesWrite)
	requireCustomersRead := admin.RequirePermission(rbac.CustomersRead)
	requireCustomersWrite := admin.RequirePermission(rbac.CustomersWrite)
	requireStoreCreditWrite := admin.RequirePermission(rbac.StoreCreditWrite)
	requireOrdersRead := admin.RequirePermission(rbac.OrdersRead)
	requireOrdersWrite := admin.RequirePermission(rbac.OrdersWrite)
	requireInvoicesRead := admin.RequirePermission(rbac.InvoicesRead)
	requireMediaRead := admin.RequirePermission(rbac.MediaRead)
	requireMediaWrite := admin.RequirePermission(rbac.MediaWrite)
	requireSettingsRead := admin.RequirePermission(rbac.SettingsRead)
	requireSettingsWrite := admin.RequirePermission(rbac.SettingsWrite)
	requireContentRead := admin.RequirePermission(rbac.ContentRead)
	requireContentWrite := admin.RequirePermission(rbac.ContentWrite)
	requireShippingRead := admin.RequirePermission(rbac.ShippingRead)
	requireShippingWrite := admin.RequirePermission(rbac.ShippingWrite)
	requireAuditRead := admin.RequirePermission(rbac.AuditRead)
	requireExtensionsRead := admin.RequirePermission(rbac.ExtensionsRead)
	requireExtensionsWrite := admin.RequirePermission(rbac.ExtensionsWrite)
	requireJobsRead := admin.RequirePermission(rbac.JobsRead)
	requireJobsWrite := admin.RequirePermission(rbac.JobsWrite)
	requireSearchReindex := admin.RequirePermission(rbac.SearchReindex)
	requireCacheRead := admin.RequirePermission(rbac.CacheRead)
	requireCacheClear := admin.RequireAnyPermission(rbac.CacheWrite, rbac.CacheClearAll)
	requireCacheWrite := admin.RequirePermission(rbac.CacheWrite)
	requireCachePurgeURL := admin.RequirePermission(rbac.CachePurgeURL)

	// Auth routes.
	router.HandleFunc("POST /api/v1/auth/register", rt.authHandler.Register())
	router.HandleFunc("POST /api/v1/auth/login", rt.authHandler.Login())
	if cfg.Auth.MFAEnabled {
		router.HandleFunc("POST /api/v1/auth/login/mfa", rt.authHandler.LoginMFA())
	}
	router.Handle("POST /api/v1/auth/logout", requireAuth(rt.authHandler.Logout()))
	router.Handle("GET /api/v1/auth/me", requireAuth(rt.authHandler.Me()))
	router.Handle("PUT /api/v1/auth/me/profile", requireAuth(rt.authHandler.UpdateProfile()))
	router.Handle("POST /api/v1/auth/me/password", requireAuth(rt.authHandler.ChangePassword()))
	router.HandleFunc("POST /api/v1/auth/password-reset/request", rt.authHandler.RequestPasswordReset())
	router.HandleFunc("POST /api/v1/auth/password-reset/confirm", rt.authHandler.ConfirmPasswordReset())

	router.HandleFunc("GET /api/v1/products", rt.productHandler.List())
	router.HandleFunc("GET /api/v1/products/{id}", rt.productHandler.Get())
	router.HandleFunc("GET /api/v1/products/{id}/reviews", rt.reviewHandler.List())
	router.Handle("POST /api/v1/products/{id}/reviews", requireAuth(rt.reviewAccount.Submit()))
	router.HandleFunc("GET /api/v1/products/{id}/variants", rt.variantHandler.List())
	router.HandleFunc("GET /api/v1/products/{id}/variants/{variantId}", rt.variantHandler.Get())

	// Category routes (public).
	router.HandleFunc("GET /api/v1/categories", rt.categoryHandler.Tree())
	router.HandleFunc("GET /api/v1/categories/{id}", rt.categoryHandler.Get())
	router.HandleFunc("GET /api/v1/categories/{id}/products", rt.categoryHandler.Products())

	// Search routes (public).
	router.HandleFunc("GET /api/v1/search", rt.searchHandler.Search())
	router.HandleFunc("GET /api/v1/search/suggest", rt.searchHandler.Suggest())

	// Page routes (public).
	router.HandleFunc("GET /api/v1/pages/{slug}", rt.pageHandler.Get())

	// Menu routes (public).
	router.HandleFunc("GET /api/v1/menus/{code}", rt.menuHandler.GetByCode())

	// Content block routes (public).
	router.HandleFunc("GET /api/v1/content-blocks/{targetType}/{targetKey}", rt.contentBlockHandler.GetByTarget())

	// Plugin public routes (registered during plugin Init). Use TryHandle so a
	// pattern that conflicts with a core route fails startup instead of panicking.
	for _, route := range rt.pluginApp.PublicRoutes() {
		if err := router.TryHandle(route.Pattern, route.Handler); err != nil {
			return nil, fmt.Errorf("register plugin public route: %w", err)
		}
	}

	// Admin routes (behind RequirePermission).
	router.Handle("GET /api/v1/admin/products", requireProductsRead(rt.productAdmin.List()))
	router.Handle("GET /api/v1/admin/products/{id}", requireProductsRead(rt.productAdmin.Get()))
	router.Handle("POST /api/v1/admin/products", requireProductsWrite(rt.productAdmin.Create()))
	router.Handle("PUT /api/v1/admin/products/{id}", requireProductsWrite(rt.productAdmin.Update()))
	router.Handle("GET /api/v1/admin/products/batch-attributes", requireProductsWrite(rt.productBatchAttributesAdmin.Attributes()))
	router.Handle("POST /api/v1/admin/products/batch-attributes", requireProductsWrite(rt.productBatchAttributesAdmin.Apply()))
	router.Handle("GET /api/v1/admin/categories", requireCategoriesRead(rt.categoryHandler.Tree()))
	router.Handle("GET /api/v1/admin/categories/{id}", requireCategoriesRead(rt.categoryHandler.Get()))
	router.Handle("GET /api/v1/admin/categories/{id}/products", requireCategoriesRead(rt.categoryHandler.Products()))
	router.Handle("POST /api/v1/admin/categories", requireCategoriesWrite(rt.categoryAdmin.Create()))
	router.Handle("PUT /api/v1/admin/categories/{id}", requireCategoriesWrite(rt.categoryAdmin.Update()))
	router.Handle("DELETE /api/v1/admin/categories/{id}", requireCategoriesWrite(rt.categoryAdmin.Delete()))
	router.Handle("POST /api/v1/admin/categories/{id}/products/{productId}", requireCategoriesWrite(rt.categoryProductAssignmentAdmin.Assign()))
	router.Handle("DELETE /api/v1/admin/categories/{id}/products/{productId}", requireCategoriesWrite(rt.categoryProductAssignmentAdmin.Unassign()))
	router.Handle("GET /api/v1/admin/products/{id}/translations", requireProductsRead(rt.productTranslationAdmin.Get()))
	router.Handle("PUT /api/v1/admin/products/{id}/translations", requireProductsWrite(rt.productTranslationAdmin.Update()))
	router.Handle("GET /api/v1/admin/products/{id}/variants", requireProductsRead(rt.variantHandler.List()))
	router.Handle("GET /api/v1/admin/products/{id}/variants/{variantId}", requireProductsRead(rt.variantHandler.Get()))
	router.Handle("POST /api/v1/admin/products/{id}/variants", requireProductsWrite(rt.variantHandler.Create()))
	router.Handle("PUT /api/v1/admin/products/{id}/variants/{variantId}", requireProductsWrite(rt.variantHandler.Update()))
	router.Handle("GET /api/v1/admin/products/{id}/variants/{variantId}/price", requireProductsRead(rt.productPriceAdmin.Get()))
	router.Handle("PUT /api/v1/admin/products/{id}/variants/{variantId}/price", requireProductsWrite(rt.productPriceAdmin.Update()))
	router.Handle("GET /api/v1/admin/stores/{id}/price-currency", requireProductsRead(rt.priceCurrencyAdmin.Mix()))
	router.Handle("POST /api/v1/admin/stores/{id}/price-currency/relabel", requireProductsWrite(rt.priceCurrencyAdmin.Relabel()))
	router.Handle("GET /api/v1/admin/prices", requireProductsRead(rt.priceGridAdmin.List()))
	router.Handle("PUT /api/v1/admin/prices/batch", requireProductsWrite(rt.priceGridAdmin.SaveBatch()))
	router.Handle("GET /api/v1/admin/products/{id}/bundle-components", requireProductsRead(rt.productCompositionAdmin.ListBundleComponents()))
	router.Handle("POST /api/v1/admin/products/{id}/bundle-components", requireProductsWrite(rt.productCompositionAdmin.AddBundleComponent()))
	router.Handle("DELETE /api/v1/admin/products/{id}/bundle-components/{componentId}", requireProductsWrite(rt.productCompositionAdmin.RemoveBundleComponent()))
	router.Handle("GET /api/v1/admin/products/{id}/grouped-members", requireProductsRead(rt.productCompositionAdmin.ListGroupedMembers()))
	router.Handle("POST /api/v1/admin/products/{id}/grouped-members", requireProductsWrite(rt.productCompositionAdmin.AddGroupedMember()))
	router.Handle("DELETE /api/v1/admin/products/{id}/grouped-members/{memberId}", requireProductsWrite(rt.productCompositionAdmin.RemoveGroupedMember()))
	router.Handle("GET /api/v1/admin/products/{id}/configurable-options", requireProductsRead(rt.productCompositionAdmin.ListConfigurableOptions()))
	router.Handle("PUT /api/v1/admin/products/{id}/configurable-options", requireProductsWrite(rt.productCompositionAdmin.ReplaceConfigurableOptions()))
	router.Handle("GET /api/v1/admin/products/{id}/configurable-variant-bindings", requireProductsRead(rt.productCompositionAdmin.ListConfigurableVariantBindings()))
	router.Handle("PUT /api/v1/admin/products/{id}/configurable-variant-bindings", requireProductsWrite(rt.productCompositionAdmin.ReplaceConfigurableVariantBindings()))
	router.Handle("GET /api/v1/admin/products/{id}/relations", requireProductsRead(rt.productRelationsAdmin.Get()))
	router.Handle("PUT /api/v1/admin/products/{id}/relations", requireProductsWrite(rt.productRelationsAdmin.Put()))
	router.Handle("GET /api/v1/admin/products/{id}/documents", requireProductsRead(rt.productDocumentsAdmin.Get()))
	router.Handle("PUT /api/v1/admin/products/{id}/documents", requireProductsWrite(rt.productDocumentsAdmin.Put()))
	router.Handle("GET /api/v1/admin/products/{id}/linked-eligible-parents", requireProductsRead(rt.linkedEligibilityAdmin.ListParents()))
	router.Handle("POST /api/v1/admin/products/{id}/linked-eligible-parents", requireProductsWrite(rt.linkedEligibilityAdmin.AddParent()))
	router.Handle("DELETE /api/v1/admin/products/{id}/linked-eligible-parents/{parentId}", requireProductsWrite(rt.linkedEligibilityAdmin.RemoveParent()))
	router.Handle("GET /api/v1/admin/products/{id}/linked-eligible-categories", requireProductsRead(rt.linkedEligibilityAdmin.ListCategories()))
	router.Handle("POST /api/v1/admin/products/{id}/linked-eligible-categories", requireProductsWrite(rt.linkedEligibilityAdmin.AddCategory()))
	router.Handle("DELETE /api/v1/admin/products/{id}/linked-eligible-categories/{categoryId}", requireProductsWrite(rt.linkedEligibilityAdmin.RemoveCategory()))
	router.Handle("GET /api/v1/admin/products/{id}/downloadable-files", requireProductsRead(rt.downloadableFileAdmin.ListFiles()))
	router.Handle("POST /api/v1/admin/products/{id}/downloadable-files", requireProductsWrite(rt.downloadableFileAdmin.AttachFile()))
	router.Handle("PUT /api/v1/admin/products/{id}/downloadable-files", requireProductsWrite(rt.downloadableFileAdmin.ReplaceFile()))
	router.Handle("DELETE /api/v1/admin/products/{id}/downloadable-files/{assetId}", requireProductsWrite(rt.downloadableFileAdmin.RemoveFile()))
	router.Handle("GET /api/v1/admin/products/{id}/downloadable-grant-settings", requireProductsRead(rt.downloadableFileAdmin.GetSettings()))
	router.Handle("PUT /api/v1/admin/products/{id}/downloadable-grant-settings", requireProductsWrite(rt.downloadableFileAdmin.PutSettings()))
	router.Handle("DELETE /api/v1/admin/products/{id}/downloadable-grant-settings", requireProductsWrite(rt.downloadableFileAdmin.DeleteSettings()))
	// Unit ids are orderID/variantID and contain "/", so list and current
	// take them as query parameters (PR-1071).
	router.Handle("GET /api/v1/admin/assignments", requireAssignmentsRead(rt.assignmentAdmin.ListByParent()))
	router.Handle("GET /api/v1/admin/assignments/current", requireAssignmentsRead(rt.assignmentAdmin.GetCurrent()))
	router.Handle("POST /api/v1/admin/assignments", requireAssignmentsWrite(rt.assignmentAdmin.Create()))
	router.Handle("POST /api/v1/admin/assignments/{id}/revoke", requireAssignmentsWrite(rt.assignmentAdmin.Revoke()))
	router.Handle("GET /api/v1/admin/download-grants", requireDownloadsRead(rt.downloadGrantAdmin.List()))
	router.Handle("POST /api/v1/admin/download-grants/{id}/revoke", requireDownloadsWrite(rt.downloadGrantAdmin.Revoke()))
	router.Handle("POST /api/v1/admin/download-grants/{id}/reissue", requireDownloadsWrite(rt.downloadGrantAdmin.Reissue()))
	router.Handle("GET /api/v1/admin/vouchers", requireVouchersRead(rt.voucherAdmin.List()))
	router.Handle("GET /api/v1/admin/vouchers/lookup", requireVouchersRead(rt.voucherAdmin.Lookup()))
	router.Handle("GET /api/v1/admin/vouchers/{id}", requireVouchersRead(rt.voucherAdmin.Get()))
	router.Handle("GET /api/v1/admin/vouchers/{id}/redemptions", requireVouchersRead(rt.voucherAdmin.ListRedemptions()))
	router.Handle("GET /api/v1/admin/vouchers/{id}/pdf", requireVouchersRead(rt.voucherAdmin.DownloadPDF()))
	router.Handle("POST /api/v1/admin/vouchers/{id}/redeem", requireVouchersWrite(rt.voucherAdmin.Redeem()))
	router.Handle("POST /api/v1/admin/vouchers/{id}/unredeem", requireVouchersWrite(rt.voucherAdmin.Unredeem()))
	router.Handle("GET /api/v1/admin/products/{id}/voucher-settings", requireProductsRead(rt.voucherSettingsAdmin.Get()))
	router.Handle("PUT /api/v1/admin/products/{id}/voucher-settings", requireProductsWrite(rt.voucherSettingsAdmin.Put()))
	router.Handle("DELETE /api/v1/admin/products/{id}/voucher-settings", requireProductsWrite(rt.voucherSettingsAdmin.Delete()))
	router.Handle("GET /api/v1/admin/stats/overview", requireOrdersRead(rt.statsAdmin.Overview()))
	router.Handle("GET /api/v1/admin/customers", requireCustomersRead(rt.customerAdmin.List()))
	router.Handle("GET /api/v1/admin/customers/{customerId}", requireCustomersRead(rt.customerAdmin.Get()))
	router.Handle("DELETE /api/v1/admin/customers/{customerId}", requireCustomersWrite(rt.customerAdmin.Delete()))
	router.Handle("POST /api/v1/admin/customers/batch", requireCustomersWrite(rt.customerAdmin.Batch()))
	router.Handle("POST /api/v1/admin/customers/{customerId}/revoke-sessions", requireCustomersWrite(rt.customerAdmin.RevokeSessions()))
	router.Handle("GET /api/v1/admin/customers/{customerId}/store-credit", requireCustomersRead(rt.storeCreditAdmin.Get()))
	// Back-in-stock sign-ups hold customer addresses (PR-2114).
	router.Handle("GET /api/v1/admin/back-in-stock", requireCustomersRead(rt.backInStockAdmin.List()))
	router.Handle("GET /api/v1/admin/back-in-stock/export", requireCustomersRead(rt.backInStockAdmin.Export()))
	router.Handle("POST /api/v1/admin/back-in-stock/export", requireCustomersRead(rt.backInStockAdmin.Export()))
	router.Handle("POST /api/v1/admin/back-in-stock/unsubscribe", requireCustomersWrite(rt.backInStockAdmin.Unsubscribe()))
	router.Handle("POST /api/v1/admin/customers/{customerId}/store-credit/issue", requireStoreCreditWrite(rt.storeCreditAdmin.Issue()))
	router.Handle("GET /api/v1/admin/jobs", requireJobsRead(rt.jobAdmin.List()))
	router.Handle("GET /api/v1/admin/jobs/types", requireJobsRead(rt.jobAdmin.Types()))
	router.Handle("POST /api/v1/admin/jobs/batch", requireJobsWrite(rt.jobAdmin.Batch()))
	router.Handle("GET /api/v1/admin/jobs/{id}", requireJobsRead(rt.jobAdmin.Get()))
	router.Handle("POST /api/v1/admin/jobs/{id}/retry", requireJobsWrite(rt.jobAdmin.Retry()))
	router.Handle("POST /api/v1/admin/jobs/{id}/cancel", requireJobsWrite(rt.jobAdmin.Cancel()))
	router.Handle("GET /api/v1/admin/cache/stats", requireCacheRead(rt.cacheAdmin.Stats()))
	router.Handle("GET /api/v1/admin/cache/catalog", requireCacheRead(rt.cacheAdmin.Catalog()))
	router.Handle("GET /api/v1/admin/cache/keys", requireCacheWrite(rt.cacheAdmin.Keys()))
	router.Handle("GET /api/v1/admin/cache/count", requireCacheWrite(rt.cacheAdmin.Count()))
	router.Handle("POST /api/v1/admin/cache/clear", requireCacheClear(rt.cacheAdmin.Clear()))
	router.Handle("POST /api/v1/admin/cache/purge-url", requireCachePurgeURL(rt.cacheAdmin.PurgeURL()))
	router.Handle("POST /api/v1/admin/search/reindex", requireSearchReindex(rt.searchAdmin.Trigger()))
	router.Handle("GET /api/v1/admin/search/reindex", requireSearchReindex(rt.searchAdmin.List()))
	router.Handle("GET /api/v1/admin/search/reindex/{runID}", requireSearchReindex(rt.searchAdmin.Get()))
	router.Handle("GET /api/v1/admin/schedules", requireJobsRead(rt.scheduleAdmin.List()))
	router.Handle("POST /api/v1/admin/schedules/{name}/trigger", requireJobsWrite(rt.scheduleAdmin.Trigger()))
	router.Handle("POST /api/v1/admin/schedules/{name}/enable", requireJobsWrite(rt.scheduleAdmin.Enable()))
	router.Handle("POST /api/v1/admin/schedules/{name}/disable", requireJobsWrite(rt.scheduleAdmin.Disable()))
	router.Handle("GET /api/v1/admin/orders", requireOrdersRead(rt.orderAdmin.List()))
	router.Handle("GET /api/v1/admin/orders/{orderId}", requireOrdersRead(rt.orderAdmin.Get()))
	router.Handle("PUT /api/v1/admin/orders/{orderId}", requireOrdersWrite(rt.orderAdmin.Update()))
	router.Handle("GET /api/v1/admin/orders/{orderId}/shipment", requireOrdersRead(rt.orderAdmin.GetShipment()))
	router.Handle("PUT /api/v1/admin/orders/{orderId}/shipment", requireOrdersWrite(rt.orderAdmin.UpdateShipment()))
	router.Handle("GET /api/v1/admin/orders/{orderId}/download-grants", requireDownloadsRead(rt.downloadGrantAdmin.ListByOrder()))
	router.Handle("GET /api/v1/admin/orders/{orderId}/vouchers", requireVouchersRead(rt.voucherAdmin.ListByOrder()))
	router.Handle("GET /api/v1/admin/orders/{orderId}/vouchers/pdf", requireVouchersRead(rt.voucherAdmin.DownloadOrderPDF()))
	router.Handle("POST /api/v1/admin/orders/{orderId}/vouchers/reissue", requireVouchersWrite(rt.voucherAdmin.Reissue()))
	router.Handle("POST /api/v1/admin/orders/{orderId}/vouchers/resend-email", requireVouchersWrite(rt.voucherAdmin.ResendEmail()))
	router.Handle("GET /api/v1/admin/orders/{orderId}/invoices", requireInvoicesRead(rt.invoiceAdmin.ListByOrder()))
	router.Handle("GET /api/v1/admin/invoices/{invoiceId}/pdf", requireInvoicesRead(rt.invoiceAdmin.DownloadPDF()))
	if rt.refundHandler != nil {
		router.Handle("POST /api/v1/admin/orders/{orderId}/refund", requireOrdersWrite(rt.refundHandler.Refund()))
	}
	router.Handle("GET /api/v1/admin/returns", requireOrdersRead(rt.returnAdmin.List()))
	router.Handle("GET /api/v1/admin/returns/{returnId}", requireOrdersRead(rt.returnAdmin.Get()))
	router.Handle("POST /api/v1/admin/returns/{returnId}/approve", requireOrdersWrite(rt.returnAdmin.Approve()))
	router.Handle("POST /api/v1/admin/returns/{returnId}/reject", requireOrdersWrite(rt.returnAdmin.Reject()))
	router.Handle("POST /api/v1/admin/returns/{returnId}/receive", requireOrdersWrite(rt.returnAdmin.Receive()))
	router.Handle("POST /api/v1/admin/returns/{returnId}/refund", requireOrdersWrite(rt.returnAdmin.Refund()))
	router.Handle("GET /api/v1/admin/reviews", requireProductsRead(rt.reviewAdmin.List()))
	router.Handle("GET /api/v1/admin/reviews/{reviewId}", requireProductsRead(rt.reviewAdmin.Get()))
	router.Handle("POST /api/v1/admin/reviews/batch", requireProductsWrite(rt.reviewAdmin.Batch()))
	router.Handle("POST /api/v1/admin/reviews/{reviewId}/approve", requireProductsWrite(rt.reviewAdmin.Approve()))
	router.Handle("POST /api/v1/admin/reviews/{reviewId}/reject", requireProductsWrite(rt.reviewAdmin.Reject()))
	router.Handle("GET /api/v1/admin/reports/epr", requireProductsRead(rt.eprReportAdmin.Export()))
	router.Handle("GET /api/v1/admin/reports/oss", requireOrdersRead(rt.ossReportAdmin.Export()))
	router.Handle("GET /api/v1/admin/payments", requireOrdersRead(rt.paymentAdmin.List()))
	router.Handle("GET /api/v1/admin/payments/{paymentId}", requireOrdersRead(rt.paymentAdmin.Get()))
	router.Handle("POST /api/v1/admin/payments/{paymentId}/mark-paid", requireOrdersWrite(rt.paymentAdmin.MarkPaid()))
	router.Handle("POST /api/v1/admin/payments/{paymentId}/mark-failed", requireOrdersWrite(rt.paymentAdmin.MarkFailed()))
	router.Handle("GET /api/v1/admin/media", requireMediaRead(rt.mediaHandler.List()))
	router.Handle("POST /api/v1/admin/media", requireMediaWrite(rt.mediaHandler.Upload()))
	router.Handle("POST /api/v1/admin/media/upload", requireMediaWrite(rt.mediaHandler.Upload()))
	router.Handle("POST /api/v1/admin/media/batch", requireMediaWrite(rt.mediaHandler.Batch()))
	router.Handle("DELETE /api/v1/admin/media/{assetId}", requireMediaWrite(rt.mediaHandler.Delete()))
	// Register local media routes only for concrete *localfs.Storage so a
	// wrapper cannot advertise URLs this process does not serve.
	if local, ok := rt.mediaStorage.(*localfs.Storage); ok {
		router.Handle("GET /api/v1/media/local-signed/{token}", local.Handler())
		// Public uploads use Storage.URL() (default /media/...). Private keys
		// share the same disk root and stay on the signed route above.
		if prefix := local.PublicPathPrefix(); prefix != "" {
			router.Handle("GET "+prefix+"/{path...}", local.PublicHandler())
		}
	}
	router.Handle("GET /api/v1/admin/config", requireSettingsRead(rt.configAdmin.Get()))
	// PR-2214: resolved shop regional settings for pages that convert weights.
	router.Handle("GET /api/v1/admin/regional", admin.RequireAnyPermission(rbac.ProductsRead, rbac.ShippingRead, rbac.SettingsRead)(rt.regionalAdmin.Get()))
	router.Handle("PUT /api/v1/admin/config", requireSettingsWrite(rt.configAdmin.Update()))
	router.Handle("POST /api/v1/admin/config/test-email", requireSettingsWrite(rt.configAdmin.TestEmail()))
	router.Handle("GET /api/v1/admin/users", requireSettingsRead(rt.adminUserHandler.List()))
	router.Handle("GET /api/v1/admin/users/{userId}", requireSettingsRead(rt.adminUserHandler.Get()))
	router.Handle("POST /api/v1/admin/users", requireSettingsWrite(rt.adminUserHandler.Create()))
	router.Handle("PUT /api/v1/admin/users/{userId}", requireSettingsWrite(rt.adminUserHandler.Update()))
	router.Handle("POST /api/v1/admin/users/{userId}/reset-password", requireSettingsWrite(rt.adminUserHandler.ResetPassword()))
	router.Handle("GET /api/v1/admin/permissions", requireSettingsRead(rt.adminRoleHandler.Catalog()))
	router.Handle("GET /api/v1/admin/roles", requireSettingsRead(rt.adminRoleHandler.List()))
	router.Handle("GET /api/v1/admin/roles/{role}", requireSettingsRead(rt.adminRoleHandler.Get()))
	router.Handle("PUT /api/v1/admin/roles/{role}", requireSettingsWrite(rt.adminRoleHandler.Update()))
	if cfg.Auth.MFAEnabled {
		router.Handle("GET /api/v1/admin/mfa", requireAuth(rt.adminMFAHandler.Status()))
		router.Handle("POST /api/v1/admin/mfa/enroll", requireAuth(rt.adminMFAHandler.EnrollBegin()))
		router.Handle("POST /api/v1/admin/mfa/enroll/confirm", requireAuth(rt.adminMFAHandler.EnrollConfirm()))
		router.Handle("DELETE /api/v1/admin/mfa", requireAuth(rt.adminMFAHandler.Disable()))
		router.Handle("POST /api/v1/admin/mfa/recovery/regenerate", requireAuth(rt.adminMFAHandler.RegenerateRecoveryCodes()))
	}
	router.Handle("GET /api/v1/admin/audit", requireAuditRead(rt.auditLogAdmin.List()))
	router.Handle("GET /api/v1/admin/audit/export", requireAuditRead(rt.auditLogAdmin.Export()))
	router.Handle("GET /api/v1/admin/audit/facets", requireAuditRead(rt.auditLogAdmin.Facets()))
	router.Handle("GET /api/v1/admin/webhooks/events", requireSettingsRead(rt.webhookEndpointAdmin.Catalog()))
	router.Handle("GET /api/v1/admin/webhooks", requireSettingsRead(rt.webhookEndpointAdmin.List()))
	router.Handle("POST /api/v1/admin/webhooks", requireSettingsWrite(rt.webhookEndpointAdmin.Create()))
	router.Handle("GET /api/v1/admin/webhooks/{id}", requireSettingsRead(rt.webhookEndpointAdmin.Get()))
	router.Handle("PUT /api/v1/admin/webhooks/{id}", requireSettingsWrite(rt.webhookEndpointAdmin.Update()))
	router.Handle("DELETE /api/v1/admin/webhooks/{id}", requireSettingsWrite(rt.webhookEndpointAdmin.Delete()))
	router.Handle("GET /api/v1/admin/integrations/idempotency", requireSettingsRead(rt.integrationIdempotencyAdmin.List()))
	router.Handle("GET /api/v1/admin/integrations/idempotency/{plugin}/{key}", requireSettingsRead(rt.integrationIdempotencyAdmin.Get()))
	router.Handle("POST /api/v1/admin/integrations/idempotency/{plugin}/{key}/replay", requireSettingsRead(rt.integrationIdempotencyAdmin.Replay()))
	router.Handle("GET /api/v1/admin/forms/{name}", requireAuth(rt.schemaHandler.GetForm()))
	router.Handle("GET /api/v1/admin/grids/{name}", requireAuth(rt.schemaHandler.GetGrid()))
	router.Handle("GET /api/v1/admin/pages", requireContentRead(rt.pageAdmin.List()))
	router.Handle("POST /api/v1/admin/pages", requireContentWrite(rt.pageAdmin.Create()))
	router.Handle("POST /api/v1/admin/pages/batch", requireContentWrite(rt.pageAdmin.Batch()))
	router.Handle("PUT /api/v1/admin/pages/{id}", requireContentWrite(rt.pageAdmin.Update()))
	router.Handle("DELETE /api/v1/admin/pages/{id}", requireContentWrite(rt.pageAdmin.Delete()))
	router.Handle("GET /api/v1/admin/menus", requireContentRead(rt.menuAdmin.List()))
	router.Handle("GET /api/v1/admin/menus/{id}", requireContentRead(rt.menuAdmin.Get()))
	router.Handle("PUT /api/v1/admin/menus/{id}", requireContentWrite(rt.menuAdmin.Update()))
	router.Handle("GET /api/v1/admin/content-blocks", requireContentRead(rt.contentBlockAdmin.List()))
	router.Handle("POST /api/v1/admin/content-blocks", requireContentWrite(rt.contentBlockAdmin.Create()))
	router.Handle("POST /api/v1/admin/content-blocks/batch", requireContentWrite(rt.contentBlockAdmin.Batch()))
	router.Handle("GET /api/v1/admin/content-blocks/{id}", requireContentRead(rt.contentBlockAdmin.Get()))
	router.Handle("PUT /api/v1/admin/content-blocks/{id}", requireContentWrite(rt.contentBlockAdmin.Update()))
	router.Handle("DELETE /api/v1/admin/content-blocks/{id}", requireContentWrite(rt.contentBlockAdmin.Delete()))
	router.Handle("GET /api/v1/admin/content-block-targets/{targetType}/{targetKey}", requireContentRead(rt.contentBlockAdmin.GetTarget()))
	router.Handle("PUT /api/v1/admin/content-block-targets/{targetType}/{targetKey}", requireContentWrite(rt.contentBlockAdmin.UpdateTarget()))
	router.Handle("GET /api/v1/admin/email-templates", requireContentRead(rt.emailTemplateAdmin.List()))
	router.Handle("GET /api/v1/admin/email-templates/{name}", requireContentRead(rt.emailTemplateAdmin.Get()))
	router.Handle("PUT /api/v1/admin/email-templates/{name}", requireContentWrite(rt.emailTemplateAdmin.Put()))
	router.Handle("DELETE /api/v1/admin/email-templates/{name}", requireContentWrite(rt.emailTemplateAdmin.Delete()))
	router.Handle("POST /api/v1/admin/email-templates/{name}/preview", requireContentRead(rt.emailTemplateAdmin.Preview()))
	router.Handle("POST /api/v1/admin/email-templates/{name}/test-send", requireContentWrite(rt.emailTemplateAdmin.TestSend()))
	// PR-2239: storefront wording (merchant overrides of pack texts).
	router.Handle("GET /api/v1/admin/wording", requireContentRead(rt.wordingAdmin.Languages()))
	router.Handle("GET /api/v1/admin/wording/{language}", requireContentRead(rt.wordingAdmin.List()))
	router.Handle("PUT /api/v1/admin/wording/{language}", requireContentWrite(rt.wordingAdmin.Put()))
	router.Handle("DELETE /api/v1/admin/wording/{language}", requireContentWrite(rt.wordingAdmin.Delete()))
	router.Handle("GET /api/v1/admin/coupons", requireProductsRead(rt.couponAdmin.List()))
	router.Handle("GET /api/v1/admin/coupons/{id}", requireProductsRead(rt.couponAdmin.Get()))
	router.Handle("POST /api/v1/admin/coupons", requireProductsWrite(rt.couponAdmin.Create()))
	router.Handle("POST /api/v1/admin/coupons/batch", requireProductsWrite(rt.couponAdmin.Batch()))
	router.Handle("PUT /api/v1/admin/coupons/{id}", requireProductsWrite(rt.couponAdmin.Update()))
	router.Handle("DELETE /api/v1/admin/coupons/{id}", requireProductsWrite(rt.couponAdmin.Delete()))
	router.Handle("GET /api/v1/admin/promotions", requireProductsRead(rt.promotionAdmin.List()))
	router.Handle("GET /api/v1/admin/promotions/rule-types", requireProductsRead(rt.promotionAdmin.RuleTypes()))
	router.Handle("GET /api/v1/admin/promotions/{id}", requireProductsRead(rt.promotionAdmin.Get()))
	router.Handle("POST /api/v1/admin/promotions", requireProductsWrite(rt.promotionAdmin.Create()))
	router.Handle("PUT /api/v1/admin/promotions/{id}", requireProductsWrite(rt.promotionAdmin.Update()))
	router.Handle("DELETE /api/v1/admin/promotions/{id}", requireProductsWrite(rt.promotionAdmin.Delete()))
	router.Handle("POST /api/v1/admin/promotions/batch", requireProductsWrite(rt.promotionAdmin.Batch()))
	router.Handle("GET /api/v1/admin/attributes", requireCategoriesRead(rt.attributeAdmin.ListAttributes()))
	router.Handle("GET /api/v1/admin/attribute-languages", requireCategoriesRead(rt.attributeAdmin.OptionLanguages()))
	router.Handle("GET /api/v1/admin/attributes/{code}", requireCategoriesRead(rt.attributeAdmin.GetAttribute()))
	router.Handle("POST /api/v1/admin/attributes", requireCategoriesWrite(rt.attributeAdmin.CreateAttribute()))
	router.Handle("PUT /api/v1/admin/attributes/{code}", requireCategoriesWrite(rt.attributeAdmin.UpdateAttribute()))
	router.Handle("DELETE /api/v1/admin/attributes/{code}", requireCategoriesWrite(rt.attributeAdmin.DeleteAttribute()))
	router.Handle("GET /api/v1/admin/attribute-groups", requireCategoriesRead(rt.attributeAdmin.ListGroups()))
	router.Handle("GET /api/v1/admin/attribute-groups/{code}", requireCategoriesRead(rt.attributeAdmin.GetGroup()))
	router.Handle("POST /api/v1/admin/attribute-groups", requireCategoriesWrite(rt.attributeAdmin.CreateGroup()))
	router.Handle("PUT /api/v1/admin/attribute-groups/{code}", requireCategoriesWrite(rt.attributeAdmin.UpdateGroup()))
	router.Handle("DELETE /api/v1/admin/attribute-groups/{code}", requireCategoriesWrite(rt.attributeAdmin.DeleteGroup()))
	router.Handle("GET /api/v1/admin/extensions/fields", requireExtensionsRead(rt.extensionFieldAdmin.ListFields()))
	router.Handle("GET /api/v1/admin/extensions/option-languages", requireExtensionsRead(rt.extensionFieldAdmin.OptionLanguages()))
	router.Handle("GET /api/v1/admin/extensions/fields/{code}", requireExtensionsRead(rt.extensionFieldAdmin.GetField()))
	router.Handle("POST /api/v1/admin/extensions/fields", requireExtensionsWrite(rt.extensionFieldAdmin.CreateField()))
	router.Handle("PUT /api/v1/admin/extensions/fields/{code}", requireExtensionsWrite(rt.extensionFieldAdmin.UpdateField()))
	router.Handle("DELETE /api/v1/admin/extensions/fields/{code}", requireExtensionsWrite(rt.extensionFieldAdmin.DeleteField()))
	router.Handle("GET /api/v1/admin/extensions/values/{targetType}/{targetID}", requireExtensionsRead(rt.extensionValueAdmin.ListValues()))
	router.Handle("PUT /api/v1/admin/extensions/values/{targetType}/{targetID}", requireExtensionsWrite(rt.extensionValueAdmin.PutValues()))
	router.Handle("DELETE /api/v1/admin/extensions/values/{targetType}/{targetID}/{fieldCode}", requireExtensionsWrite(rt.extensionValueAdmin.DeleteValue()))
	router.Handle("GET /api/v1/admin/products/{id}/extensions", requireExtensionsRead(rt.extensionValueAdmin.ListProductExtensions()))
	router.Handle("PUT /api/v1/admin/products/{id}/extensions", requireExtensionsWrite(rt.extensionValueAdmin.PutProductExtensions()))
	router.Handle("GET /api/v1/admin/extensions/hooks", requireExtensionsRead(rt.extensionHookAdmin.ListHooks()))
	router.Handle("GET /api/v1/admin/extensions/slots", requireExtensionsRead(rt.extensionSlotAdmin.ListSlots()))
	router.Handle("GET /api/v1/admin/extensions/ports", requireExtensionsRead(rt.extensionPortAdmin.ListPorts()))
	router.Handle("GET /api/v1/admin/inventory", requireProductsRead(rt.inventoryAdmin.List()))
	router.Handle("PUT /api/v1/admin/inventory/{variantId}", requireProductsWrite(rt.inventoryAdmin.Adjust()))
	router.Handle("PUT /api/v1/admin/inventory/batch", requireProductsWrite(rt.inventoryAdmin.SaveBatch()))
	// PR-1982: shop and product stock rules (backorders).
	router.Handle("GET /api/v1/admin/stock-settings", requireSettingsRead(rt.stockSettingsAdmin.GetShop()))
	router.Handle("PUT /api/v1/admin/stock-settings", requireSettingsWrite(rt.stockSettingsAdmin.UpdateShop()))
	router.Handle("GET /api/v1/admin/products/{id}/stock-settings", requireProductsRead(rt.stockSettingsAdmin.GetProduct()))
	router.Handle("PUT /api/v1/admin/products/{id}/stock-settings", requireProductsWrite(rt.stockSettingsAdmin.UpdateProduct()))
	router.Handle("GET /api/v1/admin/stores", requireSettingsRead(rt.storeAdmin.List()))
	router.Handle("POST /api/v1/admin/stores", requireSettingsWrite(rt.storeAdmin.Create()))
	router.Handle("PUT /api/v1/admin/stores/{id}", requireSettingsWrite(rt.storeAdmin.Update()))
	router.Handle("POST /api/v1/admin/stores/{id}/copy", requireSettingsWrite(rt.storeAdmin.Copy()))

	router.Handle("GET /api/v1/admin/store-identity", requireSettingsRead(rt.storeIdentityAdmin.GetIdentity()))
	router.Handle("PUT /api/v1/admin/store-identity", requireSettingsWrite(rt.storeIdentityAdmin.PutIdentity()))
	router.Handle("GET /api/v1/admin/store-addresses", requireSettingsRead(rt.storeIdentityAdmin.ListAddresses()))
	router.Handle("GET /api/v1/admin/store-addresses/{role}", requireSettingsRead(rt.storeIdentityAdmin.GetAddress()))
	router.Handle("PUT /api/v1/admin/store-addresses/{role}", requireSettingsWrite(rt.storeIdentityAdmin.PutAddress()))
	router.Handle("GET /api/v1/admin/tax-identifiers", requireSettingsRead(rt.storeIdentityAdmin.ListTaxIdentifiers()))
	router.Handle("PUT /api/v1/admin/tax-identifiers", requireSettingsWrite(rt.storeIdentityAdmin.PutTaxIdentifier()))
	router.Handle("DELETE /api/v1/admin/tax-identifiers", requireSettingsWrite(rt.storeIdentityAdmin.DeleteTaxIdentifier()))
	router.Handle("GET /api/v1/admin/tax-identifier-types", requireSettingsRead(rt.storeIdentityAdmin.ListTaxIdentifierTypes()))

	router.Handle("GET /api/v1/admin/themes", requireSettingsRead(rt.themesAdmin.List()))
	router.Handle("GET /api/v1/admin/themes/{code}/screenshot", requireSettingsRead(rt.themesAdmin.Screenshot()))
	router.Handle("PUT /api/v1/admin/themes/active", requireSettingsWrite(rt.themesAdmin.Activate()))

	router.Handle("GET /api/v1/admin/site-identity", requireSettingsRead(rt.siteIdentityAdmin.Get()))
	router.Handle("PUT /api/v1/admin/site-identity", requireSettingsWrite(rt.siteIdentityAdmin.Put()))
	router.Handle("GET /api/v1/admin/tax-rates", requireSettingsRead(rt.taxRateAdmin.List()))
	router.Handle("PUT /api/v1/admin/tax-rates", requireSettingsWrite(rt.taxRateAdmin.Save()))
	router.Handle("DELETE /api/v1/admin/tax-rates/{id}", requireSettingsWrite(rt.taxRateAdmin.Delete()))

	// Plugin admin routes (permission-guarded; registered during plugin Init).
	// Use TryHandle so a conflicting or malformed pattern fails startup instead of panicking.
	for _, route := range rt.pluginApp.AdminRoutes() {
		if err := router.TryHandle(route.Pattern, admin.RequirePermission(route.Permission)(route.Handler)); err != nil {
			return nil, fmt.Errorf("register plugin admin route: %w", err)
		}
	}

	// Checkout method settings: shipping.* for shipping, settings.* for payment.
	methodKindRead := admin.RequireKindPermission(checkoutMethodKindFromQuery, rbac.ShippingRead, rbac.SettingsRead)
	methodKindWrite := admin.RequireKindPermission(checkoutMethodKindFromPath, rbac.ShippingWrite, rbac.SettingsWrite)
	router.Handle("GET /api/v1/admin/checkout-methods", methodKindRead(rt.checkoutMethodAdmin.List()))
	router.Handle("PUT /api/v1/admin/checkout-methods/{kind}/{code}", methodKindWrite(rt.checkoutMethodAdmin.Update()))

	// Shipping zone admin routes.
	router.Handle("GET /api/v1/admin/shipping/zones", requireShippingRead(rt.shippingZoneAdmin.ListZones()))
	router.Handle("POST /api/v1/admin/shipping/zones", requireShippingWrite(rt.shippingZoneAdmin.CreateZone()))
	router.Handle("PUT /api/v1/admin/shipping/zones/{id}", requireShippingWrite(rt.shippingZoneAdmin.UpdateZone()))
	router.Handle("DELETE /api/v1/admin/shipping/zones/{id}", requireShippingWrite(rt.shippingZoneAdmin.DeleteZone()))
	router.Handle("GET /api/v1/admin/shipping/zones/{id}/rates", requireShippingRead(rt.shippingZoneAdmin.ListRates()))
	router.Handle("POST /api/v1/admin/shipping/zones/{id}/rates", requireShippingWrite(rt.shippingZoneAdmin.CreateRate()))
	router.Handle("PUT /api/v1/admin/shipping/zones/{zoneId}/rates/{rateId}", requireShippingWrite(rt.shippingZoneAdmin.UpdateRate()))
	router.Handle("DELETE /api/v1/admin/shipping/zones/{zoneId}/rates/{rateId}", requireShippingWrite(rt.shippingZoneAdmin.DeleteRate()))

	// Cart routes (guest-capable; ownership enforced in cart service).
	router.Handle("POST /api/v1/carts", rt.cartHandler.Create())
	router.Handle("GET /api/v1/carts/{cartId}", rt.cartHandler.Get())
	router.Handle("POST /api/v1/carts/{cartId}/items", rt.cartHandler.AddItem())
	router.Handle("PUT /api/v1/carts/{cartId}/items/{variantId}", rt.cartHandler.UpdateItem())
	router.Handle("DELETE /api/v1/carts/{cartId}/items/{variantId}", rt.cartHandler.RemoveItem())
	router.Handle("POST /api/v1/carts/{cartId}/coupon", rt.cartHandler.ApplyCoupon())
	router.Handle("DELETE /api/v1/carts/{cartId}/coupon", rt.cartHandler.RemoveCoupon())

	// Checkout route (guest-capable when contact_email is provided).
	router.Handle("POST /api/v1/checkout", rt.checkoutHandler.StartCheckout())

	// Order routes (behind RequireAuth).
	router.Handle("GET /api/v1/orders", requireAuth(rt.orderHandler.List()))
	router.Handle("GET /api/v1/orders/{orderId}", requireAuth(rt.orderHandler.Get()))
	router.Handle("GET /api/v1/orders/{orderId}/returns", requireAuth(rt.returnAccount.ListByOrder()))
	router.Handle("GET /api/v1/orders/{orderId}/returnable-lines", requireAuth(rt.returnAccount.ReturnableLines()))
	router.Handle("POST /api/v1/orders/{orderId}/returns", requireAuth(rt.returnAccount.Request()))

	// Account routes (behind RequireAuth).
	router.Handle("GET /api/v1/account/returns", requireAuth(rt.returnAccount.List()))
	router.Handle("GET /api/v1/account/returns/{returnId}", requireAuth(rt.returnAccount.Get()))
	router.Handle("POST /api/v1/account/returns/{returnId}/cancel", requireAuth(rt.returnAccount.Cancel()))
	router.Handle("GET /api/v1/account/assignment-parents", requireAuth(rt.assignmentAccount.ListParents()))
	router.Handle("GET /api/v1/account/assignments", requireAuth(rt.assignmentAccount.GetCurrent()))
	router.Handle("POST /api/v1/account/assignments", requireAuth(rt.assignmentAccount.Assign()))
	router.Handle("POST /api/v1/account/downloads/{grantID}", requireAuth(rt.downloadAccount.Deliver()))
	router.Handle("GET /api/v1/account/consent", requireAuth(rt.accountHandler.GetConsent()))
	router.Handle("GET /api/v1/account/store-credit", requireAuth(rt.storeCreditAccount.GetBalance()))
	router.Handle("PUT /api/v1/account/consent", requireAuth(rt.accountHandler.UpdateConsent()))
	router.Handle("GET /api/v1/account/data", requireAuth(rt.accountHandler.GetData()))
	router.Handle("GET /api/v1/account/export", requireAuth(rt.accountHandler.Export()))
	router.Handle("DELETE /api/v1/account", requireAuth(rt.accountHandler.Delete()))
	addressHandler := storefront.NewAddressHandler(rt.repos.customerAddressRepo)
	router.Handle("GET /api/v1/account/addresses", requireAuth(addressHandler.List()))
	router.Handle("POST /api/v1/account/addresses", requireAuth(addressHandler.Create()))
	router.Handle("PUT /api/v1/account/addresses/{addressId}", requireAuth(addressHandler.Update()))
	router.Handle("POST /api/v1/account/addresses/{addressId}/default", requireAuth(addressHandler.SetDefault()))
	router.Handle("DELETE /api/v1/account/addresses/{addressId}", requireAuth(addressHandler.Delete()))

	// Shipping rates (behind RequireAuth — used during checkout).
	router.Handle("GET /api/v1/store/identity", rt.storeIdentityHandler.Get())
	router.Handle("GET /api/v1/shipping/rates", requireAuth(rt.shippingRates.List()))
	router.Handle("GET /api/v1/checkout/payment-methods", requireAuth(storefront.PaymentMethods(rt.methodAvailability, rt.cartService, rt.checkoutService)))

	// Payment webhook (public — called by external payment providers).
	// Stripe-specific route first (exact match takes priority over {provider}).
	if rt.stripeWebhook != nil {
		router.HandleFunc("POST /api/v1/payments/webhook/stripe", rt.stripeWebhook.Handle())
	}
	router.HandleFunc("POST /api/v1/payments/webhook/{provider}", rt.paymentWebhook.Handle())

	// Admin SPA — embedded static files served at /admin.
	adminHandler, adminErr := admin.NewAdminHandler()
	if adminErr != nil {
		return nil, fmt.Errorf("admin handler: %w", adminErr)
	}
	adminWithSetup := shophttp.SetupGate(rt.setupService, adminHandler)
	router.Handle("GET /admin", adminWithSetup)
	router.Handle("GET /admin/{path...}", adminWithSetup)

	// Storefront SSR routes (optional, gated by frontend.enabled and not headless).
	var sfHandler *storefront.StorefrontHandler
	if cfg.Frontend.StorefrontHTML() {
		themeOpts := []domtheme.Option{
			domtheme.WithSlotSource(slotRegistryThemeSource{reg: rt.slotRegistry}),
			// Fragment paths / htmx markup live in the storefront adapter, not domain.
			domtheme.WithFragment(storefront.FragmentTemplateFunc(config.DevModeEnabled())),
		}
		if rt.messageCatalog != nil {
			// t / tn in every store's theme read the shop wording (PR-2232).
			themeOpts = append(themeOpts, domtheme.WithMessages(rt.messageCatalog))
		}
		themeLoadPath := strings.TrimSpace(rt.resolvedThemePath)
		if themeLoadPath == "" {
			themeLoadPath = cfg.Frontend.ThemePath
		}
		themeEngine, thErr := themeapp.Load(themeLoadPath, themeOpts...)
		if thErr != nil {
			return nil, fmt.Errorf("theme load: %w", thErr)
		}
		sfHandler = storefront.NewStorefrontHandler(themeEngine, rt.repos.productRepo, rt.repos.categoryRepo, rt.pdp, rt.plp, rt.searchEngine).
			WithVisibilityFacts(rt.visibilityFacts, rt.visibilityOpts).
			WithWordingOverrides(rt.wording).
			WithBus(rt.bus).
			WithLegalConfig(rt.repos.configRepo).
			WithShelfTax(appPricing.NewShelfTaxResolver(rt.repos.taxRateRepo, rt.repos.configRepo)).
			WithStoreIdentity(rt.storeIdentitySvc).
			WithSiteIdentity(rt.siteIdentitySvc).
			WithMenus(rt.repos.menuRepo, rt.menuResolver).
			WithContentBlocks(rt.repos.contentBlockRepo, rt.blockResolver, rt.repos.pageRepo).
			WithCart(rt.repos.variantRepo, rt.cartService).
			WithStockRules(rt.repos.stockRepo, rt.stockRules).
			WithZeroStockDisplay(rt.stockRules).
			WithInStockFilter(rt.stockRules).
			WithBackInStock(rt.backInStock).
			WithBundleComponents(rt.repos.bundleComponentRepo).
			WithConfigurable(rt.repos.configurableOptionRepo, rt.configurableBindingService).
			WithConfigurablePrices(rt.repos.priceRepo).
			WithConfigurablePriceHistory(rt.repos.priceHistoryRepo).
			WithExtensions(extensionApp.AsValueAPI(rt.extensionValueService)).
			WithOrderLineHooks(rt.hookRegistry).
			WithCheckout(rt.methodAvailability, rt.payRegistry, rt.checkoutService).
			WithPaymentAvailability(rt.methodAvailability).
			WithShippingZones(rt.repos.zoneRepo).
			WithPublicBaseURL(cfg.Server.PublicBaseURL).
			WithCheckoutFlashSecret(rt.jwtSecretStr).
			WithAccount(rt.authService, rt.repos.orderRepo, rt.accountService).
			WithTrustedProxies(cfg.RateLimit.TrustedProxies...).
			WithReturns(rt.returnService).
			WithAccountProfile(rt.repos.customerAddressRepo, rt.repos.consentRepo).
			WithAssets(rt.assetRegistry).
			WithLayeredNavAttributes(rt.attributeStore).
			WithAdvancedSearchAttributes(rt.attributeStore).
			WithProductAttributes(rt.attributeStore).
			WithImageRenditions(rt.mediaService).
			WithSimilarProducts(catalogApp.NewSimilarProducts(rt.repos.productRepo, rt.repos.configRepo).WithVisibility(rt.visibilityFacts, rt.visibilityOpts)).
			WithProductRelations(rt.productRelations).
			WithProductDocuments(rt.productDocuments).
			WithCSPEnabled(cfg.Frontend.CSPEnabled)
		sfHandler = attachStorefrontClaimAPI(sfHandler, rt, cfg)
		if cfg.Cache.FullPage.Enabled && rt.appCache != nil {
			ttl, err := time.ParseDuration(cfg.Cache.FullPage.TTL)
			if err != nil || ttl <= 0 {
				return nil, fmt.Errorf("cache.full_page.ttl: %q", cfg.Cache.FullPage.TTL)
			}
			var routeTTL map[string]time.Duration
			if len(cfg.Cache.FullPage.RouteTTL) > 0 {
				routeTTL = make(map[string]time.Duration, len(cfg.Cache.FullPage.RouteTTL))
				for k, raw := range cfg.Cache.FullPage.RouteTTL {
					d, err := time.ParseDuration(raw)
					if err != nil {
						return nil, fmt.Errorf("cache.full_page.route_ttl[%q]: %w", k, err)
					}
					if d <= 0 {
						return nil, fmt.Errorf("cache.full_page.route_ttl[%q]: must be > 0", k)
					}
					routeTTL[k] = d
				}
			}
			expose := cfg.Cache.FullPage.ExposeHeader || config.DevModeEnabled()
			sfHandler.WithFullPageCache(rt.appCache, ttl, expose, routeTTL)
			if rt.fpcObs != nil {
				sfHandler.WithFPCObserver(rt.fpcObs)
			}
		}
		if rt.cacheAdminService != nil {
			rt.cacheAdminService.RegisterL1(cacheApp.L1Source{
				Name: "storefront.category_nav",
				Snap: func() (int, int64, int64) {
					s := sfHandler.CategoryNavCacheSnapshot()
					return s.Entries, s.Hits, s.Misses
				},
				Clear: sfHandler.ClearCategoryNavCache,
			})
		}
		router.Handle("GET /static/{path...}", themefs.StaticHandler(sfHandler.ThemeStaticRoots, config.DevModeEnabled()))

		clearThemeCaches := func() error {
			sfHandler.ClearCategoryNavCache()
			if rt.appCache == nil {
				return nil
			}
			return rt.appCache.DeleteByPrefix(context.Background(), "fpc:")
		}

		// One engine per store with its own active theme (PR-2220); the
		// rest use the default store's engine loaded above.
		themes := &storefrontThemes{
			handler:        sfHandler,
			opts:           themeOpts,
			strictMarkers:  cfg.Frontend.StrictSlotMarkers,
			devMode:        config.DevModeEnabled(),
			parentCtx:      serveCtx,
			slots:          rt.slotRegistry,
			clearCaches:    clearThemeCaches,
			log:            log,
			defaultStoreID: rt.defaultStoreID,
			paths:          map[string]string{},
			codes:          map[string]string{},
			cancel:         map[string]context.CancelFunc{},
			gen:            map[string]uint64{},
		}
		bootThemeCode := ""
		if rt.themeCatalog != nil {
			if active, err := rt.themeCatalog.Resolve(context.Background(), rt.defaultStoreID); err == nil {
				bootThemeCode = active.Code
			}
		}
		themes.bootDefault(themeLoadPath, bootThemeCode)
		if rt.themeCatalog != nil && rt.defaultStoreID != "" {
			stores, err := rt.repos.storeRepo.FindAll(context.Background())
			if err != nil {
				return nil, fmt.Errorf("theme resolve: stores: %w", err)
			}
			if err := themes.bootStores(context.Background(), stores, rt.themeCatalog); err != nil {
				return nil, err
			}
		}
		if rt.themesAdmin != nil {
			rt.themesAdmin.OnActivated = themes.activated
		}
		router.HandleFunc("GET /cart", sfHandler.Cart())
		router.HandleFunc("GET /account/login", sfHandler.Login())
		router.HandleFunc("POST /account/login", sfHandler.Login())
		router.HandleFunc("GET /account/register", sfHandler.Register())
		router.HandleFunc("POST /account/register", sfHandler.Register())
		router.HandleFunc("GET /account/verify-email", sfHandler.AccountVerifyEmail())
		router.HandleFunc("POST /account/logout", sfHandler.Logout())
		router.HandleFunc("GET /account/orders", sfHandler.AccountOrders())
		router.HandleFunc("GET /account/orders/claim", sfHandler.AccountOrdersClaim())
		router.HandleFunc("POST /account/orders/claim", sfHandler.AccountOrdersClaim())
		router.HandleFunc("POST /account/orders/attach-guest", sfHandler.AccountOrdersAttachGuest())
		router.HandleFunc("GET /account/orders/{orderId}", sfHandler.AccountOrderDetail())
		router.HandleFunc("POST /account/orders/{orderId}/returns", sfHandler.AccountOrderReturnRequest())
		router.HandleFunc("GET /account/returns", sfHandler.AccountReturns())
		router.HandleFunc("POST /account/returns/{returnId}/cancel", sfHandler.AccountReturnCancel())
		router.HandleFunc("GET /account/profile", sfHandler.AccountProfile())
		router.HandleFunc("POST /account/profile", sfHandler.AccountProfile())
		router.HandleFunc("GET /account/addresses", sfHandler.AccountAddresses())
		router.HandleFunc("POST /account/addresses", sfHandler.AccountAddressCreate())
		router.HandleFunc("POST /account/addresses/{addressId}", sfHandler.AccountAddressUpdate())
		router.HandleFunc("POST /account/addresses/{addressId}/default", sfHandler.AccountAddressSetDefault())
		router.HandleFunc("POST /account/addresses/{addressId}/delete", sfHandler.AccountAddressDelete())
		router.HandleFunc("GET /account/preferences", sfHandler.AccountPreferences())
		router.HandleFunc("POST /account/preferences", sfHandler.AccountPreferences())
		router.HandleFunc("GET /account/security", sfHandler.AccountSecurity())
		router.HandleFunc("GET /account/security/verify", sfHandler.AccountSecurityVerify())
		router.HandleFunc("POST /account/security/verify", sfHandler.AccountSecurityVerify())
		router.HandleFunc("POST /account/security/password", sfHandler.AccountPassword())
		router.HandleFunc("POST /account/security/email", sfHandler.AccountEmailChange())
		router.HandleFunc("GET /account/security/email/confirm", sfHandler.AccountEmailChangeConfirm())
		router.HandleFunc("POST /account/security/delete", sfHandler.AccountDelete())
		router.HandleFunc("POST /account/profile/password", sfHandler.AccountPassword())
		router.HandleFunc("POST /account/profile/delete", sfHandler.AccountDelete())
		router.HandleFunc("GET /checkout/address", sfHandler.CheckoutAddress())
		router.HandleFunc("GET /checkout/shipping", sfHandler.CheckoutShipping())
		router.HandleFunc("POST /checkout/shipping", sfHandler.CheckoutShipping())
		router.HandleFunc("GET /checkout/payment", sfHandler.CheckoutPayment())
		router.HandleFunc("POST /checkout/payment", sfHandler.CheckoutPayment())
		router.HandleFunc("GET /checkout/confirm", sfHandler.CheckoutConfirm())
		router.HandleFunc("POST /checkout/confirm", sfHandler.CheckoutConfirm())
		router.HandleFunc("GET /checkout/payment/return", sfHandler.CheckoutPaymentReturn())
		router.HandleFunc("GET /fragments/cart-count", sfHandler.CartCountFragment())
		router.HandleFunc("GET /fragments/mini-cart", sfHandler.MiniCartFragment())
		router.HandleFunc("GET /fragments/csrf", sfHandler.CSRFFragment())
		router.HandleFunc("GET /fragments/greeting", sfHandler.GreetingFragment())
		router.HandleFunc("GET /fragments/recently-viewed", sfHandler.RecentlyViewedFragment())
		router.HandleFunc("GET /fragments/search-suggest", sfHandler.SearchSuggestFragment())
		router.HandleFunc("GET /{$}", sfHandler.Home())
		router.HandleFunc("GET /pages/{slug}", sfHandler.CMSPage())
		router.HandleFunc("GET /categories", sfHandler.Categories())
		router.HandleFunc("GET /categories/{slug}", sfHandler.Category())
		router.HandleFunc("GET /storefront/csrf", sfHandler.StorefrontCSRF())
		router.HandleFunc("POST /storefront/cart/items", sfHandler.AddToStorefrontCartJSON())
		router.HandleFunc("PUT /storefront/cart/items/{variantId}", sfHandler.UpdateStorefrontCartJSON())
		router.HandleFunc("DELETE /storefront/cart/items/{variantId}", sfHandler.RemoveStorefrontCartJSON())
		router.HandleFunc("POST /cart/add", sfHandler.AddToCart())
		// PR-1984: back-in-stock alerts (plain forms, no JS).
		router.HandleFunc("POST /back-in-stock", sfHandler.BackInStockSubscribe())
		router.HandleFunc("GET /back-in-stock/confirm", sfHandler.BackInStockConfirm())
		router.HandleFunc("POST /back-in-stock/confirm", sfHandler.BackInStockConfirm())
		router.HandleFunc("GET /back-in-stock/unsubscribe", sfHandler.BackInStockUnsubscribe())
		router.HandleFunc("POST /back-in-stock/unsubscribe", sfHandler.BackInStockUnsubscribe())
		router.HandleFunc("POST /cart/update", sfHandler.UpdateCart())
		router.HandleFunc("POST /cart/remove", sfHandler.RemoveCartItem())
		router.HandleFunc("POST /fragments/cart/add", sfHandler.AddToCart())
		router.HandleFunc("POST /fragments/cart/update", sfHandler.UpdateCart())
		router.HandleFunc("POST /fragments/cart/remove", sfHandler.RemoveCartItem())
		router.HandleFunc("GET /products", sfHandler.Products())
		router.HandleFunc("GET /products/{slug}", sfHandler.Product())
		router.HandleFunc("GET /search", sfHandler.Search())
	}

	if sfHandler == nil {
		sfHandler = attachStorefrontClaimAPI(storefront.NewStorefrontHandler(nil, rt.repos.productRepo, rt.repos.categoryRepo, rt.pdp, rt.plp, rt.searchEngine).
			WithBundleComponents(rt.repos.bundleComponentRepo), rt, cfg)
	}
	// Guest order claim routes (public, no auth required). Available with or without SSR.
	router.HandleFunc("POST /api/v1/orders/claim-search", sfHandler.ClaimOrderSearch())
	router.HandleFunc("POST /api/v1/orders/claim-register", sfHandler.ClaimLink())

	// URL rewrite resolution: least-specific route, only reached when no
	// route registered above matches. Looks up the raw request path in the
	// url_rewrites table (kept current by rewrite.Subscriber on product/
	// category/page create/update/delete) and, on a match, returns the
	// resolved entity type + ID as JSON — callers (frontend, API composers)
	// decide how to render or redirect from there, per the original design
	// in PR-089 (storefront rewrite resolver). On no match, 404.
	// frontend.enabled=false: GET / names the switch (PR-1966). Headless mode
	// (enabled, mode=headless) is a deliberate choice and keeps the plain 404.
	rewriteHandler := storefront.NewRewriteHandler()
	if !cfg.Frontend.Enabled {
		rewriteHandler = rewriteHandler.WithStorefrontOffHint()
	}
	router.Handle("GET /{path...}", shophttp.ResolverMiddleware(rt.repos.rewriteRepo, log)(rewriteHandler.Resolve()))

	// Probes skip the store/auth stack (hung DB must not block liveness).
	// Cheap middleware is applied to probe handlers only — not re-wrapped around the app.
	// /readyz keeps a dedicated per-IP limiter (probes sit outside RateLimitMiddleware).
	wrapProbe := func(h http.Handler) http.Handler {
		return shophttp.RecoveryMiddleware(log)(
			shophttp.SecurityHeadersMiddleware(cfg.RateLimit.TrustedProxies...)(
				shophttp.RequestIDMiddleware()(
					shophttp.LoggingMiddleware(log)(h),
				),
			),
		)
	}
	readyHandler := shophttp.ReadyProbeLimitMiddleware(
		cfg.RateLimit.TrustedProxies,
		cfg.RateLimit.Default.Rate,
		cfg.RateLimit.Default.Burst,
		log,
	)(shophttp.ReadyHandler(conn))

	return shophttp.MountProbes(
		wrapProbe(shophttp.HealthHandler()),
		wrapProbe(readyHandler),
		router.Handler(),
	), nil
}

func attachStorefrontClaimAPI(sf *storefront.StorefrontHandler, rt *serveRuntime, cfg *config.Config) *storefront.StorefrontHandler {
	orders, auther := claimAttachDeps(rt)
	claimService := orderApp.NewClaimService(orders)
	linkService := orderApp.NewLinkOrderService(orders, auther, rt.jwtIssuer).
		WithVouchers(rt.voucherService).
		WithTxStarter(rt.db)
	sf = sf.
		WithOrderClaim(claimService).
		WithOrderLinker(storefront.NewStorefrontOrderLinkerAdapter(linkService)).
		WithAccountSecurity(rt.jwtSecretStr, 10*time.Minute)
	if rt.repos != nil && rt.repos.customerRepo != nil {
		// Existing-account claim of guest orders (PR-1996).
		linkService.WithCustomers(rt.repos.customerRepo)
		sf = sf.WithGuestOrderAttacher(storefront.NewStorefrontGuestOrderAttacher(linkService))
	}
	if strings.TrimSpace(cfg.Server.PublicBaseURL) != "" {
		// Same TTL orderClaimToken writes into ExpiresAt and claim mail advertises.
		sf = sf.WithAccountSecurityEmailLinks(cfg.Server.PublicBaseURL, storefront.OrderClaimEmailTokenTTL)
	}
	return sf.WithOrderClaimEmailer(newStorefrontOrderClaimEmailer(sf, rt, cfg))
}

// claimAttachDeps resolves order/auth deps for claim wiring. Test overrides
// (claimAPIOrders / claimAPIAuther) win when set; otherwise production repos.
func claimAttachDeps(rt *serveRuntime) (domainOrder.OrderRepository, orderApp.OrderAuther) {
	var orders domainOrder.OrderRepository
	if rt.repos != nil {
		orders = rt.repos.orderRepo
	}
	if rt.claimAPIOrders != nil {
		orders = rt.claimAPIOrders
	}
	var auther orderApp.OrderAuther = rt.authService
	if rt.claimAPIAuther != nil {
		auther = rt.claimAPIAuther
	}
	return orders, auther
}

// newStorefrontOrderClaimEmailer builds the claim mailer using the verifier TTL
// already configured on sf (attachStorefrontClaimAPI must call this after
// WithAccountSecurity / WithAccountSecurityEmailLinks).
func newStorefrontOrderClaimEmailer(sf *storefront.StorefrontHandler, rt *serveRuntime, cfg *config.Config) storefrontOrderClaimEmailer {
	var brand storeidentity.EmailBrandSource
	var mailer mail.Mailer
	var templates *mail.Templates
	var layout mail.Layout
	if rt != nil {
		mailer = rt.mailer
		templates = rt.mailTemplates
		layout = rt.emailLayout
		// Typed-nil *StoreRepo in an interface is non-nil; only wire brand
		// when the concrete repo pointer is present.
		if rt.repos != nil && rt.repos.storeRepo != nil {
			brand = storeidentity.EmailBrandSource{
				Identity: rt.storeIdentitySvc,
				Stores:   rt.repos.storeRepo,
				Config:   rt.repos.configRepo,
				Site:     rt.siteIdentitySvc,
			}
		}
	}
	tokenTTL := storefront.DefaultSecurityEmailTokenTTL
	if sf != nil {
		tokenTTL = sf.SecurityEmailTokenTTL()
	}
	publicBase := ""
	if cfg != nil {
		publicBase = strings.TrimRight(strings.TrimSpace(cfg.Server.PublicBaseURL), "/")
	}
	var overrides mail.OverrideSource
	var resolveFn func(context.Context) (storeID, locale string, err error)
	if rt != nil && rt.repos != nil && rt.repos.emailTemplateRepo != nil {
		overrides = mail.RepoOverrideSource{Repo: rt.repos.emailTemplateRepo}
	}
	if rt != nil && rt.repos != nil && rt.repos.storeRepo != nil {
		resolveFn = defaultStoreIDAndLocale(rt.repos.storeRepo)
	}
	return storefrontOrderClaimEmailer{
		mailer:    mailer,
		claimURL:  storefrontClaimPageURL(cfg),
		storeURL:  publicBase,
		templates: templates,
		layout:    layout,
		overrides: overrides,
		resolve:   resolveFn,
		brand:     brand,
		tokenTTL:  tokenTTL,
	}
}

func checkoutMethodKindFromQuery(r *http.Request) string { return r.URL.Query().Get("kind") }
func checkoutMethodKindFromPath(r *http.Request) string  { return r.PathValue("kind") }
