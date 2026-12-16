// admin.js — Admin SPA scaffold (vanilla JS, no build step)
(function () {
    "use strict";

    var TOKEN_KEY = "shopanda_admin_token";
    var ADMIN_SCOPE_KEY = "shopanda_admin_scope";
    var LOGIN_MESSAGE_KEY = "shopanda_admin_login_message";
    var API_BASE = "/api/v1";
    var ADMIN_STORE_HEADER = "X-Admin-Store-ID";
    var ADMIN_LANGUAGE_HEADER = "X-Admin-Language";
    var ADMIN_CURRENCY_HEADER = "X-Admin-Currency";

    var currentUser = null;
    var adminScopeStores = [];
    var adminScope = loadAdminScope();

    // --- Auth helpers ---

    function getToken() {
        return localStorage.getItem(TOKEN_KEY);
    }

    function setToken(token) {
        localStorage.setItem(TOKEN_KEY, token);
    }

    function clearToken() {
        localStorage.removeItem(TOKEN_KEY);
    }

    function setLoginMessage(message) {
        try {
            sessionStorage.setItem(LOGIN_MESSAGE_KEY, message || "");
        } catch (err) {
            // best effort
        }
    }

    function popLoginMessage() {
        try {
            var message = sessionStorage.getItem(LOGIN_MESSAGE_KEY) || "";
            sessionStorage.removeItem(LOGIN_MESSAGE_KEY);
            return message;
        } catch (err) {
            return "";
        }
    }

    function isAuthenticated() {
        return !!getToken();
    }

    function buildHeaders(headers) {
        var out = headers || {};
        var token = getToken();
        if (token) {
            out.Authorization = "Bearer " + token;
        }
        if (adminScope.store_id) {
            out[ADMIN_STORE_HEADER] = adminScope.store_id;
        }
        if (adminScope.language) {
            out[ADMIN_LANGUAGE_HEADER] = adminScope.language;
        }
        if (adminScope.currency) {
            out[ADMIN_CURRENCY_HEADER] = adminScope.currency;
        }
        return out;
    }

    function api(url, options) {
        options = options || {};
        var headers = buildHeaders(options.headers || {});
        headers["Content-Type"] = "application/json";
        options.headers = headers;
        return fetch(API_BASE + url, options).then(function (res) {
            if (res.status === 401) {
                clearToken();
                setLoginMessage("Your session expired. Sign in again to continue.");
                navigateTo("/admin");
                return Promise.reject(new Error("unauthorized"));
            }
            return res.json();
        });
    }

    function apiDelete(url) {
        var headers = buildHeaders({ "Content-Type": "application/json" });
        return fetch(API_BASE + url, { method: "DELETE", headers: headers }).then(function (res) {
            if (res.status === 401) {
                clearToken();
                setLoginMessage("Your session expired. Sign in again to continue.");
                navigateTo("/admin");
                return Promise.reject(new Error("unauthorized"));
            }
            if (res.status === 204) {
                return {};
            }
            return res.json();
        });
    }

    // uploadAsset posts multipart media. opts.privateDownload appends
    // private_download=1 so objects land under private/downloads/ (grant targets).
    function uploadAsset(file, onProgress, opts) {
        return new Promise(function (resolve, reject) {
            var xhr = new XMLHttpRequest();
            xhr.open("POST", API_BASE + "/admin/media", true);
            var headers = buildHeaders({});
            if (headers.Authorization) {
                xhr.setRequestHeader("Authorization", headers.Authorization);
            }
            if (headers[ADMIN_STORE_HEADER]) {
                xhr.setRequestHeader(ADMIN_STORE_HEADER, headers[ADMIN_STORE_HEADER]);
            }
            if (headers[ADMIN_LANGUAGE_HEADER]) {
                xhr.setRequestHeader(ADMIN_LANGUAGE_HEADER, headers[ADMIN_LANGUAGE_HEADER]);
            }
            if (headers[ADMIN_CURRENCY_HEADER]) {
                xhr.setRequestHeader(ADMIN_CURRENCY_HEADER, headers[ADMIN_CURRENCY_HEADER]);
            }
            xhr.upload.addEventListener("progress", function (e) {
                if (onProgress && e.lengthComputable) {
                    onProgress(Math.round((e.loaded / e.total) * 100));
                }
            });
            xhr.onload = function () {
                var body = {};
                try {
                    body = xhr.responseText ? JSON.parse(xhr.responseText) : {};
                } catch (err) {
                    reject(err);
                    return;
                }
                if (xhr.status === 401) {
                    clearToken();
                    setLoginMessage("Your session expired. Sign in again to continue.");
                    navigateTo("/admin");
                    reject(new Error("unauthorized"));
                    return;
                }
                if (xhr.status < 200 || xhr.status >= 300) {
                    reject(body);
                    return;
                }
                resolve(body);
            };
            xhr.onerror = function () {
                reject(new Error("upload failed"));
            };
            var formData = new FormData();
            formData.append("file", file);
            if (opts && opts.privateDownload) {
                formData.append("private_download", "1");
            }
            xhr.send(formData);
        });
    }

    // --- Routing ---

    var routes = {
        "/admin": { title: "Login", render: renderLogin, auth: false },
        "/admin/dashboard": { title: "Dashboard", render: renderDashboard, auth: true },
        // Sales
        "/admin/orders": { title: "Orders", render: renderOrdersGrid, auth: true },
        "/admin/sales/returns": { title: "Returns", render: renderReturnsGrid, auth: true },
        "/admin/sales/transactions": { title: "Transactions", render: renderTransactionsGrid, auth: true },
        "/admin/sales/assignments": { title: "Assignments", render: renderAssignmentsPage, auth: true },
        // Catalog
        "/admin/products": { title: "Products", render: renderProductsGrid, auth: true },
        "/admin/catalog/categories": { title: "Categories", render: renderCategoriesPage, auth: true },
        "/admin/catalog/attributes": { title: "Attributes", render: renderAttributesGrid, auth: true },
        "/admin/catalog/prices": { title: "Bulk Prices", render: renderBulkPricesGrid, auth: true },
        "/admin/catalog/reviews": { title: "Reviews", render: renderReviewsGrid, auth: true },
        // Customers
        "/admin/customers": { title: "Customers", render: renderCustomersGrid, auth: true },
        "/admin/customers/groups": { title: "Customer Groups", render: renderCustomerGroupsGrid, auth: true },
        "/admin/customers/back-in-stock": { title: "Back-in-stock sign-ups", render: renderBackInStockPage, auth: true },
        // Marketing
        "/admin/marketing/promotions": { title: "Promotions", render: renderPromotionsGrid, auth: true },
        "/admin/marketing/coupons": { title: "Coupons", render: renderCouponsGrid, auth: true },
        "/admin/marketing/vouchers": { title: "Vouchers", render: renderVouchersGrid, auth: true },
        "/admin/marketing/abandoned-cart": { title: "Abandoned Cart", render: renderAbandonedCartSettingsPage, auth: true },
        "/admin/marketing/recommendations": { title: "Recommendations", render: renderRecommendationSettingsPage, auth: true },
        // Content
        "/admin/content/pages": { title: "Pages", render: renderPagesGrid, auth: true },
        "/admin/content/navigation": { title: "Navigation", render: renderNavigationGrid, auth: true },
        "/admin/content/blocks": { title: "Blocks", render: renderBlocksGrid, auth: true },
        "/admin/content/email-templates": { title: "Email Templates", render: renderEmailTemplatesGrid, auth: true },
        "/admin/content/wording": { title: "Storefront Wording", render: renderWordingPage, auth: true },
        "/admin/content/home-blocks": { title: "Home Blocks", render: renderHomeBlockPlacements, auth: true },
        "/admin/media": { title: "Media", render: renderMediaLibrary, auth: true },
        // Appearance
        "/admin/appearance/themes": { title: "Themes", render: renderThemesPage, auth: true },
        "/admin/appearance/site-identity": { title: "Site Identity", render: renderSiteIdentityPage, auth: true },
        // Operations
        "/admin/operations/inventory": { title: "Inventory", render: renderInventoryGrid, auth: true },
        "/admin/operations/shipping": { title: "Shipping", render: renderShippingSettingsPage, auth: true },
        "/admin/operations/payments": { title: "Payments", render: renderPaymentSettingsPage, auth: true },
        "/admin/operations/jobs": { title: "Jobs", render: renderJobsGrid, auth: true },
        "/admin/operations/schedules": { title: "Schedules", render: renderSchedulesGrid, auth: true },
        "/admin/operations/search": { title: "Search", render: renderSearchReindexPage, auth: true },
        "/admin/operations/cache": { title: "Cache", render: renderCacheAdminPage, auth: true },
        // Settings
        "/admin/settings": { title: "Settings", render: renderSettingsPage, auth: true },
        "/admin/settings/tax": { title: "Tax", render: renderTaxRatesPage, auth: true },
        "/admin/settings/store-information": { title: "Store Information", render: renderStoreInformationPage, auth: true },
        "/admin/settings/store-addresses": { title: "Store Addresses", render: renderStoreAddressesIndexPage, auth: true },
        "/admin/settings/localization": { title: "Localization", render: renderLocalizationSettingsPage, auth: true },
        "/admin/settings/users": { title: "Users & Roles", render: renderUsersRolesPage, auth: true },
        "/admin/settings/audit": { title: "Audit Log", render: renderAuditLogPage, auth: true },
        "/admin/settings/extension-fields": { title: "Extension Fields", render: renderExtensionFieldsGrid, auth: true },
        "/admin/settings/inventory": { title: "Inventory Settings", render: renderStockSettingsPage, auth: true },
        // Store Management
        "/admin/store": { title: "Stores", render: renderStoresGrid, auth: true },
        "/admin/store/domains": { title: "Domains", render: renderStoreDomainsPage, auth: true },
        "/admin/store/languages": { title: "Languages", render: renderStoreLanguagesPage, auth: true },
        "/admin/store/currencies": { title: "Currencies", render: renderStoreCurrenciesPage, auth: true },
        // Integrations
        "/admin/integrations": { title: "Integrations", render: renderIntegrationsPage, auth: true },
        "/admin/integrations/webhooks": { title: "Webhooks", render: renderWebhooksGrid, auth: true },
        "/admin/integrations/idempotency": { title: "Inbound Idempotency", render: renderIntegrationIdempotencyGrid, auth: true },
        // Account (accessible from header user-info link)
        "/admin/account": { title: "Account", render: renderAdminAccount, auth: true }
    };

    // pageHeader renders the title row: the page title and, on the right,
    // actions that do not depend on loaded data (D10, PR-1316).
    function pageHeader(title, actions) {
        return '<header class="admin-page-header"><h2>' + title + '</h2>' +
            (actions ? '<div class="admin-page-actions">' + actions + '</div>' : '') +
            '</header>';
    }

    function resolveRoute(path) {
        if (routes[path]) {
            return routes[path];
        }
        if (path === "/admin/products/new") {
            return { title: "New Product", render: renderProductCreate, auth: true };
        }
        if (path === "/admin/categories/new") {
            return { title: "New Category", render: renderCategoryCreate, auth: true };
        }
        if (path === "/admin/content/pages/new") {
            return { title: "New Page", render: renderPageCreate, auth: true };
        }
        if (path === "/admin/content/blocks/new") {
            return { title: "New Block", render: renderBlockCreate, auth: true };
        }
        if (path === "/admin/integrations/webhooks/new") {
            return { title: "New Webhook", render: renderWebhookCreate, auth: true };
        }
        if (path === "/admin/marketing/coupons/new") {
            return { title: "New Coupon", render: renderCouponCreate, auth: true };
        }
        if (path === "/admin/marketing/promotions/new") {
            return { title: "New Promotion", render: renderPromotionCreate, auth: true };
        }
        if (path === "/admin/catalog/attributes/new") {
            return { title: "New Attribute", render: renderAttributeCreate, auth: true };
        }
        if (path === "/admin/settings/extension-fields/new") {
            return { title: "New Extension Field", render: renderExtensionFieldCreate, auth: true };
        }
        if (path === "/admin/catalog/attribute-groups/new") {
            return { title: "New Attribute Group", render: renderAttributeGroupCreate, auth: true };
        }
        if (path === "/admin/customers/groups/new") {
            return { title: "New Customer Group", render: renderCustomerGroupCreate, auth: true };
        }
        var customerGroupMatch = path.match(/^\/admin\/customers\/groups\/([^/]+)$/);
        if (customerGroupMatch) {
            var customerGroupID = decodeURIComponent(customerGroupMatch[1]);
            return {
                title: "Edit Customer Group",
                auth: true,
                render: function (container) { renderCustomerGroupEdit(container, customerGroupID); }
            };
        }
        var attributeMatch = path.match(/^\/admin\/catalog\/attributes\/([^/]+)$/);
        if (attributeMatch) {
            var attributeCode = decodeURIComponent(attributeMatch[1]);
            return {
                title: "Edit Attribute",
                auth: true,
                render: function (container) { renderAttributeEdit(container, attributeCode); }
            };
        }
        var extensionFieldMatch = path.match(/^\/admin\/settings\/extension-fields\/([^/]+)$/);
        if (extensionFieldMatch) {
            var extensionFieldCode = decodeURIComponent(extensionFieldMatch[1]);
            return {
                title: "Edit Extension Field",
                auth: true,
                render: function (container) { renderExtensionFieldEdit(container, extensionFieldCode); }
            };
        }
        var attributeGroupMatch = path.match(/^\/admin\/catalog\/attribute-groups\/([^/]+)$/);
        if (attributeGroupMatch) {
            var groupCode = decodeURIComponent(attributeGroupMatch[1]);
            return {
                title: "Edit Attribute Group",
                auth: true,
                render: function (container) { renderAttributeGroupEdit(container, groupCode); }
            };
        }
        var promotionMatch = path.match(/^\/admin\/marketing\/promotions\/([^/]+)$/);
        if (promotionMatch) {
            var promotionID = decodeURIComponent(promotionMatch[1]);
            return {
                title: "Edit Promotion",
                auth: true,
                render: function (container) { renderPromotionEdit(container, promotionID); }
            };
        }
        var couponMatch = path.match(/^\/admin\/marketing\/coupons\/([^/]+)$/);
        if (couponMatch) {
            var couponID = decodeURIComponent(couponMatch[1]);
            return {
                title: "Edit Coupon",
                auth: true,
                render: function (container) { renderCouponEdit(container, couponID); }
            };
        }
        var pageMatch = path.match(/^\/admin\/content\/pages\/([^/]+)$/);
        if (pageMatch) {
            var pageID = decodeURIComponent(pageMatch[1]);
            return {
                title: "Edit Page",
                auth: true,
                render: function (container) { renderPageEdit(container, pageID); }
            };
        }
        var navigationMatch = path.match(/^\/admin\/content\/navigation\/([^/]+)$/);
        if (navigationMatch) {
            var menuID = decodeURIComponent(navigationMatch[1]);
            return {
                title: "Edit Menu",
                auth: true,
                render: function (container) { renderNavigationEdit(container, menuID); }
            };
        }
        var blockMatch = path.match(/^\/admin\/content\/blocks\/([^/]+)$/);
        if (blockMatch) {
            var blockID = decodeURIComponent(blockMatch[1]);
            return {
                title: "Edit Block",
                auth: true,
                render: function (container) { renderBlockEdit(container, blockID); }
            };
        }
        var emailTemplateMatch = path.match(/^\/admin\/content\/email-templates\/([^/]+)$/);
        if (emailTemplateMatch) {
            var emailTemplateName = decodeURIComponent(emailTemplateMatch[1]);
            return {
                title: "Email Template",
                auth: true,
                render: function (container) { renderEmailTemplateEdit(container, emailTemplateName); }
            };
        }
        var webhookMatch = path.match(/^\/admin\/integrations\/webhooks\/([^/]+)$/);
        if (webhookMatch) {
            var webhookID = decodeURIComponent(webhookMatch[1]);
            return {
                title: "Edit Webhook",
                auth: true,
                render: function (container) { renderWebhookEdit(container, webhookID); }
            };
        }
        var idempotencyMatch = path.match(/^\/admin\/integrations\/idempotency\/([^/]+)\/([^/]+)$/);
        if (idempotencyMatch) {
            var idempotencyPlugin = decodeURIComponent(idempotencyMatch[1]);
            var idempotencyKey = decodeURIComponent(idempotencyMatch[2]);
            return {
                title: "Idempotency Record",
                auth: true,
                render: function (container) { renderIntegrationIdempotencyDetail(container, idempotencyPlugin, idempotencyKey); }
            };
        }
        var productMatch = path.match(/^\/admin\/products\/([^/]+)$/);
        if (productMatch) {
            var productID = decodeURIComponent(productMatch[1]);
            return {
                title: "Edit Product",
                auth: true,
                render: function (container) { renderProductEdit(container, productID); }
            };
        }
        var categoryMatch = path.match(/^\/admin\/categories\/([^/]+)$/);
        if (categoryMatch) {
            var categoryID = decodeURIComponent(categoryMatch[1]);
            return {
                title: "Edit Category",
                auth: true,
                render: function (container) { renderCategoryEdit(container, categoryID); }
            };
        }
        var orderMatch = path.match(/^\/admin\/orders\/([^/]+)$/);
        if (orderMatch) {
            var orderID = decodeURIComponent(orderMatch[1]);
            return {
                title: "Order Detail",
                auth: true,
                render: function (container) { renderOrderDetail(container, orderID); }
            };
        }
        var returnMatch = path.match(/^\/admin\/sales\/returns\/([^/]+)$/);
        if (returnMatch) {
            var returnID = decodeURIComponent(returnMatch[1]);
            return {
                title: "Return Detail",
                auth: true,
                render: function (container) { renderReturnDetail(container, returnID); }
            };
        }
        var customerMatch = path.match(/^\/admin\/customers\/([^/]+)$/);
        if (customerMatch) {
            var customerID = decodeURIComponent(customerMatch[1]);
            return {
                title: "Customer Detail",
                auth: true,
                render: function (container) { renderCustomerDetail(container, customerID); }
            };
        }
        var jobMatch = path.match(/^\/admin\/operations\/jobs\/([^/]+)$/);
        if (jobMatch) {
            var jobID = decodeURIComponent(jobMatch[1]);
            return {
                title: "Job Detail",
                auth: true,
                render: function (container) { renderJobDetail(container, jobID); }
            };
        }
        var storeAddressRoleMatch = path.match(/^\/admin\/settings\/store-addresses\/([^/]+)$/);
        if (storeAddressRoleMatch) {
            var addressRole = decodeURIComponent(storeAddressRoleMatch[1]);
            var addressMeta = (typeof ShopandaStoreAddressesAdminUI !== "undefined" &&
                ShopandaStoreAddressesAdminUI.roleMeta)
                ? ShopandaStoreAddressesAdminUI.roleMeta(addressRole)
                : null;
            return {
                title: addressMeta && addressMeta.label
                    ? (addressMeta.label + " address")
                    : "Store Address",
                auth: true,
                render: function (container) { renderStoreAddressRolePage(container, addressRole); }
            };
        }
        return routes["/admin/dashboard"];
    }
    // --- Product Grid ---
    var PRODUCTS_PAGE_SIZE = 20;

    function renderProductsGrid(container) {
        container.innerHTML = pageHeader('Products', '<button type="button" id="new-product-btn">New Product</button>') + '<div id="products-filters"></div><div id="products-grid-msg"></div><div id="products-batch-attributes"></div><div id="products-grid"></div><div id="products-pager"></div>';
        document.getElementById("new-product-btn").addEventListener("click", function() { navigateTo("/admin/products/new"); });
        var paging = ShopandaProductListPaging;
        // Selection outlives a page change so bulk edit reaches past page 1 (PR-2111).
        var state = { offset: 0, weightMissing: false, selection: paging.createSelection() };
        bindProductsFilters(document.getElementById("products-filters"), state);
        loadProductsGridPage(state);
    }

    function bindProductsFilters(box, state) {
        box.innerHTML = ShopandaProductListPaging.filterHTML(state);
        var toggle = box.querySelector('[data-products-filter="weight_missing"]');
        toggle.addEventListener("change", function () {
            state.weightMissing = toggle.checked;
            state.offset = 0;
            loadProductsGridPage(state);
        });
    }

    function loadProductsGridPage(state) {
        var paging = ShopandaProductListPaging;
        var gridBox = document.getElementById("products-grid");
        var gridMsg = document.getElementById("products-grid-msg");
        var pagerBox = document.getElementById("products-pager");
        if (!gridBox || !pagerBox) {
            return;
        }
        var canReindex = userHasPermission("search.reindex");
        var canBatch = canBatchProductAttributes();
        // Required path: grid + products only. Type labels load after render so a
        // slow/failed forms request cannot block rows that are already available.
        Promise.all([
            api("/admin/grids/product.grid"),
            api(paging.pageURL(state.offset, PRODUCTS_PAGE_SIZE, state))
        ]).then(function (results) {
            var gridResponse = results[0] || {};
            var productsResponse = results[1] || {};
            if ((gridResponse.error && gridResponse.error.code === "forbidden") ||
                (productsResponse.error && productsResponse.error.code === "forbidden")) {
                gridBox.innerHTML = '<p role="alert">Your account does not have products access.</p>';
                return;
            }
            var grid = gridResponse.data && gridResponse.data.grid;
            var productsRaw = productsResponse.data && productsResponse.data.products;
            if (!grid) {
                gridBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(gridResponse, 'Failed to load product grid.')) + '</p>';
                return;
            }
            if (!Array.isArray(productsRaw)) {
                gridBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(productsResponse, 'Failed to load products.')) + '</p>';
                return;
            }
            var page = paging.pageSlice(productsRaw, PRODUCTS_PAGE_SIZE);
            if (page.rows.length === 0 && state.offset > 0) {
                state.offset = Math.max(0, state.offset - PRODUCTS_PAGE_SIZE);
                loadProductsGridPage(state);
                return;
            }
            var products = normalizeProducts(page.rows);
            var html = '';
            html += '<table class="admin-table admin-table-list"><thead><tr>';
            if (canBatch) {
                html += productBatchSelectAllHeader();
            }
            for (var i = 0; i < grid.columns.length; i++) {
                html += '<th scope="col">' + esc(grid.columns[i].label || grid.columns[i].name) + '</th>';
            }
            html += '<th scope="col">Action</th></tr></thead><tbody>';
            if (products.length === 0) {
                html += emptyStateCell(grid.columns.length + 1 + (canBatch ? 1 : 0), paging.emptyText(state));
            } else {
                for (var j = 0; j < products.length; j++) {
                    var p = products[j];
                    html += '<tr>';
                    if (canBatch) {
                        html += productBatchSelectCell(p);
                    }
                    for (var k = 0; k < grid.columns.length; k++) {
                        var col = grid.columns[k];
                        var val = p[col.name];
                        if ((col.name === "created_at" || col.name === "updated_at") && val) {
                            val = formatDate(val);
                        }
                        if (col.name === "type") {
                            var typeRaw = val == null ? "" : String(val);
                            html += '<td data-product-type-cell="' + esc(typeRaw) + '">' + esc(typeRaw) + '</td>';
                            continue;
                        }
                        if (col.name === "id") {
                            var idRaw = val == null ? "" : String(val);
                            html += refCell(idRaw, idRaw ? "/admin/products/" + encodeURIComponent(idRaw) : "");
                            continue;
                        }
                        if (col.name === "sku") {
                            html += paging.skuCellHTML(p.skus, p.variantCount, p.id ? "/admin/products/" + encodeURIComponent(String(p.id)) : "");
                            continue;
                        }
                        if (col.name === "status") {
                            html += '<td>' + statusBadge(val) + '</td>';
                            continue;
                        }
                        html += '<td>' + esc(val == null ? '' : val) + '</td>';
                    }
                    var rowActions = '<a href="/admin/products/' + esc(p.id) + '" data-link>Edit</a>';
                    if (canReindex) {
                        rowActions += ' <button type="button" class="chip product-row-reindex" data-id="' + esc(p.id) + '">Reindex now</button>';
                    }
                    html += '<td>' + rowActions + '</td>';
                    html += '</tr>';
                }
            }
            html += '</tbody></table>';
            gridBox.innerHTML = html;
            pagerBox.innerHTML = paging.pagerHTML(state.offset, PRODUCTS_PAGE_SIZE, products.length, page.hasNext);
            bindProductsPager(pagerBox, state);
            if (canBatch) {
                mountProductBatchAttributes(gridBox, gridMsg, state.selection);
            }
            bindReindexRowActions(gridBox, "product-row-reindex", "products", gridMsg);
            loadProductTypeGridLabels(gridBox);
        }).catch(function (err) {
            gridBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load products.')) + '</p>';
        });
    }

    // --- Product list batch attribute edit (PR-1985) ---
    // Row checkboxes + "Update attributes"; the form and requests live in
    // product_batch_attributes_ui.js.
    function canBatchProductAttributes() {
        return userHasPermission("products.write") && typeof ShopandaProductBatchAttributesUI !== "undefined";
    }

    function bindProductsPager(pagerBox, state) {
        var buttons = pagerBox.querySelectorAll("[data-products-page]");
        for (var i = 0; i < buttons.length; i++) {
            buttons[i].addEventListener("click", function () {
                var step = this.getAttribute("data-products-page") === "next" ? PRODUCTS_PAGE_SIZE : -PRODUCTS_PAGE_SIZE;
                state.offset = Math.max(0, state.offset + step);
                loadProductsGridPage(state);
            });
        }
    }

    function productBatchSelectAllHeader() {
        return '<th scope="col"><input type="checkbox" data-batch-select-all aria-label="Select all products on this page"></th>';
    }

    function productBatchSelectCell(p) {
        return '<td><input type="checkbox" data-batch-product-id="' + esc(p.id) + '" aria-label="Select ' + esc(p.name || p.id) + '"></td>';
    }

    function mountProductBatchAttributes(gridBox, gridMsg, selection) {
        var host = document.getElementById("products-batch-attributes");
        if (!host) {
            return;
        }
        ShopandaProductBatchAttributesUI.mount({
            host: host,
            gridBox: gridBox,
            msgBox: gridMsg,
            selection: selection,
            api: api,
            errorMessage: extractErrorMessage
        });
    }

    function loadProductTypeGridLabels(gridBox) {
        api("/admin/forms/product.form").then(function (formResponse) {
            var apiHelpers = productTypeSectionsAPI();
            var form = formResponse && formResponse.data && formResponse.data.form;
            var labels = apiHelpers && apiHelpers.labelsFromForm
                ? apiHelpers.labelsFromForm(form)
                : productTypeLabelsFromFormFallback(form);
            if (apiHelpers && apiHelpers.applyTypeCellLabels) {
                apiHelpers.applyTypeCellLabels(gridBox, labels);
            } else {
                applyProductTypeCellLabelsFallback(gridBox, labels);
            }
        }).catch(function () {
            // Labels optional — leave raw type slugs rendered with the grid.
        });
    }

    // bindReindexRowActions wires the product grid's per-row "Reindex now"
    // button to the synchronous single-item path (POST /admin/search/
    // reindex, scope="products", exactly one id) — PR-1038. The category
    // tree's own "Reindex now" button is wired separately, in
    // bindCategoryTreeActions, using scope="category_document" instead:
    // scope="categories" always means "reindex this category's member
    // products" (queued, not synchronous), a different, non-interchangeable
    // scope — see search_admin.go's Trigger doc comment.
    function bindReindexRowActions(container, buttonClass, scope, msgBox) {
        var buttons = container.querySelectorAll("." + buttonClass);
        for (var i = 0; i < buttons.length; i++) {
            buttons[i].addEventListener("click", function () {
                var btn = this;
                var itemID = btn.getAttribute("data-id");
                withButtonBusy(btn, "Reindexing…", function () {
                    return api("/admin/search/reindex", {
                        method: "POST",
                        body: JSON.stringify({ scope: scope, ids: [itemID] })
                    }).then(function (res) {
                        if (res && res.error) {
                            msgBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(res, "Reindex failed.")) + "</p>";
                            return;
                        }
                        msgBox.innerHTML = '<p role="status" aria-live="polite">Reindexed ' + esc(itemID) + ".</p>";
                    }).catch(function () {
                        msgBox.innerHTML = '<p role="alert">Reindex failed.</p>';
                    });
                });
            });
        }
    }

    function renderCategoriesPage(container) {
        container.innerHTML = '' +
            pageHeader('Categories', '<button type="button" id="new-category-btn">New Category</button>') +
            '<div id="categories-msg"></div>' +
            '<div id="categories-tree"></div>';

        var msg = document.getElementById('categories-msg');
        var tree = document.getElementById('categories-tree');

        function setMessage(text, isError) {
            msg.innerHTML = text ? '<p' + (isError ? ' role="alert"' : ' role="status" aria-live="polite"') + '>' + esc(text) + '</p>' : '';
        }

        function loadCategories() {
            tree.innerHTML = '<p>Loading…</p>';
            api('/admin/categories').then(function (body) {
                if (body && body.error && body.error.code === 'forbidden') {
                    tree.innerHTML = '<p role="alert">Your account does not have categories access.</p>';
                    return;
                }

                var categories = normalizeCategoryTree(body && body.data && body.data.categories);
                if (!Array.isArray(categories)) {
                    tree.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Failed to load categories.')) + '</p>';
                    return;
                }

                if (categories.length === 0) {
                    tree.innerHTML = '<p>No categories found.</p>';
                    return;
                }

                var flat = window.ShopandaTreeDrag ? window.ShopandaTreeDrag.flattenTree(categories) : [];
                tree.innerHTML = renderCategoryTreeNodes(categories, flat);
                bindCategoryTreeActions(tree, categories, setMessage, loadCategories);
                bindCategoryTreeMoves(tree, flat, setMessage, loadCategories);
            }).catch(function (err) {
                tree.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load categories.')) + '</p>';
            });
        }

        document.getElementById('new-category-btn').addEventListener('click', function () {
            navigateTo('/admin/categories/new');
        });

        loadCategories();
    }

    function treeIconSVG(id) {
        return window.ShopandaTreeDrag ? window.ShopandaTreeDrag.iconSVG(id) : '&times;';
    }

    function renderCategoryTreeNodes(nodes, flat) {
        if (!Array.isArray(nodes) || nodes.length === 0) {
            return '';
        }
        flat = flat || [];

        var html = '<ul class="admin-tree-list">';
        for (var i = 0; i < nodes.length; i++) {
            var node = nodes[i] || {};
            var children = Array.isArray(node.children) ? node.children : [];
            var categoryLabel = esc((node.name || node.slug || node.id || 'Category'));
            var reindexControl = userHasPermission('search.reindex')
                ? ' <button type="button" class="chip category-row-reindex" data-id="' + esc(String(node.id || '')) + '">Reindex now</button>'
                : '';
            // PR-1977b: Move up / down / in / out, the keyboard alternative to dragging.
            var orderingControls = window.ShopandaTreeDrag
                ? ' ' + window.ShopandaTreeDrag.moveButtons(window.ShopandaTreeDrag.availableMoves(flat, String(node.id || '')), 'category ' + categoryLabel)
                : '';
            html += '<li data-tree-id="' + esc(String(node.id || '')) + '">' +
                '<div class="category-tree-row" data-tree-row>' +
                '<span class="tree-drag-handle" data-tree-handle title="Drag to move" aria-hidden="true">&#8942;</span> ' +
                // PR-1905: Edit first; moves are arrows and Delete is a cross.
                '<a class="category-row-edit" href="/admin/categories/' + encodeURIComponent(String(node.id || '')) + '" data-link aria-label="Edit category ' + categoryLabel + '">Edit</a> ' +
                '<strong>' + esc(node.name || node.slug || node.id || '') + '</strong>' +
                ' <span class="settings-scope-note">/' + esc(node.slug || '') + '</span>' +
                ' <span class="settings-scope-note">position ' + esc(String(node.position == null ? 0 : node.position)) + '</span>' +
                orderingControls +
                ' <button type="button" class="admin-button-danger admin-icon-button" aria-label="Delete category ' + categoryLabel + '" title="Delete category ' + categoryLabel + '" data-category-delete="' + esc(String(node.id || '')) + '" data-category-name="' + esc(String(node.name || node.slug || node.id || '')) + '">' + treeIconSVG('x') + '</button>' +
                reindexControl +
                '</div>' +
                renderCategoryTreeNodes(children, flat) +
                '</li>';
        }
        html += '</ul>';
        return html;
    }

    function bindCategoryTreeActions(container, categories, setMessage, reload) {
        var deleteButtons = container.querySelectorAll('[data-category-delete]');
        for (var i = 0; i < deleteButtons.length; i++) {
            deleteButtons[i].addEventListener('click', function () {
                var categoryID = this.getAttribute('data-category-delete');
                var categoryName = this.getAttribute('data-category-name') || categoryID;
                confirmAdmin('Delete ' + categoryName + '?').then(function (confirmed) {
                    if (!confirmed) {
                        return;
                    }
                    api('/admin/categories/' + encodeURIComponent(categoryID), { method: 'DELETE' }).then(function (body) {
                        if (body && body.error) {
                            setMessage(body.error.message || 'Failed to delete category.', true);
                            return;
                        }
                        setMessage('Category deleted.', false);
                        reload();
                    }).catch(function (err) {
                        setMessage(extractErrorMessage(err, 'Failed to delete category.'), true);
                    });
                });
            });
        }

        // Reindex now (PR-1038): synchronous single-item path, no reload
        // needed — the category's own data didn't change, only its search
        // index entry.
        var reindexButtons = container.querySelectorAll('.category-row-reindex');
        for (var k = 0; k < reindexButtons.length; k++) {
            reindexButtons[k].addEventListener('click', function () {
                var btn = this;
                var categoryID = btn.getAttribute('data-id');
                withButtonBusy(btn, 'Reindexing…', function () {
                    return api('/admin/search/reindex', {
                        method: 'POST',
                        body: JSON.stringify({ scope: 'category_document', ids: [categoryID] })
                    }).then(function (res) {
                        if (res && res.error) {
                            setMessage(extractErrorMessage(res, 'Reindex failed.'), true);
                            return;
                        }
                        setMessage('Reindexed ' + categoryID + '.', false);
                    }).catch(function () {
                        setMessage('Reindex failed.', true);
                    });
                });
            });
        }
    }

    // bindCategoryTreeMoves wires drag-and-drop and the Move buttons on the
    // Categories screen (PR-1977b). Each move is saved at once.
    // categoryTreeFocus keeps keyboard focus on the moved category across
    // the reload that follows a Move button.
    var categoryTreeFocus = null;

    function bindCategoryTreeMoves(container, flat, setMessage, reload) {
        var tree = window.ShopandaTreeDrag;
        if (!tree) {
            return;
        }
        var buttons = container.querySelectorAll('[data-tree-row] [data-tree-move]');
        for (var i = 0; i < buttons.length; i++) {
            buttons[i].addEventListener('click', function () {
                var row = this.closest('[data-tree-id]');
                var categoryID = row ? row.getAttribute('data-tree-id') : '';
                var action = this.getAttribute('data-tree-move');
                categoryTreeFocus = { id: categoryID, move: action };
                saveCategoryTreeMove(flat, tree.moveByKey(flat, categoryID, action), setMessage, reload);
            });
        }
        if (categoryTreeFocus) {
            var focus = categoryTreeFocus;
            categoryTreeFocus = null;
            var rows = container.querySelectorAll('[data-tree-id]');
            for (var r = 0; r < rows.length; r++) {
                if (rows[r].getAttribute('data-tree-id') !== focus.id) {
                    continue;
                }
                var rowEl = rows[r].querySelector('[data-tree-row]');
                var target = rowEl && (rowEl.querySelector('[data-tree-move="' + focus.move + '"]') || rowEl.querySelector('[data-tree-move]'));
                if (target) {
                    target.focus();
                }
            }
        }
        tree.bindTreeDrag(container, function (dragId, targetId, place) {
            saveCategoryTreeMove(flat, tree.moveItem(flat, dragId, targetId, place), setMessage, reload);
        });
    }

    // saveCategoryTreeMove sends parent and position for each category the
    // move changed, then reloads the tree.
    function saveCategoryTreeMove(before, after, setMessage, reload) {
        if (!after) {
            return;
        }
        var changed = window.ShopandaTreeDrag.changedItems(before, after);
        if (changed.length === 0) {
            return;
        }
        setMessage('Saving category order…', false);
        Promise.all(changed.map(function (item) {
            return api('/admin/categories/' + encodeURIComponent(String(item.id || '')), {
                method: 'PUT',
                body: JSON.stringify({ parent_id: item.parent_id || '', position: Number(item.position) || 0 })
            });
        })).then(function (responses) {
            for (var k = 0; k < responses.length; k++) {
                if (responses[k] && responses[k].error) {
                    setMessage(responses[k].error.message || 'Failed to save category order.', true);
                    reload();
                    return;
                }
            }
            setMessage('Category order saved.', false);
            reload();
        }).catch(function (err) {
            setMessage(extractErrorMessage(err, 'Failed to save category order.'), true);
            reload();
        });
    }

    function renderCategoryCreate(container) {
        renderCategoryForm(container, null);
    }

    function renderCategoryEdit(container, categoryID) {
        renderCategoryForm(container, categoryID);
    }

    function renderCategoryForm(container, categoryID) {
        var title = categoryID ? 'Edit Category' : 'New Category';
        container.innerHTML =
            '<p class="admin-back"><a href="/admin/catalog/categories" data-link>Back to categories</a></p>' +
            '<h2>' + title + '</h2>' +
            '<div id="category-form-msg"></div>' +
            '<form id="category-form"><p>Loading…</p></form>' +
            '<section id="category-products-panel" style="display:none; margin-top:2rem;">' +
            '<h3>Assigned Products</h3>' +
            '<div id="category-products-msg"></div>' +
            '<div id="category-products-body"></div>' +
            '</section>';

        var msg = document.getElementById('category-form-msg');
        var form = document.getElementById('category-form');
        var requests = [api('/admin/categories')];
        if (categoryID) {
            requests.push(api('/admin/categories/' + encodeURIComponent(categoryID)));
        }

        Promise.all(requests).then(function (results) {
            var categoriesBody = results[0] || {};
            if (categoriesBody.error && categoriesBody.error.code === 'forbidden') {
                msg.innerHTML = '<p role="alert">Your account does not have categories access.</p>';
                form.innerHTML = '';
                return;
            }

            var categories = normalizeCategoryTree(categoriesBody.data && categoriesBody.data.categories);
            if (!Array.isArray(categories)) {
                msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(categoriesBody, 'Failed to load category form.')) + '</p>';
                form.innerHTML = '';
                return;
            }

            var category = null;
            if (categoryID) {
                var detailBody = results[1] || {};
                if (detailBody.error && detailBody.error.code === 'forbidden') {
                    msg.innerHTML = '<p role="alert">Your account does not have categories access.</p>';
                    form.innerHTML = '';
                    return;
                }
                category = normalizeCategory(detailBody.data && detailBody.data.category);
                if (!category) {
                    msg.innerHTML = '<p role="alert">Category not found.</p>';
                    form.innerHTML = '';
                    return;
                }
            }

            form.innerHTML = renderCategoryFormFields(categories, category);
            setupCategoryImagePicker(form);

            form.addEventListener('submit', function (e) {
                e.preventDefault();

                var meta;
                try {
                    meta = applyCategoryImageMeta(parseCategoryMeta(form.elements.meta.value), form);
                } catch (err) {
                    msg.innerHTML = '<p role="alert">' + esc(err.message || 'Category meta must be a JSON object.') + '</p>';
                    return;
                }

                var payload = {
                    name: form.elements.name.value,
                    slug: form.elements.slug.value,
                    parent_id: form.elements.parent_id.value,
                    position: Number(form.elements.position.value || 0),
                    meta: meta
                };
                var method = categoryID ? 'PUT' : 'POST';
                var url = categoryID ? '/admin/categories/' + encodeURIComponent(categoryID) : '/admin/categories';
                api(url, { method: method, body: JSON.stringify(payload) }).then(function (body) {
                    if (body && body.error) {
                        msg.innerHTML = '<p role="alert">' + esc(body.error.message || 'Save failed.') + '</p>';
                        return;
                    }
                    msg.innerHTML = '<p>Saved.</p>';
                    var savedCategory = normalizeCategory(body && body.data && body.data.category);
                    if (!categoryID && savedCategory && savedCategory.id) {
                        navigateTo('/admin/categories/' + encodeURIComponent(savedCategory.id));
                    }
                }).catch(function (err) {
                    msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Save failed.')) + '</p>';
                });
            });

            if (categoryID) {
                setupCategoryProductAssignment(categoryID);
                var deleteBtn = document.getElementById('delete-category-btn');
                if (deleteBtn) {
                    deleteBtn.addEventListener('click', function () {
                        confirmAdmin('Delete ' + (category.name || category.slug || category.id) + '?').then(function (confirmed) {
                            if (!confirmed) {
                                return;
                            }
                            api('/admin/categories/' + encodeURIComponent(categoryID), { method: 'DELETE' }).then(function (body) {
                                if (body && body.error) {
                                    msg.innerHTML = '<p role="alert">' + esc(body.error.message || 'Failed to delete category.') + '</p>';
                                    return;
                                }
                                navigateTo('/admin/catalog/categories');
                            }).catch(function (err) {
                                msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to delete category.')) + '</p>';
                            });
                        });
                    });
                }
            }
        }).catch(function (err) {
            msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load category form.')) + '</p>';
            form.innerHTML = '';
        });
    }

    function setupCategoryProductAssignment(categoryID) {
        var panel = document.getElementById('category-products-panel');
        var msg = document.getElementById('category-products-msg');
        var body = document.getElementById('category-products-body');
        var pickerState = { offset: 0, limit: 50, search: '' };
        var assignedState = { offset: 0, limit: 20, search: '' };
        var assignedLookupLimit = 100;
        if (!panel || !msg || !body) {
            return;
        }
        panel.style.display = '';

        function setMessage(text, isError) {
            msg.innerHTML = text ? '<p' + (isError ? ' role="alert"' : ' role="status" aria-live="polite"') + '>' + esc(text) + '</p>' : '';
        }

        function loadAllAssignedProducts() {
            var all = [];

            function loadBatch(offset) {
                return api('/admin/categories/' + encodeURIComponent(categoryID) + '/products?offset=' + offset + '&limit=' + assignedLookupLimit).then(function (body) {
                    if (body && body.error) {
                        return Promise.reject(body);
                    }
                    var products = normalizeProducts(body && body.data && body.data.products);
                    if (!Array.isArray(products)) {
                        return Promise.reject(body);
                    }
                    for (var i = 0; i < products.length; i++) {
                        all.push(products[i]);
                    }
                    if (products.length < assignedLookupLimit) {
                        return all;
                    }
                    return loadBatch(offset + assignedLookupLimit);
                });
            }

            return loadBatch(0);
        }

        function loadAssignments() {
            body.innerHTML = '<p>Loading…</p>';
            Promise.all([
                api('/admin/categories/' + encodeURIComponent(categoryID) + '/products?offset=' + assignedState.offset + '&limit=' + assignedState.limit),
                loadAllAssignedProducts(),
                api('/admin/products?offset=' + pickerState.offset + '&limit=' + pickerState.limit)
            ]).then(function (results) {
                var assignedBody = results[0] || {};
                var allAssignedProducts = results[1] || [];
                var productsBody = results[2] || {};
                if (assignedBody.error && assignedBody.error.code === 'forbidden') {
                    body.innerHTML = '<p role="alert">Your account does not have categories access.</p>';
                    return;
                }
                if (productsBody.error && productsBody.error.code === 'forbidden') {
                    body.innerHTML = '<p role="alert">Your account does not have products access, so product assignment is unavailable.</p>';
                    return;
                }

                var assignedProducts = normalizeProducts(assignedBody.data && assignedBody.data.products);
                var allProducts = normalizeProducts(productsBody.data && productsBody.data.products);
                if (!Array.isArray(assignedProducts) || !Array.isArray(allAssignedProducts) || !Array.isArray(allProducts)) {
                    body.innerHTML = '<p role="alert">' + esc(extractErrorMessage(assignedBody.error ? assignedBody : productsBody, 'Failed to load assigned products.')) + '</p>';
                    return;
                }

                // Keep the user on their current assigned-products page when possible,
                // but step back one page if a mutation emptied the current page.
                if (assignedState.offset > 0 && assignedProducts.length === 0) {
                    assignedState.offset = Math.max(0, assignedState.offset - assignedState.limit);
                    loadAssignments();
                    return;
                }

                var assignedIDs = {};
                for (var i = 0; i < allAssignedProducts.length; i++) {
                    assignedIDs[String(allAssignedProducts[i].id || '')] = true;
                }

                var availableProducts = [];
                for (var j = 0; j < allProducts.length; j++) {
                    var candidate = allProducts[j] || {};
                    if (!assignedIDs[String(candidate.id || '')]) {
                        availableProducts.push(candidate);
                    }
                }

                renderCategoryProductAssignmentView(assignedProducts, availableProducts, allProducts.length);
            }).catch(function (err) {
                body.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load assigned products.')) + '</p>';
            });
        }

        function renderCategoryProductAssignmentView(assignedProducts, availableProducts, loadedProductCount) {
            body.innerHTML = renderCategoryProductAssignmentBody(assignedProducts, availableProducts, pickerState, loadedProductCount, assignedState);
            bindCategoryProductAssignmentActions(categoryID, body, setMessage, loadAssignments, renderCategoryProductAssignmentView, assignedProducts, availableProducts, loadedProductCount, pickerState, assignedState);
        }

        loadAssignments();
    }

    function renderCategoryProductAssignmentBody(assignedProducts, availableProducts, pickerState, loadedProductCount, assignedState) {
        var filteredAssignedProducts = filterProductAssignmentOptions(assignedProducts, pickerState.search);
        var filteredAvailableProducts = filterProductAssignmentOptions(availableProducts, pickerState.search);
        var pageNumber = Math.floor(pickerState.offset / pickerState.limit) + 1;
        var hasPreviousPage = pickerState.offset > 0;
        var hasNextPage = loadedProductCount >= pickerState.limit;
        var assignedPageNumber = Math.floor((assignedState && assignedState.offset || 0) / (assignedState && assignedState.limit || 20)) + 1;
        var totalAssignedPages = Math.max(1, Math.ceil(assignedProducts.length / (assignedState && assignedState.limit || 20)));
        var hasAssignedPrev = (assignedState && assignedState.offset || 0) > 0;
        var hasAssignedNext = assignedProducts.length >= (assignedState && assignedState.limit || 20);
        var html = '<div style="margin-bottom:1rem">';
        html += '<p class="settings-scope-note">Product picker page ' + esc(String(pageNumber)) + '.</p>';
        html += '<label>Filter products<input type="search" id="category-product-search" placeholder="Search products" value="' + esc(pickerState.search || '') + '"></label>';
        if (availableProducts.length > 0 && filteredAvailableProducts.length > 0) {
            html += '<label>Assign product<select id="category-assignment-product">';
            for (var i = 0; i < filteredAvailableProducts.length; i++) {
                var product = filteredAvailableProducts[i] || {};
                html += '<option value="' + esc(String(product.id || '')) + '">' + esc((product.name || product.slug || product.id || '') + ' (' + (product.slug || product.id || '') + ')') + '</option>';
            }
            html += '</select></label> <button type="button" id="assign-category-product-btn">Assign Product</button>';
        } else if (availableProducts.length > 0) {
            html += '<p class="settings-scope-note">No available products match this filter.</p>';
        } else if (loadedProductCount > 0) {
            html += '<p class="settings-scope-note">All products on this page are already assigned to this category.</p>';
        } else {
            html += '<p class="settings-scope-note">No products found on this page.</p>';
        }
        html += '<div style="margin-top:0.75rem">' +
            '<button type="button" id="category-assignment-prev-page"' + (hasPreviousPage ? '' : ' disabled') + '>Previous Product Page</button> ' +
            '<button type="button" id="category-assignment-next-page"' + (hasNextPage ? '' : ' disabled') + '>Next Product Page</button>' +
            '</div>';
        html += '</div>';
        html += '<div style="margin-bottom:0.5rem">';
        html += '<p class="settings-scope-note">Assigned products page ' + esc(String(assignedPageNumber)) + ' of ' + esc(String(totalAssignedPages)) + '.</p>';
        html += '<button type="button" id="assigned-products-prev-page"' + (hasAssignedPrev ? '' : ' disabled') + '>Previous Assigned Page</button> ';
        html += '<button type="button" id="assigned-products-next-page"' + (hasAssignedNext ? '' : ' disabled') + '>Next Assigned Page</button>';
        html += '</div>';
        html += '<table class="admin-table"><thead><tr><th scope="col">Name</th><th scope="col">Slug</th><th scope="col">Status</th><th scope="col">Action</th></tr></thead><tbody>';
        if (assignedProducts.length === 0) {
            html += emptyStateCell(4, "No products assigned.");
        } else if (filteredAssignedProducts.length === 0) {
            html += emptyStateCell(4, "No assigned products match this filter.");
        } else {
            for (var j = 0; j < filteredAssignedProducts.length; j++) {
                var assigned = filteredAssignedProducts[j] || {};
                var productLabel = esc((assigned.name || assigned.slug || assigned.id || 'Product'));
                html += '<tr>' +
                    '<td>' + esc(assigned.name || '') + '</td>' +
                    '<td>' + esc(assigned.slug || '') + '</td>' +
                    '<td>' + esc(assigned.status || '') + '</td>' +
                    '<td><button type="button" class="admin-button-danger" aria-label="Remove product ' + productLabel + '" data-category-product-remove="' + esc(String(assigned.id || '')) + '">Remove</button></td>' +
                    '</tr>';
            }
        }
        html += '</tbody></table>';
        return html;
    }

    function bindCategoryProductAssignmentActions(categoryID, container, setMessage, reload, rerender, assignedProducts, availableProducts, loadedProductCount, pickerState, assignedState) {
        var searchInput = document.getElementById('category-product-search');
        if (searchInput) {
            searchInput.addEventListener('input', function () {
                pickerState.search = this.value || '';
                pickerState.offset = 0;
                assignedState.offset = 0;
                reload();
            });
        }
        var assignedPrevBtn = document.getElementById('assigned-products-prev-page');
        if (assignedPrevBtn) {
            assignedPrevBtn.addEventListener('click', function () {
                if (assignedState.offset <= 0) return;
                assignedState.offset = Math.max(0, assignedState.offset - assignedState.limit);
                reload();
            });
        }
        var assignedNextBtn = document.getElementById('assigned-products-next-page');
        if (assignedNextBtn) {
            assignedNextBtn.addEventListener('click', function () {
                assignedState.offset += assignedState.limit;
                reload();
            });
        }

        var assignBtn = document.getElementById('assign-category-product-btn');
        if (assignBtn) {
            assignBtn.addEventListener('click', function () {
                var select = document.getElementById('category-assignment-product');
                var productID = select && select.value ? select.value : '';
                if (!productID) {
                    return;
                }
                api('/admin/categories/' + encodeURIComponent(categoryID) + '/products/' + encodeURIComponent(productID), { method: 'POST' }).then(function (body) {
                    if (body && body.error) {
                        setMessage(body.error.message || 'Failed to assign product.', true);
                        return;
                    }
                    setMessage('Product assigned.', false);
                    reload();
                }).catch(function (err) {
                    setMessage(extractErrorMessage(err, 'Failed to assign product.'), true);
                });
            });
        }

        var prevBtn = document.getElementById('category-assignment-prev-page');
        if (prevBtn) {
            prevBtn.addEventListener('click', function () {
                if (pickerState.offset <= 0) {
                    return;
                }
                pickerState.offset = Math.max(0, pickerState.offset - pickerState.limit);
                reload();
            });
        }

        var nextBtn = document.getElementById('category-assignment-next-page');
        if (nextBtn) {
            nextBtn.addEventListener('click', function () {
                pickerState.offset += pickerState.limit;
                reload();
            });
        }

        var removeButtons = container.querySelectorAll('[data-category-product-remove]');
        for (var i = 0; i < removeButtons.length; i++) {
            removeButtons[i].addEventListener('click', function () {
                var productID = this.getAttribute('data-category-product-remove');
                api('/admin/categories/' + encodeURIComponent(categoryID) + '/products/' + encodeURIComponent(productID), { method: 'DELETE' }).then(function (body) {
                    if (body && body.error) {
                        setMessage(body.error.message || 'Failed to remove product.', true);
                        return;
                    }
                    setMessage('Product removed from category.', false);
                    reload();
                }).catch(function (err) {
                    setMessage(extractErrorMessage(err, 'Failed to remove product.'), true);
                });
            });
        }
    }

    function filterProductAssignmentOptions(products, searchTerm) {
        if (!Array.isArray(products)) {
            return [];
        }
        var query = String(searchTerm || '').trim().toLowerCase();
        if (!query) {
            return products.slice();
        }
        var out = [];
        for (var i = 0; i < products.length; i++) {
            var product = products[i] || {};
            var text = ((product.name || '') + ' ' + (product.slug || '') + ' ' + (product.id || '')).toLowerCase();
            if (text.indexOf(query) !== -1) {
                out.push(product);
            }
        }
        return out;
    }

    function renderCategoryFormFields(categories, category) {
        var parentID = category && category.parent_id ? category.parent_id : '';
        var options = flattenCategoryOptions(categories, 0, []);
        var html = '' +
            '<label>Name<input name="name" required value="' + esc(category && category.name ? category.name : '') + '"></label>' +
            '<label>Slug<input name="slug" required value="' + esc(category && category.slug ? category.slug : '') + '"></label>' +
            '<label>Parent<select name="parent_id"><option value="">Top level</option>' + renderCategoryParentOptions(options, parentID, category && category.id) + '</select></label>' +
            '<label>Position<input type="number" name="position" value="' + esc(String(category && category.position != null ? category.position : 0)) + '"></label>' +
            renderCategoryImageField(category) +
            '<label>Meta (JSON)<textarea name="meta">' + esc(formatCategoryMeta(category && category.meta ? category.meta : {})) + '</textarea></label>' +
            '<button type="submit">' + (category ? 'Save Category' : 'Create Category') + '</button>';
        if (category) {
            html += ' <button type="button" id="delete-category-btn" class="admin-button-danger">Delete Category</button>';
        }
        return html;
    }

    function renderCategoryParentOptions(options, selectedID, excludeID) {
        var html = '';
        for (var i = 0; i < options.length; i++) {
            var option = options[i];
            if (excludeID && option.id === excludeID) {
                continue;
            }
            var selected = option.id === selectedID ? ' selected' : '';
            html += '<option value="' + esc(option.id) + '"' + selected + '>' + esc(option.label) + '</option>';
        }
        return html;
    }

    function flattenCategoryOptions(nodes, depth, out) {
        out = out || [];
        if (!Array.isArray(nodes)) {
            return out;
        }
        for (var i = 0; i < nodes.length; i++) {
            var node = nodes[i] || {};
            var prefix = '';
            for (var j = 0; j < depth; j++) {
                prefix += '-- ';
            }
            out.push({
                id: node.id || '',
                slug: node.slug || '',
                label: prefix + (node.name || node.slug || node.id || '')
            });
            flattenCategoryOptions(node.children, depth + 1, out);
        }
        return out;
    }

    function normalizeCategory(raw) {
        if (!raw) {
            return null;
        }
        return {
            id: pick(raw, 'id', 'ID'),
            parent_id: pick(raw, 'parent_id', 'ParentID'),
            name: pick(raw, 'name', 'Name'),
            slug: pick(raw, 'slug', 'Slug'),
            position: pick(raw, 'position', 'Position'),
            meta: pick(raw, 'meta', 'Meta') || {},
            created_at: pick(raw, 'created_at', 'CreatedAt'),
            updated_at: pick(raw, 'updated_at', 'UpdatedAt')
        };
    }

    function normalizeCategoryTree(nodes) {
        if (!Array.isArray(nodes)) {
            return null;
        }
        var out = [];
        for (var i = 0; i < nodes.length; i++) {
            var node = normalizeCategory(nodes[i]);
            if (!node) {
                continue;
            }
            node.children = normalizeCategoryTree((nodes[i] || {}).children) || [];
            out.push(node);
        }
        return out;
    }

    function formatCategoryMeta(meta) {
        var copy = {};
        var source = meta || {};
        Object.keys(source).forEach(function (key) {
            if (key === "image_url" || key === "image_asset_id" || key === "image_size") {
                return;
            }
            copy[key] = source[key];
        });
        try {
            return JSON.stringify(copy, null, 2);
        } catch (err) {
            return '{}';
        }
    }

    function categoryImageFromMeta(meta) {
        meta = meta || {};
        return {
            assetID: String(meta.image_asset_id || ""),
            imageURL: String(meta.image_url || "")
        };
    }

    function renderCategoryImageField(category) {
        var image = categoryImageFromMeta(category && category.meta);
        var preview = image.imageURL
            ? '<img src="' + esc(image.imageURL) + '" alt="Selected category image">'
            : '<p>No image selected.</p>';
        return '' +
            '<section class="product-media-field">' +
            '<h3>Image</h3>' +
            '<p class="admin-form-hint">Used on the home page category tile. The tile crops it to fit.</p>' +
            '<input type="hidden" name="image_asset_id" value="' + esc(image.assetID) + '">' +
            '<input type="hidden" name="image_url" value="' + esc(image.imageURL) + '">' +
            '<div id="category-image-preview" class="product-image-preview category-image-preview">' + preview + '</div>' +
            '<div class="media-field-actions">' +
            '<button type="button" id="choose-category-image">Choose From Library</button>' +
            '<button type="button" id="clear-category-image" class="secondary">Clear</button>' +
            '</div>' +
            renderMediaSizeField("category-image-size", (category && category.meta || {}).image_size) +
            '</section>';
    }

    function setupCategoryImagePicker(form) {
        var chooseBtn = document.getElementById("choose-category-image");
        var clearBtn = document.getElementById("clear-category-image");
        var assetInput = form.elements.image_asset_id;
        var urlInput = form.elements.image_url;
        var preview = document.getElementById("category-image-preview");
        if (!chooseBtn || !clearBtn || !assetInput || !urlInput || !preview) {
            return;
        }
        function updatePreview() {
            preview.innerHTML = urlInput.value
                ? '<img src="' + esc(urlInput.value) + '" alt="Selected category image">'
                : '<p>No image selected.</p>';
        }
        chooseBtn.addEventListener("click", function () {
            openMediaPicker(function (asset) {
                assetInput.value = asset.id || "";
                urlInput.value = asset.url || "";
                refreshMediaSizeField("category-image-size", asset);
                updatePreview();
            });
        });
        clearBtn.addEventListener("click", function () {
            assetInput.value = "";
            urlInput.value = "";
            resetMediaSizeField("category-image-size");
            updatePreview();
        });
    }

    function applyCategoryImageMeta(meta, form) {
        var assetID = form.elements.image_asset_id ? String(form.elements.image_asset_id.value || "").trim() : "";
        var imageURL = form.elements.image_url ? String(form.elements.image_url.value || "").trim() : "";
        if (imageURL) {
            meta.image_url = imageURL;
        } else {
            delete meta.image_url;
        }
        if (assetID) {
            meta.image_asset_id = assetID;
        } else {
            delete meta.image_asset_id;
        }
        var size = mediaSizeFieldValue(form);
        if (imageURL && size && size !== "auto") {
            meta.image_size = size;
        } else {
            delete meta.image_size;
        }
        return meta;
    }

    function parseCategoryMeta(raw) {
        var value = String(raw || '').trim();
        if (!value) {
            return {};
        }
        var parsed = JSON.parse(value);
        if (!parsed || Array.isArray(parsed) || typeof parsed !== 'object') {
            throw new Error('Category meta must be a JSON object.');
        }
        return parsed;
    }

    function renderProductCreate(container) {
        renderProductForm(container, null);
    }

    function renderProductEdit(container, productID) {
        renderProductForm(container, productID);
    }

    function renderProductForm(container, productID) {
        var title = productID ? "Edit Product" : "New Product";
        container.innerHTML =
            '<p class="admin-back"><a href="/admin/products" data-link>Back to products</a></p>' +
            '<h2>' + title + '</h2>' +
            '<div id="product-scope-banner" class="settings-scope-banner"></div>' +
            '<div id="product-form-msg"></div>' +
            '<form id="product-form"></form>' +
            '<section id="product-category-panel" style="display:none; margin-top:2rem;">' +
            '<h3>Categories</h3>' +
            '<p class="settings-scope-note">Toggle categories in the tree to assign or remove this product. Changes save immediately.</p>' +
            '<div id="product-category-msg"></div>' +
            '<div id="product-category-body"></div>' +
            '</section>' +
            '<section id="variant-panel" style="display:none; margin-top:2rem;">' +
            '<h3>Variants</h3>' +
            '<div id="variant-msg"></div>' +
            '<div id="variant-list"></div>' +
            '<form id="variant-create-form" class="variant-inline" style="margin-top:1rem;">' +
            '<label>SKU<input name="sku" required></label>' +
            '<label>Name<input name="name"></label>' +
            '<label>Weight (<span data-weight-unit>kg</span>)<input name="weight" type="text" inputmode="decimal" placeholder="blank = product weight"></label>' +
            '<button type="submit">Add Variant</button>' +
            '</form>' +
            '</section>' +
            '<section id="product-extensions-panel" style="display:none; margin-top:2rem;">' +
            '<h3>Extensions</h3>' +
            '<p class="settings-scope-note">Custom product fields registered for the product scope. Values are saved separately from core product attributes.</p>' +
            '<div id="product-extensions-msg"></div>' +
            '<form id="product-extensions-form"></form>' +
            '</section>' +
            '<section id="product-reviews-panel" style="display:none; margin-top:2rem;">' +
            '<h3>Reviews</h3>' +
            '<div id="product-reviews-msg"></div>' +
            '<div id="product-reviews-body"></div>' +
            '</section>' +
            // Type-scoped sections from product.form schema (PR-1053). Later tracks
            // register via RegisterProductFormSection; visibility follows the type selector.
            '<div id="product-type-sections-host"></div>';

        var msg = document.getElementById("product-form-msg");
        var form = document.getElementById("product-form");
        var typeSectionsHost = document.getElementById("product-type-sections-host");
        var activeScope = {
            storeID: adminScope.store_id || '',
            language: adminScope.language || '',
            currency: adminScope.currency || ''
        };
        renderProductScopeBanner(activeScope);

        var requests = [api("/admin/forms/product.form")];
        var regionalRequest = Promise.all([loadShopRegional(), loadProductTaxHints()]);
        if (productID) {
            requests.push(api("/admin/products/" + encodeURIComponent(productID)));
            if (activeScope.language) {
                requests.push(api("/admin/products/" + encodeURIComponent(productID) + "/translations"));
            }
        }

        Promise.all([regionalRequest].concat(requests)).then(function (all) {
            var results = all.slice(1);
            var unitSpans = document.querySelectorAll("#variant-create-form [data-weight-unit]");
            for (var u = 0; u < unitSpans.length; u++) {
                unitSpans[u].textContent = weightUnitLabel();
            }
            var schema = results[0] && results[0].data && results[0].data.form;
            var product = null;
            var translations = {};
            var visibilityPayload = null;
            var visibilityError = null;
            if (productID) {
                product = normalizeProduct(results[1] && results[1].data && results[1].data.product);
                visibilityPayload = results[1] && results[1].data && results[1].data.visibility;
                visibilityError = results[1] && results[1].data && results[1].data.visibility_error;
                if (activeScope.language && results[2] && results[2].data && results[2].data.entries) {
                    translations = results[2].data.entries;
                }
            }
            if (!schema || !schema.fields) {
                msg.innerHTML = '<p role="alert">Failed to load form schema.</p>';
                return;
            }

            var html = "";
            html += renderProductSchemaFields(schema.fields, product, translations, !!productID);
            html += renderProductMediaField(product);
            html += renderProductGalleryField(product);
            html += '<div class="admin-form-actions"><button type="submit">' + (productID ? 'Save Product' : 'Create Product') + '</button></div>';
            form.innerHTML = html;

            if (typeSectionsHost) {
                typeSectionsHost.innerHTML = renderProductTypeSections(schema.sections || []);
                setupProductVisibilitySection(typeSectionsHost, product, visibilityPayload, visibilityError, form);
                setupProductCompositionSections(typeSectionsHost, product, productID, form);
                setupProductLinkedSection(typeSectionsHost, product, productID, form);
                setupProductDownloadableSection(typeSectionsHost, product, productID, form);
                setupProductVoucherSettings(typeSectionsHost, product, productID);
                setupProductRelationsSection(typeSectionsHost, productID);
            }
            setupProductStockRules(container, productID);
            setupProductTypeSectionSwitch(form, container, {
                confirmOnChange: !!productID,
                originalType: product && product.type ? String(product.type) : "simple"
            });

            setupProductMediaPicker(form, product);
            setupProductGalleryField(form, product);
            bindProductWeightField(form);

            form.addEventListener("submit", function (e) {
                e.preventDefault();
                var payload = collectProductPayload(schema.fields, form, !!productID);
                var method = productID ? "PUT" : "POST";
                var url = productID ? "/admin/products/" + encodeURIComponent(productID) : "/admin/products";
                api(url, { method: method, body: JSON.stringify(payload) }).then(function (body) {
                    if (body && body.error) {
                        msg.innerHTML = '<p role="alert">' + esc(body.error.message || "Save failed") + '</p>';
                        return;
                    }
                    if (!productID) {
                        msg.innerHTML = '<p>Saved.</p>';
                        if (body && body.data && body.data.product && body.data.product.id) {
                            navigateTo("/admin/products/" + body.data.product.id);
                        }
                        return;
                    }
                    // payload.type is the type sent with this request. The type
                    // selector can change while the save is still pending, and
                    // starting the wrong picker marks it bound even when the
                    // list route rejects the type that was actually saved.
                    var savedType = payload && payload.type ? String(payload.type) : "simple";
                    bindCompositionPicker(typeSectionsHost, productID, savedType);
                    // Refresh purchasable badge from the saved requires_linked_parent
                    // value (form checkbox matches the payload just persisted) and
                    // clear/update missingDownloadableFile for the saved type so a
                    // downloadable→simple save does not keep "no downloadable file".
                    // Then re-fetch visibility facts so missing_downloadable_file
                    // matches the DB (type + join count) without a full reload.
                    var visibilityAPI = productVisibilitySectionAPI();
                    var visState = typeSectionsHost && typeSectionsHost._shopandaVisibilityState;
                    if (visibilityAPI && visState && form) {
                        if (visState.kind === "live") {
                            visState.requiresLinkedParent = !!(payload && payload.requires_linked_parent);
                            if (savedType !== "downloadable") {
                                visState.missingDownloadableFile = false;
                            }
                        }
                        visibilityAPI.refreshLivePreview(document, form, visState, visState.inputFailureCodes || []);
                        refreshProductVisibilityFactsAfterSave(productID, form, typeSectionsHost, visState);
                    }
                    saveProductTranslations(productID, activeScope, schema.fields, form, msg);
                }).catch(function () {
                    msg.innerHTML = '<p role="alert">Save failed.</p>';
                });
            });

            if (productID) {
                setupProductCategoryAssignment(productID);
                setupVariantPanel(productID);
                setupProductExtensionsPanel(productID);
                setupProductReviewsPanel(productID);
            }
        }).catch(function () {
            msg.innerHTML = '<p role="alert">Failed to load product form.</p>';
        });
    }

    // Product type section visibility (PR-1053) — helpers in product_type_sections.js.
    // Sections render into #product-type-sections-host (outside #product-form).
    // Body content must use its own save APIs; it is not part of collectProductPayload.
    function productTypeSectionsAPI() {
        return (typeof ShopandaProductTypeSections !== "undefined") ? ShopandaProductTypeSections : null;
    }

    function syncProductTypeSections(root, selectedType) {
        var target = root || document;
        var api = productTypeSectionsAPI();
        if (api && api.syncSections) {
            api.syncSections(target, selectedType);
            return;
        }
        // Fallback if product_type_sections.js failed to load — do not leave
        // sections stuck at display:none (PR-1053 CR).
        if (typeof console !== "undefined" && console.warn) {
            console.warn("ShopandaProductTypeSections missing; using inline section visibility fallback");
        }
        syncProductTypeSectionsFallback(target, selectedType);
    }

    function syncProductTypeSectionsFallback(root, selectedType) {
        if (!root || typeof root.querySelectorAll !== "function") {
            return;
        }
        var selected = String(selectedType || "simple");
        var nodes = root.querySelectorAll("[data-product-type-section]");
        for (var i = 0; i < nodes.length; i++) {
            var raw = nodes[i].getAttribute("data-product-type-section") || "";
            var types = String(raw).split(",").map(function (s) {
                return String(s || "").trim();
            }).filter(function (s) {
                return s.length > 0;
            });
            var show = types.length === 0 || types.indexOf(selected) !== -1;
            nodes[i].style.display = show ? "" : "none";
        }
    }

    function renderProductTypeSections(sections) {
        if (!sections || !sections.length) {
            return "";
        }
        var html = "";
        for (var i = 0; i < sections.length; i++) {
            var s = sections[i] || {};
            var id = String(s.id || "");
            if (!id) {
                continue;
            }
            var types = Array.isArray(s.types) ? s.types.join(",") : "";
            html += '<section id="product-section-' + esc(id) + '" data-product-type-section="' + esc(types) + '" data-product-type-section-id="' + esc(id) + '" style="display:none; margin-top:2rem;">' +
                "<h3>" + esc(s.title || id) + "</h3>" +
                '<div data-product-type-section-body="' + esc(id) + '"></div>' +
                "</section>";
        }
        return html;
    }

    // Product visibility section (PR-1059) — helpers in product_visibility_section.js.
    // Unlike other type-scoped sections, "visibility" is registered with empty
    // Types (type-agnostic — see product_schema.go), is always visible, and is
    // the one deliberate exception to "sections use their own save APIs": its
    // four mode selects are picked up by collectProductPayload below, because
    // VisibilityModes is a core Product field, not auxiliary section data.
    function productVisibilitySectionAPI() {
        return (typeof ShopandaProductVisibilitySection !== "undefined") ? ShopandaProductVisibilitySection : null;
    }

    function setupProductVisibilitySection(typeSectionsHost, product, visibilityPayload, visibilityError, form) {
        var api = productVisibilitySectionAPI();
        if (!api || !typeSectionsHost) {
            return;
        }
        var body = typeSectionsHost.querySelector('[data-product-type-section-body="visibility"]');
        if (!body) {
            // Section not registered on this deployment (schema out of sync); skip.
            return;
        }
        var modes = api.modesFromProduct(product);
        var state = api.stateFromVisibilityPayload(visibilityPayload, visibilityError);
        body.innerHTML = api.renderSectionHTML(modes, state);
        api.bindAxisChange(document, state);
        // Status freshness (PR-1059 CR): re-render badges/failures using the
        // form's *selected* status (not the persisted one) whenever it
        // changes, so a merchant previewing a status change before saving
        // sees the correct outcome immediately.
        // requires_linked_parent (PR-1068/PR-1073): same live preview for the
        // purchasable gate checkbox on the core product form.
        if (form) {
            api.bindStatusChange(document, form, state);
            api.bindRequiresLinkedParentChange(document, form, state);
        }
        typeSectionsHost._shopandaVisibilityState = state;
    }

    function productCompositionSectionAPI() {
        return (typeof ShopandaProductCompositionSection !== "undefined") ? ShopandaProductCompositionSection : null;
    }

    // Bundle and grouped sections (PR-1066). Mode selects live in the bundle
    // section and are merged by collectProductPayload only when type is bundle.
    // Component and member pickers save through their own routes and render
    // only after the product exists (same moment as the variant panel).
    // List routes reject the other parent type, so only the saved type's picker
    // starts. A later successful save starts the picker for the type just saved.
    function bindCompositionPicker(typeSectionsHost, productID, productType) {
        var sectionAPI = productCompositionSectionAPI();
        if (!sectionAPI || !typeSectionsHost || !productID) {
            return;
        }
        var opts = {
            productID: productID,
            api: api,
            canWrite: userHasPermission("products.write")
        };
        if (productType === "bundle") {
            var bundleBody = typeSectionsHost.querySelector('[data-product-type-section-body="bundle"]');
            if (bundleBody) {
                sectionAPI.bindBundlePicker(bundleBody, opts);
            }
            return;
        }
        if (productType === "grouped") {
            var groupedBody = typeSectionsHost.querySelector('[data-product-type-section-body="grouped"]');
            if (groupedBody) {
                sectionAPI.bindGroupedPicker(groupedBody, opts);
            }
        }
    }

    function setupProductCompositionSections(typeSectionsHost, product, productID, form) {
        var sectionAPI = productCompositionSectionAPI();
        if (!sectionAPI || !typeSectionsHost) {
            return;
        }
        var modes = sectionAPI.modesFromProduct(product);
        var savedType = product && product.type ? String(product.type) : "simple";
        var bundleBody = typeSectionsHost.querySelector('[data-product-type-section-body="bundle"]');
        if (bundleBody) {
            bundleBody.innerHTML = sectionAPI.renderBundleSectionHTML(modes, !!productID);
            sectionAPI.bindBundleModes(bundleBody);
            if (productID && savedType !== "bundle") {
                var bundleHost = bundleBody.querySelector("[data-bundle-picker]");
                if (bundleHost) {
                    bundleHost.innerHTML = '<p class="settings-scope-note">Save the product as a bundle to add components.</p>';
                }
            }
        }
        var groupedBody = typeSectionsHost.querySelector('[data-product-type-section-body="grouped"]');
        if (groupedBody) {
            groupedBody.innerHTML = sectionAPI.renderGroupedSectionHTML(!!productID);
            if (productID && savedType !== "grouped") {
                var groupedHost = groupedBody.querySelector("[data-grouped-picker]");
                if (groupedHost) {
                    groupedHost.innerHTML = '<p class="settings-scope-note">Save the product as grouped to add members.</p>';
                }
            }
        }
        if (productID) {
            bindCompositionPicker(typeSectionsHost, productID, savedType);
        }
        if (form) {
            form._shopandaCompositionBound = true;
        }
    }

    function productLinkedSectionAPI() {
        return (typeof ShopandaProductLinkedSection !== "undefined") ? ShopandaProductLinkedSection : null;
    }

    function productDownloadableSectionAPI() {
        return (typeof ShopandaProductDownloadableSection !== "undefined") ? ShopandaProductDownloadableSection : null;
    }

    function setupProductDownloadableSection(typeSectionsHost, product, productID, form) {
        var sectionAPI = productDownloadableSectionAPI();
        if (!sectionAPI || !typeSectionsHost) {
            return;
        }
        var body = typeSectionsHost.querySelector('[data-product-type-section-body="downloadable"]');
        if (!body) {
            return;
        }
        body.innerHTML = sectionAPI.renderDownloadableSectionHTML(!!productID);
        if (productID) {
            bindDownloadableSection(body, productID);
        }
        if (form) {
            form._shopandaDownloadableBound = true;
        }
    }

    // PR-1980: upsells and cross-sells; logic in product_relations_section.js.
    function setupProductRelationsSection(typeSectionsHost, productID) {
        var sectionAPI = (typeof ShopandaProductRelationsSection !== "undefined") ? ShopandaProductRelationsSection : null;
        if (!sectionAPI || !typeSectionsHost) {
            return;
        }
        var host = typeSectionsHost.querySelector("[data-product-relations-host]");
        if (!host) {
            host = document.createElement("div");
            host.setAttribute("data-product-relations-host", "");
            typeSectionsHost.appendChild(host);
        }
        if (!productID) {
            host.innerHTML = '<h3>Related products</h3><p class="settings-scope-note">Save the product to add upsells and cross-sells.</p>';
            return;
        }
        sectionAPI.bindRelationsSection(host, {
            productID: productID,
            api: api,
            canWrite: userHasPermission("products.write")
        });
    }

    function setupProductVoucherSettings(typeSectionsHost, product, productID) {
        if (!typeSectionsHost || !productID) {
            return;
        }
        var typ = (product && product.type) || "simple";
        var host = typeSectionsHost.querySelector("[data-voucher-settings-host]");
        if (!host) {
            host = document.createElement("div");
            host.setAttribute("data-voucher-settings-host", "");
            host.setAttribute("data-product-type-section", "virtual");
            typeSectionsHost.appendChild(host);
        }
        if (typ !== "virtual") {
            host.style.display = "none";
            return;
        }
        host.style.display = "";
        var ui = voucherUI();
        host.innerHTML = "<h3>Voucher settings</h3><div data-voucher-settings-msg></div><div data-voucher-settings-body>Loading…</div>";
        var body = host.querySelector("[data-voucher-settings-body]");
        var msg = host.querySelector("[data-voucher-settings-msg]");
        api("/admin/products/" + encodeURIComponent(productID) + "/voucher-settings").then(function (res) {
            if (!body) { return; }
            if (res && res.error) {
                body.innerHTML = "<p>" + esc((res.error && res.error.message) || "Failed") + "</p>";
                return;
            }
            body.innerHTML = ui ? ui.settingsFormHTML(res) : "";
            var form = body.querySelector("[data-voucher-settings-form]");
            if (!form) { return; }
            form.addEventListener("submit", function (e) {
                e.preventDefault();
                var payload = {
                    enabled: !!form.elements.enabled.checked,
                    codes_per_unit: Number(form.elements.codes_per_unit.value || 1),
                    max_redemptions: Number(form.elements.max_redemptions.value || 1)
                };
                api("/admin/products/" + encodeURIComponent(productID) + "/voucher-settings", {
                    method: "PUT",
                    body: JSON.stringify(payload)
                }).then(function (putRes) {
                    if (msg) {
                        msg.innerHTML = (putRes && putRes.error)
                            ? '<p role="alert">' + esc((putRes.error && putRes.error.message) || "Save failed") + "</p>"
                            : "<p>Saved.</p>";
                    }
                });
            });
        });
    }

    function bindDownloadableSection(host, productID) {
        var sectionAPI = productDownloadableSectionAPI();
        if (!sectionAPI || !host || !productID) {
            return;
        }
        var filesBox = host.querySelector("[data-downloadable-files]");
        var settingsBox = host.querySelector("[data-downloadable-settings]");
        var canWrite = userHasPermission("products.write");

        function setBusy(busy) {
            host.setAttribute("aria-busy", busy ? "true" : "false");
        }

        function load() {
            setBusy(true);
            Promise.all([
                api("/admin/products/" + encodeURIComponent(productID) + "/downloadable-files"),
                api("/admin/products/" + encodeURIComponent(productID) + "/downloadable-grant-settings")
            ]).then(function (results) {
                setBusy(false);
                var filesBody = results[0] || {};
                var settingsBody = results[1] || {};
                if (filesBody.error) {
                    if (filesBox) {
                        filesBox.innerHTML = '<p role="alert">' + esc((filesBody.error && filesBody.error.message) || "Failed to load files.") + "</p>";
                    }
                } else if (filesBox) {
                    var files = (filesBody.data && filesBody.data.files) || [];
                    filesBox.innerHTML = sectionAPI.filesTableHTML(files);
                    if (!canWrite) {
                        var af = filesBox.querySelector("[data-attach-file-form]");
                        if (af) { af.style.display = "none"; }
                        var uf = filesBox.querySelector("[data-private-upload-form]");
                        if (uf) { uf.style.display = "none"; }
                        filesBox.querySelectorAll("[data-remove-file],[data-replace-file]").forEach(function (btn) { btn.disabled = true; });
                    }
                }
                if (settingsBody.error) {
                    if (settingsBox) {
                        settingsBox.innerHTML = '<p role="alert">' + esc((settingsBody.error && settingsBody.error.message) || "Failed to load settings.") + "</p>";
                    }
                } else if (settingsBox) {
                    var settings = (settingsBody.data && settingsBody.data.settings) || {};
                    settingsBox.innerHTML = sectionAPI.settingsFormHTML(settings);
                    if (!canWrite) {
                        settingsBox.querySelectorAll("input,button").forEach(function (el) { el.disabled = true; });
                    }
                }
                bindActions();
            }).catch(function () {
                setBusy(false);
                if (filesBox) { filesBox.innerHTML = '<p role="alert">Failed to load files.</p>'; }
                if (settingsBox) { settingsBox.innerHTML = '<p role="alert">Failed to load settings.</p>'; }
            });
        }

        function bindActions() {
            if (!canWrite) {
                return;
            }
            var attachForm = host.querySelector("[data-attach-file-form]");
            if (attachForm && !attachForm.getAttribute("data-bound")) {
                attachForm.setAttribute("data-bound", "1");
                attachForm.addEventListener("submit", function (e) {
                    e.preventDefault();
                    var assetID = (attachForm.elements.asset_id.value || "").trim();
                    var position = parseInt(attachForm.elements.position.value || "0", 10);
                    var label = (attachForm.elements.label.value || "").trim();
                    if (!assetID) { return; }
                    api("/admin/products/" + encodeURIComponent(productID) + "/downloadable-files", {
                        method: "POST",
                        body: JSON.stringify({ asset_id: assetID, position: position, label: label })
                    }).then(function (body) {
                        if (body && body.error) {
                            window.alert(body.error.message || "Failed to attach file");
                            return;
                        }
                        load();
                    }).catch(function () {
                        window.alert("Failed to attach file");
                    });
                });
            }
            var uploadForm = host.querySelector("[data-private-upload-form]");
            if (uploadForm && !uploadForm.getAttribute("data-bound")) {
                uploadForm.setAttribute("data-bound", "1");
                uploadForm.addEventListener("submit", function (e) {
                    e.preventDefault();
                    var fileInput = uploadForm.elements.file;
                    if (!fileInput || !fileInput.files || !fileInput.files[0]) { return; }
                    var file = fileInput.files[0];
                    var doUpload = (typeof uploadAsset === "function")
                        ? uploadAsset(file, null, { privateDownload: true })
                        : Promise.reject(new Error("uploadAsset unavailable"));
                    doUpload.then(function (body) {
                        if (body && body.error) {
                            window.alert(body.error.message || "Upload failed");
                            return;
                        }
                        var asset = (body && body.data && (body.data.asset || body.data)) || body.asset || body || {};
                        var assetID = asset.id || asset.asset_id || "";
                        if (!assetID) {
                            window.alert("Upload succeeded but asset id was missing");
                            return;
                        }
                        return api("/admin/products/" + encodeURIComponent(productID) + "/downloadable-files", {
                            method: "POST",
                            body: JSON.stringify({ asset_id: assetID, position: 0, label: asset.filename || file.name || "" })
                        }).then(function (attachBody) {
                            if (attachBody && attachBody.error) {
                                window.alert(attachBody.error.message || "Uploaded but attach failed");
                                return;
                            }
                            load();
                        });
                    }).catch(function () {
                        window.alert("Upload failed");
                    });
                });
            }
            host.querySelectorAll("[data-remove-file]").forEach(function (btn) {
                if (btn.getAttribute("data-bound")) { return; }
                btn.setAttribute("data-bound", "1");
                btn.addEventListener("click", function () {
                    var assetID = btn.getAttribute("data-remove-file") || "";
                    if (!assetID) { return; }
                    confirmAdmin("Remove this file attachment?").then(function (confirmed) {
                        if (!confirmed) { return; }
                        api("/admin/products/" + encodeURIComponent(productID) + "/downloadable-files/" + encodeURIComponent(assetID), {
                            method: "DELETE"
                        }).then(function (body) {
                            if (body && body.error) {
                                window.alert(body.error.message || "Failed to remove");
                                return;
                            }
                            load();
                        }).catch(function () {
                            window.alert("Failed to remove");
                        });
                    });
                });
            });
            host.querySelectorAll("[data-replace-file]").forEach(function (btn) {
                if (btn.getAttribute("data-bound")) { return; }
                btn.setAttribute("data-bound", "1");
                btn.addEventListener("click", function () {
                    var oldID = btn.getAttribute("data-replace-file") || "";
                    var row = btn.closest("tr");
                    var position = row ? parseInt(row.getAttribute("data-position") || "0", 10) : 0;
                    var label = row ? (row.getAttribute("data-label") || "") : "";
                    var newID = window.prompt(
                        "New private asset id to replace " + oldID +
                        ". Grants retarget by asset id (not this product only). Shared assets refuse unless you allow global retarget next:",
                        ""
                    );
                    if (!newID) { return; }
                    confirmAdmin(
                        "Replace this file. Retarget globally moves every download grant on this blob to the new asset. Without retarget, a shared asset is refused.",
                        {
                            raw: true,
                            danger: false,
                            cancelLabel: "Without retarget",
                            confirmLabel: "Retarget globally"
                        }
                    ).then(function (choice) {
                        if (choice !== "confirm" && choice !== "cancel") {
                            return;
                        }
                        var globalRetarget = choice === "confirm";
                        api("/admin/products/" + encodeURIComponent(productID) + "/downloadable-files", {
                            method: "PUT",
                            body: JSON.stringify({
                                old_asset_id: oldID,
                                asset_id: newID.trim(),
                                position: position,
                                label: label,
                                global_retarget: globalRetarget
                            })
                        }).then(function (body) {
                            if (body && body.error) {
                                window.alert(body.error.message || "Failed to replace");
                                return;
                            }
                            load();
                        }).catch(function () {
                            window.alert("Failed to replace");
                        });
                    });
                });
            });
            var settingsForm = host.querySelector("[data-grant-settings-form]");
            if (settingsForm && !settingsForm.getAttribute("data-bound")) {
                settingsForm.setAttribute("data-bound", "1");
                settingsForm.addEventListener("submit", function (e) {
                    e.preventDefault();
                    var payload = {};
                    var expiryRaw = (settingsForm.elements.expiry_days.value || "").trim();
                    var limitRaw = (settingsForm.elements.download_limit.value || "").trim();
                    if (expiryRaw !== "") { payload.expiry_days = parseInt(expiryRaw, 10); }
                    if (limitRaw !== "") { payload.download_limit = parseInt(limitRaw, 10); }
                    api("/admin/products/" + encodeURIComponent(productID) + "/downloadable-grant-settings", {
                        method: "PUT",
                        body: JSON.stringify(payload)
                    }).then(function (body) {
                        if (body && body.error) {
                            window.alert(body.error.message || "Failed to save settings");
                            return;
                        }
                        load();
                    }).catch(function () {
                        window.alert("Failed to save settings");
                    });
                });
            }
            var clearBtn = host.querySelector("[data-clear-grant-settings]");
            if (clearBtn && !clearBtn.getAttribute("data-bound")) {
                clearBtn.setAttribute("data-bound", "1");
                clearBtn.addEventListener("click", function () {
                    confirmAdmin("Clear product grant overrides (use global defaults)?").then(function (confirmed) {
                        if (!confirmed) {
                            return;
                        }
                        api("/admin/products/" + encodeURIComponent(productID) + "/downloadable-grant-settings", {
                            method: "DELETE"
                        }).then(function (body) {
                            if (body && body.error) {
                                window.alert(body.error.message || "Failed to clear settings");
                                return;
                            }
                            load();
                        }).catch(function () {
                            window.alert("Failed to clear settings");
                        });
                    });
                });
            }
        }

        load();
    }

    function setupProductLinkedSection(typeSectionsHost, product, productID, form) {
        var sectionAPI = productLinkedSectionAPI();
        if (!sectionAPI || !typeSectionsHost) {
            return;
        }
        var linkedBody = typeSectionsHost.querySelector('[data-product-type-section-body="linked"]');
        if (!linkedBody) {
            return;
        }
        var requiresLinked = !!(product && product.requires_linked_parent);
        linkedBody.innerHTML = sectionAPI.renderLinkedSectionHTML(!!productID, requiresLinked);
        if (productID) {
            bindLinkedEligibility(linkedBody, productID);
        }
        if (form) {
            form._shopandaLinkedBound = true;
        }
    }

    function bindLinkedEligibility(host, productID) {
        var sectionAPI = productLinkedSectionAPI();
        if (!sectionAPI || !host || !productID) {
            return;
        }
        var parentsBox = host.querySelector("[data-linked-parents]");
        var categoriesBox = host.querySelector("[data-linked-categories]");
        var canWrite = userHasPermission("products.write");
        var categoryOptions = [];

        function setBusy(busy) {
            host.setAttribute("aria-busy", busy ? "true" : "false");
        }

        function load() {
            setBusy(true);
            Promise.all([
                api("/admin/products/" + encodeURIComponent(productID) + "/linked-eligible-parents"),
                api("/admin/products/" + encodeURIComponent(productID) + "/linked-eligible-categories"),
                api("/admin/categories")
            ]).then(function (results) {
                setBusy(false);
                var parentsBody = results[0] || {};
                var catsBody = results[1] || {};
                var allCatsBody = results[2] || {};
                if (parentsBody.error || catsBody.error) {
                    var err = (parentsBody.error || catsBody.error);
                    var msg = '<p role="alert">' + esc((err && err.message) || "Failed to load linked eligibility.") + "</p>";
                    if (parentsBox) { parentsBox.innerHTML = msg; }
                    if (categoriesBox) { categoriesBox.innerHTML = msg; }
                    return;
                }
                var parents = (parentsBody.data && parentsBody.data.parents) || [];
                var categories = (catsBody.data && catsBody.data.categories) || [];
                if (allCatsBody.error) {
                    categoryOptions = [];
                } else {
                    categoryOptions = flattenCategories((allCatsBody.data && allCatsBody.data.categories) || []);
                }
                if (parentsBox) {
                    parentsBox.innerHTML = sectionAPI.parentsTableHTML(parents);
                    if (!canWrite) {
                        var pf = parentsBox.querySelector("[data-add-parent-form]");
                        if (pf) { pf.style.display = "none"; }
                        var picker = parentsBox.querySelector("[data-linked-parent-picker]");
                        if (picker) { picker.style.display = "none"; }
                        parentsBox.querySelectorAll("[data-remove-parent]").forEach(function (btn) { btn.disabled = true; });
                    } else if (sectionAPI.bindLinkedParentPicker) {
                        sectionAPI.bindLinkedParentPicker(parentsBox, {
                            productID: productID,
                            api: api
                        });
                    }
                }
                if (categoriesBox) {
                    categoriesBox.innerHTML = sectionAPI.categoriesTableHTML(categories, categoryOptions);
                    if (allCatsBody.error) {
                        categoriesBox.insertAdjacentHTML("beforeend",
                            '<p role="alert" class="settings-scope-note">Category tree failed to load; paste a category id is unavailable — retry later.</p>');
                    }
                    if (!canWrite) {
                        var cf = categoriesBox.querySelector("[data-add-category-form]");
                        if (cf) { cf.style.display = "none"; }
                        categoriesBox.querySelectorAll("[data-remove-category]").forEach(function (btn) { btn.disabled = true; });
                    }
                }
                bindActions();
            }).catch(function () {
                setBusy(false);
                var fail = '<p role="alert">Failed to load linked eligibility.</p>';
                if (parentsBox) { parentsBox.innerHTML = fail; }
                if (categoriesBox) { categoriesBox.innerHTML = fail; }
            });
        }

        function flattenCategories(nodes, out) {
            out = out || [];
            if (!Array.isArray(nodes)) {
                return out;
            }
            for (var i = 0; i < nodes.length; i++) {
                var n = nodes[i] || {};
                out.push({ id: n.id || "", name: n.name || "", slug: n.slug || "" });
                if (n.children) {
                    flattenCategories(n.children, out);
                }
            }
            return out;
        }

        function bindActions() {
            if (!canWrite) {
                return;
            }
            var addParent = host.querySelector("[data-add-parent-form]");
            if (addParent && !addParent.getAttribute("data-bound")) {
                addParent.setAttribute("data-bound", "1");
                addParent.addEventListener("submit", function (e) {
                    e.preventDefault();
                    var id = (addParent.elements.parent_product_id.value || "").trim();
                    if (!id) { return; }
                    api("/admin/products/" + encodeURIComponent(productID) + "/linked-eligible-parents", {
                        method: "POST",
                        body: JSON.stringify({ parent_product_id: id })
                    }).then(function (body) {
                        if (body && body.error) {
                            window.alert(body.error.message || "Failed to add parent");
                            return;
                        }
                        load();
                    }).catch(function () {
                        window.alert("Failed to add parent");
                    });
                });
            }
            var addCategory = host.querySelector("[data-add-category-form]");
            if (addCategory && !addCategory.getAttribute("data-bound")) {
                addCategory.setAttribute("data-bound", "1");
                addCategory.addEventListener("submit", function (e) {
                    e.preventDefault();
                    var id = (addCategory.elements.category_id.value || "").trim();
                    if (!id) { return; }
                    api("/admin/products/" + encodeURIComponent(productID) + "/linked-eligible-categories", {
                        method: "POST",
                        body: JSON.stringify({ category_id: id })
                    }).then(function (body) {
                        if (body && body.error) {
                            window.alert(body.error.message || "Failed to add category");
                            return;
                        }
                        load();
                    }).catch(function () {
                        window.alert("Failed to add category");
                    });
                });
            }
            host.querySelectorAll("[data-remove-parent]").forEach(function (btn) {
                if (btn.getAttribute("data-bound")) { return; }
                btn.setAttribute("data-bound", "1");
                btn.addEventListener("click", function () {
                    var parentID = btn.getAttribute("data-remove-parent");
                    apiDelete("/admin/products/" + encodeURIComponent(productID) + "/linked-eligible-parents/" + encodeURIComponent(parentID)).then(function (body) {
                        if (body && body.error) {
                            window.alert(body.error.message || "Failed to remove parent");
                            return;
                        }
                        load();
                    }).catch(function () {
                        window.alert("Failed to remove parent");
                    });
                });
            });
            host.querySelectorAll("[data-remove-category]").forEach(function (btn) {
                if (btn.getAttribute("data-bound")) { return; }
                btn.setAttribute("data-bound", "1");
                btn.addEventListener("click", function () {
                    var categoryID = btn.getAttribute("data-remove-category");
                    apiDelete("/admin/products/" + encodeURIComponent(productID) + "/linked-eligible-categories/" + encodeURIComponent(categoryID)).then(function (body) {
                        if (body && body.error) {
                            window.alert(body.error.message || "Failed to remove category");
                            return;
                        }
                        load();
                    }).catch(function () {
                        window.alert("Failed to remove category");
                    });
                });
            });
        }

        load();
    }

    function renderAssignmentsPage(container) {
        if (!userHasPermission("assignments.read")) {
            container.innerHTML = '<h2>Assignments</h2><p role="alert">Your account does not have assignments access.</p>';
            return;
        }
        var ui = window.ShopandaAssignmentAdminUI;
        if (!ui) {
            container.innerHTML = '<h2>Assignments</h2><p role="alert">Assignment admin UI failed to load.</p>';
            return;
        }
        var canWrite = userHasPermission("assignments.write");
        container.innerHTML = ui.pageHTML();
        var msg = document.getElementById("assignment-admin-msg");
        var parentResults = document.getElementById("assignment-parent-results");
        var childResults = document.getElementById("assignment-child-results");
        var parentForm = document.getElementById("assignment-parent-form");
        var childForm = document.getElementById("assignment-child-form");
        var assignForm = document.getElementById("assignment-assign-form");
        var lastParentQuery = null;
        var parentLookupSeq = 0;
        var lastChildUnit = null;
        var childLookupSeq = 0;

        function setMsg(text, isError) {
            msg.innerHTML = text ? ('<p' + (isError ? ' role="alert"' : '') + '>' + esc(text) + '</p>') : '';
        }

        function refreshLookups() {
            if (lastParentQuery) {
                loadParentList(lastParentQuery.unit, lastParentQuery.status, 0, false);
            }
            if (lastChildUnit) {
                loadChildCurrent(lastChildUnit);
            }
        }

        function bindRevoke(root) {
            if (!canWrite || !root) { return; }
            root.querySelectorAll("[data-revoke-id]").forEach(function (btn) {
                btn.addEventListener("click", function () {
                    var id = btn.getAttribute("data-revoke-id");
                    confirmAdmin("Revoke this assignment?").then(function (confirmed) {
                        if (!confirmed) {
                            return;
                        }
                        api("/admin/assignments/" + encodeURIComponent(id) + "/revoke", { method: "POST", body: "{}" }).then(function (body) {
                            if (body && body.error) {
                                setMsg(body.error.message || "Revoke failed", true);
                                return;
                            }
                            setMsg("Assignment revoked.");
                            refreshLookups();
                        }).catch(function () {
                            setMsg("Revoke failed", true);
                        });
                    });
                });
            });
        }

        function bindLoadMore(root) {
            if (!root) { return; }
            var btn = root.querySelector("[data-assignment-load-more]");
            var query = root._assignmentQuery;
            if (!btn || !query) { return; }
            btn.addEventListener("click", function () {
                if (!parentQueryMatches(query)) {
                    return;
                }
                var offset = parseInt(btn.getAttribute("data-offset") || "0", 10) || 0;
                loadParentList(query.unit, query.status, offset, true);
            });
        }

        function parentQueryMatches(query) {
            return !!(lastParentQuery && query &&
                lastParentQuery.unit === query.unit &&
                lastParentQuery.status === query.status);
        }

        function loadParentList(unit, status, offset, append) {
            var query = { unit: unit, status: status || "assigned" };
            lastParentQuery = query;
            var seq = ++parentLookupSeq;
            if (!append) {
                parentResults.innerHTML = "<p>Loading…</p>";
            }
            var q = "parent_unit_id=" + encodeURIComponent(query.unit) +
                "&status=" + encodeURIComponent(query.status) +
                "&offset=" + encodeURIComponent(String(offset || 0));
            api("/admin/assignments?" + q).then(function (body) {
                if (seq !== parentLookupSeq || !parentQueryMatches(query)) {
                    return;
                }
                if (body && body.error) {
                    parentResults.innerHTML = '<p role="alert">' + esc(body.error.message || "Failed to load") + "</p>";
                    return;
                }
                var rows = (body.data && body.data.assignments) || [];
                var hasMore = !!(body.data && body.data.has_more);
                var nextOffset = (offset || 0) + rows.length;
                if (append) {
                    var prev = parentResults._assignmentRows || [];
                    rows = prev.concat(rows);
                }
                parentResults._assignmentRows = rows;
                parentResults._assignmentQuery = query;
                parentResults.innerHTML = ui.assignmentTableHTML(rows, {
                    canWrite: canWrite,
                    hasMore: hasMore,
                    nextOffset: nextOffset
                });
                bindRevoke(parentResults);
                bindLoadMore(parentResults);
            }).catch(function () {
                if (seq !== parentLookupSeq || !parentQueryMatches(query)) {
                    return;
                }
                parentResults.innerHTML = '<p role="alert">Failed to load assignments.</p>';
            });
        }

        function loadChildCurrent(unit) {
            lastChildUnit = unit;
            var seq = ++childLookupSeq;
            childResults.innerHTML = "<p>Loading…</p>";
            api("/admin/assignments/current?child_unit_id=" + encodeURIComponent(unit)).then(function (body) {
                if (seq !== childLookupSeq || lastChildUnit !== unit) {
                    return;
                }
                if (body && body.error) {
                    childResults.innerHTML = '<p role="alert">' + esc(body.error.message || "Failed to load") + "</p>";
                    return;
                }
                var assignment = body.data && body.data.assignment;
                childResults.innerHTML = ui.currentHTML(assignment, { canWrite: canWrite });
                bindRevoke(childResults);
            }).catch(function () {
                if (seq !== childLookupSeq || lastChildUnit !== unit) {
                    return;
                }
                childResults.innerHTML = '<p role="alert">Failed to load current assignment.</p>';
            });
        }

        if (parentForm) {
            parentForm.addEventListener("submit", function (e) {
                e.preventDefault();
                var unit = (parentForm.elements.parent_unit_id.value || "").trim();
                if (!unit) { return; }
                var status = (parentForm.elements.status && parentForm.elements.status.value) || "assigned";
                loadParentList(unit, status, 0, false);
            });
        }

        if (childForm) {
            childForm.addEventListener("submit", function (e) {
                e.preventDefault();
                var unit = (childForm.elements.child_unit_id.value || "").trim();
                if (!unit) { return; }
                loadChildCurrent(unit);
            });
        }

        if (assignForm) {
            if (!canWrite) {
                assignForm.style.display = "none";
            } else {
                assignForm.addEventListener("submit", function (e) {
                    e.preventDefault();
                    var force = !!assignForm.elements.force.checked;
                    function submitAssignment() {
                        var payload = {
                            child_unit_id: (assignForm.elements.child_unit_id.value || "").trim(),
                            parent_unit_id: (assignForm.elements.parent_unit_id.value || "").trim(),
                            force: force,
                            reason: (assignForm.elements.reason.value || "").trim()
                        };
                        api("/admin/assignments", { method: "POST", body: JSON.stringify(payload) }).then(function (body) {
                            if (body && body.error) {
                                setMsg(body.error.message || "Assign failed", true);
                                return;
                            }
                            setMsg("Assignment saved.");
                            if (!lastParentQuery && payload.parent_unit_id) {
                                lastParentQuery = { unit: payload.parent_unit_id, status: "assigned" };
                            }
                            if (!lastChildUnit && payload.child_unit_id) {
                                lastChildUnit = payload.child_unit_id;
                            }
                            refreshLookups();
                        }).catch(function () {
                            setMsg("Assign failed", true);
                        });
                    }
                    if (!force) {
                        submitAssignment();
                        return;
                    }
                    confirmAdmin("Force assign even when order/eligibility checks would refuse?", { danger: false }).then(function (confirmed) {
                        if (confirmed) {
                            submitAssignment();
                        }
                    });
                });
            }
        }
    }

    // Guard async visibility refresh after variant price save: an in-flight GET for
    // product A must not update the form if the merchant navigated to product B.
    function productEditPathID() {
        var m = location.pathname.match(/^\/admin\/products\/([^/]+)$/);
        return m ? decodeURIComponent(m[1]) : "";
    }

    function productEditSessionStillValid(expectedProductID, form, host, state) {
        if (!expectedProductID || expectedProductID !== productEditPathID()) return false;
        if (!form || !form.isConnected) return false;
        if (document.getElementById("product-form") !== form) return false;
        var liveHost = document.getElementById("product-type-sections-host");
        if (!liveHost || liveHost !== host) return false;
        if (liveHost._shopandaVisibilityState !== state) return false;
        return true;
    }

    function refreshProductVisibilityFactsAfterSave(productID, form, host, state) {
        if (!host) {
            host = document.getElementById("product-type-sections-host");
        }
        if (!state && host) {
            state = host._shopandaVisibilityState;
        }
        var visibilityAPI = productVisibilitySectionAPI();
        if (!productID || !visibilityAPI || !state || !form) {
            return;
        }
        if (!productEditSessionStillValid(productID, form, host, state)) {
            return;
        }
        api("/admin/products/" + encodeURIComponent(productID)).then(function (body) {
            if (!productEditSessionStillValid(productID, form, host, state)) {
                return;
            }
            if (body && body.error) {
                return;
            }
            var data = body && body.data;
            if (!data || !data.visibility) {
                return;
            }
            var codes = data.visibility.input_failure_codes;
            if (!Array.isArray(codes)) {
                codes = [];
            }
            if (visibilityAPI.applySavedVisibilityFacts) {
                visibilityAPI.applySavedVisibilityFacts(state, data.visibility);
            } else if (state.kind === "live") {
                state.missingDownloadableFile = !!data.visibility.missing_downloadable_file;
            }
            visibilityAPI.refreshLivePreview(document, form, state, codes);
        }).catch(function () {
            // Preview refresh is best-effort; price save already succeeded.
        });
    }

    function setupProductTypeSectionSwitch(form, root, opts) {
        if (!form) {
            return;
        }
        opts = opts || {};
        var previousType = opts.originalType ? String(opts.originalType) : "simple";
        function currentType() {
            var el = form.elements.type;
            return el && el.value ? el.value : "simple";
        }
        syncProductTypeSections(root || document, currentType());
        var typeEl = form.elements.type;
        if (typeEl && !typeEl.getAttribute("data-product-type-switch-bound")) {
            typeEl.setAttribute("data-product-type-switch-bound", "1");
            typeEl.addEventListener("change", function () {
                var api = productTypeSectionsAPI();
                var args = {
                    confirmOnChange: !!opts.confirmOnChange,
                    previousType: previousType,
                    nextType: typeEl.value,
                    confirmFn: function (message) { return confirmAdmin(message, { danger: false }); }
                };
                var resolved = api && api.resolveTypeChange
                    ? api.resolveTypeChange(args)
                    : resolveTypeChangeFallback(args);
                function apply(decision) {
                    if (!decision) {
                        return;
                    }
                    typeEl.value = decision.type;
                    previousType = decision.previousType;
                    syncProductTypeSections(root || document, currentType());
                }
                if (resolved && typeof resolved.then === "function") {
                    resolved.then(apply);
                    return;
                }
                apply(resolved);
            });
        }
    }

    function resolveTypeChangeFallback(opts) {
        var api = productTypeSectionsAPI();
        if (api && api.resolveTypeChange) {
            return api.resolveTypeChange(opts);
        }
        opts = opts || {};
        var previous = String(opts.previousType || "simple");
        var next = String(opts.nextType || "simple");
        return { type: next, previousType: previous, cancelled: false };
    }

    function productTypeLabelsFromFormFallback(form) {
        var map = {};
        if (!form || !Array.isArray(form.fields)) {
            return map;
        }
        for (var i = 0; i < form.fields.length; i++) {
            var field = form.fields[i];
            if (!field || field.name !== "type") {
                continue;
            }
            var options = field.options || [];
            for (var j = 0; j < options.length; j++) {
                var o = options[j] || {};
                var key = String(o.value == null ? "" : o.value);
                if (key) {
                    map[key] = o.label != null && o.label !== "" ? String(o.label) : key;
                }
            }
        }
        return map;
    }

    function applyProductTypeCellLabelsFallback(root, labels) {
        if (!root || typeof root.querySelectorAll !== "function") {
            return;
        }
        var cells = root.querySelectorAll("[data-product-type-cell]");
        for (var i = 0; i < cells.length; i++) {
            var raw = cells[i].getAttribute("data-product-type-cell");
            var key = raw == null ? "" : String(raw);
            cells[i].textContent = (labels && Object.prototype.hasOwnProperty.call(labels, key)) ? labels[key] : key;
        }
    }

    // Inline fallback when product_type_sections.js failed to load.
    function productTypeSelectNeedsUnknownOption(options, selectedValue) {
        var api = productTypeSectionsAPI();
        if (api && api.selectNeedsUnknownOption) {
            return api.selectNeedsUnknownOption(options, selectedValue);
        }
        var selected = String(selectedValue || "");
        if (!selected) {
            return false;
        }
        var list = options || [];
        for (var i = 0; i < list.length; i++) {
            if (String(list[i].value) === selected) {
                return false;
            }
        }
        return true;
    }

    function saveProductTranslations(productID, activeScope, fields, form, msg) {
        var entries = collectProductTranslationPayload(fields, form);
        if (!activeScope.language || !entries) {
            msg.innerHTML = '<p>Saved.</p>';
            return;
        }
        api("/admin/products/" + encodeURIComponent(productID) + "/translations", {
            method: "PUT",
            body: JSON.stringify({ entries: entries })
        }).then(function (body) {
            if (body && body.error) {
                msg.innerHTML = '<p role="alert">' + esc(body.error.message || "Save failed") + '</p>';
                return;
            }
            msg.innerHTML = '<p>Saved.</p>';
        }).catch(function () {
            msg.innerHTML = '<p role="alert">Save failed.</p>';
        });
    }

    function productFieldScope(field) {
        if (field && field.meta && typeof field.meta.scope === "string" && field.meta.scope) {
            return field.meta.scope;
        }
        return "global";
    }

    function renderProductFieldScopeBadge(scope) {
        if (scope === "store") {
            return ' <span class="settings-scope-badge settings-scope-badge-store">Store-scoped</span>';
        }
        if (scope === "translatable") {
            return ' <span class="settings-scope-badge settings-scope-badge-translatable">Translatable</span>';
        }
        return ' <span class="settings-scope-badge settings-scope-badge-global">Global</span>';
    }

    function renderProductScopeBanner(scope) {
        var banner = document.getElementById("product-scope-banner");
        if (!banner) {
            return;
        }
        var language = scope && scope.language ? scope.language : "";
        var storeID = scope && scope.storeID ? scope.storeID : "";
        var currency = scope && scope.currency ? scope.currency : "";
        var meta = "";
        if (storeID) {
            meta += ' Store: <strong>' + esc(storeID) + '</strong>.';
        }
        if (currency) {
            meta += ' Currency: <strong>' + esc(currency) + '</strong>.';
        }
        if (language) {
            var priceNote = "";
            if (currency) {
                priceNote = storeID
                    ? " Variant prices edit the store override for this currency."
                    : " Variant prices edit the global/default price for this currency.";
            }
            banner.innerHTML = '<p><strong>Current catalog scope:</strong> Translatable fields edit the <strong>' + esc(language) + '</strong> translation; global fields apply to all stores and languages.' + priceNote + meta + ' Change language in the header switcher to edit another translation.</p>';
            return;
        }
        var priceNoteGlobal = "";
        if (currency) {
            priceNoteGlobal = storeID
                ? " Variant prices edit the store override for this currency."
                : " Variant prices edit the global/default price for this currency.";
        }
        banner.innerHTML = '<p><strong>Current catalog scope:</strong> Global defaults. Select a language in the header switcher to edit per-language translations.' + priceNoteGlobal + meta + '</p>';
    }

    function setupProductCategoryAssignment(productID) {
        var panel = document.getElementById('product-category-panel');
        var msg = document.getElementById('product-category-msg');
        var body = document.getElementById('product-category-body');
        var categoriesTree = [];
        var assignedLookup = {};
        var searchTerm = '';
        var canWrite = userHasPermission('categories.write');
        if (!panel || !msg || !body) {
            return;
        }
        panel.style.display = '';

        function setMessage(text, isError) {
            msg.innerHTML = text ? '<p' + (isError ? ' role="alert"' : ' role="status" aria-live="polite"') + '>' + esc(text) + '</p>' : '';
        }

        function loadAssignments() {
            body.innerHTML = '<p>Loading…</p>';
            Promise.all([
                api('/admin/products/' + encodeURIComponent(productID)),
                api('/admin/categories')
            ]).then(function (results) {
                var productBody = results[0] || {};
                var categoriesBody = results[1] || {};
                if (categoriesBody.error && categoriesBody.error.code === 'forbidden') {
                    body.innerHTML = '<p role="alert">Your account does not have categories access, so category assignment is unavailable.</p>';
                    return;
                }

                var categories = normalizeCategoryTree(categoriesBody.data && categoriesBody.data.categories);
                var assignedIDs = (productBody.data && productBody.data.category_ids) || [];
                if (!Array.isArray(categories) || !Array.isArray(assignedIDs)) {
                    body.innerHTML = '<p role="alert">' + esc(extractErrorMessage(productBody.error ? productBody : categoriesBody, 'Failed to load assigned categories.')) + '</p>';
                    return;
                }

                categoriesTree = categories;
                assignedLookup = {};
                for (var i = 0; i < assignedIDs.length; i++) {
                    assignedLookup[String(assignedIDs[i] || '')] = true;
                }
                renderPicker();
            }).catch(function (err) {
                body.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load assigned categories.')) + '</p>';
            });
        }

        function renderPicker() {
            body.innerHTML = renderProductCategoryPickerBody(categoriesTree, assignedLookup, canWrite, searchTerm);
            bindProductCategoryPickerActions(productID, body, assignedLookup, canWrite, function (term) {
                searchTerm = term;
                renderPicker();
            }, setMessage, loadAssignments);
        }

        loadAssignments();
    }

    function countAssignedCategories(assignedLookup) {
        if (!assignedLookup) {
            return 0;
        }
        var count = 0;
        for (var id in assignedLookup) {
            if (Object.prototype.hasOwnProperty.call(assignedLookup, id) && assignedLookup[id]) {
                count += 1;
            }
        }
        return count;
    }

    function filterCategoryTreeForSearch(nodes, searchTerm) {
        if (!Array.isArray(nodes)) {
            return [];
        }
        var query = String(searchTerm || '').trim().toLowerCase();
        if (!query) {
            return nodes.slice();
        }
        var out = [];
        for (var i = 0; i < nodes.length; i++) {
            var node = nodes[i] || {};
            var text = ((node.name || '') + ' ' + (node.slug || '') + ' ' + (node.id || '')).toLowerCase();
            var filteredChildren = filterCategoryTreeForSearch(node.children, searchTerm);
            if (text.indexOf(query) !== -1 || filteredChildren.length > 0) {
                out.push({
                    id: node.id || '',
                    name: node.name || '',
                    slug: node.slug || '',
                    position: node.position,
                    children: filteredChildren
                });
            }
        }
        return out;
    }

    function renderProductCategoryPickerBody(categoriesTree, assignedLookup, canWrite, searchTerm) {
        var assignedCount = countAssignedCategories(assignedLookup);
        var html = '<div class="product-category-picker" data-product-category-mutation-busy="0" aria-busy="false">';
        html += '<label>Filter categories<input type="search" id="product-category-search" placeholder="Search by name or slug" value="' + esc(searchTerm || '') + '"></label>';
        html += '<p class="settings-scope-note" id="product-category-assigned-count">' + esc(String(assignedCount)) + ' ' + (assignedCount === 1 ? 'category' : 'categories') + ' assigned.</p>';
        if (!canWrite) {
            html += '<p class="settings-scope-note">Your account can view assignments but cannot change them without categories write access.</p>';
        }
        html += renderProductCategoryPickerTree(categoriesTree, assignedLookup, canWrite, searchTerm);
        html += '</div>';
        return html;
    }

    function renderProductCategoryPickerTree(categoriesTree, assignedLookup, canWrite, searchTerm) {
        var filtered = filterCategoryTreeForSearch(categoriesTree, searchTerm);
        if (!filtered.length) {
            if (!Array.isArray(categoriesTree) || categoriesTree.length === 0) {
                return '<p class="settings-scope-note">No categories exist yet. Create categories under ' + adminScreenLink('/admin/catalog/categories') + '.</p>';
            }
            return '<p class="settings-scope-note">No categories match this filter.</p>';
        }
        return '<ul class="admin-tree-list product-category-tree">' + renderProductCategoryPickerNodes(filtered, assignedLookup, canWrite) + '</ul>';
    }

    function renderProductCategoryPickerNodes(nodes, assignedLookup, canWrite) {
        if (!Array.isArray(nodes) || nodes.length === 0) {
            return '';
        }
        var html = '';
        for (var i = 0; i < nodes.length; i++) {
            var node = nodes[i] || {};
            var categoryID = String(node.id || '');
            var categoryLabel = esc(node.name || node.slug || node.id || 'Category');
            var checked = assignedLookup[categoryID] ? ' checked' : '';
            var disabled = canWrite ? '' : ' disabled';
            var children = Array.isArray(node.children) ? node.children : [];
            html += '<li><label class="product-category-tree-label">' +
                '<input type="checkbox" data-product-category-toggle="' + esc(categoryID) + '"' + checked + disabled + ' aria-label="Assign category ' + categoryLabel + '">' +
                ' <strong>' + categoryLabel + '</strong> <span class="settings-scope-note">/' + esc(node.slug || categoryID) + '</span></label>';
            if (children.length > 0) {
                html += '<ul class="admin-tree-list">' + renderProductCategoryPickerNodes(children, assignedLookup, canWrite) + '</ul>';
            }
            html += '</li>';
        }
        return html;
    }

    function bindProductCategoryPickerActions(productID, container, assignedLookup, canWrite, setSearchTerm, setMessage, reload) {
        var picker = container.querySelector('.product-category-picker');

        function isMutationBusy() {
            return picker && picker.getAttribute('data-product-category-mutation-busy') === '1';
        }

        function setMutationBusy(isBusy) {
            if (picker) {
                picker.setAttribute('data-product-category-mutation-busy', isBusy ? '1' : '0');
                picker.setAttribute('aria-busy', isBusy ? 'true' : 'false');
            }
            var inputs = container.querySelectorAll('[data-product-category-toggle]');
            for (var i = 0; i < inputs.length; i++) {
                inputs[i].disabled = !canWrite || isBusy;
            }
        }

        function updateAssignedCount() {
            var countEl = document.getElementById('product-category-assigned-count');
            if (!countEl) {
                return;
            }
            var assignedCount = countAssignedCategories(assignedLookup);
            countEl.textContent = assignedCount + ' ' + (assignedCount === 1 ? 'category' : 'categories') + ' assigned.';
        }

        var searchInput = document.getElementById('product-category-search');
        if (searchInput) {
            searchInput.addEventListener('input', function () {
                setSearchTerm(this.value || '');
            });
        }

        var toggles = container.querySelectorAll('[data-product-category-toggle]');
        for (var j = 0; j < toggles.length; j++) {
            toggles[j].addEventListener('change', function (e) {
                if (!canWrite || isMutationBusy()) {
                    e.target.checked = !e.target.checked;
                    return;
                }
                var categoryID = e.target.getAttribute('data-product-category-toggle');
                if (!categoryID) {
                    return;
                }
                var shouldAssign = !!e.target.checked;
                setMessage('Saving category assignment...', false);
                setMutationBusy(true);
                api('/admin/categories/' + encodeURIComponent(categoryID) + '/products/' + encodeURIComponent(productID), {
                    method: shouldAssign ? 'POST' : 'DELETE'
                }).then(function (body) {
                    if (body && body.error) {
                        e.target.checked = !shouldAssign;
                        setMessage(body.error.message || (shouldAssign ? 'Failed to assign category.' : 'Failed to remove category.'), true);
                        setMutationBusy(false);
                        return;
                    }
                    if (shouldAssign) {
                        assignedLookup[categoryID] = true;
                        setMessage('Category assigned.', false);
                    } else {
                        delete assignedLookup[categoryID];
                        setMessage('Category removed from product.', false);
                    }
                    updateAssignedCount();
                    setMutationBusy(false);
                }).catch(function (err) {
                    e.target.checked = !shouldAssign;
                    setMessage(extractErrorMessage(err, shouldAssign ? 'Failed to assign category.' : 'Failed to remove category.'), true);
                    setMutationBusy(false);
                });
            });
        }
    }

    function clampPagedOffset(offset, limit, total) {
        var pageLimit = Number(limit || 0);
        if (pageLimit <= 0 || total <= 0) {
            return 0;
        }
        var rawOffset = Number(offset || 0);
        if (rawOffset <= 0) {
            return 0;
        }
        var maxOffset = Math.floor((total - 1) / pageLimit) * pageLimit;
        return rawOffset > maxOffset ? maxOffset : rawOffset;
    }

    function renderSchemaField(field, product, translations, isEdit) {
        var name = field.name;
        var scope = productFieldScope(field);
        var label = esc(field.label || name) + renderProductFieldScopeBadge(scope);
        var value = field.default;
        if (product && product[name] != null) {
            value = product[name];
        } else if (product && product.attributes && product.attributes[name] != null) {
            value = product.attributes[name];
        }
        if (isEdit && scope === "translatable" && translations && typeof translations[name] === "string" && translations[name] !== "") {
            value = translations[name];
        }
        if (value == null) {
            value = "";
        }

        if (field.type === "textarea") {
            return '<label>' + label + '<textarea name="' + esc(name) + '" rows="4" ' + (field.required ? 'required' : '') + '>' + esc(String(value)) + '</textarea></label>';
        }
        if (field.type === "number") {
            return '<label>' + label + '<input type="number" name="' + esc(name) + '" value="' + esc(String(value)) + '" ' + (field.required ? 'required' : '') + '></label>';
        }
        if (field.type === "checkbox") {
            var checked = value ? 'checked' : '';
            return '<label><input type="checkbox" name="' + esc(name) + '" ' + checked + '> ' + label + '</label>';
        }
        if (field.type === "select") {
            var opts = '<label>' + label + '<select name="' + esc(name) + '"' + (field.required ? ' required' : '') + '>';
            var selected = String(value);
            var options = field.options || [];
            if (productAttributeSelectNeedsEmptyOption(field)) {
                opts += '<option value=""' + (selected === "" ? ' selected' : '') + '>—</option>';
            }
            if (name === "type" && productTypeSelectNeedsUnknownOption(options, selected)) {
                // Preserve corrupt/legacy type on save instead of coercing to first option.
                opts += '<option value="' + esc(selected) + '" selected>' + esc(selected) + ' (unknown)</option>';
            }
            for (var i = 0; i < options.length; i++) {
                var o = options[i];
                var isSel = String(o.value) === selected ? ' selected' : '';
                opts += '<option value="' + esc(o.value) + '"' + isSel + '>' + esc(o.label) + '</option>';
            }
            opts += '</select></label>';
            return opts;
        }
        return '<label>' + label + '<input type="text" name="' + esc(name) + '" value="' + esc(String(value)) + '" ' + (field.required ? 'required' : '') + '></label>';
    }

    // Product form attribute sections (PR-1993) — helpers in product_attribute_groups.js.
    function productAttributeGroupsAPI() {
        return (typeof ShopandaProductAttributeGroups !== "undefined") ? ShopandaProductAttributeGroups : null;
    }

    function renderProductSchemaFields(fields, product, translations, isEdit) {
        var render = function (f) { return renderSchemaField(f, product, translations, isEdit); };
        var weightHTML = productWeightSectionHTML(product) + productTaxClassFieldHTML(product);
        var groupsAPI = productAttributeGroupsAPI();
        if (groupsAPI && groupsAPI.fieldsHTML) {
            return groupsAPI.fieldsHTML(fields, render, { afterGroup: "basic", html: weightHTML });
        }
        var html = "";
        for (var i = 0; i < fields.length; i++) {
            html += render(fields[i]);
        }
        return html + weightHTML;
    }

    // Shop regional settings (PR-2214): the weight unit for product weights
    // and rate tiers. Loaded once; a failed load is not kept and falls back
    // to kg, the unit the API takes.
    var shopWeightUnit = "kg";
    var shopRegionalRequest = null;

    function loadShopRegional() {
        if (!shopRegionalRequest) {
            shopRegionalRequest = api("/admin/regional").then(function (body) {
                var unit = body && body.data && body.data.weight_unit;
                if (body && body.error) {
                    shopRegionalRequest = null;
                    return shopWeightUnit;
                }
                shopWeightUnit = unit === "lb" ? "lb" : "kg";
                return shopWeightUnit;
            }, function () {
                shopRegionalRequest = null;
                return shopWeightUnit;
            });
        }
        return shopRegionalRequest;
    }

    function weightUnitLabel() {
        return shopWeightUnit === "lb" ? "lb" : "kg";
    }

    function weightEntryToKgText(text) {
        var weightAPI = productWeightFieldAPI();
        return weightAPI ? weightAPI.toKgText(text, shopWeightUnit) : String(text || "").trim();
    }

    // Product tax class (PR-1913e) — helpers in product_tax_class_field.js.
    // productTaxHints holds the rates, store country and default class for
    // the option labels; null (labels only) until loaded or when a load fails.
    var productTaxHints = null;

    function productTaxClassFieldAPI() {
        return (typeof ShopandaProductTaxClassField !== "undefined") ? ShopandaProductTaxClassField : null;
    }

    function productTaxClassFieldHTML(product) {
        var taxAPI = productTaxClassFieldAPI();
        return taxAPI ? taxAPI.fieldHTML(product ? product.tax_class : "", productTaxHints) : "";
    }

    function appendProductTaxClassPayload(form, payload) {
        var taxAPI = productTaxClassFieldAPI();
        if (taxAPI) {
            taxAPI.appendPayload(form, payload);
        }
    }

    // loadProductTaxHints reads the tax rates and the active store's default
    // class; the country is the active store's (default store without one).
    // It always resolves: a failure leaves productTaxHints null.
    function loadProductTaxHints() {
        return Promise.all([api("/admin/tax-rates"), api("/admin/config?group=tax")]).then(function (loaded) {
            var rates = loaded[0] && loaded[0].data && loaded[0].data.rates;
            if (!Array.isArray(rates) || (loaded[1] && loaded[1].error)) {
                productTaxHints = null;
                return;
            }
            var payload = settingsPayloadFromResult(loaded[1]);
            var storeID = adminScope.store_id || "";
            var country = "";
            for (var i = 0; i < adminScopeStores.length; i++) {
                var st = adminScopeStores[i];
                if ((storeID && st.id === storeID) || (!storeID && st.is_default)) {
                    country = st.country || "";
                }
            }
            productTaxHints = {
                rates: rates,
                country: country,
                storeID: storeID,
                defaultClass: String(valueOf(payload.entries, "tax.default_class", "standard") || "standard")
            };
        }, function () {
            productTaxHints = null;
        });
    }

    // Product weight (PR-1992) — helpers in product_weight_field.js.
    function productWeightFieldAPI() {
        return (typeof ShopandaProductWeightField !== "undefined") ? ShopandaProductWeightField : null;
    }

    function productWeightSectionHTML(product) {
        var weightAPI = productWeightFieldAPI();
        return weightAPI ? weightAPI.sectionHTML(product && product.weight, shopWeightUnit) : "";
    }

    function appendProductWeightPayload(form, payload) {
        var weightAPI = productWeightFieldAPI();
        if (weightAPI) {
            weightAPI.appendPayload(form, payload, shopWeightUnit);
        }
    }

    function bindProductWeightField(form) {
        var weightAPI = productWeightFieldAPI();
        if (weightAPI) {
            weightAPI.bind(form);
        }
    }

    function productWeightVariantCell(grams) {
        var weightAPI = productWeightFieldAPI();
        if (weightAPI) {
            return weightAPI.variantCellHTML(grams, shopWeightUnit);
        }
        return '<input data-field="weight" type="text" inputmode="decimal" aria-label="Weight in ' + weightUnitLabel() + '" value="">';
    }

    function productAttributeSelectNeedsEmptyOption(field) {
        var groupsAPI = productAttributeGroupsAPI();
        return !!(groupsAPI && groupsAPI.needsEmptyOption && groupsAPI.needsEmptyOption(field));
    }

    // An empty optional attribute select is sent as null, not "".
    function productAttributeEmptySelectValue(field, value) {
        return (value === "" && productAttributeSelectNeedsEmptyOption(field)) ? null : value;
    }

    function collectProductPayload(fields, form, isEdit) {
        var payload = { attributes: {} };
        for (var i = 0; i < fields.length; i++) {
            var f = fields[i];
            var el = form.elements[f.name];
            if (!el) {
                continue;
            }
            // In edit mode translatable fields are persisted via the per-language
            // translations API, so leave the global product values untouched.
            if (isEdit && productFieldScope(f) === "translatable") {
                continue;
            }
            var v;
            if (f.type === "checkbox") {
                v = !!el.checked;
            } else if (f.type === "number") {
                v = el.value === "" ? null : parseFloat(el.value);
            } else {
                v = productAttributeEmptySelectValue(f, el.value);
            }

            var api = productTypeSectionsAPI();
            if (api && api.assignProductField) {
                api.assignProductField(payload, f.name, v);
            } else if (f.name === "name" || f.name === "slug" || f.name === "description" || f.name === "status" || f.name === "type") {
                payload[f.name] = v;
            } else {
                payload.attributes[f.name] = v;
            }
        }
        if (form.elements.image_asset_id && (form.getAttribute("data-media-dirty") === "true" || form.elements.image_asset_id.value || form.elements.image_url.value)) {
            payload.attributes.image_asset_id = form.elements.image_asset_id.value;
            payload.attributes.image_url = form.elements.image_url.value;
            if (form.elements.image_size) {
                payload.attributes.image_size = mediaSizeFieldValue(form);
            }
        }
        appendProductGalleryPayload(form, payload);
        appendProductWeightPayload(form, payload);
        appendProductTaxClassPayload(form, payload);
        if (Object.keys(payload.attributes).length === 0) {
            delete payload.attributes;
        }
        // Visibility selects render into #product-type-sections-host, a sibling
        // of #product-form (not a descendant) — see setupProductVisibilitySection.
        var visibilityAPI = productVisibilitySectionAPI();
        if (visibilityAPI && document.getElementById(visibilityAPI.selectID(visibilityAPI.AXES[0].key))) {
            payload.visibility_modes = visibilityAPI.collectModes(document);
        }
        var compositionAPI = productCompositionSectionAPI();
        if (compositionAPI && compositionAPI.collectModes) {
            var typeEl = form.elements.type;
            var productType = typeEl && typeEl.value ? typeEl.value : "simple";
            var bundleModes = compositionAPI.collectModes(document, productType);
            if (bundleModes) {
                payload.pricing_mode = bundleModes.pricing_mode;
                payload.stock_mode = bundleModes.stock_mode;
                payload.explode_order_lines = bundleModes.explode_order_lines;
            }
        }
        return payload;
    }

    function collectProductTranslationPayload(fields, form) {
        var entries = {};
        var has = false;
        for (var i = 0; i < fields.length; i++) {
            var f = fields[i];
            if (productFieldScope(f) !== "translatable") {
                continue;
            }
            var el = form.elements[f.name];
            if (!el) {
                continue;
            }
            entries[f.name] = el.value;
            has = true;
        }
        return has ? entries : null;
    }

    function renderProductMediaField(product) {
        var attrs = product && product.attributes ? product.attributes : {};
        var assetID = attrs.image_asset_id || "";
        var imageURL = attrs.image_url || "";
        return '' +
            '<section class="product-media-field">' +
            '<h3>Featured Image</h3>' +
            '<input type="hidden" name="image_asset_id" value="' + esc(assetID) + '">' +
            '<input type="hidden" name="image_url" value="' + esc(imageURL) + '">' +
            '<div id="product-image-preview" class="product-image-preview">' + renderProductMediaPreview(assetID, imageURL) + '</div>' +
            '<div class="media-field-actions">' +
            '<button type="button" id="choose-product-image">Choose From Library</button>' +
            '<button type="button" id="clear-product-image" class="secondary">Clear</button>' +
            '</div>' +
            renderMediaSizeField("product-image-size", attrs.image_size) +
            '</section>';
    }

    function renderProductMediaPreview(assetID, imageURL) {
        if (!assetID && !imageURL) {
            return '<p>No image selected.</p>';
        }
        var html = '';
        if (imageURL) {
            html += '<img src="' + esc(imageURL) + '" alt="Selected product image">';
        }
        html += '<p>Asset ID: ' + esc(assetID || 'n/a') + '</p>';
        return html;
    }

    // Gallery images after the featured image (PR-1990); see product_gallery_field.js.
    function renderProductGalleryField(product) {
        if (typeof ShopandaProductGalleryField === "undefined") {
            return "";
        }
        var attrs = product && product.attributes ? product.attributes : {};
        return ShopandaProductGalleryField.sectionHTML(ShopandaProductGalleryField.fromAttributes(attrs));
    }

    function setupProductGalleryField(form, product) {
        if (typeof ShopandaProductGalleryField === "undefined") {
            return;
        }
        var attrs = product && product.attributes ? product.attributes : {};
        form._shopandaGallery = ShopandaProductGalleryField.bind(document, ShopandaProductGalleryField.fromAttributes(attrs), {
            openPicker: openMediaPicker
        });
    }

    // appendProductGalleryPayload sends gallery_images only when the product
    // had some or the list was changed, like the featured image fields.
    function appendProductGalleryPayload(form, payload) {
        var gallery = form && form._shopandaGallery;
        if (!gallery) {
            return;
        }
        var state = gallery.state();
        if (state.dirty) {
            payload.attributes[ShopandaProductGalleryField.ATTR] = state.list;
        }
    }

    // Size choice for an attached image (PR-1991); see media_size_choice.js.
    function renderMediaSizeField(id, current) {
        if (typeof ShopandaMediaSizeChoice === "undefined") {
            return "";
        }
        return ShopandaMediaSizeChoice.fieldHTML(id, current);
    }

    function refreshMediaSizeField(id, asset) {
        var select = document.getElementById(id);
        if (select && typeof ShopandaMediaSizeChoice !== "undefined") {
            ShopandaMediaSizeChoice.setSizes(select, ShopandaMediaSizeChoice.sizesFromAsset(asset));
        }
    }

    function resetMediaSizeField(id) {
        var select = document.getElementById(id);
        if (select) {
            select.value = "auto";
        }
    }

    function mediaSizeFieldValue(form) {
        var select = form && form.elements ? form.elements.image_size : null;
        if (!select || typeof ShopandaMediaSizeChoice === "undefined") {
            return "";
        }
        return ShopandaMediaSizeChoice.normalize(select.value);
    }

    // Hero block image from the media library (PR-1991): keeps the asset id
    // so the storefront can use its stored sizes. Typing a URL drops the id.
    function renderHeroImagePickerFields(config) {
        return '' +
            '<input type="hidden" name="image_asset_id" value="' + esc(config.image_asset_id || "") + '">' +
            '<div class="media-field-actions"><button type="button" id="choose-hero-image" class="secondary">Choose From Library</button></div>' +
            renderMediaSizeField("hero-image-size", config.image_size);
    }

    function setupHeroImagePicker(form) {
        var chooseBtn = document.getElementById("choose-hero-image");
        if (!chooseBtn || !form.elements.image_url || !form.elements.image_asset_id) {
            return;
        }
        chooseBtn.addEventListener("click", function () {
            openMediaPicker(function (asset) {
                form.elements.image_url.value = asset.url || "";
                form.elements.image_asset_id.value = asset.id || "";
                refreshMediaSizeField("hero-image-size", asset);
            });
        });
        form.elements.image_url.addEventListener("input", function () {
            form.elements.image_asset_id.value = "";
        });
    }

    function setupProductMediaPicker(form, product) {
        var chooseBtn = document.getElementById("choose-product-image");
        var clearBtn = document.getElementById("clear-product-image");
        var assetInput = form.elements.image_asset_id;
        var urlInput = form.elements.image_url;
        var preview = document.getElementById("product-image-preview");

        if (product && product.attributes && (product.attributes.image_asset_id || product.attributes.image_url)) {
            form.setAttribute("data-media-dirty", "true");
        }

        function updatePreview() {
            preview.innerHTML = renderProductMediaPreview(assetInput.value, urlInput.value);
        }

        chooseBtn.addEventListener("click", function () {
            openMediaPicker(function (asset) {
                assetInput.value = asset.id || "";
                urlInput.value = asset.url || "";
                form.setAttribute("data-media-dirty", "true");
                refreshMediaSizeField("product-image-size", asset);
                updatePreview();
            });
        });

        clearBtn.addEventListener("click", function () {
            assetInput.value = "";
            urlInput.value = "";
            form.setAttribute("data-media-dirty", "true");
            resetMediaSizeField("product-image-size");
            updatePreview();
        });
    }

    function setupVariantPanel(productID) {
        var panel = document.getElementById("variant-panel");
        panel.style.display = "block";

        function loadVariants() {
            var list = document.getElementById("variant-list");
            var variantsPromise = api("/admin/products/" + encodeURIComponent(productID) + "/variants");
            var fieldsPromise = userHasPermission("extensions.read")
                ? api("/admin/extensions/fields?target_type=variant")
                : Promise.resolve(null);
            Promise.all([variantsPromise, fieldsPromise]).then(function (results) {
                var body = results[0];
                var fieldsBody = results[1];
                var variants = normalizeVariants(body && body.data && body.data.variants ? body.data.variants : []);
                var extensionFields = [];
                if (fieldsBody && !fieldsBody.error) {
                    extensionFields = filterProductExtensionFields(fieldsBody.data && fieldsBody.data.fields);
                }
                renderVariants(list, productID, variants, loadVariants, extensionFields);
            }).catch(function () {
                list.innerHTML = '<p role="alert">Failed to load variants.</p>';
            });
        }

        var createForm = document.getElementById("variant-create-form");
        var msg = document.getElementById("variant-msg");
        createForm.addEventListener("submit", function (e) {
            e.preventDefault();
            var payload = {
                sku: createForm.elements.sku.value,
                name: createForm.elements.name.value
            };
            var w = weightEntryToKgText(createForm.elements.weight.value);
            if (w !== "") {
                payload.weight = w;
            }
            api("/admin/products/" + encodeURIComponent(productID) + "/variants", {
                method: "POST",
                body: JSON.stringify(payload)
            }).then(function (body) {
                if (body && body.error) {
                    msg.innerHTML = '<p role="alert">' + esc(body.error.message || "Create variant failed") + '</p>';
                    return;
                }
                msg.innerHTML = '<p>Variant added.</p>';
                createForm.reset();
                loadVariants();
            }).catch(function () {
                msg.innerHTML = '<p role="alert">Create variant failed.</p>';
            });
        });

        loadVariants();
    }

    function renderVariants(container, productID, variants, reload, extensionFields) {
        extensionFields = extensionFields || [];
        var hasExtensions = extensionFields.length > 0;
        if (!variants || variants.length === 0) {
            container.innerHTML = '<p>No variants yet.</p>';
            return;
        }
        var currency = adminScope.currency || '';
        var storeID = adminScope.store_id || '';
        var priceScopeBadge = storeID
            ? renderProductFieldScopeBadge('store')
            : renderProductFieldScopeBadge('global');
        var priceHeader = currency ? ('Price in ' + esc(currency) + ', smallest unit (' + esc(minorUnitsExample(currency)) + ')' + priceScopeBadge) : ('Price' + priceScopeBadge);
        var colCount = 5 + (hasExtensions ? 1 : 0);
        var html = '<table class="admin-table"><thead><tr><th scope="col">SKU</th><th scope="col">Name</th><th scope="col">Weight</th><th scope="col">' + priceHeader + '</th><th scope="col">Action</th>';
        if (hasExtensions) {
            html += '<th scope="col">Extensions</th>';
        }
        html += '</tr></thead><tbody>';
        for (var i = 0; i < variants.length; i++) {
            var v = variants[i];
            var variantLabel = esc((v.sku || v.name || v.id || 'variant'));
            html += '<tr data-variant-id="' + esc(v.id) + '">';
            html += '<td><input data-field="sku" value="' + esc(v.sku || '') + '"></td>';
            html += '<td><input data-field="name" value="' + esc(v.name || '') + '"></td>';
            html += '<td>' + productWeightVariantCell(v.weightGrams) + '</td>';
            if (currency) {
                html += '<td><input data-field="price" type="number" step="1" min="0" aria-label="Store price for ' + variantLabel + '"><span class="variant-price-scope-hint settings-scope-note"></span> <button type="button" aria-label="Save price ' + variantLabel + '" class="variant-price-save-btn">Save Price</button></td>';
            } else {
                html += '<td><span class="settings-scope-note">Select a currency context to edit price.</span></td>';
            }
            html += '<td><button type="button" aria-label="Save variant ' + variantLabel + '" class="variant-save-btn">Save</button></td>';
            if (hasExtensions) {
                html += '<td><button type="button" class="variant-extensions-toggle-btn" aria-expanded="false" aria-label="Edit extensions for ' + variantLabel + '">Extensions</button></td>';
            }
            html += '</tr>';
            if (hasExtensions) {
                html += '<tr class="variant-extensions-row" data-variant-id="' + esc(v.id) + '" hidden>' +
                    '<td colspan="' + colCount + '">' +
                    '<div class="variant-extensions-panel">' +
                    '<p class="settings-scope-note">Custom fields registered for the variant scope.</p>' +
                    '<div class="variant-extensions-msg"></div>' +
                    '<form class="variant-extensions-form" data-variant-id="' + esc(v.id) + '"><p>Loading extensions…</p></form>' +
                    '</div></td></tr>';
            }
        }
        html += '</tbody></table>';
        if (currency) {
            var scopeText = storeID ? ('store override for ' + esc(storeID)) : 'the global/default price';
            html += '<p class="settings-scope-note">Prices save as ' + scopeText + ' in <strong>' + esc(currency) + '</strong>. Change store or currency in the header switcher to edit another scope.</p>';
        }
        container.innerHTML = html;

        var buttons = container.querySelectorAll(".variant-save-btn");
        for (var j = 0; j < buttons.length; j++) {
            buttons[j].addEventListener("click", function (e) {
                var row = e.target.closest("tr");
                var variantID = row.getAttribute("data-variant-id");
                var sku = row.querySelector('[data-field="sku"]').value;
                var name = row.querySelector('[data-field="name"]').value;
                var weightRaw = row.querySelector('[data-field="weight"]').value;
                var payload = { sku: sku, name: name };
                payload.weight = weightEntryToKgText(weightRaw);
                api("/admin/products/" + encodeURIComponent(productID) + "/variants/" + encodeURIComponent(variantID), {
                    method: "PUT",
                    body: JSON.stringify(payload)
                }).then(function (body) {
                    if (body && body.error) {
                        var variantMsg = document.getElementById("variant-msg");
                        if (variantMsg) {
                            variantMsg.innerHTML = '<p role="alert">' + esc(body.error.message || "Save variant failed") + '</p>';
                        }
                        return;
                    }
                    reload();
                });
            });
        }

        if (currency) {
            loadVariantPrices(container, productID);
            bindVariantPriceSave(container, productID, document.getElementById("product-form"));
        }
        if (hasExtensions) {
            bindVariantExtensions(container, extensionFields);
        }
    }

    function bindVariantExtensions(container, extensionFields) {
        if (!userHasPermission("extensions.read")) {
            return;
        }
        var canWrite = userHasPermission("extensions.write");
        var toggles = container.querySelectorAll(".variant-extensions-toggle-btn");
        for (var i = 0; i < toggles.length; i++) {
            toggles[i].addEventListener("click", function (e) {
                var row = e.target.closest("tr");
                if (!row) {
                    return;
                }
                var variantID = row.getAttribute("data-variant-id");
                var detailRow = container.querySelector('tr.variant-extensions-row[data-variant-id="' + variantID + '"]');
                if (!detailRow) {
                    return;
                }
                var expanded = e.target.getAttribute("aria-expanded") === "true";
                e.target.setAttribute("aria-expanded", expanded ? "false" : "true");
                if (expanded) {
                    detailRow.hidden = true;
                    return;
                }
                detailRow.hidden = false;
                var form = detailRow.querySelector(".variant-extensions-form");
                if (!form) {
                    return;
                }
                var loadState = form.getAttribute("data-loaded");
                if (loadState === "true" || loadState === "loading") {
                    return;
                }
                loadVariantExtensionsForm(form, variantID, extensionFields, canWrite);
            });
        }
    }

    function loadVariantExtensionsForm(form, variantID, extensionFields, canWrite) {
        var panel = form.closest(".variant-extensions-panel");
        var msg = panel ? panel.querySelector(".variant-extensions-msg") : null;

        function setMessage(text, isError) {
            if (!msg) {
                return;
            }
            msg.innerHTML = text ? '<p' + (isError ? ' role="alert"' : ' role="status" aria-live="polite"') + '>' + esc(text) + '</p>' : '';
        }

        form.setAttribute("data-loaded", "loading");
        api("/admin/extensions/values/variant/" + encodeURIComponent(variantID)).then(function (body) {
            if (body && body.error) {
                form.removeAttribute("data-loaded");
                form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Failed to load variant extension values.")) + '</p>';
                return;
            }
            var valueLookup = buildExtensionValueLookup(body.data && body.data.values);
            form.innerHTML = renderProductExtensionsForm(extensionFields, valueLookup, canWrite);
            form.setAttribute("data-loaded", "true");
            if (!canWrite) {
                var controls = form.querySelectorAll("input, select, textarea, button");
                for (var i = 0; i < controls.length; i++) {
                    controls[i].disabled = true;
                }
                form.insertAdjacentHTML("beforeend", '<p class="settings-scope-note">Your account can view extensions but cannot save changes without extensions write access.</p>');
                return;
            }
            form.addEventListener("submit", function (e) {
                e.preventDefault();
                setMessage("", false);
                var payload;
                try {
                    payload = collectExtensionValues(form);
                } catch (err) {
                    setMessage(extractErrorMessage(err, "Invalid extension value."), true);
                    return;
                }
                api("/admin/extensions/values/variant/" + encodeURIComponent(variantID), {
                    method: "PUT",
                    body: JSON.stringify(payload)
                }).then(function (body) {
                    if (body && body.error) {
                        setMessage(body.error.message || "Failed to save variant extensions.", true);
                        return;
                    }
                    setMessage("Variant extensions saved.", false);
                }).catch(function (err) {
                    setMessage(extractErrorMessage(err, "Failed to save variant extensions."), true);
                });
            });
        }).catch(function (err) {
            form.removeAttribute("data-loaded");
            form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load variant extension values.")) + '</p>';
        });
    }

    function setVariantPriceScopeHint(row, scope, fallbackAmount) {
        var hint = row.querySelector(".variant-price-scope-hint");
        if (!hint) {
            return;
        }
        if (scope === "store") {
            hint.textContent = "Store override";
            return;
        }
        if (scope === "global") {
            hint.textContent = "Global price";
            return;
        }
        if (fallbackAmount != null) {
            hint.textContent = "No store override; global fallback " + fallbackAmount;
            return;
        }
        hint.textContent = "No price set for this scope";
    }

    function loadVariantPrices(container, productID) {
        var rows = container.querySelectorAll('tr[data-variant-id]');
        var msg = document.getElementById("variant-msg");
        var errors = 0;
        var pending = rows.length;
        if (pending === 0) {
            return;
        }

        function checkDone() {
            pending -= 1;
            if (pending === 0 && errors > 0 && msg) {
                msg.innerHTML = '<p role="alert">Failed to load one or more variant prices.</p>';
            }
        }

        for (var i = 0; i < rows.length; i++) {
            (function (row) {
                var variantID = row.getAttribute('data-variant-id');
                var input = row.querySelector('[data-field="price"]');
                if (!input) {
                    checkDone();
                    return;
                }
                api("/admin/products/" + encodeURIComponent(productID) + "/variants/" + encodeURIComponent(variantID) + "/price").then(function (body) {
                    var data = body && body.data;
                    if (!data) {
                        checkDone();
                        return;
                    }
                    if (data.price && data.price.amount != null) {
                        input.value = String(data.price.amount);
                        input.placeholder = "";
                        setVariantPriceScopeHint(row, data.price_scope || (data.price.store_id ? "store" : "global"));
                    } else if (data.global_fallback && data.global_fallback.amount != null) {
                        input.value = "";
                        input.placeholder = String(data.global_fallback.amount);
                        setVariantPriceScopeHint(row, "unset", data.global_fallback.amount);
                    } else {
                        input.value = "";
                        input.placeholder = "";
                        setVariantPriceScopeHint(row, data.price_scope || "unset");
                    }
                    checkDone();
                }).catch(function () {
                    errors += 1;
                    setVariantPriceScopeHint(row, "unset");
                    checkDone();
                });
            })(rows[i]);
        }
    }

    function bindVariantPriceSave(container, productID, form) {
        var buttons = container.querySelectorAll('.variant-price-save-btn');
        for (var j = 0; j < buttons.length; j++) {
            buttons[j].addEventListener("click", function (e) {
                var row = e.target.closest("tr");
                var variantID = row.getAttribute("data-variant-id");
                var input = row.querySelector('[data-field="price"]');
                var msg = document.getElementById("variant-msg");
                if (!input || input.value === "") {
                    if (msg) {
                        msg.innerHTML = '<p role="alert">Enter the price as a whole number in the smallest currency unit (' + esc(minorUnitsExample(adminScope.currency)) + ').</p>';
                    }
                    return;
                }
                var sessionProductID = productID;
                var sessionForm = form;
                var sessionHost = document.getElementById("product-type-sections-host");
                var sessionState = sessionHost && sessionHost._shopandaVisibilityState;
                api("/admin/products/" + encodeURIComponent(productID) + "/variants/" + encodeURIComponent(variantID) + "/price", {
                    method: "PUT",
                    body: JSON.stringify({ amount: Number(input.value) })
                }).then(function (body) {
                    if (body && body.error) {
                        if (msg) {
                            msg.innerHTML = '<p role="alert">' + esc(body.error.message || "Save price failed") + '</p>';
                        }
                        return;
                    }
                    if (body && body.data && body.data.price && body.data.price.amount != null) {
                        input.value = String(body.data.price.amount);
                        input.placeholder = "";
                        setVariantPriceScopeHint(row, body.data.price_scope || "store");
                    }
                    if (msg) {
                        msg.innerHTML = '<p>Price saved.</p>';
                    }
                    if (productEditSessionStillValid(sessionProductID, sessionForm, sessionHost, sessionState)) {
                        refreshProductVisibilityFactsAfterSave(sessionProductID, sessionForm, sessionHost, sessionState);
                    }
                }).catch(function () {
                    if (msg) {
                        msg.innerHTML = '<p role="alert">Save price failed.</p>';
                    }
                });
            });
        }
    }

    function normalizeProducts(products) {
        if (!Array.isArray(products)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < products.length; i++) {
            out.push(normalizeProduct(products[i]));
        }
        return out;
    }

    function normalizeProduct(raw) {
        if (!raw) {
            return null;
        }
        return {
            id: pick(raw, "id", "ID"),
            name: pick(raw, "name", "Name"),
            slug: pick(raw, "slug", "Slug"),
            description: pick(raw, "description", "Description"),
            type: pick(raw, "type", "Type") || "simple",
            status: pick(raw, "status", "Status"),
            pricingMode: pick(raw, "pricing_mode", "PricingMode") || "fixed",
            stockMode: pick(raw, "stock_mode", "StockMode") || "fixed",
            explodeOrderLines: !!(pick(raw, "explode_order_lines", "ExplodeOrderLines")),
            requires_linked_parent: !!(pick(raw, "requires_linked_parent", "RequiresLinkedParent")),
            skus: Array.isArray(raw.skus) ? raw.skus.slice() : undefined,
            variantCount: raw.variant_count,
            weight: { has_weight: pick(raw, "has_weight", "HasWeight"), weight_grams: pick(raw, "weight_grams", "WeightGrams") },
            tax_class: String(pick(raw, "tax_class", "TaxClass") || ""),
            attributes: pick(raw, "attributes", "Attributes") || {},
            visibilityModes: pick(raw, "visibility_modes", "VisibilityModes") || {},
            created_at: pick(raw, "created_at", "CreatedAt"),
            updated_at: pick(raw, "updated_at", "UpdatedAt")
        };
    }

    function normalizeVariants(variants) {
        if (!Array.isArray(variants)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < variants.length; i++) {
            var v = variants[i] || {};
            out.push({
                id: pick(v, "id", "ID"),
                sku: pick(v, "sku", "SKU"),
                name: pick(v, "name", "Name"),
                weightGrams: pick(v, "weight_grams", "WeightGrams")
            });
        }
        return out;
    }

    function normalizeOrders(orders) {
        if (!Array.isArray(orders)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < orders.length; i++) {
            var order = normalizeOrder(orders[i]);
            if (order) {
                out.push(order);
            }
        }
        return out;
    }

    function normalizeCustomers(customers) {
        if (!Array.isArray(customers)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < customers.length; i++) {
            var customer = normalizeCustomer(customers[i]);
            if (customer) {
                out.push(customer);
            }
        }
        return out;
    }

    function normalizeCustomer(raw) {
        if (!raw) {
            return null;
        }
        return {
            id: pick(raw, "id", "ID"),
            email: pick(raw, "email", "Email"),
            first_name: pick(raw, "first_name", "FirstName"),
            last_name: pick(raw, "last_name", "LastName"),
            role: pick(raw, "role", "Role"),
            status: pick(raw, "status", "Status"),
            email_verified_at: pick(raw, "email_verified_at", "EmailVerifiedAt"),
            created_at: pick(raw, "created_at", "CreatedAt"),
            updated_at: pick(raw, "updated_at", "UpdatedAt")
        };
    }

    function normalizePages(pages) {
        if (!Array.isArray(pages)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < pages.length; i++) {
            var page = normalizePage(pages[i]);
            if (page) {
                out.push(page);
            }
        }
        return out;
    }

    function normalizePage(raw) {
        if (!raw) {
            return null;
        }
        return {
            id: pick(raw, "id", "ID"),
            slug: pick(raw, "slug", "Slug"),
            title: pick(raw, "title", "Title"),
            content: pick(raw, "content", "Content"),
            language: pick(raw, "language", "Language") || "",
            is_active: !!pick(raw, "is_active", "IsActive"),
            created_at: pick(raw, "created_at", "CreatedAt"),
            updated_at: pick(raw, "updated_at", "UpdatedAt")
        };
    }

    function normalizeMenuItem(raw) {
        if (!raw) {
            return null;
        }
        return {
            id: pick(raw, "id", "ID") || "",
            parent_id: pick(raw, "parent_id", "ParentID") || "",
            label: pick(raw, "label", "Label") || "",
            link_type: pick(raw, "link_type", "LinkType") || "url",
            link_target: pick(raw, "link_target", "LinkTarget") || "",
            position: Number(pick(raw, "position", "Position")) || 0,
            is_active: pick(raw, "is_active", "IsActive") !== false,
            show_category_tree: pick(raw, "show_category_tree", "ShowCategoryTree") === true
        };
    }

    function normalizeMenu(raw) {
        if (!raw) {
            return null;
        }
        var itemsRaw = pick(raw, "items", "Items");
        var items = [];
        if (Array.isArray(itemsRaw)) {
            for (var i = 0; i < itemsRaw.length; i++) {
                var item = normalizeMenuItem(itemsRaw[i]);
                if (item) {
                    items.push(item);
                }
            }
        }
        return {
            id: pick(raw, "id", "ID"),
            code: pick(raw, "code", "Code") || "",
            title: pick(raw, "title", "Title") || "",
            is_active: pick(raw, "is_active", "IsActive") !== false,
            created_at: pick(raw, "created_at", "CreatedAt"),
            updated_at: pick(raw, "updated_at", "UpdatedAt"),
            items: items
        };
    }

    function normalizeMenus(raw) {
        if (!Array.isArray(raw)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < raw.length; i++) {
            var menu = normalizeMenu(raw[i]);
            if (menu) {
                out.push(menu);
            }
        }
        return out;
    }

    function normalizeContentBlock(raw) {
        if (!raw) {
            return null;
        }
        var config = pick(raw, "config", "Config");
        if (!config || typeof config !== "object" || Array.isArray(config)) {
            config = {};
        }
        return {
            id: pick(raw, "id", "ID"),
            title: pick(raw, "title", "Title") || "",
            block_type: pick(raw, "block_type", "BlockType") || "",
            config: config,
            is_active: pick(raw, "is_active", "IsActive") !== false,
            created_at: pick(raw, "created_at", "CreatedAt"),
            updated_at: pick(raw, "updated_at", "UpdatedAt")
        };
    }

    function normalizeContentBlocks(raw) {
        if (!Array.isArray(raw)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < raw.length; i++) {
            var block = normalizeContentBlock(raw[i]);
            if (block) {
                out.push(block);
            }
        }
        return out;
    }

    function formatBlockTypeLabel(blockType) {
        if (blockType === "hero") {
            return "Hero";
        }
        if (blockType === "rich_text") {
            return "Rich text";
        }
        if (blockType === "product_carousel") {
            return "Product carousel";
        }
        return blockType || "—";
    }

    function parseProductIDsInput(text) {
        var out = [];
        var seen = {};
        String(text || "").split(/[\n,]+/).forEach(function (part) {
            var id = part.trim();
            if (id && !seen[id]) {
                seen[id] = true;
                out.push(id);
            }
        });
        return out;
    }

    function formatProductIDsInput(ids) {
        if (!Array.isArray(ids)) {
            return "";
        }
        return ids.map(function (id) {
            return String(id || "").trim();
        }).filter(Boolean).join("\n");
    }

    function renderBlockConfigFields(blockType, config) {
        config = config || {};
        if (blockType === "hero") {
            return "" +
                '<label>Headline<input name="headline" value="' + esc(config.headline || "") + '" required></label>' +
                '<label>Subheadline<input name="subheadline" value="' + esc(config.subheadline || "") + '"></label>' +
                '<label>CTA label<input name="cta_label" value="' + esc(config.cta_label || "") + '"></label>' +
                '<label>CTA URL<input name="cta_url" value="' + esc(config.cta_url || "") + '"></label>' +
                '<label>Image URL<input name="image_url" value="' + esc(config.image_url || "") + '"></label>' +
                renderHeroImagePickerFields(config);
        }
        if (blockType === "rich_text") {
            return '<label>Body<textarea name="body" rows="12" required>' + esc(config.body || "") + "</textarea></label>";
        }
        if (blockType === "product_carousel") {
            return "" +
                '<label>Carousel title<input name="carousel_title" value="' + esc(config.title || "") + '"></label>' +
                '<label>Product IDs<textarea name="product_ids" rows="6" placeholder="One product ID per line">' +
                esc(formatProductIDsInput(config.product_ids)) + "</textarea></label>";
        }
        return "<p>Unknown block type.</p>";
    }

    function readBlockConfigFromForm(form, blockType) {
        if (blockType === "hero") {
            return {
                headline: form.elements.headline.value,
                subheadline: form.elements.subheadline.value,
                cta_label: form.elements.cta_label.value,
                cta_url: form.elements.cta_url.value,
                image_url: form.elements.image_url.value,
                image_asset_id: form.elements.image_asset_id ? form.elements.image_asset_id.value : "",
                image_size: mediaSizeFieldValue(form)
            };
        }
        if (blockType === "rich_text") {
            return { body: form.elements.body.value };
        }
        if (blockType === "product_carousel") {
            return {
                title: form.elements.carousel_title.value,
                product_ids: parseProductIDsInput(form.elements.product_ids.value)
            };
        }
        return {};
    }

    var menuItemIdCounter = 0;

    function newMenuItemId() {
        menuItemIdCounter += 1;
        return "new-" + Date.now() + "-" + menuItemIdCounter;
    }

    function sortMenuItems(items) {
        return items.slice().sort(function (a, b) {
            if ((a.position || 0) !== (b.position || 0)) {
                return (a.position || 0) - (b.position || 0);
            }
            return String(a.label || "").localeCompare(String(b.label || ""));
        });
    }

    function menuPageStorefrontHint(linkType, linkTarget, pages) {
        if (linkType !== "page") {
            return "";
        }
        var page = null;
        for (var i = 0; i < (pages || []).length; i++) {
            if (String(pages[i].id || "") === String(linkTarget || "")) {
                page = pages[i];
                break;
            }
        }
        if (!page) {
            return '<p class="menu-item-warning" role="status">This page was not found, so it stays off the storefront.</p>';
        }
        if (!page.is_active) {
            return '<p class="menu-item-warning" role="status">This page is inactive, so it stays off the storefront. <a href="/admin/content/pages/' +
                encodeURIComponent(page.id || "") + '" data-link>Edit page</a></p>';
        }
        return "";
    }

    function menuItemKindLabel(linkType) {
        if (linkType === "page") {
            return "Page";
        }
        if (linkType === "category") {
            return "Category";
        }
        return "Custom link";
    }

    function renderMenuSourceList(kind, entries, emptyText) {
        if (!entries || entries.length === 0) {
            return '<p class="admin-form-hint">' + esc(emptyText) + '</p>';
        }
        var html = '<div class="menu-source-list">';
        for (var i = 0; i < entries.length; i++) {
            var entry = entries[i] || {};
            var entryKind = entry.kind || kind;
            html += '<label><input type="checkbox" data-add-kind="' + esc(entryKind) + '" data-add-id="' +
                esc(String(entry.id || "")) + '" data-add-label="' + esc(entry.label || "") + '"> ' +
                esc(entry.label || entry.id || "");
            if (entry.inactive) {
                html += ' <span class="menu-item-warning">Inactive</span>';
            }
            html += '</label>';
            if (entry.dividerAfter) {
                html += '<hr class="menu-source-divider">';
            }
        }
        html += '</div><button type="button" class="menu-source-add" data-add-kind="' + esc(kind) + '">Add to menu</button>';
        return html;
    }

    function renderMenuItemsEditor(items, categories, pages) {
        var sorted = sortMenuItems(items);
        var categoryEntries = [{
            id: "/categories",
            label: "Categories",
            kind: "url",
            dividerAfter: true
        }].concat(flattenCategoryOptions(categories, 0, []).map(function (option) {
            return { id: option.id, label: option.label || option.name || option.id };
        }));
        var pageEntries = (pages || []).map(function (page) {
            return { id: page.id, label: page.title || page.slug || page.id, inactive: !page.is_active };
        });
        var html = '<div class="menu-builder">' +
            '<div class="menu-builder__sources">' +
            '<details open><summary>Pages</summary>' +
            renderMenuSourceList("page", pageEntries, "No pages yet.") +
            '</details>' +
            '<details open><summary>Categories</summary>' +
            renderMenuSourceList("category", categoryEntries, "No categories yet.") +
            '</details>' +
            '<details open><summary>Custom link</summary>' +
            '<label>URL<input name="custom-url" placeholder="https://… or /path"></label>' +
            '<label>Link text<input name="custom-label"></label>' +
            '<button type="button" id="add-custom-link">Add to menu</button>' +
            '</details>' +
            '</div>' +
            '<div class="menu-builder__structure">' +
            '<h3>Menu structure</h3>' +
            '<p class="admin-form-hint">The storefront shows this list only. Add the pages and categories you want; it does not add every category beside the menu.</p>' +
            '<p id="menu-add-status" role="status"></p>';
        if (sorted.length === 0) {
            html += '<p>No menu items yet.</p>';
        } else {
            html += '<p class="admin-form-hint">Drag a row by its handle to reorder it; drop it on the middle of another row to nest it there. The Move buttons do the same from the keyboard.</p>' +
                renderMenuItemRows(menuItemsInTreeOrder(sorted), "", pages);
        }
        html += '</div></div>';
        return html;
    }

    // menuItemsInTreeOrder returns items depth first (siblings by position,
    // then label), the order the structure list shows them. An item whose
    // parent is missing is shown at the top level.
    function menuItemsInTreeOrder(sorted) {
        var ids = {};
        var children = {};
        var out = [];
        sorted.forEach(function (item) {
            ids[String(item.id || "")] = true;
        });
        sorted.forEach(function (item) {
            var parent = String(item.parent_id || "");
            if (!ids[parent] || parent === String(item.id || "")) {
                parent = "";
            }
            (children[parent] = children[parent] || []).push(Object.assign({}, item, { parent_id: parent }));
        });
        (function walk(parent) {
            (children[parent] || []).forEach(function (item) {
                out.push(item);
                walk(String(item.id || ""));
            });
        })("");
        return out;
    }

    function menuItemHasChildren(ordered, itemID) {
        return ordered.some(function (item) {
            return String(item.parent_id || "") === itemID;
        });
    }

    function renderMenuItemRows(ordered, parentID, pages) {
        var html = '<ol class="menu-structure">';
        for (var i = 0; i < ordered.length; i++) {
            var item = ordered[i];
            if (String(item.parent_id || "") !== parentID) {
                continue;
            }
            var itemID = String(item.id || "");
            var linkType = item.link_type || "url";
            var name = esc(item.label || "menu item");
            var moves = window.ShopandaTreeDrag ? window.ShopandaTreeDrag.availableMoves(ordered, itemID) : [];
            html += '<li class="menu-item-row" data-tree-id="' + esc(itemID) + '" data-item-id="' + esc(itemID) + '" data-link-type="' + esc(linkType) + '">' +
                '<div class="menu-item-card" data-tree-row>' +
                '<div class="menu-item-head">' +
                '<span class="tree-drag-handle" data-tree-handle title="Drag to move" aria-hidden="true">&#8942;</span>' +
                '<p class="menu-item-kind">' + esc(menuItemKindLabel(linkType)) + '</p>' +
                '</div>' +
                menuPageStorefrontHint(linkType, item.link_target, pages) +
                '<label>Navigation label<input name="label" value="' + esc(item.label || "") + '" required></label>';
            if (linkType === "url") {
                html += '<label>URL<input name="link_target" value="' + esc(item.link_target || "") + '" required></label>';
            } else {
                html += '<input type="hidden" name="link_target" value="' + esc(item.link_target || "") + '">';
            }
            html += '<input type="hidden" name="parent_id" value="' + esc(String(item.parent_id || "")) + '">' +
                '<input type="hidden" name="position" value="' + esc(String(item.position || 0)) + '">';
            if (linkType === "category") {
                html += '<label class="menu-item-active"><input type="checkbox" name="show_category_tree"' + (item.show_category_tree ? " checked" : "") +
                    '> Show category tree</label>' +
                    '<p class="admin-form-hint">Lists this category\'s subcategories under it on the storefront, up to 3 levels.</p>';
            }
            html += '<label class="menu-item-active"><input type="checkbox" name="is_active"' + (item.is_active !== false ? " checked" : "") + '> Active</label>' +
                '<div class="menu-item-actions">' +
                (window.ShopandaTreeDrag ? window.ShopandaTreeDrag.moveButtons(moves, name) : "") +
                '<button type="button" class="menu-item-remove-btn" aria-label="Remove ' + name + '">Remove</button>' +
                '</div>' +
                '</div>' +
                (menuItemHasChildren(ordered, itemID) ? renderMenuItemRows(ordered, itemID, pages) : "") +
                '</li>';
        }
        html += '</ol>';
        return html;
    }

    function readMenuItemsFromEditor(editorRoot) {
        var rows = editorRoot.querySelectorAll(".menu-item-row");
        var items = [];
        for (var i = 0; i < rows.length; i++) {
            var row = rows[i];
            var card = row.querySelector(".menu-item-card") || row;
            var positionValue = parseInt(card.querySelector('[name="position"]').value, 10);
            var showTree = card.querySelector('[name="show_category_tree"]');
            items.push({
                id: row.getAttribute("data-item-id") || "",
                parent_id: card.querySelector('[name="parent_id"]').value || "",
                label: card.querySelector('[name="label"]').value,
                link_type: row.getAttribute("data-link-type") || "url",
                link_target: card.querySelector('[name="link_target"]').value || "",
                position: isNaN(positionValue) ? 0 : positionValue,
                is_active: card.querySelector('[name="is_active"]').checked,
                show_category_tree: !!(showTree && showTree.checked)
            });
        }
        return items;
    }

    function bindMenuItemsEditor(editorRoot, categories, pages, onItemsChange) {
        function rerender(items, statusText) {
            editorRoot.innerHTML = renderMenuItemsEditor(items, categories, pages);
            bindMenuItemsEditor(editorRoot, categories, pages, onItemsChange);
            if (statusText) {
                var status = editorRoot.querySelector("#menu-add-status");
                if (status) {
                    status.textContent = statusText;
                }
            }
            if (onItemsChange) {
                onItemsChange(items);
            }
        }

        function appendPicked(panel) {
            var items = readMenuItemsFromEditor(editorRoot);
            var boxes = panel.querySelectorAll("input[data-add-kind]:checked");
            var added = 0;
            var skipped = [];
            for (var i = 0; i < boxes.length; i++) {
                var itemKind = boxes[i].getAttribute("data-add-kind") || "";
                var target = boxes[i].getAttribute("data-add-id") || "";
                var label = boxes[i].getAttribute("data-add-label") || "";
                if (!itemKind || !target || !label) {
                    continue;
                }
                var exists = items.some(function (item) {
                    return item.link_type === itemKind && String(item.link_target || "") === String(target);
                });
                if (exists) {
                    skipped.push(label);
                    continue;
                }
                items.push({
                    id: newMenuItemId(),
                    parent_id: "",
                    label: label,
                    link_type: itemKind,
                    link_target: target,
                    position: items.length,
                    is_active: true
                });
                added += 1;
            }
            var note = "";
            if (skipped.length > 0) {
                note = "Already in this menu: " + skipped.join(", ") + ".";
            }
            if (added === 0 && boxes.length === 0) {
                note = "Select at least one.";
            }
            rerender(items, note);
        }

        editorRoot.querySelectorAll(".menu-source-add").forEach(function (btn) {
            btn.addEventListener("click", function () {
                appendPicked(btn.closest("details") || editorRoot);
            });
        });

        var customBtn = editorRoot.querySelector("#add-custom-link");
        if (customBtn) {
            customBtn.addEventListener("click", function () {
                var urlInput = editorRoot.querySelector('[name="custom-url"]');
                var labelInput = editorRoot.querySelector('[name="custom-label"]');
                var url = urlInput ? urlInput.value.trim() : "";
                var label = labelInput ? labelInput.value.trim() : "";
                if (!url || !label) {
                    var status = editorRoot.querySelector("#menu-add-status");
                    if (status) {
                        status.textContent = "Enter a URL and link text.";
                    }
                    return;
                }
                var items = readMenuItemsFromEditor(editorRoot);
                items.push({
                    id: newMenuItemId(),
                    parent_id: "",
                    label: label,
                    link_type: "url",
                    link_target: url,
                    position: items.length,
                    is_active: true
                });
                rerender(items, "");
            });
        }

        editorRoot.querySelectorAll(".menu-item-remove-btn").forEach(function (btn) {
            btn.addEventListener("click", function () {
                var row = btn.closest(".menu-item-row");
                if (!row) {
                    return;
                }
                var removeID = row.getAttribute("data-item-id") || "";
                var items = readMenuItemsFromEditor(editorRoot).filter(function (item) {
                    return String(item.id || "") !== String(removeID);
                }).map(function (item) {
                    if (String(item.parent_id || "") === String(removeID)) {
                        return Object.assign({}, item, { parent_id: "" });
                    }
                    return item;
                });
                rerender(items);
            });
        });

        bindMenuItemMoves(editorRoot, rerender);
    }

    // bindMenuItemMoves wires drag-and-drop and the Move buttons (PR-1977).
    // A move only changes the editor; Save menu stores it.
    function bindMenuItemMoves(editorRoot, rerender) {
        var tree = window.ShopandaTreeDrag;
        if (!tree) {
            return;
        }
        function labelOf(items, id) {
            for (var i = 0; i < items.length; i++) {
                if (String(items[i].id || "") === String(id)) {
                    return items[i].label || "Item";
                }
            }
            return "Item";
        }
        function apply(next, id, statusText, focusMove) {
            if (!next) {
                return;
            }
            rerender(next, statusText);
            var row = null;
            editorRoot.querySelectorAll(".menu-item-row").forEach(function (candidate) {
                if (candidate.getAttribute("data-item-id") === String(id)) {
                    row = candidate;
                }
            });
            if (!row || !focusMove) {
                return;
            }
            var card = row.querySelector(".menu-item-card");
            var focusEl = card && (card.querySelector('[data-tree-move="' + focusMove + '"]') || card.querySelector("[data-tree-move]"));
            if (focusEl) {
                focusEl.focus();
            }
        }
        editorRoot.querySelectorAll(".menu-item-card [data-tree-move]").forEach(function (btn) {
            btn.addEventListener("click", function () {
                var row = btn.closest(".menu-item-row");
                var id = row ? row.getAttribute("data-item-id") || "" : "";
                var action = btn.getAttribute("data-tree-move") || "";
                var items = readMenuItemsFromEditor(editorRoot);
                apply(tree.moveByKey(items, id, action), id, labelOf(items, id) + " moved. Save menu to keep it.", action);
            });
        });
        var structure = editorRoot.querySelector(".menu-builder__structure");
        if (structure) {
            tree.bindTreeDrag(structure, function (dragId, targetId, place) {
                var items = readMenuItemsFromEditor(editorRoot);
                apply(tree.moveItem(items, dragId, targetId, place), dragId, labelOf(items, dragId) + " moved. Save menu to keep it.", "");
            });
        }
    }

    function renderNavigationGrid(container) {
        container.innerHTML = '<h2>Navigation</h2><div id="navigation-grid"></div>';

        var grid = document.getElementById("navigation-grid");
        api("/admin/menus").then(function (body) {
            if (body && body.error && body.error.code === "forbidden") {
                grid.innerHTML = '<p role="alert">Your account does not have navigation access.</p>';
                return;
            }
            if (body && body.error) {
                grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Failed to load menus.")) + '</p>';
                return;
            }

            var menus = normalizeMenus(body && body.data);
            var html = '<table class="admin-table admin-table-list"><thead><tr>' +
                '<th>Title</th><th>Code</th><th>Status</th><th>Updated</th>' +
                '</tr></thead><tbody>';

            if (menus.length === 0) {
                html += emptyStateCell(4, "No menus found.");
            } else {
                for (var i = 0; i < menus.length; i++) {
                    var menu = menus[i];
                    var editHref = "/admin/content/navigation/" + encodeURIComponent(menu.id || "");
                    html += "<tr>" +
                        '<td><a href="' + editHref + '" data-link>' + esc(menu.title || menu.code || menu.id || "") + "</a></td>" +
                        "<td>" + esc(menu.code || "") + "</td>" +
                        "<td>" + statusBadge(menu.is_active ? "active" : "inactive") + "</td>" +
                        "<td>" + esc(formatDate(menu.updated_at)) + "</td>" +
                        "</tr>";
                }
            }

            html += "</tbody></table>";
            grid.innerHTML = html;
        }).catch(function (err) {
            grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load menus.")) + "</p>";
        });
    }

    function renderNavigationEdit(container, menuID) {
        container.innerHTML =
            '<p class="admin-back"><a href="/admin/content/navigation" data-link>Back to navigation</a></p>' +
            "<h2>Edit Menu</h2>" +
            '<div id="navigation-form-msg"></div>' +
            '<form id="navigation-form"><p>Loading…</p></form>';

        var msg = document.getElementById("navigation-form-msg");
        var form = document.getElementById("navigation-form");

        Promise.all([
            api("/admin/menus/" + encodeURIComponent(menuID)),
            api("/admin/categories"),
            api("/admin/pages?offset=0&limit=200")
        ]).then(function (results) {
            var menuBody = results[0];
            var categoriesBody = results[1];
            var pagesBody = results[2];

            if (menuBody && menuBody.error) {
                form.innerHTML = "";
                msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(menuBody, "Menu not found.")) + "</p>";
                return;
            }

            var menu = normalizeMenu(menuBody && menuBody.data);
            if (!menu || !menu.id) {
                form.innerHTML = "";
                msg.innerHTML = '<p role="alert">Menu not found.</p>';
                return;
            }

            var categories = normalizeCategoryTree(categoriesBody && categoriesBody.data && categoriesBody.data.categories);
            var pages = normalizePages(pagesBody && pagesBody.data && pagesBody.data.pages);
            var menuItems = sortMenuItems(menu.items || []);

            form.innerHTML =
                '<label>Title<input name="title" value="' + esc(menu.title || "") + '" required></label>' +
                '<label><input type="checkbox" name="is_active"' + (menu.is_active ? " checked" : "") + "> Active</label>" +
                "<h3>Menu items</h3>" +
                '<div id="menu-items-editor"></div>' +
                '<div style="margin-top:1rem"><button type="submit">Save menu</button></div>';

            var editorRoot = document.getElementById("menu-items-editor");
            editorRoot.innerHTML = renderMenuItemsEditor(menuItems, categories, pages);
            bindMenuItemsEditor(editorRoot, categories, pages);

            form.addEventListener("submit", function (e) {
                e.preventDefault();
                var payload = {
                    title: form.elements.title.value,
                    is_active: form.elements.is_active.checked,
                    items: readMenuItemsFromEditor(editorRoot)
                };
                api("/admin/menus/" + encodeURIComponent(menuID), {
                    method: "PUT",
                    body: JSON.stringify(payload)
                }).then(function (body) {
                    if (body && body.error) {
                        msg.innerHTML = '<p role="alert">' + esc(body.error.message || "Save failed.") + "</p>";
                        return;
                    }
                    msg.innerHTML = "<p>Menu saved.</p>";
                    var saved = normalizeMenu(body && body.data);
                    if (!saved) {
                        return;
                    }
                    menuItems = sortMenuItems(saved.items || []);
                    editorRoot.innerHTML = renderMenuItemsEditor(menuItems, categories, pages);
                    bindMenuItemsEditor(editorRoot, categories, pages);
                }).catch(function (err) {
                    msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Save failed.")) + "</p>";
                });
            });
        }).catch(function (err) {
            form.innerHTML = "";
            msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load menu form.")) + "</p>";
        });
    }

    function renderBlocksGrid(container) {
        container.innerHTML = "<h2>Content Blocks</h2><div id=\"blocks-grid\"></div>";

        var grid = document.getElementById("blocks-grid");
        api("/admin/content-blocks?offset=0&limit=50").then(function (body) {
            if (body && body.error && body.error.code === "forbidden") {
                grid.innerHTML = "<p role=\"alert\">Your account does not have content blocks access.</p>";
                return;
            }
            if (body && body.error) {
                grid.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(body, "Failed to load content blocks.")) + "</p>";
                return;
            }

            var blocks = normalizeContentBlocks(body && body.data);
            var html = "<div style=\"margin-bottom:1rem\">" +
                "<a class=\"button\" href=\"/admin/content/blocks/new\" data-link id=\"new-block-btn\">New Block</a> " +
                "<a class=\"button\" href=\"/admin/content/home-blocks\" data-link id=\"home-block-placements-btn\">Home page blocks</a>" +
                "</div>";
            html += "<table class='admin-table admin-table-list'><thead><tr>" +
                "<th>Title</th><th>Type</th><th>Status</th><th>Updated</th>" +
                "</tr></thead><tbody>";

            if (blocks.length === 0) {
                html += emptyStateCell(4, "No content blocks found.");
            } else {
                for (var i = 0; i < blocks.length; i++) {
                    var block = blocks[i];
                    var editHref = "/admin/content/blocks/" + encodeURIComponent(block.id || "");
                    html += "<tr>" +
                        "<td><a href=\"" + editHref + "\" data-link>" + esc(block.title || block.id || "") + "</a></td>" +
                        "<td>" + esc(formatBlockTypeLabel(block.block_type)) + "</td>" +
                        "<td>" + statusBadge(block.is_active ? "active" : "inactive") + "</td>" +
                        "<td>" + esc(formatDate(block.updated_at)) + "</td>" +
                        "</tr>";
                }
            }

            html += "</tbody></table>";
            grid.innerHTML = html;
        }).catch(function (err) {
            grid.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Failed to load content blocks.")) + "</p>";
        });
    }

    function renderBlockCreate(container) {
        renderBlockForm(container, null);
    }

    function renderBlockEdit(container, blockID) {
        renderBlockForm(container, blockID);
    }

    function renderBlockFormShell(isCreate) {
        var heading = isCreate ? "New Block" : "Edit Block";
        return "<p class=\"admin-back\"><a href=\"/admin/content/blocks\" data-link>Back to blocks</a></p>" +
            "<h2>" + heading + "</h2>" +
            "<div id=\"block-form-msg\"></div>" +
            "<form id=\"block-form\"><p>Loading…</p></form>";
    }

    function renderBlockFormBaseFields(block, isCreate) {
        var isActive = block ? !!block.is_active : true;
        var html = "<label>Title<input name=\"title\" value=\"" + esc(block ? (block.title || "") : "") + "\" required></label>";
        if (isCreate) {
            html += "<label>Block type<select name=\"block_type\" required>" +
                "<option value=\"hero\">Hero</option>" +
                "<option value=\"rich_text\">Rich text</option>" +
                "<option value=\"product_carousel\">Product carousel</option>" +
                "</select></label>";
        } else {
            html += "<p><strong>Type:</strong> " + esc(formatBlockTypeLabel(block.block_type)) + "</p>";
        }
        html += "<div id=\"block-config-fields\"></div>" +
            "<label><input type=\"checkbox\" name=\"is_active\"" + (isActive ? " checked" : "") + "> Active</label>" +
            "<div style=\"margin-top:1rem\"><button type=\"submit\">Save</button>" +
            (isCreate ? "" : " <button type=\"button\" id=\"delete-block-btn\" class=\"admin-button-danger\">Delete</button>") +
            "</div>";
        return html;
    }

    function syncBlockConfigFields(form, blockType, config) {
        var panel = document.getElementById("block-config-fields");
        if (!panel) {
            return;
        }
        panel.innerHTML = renderBlockConfigFields(blockType, config || {});
        setupHeroImagePicker(form);
    }

    function renderBlockForm(container, blockID) {
        var isCreate = !blockID;
        container.innerHTML = renderBlockFormShell(isCreate);

        var msg = document.getElementById("block-form-msg");
        var form = document.getElementById("block-form");

        function bindForm(block) {
            var blockType = isCreate ? "hero" : (block.block_type || "hero");
            form.innerHTML = renderBlockFormBaseFields(block, isCreate);
            if (isCreate && form.elements.block_type) {
                form.elements.block_type.value = blockType;
            }
            syncBlockConfigFields(form, blockType, block ? block.config : {});

            if (isCreate && form.elements.block_type) {
                form.elements.block_type.addEventListener("change", function () {
                    syncBlockConfigFields(form, form.elements.block_type.value, {});
                });
            }

            form.addEventListener("submit", function (e) {
                e.preventDefault();
                var activeType = isCreate ? form.elements.block_type.value : blockType;
                var payload = {
                    title: form.elements.title.value,
                    config: readBlockConfigFromForm(form, activeType),
                    is_active: form.elements.is_active.checked
                };
                if (isCreate) {
                    payload.block_type = activeType;
                }
                var method = isCreate ? "POST" : "PUT";
                var url = isCreate
                    ? "/admin/content-blocks"
                    : "/admin/content-blocks/" + encodeURIComponent(blockID);
                api(url, { method: method, body: JSON.stringify(payload) }).then(function (body) {
                    if (body && body.error) {
                        msg.innerHTML = "<p role=\"alert\">" + esc(body.error.message || "Save failed.") + "</p>";
                        return;
                    }
                    msg.innerHTML = "<p>Block saved.</p>";
                    var savedBlock = normalizeContentBlock(body && body.data);
                    if (isCreate && savedBlock && savedBlock.id) {
                        navigateTo("/admin/content/blocks/" + encodeURIComponent(savedBlock.id));
                    }
                }).catch(function (err) {
                    msg.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Save failed.")) + "</p>";
                });
            });

            if (!isCreate) {
                var deleteBtn = document.getElementById("delete-block-btn");
                if (deleteBtn) {
                    deleteBtn.addEventListener("click", function () {
                        confirmAdmin("Delete " + (block.title || block.id) + "?").then(function (confirmed) {
                            if (!confirmed) {
                                return;
                            }
                            api("/admin/content-blocks/" + encodeURIComponent(blockID), { method: "DELETE" }).then(function (body) {
                                if (body && body.error) {
                                    msg.innerHTML = "<p role=\"alert\">" + esc(body.error.message || "Failed to delete block.") + "</p>";
                                    return;
                                }
                                navigateTo("/admin/content/blocks");
                            }).catch(function (err) {
                                msg.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Failed to delete block.")) + "</p>";
                            });
                        });
                    });
                }
            }
        }

        if (isCreate) {
            bindForm(null);
            return;
        }

        api("/admin/content-blocks/" + encodeURIComponent(blockID)).then(function (body) {
            if (body && body.error && body.error.code === "forbidden") {
                msg.innerHTML = "<p role=\"alert\">Your account does not have content blocks access.</p>";
                form.innerHTML = "";
                return;
            }
            if (body && body.error) {
                msg.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(body, "Failed to load block.")) + "</p>";
                form.innerHTML = "";
                return;
            }
            var block = normalizeContentBlock(body && body.data);
            if (!block || !block.id) {
                msg.innerHTML = "<p role=\"alert\">Content block not found.</p>";
                form.innerHTML = "";
                return;
            }
            bindForm(block);
        }).catch(function (err) {
            form.innerHTML = "";
            msg.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Failed to load block form.")) + "</p>";
        });
    }

    function contentBlockTargetPath(targetType, targetKey) {
        return "/admin/content-block-targets/" + encodeURIComponent(targetType) + "/" + encodeURIComponent(targetKey);
    }

    function normalizeBlockTargetPayload(raw) {
        if (!raw) {
            return { target_type: "", target_key: "", blocks: [] };
        }
        return {
            target_type: pick(raw, "target_type", "TargetType") || "",
            target_key: pick(raw, "target_key", "TargetKey") || "",
            blocks: normalizeContentBlocks(pick(raw, "blocks", "Blocks"))
        };
    }

    function mountBlockPlacementsPanel(mountEl, targetType, targetKey) {
        if (!mountEl) {
            return;
        }
        var panelID = mountEl.id;
        if (!panelID) {
            panelID = "block-placements-" + String(Date.now());
            mountEl.id = panelID;
        }
        mountEl.innerHTML = "<p>Loading block placements…</p>";

        Promise.all([
            api(contentBlockTargetPath(targetType, targetKey)),
            api("/admin/content-blocks?offset=0&limit=200")
        ]).then(function (results) {
            var targetBody = results[0];
            var blocksBody = results[1];

            if ((targetBody && targetBody.error && targetBody.error.code === "forbidden") ||
                (blocksBody && blocksBody.error && blocksBody.error.code === "forbidden")) {
                mountEl.innerHTML = "<p role=\"alert\">Your account does not have content blocks access.</p>";
                return;
            }
            if (targetBody && targetBody.error) {
                mountEl.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(targetBody, "Failed to load block placements.")) + "</p>";
                return;
            }
            if (blocksBody && blocksBody.error) {
                mountEl.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(blocksBody, "Failed to load content blocks.")) + "</p>";
                return;
            }

            var targetPayload = normalizeBlockTargetPayload(targetBody && targetBody.data);
            var allBlocks = normalizeContentBlocks(blocksBody && blocksBody.data);
            var assignedBlocks = (targetPayload.blocks || []).slice();

            function blockByID(id) {
                for (var i = 0; i < allBlocks.length; i++) {
                    if (String(allBlocks[i].id || "") === String(id)) {
                        return allBlocks[i];
                    }
                }
                for (var j = 0; j < assignedBlocks.length; j++) {
                    if (String(assignedBlocks[j].id || "") === String(id)) {
                        return assignedBlocks[j];
                    }
                }
                return null;
            }

            function renderPanel() {
                var msgID = panelID + "-msg";
                var html = "<div id=\"" + msgID + "\"></div>";
                if (assignedBlocks.length === 0) {
                    html += "<p class=\"settings-scope-note\">No blocks assigned yet.</p>";
                } else {
                    html += "<ol class=\"block-placements-list\">";
                    for (var i = 0; i < assignedBlocks.length; i++) {
                        var block = assignedBlocks[i];
                        var blockLabel = esc(block.title || block.id || "");
                        html += "<li data-block-id=\"" + esc(block.id || "") + "\">" +
                            blockLabel + " <span class=\"settings-scope-note\">(" + esc(formatBlockTypeLabel(block.block_type)) + ")</span>";
                        if (i > 0) {
                            html += " <button type=\"button\" class=\"block-placement-move-up\" data-block-id=\"" + esc(block.id || "") + "\" aria-label=\"Move block " + blockLabel + " up\">Move up</button>";
                        }
                        if (i < assignedBlocks.length - 1) {
                            html += " <button type=\"button\" class=\"block-placement-move-down\" data-block-id=\"" + esc(block.id || "") + "\" aria-label=\"Move block " + blockLabel + " down\">Move down</button>";
                        }
                        html += " <button type=\"button\" class=\"block-placement-remove\" data-block-id=\"" + esc(block.id || "") + "\" aria-label=\"Remove block " + blockLabel + "\">Remove</button>";
                        html += "</li>";
                    }
                    html += "</ol>";
                }

                var assignedIDMap = {};
                for (var a = 0; a < assignedBlocks.length; a++) {
                    assignedIDMap[String(assignedBlocks[a].id || "")] = true;
                }
                html += "<div style=\"margin-top:1rem\">" +
                    "<label>Add block <select id=\"" + panelID + "-add-select\"><option value=\"\">Select block…</option>";
                for (var b = 0; b < allBlocks.length; b++) {
                    var candidate = allBlocks[b];
                    if (!assignedIDMap[String(candidate.id || "")]) {
                        html += "<option value=\"" + esc(candidate.id || "") + "\">" +
                            esc(candidate.title || candidate.id || "") + " (" + esc(formatBlockTypeLabel(candidate.block_type)) + ")</option>";
                    }
                }
                html += "</select></label> " +
                    "<button type=\"button\" id=\"" + panelID + "-add-btn\">Add</button>" +
                    "</div>" +
                    "<div style=\"margin-top:1rem\"><button type=\"button\" id=\"" + panelID + "-save-btn\">Save placements</button></div>";

                mountEl.innerHTML = html;
                var msg = document.getElementById(msgID);

                mountEl.querySelectorAll(".block-placement-move-up").forEach(function (btn) {
                    btn.addEventListener("click", function () {
                        var id = btn.getAttribute("data-block-id") || "";
                        var index = -1;
                        for (var upIndex = 0; upIndex < assignedBlocks.length; upIndex++) {
                            if (String(assignedBlocks[upIndex].id || "") === String(id)) {
                                index = upIndex;
                                break;
                            }
                        }
                        if (index > 0) {
                            var previous = assignedBlocks[index - 1];
                            assignedBlocks[index - 1] = assignedBlocks[index];
                            assignedBlocks[index] = previous;
                            renderPanel();
                        }
                    });
                });

                mountEl.querySelectorAll(".block-placement-move-down").forEach(function (btn) {
                    btn.addEventListener("click", function () {
                        var id = btn.getAttribute("data-block-id") || "";
                        var index = -1;
                        for (var downIndex = 0; downIndex < assignedBlocks.length; downIndex++) {
                            if (String(assignedBlocks[downIndex].id || "") === String(id)) {
                                index = downIndex;
                                break;
                            }
                        }
                        if (index >= 0 && index < assignedBlocks.length - 1) {
                            var next = assignedBlocks[index + 1];
                            assignedBlocks[index + 1] = assignedBlocks[index];
                            assignedBlocks[index] = next;
                            renderPanel();
                        }
                    });
                });

                mountEl.querySelectorAll(".block-placement-remove").forEach(function (btn) {
                    btn.addEventListener("click", function () {
                        var id = btn.getAttribute("data-block-id") || "";
                        assignedBlocks = assignedBlocks.filter(function (block) {
                            return String(block.id || "") !== String(id);
                        });
                        renderPanel();
                    });
                });

                var addBtn = document.getElementById(panelID + "-add-btn");
                if (addBtn) {
                    addBtn.addEventListener("click", function () {
                        var select = document.getElementById(panelID + "-add-select");
                        var selectedID = select ? select.value : "";
                        if (!selectedID) {
                            return;
                        }
                        var selectedBlock = blockByID(selectedID);
                        if (selectedBlock) {
                            assignedBlocks.push(selectedBlock);
                            renderPanel();
                        }
                    });
                }

                var saveBtn = document.getElementById(panelID + "-save-btn");
                if (saveBtn) {
                    saveBtn.addEventListener("click", function () {
                        var blockIDs = assignedBlocks.map(function (block) {
                            return block.id;
                        });
                        api(contentBlockTargetPath(targetType, targetKey), {
                            method: "PUT",
                            body: JSON.stringify({ block_ids: blockIDs })
                        }).then(function (body) {
                            if (body && body.error) {
                                if (msg) {
                                    msg.innerHTML = "<p role=\"alert\">" + esc(body.error.message || "Failed to save block placements.") + "</p>";
                                }
                                return;
                            }
                            if (msg) {
                                msg.innerHTML = "<p>Block placements saved.</p>";
                            }
                            var savedPayload = normalizeBlockTargetPayload(body && body.data);
                            assignedBlocks = (savedPayload.blocks || []).slice();
                            renderPanel();
                        }).catch(function (err) {
                            if (msg) {
                                msg.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Failed to save block placements.")) + "</p>";
                            }
                        });
                    });
                }
            }

            renderPanel();
        }).catch(function (err) {
            mountEl.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Failed to load block placements.")) + "</p>";
        });
    }

    function renderHomeBlockPlacements(container) {
        container.innerHTML =
            "<p class=\"admin-back\"><a href=\"/admin/content/blocks\" data-link>Back to blocks</a></p>" +
            "<h2>Home Page Blocks</h2>" +
            "<p class=\"settings-scope-note\">Assign content blocks to the storefront home page (/).</p>" +
            "<div id=\"home-block-placements\"></div>";
        mountBlockPlacementsPanel(document.getElementById("home-block-placements"), "layout", "home");
    }

    function normalizeStores(stores) {
        if (!Array.isArray(stores)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < stores.length; i++) {
            var store = normalizeStore(stores[i]);
            if (store) {
                out.push(store);
            }
        }
        return out;
    }

    function normalizeStore(raw) {
        if (!raw) {
            return null;
        }
        return {
            id: pick(raw, "id", "ID"),
            code: pick(raw, "code", "Code"),
            name: pick(raw, "name", "Name"),
            currency: pick(raw, "currency", "Currency"),
            country: pick(raw, "country", "Country"),
            language: pick(raw, "language", "Language"),
            extra_languages: pick(raw, "extra_languages", "ExtraLanguages") || [],
            domain: pick(raw, "domain", "Domain"),
            is_default: !!pick(raw, "is_default", "IsDefault")
        };
    }

    // Order total: goods + shipping + tax (PR-1913). Older payloads without
    // grand_total fall back to the goods total.
    function orderGrandTotal(o) {
        if (o && o.grand_total !== undefined && o.grand_total !== null) {
            return Number(o.grand_total);
        }
        return Number((o && o.total_amount) || 0);
    }

    // Goods total before discounts (PR-1917). total_amount is the net goods
    // total; older payloads without subtotal_amount fall back to it.
    function orderSubtotal(o) {
        if (o && o.subtotal_amount !== undefined && o.subtotal_amount !== null) {
            return Number(o.subtotal_amount);
        }
        return Number((o && o.total_amount) || 0);
    }

    function normalizeOrder(raw) {
        if (!raw) {
            return null;
        }
        return {
            id: pick(raw, "id", "ID"),
            customer_id: pick(raw, "customer_id", "CustomerID"),
            status: pick(raw, "status", "Status"),
            currency: pick(raw, "currency", "Currency"),
            subtotal_amount: pick(raw, "subtotal_amount", "SubtotalAmount"),
            discount_amount: pick(raw, "discount_amount", "DiscountAmount"),
            total_amount: pick(raw, "total_amount", "TotalAmount"),
            shipping_amount: pick(raw, "shipping_amount", "ShippingAmount"),
            shipping_tax_amount: pick(raw, "shipping_tax_amount", "ShippingTaxAmount"),
            fee_amount: pick(raw, "fee_amount", "FeeAmount"),
            tax_amount: pick(raw, "tax_amount", "TaxAmount"),
            tax_included: !!pick(raw, "tax_included", "TaxIncluded"),
            grand_total: pick(raw, "grand_total", "GrandTotal"),
            store_credit_applied: pick(raw, "store_credit_applied", "StoreCreditApplied"),
            payable_amount: pick(raw, "payable_amount", "PayableAmount"),
            created_at: pick(raw, "created_at", "CreatedAt"),
            updated_at: pick(raw, "updated_at", "UpdatedAt"),
            items: normalizeOrderItems(pick(raw, "items", "Items"))
        };
    }

    function normalizeOrderItems(items) {
        if (!Array.isArray(items)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < items.length; i++) {
            var it = items[i] || {};
            out.push({
                variant_id: pick(it, "variant_id", "VariantID"),
                sku: pick(it, "sku", "SKU"),
                name: pick(it, "name", "Name"),
                quantity: pick(it, "quantity", "Quantity"),
                unit_price: pick(it, "unit_price", "UnitPrice"),
                discount_amount: pick(it, "discount_amount", "DiscountAmount"),
                currency: pick(it, "currency", "Currency"),
                backordered_qty: pick(it, "backordered_qty", "BackorderedQty"),
                extensions: normalizeOrderItemExtensions(pick(it, "extensions", "Extensions"))
            });
        }
        return out;
    }

    // orderLineBackorderNote marks order lines sold below zero stock (PR-1982).
    function orderLineBackorderNote(item) {
        var n = Number(item && item.backordered_qty) || 0;
        if (n <= 0) {
            return '';
        }
        return ' <span class="badge badge-warning">' + esc(String(n)) + ' on backorder</span>';
    }

    function normalizeOrderItemExtensions(items) {
        if (!Array.isArray(items)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < items.length; i++) {
            var ext = items[i] || {};
            out.push({
                field_code: pick(ext, "field_code", "FieldCode"),
                label: pick(ext, "label", "Label"),
                type: pick(ext, "type", "Type"),
                value: pick(ext, "value", "Value")
            });
        }
        return out;
    }

    function normalizeReturns(returns) {
        if (!Array.isArray(returns)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < returns.length; i++) {
            var ret = normalizeReturn(returns[i]);
            if (ret) {
                out.push(ret);
            }
        }
        return out;
    }

    function normalizeReturn(raw) {
        if (!raw) {
            return null;
        }
        return {
            id: pick(raw, "id", "ID"),
            order_id: pick(raw, "order_id", "OrderID"),
            customer_id: pick(raw, "customer_id", "CustomerID"),
            reason: pick(raw, "reason", "Reason"),
            status: pick(raw, "status", "Status"),
            currency: pick(raw, "currency", "Currency"),
            total_amount: pick(raw, "total_amount", "TotalAmount"),
            goods_amount: pick(raw, "goods_amount", "GoodsAmount"),
            goods_tax_amount: pick(raw, "goods_tax_amount", "GoodsTaxAmount"),
            shipping_amount: pick(raw, "shipping_amount", "ShippingAmount"),
            shipping_tax_amount: pick(raw, "shipping_tax_amount", "ShippingTaxAmount"),
            card_refund_amount: pick(raw, "card_refund_amount", "CardRefundAmount"),
            store_credit_refund_amount: pick(raw, "store_credit_refund_amount", "StoreCreditRefundAmount"),
            created_at: pick(raw, "created_at", "CreatedAt"),
            updated_at: pick(raw, "updated_at", "UpdatedAt"),
            items: normalizeReturnItems(pick(raw, "items", "Items"))
        };
    }

    // Return lines carry their refund: net share and VAT share (PR-1926).
    function normalizeReturnItems(items) {
        var out = normalizeOrderItems(items);
        for (var i = 0; i < out.length; i++) {
            var it = items[i] || {};
            out[i].refund_amount = pick(it, "refund_amount", "RefundAmount");
            out[i].refund_tax_amount = pick(it, "refund_tax_amount", "RefundTaxAmount");
        }
        return out;
    }

    function normalizePayments(payments) {
        if (!Array.isArray(payments)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < payments.length; i++) {
            var pay = normalizePayment(payments[i]);
            if (pay) {
                out.push(pay);
            }
        }
        return out;
    }

    function normalizePayment(raw) {
        if (!raw) {
            return null;
        }
        return {
            id: pick(raw, "id", "ID"),
            order_id: pick(raw, "order_id", "OrderID"),
            method: pick(raw, "method", "Method"),
            status: pick(raw, "status", "Status"),
            amount: pick(raw, "amount", "Amount"),
            currency: pick(raw, "currency", "Currency"),
            provider_ref: pick(raw, "provider_ref", "ProviderRef"),
            created_at: pick(raw, "created_at", "CreatedAt"),
            updated_at: pick(raw, "updated_at", "UpdatedAt")
        };
    }

    function normalizeAssets(assets) {
        if (!Array.isArray(assets)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < assets.length; i++) {
            var a = assets[i] || {};
            out.push({
                id: pick(a, "id", "ID"),
                path: pick(a, "path", "Path"),
                filename: pick(a, "filename", "Filename"),
                mime_type: pick(a, "mime_type", "MimeType"),
                size: pick(a, "size", "Size"),
                url: pick(a, "url", "URL"),
                thumbnails: pick(a, "thumbnails", "Thumbnails") || {},
                created_at: pick(a, "created_at", "CreatedAt")
            });
        }
        return out;
    }

    function pick(obj, a, b) {
        if (!obj) {
            return undefined;
        }
        if (obj[a] != null) {
            return obj[a];
        }
        if (obj[b] != null) {
            return obj[b];
        }
        return undefined;
    }

    function emptyAdminScope() {
        return { store_id: "", language: "", currency: "" };
    }

    function loadAdminScope() {
        try {
            var raw = localStorage.getItem(ADMIN_SCOPE_KEY);
            if (!raw) {
                return emptyAdminScope();
            }
            var parsed = JSON.parse(raw);
            return {
                store_id: parsed && typeof parsed.store_id === "string" ? parsed.store_id : "",
                language: parsed && typeof parsed.language === "string" ? parsed.language : "",
                currency: parsed && typeof parsed.currency === "string" ? parsed.currency : ""
            };
        } catch (err) {
            return emptyAdminScope();
        }
    }

    function saveAdminScope() {
        localStorage.setItem(ADMIN_SCOPE_KEY, JSON.stringify(adminScope));
    }

    function uniqueValues(stores, key) {
        var seen = {};
        var out = [];
        for (var i = 0; i < stores.length; i++) {
            var value = stores[i] && stores[i][key] ? String(stores[i][key]) : "";
            if (!value || seen[value]) {
                continue;
            }
            seen[value] = true;
            out.push(value);
        }
        return out;
    }

    function findStoreByID(stores, storeID) {
        if (!storeID || !stores) {
            return null;
        }
        for (var i = 0; i < stores.length; i++) {
            if (stores[i] && stores[i].id === storeID) {
                return stores[i];
            }
        }
        return null;
    }

    function ensureValidAdminScope(stores) {
        if (!stores || stores.length === 0) {
            adminScope = emptyAdminScope();
            saveAdminScope();
            return;
        }

        var selectedStore = findStoreByID(stores, adminScope.store_id);
        if (!selectedStore) {
            selectedStore = choosePrimaryStore(stores);
            adminScope.store_id = selectedStore && selectedStore.id ? selectedStore.id : "";
        }

        if (!adminScope.language) {
            adminScope.language = selectedStore && selectedStore.language ? selectedStore.language : "";
        }
        if (!adminScope.currency) {
            adminScope.currency = selectedStore && selectedStore.currency ? selectedStore.currency : "";
        }

        if (selectedStore && selectedStore.language) {
            adminScope.language = selectedStore.language;
        }
        if (selectedStore && selectedStore.currency) {
            adminScope.currency = selectedStore.currency;
        }

        saveAdminScope();
    }

    function renderContextSelect(select, options, selectedValue, fallbackLabel) {
        if (!select) {
            return;
        }
        var html = "";
        if (options.length === 0) {
            html = '<option value="">' + esc(fallbackLabel) + '</option>';
        } else {
            for (var i = 0; i < options.length; i++) {
                var option = options[i];
                var selected = option.value === selectedValue ? ' selected' : '';
                html += '<option value="' + esc(option.value) + '"' + selected + '>' + esc(option.label) + '</option>';
            }
        }
        select.innerHTML = html;
        select.disabled = options.length === 0;
    }

    function renderContextSwitcher() {
        var storeSelect = document.getElementById("admin-context-store");
        var languageSelect = document.getElementById("admin-context-language");
        var currencySelect = document.getElementById("admin-context-currency");
        if (!storeSelect || !languageSelect || !currencySelect) {
            return;
        }

        var storeOptions = [];
        for (var i = 0; i < adminScopeStores.length; i++) {
            var store = adminScopeStores[i];
            storeOptions.push({
                value: store.id,
                label: (store.name || store.code || store.id) + (store.code ? " (" + store.code + ")" : "")
            });
        }
        renderContextSelect(storeSelect, storeOptions, adminScope.store_id, "No stores");

        var languages = uniqueValues(adminScopeStores, "language");
        var languageOptions = [];
        for (var j = 0; j < languages.length; j++) {
            languageOptions.push({ value: languages[j], label: languages[j] });
        }
        renderContextSelect(languageSelect, languageOptions, adminScope.language, "No languages");

        var currencies = uniqueValues(adminScopeStores, "currency");
        var currencyOptions = [];
        for (var k = 0; k < currencies.length; k++) {
            currencyOptions.push({ value: currencies[k], label: currencies[k] });
        }
        renderContextSelect(currencySelect, currencyOptions, adminScope.currency, "No currencies");
        syncScopeSummary();
    }

    // syncScopeSummary writes "Store · language · currency" on the header scope button.
    function syncScopeSummary() {
        if (typeof ShopandaAdminNav === "undefined") {
            return;
        }
        var store = findStoreByID(adminScopeStores, adminScope.store_id);
        ShopandaAdminNav.setScopeSummary(store ? (store.name || store.code || store.id) : "", adminScope.language, adminScope.currency);
    }

    function loadContextSwitcherData() {
        if (!isAuthenticated()) {
            adminScopeStores = [];
            renderContextSwitcher();
            return Promise.resolve();
        }

        return api("/admin/stores").then(function (body) {
            adminScopeStores = normalizeStores(body && body.data && body.data.stores ? body.data.stores : []);
            ensureValidAdminScope(adminScopeStores);
            renderContextSwitcher();
        }).catch(function () {
            adminScopeStores = [];
            renderContextSwitcher();
        });
    }

    function bindContextSwitcher() {
        var storeSelect = document.getElementById("admin-context-store");
        var languageSelect = document.getElementById("admin-context-language");
        var currencySelect = document.getElementById("admin-context-currency");
        if (!storeSelect || !languageSelect || !currencySelect) {
            return;
        }

        storeSelect.addEventListener("change", function () {
            adminScope.store_id = storeSelect.value;
            var store = findStoreByID(adminScopeStores, adminScope.store_id);
            if (store && store.language) {
                adminScope.language = store.language;
            }
            if (store && store.currency) {
                adminScope.currency = store.currency;
            }
            saveAdminScope();
            renderContextSwitcher();
            handleRoute();
        });

        languageSelect.addEventListener("change", function () {
            adminScope.language = languageSelect.value;
            saveAdminScope();
            syncScopeSummary();
            if (headerContextChangeRequiresRemount(location.pathname)) {
                handleRoute();
            }
        });

        currencySelect.addEventListener("change", function () {
            adminScope.currency = currencySelect.value;
            saveAdminScope();
            syncScopeSummary();
            if (headerContextChangeRequiresRemount(location.pathname)) {
                handleRoute();
            }
        });
    }

    // Single remount predicate for Store Information + Store Addresses + Themes + Site Identity (language/currency).
    function headerContextChangeRequiresRemount(path) {
        if (typeof ShopandaThemesAdminUI !== "undefined" &&
            ShopandaThemesAdminUI.headerContextChangeRequiresRemount &&
            !ShopandaThemesAdminUI.headerContextChangeRequiresRemount(path)) {
            return false;
        }
        if (typeof ShopandaSiteIdentityAdminUI !== "undefined" &&
            ShopandaSiteIdentityAdminUI.headerContextChangeRequiresRemount &&
            !ShopandaSiteIdentityAdminUI.headerContextChangeRequiresRemount(path)) {
            return false;
        }
        if (typeof ShopandaStoreInformationAdminUI !== "undefined" &&
            ShopandaStoreInformationAdminUI.headerContextChangeRequiresRemount) {
            return ShopandaStoreInformationAdminUI.headerContextChangeRequiresRemount(path);
        }
        if (path === "/admin/settings/store-information") {
            return false;
        }
        if (path === "/admin/settings/store-addresses" ||
            (path && path.indexOf("/admin/settings/store-addresses/") === 0)) {
            return false;
        }
        if (path === "/admin/appearance/themes") {
            return false;
        }
        if (path === "/admin/appearance/site-identity") {
            return false;
        }
        return true;
    }

    // cancelHashScroll stops a pending scroll to a #section of the last route.
    var cancelHashScroll = null;

    function navigateTo(path) {
        history.pushState(null, "", path);
        handleRoute();
    }

    function handleRoute() {
        var path = location.pathname;
        var route = resolveRoute(path);
        if (!route) return;

        if (route.auth && !isAuthenticated()) {
            navigateTo("/admin");
            return;
        }

        if (!route.auth && path === "/admin" && isAuthenticated()) {
            navigateTo("/admin/dashboard");
            return;
        }

        document.title = route.title + " — Admin";
        var layout = document.getElementById("admin-layout");
        layout.setAttribute("data-auth", isAuthenticated() ? "true" : "false");

        updateSidebar(path);
        setNavOpen(false);
        updateUserInfo();

        var content = document.getElementById("admin-content");
        if (content && typeof content._themesPageCleanup === "function") {
            content._themesPageCleanup();
            content._themesPageCleanup = null;
        }
        content.innerHTML = "";
        route.render(content);
        if (cancelHashScroll) {
            cancelHashScroll();
            cancelHashScroll = null;
        }
        if (location.hash && typeof ShopandaAdminScreenLink !== "undefined") {
            cancelHashScroll = ShopandaAdminScreenLink.scrollToHash(document, location.hash);
        }
    }

    // updateSidebar marks the one current sidebar link (longest matching
    // path, PR-1906f) and opens its group.
    function updateSidebar(currentPath) {
        if (typeof ShopandaAdminNav === "undefined") {
            return;
        }
        ShopandaAdminNav.markCurrent(currentPath);
        ShopandaAdminNav.syncGroups();
    }

    function navDrawerQuery() {
        return window.matchMedia("(max-width: 640px)");
    }

    function syncNavOffset() {
        var header = document.querySelector(".admin-header");
        var layout = document.getElementById("admin-layout");
        if (!header || !layout) return;
        layout.style.setProperty("--admin-header-offset", header.offsetHeight + "px");
    }

    function setDrawerBlocked(blocked) {
        var nodes = [
            document.getElementById("admin-content"),
            document.querySelector(".admin-scope"),
            document.querySelector(".admin-header .user-info"),
            document.querySelector(".admin-header .logo")
        ];
        for (var i = 0; i < nodes.length; i++) {
            if (!nodes[i]) continue;
            if (blocked) nodes[i].setAttribute("inert", "");
            else nodes[i].removeAttribute("inert");
        }
        document.documentElement.style.overflow = blocked ? "hidden" : "";
        document.body.style.overflow = blocked ? "hidden" : "";
        var content = document.getElementById("admin-content");
        if (content) content.style.overflow = blocked ? "hidden" : "";
    }

    function drawerFocusable(sidebar) {
        var nodes = sidebar.querySelectorAll("button, a[href]");
        var focusable = [];
        for (var i = 0; i < nodes.length; i++) {
            if (nodes[i].offsetParent !== null) focusable.push(nodes[i]);
        }
        return focusable;
    }

    function setNavOpen(open) {
        var layout = document.getElementById("admin-layout");
        var sidebar = document.getElementById("admin-sidebar");
        var toggle = document.getElementById("admin-nav-toggle");
        if (!layout || !sidebar) return;
        syncNavOffset();
        var narrow = navDrawerQuery().matches;
        var show = !!(open && narrow && layout.getAttribute("data-auth") === "true");
        var active = document.activeElement;
        var focusMenu = !show && narrow && active && sidebar.contains(active);
        layout.setAttribute("data-nav", show ? "open" : "closed");
        if (narrow && !show) {
            sidebar.setAttribute("inert", "");
        } else {
            sidebar.removeAttribute("inert");
        }
        setDrawerBlocked(show);
        if (toggle) {
            toggle.setAttribute("aria-expanded", show ? "true" : "false");
        }
        if (focusMenu && toggle) toggle.focus();
    }

    function bindNavDrawer() {
        var toggle = document.getElementById("admin-nav-toggle");
        var closeBtn = document.getElementById("admin-nav-close");
        var scrim = document.getElementById("admin-nav-scrim");
        if (toggle) {
            toggle.addEventListener("click", function () {
                var layout = document.getElementById("admin-layout");
                var willOpen = !(layout && layout.getAttribute("data-nav") === "open");
                setNavOpen(willOpen);
                if (willOpen && closeBtn) closeBtn.focus();
            });
        }
        function closeAndReturn() {
            setNavOpen(false);
            if (toggle) toggle.focus();
        }
        if (closeBtn) closeBtn.addEventListener("click", closeAndReturn);
        if (scrim) scrim.addEventListener("click", closeAndReturn);
        document.addEventListener("keydown", function (e) {
            var layout = document.getElementById("admin-layout");
            var sidebar = document.getElementById("admin-sidebar");
            if (!layout || layout.getAttribute("data-nav") !== "open" || !sidebar) return;
            if (e.key === "Escape") {
                closeAndReturn();
                return;
            }
            if (e.key !== "Tab") return;
            var focusable = drawerFocusable(sidebar);
            if (!focusable.length) return;
            var first = focusable[0];
            var last = focusable[focusable.length - 1];
            if (!sidebar.contains(document.activeElement)) {
                e.preventDefault();
                (e.shiftKey ? last : first).focus();
                return;
            }
            if (e.shiftKey && document.activeElement === first) {
                e.preventDefault();
                last.focus();
            } else if (!e.shiftKey && document.activeElement === last) {
                e.preventDefault();
                first.focus();
            }
        });
        var query = navDrawerQuery();
        if (query.addEventListener) {
            query.addEventListener("change", function () { setNavOpen(false); });
        }
        window.addEventListener("resize", syncNavOffset);
        setNavOpen(false);
    }

    function updateUserInfo() {
        var el = document.getElementById("admin-user-name");
        if (!el) return;
        if (isAuthenticated()) {
	        if (currentUser) {
	            el.textContent = currentUser.first_name || currentUser.email || "Account";
	        } else {
	            el.textContent = "Account";
	        }
	    } else {
	        el.textContent = "";
        }
    }

    function loadCurrentUser() {
        if (!isAuthenticated()) {
            currentUser = null;
            updateUserInfo();
            return Promise.resolve(null);
        }
        return api("/auth/me").then(function (body) {
            currentUser = body && body.data ? body.data : null;
            updateUserInfo();
            return currentUser;
        }).catch(function () {
            currentUser = null;
            updateUserInfo();
            return null;
        });
    }

    function hasAdminPanelAccess(role) {
        return role === "admin" || role === "manager" || role === "editor" || role === "support";
    }

    function adminRoleDefinitions() {
        return [
            {
                role: 'admin',
                label: 'Administrator',
                permissions: [
                    'products.read', 'products.write',
                    'orders.read', 'orders.write',
                    'categories.read', 'categories.write',
                    'customers.read', 'customers.write',
                    'invoices.read',
                    'media.read', 'media.write',
                    'content.read', 'content.write',
                    'settings.read', 'settings.write',
                    'audit.read',
                    'shipping.read', 'shipping.write',
                    'extensions.read', 'extensions.write',
                    'jobs.read', 'jobs.write',
                    'search.reindex',
                    'cache.read', 'cache.write', 'cache.clear_all', 'cache.purge_url'
                ]
            },
            {
                role: 'manager',
                label: 'Manager',
                permissions: [
                    'products.read', 'products.write',
                    'orders.read', 'orders.write',
                    'categories.read', 'categories.write',
                    'customers.read',
                    'invoices.read',
                    'media.read', 'media.write',
                    'content.read',
                    'shipping.read', 'shipping.write'
                ]
            },
            {
                role: 'editor',
                label: 'Editor',
                permissions: [
                    'products.read', 'products.write',
                    'categories.read', 'categories.write',
                    'media.read', 'media.write',
                    'content.read', 'content.write'
                ]
            },
            {
                role: 'support',
                label: 'Support',
                permissions: [
                    'products.read',
                    'orders.read',
                    'customers.read',
                    'invoices.read',
                    'content.read'
                ]
            }
        ];
    }

    // adminScreenLink renders a hint's reference to another admin screen
    // (PR-1906b): the sidebar label, linked when the user can open it.
    // opts as ShopandaAdminScreenLink.html (suffix, fragment, subpath).
    function adminScreenLink(path, opts) {
        if (typeof ShopandaAdminScreenLink === "undefined") {
            return esc(path);
        }
        try {
            return ShopandaAdminScreenLink.html(path, opts);
        } catch (err) {
            if (window.console && console.error) {
                console.error(err);
            }
            return esc(path);
        }
    }

    // minorUnitsExample is ShopandaAdminMoney.minorUnitsExample with a
    // fallback (PR-1906d): how to type a price in the smallest currency unit.
    function minorUnitsExample(currency) {
        if (typeof ShopandaAdminMoney !== "undefined" && ShopandaAdminMoney.minorUnitsExample) {
            return ShopandaAdminMoney.minorUnitsExample(currency);
        }
        return "1999 = 19.99";
    }

    function userHasPermission(permission) {
        if (!currentUser || !currentUser.role) {
            return false;
        }
        var defs = adminRoleDefinitions();
        for (var i = 0; i < defs.length; i++) {
            if (defs[i].role === currentUser.role) {
                return defs[i].permissions.indexOf(permission) !== -1;
            }
        }
        return false;
    }

    // --- Pages ---

    function renderLogin(container) {
        var html =
            '<div class="login-container">' +
            "<h1>Admin Login</h1>" +
            '<p class="login-note">Use an admin account created during setup or seeding. This form does not show default credentials.</p>' +
            '<form id="login-form" autocomplete="off">' +
            "<label>Email<input type=\"email\" name=\"email\" required autocomplete=\"off\" autocapitalize=\"off\" spellcheck=\"false\"></label>" +
            "<label>Password<input type=\"password\" name=\"password\" required autocomplete=\"off\"></label>" +
            '<div id="login-error" role="alert"></div>' +
            "<button type=\"submit\">Sign In</button>" +
            "</form>" +
            "</div>";
        container.innerHTML = html;

        var form = document.getElementById("login-form");
        var initialMessage = popLoginMessage();
        var errBox = document.getElementById("login-error");
        if (initialMessage) {
            errBox.textContent = initialMessage;
        }
        function completeLogin(token) {
            setToken(token);
            return loadCurrentUser().then(function (user) {
                if (!user || !hasAdminPanelAccess(user.role)) {
                    clearToken();
                    errBox.textContent = "This account has no admin permissions.";
                    return;
                }
                return loadContextSwitcherData().then(function () {
                    refreshJobsNavVisibility();
                    refreshSearchNavVisibility();
                    refreshCacheNavVisibility();
                    refreshAssignmentsNavVisibility();
                    refreshVouchersNavVisibility();
                    navigateTo("/admin/dashboard");
                });
            }).catch(function () {
                clearToken();
                errBox.textContent = "Failed to verify admin permissions";
            });
        }

        // MFA code step (PR-1931): shown when the password login answers
        // mfa_required. An expired challenge goes back to the password form;
        // a locked account (429) stays here and shows the server message.
        // One check runs at a time; after Back, a late answer is ignored
        // (PR-1995).
        function showCodeStep(pendingToken) {
            var codeForm = document.createElement("form");
            codeForm.id = "login-mfa-form";
            codeForm.setAttribute("autocomplete", "off");
            codeForm.innerHTML =
                '<p class="login-note">Enter the 6-digit code from your authenticator app, or a recovery code.</p>' +
                '<label>Authentication code<input type="text" name="code" required inputmode="numeric" autocomplete="one-time-code" autocapitalize="off" spellcheck="false"></label>' +
                "<button type=\"submit\">Verify</button>" +
                '<button type="button" class="secondary" id="login-mfa-back">Back</button>';
            form.parentNode.insertBefore(codeForm, form.nextSibling);
            codeForm.appendChild(errBox);
            form.hidden = true;
            codeForm.elements.code.focus();
            var closed = false;
            var verifyBusy = ShopandaAdminLogin.busyGuard([codeForm.querySelector('button[type="submit"]')]);

            function backToPassword(message) {
                if (closed) {
                    return;
                }
                closed = true;
                form.appendChild(errBox);
                errBox.textContent = message || "";
                codeForm.parentNode.removeChild(codeForm);
                form.hidden = false;
                form.elements.password.value = "";
                form.elements.password.focus();
            }

            document.getElementById("login-mfa-back").addEventListener("click", function () {
                backToPassword("");
            });
            codeForm.addEventListener("submit", function (e) {
                e.preventDefault();
                var code = codeForm.elements.code.value;
                verifyBusy(function () {
                    errBox.textContent = "";
                    return ShopandaAdminLogin.verifyCode(fetch, API_BASE, pendingToken, code)
                        .then(function (out) {
                            if (closed) {
                                return;
                            }
                            if (out.token) {
                                return completeLogin(out.token);
                            }
                            if (out.expired) {
                                backToPassword("The sign-in challenge expired. Sign in again.");
                                return;
                            }
                            errBox.textContent = out.error;
                            codeForm.elements.code.value = "";
                            codeForm.elements.code.focus();
                        })
                        .catch(function () {
                            if (!closed) {
                                errBox.textContent = "Network error";
                            }
                        });
                });
            });
        }

        var signInBusy = ShopandaAdminLogin.busyGuard([form.querySelector('button[type="submit"]')]);
        form.addEventListener("submit", function (e) {
            e.preventDefault();
            var email = form.elements.email.value;
            var password = form.elements.password.value;
            signInBusy(function () {
                errBox.textContent = "";
                return ShopandaAdminLogin.signIn(fetch, API_BASE, email, password)
                    .then(function (out) {
                        if (out.token) {
                            return completeLogin(out.token);
                        }
                        if (out.pendingToken) {
                            showCodeStep(out.pendingToken);
                            return;
                        }
                        errBox.textContent = out.error;
                    })
                    .catch(function () {
                        errBox.textContent = "Network error";
                    });
            });
        });
    }

    function renderDashboard(container) {
        container.innerHTML =
            pageHeader('Dashboard') +
            '<div class="stats-cards">' +
            '  <article class="stat-card stat-card-primary" id="stat-orders"><header>Orders Today</header><p>—</p></article>' +
            '  <article class="stat-card stat-card-primary" id="stat-revenue"><header>Revenue Today</header><p>—</p></article>' +
            '  <article class="stat-card" id="stat-products"><header>Total Products</header><p>—</p></article>' +
            '  <article class="stat-card" id="stat-lowstock"><header>Low Stock</header><p>—</p></article>' +
            '</div>' +
            '<h3 class="admin-section-title">Recent Orders</h3>' +
            '<table class="admin-table admin-table-list" id="recent-orders"><thead><tr>' +
            '<th>ID</th><th>Customer</th><th>Total</th><th>Status</th><th>Date</th>' +
            '</tr></thead><tbody>' + adminSkeletonRows(5, 3) + '</tbody></table>';

        api("/admin/stats/overview").then(function (body) {
            if (!body || !body.data) {
                container.innerHTML = '<h2>Dashboard</h2>' + adminAlertHTML("Failed to load dashboard data.", "danger");
                return;
            }
            var d = body.data;

            setStat("stat-orders", d.orders_today);
            setStat("stat-revenue", formatMoney(d.revenue_today.amount, d.revenue_today.currency));
            setStat("stat-products", d.total_products);
            setStat("stat-lowstock", d.low_stock_count);
            var lowCard = document.getElementById("stat-lowstock");
            if (lowCard) {
                lowCard.classList.toggle("stat-card-attention", Number(d.low_stock_count) > 0);
            }

            var tbody = document.querySelector("#recent-orders tbody");
            if (!d.recent_orders || d.recent_orders.length === 0) {
                tbody.innerHTML = emptyStateCell(5, "No orders yet.");
                return;
            }
            var rows = "";
            for (var i = 0; i < d.recent_orders.length; i++) {
                var o = d.recent_orders[i];
                var orderID = o.id || "";
                var customerID = o.customer_id || "";
                rows +=
                    "<tr>" +
                    refCell(orderID, orderID ? "/admin/orders/" + encodeURIComponent(orderID) : "") +
                    customerCell(customerID) +
                    '<td class="num">' + formatMoney(o.total_amount, o.currency) + "</td>" +
                    "<td>" + statusBadge(o.status) + "</td>" +
                    "<td>" + esc(formatDate(o.created_at)) + "</td>" +
                    "</tr>";
            }
            tbody.innerHTML = rows;
        }).catch(function () {
            container.innerHTML = '<h2>Dashboard</h2>' + adminAlertHTML("Failed to load dashboard data.", "danger");
        });
    }

    function renderAdminAccount(container) {
        container.innerHTML = '' +
            '<h2>Account</h2>' +
            '<p>Update your admin name and password for the current signed-in account.</p>' +
            '<div id="admin-account-profile-msg"></div>' +
            '<form id="admin-account-profile-form">' +
            '<label>Email<input name="email" type="email" disabled></label>' +
            '<label>First Name<input name="first_name"></label>' +
            '<label>Last Name<input name="last_name"></label>' +
            '<button type="submit">Save Account Details</button>' +
            '</form>' +
            '<hr>' +
            '<div id="admin-account-password-msg"></div>' +
            '<form id="admin-account-password-form">' +
            '<label>Current Password<input name="current_password" type="password" autocomplete="current-password" required></label>' +
            '<label>New Password<input name="new_password" type="password" autocomplete="new-password" minlength="8" required></label>' +
            '<button type="submit">Change Password</button>' +
            '</form>';

        var profileForm = document.getElementById("admin-account-profile-form");
        var passwordForm = document.getElementById("admin-account-password-form");
        var profileMsg = document.getElementById("admin-account-profile-msg");
        var passwordMsg = document.getElementById("admin-account-password-msg");

        loadCurrentUser().then(function (user) {
            if (!user) {
                profileMsg.innerHTML = '<p role="alert">Failed to load account details.</p>';
                return;
            }
            profileForm.elements.email.value = user.email || "";
            profileForm.elements.first_name.value = user.first_name || "";
            profileForm.elements.last_name.value = user.last_name || "";
        });

        profileForm.addEventListener("submit", function (e) {
            e.preventDefault();
            profileMsg.innerHTML = "";
            api("/auth/me/profile", {
                method: "PUT",
                body: JSON.stringify({
                    first_name: profileForm.elements.first_name.value,
                    last_name: profileForm.elements.last_name.value
                })
            }).then(function (body) {
                if (body && body.error) {
                    profileMsg.innerHTML = '<p role="alert">' + esc(body.error.message || 'Failed to update account details.') + '</p>';
                    return;
                }
                currentUser = body && body.data ? body.data : currentUser;
                updateUserInfo();
                profileMsg.innerHTML = '<p>Account details saved.</p>';
            }).catch(function (err) {
                profileMsg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to update account details.')) + '</p>';
            });
        });

        passwordForm.addEventListener("submit", function (e) {
            e.preventDefault();
            passwordMsg.innerHTML = "";
            api("/auth/me/password", {
                method: "POST",
                body: JSON.stringify({
                    current_password: passwordForm.elements.current_password.value,
                    new_password: passwordForm.elements.new_password.value
                })
            }).then(function (body) {
                if (body && body.error) {
                    passwordMsg.innerHTML = '<p role="alert">' + esc(body.error.message || 'Failed to change password.') + '</p>';
                    return;
                }
                passwordForm.reset();
                passwordMsg.innerHTML = '<p>Password changed.</p>';
            }).catch(function (err) {
                passwordMsg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to change password.')) + '</p>';
            });
        });
    }

    function renderOrdersGrid(container) {
        container.innerHTML =
            pageHeader('Orders') +
            '<div class="admin-toolbar"><label>Status<select id="orders-status-filter">' +
            '<option value="">All</option>' +
            '<option value="pending">pending</option>' +
            '<option value="confirmed">confirmed</option>' +
            '<option value="paid">paid</option>' +
            '<option value="cancelled">cancelled</option>' +
            '<option value="failed">failed</option>' +
            '</select></label></div>' +
            '<div id="orders-grid"></div>';

        var grid = document.getElementById("orders-grid");
        var filter = document.getElementById("orders-status-filter");
        var allOrders = [];

        function renderRows() {
            var selected = filter.value;
            var orders = allOrders;
            if (selected) {
                var filtered = [];
                for (var i = 0; i < allOrders.length; i++) {
                    if (allOrders[i].status === selected) {
                        filtered.push(allOrders[i]);
                    }
                }
                orders = filtered;
            }

            var html = '<table class="admin-table admin-table-list"><thead><tr>' +
                '<th scope="col">ID</th><th scope="col">Customer</th><th scope="col">Total</th><th scope="col">Status</th><th scope="col">Payment</th><th scope="col">Date</th><th scope="col">Action</th>' +
                '</tr></thead><tbody>';

            if (orders.length === 0) {
                html += emptyStateCell(7, "No orders found.");
            } else {
                for (var j = 0; j < orders.length; j++) {
                    var o = orders[j];
                    html += '<tr>' +
                        refCell(o.id, "/admin/orders/" + encodeURIComponent(o.id)) +
                        customerCell(o.customer_id) +
                        '<td class="num">' + formatMoney(orderGrandTotal(o), o.currency) + '</td>' +
                        '<td>' + statusBadge(o.status) + '</td>' +
                        '<td>' + statusBadge(derivePaymentStatus(o.status)) + '</td>' +
                        '<td>' + esc(formatDate(o.created_at)) + '</td>' +
                        '<td><a href="/admin/orders/' + esc(o.id) + '" data-link>View</a></td>' +
                        '</tr>';
                }
            }
            html += '</tbody></table>';
            grid.innerHTML = html;
        }

        filter.addEventListener("change", renderRows);

        api("/admin/orders?offset=0&limit=50").then(function (body) {
            allOrders = normalizeOrders(body && body.data && body.data.orders ? body.data.orders : []);
            renderRows();
        }).catch(function () {
            grid.innerHTML = '<p role="alert">Failed to load orders.</p>';
        });
    }

    function normalizeCustomerGroup(raw) {
        if (!raw) {
            return null;
        }
        return {
            id: pick(raw, "id", "ID") || "",
            code: pick(raw, "code", "Code") || "",
            name: pick(raw, "name", "Name") || "",
            description: pick(raw, "description", "Description") || "",
            created_at: pick(raw, "created_at", "CreatedAt"),
            updated_at: pick(raw, "updated_at", "UpdatedAt")
        };
    }

    function normalizeCustomerGroups(groups) {
        if (!Array.isArray(groups)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < groups.length; i++) {
            var group = normalizeCustomerGroup(groups[i]);
            if (group) {
                out.push(group);
            }
        }
        return out;
    }

    function customerGroupsLicenseMessage() {
        return "Customer groups require the B2B plugin with a valid license. Enable <code>plugins.b2b</code> in configuration and set <code>plugins.b2b.license_key</code>. See <code>plugins/b2b/README.md</code> for setup and group price API details.";
    }

    function isCustomerGroupsForbidden(body) {
        return !!(body && body.error && body.error.code === "forbidden");
    }

    function probeCustomerGroupsApi() {
        var headers = buildHeaders({ "Content-Type": "application/json" });
        var token = getToken();
        if (token) {
            headers.Authorization = "Bearer " + token;
        }
        return fetch(API_BASE + "/admin/customer-groups?offset=0&limit=1", { headers: headers }).then(function (res) {
            if (res.status === 404) {
                return { available: false };
            }
            if (res.status === 401) {
                clearToken();
                setLoginMessage("Your session expired. Sign in again to continue.");
                navigateTo("/admin");
                return { available: false };
            }
            return res.json().then(function (body) {
                if (body && body.data && Array.isArray(body.data.groups)) {
                    return { available: true, body: body };
                }
                if (isCustomerGroupsForbidden(body)) {
                    return { available: true, forbidden: true, body: body };
                }
                return { available: false, body: body };
            }).catch(function () {
                return { available: false };
            });
        }).catch(function () {
            return { available: false };
        });
    }

    function refreshCustomerGroupsNavVisibility() {
        var link = document.querySelector('.admin-sidebar a[href="/admin/customers/groups"]');
        if (!link || !link.parentElement) {
            return Promise.resolve();
        }
        if (!isAuthenticated()) {
            link.parentElement.style.display = "";
            return Promise.resolve();
        }
        return probeCustomerGroupsApi().then(function (result) {
            link.parentElement.style.display = result.available ? "" : "none";
        });
    }

    // refreshJobsNavVisibility hides the Jobs/Schedules nav links for a
    // role without jobs.read (every role except admin — see
    // role_permissions.go) rather than always showing a link that only
    // ever renders "Your account does not have jobs access." Unlike
    // refreshCustomerGroupsNavVisibility this is a pure client-side role
    // check (no license/feature probe needed), so it's synchronous.
    function refreshJobsNavVisibility() {
        var visible = userHasPermission("jobs.read");
        var paths = ["/admin/operations/jobs", "/admin/operations/schedules"];
        for (var i = 0; i < paths.length; i++) {
            var link = document.querySelector('.admin-sidebar a[href="' + paths[i] + '"]');
            if (link && link.parentElement) {
                link.parentElement.style.display = visible ? "" : "none";
            }
        }
    }

    // refreshSearchNavVisibility mirrors refreshJobsNavVisibility, gated on
    // search.reindex (currently admin-role-only — see role_permissions.go)
    // rather than jobs.read: the Search screen and jobs/schedules screens
    // are separate permissions even though they're visually grouped
    // together under "Operations."
    function refreshSearchNavVisibility() {
        var visible = userHasPermission("search.reindex");
        var link = document.querySelector('.admin-sidebar a[href="/admin/operations/search"]');
        if (link && link.parentElement) {
            link.parentElement.style.display = visible ? "" : "none";
        }
    }

    // refreshCacheNavVisibility mirrors refreshSearchNavVisibility, gated
    // on cache.read (admin-role-only by default — see role_permissions.go).
    function refreshCacheNavVisibility() {
        var visible = userHasPermission("cache.read");
        var link = document.querySelector('.admin-sidebar a[href="/admin/operations/cache"]');
        if (link && link.parentElement) {
            link.parentElement.style.display = visible ? "" : "none";
        }
    }

    // refreshAssignmentsNavVisibility hides Sales → Assignments without assignments.read.
    function refreshAssignmentsNavVisibility() {
        var visible = userHasPermission("assignments.read");
        var link = document.querySelector('.admin-sidebar a[href="/admin/sales/assignments"]');
        if (link && link.parentElement) {
            link.parentElement.style.display = visible ? "" : "none";
        }
    }

    function renderCustomerGroupsUnavailable(container, message) {
        container.innerHTML =
            "<h2>Customer Groups</h2>" +
            '<p class="settings-scope-note">' + (message || customerGroupsLicenseMessage()) + "</p>";
    }

    function renderCustomerGroupsGrid(container) {
        container.innerHTML = pageHeader("Customer Groups", '<a class="button" href="/admin/customers/groups/new" data-link id="new-customer-group-btn">New group</a>') + "<div id=\"customer-groups-grid\"></div>";
        var grid = document.getElementById("customer-groups-grid");

        probeCustomerGroupsApi().then(function (probe) {
            if (!probe.available) {
                grid.innerHTML = '<p class="settings-scope-note">' + customerGroupsLicenseMessage() + "</p>";
                return;
            }
            return api("/admin/customer-groups?offset=0&limit=100").then(function (body) {
                if (isCustomerGroupsForbidden(body)) {
                    grid.innerHTML = '<p role="alert">Your account does not have B2B groups access.</p>';
                    return;
                }
                if (body && body.error) {
                    grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Failed to load customer groups.")) + "</p>";
                    return;
                }

                var groups = normalizeCustomerGroups(body && body.data && body.data.groups);
                var html = '<p class="settings-scope-note">Group-specific variant prices are managed via the B2B group price API. See <code>plugins/b2b/README.md#group-prices</code>.</p>' +
                    '<table class="admin-table admin-table-list"><thead><tr><th>Name</th><th>Code</th><th>Description</th><th>Updated</th></tr></thead><tbody>';

                if (groups.length === 0) {
                    html += emptyStateCell(4, "No customer groups defined.");
                } else {
                    for (var i = 0; i < groups.length; i++) {
                        var group = groups[i];
                        var editHref = "/admin/customers/groups/" + encodeURIComponent(group.id || "");
                        html += "<tr>" +
                            '<td><a href="' + editHref + '" data-link>' + esc(group.name || group.code || group.id || "") + "</a></td>" +
                            "<td>" + esc(group.code || "") + "</td>" +
                            "<td>" + esc(group.description || "—") + "</td>" +
                            "<td>" + esc(formatDate(group.updated_at)) + "</td>" +
                            "</tr>";
                    }
                }

                html += "</tbody></table>";
                grid.innerHTML = html;
            });
        }).catch(function (err) {
            grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load customer groups.")) + "</p>";
        });
    }

    function renderCustomerGroupCreate(container) {
        renderCustomerGroupForm(container, null);
    }

    function renderCustomerGroupEdit(container, groupID) {
        renderCustomerGroupForm(container, groupID);
    }

    function renderCustomerGroupForm(container, groupID) {
        var isCreate = !groupID;
        var title = isCreate ? "New Customer Group" : "Edit Customer Group";
        container.innerHTML =
            '<p class="admin-back"><a href="/admin/customers/groups" data-link>Back to customer groups</a></p>' +
            "<h2>" + title + "</h2>" +
            '<div id="customer-group-form-msg"></div>' +
            '<form id="customer-group-form"><p>Loading…</p></form>' +
            (isCreate ? "" : '<section style="margin-top:2rem"><h3>Members</h3><div id="customer-group-members"></div></section>');

        var msg = document.getElementById("customer-group-form-msg");
        var form = document.getElementById("customer-group-form");

        function bindForm(group) {
            form.innerHTML =
                (isCreate
                    ? '<label>Code<input name="code" required pattern="[a-z0-9][a-z0-9_-]{0,48}[a-z0-9]" placeholder="wholesale"></label>' +
                      '<p class="settings-scope-note">Lowercase letters, numbers, underscores, and hyphens.</p>'
                    : '<p><strong>Code:</strong> <code>' + esc(group.code || "") + "</code></p>") +
                '<label>Name<input name="name" value="' + esc(group ? (group.name || "") : "") + '" required></label>' +
                '<label>Description<textarea name="description" rows="3">' + esc(group ? (group.description || "") : "") + "</textarea></label>" +
                '<div style="margin-top:1rem"><button type="submit">Save</button>' +
                (isCreate ? "" : ' <button type="button" id="delete-customer-group-btn" class="admin-button-danger">Delete</button>') +
                "</div>";

            form.onsubmit = function (e) {
                e.preventDefault();
                var payload = {
                    name: form.elements.name.value,
                    description: form.elements.description.value
                };
                if (isCreate) {
                    payload.code = form.elements.code.value;
                }
                var method = isCreate ? "POST" : "PUT";
                var url = isCreate
                    ? "/admin/customer-groups"
                    : "/admin/customer-groups/" + encodeURIComponent(groupID);
                api(url, { method: method, body: JSON.stringify(payload) }).then(function (body) {
                    if (body && body.error) {
                        if (isCustomerGroupsForbidden(body)) {
                            msg.innerHTML = '<p role="alert">Your account does not have permission to manage customer groups.</p>';
                            return;
                        }
                        msg.innerHTML = '<p role="alert">' + esc(body.error.message || "Save failed.") + "</p>";
                        return;
                    }
                    var saved = normalizeCustomerGroup(body && body.data && body.data.group);
                    msg.innerHTML = "<p>Customer group saved.</p>";
                    if (isCreate && saved && saved.id) {
                        navigateTo("/admin/customers/groups/" + encodeURIComponent(saved.id));
                        return;
                    }
                    if (saved) {
                        bindForm(saved);
                    }
                }).catch(function (err) {
                    msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Save failed.")) + "</p>";
                });
            };

            if (!isCreate) {
                var deleteBtn = document.getElementById("delete-customer-group-btn");
                if (deleteBtn) {
                    deleteBtn.onclick = function () {
                        confirmAdmin("Delete customer group " + (group.name || group.code || group.id) + "?").then(function (confirmed) {
                            if (!confirmed) {
                                return;
                            }
                            apiDelete("/admin/customer-groups/" + encodeURIComponent(groupID)).then(function (body) {
                                if (body && body.error) {
                                    if (isCustomerGroupsForbidden(body)) {
                                        msg.innerHTML = '<p role="alert">Your account does not have permission to manage customer groups.</p>';
                                        return;
                                    }
                                    msg.innerHTML = '<p role="alert">' + esc(body.error.message || "Failed to delete customer group.") + "</p>";
                                    return;
                                }
                                navigateTo("/admin/customers/groups");
                            }).catch(function (err) {
                                msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to delete customer group.")) + "</p>";
                            });
                        });
                    };
                }
                mountCustomerGroupMembersPanel(document.getElementById("customer-group-members"), groupID);
            }
        }

        if (isCreate) {
            probeCustomerGroupsApi().then(function (probe) {
                if (!probe.available) {
                    renderCustomerGroupsUnavailable(container);
                    return;
                }
                bindForm(null);
            });
            return;
        }

        probeCustomerGroupsApi().then(function (probe) {
            if (!probe.available) {
                renderCustomerGroupsUnavailable(container);
                return;
            }
            return api("/admin/customer-groups/" + encodeURIComponent(groupID)).then(function (body) {
                if (isCustomerGroupsForbidden(body)) {
                    msg.innerHTML = '<p role="alert">Your account does not have B2B groups access.</p>';
                    form.innerHTML = "";
                    return;
                }
                if (body && body.error) {
                    msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Customer group not found.")) + "</p>";
                    form.innerHTML = "";
                    return;
                }
                var group = normalizeCustomerGroup(body && body.data && body.data.group);
                if (!group || !group.id) {
                    msg.innerHTML = '<p role="alert">Customer group not found.</p>';
                    form.innerHTML = "";
                    return;
                }
                bindForm(group);
            });
        }).catch(function (err) {
            form.innerHTML = "";
            msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load customer group form.")) + "</p>";
        });
    }

    function mountCustomerGroupMembersPanel(mountEl, groupID) {
        if (!mountEl) {
            return;
        }

        function loadMembers() {
            mountEl.innerHTML = "<p>Loading members…</p>";
            Promise.all([
                api("/admin/customers?offset=0&limit=100"),
                api("/admin/customer-groups?offset=0&limit=100")
            ]).then(function (results) {
                var customersBody = results[0];
                var groupsBody = results[1];
                if (isCustomerGroupsForbidden(customersBody) || isCustomerGroupsForbidden(groupsBody)) {
                    mountEl.innerHTML = '<p role="alert">Your account does not have B2B groups access.</p>';
                    return;
                }
                if ((customersBody && customersBody.error) || (groupsBody && groupsBody.error)) {
                    mountEl.innerHTML = '<p role="alert">Failed to load group members.</p>';
                    return;
                }

                var customers = normalizeCustomers(customersBody && customersBody.data && customersBody.data.customers);
                var checks = customers.map(function (customer) {
                    return api("/admin/customers/" + encodeURIComponent(customer.id) + "/customer-group").then(function (body) {
                        var group = body && body.data && body.data.group;
                        if (group && group.id === groupID) {
                            return { customer: customer, group: normalizeCustomerGroup(group) };
                        }
                        return null;
                    });
                });

                Promise.all(checks).then(function (memberResults) {
                    var members = [];
                    for (var m = 0; m < memberResults.length; m++) {
                        if (memberResults[m]) {
                            members.push(memberResults[m]);
                        }
                    }

                    var customerOptions = '<option value="">Select customer…</option>';
                    for (var c = 0; c < customers.length; c++) {
                        var cust = customers[c];
                        var label = ((cust.first_name || "") + " " + (cust.last_name || "")).trim();
                        if (!label) {
                            label = cust.email || cust.id || "";
                        }
                        customerOptions += '<option value="' + esc(cust.id || "") + '">' + esc(label) + "</option>";
                    }

                    var html = '<div id="customer-group-members-msg"></div>' +
                        '<form id="customer-group-assign-form" style="margin-bottom:1rem">' +
                        '<label>Assign customer<select name="customer_id" required>' + customerOptions + "</select></label>" +
                        '<div style="margin-top:0.75rem"><button type="submit">Assign to group</button></div>' +
                        "</form>";

                    if (members.length === 0) {
                        html += '<p class="settings-scope-note">No members in this group yet (checked first 100 customers).</p>';
                    } else {
                        html += '<table class="admin-table"><thead><tr><th>Customer</th><th>Email</th><th>Action</th></tr></thead><tbody>';
                        for (var i = 0; i < members.length; i++) {
                            var member = members[i];
                            var memberName = ((member.customer.first_name || "") + " " + (member.customer.last_name || "")).trim();
                            html += "<tr>" +
                                '<td><a href="/admin/customers/' + esc(member.customer.id || "") + '" data-link>' + esc(memberName || member.customer.email || member.customer.id || "") + "</a></td>" +
                                "<td>" + esc(member.customer.email || "") + "</td>" +
                                '<td><button type="button" class="customer-group-remove-member-btn admin-button-danger" data-customer-id="' + esc(member.customer.id || "") + '">Remove</button></td>' +
                                "</tr>";
                        }
                        html += "</tbody></table>";
                    }

                    mountEl.innerHTML = html;

                    var assignForm = document.getElementById("customer-group-assign-form");
                    var membersMsg = document.getElementById("customer-group-members-msg");
                    if (assignForm) {
                        assignForm.onsubmit = function (e) {
                            e.preventDefault();
                            var customerID = assignForm.elements.customer_id.value;
                            if (!customerID) {
                                membersMsg.innerHTML = '<p role="alert">Select a customer.</p>';
                                return;
                            }
                            api("/admin/customers/" + encodeURIComponent(customerID) + "/customer-group", {
                                method: "PUT",
                                body: JSON.stringify({ group_id: groupID })
                            }).then(function (body) {
                                if (body && body.error) {
                                    if (isCustomerGroupsForbidden(body)) {
                                        membersMsg.innerHTML = '<p role="alert">Your account does not have permission to manage customer groups.</p>';
                                        return;
                                    }
                                    membersMsg.innerHTML = '<p role="alert">' + esc(body.error.message || "Failed to assign customer.") + "</p>";
                                    return;
                                }
                                membersMsg.innerHTML = "<p>Customer assigned to group.</p>";
                                loadMembers();
                            }).catch(function (err) {
                                membersMsg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to assign customer.")) + "</p>";
                            });
                        };
                    }

                    var removeButtons = mountEl.querySelectorAll(".customer-group-remove-member-btn");
                    for (var r = 0; r < removeButtons.length; r++) {
                        removeButtons[r].onclick = function () {
                            var customerID = this.getAttribute("data-customer-id");
                            if (!customerID) {
                                return;
                            }
                            confirmAdmin("Remove this customer from the group?").then(function (confirmed) {
                                if (!confirmed) {
                                    return;
                                }
                                apiDelete("/admin/customers/" + encodeURIComponent(customerID) + "/customer-group").then(function (body) {
                                    if (body && body.error) {
                                        if (isCustomerGroupsForbidden(body)) {
                                            membersMsg.innerHTML = '<p role="alert">Your account does not have permission to manage customer groups.</p>';
                                            return;
                                        }
                                        membersMsg.innerHTML = '<p role="alert">' + esc(body.error.message || "Failed to remove customer from group.") + "</p>";
                                        return;
                                    }
                                    membersMsg.innerHTML = "<p>Customer removed from group.</p>";
                                    loadMembers();
                                }).catch(function (err) {
                                    membersMsg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to remove customer from group.")) + "</p>";
                                });
                            });
                        };
                    }
                });
            }).catch(function () {
                mountEl.innerHTML = '<p role="alert">Failed to load group members.</p>';
            });
        }

        loadMembers();
    }

    function mountCustomerGroupPanel(mountEl, customerID) {
        if (!mountEl) {
            return;
        }
        mountEl.innerHTML = "<p>Loading customer group…</p>";

        probeCustomerGroupsApi().then(function (probe) {
            if (!probe.available) {
                mountEl.innerHTML = "";
                return;
            }

            Promise.all([
                api("/admin/customers/" + encodeURIComponent(customerID) + "/customer-group"),
                api("/admin/customer-groups?offset=0&limit=100")
            ]).then(function (results) {
                var membershipBody = results[0];
                var groupsBody = results[1];

                if (isCustomerGroupsForbidden(membershipBody) || isCustomerGroupsForbidden(groupsBody)) {
                    mountEl.innerHTML = '<p role="alert">Your account does not have B2B groups access.</p>';
                    return;
                }
                if ((membershipBody && membershipBody.error) || (groupsBody && groupsBody.error)) {
                    mountEl.innerHTML = '<p role="alert">Failed to load customer group.</p>';
                    return;
                }

                var currentGroup = normalizeCustomerGroup(membershipBody && membershipBody.data && membershipBody.data.group);
                var groups = normalizeCustomerGroups(groupsBody && groupsBody.data && groupsBody.data.groups);
                var groupOptions = '<option value="">No group</option>';
                for (var g = 0; g < groups.length; g++) {
                    var grp = groups[g];
                    var selected = currentGroup && currentGroup.id === grp.id ? " selected" : "";
                    groupOptions += '<option value="' + esc(grp.id || "") + '"' + selected + ">" + esc(grp.name || grp.code || grp.id || "") + "</option>";
                }

                mountEl.innerHTML =
                    '<div id="customer-group-panel-msg"></div>' +
                    "<p><strong>Current group:</strong> " + esc(currentGroup ? (currentGroup.name || currentGroup.code) : "None") + "</p>" +
                    '<form id="customer-group-panel-form">' +
                    '<label>Assign group<select name="group_id">' + groupOptions + "</select></label>" +
                    '<div style="margin-top:0.75rem"><button type="submit">Save group</button>' +
                    (currentGroup ? ' <button type="button" id="customer-group-panel-remove-btn" class="admin-button-danger">Remove from group</button>' : "") +
                    "</div></form>";

                var form = document.getElementById("customer-group-panel-form");
                var msg = document.getElementById("customer-group-panel-msg");
                if (form) {
                    form.onsubmit = function (e) {
                        e.preventDefault();
                        var groupID = form.elements.group_id.value;
                        if (!groupID) {
                            apiDelete("/admin/customers/" + encodeURIComponent(customerID) + "/customer-group").then(function (body) {
                                if (body && body.error) {
                                    if (isCustomerGroupsForbidden(body)) {
                                        msg.innerHTML = '<p role="alert">Your account does not have permission to manage customer groups.</p>';
                                        return;
                                    }
                                    msg.innerHTML = '<p role="alert">' + esc(body.error.message || "Failed to remove customer from group.") + "</p>";
                                    return;
                                }
                                msg.innerHTML = "<p>Customer group updated.</p>";
                                mountCustomerGroupPanel(mountEl, customerID);
                            }).catch(function (err) {
                                msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to remove customer from group.")) + "</p>";
                            });
                            return;
                        }
                        api("/admin/customers/" + encodeURIComponent(customerID) + "/customer-group", {
                            method: "PUT",
                            body: JSON.stringify({ group_id: groupID })
                        }).then(function (body) {
                            if (body && body.error) {
                                if (isCustomerGroupsForbidden(body)) {
                                    msg.innerHTML = '<p role="alert">Your account does not have permission to manage customer groups.</p>';
                                    return;
                                }
                                msg.innerHTML = '<p role="alert">' + esc(body.error.message || "Failed to assign customer group.") + "</p>";
                                return;
                            }
                            msg.innerHTML = "<p>Customer group updated.</p>";
                            mountCustomerGroupPanel(mountEl, customerID);
                        }).catch(function (err) {
                            msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to assign customer group.")) + "</p>";
                        });
                    };
                }

                var removeBtn = document.getElementById("customer-group-panel-remove-btn");
                if (removeBtn) {
                    removeBtn.onclick = function () {
                        apiDelete("/admin/customers/" + encodeURIComponent(customerID) + "/customer-group").then(function (body) {
                            if (body && body.error) {
                                if (isCustomerGroupsForbidden(body)) {
                                    msg.innerHTML = '<p role="alert">Your account does not have permission to manage customer groups.</p>';
                                    return;
                                }
                                msg.innerHTML = '<p role="alert">' + esc(body.error.message || "Failed to remove customer from group.") + "</p>";
                                return;
                            }
                            msg.innerHTML = "<p>Customer group updated.</p>";
                            mountCustomerGroupPanel(mountEl, customerID);
                        }).catch(function (err) {
                            msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to remove customer from group.")) + "</p>";
                        });
                    };
                }
            }).catch(function () {
                mountEl.innerHTML = '<p role="alert">Failed to load customer group.</p>';
            });
        });
    }

    // --- Back-in-stock sign-ups (PR-2114) ---
    var BACK_IN_STOCK_PAGE_SIZE = 20;

    function renderBackInStockPage(container) {
        var bis = ShopandaBackInStockAdminUI;
        var state = { offset: 0, filters: { status: "", email: "" } };
        container.innerHTML = pageHeader('Back-in-stock sign-ups') +
            '<p class="admin-form-hint">Shoppers who asked to be emailed when a product is back. Filter by a whole email address to answer a data access request; Export CSV includes every matching sign-up.</p>' +
            '<div id="bis-filters"></div><div id="bis-msg" aria-live="polite"></div><div id="bis-grid"></div><div id="bis-pager"></div>';
        var filtersBox = document.getElementById("bis-filters");
        var msgBox = document.getElementById("bis-msg");
        var gridBox = document.getElementById("bis-grid");
        var pagerBox = document.getElementById("bis-pager");
        filtersBox.innerHTML = bis.filtersHTML(state.filters);
        var form = filtersBox.querySelector("[data-bis-filters]");
        form.addEventListener("submit", function (e) {
            e.preventDefault();
            state.filters = { status: form.elements.status.value, email: form.elements.email.value };
            state.offset = 0;
            load();
        });
        filtersBox.querySelector("[data-bis-export]").addEventListener("click", function () {
            msgBox.innerHTML = "";
            downloadBackInStockExport(bis.exportURL({ status: form.elements.status.value, email: form.elements.email.value }), msgBox);
        });

        function load() {
            gridBox.innerHTML = '<p>Loading…</p>';
            pagerBox.innerHTML = "";
            api(bis.listURL(state.filters, state.offset, BACK_IN_STOCK_PAGE_SIZE)).then(function (body) {
                if (body && body.error && body.error.code === "forbidden") {
                    gridBox.innerHTML = '<p role="alert">Your account does not have customer access.</p>';
                    return;
                }
                var rows = body && body.data && body.data.signups;
                if (!Array.isArray(rows)) {
                    gridBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Failed to load sign-ups.')) + '</p>';
                    return;
                }
                var page = bis.pageSlice(rows, BACK_IN_STOCK_PAGE_SIZE);
                if (page.rows.length === 0 && state.offset > 0) {
                    state.offset = Math.max(0, state.offset - BACK_IN_STOCK_PAGE_SIZE);
                    load();
                    return;
                }
                gridBox.innerHTML = bis.rowsHTML(page.rows, formatDateTime);
                pagerBox.innerHTML = bis.pagerHTML(state.offset, BACK_IN_STOCK_PAGE_SIZE, page.rows.length, page.hasNext);
                var buttons = pagerBox.querySelectorAll("[data-bis-page]");
                for (var i = 0; i < buttons.length; i++) {
                    buttons[i].addEventListener("click", function () {
                        var step = this.getAttribute("data-bis-page") === "next" ? BACK_IN_STOCK_PAGE_SIZE : -BACK_IN_STOCK_PAGE_SIZE;
                        state.offset = Math.max(0, state.offset + step);
                        load();
                    });
                }
            }).catch(function (err) {
                gridBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load sign-ups.')) + '</p>';
            });
        }
        load();
    }

    function downloadBackInStockExport(path, msgBox) {
        fetch(API_BASE + path, { headers: buildHeaders({}) }).then(function (res) {
            if (res.status === 401) {
                clearToken();
                setLoginMessage('Your session expired. Sign in again to continue.');
                navigateTo('/admin');
                return Promise.reject(new Error('unauthorized'));
            }
            if (!res.ok) {
                return res.json().then(function (body) {
                    throw new Error((body && body.error && body.error.message) || 'Export failed.');
                });
            }
            return res.blob();
        }).then(function (blob) {
            var link = document.createElement('a');
            link.href = URL.createObjectURL(blob);
            link.download = 'back-in-stock-signups.csv';
            link.click();
            URL.revokeObjectURL(link.href);
        }).catch(function (err) {
            if (err && err.message === 'unauthorized') {
                return;
            }
            msgBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Export failed.')) + '</p>';
        });
    }

    function renderCustomersGrid(container) {
        container.innerHTML = '<h2>Customers</h2><div id="customers-grid"></div>';

        var grid = document.getElementById("customers-grid");
        api("/admin/customers?offset=0&limit=50").then(function (body) {
            if (body && body.error && body.error.code === "forbidden") {
                grid.innerHTML = '<p role="alert">Your account does not have customer access.</p>';
                return;
            }

            var customersRaw = body && body.data && body.data.customers;
            if (!Array.isArray(customersRaw)) {
                grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Failed to load customers.')) + '</p>';
                return;
            }

            var customers = normalizeCustomers(customersRaw);
            var html = '<table class="admin-table admin-table-list"><thead><tr>' +
                '<th>Name</th><th>Email</th><th>Role</th><th>Status</th><th>Verified</th><th>Created</th>' +
                '</tr></thead><tbody>';

            if (customers.length === 0) {
                html += emptyStateCell(6, "No customers found.");
            } else {
                for (var i = 0; i < customers.length; i++) {
                    var customer = customers[i];
                    var fullName = ((customer.first_name || '') + ' ' + (customer.last_name || '')).trim();
                    html += '<tr>' +
                        '<td><a href="/admin/customers/' + esc(customer.id || '') + '" data-link>' + esc(fullName || customer.email || customer.id || '') + '</a></td>' +
                        '<td>' + esc(customer.email || '') + '</td>' +
                        '<td>' + esc(customer.role || '') + '</td>' +
                        '<td>' + statusBadge(customer.status || 'unknown') + '</td>' +
                        '<td>' + esc(customer.email_verified_at ? 'Verified' : 'Pending') + '</td>' +
                        '<td>' + esc(formatDate(customer.created_at)) + '</td>' +
                        '</tr>';
                }
            }

            html += '</tbody></table>';
            grid.innerHTML = html;
        }).catch(function (err) {
            grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load customers.')) + '</p>';
        });
    }

    function renderUsersRolesPage(container) {
        container.innerHTML = '' +
            '<h2>Users & Roles</h2>' +
            '<div class="settings-grid">' +
            '<section><h3>Admin Users</h3><div id="users-roles-users-grid"></div></section>' +
            '<section><h3>Role Capabilities</h3><div id="users-roles-roles-grid"></div></section>' +
            '</div>';

        var usersGrid = document.getElementById('users-roles-users-grid');
        var rolesGrid = document.getElementById('users-roles-roles-grid');
        var roleDefs = adminRoleDefinitions();
        var rolesHtml = '<table class="admin-table"><thead><tr><th>Role</th><th>Permissions</th></tr></thead><tbody>';

        for (var i = 0; i < roleDefs.length; i++) {
            var roleDef = roleDefs[i];
            rolesHtml += '<tr>' +
                '<td>' + esc(roleDef.label) + '</td>' +
                '<td>' + esc(roleDef.permissions.join(', ')) + '</td>' +
                '</tr>';
        }
        rolesHtml += '</tbody></table>';
        rolesGrid.innerHTML = rolesHtml;

        if (!usersRolesUI) {
            usersGrid.innerHTML = '<p role="alert">Failed to load users and roles.</p>';
            return;
        }
        usersRolesUI.loadAll(api).then(function (result) {
            if (result.error && result.error.code === 'forbidden') {
                usersGrid.innerHTML = '<p role="alert">Your account does not have settings access.</p>';
                return;
            }
            if (result.error) {
                usersGrid.innerHTML = '<p role="alert">' + esc(result.error.message || 'Failed to load users and roles.') + '</p>';
                return;
            }

            var adminUsers = result.users;

            var usersHtml = '<table class="admin-table admin-table-list"><thead><tr>' +
                '<th>Name</th><th>Email</th><th>Role</th><th>Status</th><th>Verified</th>' +
                '</tr></thead><tbody>';

            if (adminUsers.length === 0) {
                usersHtml += emptyStateCell(5, "No admin users found.");
            } else {
                for (var k = 0; k < adminUsers.length; k++) {
                    var user = adminUsers[k] || {};
                    var fullName = ((user.first_name || '') + ' ' + (user.last_name || '')).trim();
                    usersHtml += '<tr>' +
                        '<td>' + esc(fullName || user.email || user.id || '') + '</td>' +
                        '<td>' + esc(user.email || '') + '</td>' +
                        '<td>' + (usersRolesUI ? usersRolesUI.roleCellHTML(user) : esc(user.role || '')) + '</td>' +
                        '<td>' + statusBadge(user.status || 'unknown') + '</td>' +
                        '<td>' + esc(user.email_verified_at ? 'Verified' : 'Pending') + '</td>' +
                        '</tr>';
                }
            }

            usersHtml += '</tbody></table>';
            usersGrid.innerHTML = usersHtml;
            wireUsersRolesControls(container, usersGrid, adminUsers);
        }).catch(function (err) {
            usersGrid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load users and roles.')) + '</p>';
        });
    }

    // Users & Roles: role change incl. demotion to customer (PR-1997).
    var usersRolesUI = (typeof ShopandaAdminUsersUI !== "undefined") ? ShopandaAdminUsersUI : null;

    function wireUsersRolesControls(container, usersGrid, adminUsers) {
        if (!usersRolesUI) {
            return;
        }
        usersRolesUI.wire(usersGrid, adminUsers, {
            api: api,
            confirm: function (text) { return confirmAdmin(text, { confirmLabel: 'Remove admin access' }); },
            onDone: function () { renderUsersRolesPage(container); },
            onError: function (msg) {
                usersGrid.insertAdjacentHTML('afterbegin', '<p role="alert">' + esc(msg) + '</p>');
            }
        });
    }

    function downloadAuditExport(format) {
        var url = API_BASE + '/admin/audit/export?format=' + encodeURIComponent(format);
        var headers = buildHeaders({});
        fetch(url, { headers: headers }).then(function (res) {
            if (res.status === 401) {
                clearToken();
                setLoginMessage('Your session expired. Sign in again to continue.');
                navigateTo('/admin');
                return Promise.reject(new Error('unauthorized'));
            }
            if (!res.ok) {
                return res.json().then(function (body) {
                    throw new Error((body && body.error && body.error.message) || 'Audit export failed.');
                });
            }
            return res.blob();
        }).then(function (blob) {
            if (!blob) {
                return;
            }
            var link = document.createElement('a');
            link.href = URL.createObjectURL(blob);
            link.download = format === 'json' ? 'admin-audit-log.json' : 'admin-audit-log.csv';
            link.click();
            URL.revokeObjectURL(link.href);
        }).catch(function (err) {
            var grid = document.getElementById('audit-log-grid');
            if (grid) {
                grid.insertAdjacentHTML('beforebegin', '<p role="alert">' + esc(extractErrorMessage(err, 'Audit export failed.')) + '</p>');
            }
        });
    }

    function renderAuditLogPage(container) {
        container.innerHTML = '<h2>Audit Log</h2>' +
            '<p><button type="button" id="audit-export-csv">Download CSV</button> ' +
            '<button type="button" id="audit-export-json">Download JSON</button></p>' +
            '<div id="audit-log-grid"></div>';
        document.getElementById('audit-export-csv').addEventListener('click', function () {
            downloadAuditExport('csv');
        });
        document.getElementById('audit-export-json').addEventListener('click', function () {
            downloadAuditExport('json');
        });
        var grid = document.getElementById('audit-log-grid');
        api('/admin/audit?offset=0&limit=50').then(function (body) {
            if (body && body.error && body.error.code === 'forbidden') {
                grid.innerHTML = '<p role="alert">Your account does not have audit log access.</p>';
                return;
            }
            var entries = body && body.data && body.data.entries;
            if (!Array.isArray(entries)) {
                grid.innerHTML = '<p role="alert">Failed to load audit log.</p>';
                return;
            }
            if (entries.length === 0) {
                grid.innerHTML = '<p>No audit entries yet.</p>';
                return;
            }
            var html = '<table class="admin-table admin-table-list"><thead><tr>' +
                '<th>Time</th><th>Admin</th><th>Action</th><th>Resource</th><th>Scope</th><th>Result</th>' +
                '</tr></thead><tbody>';
            for (var i = 0; i < entries.length; i++) {
                var entry = entries[i];
                var scope = [entry.store_id, entry.language, entry.currency].filter(Boolean).join(' / ');
                var resource = (entry.resource_type || '') + (entry.resource_id ? (' #' + entry.resource_id) : '');
                html += '<tr>' +
                    '<td>' + esc(entry.created_at || '') + '</td>' +
                    '<td>' + esc(entry.admin_id || '') + '</td>' +
                    '<td>' + esc(entry.action || '') + '</td>' +
                    '<td>' + esc(resource) + '</td>' +
                    '<td>' + esc(scope || '—') + '</td>' +
                    '<td>' + esc(entry.result || '') + '</td>' +
                    '</tr>';
            }
            html += '</tbody></table>';
            grid.innerHTML = html;
        }).catch(function () {
            grid.innerHTML = '<p role="alert">Failed to load audit log.</p>';
        });
    }

    function renderReturnsGrid(container) {
        container.innerHTML = '<h2>Returns</h2><div id="returns-grid"></div>';
        var grid = document.getElementById('returns-grid');
        api('/admin/returns?offset=0&limit=50').then(function (body) {
            if (body && body.error && body.error.code === 'forbidden') {
                grid.innerHTML = '<p role="alert">Your account does not have orders access.</p>';
                return;
            }
            var returns = normalizeReturns(body && body.data && body.data.returns ? body.data.returns : []);
            var html = '<table class="admin-table admin-table-list"><thead><tr>' +
                '<th>ID</th><th>Order</th><th>Customer</th><th>Status</th><th>Total</th><th>Date</th><th>Action</th>' +
                '</tr></thead><tbody>';
            if (returns.length === 0) {
                html += emptyStateCell(7, "No returns found.");
            } else {
                for (var i = 0; i < returns.length; i++) {
                    var ret = returns[i];
                    html += '<tr>' +
                        '<td>' + esc(ret.id || '') + '</td>' +
                        '<td>' + esc(ret.order_id || '') + '</td>' +
                        '<td>' + esc(ret.customer_id || '') + '</td>' +
                        '<td>' + statusBadge(ret.status || '') + '</td>' +
                        '<td class="num">' + formatMoney(Number(ret.total_amount || 0), ret.currency) + '</td>' +
                        '<td>' + esc(formatDate(ret.created_at)) + '</td>' +
                        '<td><a href="/admin/sales/returns/' + esc(ret.id || '') + '" data-link>View</a></td>' +
                        '</tr>';
                }
            }
            html += '</tbody></table>';
            grid.innerHTML = html;
        }).catch(function () {
            grid.innerHTML = '<p role="alert">Failed to load returns.</p>';
        });
    }

    function renderReturnDetail(container, returnID) {
        container.innerHTML =
            '<p class="admin-back"><a href="/admin/sales/returns" data-link>Back to returns</a></p>' +
            '<h2>Return Detail</h2>' +
            '<div id="return-detail-msg"></div>' +
            '<div id="return-detail-body">Loading…</div>';

        var msg = document.getElementById('return-detail-msg');
        var bodyBox = document.getElementById('return-detail-body');

        function actionButton(label, path) {
            return '<button type="button" class="chip return-action" data-action="' + esc(path) + '">' + esc(label) + '</button>';
        }

        function load() {
            api('/admin/returns/' + encodeURIComponent(returnID)).then(function (res) {
                var ret = normalizeReturn(res && res.data && res.data.return);
                if (!ret) {
                    bodyBox.innerHTML = '<p role="alert">Return not found.</p>';
                    return;
                }

                var actions = '';
                if (ret.status === 'requested') {
                    actions = actionButton('Approve', 'approve') + ' ' + actionButton('Reject', 'reject');
                } else if (ret.status === 'approved') {
                    actions = actionButton('Mark received', 'receive');
                } else if (ret.status === 'received') {
                    actions = actionButton('Issue refund', 'refund');
                }

                var items = ret.items || [];
                var itemsHtml = '<table class="admin-table"><thead><tr><th>Product</th><th>SKU</th><th>Qty</th><th>Price</th><th>Refund</th><th>VAT</th></tr></thead><tbody>';
                if (items.length === 0) {
                    itemsHtml += emptyStateCell(6, "No items.");
                } else {
                    for (var j = 0; j < items.length; j++) {
                        var it = items[j];
                        itemsHtml += '<tr>' +
                            '<td>' + esc(it.name || '') + '</td>' +
                            '<td>' + esc(it.sku || '') + '</td>' +
                            '<td>' + esc(String(it.quantity || 0)) + '</td>' +
                            '<td>' + formatMoney(Number(it.unit_price || 0), it.currency || ret.currency) + '</td>' +
                            '<td>' + formatMoney(Number(it.refund_amount || 0), it.currency || ret.currency) + '</td>' +
                            '<td>' + formatMoney(Number(it.refund_tax_amount || 0), it.currency || ret.currency) + '</td>' +
                            '</tr>';
                    }
                }
                itemsHtml += '</tbody></table>';

                // Refund breakdown (PR-1926): goods net, their VAT, and the
                // shipping refunded when this return completes a full order return.
                var refundHtml = '<p><strong>Goods:</strong> ' + formatMoney(Number(ret.goods_amount || 0), ret.currency) + '</p>' +
                    '<p><strong>VAT:</strong> ' + formatMoney(Number(ret.goods_tax_amount || 0), ret.currency) + '</p>';
                if (Number(ret.shipping_amount || 0) > 0 || Number(ret.shipping_tax_amount || 0) > 0) {
                    refundHtml += '<p><strong>Shipping:</strong> ' + formatMoney(Number(ret.shipping_amount || 0), ret.currency) + '</p>' +
                        '<p><strong>Shipping VAT:</strong> ' + formatMoney(Number(ret.shipping_tax_amount || 0), ret.currency) + '</p>';
                }

                // Refund split (PR-1929): card part and store credit given
                // back, like the order payment. Shown once refunded.
                var splitHtml = '';
                if (ret.status === 'refunded') {
                    splitHtml = '<p><strong>Refunded to card:</strong> ' + formatMoney(Number(ret.card_refund_amount || 0), ret.currency) + '</p>' +
                        '<p><strong>Refunded as store credit:</strong> ' + formatMoney(Number(ret.store_credit_refund_amount || 0), ret.currency) + '</p>';
                }

                bodyBox.innerHTML =
                    '<article>' +
                    '<p><strong>Return ID:</strong> ' + esc(ret.id) + '</p>' +
                    '<p><strong>Order:</strong> <a href="/admin/orders/' + esc(ret.order_id || '') + '" data-link>' + esc(ret.order_id || '') + '</a></p>' +
                    '<p><strong>Status:</strong> ' + statusBadge(ret.status) + '</p>' +
                    '<p><strong>Reason:</strong> ' + esc(ret.reason || '') + '</p>' +
                    '<p><strong>Customer:</strong> ' + esc(ret.customer_id || '') + '</p>' +
                    '<p><strong>Date:</strong> ' + esc(ret.created_at || '') + '</p>' +
                    '<div class="checkout-actions">' + actions + '</div>' +
                    '<h3>Items</h3>' + itemsHtml +
                    refundHtml +
                    '<p><strong>Refund total:</strong> ' + formatMoney(Number(ret.total_amount || 0), ret.currency) + '</p>' +
                    splitHtml +
                    '</article>';

                var buttons = bodyBox.querySelectorAll('.return-action');
                for (var k = 0; k < buttons.length; k++) {
                    buttons[k].addEventListener('click', function () {
                        var action = this.getAttribute('data-action');
                        api('/admin/returns/' + encodeURIComponent(returnID) + '/' + action, { method: 'POST' }).then(function (updateResp) {
                            if (updateResp && updateResp.error) {
                                msg.innerHTML = '<p role="alert">' + esc(updateResp.error.message || 'Action failed.') + '</p>';
                                return;
                            }
                            msg.innerHTML = '<p>Return updated.</p>';
                            load();
                        }).catch(function () {
                            msg.innerHTML = '<p role="alert">Action failed.</p>';
                        });
                    });
                }
            }).catch(function () {
                bodyBox.innerHTML = '<p role="alert">Failed to load return.</p>';
            });
        }

        load();
    }

    function renderTransactionsGrid(container) {
        container.innerHTML =
            '<h2>Transactions</h2>' +
            '<div class="admin-toolbar"><label>Status Filter<select id="payments-status-filter">' +
            '<option value="">All</option>' +
            '<option value="pending">pending</option>' +
            '<option value="completed">completed</option>' +
            '<option value="refunded">refunded</option>' +
            '<option value="failed">failed</option>' +
            '</select></label></div>' +
            '<div id="payments-grid"></div>';

        var grid = document.getElementById('payments-grid');
        var filter = document.getElementById('payments-status-filter');

        function loadRows() {
            var query = '/admin/payments?offset=0&limit=50';
            if (filter.value) {
                query += '&status=' + encodeURIComponent(filter.value);
            }
            grid.innerHTML = '<p>Loading…</p>';
            api(query).then(function (body) {
                if (body && body.error && body.error.code === 'forbidden') {
                    grid.innerHTML = '<p role="alert">Your account does not have orders access.</p>';
                    return;
                }
                var payments = normalizePayments(body && body.data && body.data.payments ? body.data.payments : []);
                var html = '<table class="admin-table admin-table-list"><thead><tr>' +
                    '<th>ID</th><th>Order</th><th>Method</th><th>Status</th><th>Amount</th><th>Provider ref</th><th>Date</th><th>Action</th>' +
                    '</tr></thead><tbody>';
                if (payments.length === 0) {
                    html += emptyStateCell(8, "No transactions found.");
                } else {
                    for (var i = 0; i < payments.length; i++) {
                        var pay = payments[i];
                        html += '<tr>' +
                            '<td>' + esc(pay.id || '') + '</td>' +
                            '<td><a href="/admin/orders/' + esc(pay.order_id || '') + '" data-link>' + esc(pay.order_id || '') + '</a></td>' +
                            '<td>' + esc(pay.method || '') + '</td>' +
                            '<td>' + statusBadge(pay.status || '') + '</td>' +
                            '<td class="num">' + formatMoney(Number(pay.amount || 0), pay.currency) + '</td>' +
                            '<td>' + esc(pay.provider_ref || '—') + '</td>' +
                            '<td>' + esc(formatDate(pay.created_at)) + '</td>' +
                            '<td><a href="/admin/orders/' + esc(pay.order_id || '') + '" data-link>View order</a></td>' +
                            '</tr>';
                    }
                }
                html += '</tbody></table>';
                grid.innerHTML = html;
            }).catch(function () {
                grid.innerHTML = '<p role="alert">Failed to load transactions.</p>';
            });
        }

        filter.addEventListener('change', loadRows);
        loadRows();
    }

    function renderPromotionsGrid(container) {
        container.innerHTML = pageHeader('Promotions', '<a class="button" href="/admin/marketing/promotions/new" data-link id="new-promotion-btn">New Promotion</a>') + '<div id="promotions-grid"></div>' +
            '<p class="admin-form-hint">Date, day of the week and time of day conditions use the time zone of the cart\'s store. Set it under ' + adminScreenLink('/admin/settings/localization') + '.</p>';

        var grid = document.getElementById("promotions-grid");
        api("/admin/promotions?offset=0&limit=50").then(function (body) {
            if (body && body.error && body.error.code === "forbidden") {
                grid.innerHTML = '<p role="alert">Your account does not have products access.</p>';
                return;
            }

            var promotionsRaw = body && body.data && body.data.promotions;
            if (!Array.isArray(promotionsRaw)) {
                grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Failed to load promotions.')) + '</p>';
                return;
            }

            var html = '';
            html += '<table class="admin-table admin-table-list"><thead><tr>' +
                '<th>Name</th><th>Type</th><th>Discount</th><th>Status</th><th>Updated</th>' +
                '</tr></thead><tbody>';

            if (promotionsRaw.length === 0) {
                html += emptyStateCell(5, "No promotions found.");
            } else {
                for (var i = 0; i < promotionsRaw.length; i++) {
                    var promo = promotionsRaw[i];
                    var editHref = '/admin/marketing/promotions/' + encodeURIComponent(promo.id || '');
                    var discount = formatPromotionDiscountSummary(promo);
                    html += '<tr>' +
                        '<td><a href="' + editHref + '" data-link>' + esc(promo.name || promo.id || '') + '</a></td>' +
                        '<td>' + esc(promo.type || '') + '</td>' +
                        '<td>' + discount + '</td>' +
                        '<td>' + statusBadge(promo.active ? 'active' : 'inactive') + '</td>' +
                        '<td>' + esc(formatDate(promo.updated_at)) + '</td>' +
                        '</tr>';
                }
            }

            html += '</tbody></table>';
            grid.innerHTML = html;
        }).catch(function (err) {
            grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load promotions.')) + '</p>';
        });
    }

    function renderPromotionCreate(container) {
        renderPromotionForm(container, null);
    }

    function renderPromotionEdit(container, promotionID) {
        renderPromotionForm(container, promotionID);
    }

    function formatPromotionDiscountSummary(promo) {
        if (!promo) {
            return '';
        }
        if (promo.action_type === 'fixed') {
            return promo.currency ? esc(formatMoney(promo.action_amount || 0, promo.currency)) : esc(String(promo.action_amount || 0)) + ' (no currency: not applied)';
        }
        if (promo.action_type === 'tiered') {
            var tiers = promo.action_tiers || [];
            if (!Array.isArray(tiers) || tiers.length === 0) {
                return 'Tiered';
            }
            var maxPct = 0;
            for (var i = 0; i < tiers.length; i++) {
                maxPct = Math.max(maxPct, tiers[i].percentage || 0);
            }
            return 'Tiered up to ' + esc(String(maxPct)) + '%';
        }
        if (promo.action_type === 'buy_x_get_y') {
            return 'Buy ' + esc(String(promo.action_buy_qty || 0)) + ' get ' + esc(String(promo.action_get_qty || 0));
        }
        return esc(String(promo.action_percentage || 0)) + '%';
    }

    function detectPromotionTemplate(promotion) {
        if (!promotion) {
            return 'percentage_catalog';
        }
        if (promotion.rules_format === 'tree') {
            // Rules tree (PR-1981): the rules editor (PR-1981b) shows it,
            // unless the action is a plugin type the guided fields lack.
            return promotion.action_type ? 'rules' : 'advanced';
        }
        var type = promotion.type || 'catalog';
        var conditionType = promotion.condition_type || 'always';
        var actionType = promotion.action_type || 'percentage';
        if (actionType === 'tiered') {
            return 'tiered';
        }
        if (actionType === 'buy_x_get_y') {
            return 'bogo';
        }
        if (type === 'cart' && actionType === 'fixed') {
            return 'fixed_cart';
        }
        if (type === 'cart') {
            return 'percentage_cart';
        }
        if (conditionType === 'min_quantity') {
            return 'min_qty_percentage';
        }
        return 'percentage_catalog';
    }

    function defaultPromotionTiers() {
        return [
            { min_qty: 2, percentage: 5 },
            { min_qty: 5, percentage: 15 }
        ];
    }

    function renderPromotionTierRows(tiers) {
        var rows = Array.isArray(tiers) && tiers.length > 0 ? tiers : defaultPromotionTiers();
        var html = '<table class="admin-table promotion-tiers-table"><thead><tr><th>Min quantity</th><th>Discount %</th><th></th></tr></thead><tbody>';
        for (var i = 0; i < rows.length; i++) {
            html += renderPromotionTierRow(rows[i], i);
        }
        html += '</tbody></table>';
        return html;
    }

    function renderPromotionTierRow(tier, index) {
        return '<tr data-tier-index="' + index + '">' +
            '<td><input type="number" min="1" step="1" data-tier-field="min_qty" value="' + esc(String(tier.min_qty || 1)) + '"></td>' +
            '<td><input type="number" min="1" max="100" step="1" data-tier-field="percentage" value="' + esc(String(tier.percentage || 1)) + '"></td>' +
            '<td><button type="button" class="secondary promotion-remove-tier" data-tier-index="' + index + '">Remove</button></td>' +
            '</tr>';
    }

    function readPromotionTiersFromEditor(root) {
        var rows = root.querySelectorAll('tbody tr[data-tier-index]');
        var tiers = [];
        for (var i = 0; i < rows.length; i++) {
            var row = rows[i];
            var minQty = parseInt(row.querySelector('[data-tier-field="min_qty"]').value, 10);
            var percentage = parseInt(row.querySelector('[data-tier-field="percentage"]').value, 10);
            tiers.push({
                min_qty: Number.isFinite(minQty) ? minQty : 0,
                percentage: Number.isFinite(percentage) ? percentage : 0
            });
        }
        return tiers;
    }

    function buildPromotionConditionsJSON(promoType, conditionType, conditionValue, currency) {
        if (conditionType === 'min_quantity') {
            return { type: 'min_quantity', value: conditionValue || 0 };
        }
        if (conditionType === 'min_cart_total') {
            return { type: 'min_cart_total', value: conditionValue || 0, currency: currency || '' };
        }
        return { type: 'always' };
    }

    function buildPromotionActionsJSON(actionType, fields) {
        if (actionType === 'fixed') {
            return { type: 'fixed', amount: fields.action_amount || 0, currency: fields.currency || '' };
        }
        if (actionType === 'tiered') {
            return { type: 'tiered', tiers: fields.action_tiers || [] };
        }
        if (actionType === 'buy_x_get_y') {
            return { type: 'buy_x_get_y', buy_qty: fields.action_buy_qty || 0, get_qty: fields.action_get_qty || 0 };
        }
        return { type: 'percentage', percentage: fields.action_percentage || 0 };
    }

    function readPromotionCurrency(form) {
        return form.elements.currency ? String(form.elements.currency.value || '').trim().toUpperCase() : '';
    }

    function syncPromotionAdvancedJSON(form) {
        if (!form.elements.conditions_json || !form.elements.actions_json) {
            return;
        }
        var promoType = form.elements.type.value;
        var conditionType = form.elements.condition_type.value;
        var conditionValue = parseInt(form.elements.condition_value.value, 10) || 0;
        var currency = readPromotionCurrency(form);
        var actionType = form.elements.action_type.value;
        var tiersEditor = document.getElementById('promotion-tiers-editor');
        var tiers = tiersEditor ? readPromotionTiersFromEditor(tiersEditor) : [];
        form.elements.conditions_json.value = JSON.stringify(
            buildPromotionConditionsJSON(promoType, conditionType, conditionValue, currency),
            null,
            2
        );
        form.elements.actions_json.value = JSON.stringify(
            buildPromotionActionsJSON(actionType, {
                action_amount: parseInt(form.elements.action_amount.value, 10) || 0,
                currency: currency,
                action_percentage: parseInt(form.elements.action_percentage.value, 10) || 0,
                action_tiers: tiers,
                action_buy_qty: parseInt(form.elements.action_buy_qty.value, 10) || 0,
                action_get_qty: parseInt(form.elements.action_get_qty.value, 10) || 0
            }),
            null,
            2
        );
    }

    function applyPromotionTemplate(form, template) {
        // A guided template replaces a rules tree (PR-1981).
        delete form.dataset.keepRulesJson;
        var typeEl = form.elements.type;
        var conditionEl = form.elements.condition_type;
        var actionEl = form.elements.action_type;
        if (template === 'percentage_cart') {
            typeEl.value = 'cart';
            conditionEl.value = 'min_cart_total';
            actionEl.value = 'percentage';
            form.elements.condition_value.value = '5000';
            form.elements.action_percentage.value = '10';
        } else if (template === 'fixed_cart') {
            typeEl.value = 'cart';
            conditionEl.value = 'min_cart_total';
            actionEl.value = 'fixed';
            form.elements.condition_value.value = '5000';
            form.elements.action_amount.value = '500';
        } else if (template === 'min_qty_percentage') {
            typeEl.value = 'catalog';
            conditionEl.value = 'min_quantity';
            actionEl.value = 'percentage';
            form.elements.condition_value.value = '2';
            form.elements.action_percentage.value = '10';
        } else if (template === 'tiered') {
            typeEl.value = 'catalog';
            conditionEl.value = 'always';
            actionEl.value = 'tiered';
        } else if (template === 'bogo') {
            typeEl.value = 'catalog';
            conditionEl.value = 'always';
            actionEl.value = 'buy_x_get_y';
            form.elements.action_buy_qty.value = '2';
            form.elements.action_get_qty.value = '1';
        } else {
            typeEl.value = 'catalog';
            conditionEl.value = 'always';
            actionEl.value = 'percentage';
            form.elements.action_percentage.value = '10';
        }
        updatePromotionFormSections(form);
    }

    function updatePromotionFormSections(form) {
        var guidedPanel = document.getElementById('promotion-guided-panel');
        var advancedPanel = document.getElementById('promotion-advanced-panel');
        var template = form.elements.promotion_template ? form.elements.promotion_template.value : 'percentage_catalog';
        var isAdvanced = template === 'advanced';
        var isRules = template === 'rules';
        var rulesPanel = document.getElementById('promotion-rules-panel');
        var conditionFieldset = document.getElementById('promotion-condition-fieldset');
        if (rulesPanel) {
            rulesPanel.hidden = !isRules;
        }
        if (conditionFieldset) {
            conditionFieldset.style.display = isRules ? 'none' : '';
        }
        if (guidedPanel) {
            guidedPanel.style.display = isAdvanced ? 'none' : '';
        }
        if (advancedPanel) {
            advancedPanel.style.display = isAdvanced ? '' : 'none';
        }
        if (isAdvanced) {
            if (form.dataset.keepRulesJson !== '1') {
                syncPromotionAdvancedJSON(form);
            }
            return;
        }

        var promoType = form.elements.type.value;
        var conditionType = form.elements.condition_type.value;
        var actionType = form.elements.action_type.value;
        var conditionValueWrap = document.getElementById('promotion-condition-value-wrap');
        var currencyWrap = document.getElementById('promotion-currency-wrap');
        var percentageWrap = document.getElementById('promotion-percentage-wrap');
        var fixedWrap = document.getElementById('promotion-fixed-wrap');
        var tieredWrap = document.getElementById('promotion-tiered-wrap');
        var bogoWrap = document.getElementById('promotion-bogo-wrap');
        var minQtyOption = form.elements.condition_type.querySelector('option[value="min_quantity"]');
        var minCartOption = form.elements.condition_type.querySelector('option[value="min_cart_total"]');

        if (minQtyOption) {
            minQtyOption.disabled = promoType !== 'catalog';
        }
        if (minCartOption) {
            minCartOption.disabled = promoType !== 'cart';
        }
        if (promoType === 'catalog' && conditionType === 'min_cart_total') {
            form.elements.condition_type.value = 'always';
            conditionType = 'always';
        }
        if (promoType === 'cart' && conditionType === 'min_quantity') {
            form.elements.condition_type.value = 'min_cart_total';
            conditionType = 'min_cart_total';
        }
        if (promoType === 'cart' && conditionType === 'always') {
            form.elements.condition_type.value = 'min_cart_total';
            conditionType = 'min_cart_total';
        }

        if (conditionValueWrap) {
            conditionValueWrap.style.display = (conditionType === 'min_quantity' || conditionType === 'min_cart_total') ? '' : 'none';
        }
        if (currencyWrap) {
            currencyWrap.style.display = ((!isRules && conditionType === 'min_cart_total') || actionType === 'fixed') ? '' : 'none';
        }
        if (percentageWrap) {
            percentageWrap.style.display = actionType === 'percentage' ? '' : 'none';
        }
        if (fixedWrap) {
            fixedWrap.style.display = actionType === 'fixed' ? '' : 'none';
        }
        if (tieredWrap) {
            tieredWrap.style.display = actionType === 'tiered' ? '' : 'none';
        }
        if (bogoWrap) {
            bogoWrap.style.display = actionType === 'buy_x_get_y' ? '' : 'none';
        }

        if (promoType === 'cart' && (actionType === 'tiered' || actionType === 'buy_x_get_y')) {
            form.elements.action_type.value = 'percentage';
            if (percentageWrap) {
                percentageWrap.style.display = '';
            }
            if (tieredWrap) {
                tieredWrap.style.display = 'none';
            }
            if (bogoWrap) {
                bogoWrap.style.display = 'none';
            }
        }
        if (promoType === 'catalog' && actionType === 'fixed') {
            form.elements.action_type.value = 'percentage';
            if (percentageWrap) {
                percentageWrap.style.display = '';
            }
            if (fixedWrap) {
                fixedWrap.style.display = 'none';
            }
        }
    }

    function bindPromotionTiersEditor(form) {
        var editor = document.getElementById('promotion-tiers-editor');
        var addBtn = document.getElementById('promotion-add-tier');
        if (!editor || !addBtn) {
            return;
        }
        addBtn.addEventListener('click', function () {
            var tbody = editor.querySelector('tbody');
            var index = tbody.querySelectorAll('tr[data-tier-index]').length;
            tbody.insertAdjacentHTML('beforeend', renderPromotionTierRow({ min_qty: index > 0 ? index + 1 : 2, percentage: 10 }, index));
            bindPromotionTierRemoveButtons(editor);
        });
        bindPromotionTierRemoveButtons(editor);
    }

    function bindPromotionTierRemoveButtons(editor) {
        var buttons = editor.querySelectorAll('.promotion-remove-tier');
        for (var i = 0; i < buttons.length; i++) {
            buttons[i].onclick = function () {
                var row = this.closest('tr[data-tier-index]');
                var tbody = editor.querySelector('tbody');
                if (!row || !tbody || tbody.querySelectorAll('tr[data-tier-index]').length <= 1) {
                    return;
                }
                row.remove();
            };
        }
    }

    function setupPromotionFormInteractions(form, promotion) {
        var template = detectPromotionTemplate(promotion);
        if (promotion && promotion.rules_format === 'tree') {
            // Keep the stored tree JSON in the Advanced JSON fields (PR-1981).
            form.dataset.keepRulesJson = '1';
        }
        if (form.elements.promotion_template) {
            form.elements.promotion_template.value = template;
        }
        updatePromotionFormSections(form);
        bindPromotionTiersEditor(form);

        form.elements.promotion_template.addEventListener('change', function () {
            var picked = form.elements.promotion_template.value;
            if (picked !== 'advanced' && picked !== 'rules') {
                applyPromotionTemplate(form, form.elements.promotion_template.value);
            } else {
                updatePromotionFormSections(form);
            }
        });
        form.elements.type.addEventListener('change', function () {
            updatePromotionFormSections(form);
        });
        form.elements.condition_type.addEventListener('change', function () {
            updatePromotionFormSections(form);
        });
        form.elements.action_type.addEventListener('change', function () {
            updatePromotionFormSections(form);
        });

        var syncBtn = document.getElementById('promotion-sync-json-btn');
        if (syncBtn) {
            syncBtn.addEventListener('click', function () {
                syncPromotionAdvancedJSON(form);
            });
        }
        bindPromotionRulesEditor(form, promotion);
    }

    function parsePromotionAdvancedPayload(form) {
        var promoType = form.elements.type.value;
        var conditions;
        var actions;
        try {
            conditions = JSON.parse(form.elements.conditions_json.value || '{}');
            actions = JSON.parse(form.elements.actions_json.value || '{}');
        } catch (err) {
            return { error: 'Conditions and actions must be valid JSON.' };
        }
        if (!conditions || !conditions.type || !actions || !actions.type) {
            return { error: 'Conditions and actions JSON must include a type field.' };
        }
        var payload = {
            name: form.elements.name.value,
            type: promoType,
            priority: parseInt(form.elements.priority.value, 10) || 0,
            active: form.elements.active.checked,
            coupon_bound: form.elements.coupon_bound.checked,
            rules_mode: 'advanced',
            conditions: conditions,
            actions: actions
        };
        // PR-2212: local time in the shop time zone; the server converts it.
        if (form.elements.start_at.value) {
            payload.start_at = String(form.elements.start_at.value).trim();
        }
        if (form.elements.end_at.value) {
            payload.end_at = String(form.elements.end_at.value).trim();
        }
        return { payload: payload };
    }

    function buildPromotionGuidedPayload(form) {
        var tiersEditor = document.getElementById('promotion-tiers-editor');
        var payload = {
            name: form.elements.name.value,
            type: form.elements.type.value,
            priority: parseInt(form.elements.priority.value, 10) || 0,
            condition_type: form.elements.condition_type.value,
            condition_value: parseInt(form.elements.condition_value.value, 10) || 0,
            action_type: form.elements.action_type.value,
            action_percentage: parseInt(form.elements.action_percentage.value, 10) || 0,
            action_amount: parseInt(form.elements.action_amount.value, 10) || 0,
            currency: readPromotionCurrency(form),
            active: form.elements.active.checked,
            coupon_bound: form.elements.coupon_bound.checked
        };
        if (payload.action_type === 'tiered') {
            payload.action_tiers = tiersEditor ? readPromotionTiersFromEditor(tiersEditor) : [];
        }
        if (payload.action_type === 'buy_x_get_y') {
            payload.action_buy_qty = parseInt(form.elements.action_buy_qty.value, 10) || 0;
            payload.action_get_qty = parseInt(form.elements.action_get_qty.value, 10) || 0;
        }
        // PR-2212: local time in the shop time zone; the server converts it.
        if (form.elements.start_at.value) {
            payload.start_at = String(form.elements.start_at.value).trim();
        }
        if (form.elements.end_at.value) {
            payload.end_at = String(form.elements.end_at.value).trim();
        }
        return payload;
    }

    // PR-2212: start/end as the server shows them in the shop time zone.
    // Older responses without *_local fall back to the UTC value.
    function promotionLocalTime(promotion, key) {
        if (!promotion) {
            return '';
        }
        if (promotion[key + '_local']) {
            return String(promotion[key + '_local']);
        }
        return promotion[key] ? String(promotion[key]).substring(0, 16) : '';
    }

    function renderPromotionFormFields(promotion) {
        var type = promotion ? (promotion.type || 'catalog') : 'catalog';
        var conditionType = promotion ? (promotion.condition_type || 'always') : 'always';
        var actionType = promotion ? (promotion.action_type || 'percentage') : 'percentage';
        var isActive = promotion ? !!promotion.active : true;
        var couponBound = promotion ? !!promotion.coupon_bound : false;
        var template = detectPromotionTemplate(promotion);
        var tiers = promotion && Array.isArray(promotion.action_tiers) && promotion.action_tiers.length > 0
            ? promotion.action_tiers
            : defaultPromotionTiers();
        var conditionsJSON = promotion && promotion.conditions
            ? JSON.stringify(promotion.conditions, null, 2)
            : JSON.stringify(buildPromotionConditionsJSON(type, conditionType, promotion ? promotion.condition_value : 0, promotion ? promotion.currency : ''), null, 2);
        var actionsJSON = promotion && promotion.actions
            ? JSON.stringify(promotion.actions, null, 2)
            : JSON.stringify(buildPromotionActionsJSON(actionType, {
                action_amount: promotion ? promotion.action_amount : 0,
                currency: promotion ? promotion.currency : '',
                action_percentage: promotion ? promotion.action_percentage : 10,
                action_tiers: tiers,
                action_buy_qty: promotion ? promotion.action_buy_qty : 2,
                action_get_qty: promotion ? promotion.action_get_qty : 1
            }), null, 2);
        return '' +
            '<label>Template<select name="promotion_template">' +
            '<option value="percentage_catalog"' + (template === 'percentage_catalog' ? ' selected' : '') + '>Catalog — percentage off</option>' +
            '<option value="min_qty_percentage"' + (template === 'min_qty_percentage' ? ' selected' : '') + '>Catalog — min quantity + percentage</option>' +
            '<option value="tiered"' + (template === 'tiered' ? ' selected' : '') + '>Catalog — tiered quantity discount</option>' +
            '<option value="bogo"' + (template === 'bogo' ? ' selected' : '') + '>Catalog — buy X get Y</option>' +
            '<option value="percentage_cart"' + (template === 'percentage_cart' ? ' selected' : '') + '>Cart — percentage off order</option>' +
            '<option value="fixed_cart"' + (template === 'fixed_cart' ? ' selected' : '') + '>Cart — fixed amount off order</option>' +
            '<option value="rules"' + (template === 'rules' ? ' selected' : '') + '>Rules editor (any conditions)</option>' +
            '<option value="advanced"' + (template === 'advanced' ? ' selected' : '') + '>Advanced JSON</option>' +
            '</select></label>' +
            '<div id="promotion-guided-panel">' +
            '<label>Name<input name="name" value="' + esc(promotion ? (promotion.name || '') : '') + '" required></label>' +
            '<label>Type<select name="type">' +
            '<option value="catalog"' + (type === 'catalog' ? ' selected' : '') + '>Catalog (line item)</option>' +
            '<option value="cart"' + (type === 'cart' ? ' selected' : '') + '>Cart (order total)</option>' +
            '</select></label>' +
            '<label>Priority<input name="priority" type="number" value="' + esc(promotion ? String(promotion.priority || 0) : '0') + '"></label>' +
            '<fieldset id="promotion-condition-fieldset"><legend>Condition</legend>' +
            '<label>When<select name="condition_type">' +
            '<option value="always"' + (conditionType === 'always' ? ' selected' : '') + '>Always</option>' +
            '<option value="min_quantity"' + (conditionType === 'min_quantity' ? ' selected' : '') + '>Minimum line quantity (catalog)</option>' +
            '<option value="min_cart_total"' + (conditionType === 'min_cart_total' ? ' selected' : '') + '>Minimum cart total (cart)</option>' +
            '</select></label>' +
            '<div id="promotion-condition-value-wrap">' +
            '<label>Threshold<input name="condition_value" type="number" min="0" value="' + esc(promotion ? String(promotion.condition_value || 0) : '0') + '"></label>' +
            '<p class="hint">For min_cart_total use minor currency units (e.g. 5000 = $50.00).</p>' +
            '</div></fieldset>' +
            '<div id="promotion-currency-wrap">' +
            '<label>Currency<input name="currency" maxlength="3" placeholder="EUR" value="' + esc(promotion ? String(promotion.currency || '') : '') + '"></label>' +
            '<p class="hint">Required for a fixed amount or a minimum cart total. The promotion applies only to carts in this currency.</p>' +
            '</div>' +
            '<fieldset><legend>Discount</legend>' +
            '<label>Discount type<select name="action_type">' +
            '<option value="percentage"' + (actionType === 'percentage' ? ' selected' : '') + '>Percentage</option>' +
            '<option value="fixed"' + (actionType === 'fixed' ? ' selected' : '') + '>Fixed amount</option>' +
            '<option value="tiered"' + (actionType === 'tiered' ? ' selected' : '') + '>Tiered by quantity</option>' +
            '<option value="buy_x_get_y"' + (actionType === 'buy_x_get_y' ? ' selected' : '') + '>Buy X get Y free</option>' +
            '</select></label>' +
            '<div id="promotion-percentage-wrap">' +
            '<label>Percentage<input name="action_percentage" type="number" min="1" max="100" value="' + esc(promotion ? String(promotion.action_percentage || 10) : '10') + '"></label>' +
            '</div>' +
            '<div id="promotion-fixed-wrap">' +
            '<label>Fixed amount, smallest currency unit (1999 = 19.99)<input name="action_amount" type="number" min="0" value="' + esc(promotion ? String(promotion.action_amount || 0) : '0') + '"></label>' +
            '</div>' +
            '<div id="promotion-tiered-wrap">' +
            '<p class="hint">Tiers must have strictly increasing minimum quantities.</p>' +
            '<div id="promotion-tiers-editor">' + renderPromotionTierRows(tiers) + '</div>' +
            '<button type="button" class="secondary" id="promotion-add-tier">Add tier</button>' +
            '</div>' +
            '<div id="promotion-bogo-wrap">' +
            '<label>Buy quantity<input name="action_buy_qty" type="number" min="1" value="' + esc(promotion ? String(promotion.action_buy_qty || 2) : '2') + '"></label>' +
            '<label>Get free quantity<input name="action_get_qty" type="number" min="1" value="' + esc(promotion ? String(promotion.action_get_qty || 1) : '1') + '"></label>' +
            '</div></fieldset>' +
            '</div>' +
            renderPromotionRulesPanel() +
            '<div id="promotion-advanced-panel">' +
            '<p class="hint">Edit raw conditions/actions JSON. Use for unsupported rule shapes or power-user workflows.</p>' +
            '<label>Conditions<textarea name="conditions_json" rows="6">' + esc(conditionsJSON) + '</textarea></label>' +
            '<label>Actions<textarea name="actions_json" rows="8">' + esc(actionsJSON) + '</textarea></label>' +
            '<button type="button" class="secondary" id="promotion-sync-json-btn">Sync from guided fields</button>' +
            '</div>' +
            '<label>Start at<input name="start_at" value="' + esc(promotionLocalTime(promotion, 'start_at')) + '" placeholder="2026-01-01T00:00"></label>' +
            '<label>End at<input name="end_at" value="' + esc(promotionLocalTime(promotion, 'end_at')) + '" placeholder="2026-12-31T23:59"></label>' +
            '<small class="admin-form-hint">Start and end are in the shop time zone' + (promotion && promotion.time_zone ? ' (' + esc(promotion.time_zone) + ')' : '') + ', set under ' + adminScreenLink('/admin/settings/localization') + '.</small>' +
            '<label><input type="checkbox" name="active"' + (isActive ? ' checked' : '') + '> Active</label>' +
            '<label><input type="checkbox" name="coupon_bound"' + (couponBound ? ' checked' : '') + '> Requires coupon code</label>' +
            '<div style="margin-top:1rem"><button type="submit">Save</button>' +
            (promotion ? ' <button type="button" id="delete-promotion-btn" class="admin-button-danger">Delete</button>' : '') +
            '</div>';
    }

    // ── Promotion rules editor (PR-1981b) ─────────────────────────────────
    // The "Rules editor" template edits the conditions tree and the
    // discount's apply_to filter with ShopandaPromoRules
    // (promotion_rules_editor.js). The discount fields stay the guided ones.

    function renderPromotionRulesPanel() {
        return '<div id="promotion-rules-panel" hidden>' +
            '<fieldset><legend>Conditions</legend>' +
            '<p class="hint">A product condition is true when at least one cart line matches. Use “Cart lines matching…” when several conditions must hold for the same line, or to count lines or items. Dates and times are in the time zone of the cart’s store (' + adminScreenLink('/admin/settings/localization') + '). Product attributes are listed when marked “Use in promotion rules” (' + adminScreenLink('/admin/catalog/attributes') + ').</p>' +
            '<div id="promotion-rules-conditions" class="promo-rules-editor"></div>' +
            '</fieldset>' +
            '<fieldset><legend>Lines that get the discount</legend>' +
            '<label><input type="checkbox" name="rules_apply_to_enabled"> Only cart lines matching these conditions</label>' +
            '<p class="hint">Catalog promotion: only these lines are discounted. Cart promotion: the discount is taken from these lines’ value.</p>' +
            '<div id="promotion-rules-apply-to" class="promo-rules-editor" hidden></div>' +
            '</fieldset>' +
            '</div>';
    }

    function flattenPromotionCategoryOptions(nodes, depth, out) {
        for (var i = 0; i < (nodes || []).length; i++) {
            var node = nodes[i];
            out.push({ value: node.id, label: new Array(depth + 1).join('— ') + (node.name || node.id) });
            flattenPromotionCategoryOptions(node.children, depth + 1, out);
        }
        return out;
    }

    function loadPromotionRuleContext() {
        function soft(path) {
            return api(path).then(function (body) {
                return body && body.data ? body.data : null;
            }).catch(function () {
                return null;
            });
        }
        return Promise.all([
            api('/admin/promotions/rule-types'),
            soft('/admin/categories'),
            soft('/admin/stores'),
            soft('/admin/attributes'),
            // Shop first day of the week for the weekday boxes (PR-2216).
            soft('/admin/regional')
        ]).then(function (res) {
            var types = res[0] && res[0].data;
            if (!types || !Array.isArray(types.condition_types)) {
                return { error: extractErrorMessage(res[0], 'Failed to load condition types.') };
            }
            var stores = (res[2] && res[2].stores) || [];
            var attrs = (res[3] && res[3].attributes) || [];
            var lookups = {
                categories: flattenPromotionCategoryOptions(res[1] && res[1].categories, 0, []),
                stores: stores.map(function (st) { return { value: st.Code || st.code, label: (st.Name || st.name || '') + ' (' + (st.Code || st.code) + ')' }; }),
                attributes: attrs.filter(function (a) { return a.use_in_promo_rules; }).map(function (a) {
                    return { value: a.code, label: (a.label || a.code) + ' (' + a.code + ')' };
                })
            };
            return {
                types: types.condition_types,
                operators: types.operators || [],
                lookups: lookups,
                defaultCurrency: stores.length ? (stores[0].Currency || stores[0].currency || '') : '',
                firstDayOfWeek: (res[4] && res[4].first_day_of_week) || ''
            };
        }).catch(function (err) {
            return { error: extractErrorMessage(err, 'Failed to load condition types.') };
        });
    }

    // Product conditions store ids; names come from one product read each
    // (PR-2112b). Ids without an answer stay shown as the id.
    var PROMOTION_PRODUCT_LABEL_LOOKUPS = 50;

    function resolvePromotionProductLabels(form) {
        var state = form.promotionRules;
        if (!state || !state.editors || !state.ruleCtx) {
            return;
        }
        var labels = state.productLabels;
        var ids = ShopandaPromoRules.productIDs([state.conditions, state.applyTo], state.ruleCtx).filter(function (id) {
            return !labels[id];
        }).slice(0, PROMOTION_PRODUCT_LABEL_LOOKUPS);
        if (!ids.length) {
            return;
        }
        Promise.all(ids.map(function (id) {
            return api('/admin/products/' + encodeURIComponent(id)).then(function (body) {
                var p = body && body.data && body.data.product;
                if (p && (p.Name || p.name)) {
                    labels[id] = p.Name || p.name;
                }
            }).catch(function () {});
        })).then(function () {
            state.editors.conditions.refresh();
            state.editors.applyTo.refresh();
        });
    }

    function setPromotionRulesState(form, loaded) {
        var state = form.promotionRules;
        if (!state) {
            return;
        }
        state.conditions = loaded.conditions;
        state.applyTo = loaded.applyTo;
        if (form.elements.rules_apply_to_enabled) {
            form.elements.rules_apply_to_enabled.checked = !!loaded.applyTo;
        }
        var applyEl = document.getElementById('promotion-rules-apply-to');
        if (applyEl) {
            applyEl.hidden = !loaded.applyTo;
        }
        if (state.editors) {
            state.editors.conditions.setTree(loaded.conditions);
            state.editors.applyTo.setTree(loaded.applyTo || ShopandaPromoRules.emptyGroup());
            resolvePromotionProductLabels(form);
        }
    }

    function readPromotionRulesFromAdvanced(form) {
        try {
            return ShopandaPromoRules.fromStored(
                JSON.parse(form.elements.conditions_json.value || '{}'),
                JSON.parse(form.elements.actions_json.value || '{}')
            );
        } catch (err) {
            return null;
        }
    }

    function promotionRulesJSON(form, guided) {
        var state = form.promotionRules;
        var applyTo = form.elements.rules_apply_to_enabled && form.elements.rules_apply_to_enabled.checked ? state.applyTo : null;
        return {
            conditions: state.conditions || ShopandaPromoRules.emptyGroup(),
            actions: ShopandaPromoRules.actionsWithApplyTo(buildPromotionActionsJSON(guided.action_type, guided), applyTo)
        };
    }

    function buildPromotionRulesPayload(form) {
        if (!form.promotionRules) {
            return { error: 'The rules editor is not available.' };
        }
        var guided = buildPromotionGuidedPayload(form);
        var rules = promotionRulesJSON(form, guided);
        var payload = {
            name: guided.name,
            type: guided.type,
            priority: guided.priority,
            active: guided.active,
            coupon_bound: guided.coupon_bound,
            rules_mode: 'advanced',
            conditions: rules.conditions,
            actions: rules.actions
        };
        if (guided.start_at) {
            payload.start_at = guided.start_at;
        }
        if (guided.end_at) {
            payload.end_at = guided.end_at;
        }
        return { payload: payload };
    }

    function bindPromotionRulesEditor(form, promotion) {
        var panel = document.getElementById('promotion-rules-panel');
        if (!panel || typeof ShopandaPromoRules === 'undefined') {
            return;
        }
        var rules = ShopandaPromoRules;
        var initial = promotion ? rules.fromStored(promotion.conditions, promotion.actions) : rules.fromGuided('always', 0, '');
        var state = { conditions: initial.conditions, applyTo: initial.applyTo, editors: null };
        form.promotionRules = state;
        var applyBox = form.elements.rules_apply_to_enabled;
        var condEl = document.getElementById('promotion-rules-conditions');
        var applyEl = document.getElementById('promotion-rules-apply-to');
        applyBox.checked = !!state.applyTo;
        applyEl.hidden = !applyBox.checked;
        applyBox.addEventListener('change', function () {
            applyEl.hidden = !applyBox.checked;
        });
        if (form.elements.promotion_template.value === 'rules') {
            form.dataset.keepRulesJson = '1';
        }

        condEl.innerHTML = '<p>Loading conditions…</p>';
        loadPromotionRuleContext().then(function (ctx) {
            if (ctx.error) {
                condEl.innerHTML = '<p role="alert">' + esc(ctx.error) + '</p>';
                return;
            }
            function currency() {
                return readPromotionCurrency(form) || ctx.defaultCurrency;
            }
            state.productLabels = state.productLabels || {};
            state.ruleCtx = { types: ctx.types };
            function editorCtx(extra) {
                return {
                    types: ctx.types,
                    operators: ctx.operators,
                    lookups: ctx.lookups,
                    firstDayOfWeek: ctx.firstDayOfWeek,
                    allowLines: extra.allowLines,
                    rootLabel: extra.rootLabel,
                    productLabels: state.productLabels,
                    createProductSearch: function (onChange) {
                        return ShopandaProductRelationsSection.createSearch({ api: api, onChange: onChange });
                    }
                };
            }
            state.editors = {
                conditions: ShopandaPromoRules.mount(condEl, state.conditions, {
                    ctx: editorCtx({ allowLines: true, rootLabel: 'Apply when' }),
                    defaultCurrency: currency,
                    onChange: function (tree) { state.conditions = tree; }
                }),
                applyTo: ShopandaPromoRules.mount(applyEl, state.applyTo || rules.emptyGroup(), {
                    ctx: editorCtx({ allowLines: false, rootLabel: 'Discount lines where' }),
                    defaultCurrency: currency,
                    onChange: function (tree) { state.applyTo = tree; }
                })
            };
            state.applyTo = state.editors.applyTo.getTree();
            if (!applyBox.checked) {
                applyEl.hidden = true;
            }
            resolvePromotionProductLabels(form);
        });

        var previous = form.elements.promotion_template.value;
        form.elements.promotion_template.addEventListener('change', function () {
            var next = form.elements.promotion_template.value;
            if (next === 'rules' && previous !== 'rules') {
                var loaded = previous === 'advanced'
                    ? readPromotionRulesFromAdvanced(form)
                    : rules.fromGuided(form.elements.condition_type.value, form.elements.condition_value.value, readPromotionCurrency(form));
                if (loaded) {
                    setPromotionRulesState(form, loaded);
                }
            }
            if (next === 'advanced' && previous === 'rules') {
                var json = promotionRulesJSON(form, buildPromotionGuidedPayload(form));
                form.elements.conditions_json.value = JSON.stringify(json.conditions, null, 2);
                form.elements.actions_json.value = JSON.stringify(json.actions, null, 2);
            }
            if (next === 'rules' || (next === 'advanced' && previous === 'rules')) {
                form.dataset.keepRulesJson = '1';
            }
            previous = next;
        });
    }

    function renderPromotionForm(container, promotionID) {
        var title = promotionID ? 'Edit Promotion' : 'New Promotion';
        container.innerHTML =
            '<p class="admin-back"><a href="/admin/marketing/promotions" data-link>Back to promotions</a></p>' +
            '<h2>' + title + '</h2>' +
            '<div id="promotion-form-msg"></div>' +
            '<form id="promotion-form"><p>Loading…</p></form>';

        var msg = document.getElementById('promotion-form-msg');
        var form = document.getElementById('promotion-form');

        function bindForm(promotion) {
            form.innerHTML = renderPromotionFormFields(promotion);
            setupPromotionFormInteractions(form, promotion);

            form.addEventListener('submit', function (e) {
                e.preventDefault();
                var template = form.elements.promotion_template ? form.elements.promotion_template.value : 'percentage_catalog';
                var payloadResult;
                if (template === 'advanced') {
                    payloadResult = parsePromotionAdvancedPayload(form);
                } else if (template === 'rules') {
                    payloadResult = buildPromotionRulesPayload(form);
                } else {
                    payloadResult = { payload: buildPromotionGuidedPayload(form) };
                }
                if (payloadResult.error) {
                    msg.innerHTML = '<p role="alert">' + esc(payloadResult.error) + '</p>';
                    return;
                }
                var payload = payloadResult.payload;
                var method = promotionID ? 'PUT' : 'POST';
                var url = promotionID ? '/admin/promotions/' + encodeURIComponent(promotionID) : '/admin/promotions';
                api(url, { method: method, body: JSON.stringify(payload) }).then(function (body) {
                    if (body && body.error) {
                        msg.innerHTML = '<p role="alert">' + esc(body.error.message || 'Save failed.') + '</p>';
                        return;
                    }
                    navigateTo('/admin/marketing/promotions');
                }).catch(function (err) {
                    msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Save failed.')) + '</p>';
                });
            });

            if (promotionID) {
                var deleteBtn = document.getElementById('delete-promotion-btn');
                if (deleteBtn) {
                    deleteBtn.addEventListener('click', function () {
                        confirmAdmin('Delete this promotion? Linked coupons will also be removed.').then(function (confirmed) {
                            if (!confirmed) {
                                return;
                            }
                            api('/admin/promotions/' + encodeURIComponent(promotionID), { method: 'DELETE' }).then(function (body) {
                                if (body && body.error) {
                                    msg.innerHTML = '<p role="alert">' + esc(body.error.message || 'Failed to delete promotion.') + '</p>';
                                    return;
                                }
                                navigateTo('/admin/marketing/promotions');
                            }).catch(function (err) {
                                msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to delete promotion.')) + '</p>';
                            });
                        });
                    });
                }
            }
        }

        if (!promotionID) {
            bindForm(null);
            return;
        }

        api('/admin/promotions/' + encodeURIComponent(promotionID)).then(function (body) {
            if (body && body.error && body.error.code === 'forbidden') {
                form.innerHTML = '<p role="alert">Your account does not have products access.</p>';
                return;
            }
            var promotion = body && body.data && body.data.promotion;
            if (!promotion) {
                form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Promotion not found.')) + '</p>';
                return;
            }
            bindForm(promotion);
        }).catch(function (err) {
            form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load promotion form.')) + '</p>';
        });
    }

    function renderCouponsGrid(container) {
        container.innerHTML = pageHeader('Coupons', '<a class="button" href="/admin/marketing/coupons/new" data-link id="new-coupon-btn">New Coupon</a>') + '<div id="coupons-grid"></div>';

        var grid = document.getElementById("coupons-grid");
        api("/admin/coupons?offset=0&limit=50").then(function (body) {
            if (body && body.error && body.error.code === "forbidden") {
                grid.innerHTML = '<p role="alert">Your account does not have products access.</p>';
                return;
            }

            var couponsRaw = body && body.data && body.data.coupons;
            if (!Array.isArray(couponsRaw)) {
                grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Failed to load coupons.')) + '</p>';
                return;
            }

            var html = '';
            html += '<table class="admin-table admin-table-list"><thead><tr>' +
                '<th>Code</th><th>Promotion</th><th>Usage</th><th>Status</th><th>Updated</th>' +
                '</tr></thead><tbody>';

            if (couponsRaw.length === 0) {
                html += emptyStateCell(5, "No coupons found.");
            } else {
                for (var i = 0; i < couponsRaw.length; i++) {
                    var coupon = couponsRaw[i];
                    var editHref = '/admin/marketing/coupons/' + encodeURIComponent(coupon.id || '');
                    var usageText = String(coupon.usage_count || 0) + ' / ' + (coupon.usage_limit > 0 ? String(coupon.usage_limit) : '∞');
                    html += '<tr>' +
                        '<td><a href="' + editHref + '" data-link>' + esc(coupon.code || coupon.id || '') + '</a></td>' +
                        '<td>' + esc(coupon.promotion_name || coupon.promotion_id || '—') + '</td>' +
                        '<td>' + esc(usageText) + '</td>' +
                        '<td>' + statusBadge(coupon.active ? 'active' : 'inactive') + '</td>' +
                        '<td>' + esc(formatDate(coupon.updated_at)) + '</td>' +
                        '</tr>';
                }
            }

            html += '</tbody></table>';
            grid.innerHTML = html;
        }).catch(function (err) {
            grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load coupons.')) + '</p>';
        });
    }

    function renderCouponCreate(container) {
        renderCouponForm(container, null);
    }

    function renderCouponEdit(container, couponID) {
        renderCouponForm(container, couponID);
    }

    function renderCouponFormFields(coupon, promotions) {
        var isActive = coupon ? !!coupon.active : true;
        var selectedPromotionID = coupon ? (coupon.promotion_id || '') : '';
        var promotionOptions = '<option value="">Select promotion</option>';
        for (var i = 0; i < promotions.length; i++) {
            var promo = promotions[i];
            var promoID = promo.id || '';
            promotionOptions += '<option value="' + esc(promoID) + '"' +
                (promoID === selectedPromotionID ? ' selected' : '') + '>' +
                esc(promo.name || promoID) + ' (' + esc(promo.type || '') + ')' +
                '</option>';
        }
        return '' +
            '<label>Code<input name="code" value="' + esc(coupon ? (coupon.code || '') : '') + '" required placeholder="SAVE10"></label>' +
            '<p class="hint">Uppercase letters, digits, and hyphens (min 3 characters).</p>' +
            '<label>Promotion<select name="promotion_id" required>' + promotionOptions + '</select></label>' +
            '<label>Usage limit<input name="usage_limit" type="number" min="0" value="' + esc(coupon ? String(coupon.usage_limit || 0) : '0') + '"></label>' +
            '<p class="hint">0 means unlimited redemptions.</p>' +
            '<label><input type="checkbox" name="active"' + (isActive ? ' checked' : '') + '> Active</label>' +
            '<div style="margin-top:1rem"><button type="submit">Save</button>' +
            (coupon ? ' <button type="button" id="delete-coupon-btn" class="admin-button-danger">Delete</button>' : '') +
            '</div>';
    }

    function renderCouponForm(container, couponID) {
        var title = couponID ? 'Edit Coupon' : 'New Coupon';
        container.innerHTML =
            '<p class="admin-back"><a href="/admin/marketing/coupons" data-link>Back to coupons</a></p>' +
            '<h2>' + title + '</h2>' +
            '<div id="coupon-form-msg"></div>' +
            '<form id="coupon-form"><p>Loading…</p></form>';

        var msg = document.getElementById('coupon-form-msg');
        var form = document.getElementById('coupon-form');

        function bindForm(coupon, promotions) {
            form.innerHTML = renderCouponFormFields(coupon, promotions || []);

            form.addEventListener('submit', function (e) {
                e.preventDefault();
                var usageLimit = parseInt(form.elements.usage_limit.value, 10);
                if (isNaN(usageLimit) || usageLimit < 0) {
                    msg.innerHTML = '<p role="alert">Usage limit must be zero or greater.</p>';
                    return;
                }
                var payload = {
                    code: form.elements.code.value,
                    promotion_id: form.elements.promotion_id.value,
                    usage_limit: usageLimit,
                    active: form.elements.active.checked
                };
                var method = couponID ? 'PUT' : 'POST';
                var url = couponID ? '/admin/coupons/' + encodeURIComponent(couponID) : '/admin/coupons';
                api(url, { method: method, body: JSON.stringify(payload) }).then(function (body) {
                    if (body && body.error) {
                        msg.innerHTML = '<p role="alert">' + esc(body.error.message || 'Save failed.') + '</p>';
                        return;
                    }
                    navigateTo('/admin/marketing/coupons');
                }).catch(function (err) {
                    msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Save failed.')) + '</p>';
                });
            });

            if (couponID) {
                var deleteBtn = document.getElementById('delete-coupon-btn');
                if (deleteBtn) {
                    deleteBtn.addEventListener('click', function () {
                        confirmAdmin('Delete this coupon?').then(function (confirmed) {
                            if (!confirmed) {
                                return;
                            }
                            api('/admin/coupons/' + encodeURIComponent(couponID), { method: 'DELETE' }).then(function (body) {
                                if (body && body.error) {
                                    msg.innerHTML = '<p role="alert">' + esc(body.error.message || 'Failed to delete coupon.') + '</p>';
                                    return;
                                }
                                navigateTo('/admin/marketing/coupons');
                            }).catch(function (err) {
                                msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to delete coupon.')) + '</p>';
                            });
                        });
                    });
                }
            }
        }

        function loadPromotionsThen(callback) {
            api('/admin/promotions?offset=0&limit=100').then(function (body) {
                if (body && body.error && body.error.code === 'forbidden') {
                    form.innerHTML = '<p role="alert">Your account does not have products access.</p>';
                    return;
                }
                var promotions = body && body.data && body.data.promotions;
                if (!Array.isArray(promotions)) {
                    form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Failed to load promotions.')) + '</p>';
                    return;
                }
                callback(promotions);
            }).catch(function (err) {
                form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load promotions.')) + '</p>';
            });
        }

        if (!couponID) {
            loadPromotionsThen(function (promotions) {
                bindForm(null, promotions);
            });
            return;
        }

        Promise.all([
            api('/admin/coupons/' + encodeURIComponent(couponID)),
            api('/admin/promotions?offset=0&limit=100')
        ]).then(function (results) {
            var couponBody = results[0];
            var promotionsBody = results[1];
            if (couponBody && couponBody.error && couponBody.error.code === 'forbidden') {
                form.innerHTML = '<p role="alert">Your account does not have products access.</p>';
                return;
            }
            var coupon = couponBody && couponBody.data && couponBody.data.coupon;
            if (!coupon) {
                form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(couponBody, 'Coupon not found.')) + '</p>';
                return;
            }
            var promotions = promotionsBody && promotionsBody.data && promotionsBody.data.promotions;
            if (!Array.isArray(promotions)) {
                form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(promotionsBody, 'Failed to load promotions.')) + '</p>';
                return;
            }
            bindForm(coupon, promotions);
        }).catch(function (err) {
            form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load coupon form.')) + '</p>';
        });
    }

    function renderAttributesGrid(container) {
        container.innerHTML = pageHeader('Attributes',
            '<a class="button secondary" href="/admin/catalog/attribute-groups/new" data-link id="new-attribute-group-btn">New Group</a>' +
            '<a class="button" href="/admin/catalog/attributes/new" data-link id="new-attribute-btn">New Attribute</a>') +
            '<div id="attributes-grid"></div>';

        var grid = document.getElementById("attributes-grid");
        Promise.all([
            api("/admin/attribute-groups"),
            api("/admin/attributes")
        ]).then(function (results) {
            var groupsBody = results[0];
            var attrsBody = results[1];
            if ((groupsBody && groupsBody.error && groupsBody.error.code === "forbidden") ||
                (attrsBody && attrsBody.error && attrsBody.error.code === "forbidden")) {
                grid.innerHTML = '<p role="alert">Your account does not have categories access.</p>';
                return;
            }

            var groups = groupsBody && groupsBody.data && groupsBody.data.groups;
            var attrsRaw = attrsBody && attrsBody.data && attrsBody.data.attributes;
            if (!Array.isArray(groups) || !Array.isArray(attrsRaw)) {
                grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(attrsBody, 'Failed to load attributes.')) + '</p>';
                return;
            }

            var html = '<h3>Attribute Groups</h3><table class="admin-table admin-table-list"><thead><tr><th>Code</th><th>Label</th><th>Attributes</th></tr></thead><tbody>';
            if (groups.length === 0) {
                html += emptyStateCell(3, "No groups defined.");
            } else {
                for (var g = 0; g < groups.length; g++) {
                    var group = groups[g];
                    var groupHref = '/admin/catalog/attribute-groups/' + encodeURIComponent(group.code || '');
                    var memberCodes = Array.isArray(group.attributes) ? group.attributes.join(', ') : '';
                    html += '<tr>' +
                        '<td><a href="' + groupHref + '" data-link>' + esc(group.code || '') + '</a></td>' +
                        '<td>' + esc(group.label || '') + '</td>' +
                        '<td>' + esc(memberCodes) + '</td>' +
                        '</tr>';
                }
            }
            html += '</tbody></table>';

            html += '<h3 style="margin-top:2rem">Attributes</h3>';
            html += '<label>Filter by group <select id="attribute-group-filter"><option value="">All groups</option>';
            for (var gi = 0; gi < groups.length; gi++) {
                html += '<option value="' + esc(groups[gi].code || '') + '">' + esc(groups[gi].label || groups[gi].code || '') + '</option>';
            }
            html += '</select></label>';
            html += '<table class="admin-table admin-table-list" style="margin-top:1rem"><thead><tr>' +
                '<th>Code</th><th>Label</th><th>Type</th><th>Required</th>' +
                '<th>Adv. search</th><th>Layered nav</th><th>Promo rules</th><th>Groups</th>' +
                '</tr></thead><tbody id="attributes-table-body">';

            function renderAttributeRows(filterGroup) {
                var rows = '';
                for (var i = 0; i < attrsRaw.length; i++) {
                    var attr = attrsRaw[i];
                    var groupList = Array.isArray(attr.groups) ? attr.groups : [];
                    if (filterGroup && groupList.indexOf(filterGroup) < 0) {
                        continue;
                    }
                    var editHref = '/admin/catalog/attributes/' + encodeURIComponent(attr.code || '');
                    rows += '<tr>' +
                        '<td><a href="' + editHref + '" data-link>' + esc(attr.code || '') + '</a></td>' +
                        '<td>' + esc(attr.label || '') + '</td>' +
                        '<td>' + esc(attr.type || '') + '</td>' +
                        '<td>' + esc(attributeFlagLabel(!!attr.required)) + '</td>' +
                        '<td>' + esc(attributeFlagLabel(!!attr.use_in_advanced_search)) + '</td>' +
                        '<td>' + esc(attributeFlagLabel(!!attr.use_in_layered_nav)) + '</td>' +
                        '<td>' + esc(attributeFlagLabel(!!attr.use_in_promo_rules)) + '</td>' +
                        '<td>' + esc(groupList.join(', ')) + '</td>' +
                        '</tr>';
                }
                if (rows === '') {
                    rows = emptyStateCell(8, "No attributes found.");
                }
                return rows;
            }

            html += renderAttributeRows('');
            html += '</tbody></table>';
            grid.innerHTML = html;

            var filterEl = document.getElementById('attribute-group-filter');
            var tbody = document.getElementById('attributes-table-body');
            if (filterEl && tbody) {
                filterEl.addEventListener('change', function () {
                    tbody.innerHTML = renderAttributeRows(filterEl.value);
                });
            }
        }).catch(function (err) {
            grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load attributes.')) + '</p>';
        });
    }

    function attributeFlagLabel(value) {
        return value ? 'yes' : 'no';
    }

    function renderAttributeFormFields(attribute) {
        var attrType = attribute ? (attribute.type || 'text') : 'text';
        var isRequired = attribute ? !!attribute.required : false;
        var useAdvanced = attribute ? !!attribute.use_in_advanced_search : false;
        var useLayered = attribute ? !!attribute.use_in_layered_nav : false;
        var usePromo = attribute ? !!attribute.use_in_promo_rules : false;
        var options = attribute && Array.isArray(attribute.options) ? attribute.options.join(', ') : '';
        return '' +
            (attribute ? '' : '<label>Code<input name="code" value="" required pattern="[a-zA-Z0-9_-]+"></label>') +
            '<label>Label<input name="label" value="' + esc(attribute ? (attribute.label || '') : '') + '" required></label>' +
            '<label>Type<select name="type">' +
            '<option value="text"' + (attrType === 'text' ? ' selected' : '') + '>Text</option>' +
            '<option value="number"' + (attrType === 'number' ? ' selected' : '') + '>Number</option>' +
            '<option value="boolean"' + (attrType === 'boolean' ? ' selected' : '') + '>Boolean</option>' +
            '<option value="select"' + (attrType === 'select' ? ' selected' : '') + '>Select</option>' +
            '</select></label>' +
            '<label>Options (comma-separated, for select)<input name="options" value="' + esc(options) + '"></label>' +
            '<label><input type="checkbox" name="required"' + (isRequired ? ' checked' : '') + '> Required</label>' +
            '<fieldset class="attribute-properties" style="margin-top:1rem;border:0;padding:0">' +
            '<legend class="settings-scope-note">Discovery &amp; rules</legend>' +
            '<label><input type="checkbox" name="use_in_advanced_search"' + (useAdvanced ? ' checked' : '') + '> Use in advanced search</label>' +
            '<label><input type="checkbox" name="use_in_layered_nav"' + (useLayered ? ' checked' : '') + '> Use in layered navigation</label>' +
            '<label><input type="checkbox" name="use_in_promo_rules"' + (usePromo ? ' checked' : '') + '> Use in promotion rules</label>' +
            '</fieldset>' +
            '<div style="margin-top:1rem"><button type="submit">Save</button>' +
            (attribute ? ' <button type="button" id="delete-attribute-btn" class="admin-button-danger">Delete</button>' : '') +
            '</div>';
    }

    function parseAttributeOptions(raw) {
        if (!raw) {
            return [];
        }
        return raw.split(',').map(function (part) { return part.trim(); }).filter(function (part) { return part !== ''; });
    }

    function renderAttributeCreate(container) {
        renderAttributeForm(container, null);
    }

    function renderAttributeEdit(container, attributeCode) {
        renderAttributeForm(container, attributeCode);
    }

    function renderAttributeForm(container, attributeCode) {
        var title = attributeCode ? 'Edit Attribute' : 'New Attribute';
        container.innerHTML =
            '<p class="admin-back"><a href="/admin/catalog/attributes" data-link>Back to attributes</a></p>' +
            '<h2>' + title + '</h2>' +
            '<div id="attribute-form-msg"></div>' +
            '<form id="attribute-form"><p>Loading…</p></form>';

        var msg = document.getElementById('attribute-form-msg');
        var form = document.getElementById('attribute-form');

        function bindForm(attribute) {
            form.innerHTML = renderAttributeFormFields(attribute);
            form.addEventListener('submit', function (e) {
                e.preventDefault();
                var payload = {
                    label: form.elements.label.value,
                    type: form.elements.type.value,
                    required: form.elements.required.checked,
                    options: parseAttributeOptions(form.elements.options.value),
                    use_in_advanced_search: form.elements.use_in_advanced_search.checked,
                    use_in_layered_nav: form.elements.use_in_layered_nav.checked,
                    use_in_promo_rules: form.elements.use_in_promo_rules.checked
                };
                if (!attributeCode) {
                    payload.code = form.elements.code.value;
                }
                var method = attributeCode ? 'PUT' : 'POST';
                var url = attributeCode
                    ? '/admin/attributes/' + encodeURIComponent(attributeCode)
                    : '/admin/attributes';
                api(url, { method: method, body: JSON.stringify(payload) }).then(function (body) {
                    if (body && body.error) {
                        msg.innerHTML = '<p role="alert">' + esc(body.error.message || 'Save failed.') + '</p>';
                        return;
                    }
                    navigateTo('/admin/catalog/attributes');
                }).catch(function (err) {
                    msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Save failed.')) + '</p>';
                });
            });

            if (attributeCode) {
                var deleteBtn = document.getElementById('delete-attribute-btn');
                if (deleteBtn) {
                    deleteBtn.addEventListener('click', function () {
                        confirmAdmin('Delete this attribute? It will be removed from all groups.').then(function (confirmed) {
                            if (!confirmed) {
                                return;
                            }
                            api('/admin/attributes/' + encodeURIComponent(attributeCode), { method: 'DELETE' }).then(function (body) {
                                if (body && body.error) {
                                    msg.innerHTML = '<p role="alert">' + esc(body.error.message || 'Failed to delete attribute.') + '</p>';
                                    return;
                                }
                                navigateTo('/admin/catalog/attributes');
                            }).catch(function (err) {
                                msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to delete attribute.')) + '</p>';
                            });
                        });
                    });
                }
            }
        }

        if (!attributeCode) {
            bindForm(null);
            return;
        }

        api('/admin/attributes/' + encodeURIComponent(attributeCode)).then(function (body) {
            if (body && body.error && body.error.code === 'forbidden') {
                form.innerHTML = '<p role="alert">Your account does not have categories access.</p>';
                return;
            }
            var attribute = body && body.data && body.data.attribute;
            if (!attribute) {
                form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Attribute not found.')) + '</p>';
                return;
            }
            bindForm(attribute);
        }).catch(function (err) {
            form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load attribute form.')) + '</p>';
        });
    }

    function renderAttributeGroupCreate(container) {
        renderAttributeGroupForm(container, null);
    }

    function renderAttributeGroupEdit(container, groupCode) {
        renderAttributeGroupForm(container, groupCode);
    }

    function renderAttributeGroupForm(container, groupCode) {
        var title = groupCode ? 'Edit Attribute Group' : 'New Attribute Group';
        container.innerHTML =
            '<p class="admin-back"><a href="/admin/catalog/attributes" data-link>Back to attributes</a></p>' +
            '<h2>' + title + '</h2>' +
            '<div id="attribute-group-form-msg"></div>' +
            '<form id="attribute-group-form"><p>Loading…</p></form>';

        var msg = document.getElementById('attribute-group-form-msg');
        var form = document.getElementById('attribute-group-form');

        function bindForm(group, allAttributes) {
            var selected = {};
            if (group && Array.isArray(group.attributes)) {
                for (var i = 0; i < group.attributes.length; i++) {
                    selected[group.attributes[i]] = true;
                }
            }
            var html = (group ? '' : '<label>Code<input name="code" value="" required pattern="[a-zA-Z0-9_-]+"></label>') +
                '<label>Label<input name="label" value="' + esc(group ? (group.label || '') : '') + '" required></label>' +
                '<fieldset><legend>Attributes</legend>';
            if (!Array.isArray(allAttributes) || allAttributes.length === 0) {
                html += '<p>No attributes defined yet.</p>';
            } else {
                for (var a = 0; a < allAttributes.length; a++) {
                    var attr = allAttributes[a];
                    var checked = selected[attr.code] ? ' checked' : '';
                    html += '<label><input type="checkbox" name="attr_' + esc(attr.code) + '" value="' + esc(attr.code) + '"' + checked + '> ' +
                        esc(attr.label || attr.code || '') + ' (' + esc(attr.code || '') + ')</label>';
                }
            }
            html += '</fieldset>' +
                renderAttributeGroupHiddenField(group) +
                '<div style="margin-top:1rem"><button type="submit">Save</button>' +
                (group ? ' <button type="button" id="delete-attribute-group-btn" class="admin-button-danger">Delete</button>' : '') +
                '</div>';
            form.innerHTML = html;

            form.addEventListener('submit', function (e) {
                e.preventDefault();
                var attributes = [];
                if (Array.isArray(allAttributes)) {
                    for (var j = 0; j < allAttributes.length; j++) {
                        var code = allAttributes[j].code;
                        var el = form.elements['attr_' + code];
                        if (el && el.checked) {
                            attributes.push(code);
                        }
                    }
                }
                var payload = {
                    label: form.elements.label.value,
                    attributes: keepAttributeGroupOrder(group, attributes),
                    hidden: !!(form.elements.hidden && form.elements.hidden.checked)
                };
                if (!groupCode) {
                    payload.code = form.elements.code.value;
                }
                var method = groupCode ? 'PUT' : 'POST';
                var url = groupCode
                    ? '/admin/attribute-groups/' + encodeURIComponent(groupCode)
                    : '/admin/attribute-groups';
                api(url, { method: method, body: JSON.stringify(payload) }).then(function (body) {
                    if (body && body.error) {
                        msg.innerHTML = '<p role="alert">' + esc(body.error.message || 'Save failed.') + '</p>';
                        return;
                    }
                    navigateTo('/admin/catalog/attributes');
                }).catch(function (err) {
                    msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Save failed.')) + '</p>';
                });
            });

            if (groupCode) {
                var deleteBtn = document.getElementById('delete-attribute-group-btn');
                if (deleteBtn) {
                    deleteBtn.addEventListener('click', function () {
                        confirmAdmin('Delete this attribute group?').then(function (confirmed) {
                            if (!confirmed) {
                                return;
                            }
                            api('/admin/attribute-groups/' + encodeURIComponent(groupCode), { method: 'DELETE' }).then(function (body) {
                                if (body && body.error) {
                                    msg.innerHTML = '<p role="alert">' + esc(body.error.message || 'Failed to delete attribute group.') + '</p>';
                                    return;
                                }
                                navigateTo('/admin/catalog/attributes');
                            }).catch(function (err) {
                                msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to delete attribute group.')) + '</p>';
                            });
                        });
                    });
                }
            }
        }

        Promise.all([
            groupCode ? api('/admin/attribute-groups/' + encodeURIComponent(groupCode)) : Promise.resolve(null),
            api('/admin/attributes')
        ]).then(function (results) {
            var groupBody = results[0];
            var attrsBody = results[1];
            if (attrsBody && attrsBody.error && attrsBody.error.code === 'forbidden') {
                form.innerHTML = '<p role="alert">Your account does not have categories access.</p>';
                return;
            }
            var allAttributes = attrsBody && attrsBody.data && attrsBody.data.attributes;
            if (!Array.isArray(allAttributes)) {
                form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(attrsBody, 'Failed to load attributes.')) + '</p>';
                return;
            }
            if (groupCode) {
                if (groupBody && groupBody.error && groupBody.error.code === 'forbidden') {
                    form.innerHTML = '<p role="alert">Your account does not have categories access.</p>';
                    return;
                }
                var group = groupBody && groupBody.data && groupBody.data.group;
                if (!group) {
                    form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(groupBody, 'Attribute group not found.')) + '</p>';
                    return;
                }
                bindForm(group, allAttributes);
                return;
            }
            bindForm(null, allAttributes);
        }).catch(function (err) {
            form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load attribute group form.')) + '</p>';
        });
    }

    // PR-1993: "hide on product form" folds the group away; values are kept.
    function renderAttributeGroupHiddenField(group) {
        var checked = group && group.hidden ? ' checked' : '';
        return '<label><input type="checkbox" name="hidden"' + checked + '> Hide on product form (fields are folded away, values are kept)</label>';
    }

    // Saving keeps the group's own attribute order (it is the product form
    // order); newly ticked attributes go to the end.
    function keepAttributeGroupOrder(group, checkedCodes) {
        var groupsAPI = productAttributeGroupsAPI();
        if (groupsAPI && groupsAPI.keepOrder) {
            return groupsAPI.keepOrder(group && group.attributes, checkedCodes);
        }
        return checkedCodes;
    }

    // --- Stock rules (PR-1982) ---

    function stockRulesUI() {
        return (typeof ShopandaStockRulesAdminUI !== "undefined") ? ShopandaStockRulesAdminUI : null;
    }

    // inventoryQtyCell marks a negative quantity (units owed on backorder).
    function inventoryQtyCell(n) {
        var ui = stockRulesUI();
        return ui ? ui.quantityCellHTML(n) : esc(String(Number(n) || 0));
    }

    function inventoryBackorderStatus() {
        return '<span class="badge badge-danger">backorder</span>';
    }

    function renderStockSettingsPage(container) {
        var ui = stockRulesUI();
        if (!ui) {
            container.innerHTML = '<h2>Inventory Settings</h2><p role="alert">Inventory settings script is missing.</p>';
            return;
        }
        ui.mountShopPage(container, api);
    }

    // setupProductStockRules adds the "Stock rules" section after the
    // variants panel on an existing product.
    function setupProductStockRules(container, productID) {
        var ui = stockRulesUI();
        if (!ui || !productID || !container) {
            return;
        }
        var anchor = container.querySelector("#variant-panel");
        if (!anchor || !anchor.parentNode) {
            return;
        }
        var section = container.querySelector("#product-stock-rules-panel");
        if (!section) {
            section = document.createElement("section");
            section.id = "product-stock-rules-panel";
            section.style.marginTop = "2rem";
            anchor.parentNode.insertBefore(section, anchor.nextSibling);
        }
        ui.mountProductSection(section, productID, api);
    }

    function renderInventoryGrid(container) {
        container.innerHTML =
            '<h2>Inventory</h2>' +
            '<form id="inventory-search-form" class="admin-toolbar">' +
            '<label>Search SKU or product <input name="search" placeholder="SKU or product name"></label> ' +
            '<button type="submit">Search</button>' +
            '</form>' +
            '<div id="inventory-grid"></div>';

        var grid = document.getElementById("inventory-grid");
        var searchForm = document.getElementById("inventory-search-form");
        var currentSearch = "";

        function loadInventory() {
            var url = "/admin/inventory?offset=0&limit=50";
            if (currentSearch) {
                url += "&search=" + encodeURIComponent(currentSearch);
            }
            api(url).then(function (body) {
                if (body && body.error && body.error.code === "forbidden") {
                    grid.innerHTML = '<p role="alert">Your account does not have products access.</p>';
                    return;
                }
                var items = body && body.data && body.data.items;
                var threshold = body && body.data && body.data.low_stock_threshold;
                if (!Array.isArray(items)) {
                    grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Failed to load inventory.')) + '</p>';
                    return;
                }

                var html = '<table class="admin-table admin-table-list"><thead><tr>' +
                    '<th>SKU</th><th>Product</th><th>Variant</th><th>On hand</th><th>Reserved</th><th>Available</th><th>Status</th><th>Adjust</th>' +
                    '</tr></thead><tbody>';
                if (items.length === 0) {
                    html += emptyStateCell(8, "No variants found.");
                } else {
                    for (var i = 0; i < items.length; i++) {
                        var item = items[i];
                        var status = Number(item.available) < 0
                            ? inventoryBackorderStatus()
                            : item.low_stock
                            ? statusBadge("low-stock", "low stock")
                            : (item.available > 0 ? statusBadge("in-stock", "in stock") : statusBadge("out-of-stock", "out of stock"));
                        html += '<tr data-variant-id="' + esc(item.variant_id || '') + '">' +
                            '<td>' + esc(item.sku || '') + '</td>' +
                            '<td>' + esc(item.product_name || '') + '</td>' +
                            '<td>' + esc(item.variant_name || '') + '</td>' +
                            '<td class="num">' + inventoryQtyCell(item.quantity) + '</td>' +
                            '<td class="num">' + esc(String(item.reserved || 0)) + '</td>' +
                            '<td class="num">' + inventoryQtyCell(item.available) + '</td>' +
                            '<td>' + status + '</td>' +
                            '<td><input type="number" min="0" class="inventory-qty-input" value="' + esc(String(item.quantity || 0)) + '" style="width:5rem"> ' +
                            '<button type="button" class="inventory-save-btn">Save</button></td>' +
                            '</tr>';
                    }
                }
                html += '</tbody></table>';
                html += '<p class="hint">On hand is every unit not yet sold, including reserved ones. Enter that number; the store subtracts units reserved in open checkouts and unpaid orders, and Available is what customers can buy.</p>';
                html += '<p class="hint">A negative number is units owed to customers who bought on backorder. When new stock arrives, enter the units received minus the units owed.</p>';
                if (typeof threshold === "number") {
                    html += '<p class="hint">Low stock badge applies when available quantity is below ' + esc(String(threshold)) + '.</p>';
                }
                grid.innerHTML = html;

                var saveButtons = grid.querySelectorAll(".inventory-save-btn");
                for (var j = 0; j < saveButtons.length; j++) {
                    saveButtons[j].addEventListener("click", function (e) {
                        var row = e.target.closest("tr");
                        if (!row) {
                            return;
                        }
                        var variantID = row.getAttribute("data-variant-id");
                        var input = row.querySelector(".inventory-qty-input");
                        if (!variantID || !input) {
                            return;
                        }
                        var qty = parseInt(input.value, 10);
                        if (isNaN(qty) || qty < 0) {
                            window.alert("Quantity must be zero or greater.");
                            return;
                        }
                        api("/admin/inventory/" + encodeURIComponent(variantID), {
                            method: "PUT",
                            body: JSON.stringify({ quantity: qty })
                        }).then(function (resp) {
                            if (resp && resp.error) {
                                window.alert(resp.error.message || "Failed to update stock.");
                                return;
                            }
                            loadInventory();
                        }).catch(function (err) {
                            window.alert(extractErrorMessage(err, "Failed to update stock."));
                        });
                    });
                }
            }).catch(function (err) {
                grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load inventory.')) + '</p>';
            });
        }

        searchForm.addEventListener("submit", function (e) {
            e.preventDefault();
            currentSearch = searchForm.elements.search.value.trim();
            loadInventory();
        });

        loadInventory();
    }

    function renderBulkPriceScopeBadge(scope) {
        if (scope === "store") {
            return '<span class="settings-scope-badge settings-scope-badge-store">Store override</span>';
        }
        if (scope === "global") {
            return '<span class="settings-scope-badge settings-scope-badge-global">Global</span>';
        }
        return '<span class="settings-scope-badge settings-scope-badge-draft">Unset</span>';
    }

    function applyBulkPriceRowData(row, priceData) {
        var input = row.querySelector('[data-field="price"]');
        var scopeCell = row.querySelector(".bulk-price-scope");
        if (!input || !scopeCell) {
            return;
        }
        var data = priceData || {};
        if (data.price && data.price.amount != null) {
            input.value = String(data.price.amount);
            input.placeholder = "";
            scopeCell.innerHTML = renderBulkPriceScopeBadge(data.price_scope || (data.price.store_id ? "store" : "global"));
        } else if (data.global_fallback && data.global_fallback.amount != null) {
            input.value = "";
            input.placeholder = String(data.global_fallback.amount);
            scopeCell.innerHTML = renderBulkPriceScopeBadge("unset") +
                ' <span class="settings-scope-note">Global fallback ' + esc(String(data.global_fallback.amount)) + "</span>";
        } else {
            input.value = "";
            input.placeholder = "";
            scopeCell.innerHTML = renderBulkPriceScopeBadge(data.price_scope || "unset");
        }
    }

    function loadBulkPriceForRow(row, productID, variantID) {
        return api("/admin/products/" + encodeURIComponent(productID) + "/variants/" + encodeURIComponent(variantID) + "/price")
            .then(function (body) {
                applyBulkPriceRowData(row, body && body.data);
            });
    }

    function renderBulkPricesGrid(container) {
        if (!userHasPermission("products.read")) {
            container.innerHTML = '<h2>Bulk Prices</h2><p role="alert">Your account does not have products access.</p>';
            return;
        }

        var currency = adminScope.currency || "";
        var storeID = adminScope.store_id || "";
        var scopeBadge = storeID
            ? renderProductFieldScopeBadge("store")
            : renderProductFieldScopeBadge("global");
        var scopeNote = "";
        if (currency) {
            scopeNote = storeID
                ? ("Prices save as store override for <strong>" + esc(storeID) + "</strong> in <strong>" + esc(currency) + "</strong>.")
                : ("Prices save as the global/default price in <strong>" + esc(currency) + "</strong>.");
        }

        container.innerHTML =
            "<h2>Bulk Prices" + (currency ? scopeBadge : "") + "</h2>" +
            (currency
                ? ('<p class="settings-scope-note">' + scopeNote + " Change store or currency in the header switcher to edit another scope.</p>")
                : ('<p role="alert" class="settings-scope-note">Select a currency context in the header switcher to view and edit prices.</p>')) +
            '<form id="bulk-price-search-form" style="margin-bottom:1rem">' +
            '<label>Search SKU or product <input name="search" placeholder="SKU or product name"></label> ' +
            '<button type="submit">Search</button>' +
            "</form>" +
            '<div id="bulk-price-grid"></div>' +
            '<div id="bulk-price-msg"></div>';

        if (!currency) {
            return;
        }

        var grid = document.getElementById("bulk-price-grid");
        var searchForm = document.getElementById("bulk-price-search-form");
        var msg = document.getElementById("bulk-price-msg");
        var currentSearch = "";
        var canWrite = userHasPermission("products.write");

        function loadBulkPrices() {
            msg.innerHTML = "";
            grid.innerHTML = "<p>Loading prices…</p>";
            var url = "/admin/inventory?offset=0&limit=50";
            if (currentSearch) {
                url += "&search=" + encodeURIComponent(currentSearch);
            }
            api(url).then(function (body) {
                if (body && body.error && body.error.code === "forbidden") {
                    grid.innerHTML = '<p role="alert">Your account does not have products access.</p>';
                    return;
                }
                var items = body && body.data && body.data.items;
                if (!Array.isArray(items)) {
                    grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Failed to load bulk prices.")) + "</p>";
                    return;
                }

                var html = '<table class="admin-table admin-table-list"><thead><tr>' +
                    "<th scope=\"col\">SKU</th><th scope=\"col\">Product</th><th scope=\"col\">Variant</th>" +
                    "<th scope=\"col\">Price in " + esc(currency) + ", smallest unit (" + esc(minorUnitsExample(currency)) + ")</th><th scope=\"col\">Scope</th>";
                if (canWrite) {
                    html += '<th scope="col">Save</th>';
                }
                html += "</tr></thead><tbody>";
                if (items.length === 0) {
                    html += '<tr><td colspan="' + (canWrite ? "6" : "5") + '">No variants found.</td></tr>';
                } else {
                    for (var i = 0; i < items.length; i++) {
                        var item = items[i];
                        html += '<tr data-variant-id="' + esc(item.variant_id || "") + '" data-product-id="' + esc(item.product_id || "") + '">' +
                            "<td>" + esc(item.sku || "") + "</td>" +
                            "<td>" + esc(item.product_name || "") + "</td>" +
                            "<td>" + esc(item.variant_name || "") + "</td>" +
                            '<td><input data-field="price" type="number" step="1" min="0" aria-label="Price for ' + esc(item.sku || item.variant_id || "variant") + '" style="width:7rem"' +
                            (canWrite ? "" : " disabled") + "></td>" +
                            '<td class="bulk-price-scope"><span class="settings-scope-note">Loading…</span></td>';
                        if (canWrite) {
                            html += '<td><button type="button" class="bulk-price-save-btn">Save</button></td>';
                        }
                        html += "</tr>";
                    }
                }
                html += "</tbody></table>";
                grid.innerHTML = html;

                var rows = grid.querySelectorAll("tr[data-variant-id]");
                var pending = rows.length;
                var loadErrors = 0;
                if (pending === 0) {
                    return;
                }
                function priceLoadDone() {
                    pending -= 1;
                    if (pending === 0 && loadErrors > 0) {
                        msg.innerHTML = '<p role="alert">Failed to load one or more variant prices.</p>';
                    }
                }
                for (var j = 0; j < rows.length; j++) {
                    (function (row) {
                        var productID = row.getAttribute("data-product-id");
                        var variantID = row.getAttribute("data-variant-id");
                        loadBulkPriceForRow(row, productID, variantID).catch(function () {
                            loadErrors += 1;
                            var scopeCell = row.querySelector(".bulk-price-scope");
                            if (scopeCell) {
                                scopeCell.innerHTML = renderBulkPriceScopeBadge("unset");
                            }
                        }).then(priceLoadDone);
                    })(rows[j]);
                }

                if (canWrite) {
                    var saveButtons = grid.querySelectorAll(".bulk-price-save-btn");
                    for (var k = 0; k < saveButtons.length; k++) {
                        saveButtons[k].addEventListener("click", function (e) {
                            var row = e.target.closest("tr");
                            if (!row) {
                                return;
                            }
                            var productID = row.getAttribute("data-product-id");
                            var variantID = row.getAttribute("data-variant-id");
                            var input = row.querySelector('[data-field="price"]');
                            if (!productID || !variantID || !input || input.value === "") {
                                msg.innerHTML = '<p role="alert">Enter the price as a whole number in the smallest currency unit (' + esc(minorUnitsExample(adminScope.currency)) + ').</p>';
                                return;
                            }
                            api("/admin/products/" + encodeURIComponent(productID) + "/variants/" + encodeURIComponent(variantID) + "/price", {
                                method: "PUT",
                                body: JSON.stringify({ amount: Number(input.value) })
                            }).then(function (resp) {
                                if (resp && resp.error) {
                                    msg.innerHTML = '<p role="alert">' + esc(resp.error.message || "Save price failed") + "</p>";
                                    return;
                                }
                                applyBulkPriceRowData(row, resp && resp.data);
                                msg.innerHTML = "<p>Price saved.</p>";
                            }).catch(function (err) {
                                msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Save price failed")) + "</p>";
                            });
                        });
                    }
                }
            }).catch(function (err) {
                grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load bulk prices.")) + "</p>";
            });
        }

        searchForm.addEventListener("submit", function (e) {
            e.preventDefault();
            currentSearch = searchForm.elements.search.value.trim();
            loadBulkPrices();
        });

        loadBulkPrices();
    }

    function adminQueryParam(name) {
        try {
            return new URLSearchParams(location.search).get(name) || "";
        } catch (e) {
            return "";
        }
    }

    function normalizeReview(raw) {
        if (!raw) {
            return null;
        }
        return {
            id: pick(raw, "id", "ID"),
            product_id: pick(raw, "product_id", "ProductID"),
            customer_id: pick(raw, "customer_id", "CustomerID"),
            rating: pick(raw, "rating", "Rating"),
            title: pick(raw, "title", "Title"),
            body: pick(raw, "body", "Body"),
            status: pick(raw, "status", "Status"),
            reviewer_name: pick(raw, "reviewer_name", "ReviewerName"),
            created_at: pick(raw, "created_at", "CreatedAt"),
            updated_at: pick(raw, "updated_at", "UpdatedAt")
        };
    }

    function normalizeReviews(reviews) {
        if (!Array.isArray(reviews)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < reviews.length; i++) {
            var review = normalizeReview(reviews[i]);
            if (review) {
                out.push(review);
            }
        }
        return out;
    }

    function renderReviewStatusBadge(status) {
        return statusBadge(status);
    }

    function renderReviewRatingStars(rating) {
        var stars = Math.max(0, Math.min(5, Number(rating) || 0));
        return esc(String(stars)) + "/5";
    }

    function filterReviewsByProduct(reviews, productID) {
        if (!productID) {
            return reviews;
        }
        var out = [];
        for (var i = 0; i < reviews.length; i++) {
            if (String(reviews[i].product_id || "") === String(productID)) {
                out.push(reviews[i]);
            }
        }
        return out;
    }

    function renderReviewsGrid(container) {
        if (!userHasPermission("products.read")) {
            container.innerHTML = "<h2>Reviews</h2><p role=\"alert\">Your account does not have products access.</p>";
            return;
        }

        var productFilter = adminQueryParam("product");
        var canWrite = userHasPermission("products.write");
        var listState = { status: "pending", offset: 0, limit: 50 };

        container.innerHTML =
            "<h2>Reviews</h2>" +
            (productFilter
                ? ('<p class="settings-scope-note">Showing reviews for product <strong>' + esc(productFilter) + '</strong>. <a href="/admin/catalog/reviews" data-link>Show all reviews</a></p>')
                : '<p class="settings-scope-note">Approve or reject pending reviews before they appear on the storefront.</p>') +
            '<form id="reviews-filter-form" style="margin-bottom:1rem">' +
            '<label>Status <select name="status" id="reviews-status-filter">' +
            '<option value="pending">Pending</option>' +
            '<option value="approved">Approved</option>' +
            '<option value="rejected">Rejected</option>' +
            '<option value="">All</option>' +
            "</select></label> " +
            '<button type="submit">Apply</button>' +
            "</form>" +
            '<div id="reviews-grid-msg"></div>' +
            '<div id="reviews-grid"></div>';

        var grid = document.getElementById("reviews-grid");
        var msg = document.getElementById("reviews-grid-msg");
        var filterForm = document.getElementById("reviews-filter-form");
        var statusSelect = document.getElementById("reviews-status-filter");
        if (statusSelect) {
            statusSelect.value = listState.status;
        }

        function setMessage(text, isError) {
            msg.innerHTML = text ? '<p' + (isError ? ' role="alert"' : ' role="status" aria-live="polite"') + ">" + esc(text) + "</p>" : "";
        }

        function loadReviews() {
            setMessage("", false);
            grid.innerHTML = "<p>Loading reviews…</p>";
            var url = "/admin/reviews?offset=" + encodeURIComponent(String(listState.offset)) + "&limit=" + encodeURIComponent(String(listState.limit));
            if (listState.status) {
                url += "&status=" + encodeURIComponent(listState.status);
            }
            api(url).then(function (body) {
                if (body && body.error && body.error.code === "forbidden") {
                    grid.innerHTML = '<p role="alert">Your account does not have products access.</p>';
                    return;
                }
                var reviews = normalizeReviews(body && body.data && body.data.reviews);
                reviews = filterReviewsByProduct(reviews, productFilter);
                var html = '<table class="admin-table admin-table-list"><thead><tr>' +
                    '<th scope="col">Rating</th><th scope="col">Title</th><th scope="col">Product</th><th scope="col">Reviewer</th><th scope="col">Status</th><th scope="col">Submitted</th>';
                if (canWrite) {
                    html += '<th scope="col">Actions</th>';
                }
                html += "</tr></thead><tbody>";
                if (reviews.length === 0) {
                    html += emptyStateCell(canWrite ? 7 : 6, "No reviews found.");
                } else {
                    for (var i = 0; i < reviews.length; i++) {
                        var review = reviews[i];
                        var productHref = "/admin/products/" + encodeURIComponent(review.product_id || "");
                        var reviewLabel = esc(review.title || review.id || "Review");
                        html += '<tr data-review-id="' + esc(review.id || "") + '">' +
                            "<td>" + renderReviewRatingStars(review.rating) + "</td>" +
                            "<td><strong>" + reviewLabel + "</strong>" +
                            (review.body ? ('<p class="settings-scope-note">' + esc(review.body) + "</p>") : "") +
                            "</td>" +
                            '<td><a href="' + productHref + '" data-link>' + esc(review.product_id || "") + "</a></td>" +
                            "<td>" + esc(review.reviewer_name || review.customer_id || "—") + "</td>" +
                            "<td>" + renderReviewStatusBadge(review.status) + "</td>" +
                            "<td>" + esc(formatDate(review.created_at)) + "</td>";
                        if (canWrite) {
                            html += "<td>";
                            if (String(review.status || "").toLowerCase() === "pending") {
                                html += '<button type="button" class="review-approve-btn" data-review-id="' + esc(review.id || "") + '" aria-label="Approve review ' + reviewLabel + '">Approve</button> ';
                                html += '<button type="button" class="review-reject-btn" data-review-id="' + esc(review.id || "") + '" aria-label="Reject review ' + reviewLabel + '">Reject</button>';
                            } else if (String(review.status || "").toLowerCase() === "approved") {
                                html += '<span class="settings-scope-note">Visible on storefront</span>';
                            } else {
                                html += '<span class="settings-scope-note">Hidden from storefront</span>';
                            }
                            html += "</td>";
                        }
                        html += "</tr>";
                    }
                }
                html += "</tbody></table>";
                if (listState.offset > 0 || reviews.length >= listState.limit) {
                    html += '<div class="admin-pagination">' +
                        '<button type="button" id="reviews-prev-page"' + (listState.offset > 0 ? "" : " disabled") + ">Previous</button> " +
                        '<button type="button" id="reviews-next-page"' + (reviews.length >= listState.limit ? "" : " disabled") + ">Next</button>" +
                        "</div>";
                }
                grid.innerHTML = html;

                var prevBtn = document.getElementById("reviews-prev-page");
                if (prevBtn) {
                    prevBtn.addEventListener("click", function () {
                        listState.offset = Math.max(0, listState.offset - listState.limit);
                        loadReviews();
                    });
                }
                var nextBtn = document.getElementById("reviews-next-page");
                if (nextBtn) {
                    nextBtn.addEventListener("click", function () {
                        listState.offset += listState.limit;
                        loadReviews();
                    });
                }

                if (canWrite) {
                    var approveButtons = grid.querySelectorAll(".review-approve-btn");
                    for (var j = 0; j < approveButtons.length; j++) {
                        approveButtons[j].addEventListener("click", function (e) {
                            moderateReview(e.target.getAttribute("data-review-id"), "approve", setMessage, loadReviews);
                        });
                    }
                    var rejectButtons = grid.querySelectorAll(".review-reject-btn");
                    for (var k = 0; k < rejectButtons.length; k++) {
                        rejectButtons[k].addEventListener("click", function (e) {
                            confirmAdmin("Reject this review? It will be hidden from the storefront.").then(function (confirmed) {
                                if (!confirmed) {
                                    return;
                                }
                                moderateReview(e.target.getAttribute("data-review-id"), "reject", setMessage, loadReviews);
                            });
                        });
                    }
                }
            }).catch(function (err) {
                grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load reviews.")) + "</p>";
            });
        }

        filterForm.addEventListener("submit", function (e) {
            e.preventDefault();
            listState.status = filterForm.elements.status.value || "";
            listState.offset = 0;
            loadReviews();
        });

        loadReviews();
    }

    function moderateReview(reviewID, action, setMessage, reload) {
        if (!reviewID) {
            return;
        }
        setMessage(action === "approve" ? "Approving review…" : "Rejecting review…", false);
        api("/admin/reviews/" + encodeURIComponent(reviewID) + "/" + action, { method: "POST" }).then(function (body) {
            if (body && body.error) {
                setMessage(body.error.message || "Review moderation failed.", true);
                return;
            }
            setMessage(action === "approve" ? "Review approved." : "Review rejected.", false);
            reload();
        }).catch(function (err) {
            setMessage(extractErrorMessage(err, "Review moderation failed."), true);
        });
    }

    function setupProductExtensionsPanel(productID) {
        var panel = document.getElementById("product-extensions-panel");
        var msg = document.getElementById("product-extensions-msg");
        var form = document.getElementById("product-extensions-form");
        if (!panel || !msg || !form) {
            return;
        }
        if (!userHasPermission("extensions.read")) {
            panel.style.display = "none";
            return;
        }
        var canWrite = userHasPermission("extensions.write");

        function setMessage(text, isError) {
            msg.innerHTML = text ? '<p' + (isError ? ' role="alert"' : ' role="status" aria-live="polite"') + '>' + esc(text) + '</p>' : '';
        }

        panel.style.display = "";
        form.innerHTML = "<p>Loading extensions…</p>";
        setMessage("", false);

        Promise.all([
            api("/admin/extensions/fields?target_type=product"),
            api("/admin/products/" + encodeURIComponent(productID) + "/extensions")
        ]).then(function (results) {
            var fieldsBody = results[0] || {};
            var valuesBody = results[1] || {};
            if (fieldsBody.error && fieldsBody.error.code === "forbidden") {
                form.innerHTML = '<p role="alert">Your account does not have extensions access.</p>';
                return;
            }
            if (fieldsBody.error) {
                form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(fieldsBody, "Failed to load extension fields.")) + '</p>';
                return;
            }
            if (valuesBody.error) {
                form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(valuesBody, "Failed to load extension values.")) + '</p>';
                return;
            }

            var fields = filterProductExtensionFields(fieldsBody.data && fieldsBody.data.fields);
            if (!fields.length) {
                panel.style.display = "none";
                return;
            }

            var valueLookup = buildExtensionValueLookup(valuesBody.data && valuesBody.data.values);
            form.innerHTML = renderProductExtensionsForm(fields, valueLookup, canWrite);
            if (!canWrite) {
                var controls = form.querySelectorAll("input, select, textarea, button");
                for (var i = 0; i < controls.length; i++) {
                    controls[i].disabled = true;
                }
                form.insertAdjacentHTML("beforeend", '<p class="settings-scope-note">Your account can view extensions but cannot save changes without extensions write access.</p>');
                return;
            }

            form.addEventListener("submit", function (e) {
                e.preventDefault();
                setMessage("", false);
                var payload;
                try {
                    payload = collectExtensionValues(form);
                } catch (err) {
                    setMessage(extractErrorMessage(err, "Invalid extension value."), true);
                    return;
                }
                api("/admin/products/" + encodeURIComponent(productID) + "/extensions", {
                    method: "PUT",
                    body: JSON.stringify(payload)
                }).then(function (body) {
                    if (body && body.error) {
                        setMessage(body.error.message || "Failed to save extensions.", true);
                        return;
                    }
                    setMessage("Extensions saved.", false);
                }).catch(function (err) {
                    setMessage(extractErrorMessage(err, "Failed to save extensions."), true);
                });
            });
        }).catch(function (err) {
            form.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load extension fields.")) + '</p>';
        });
    }

    function filterProductExtensionFields(fields) {
        if (!Array.isArray(fields)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < fields.length; i++) {
            var field = fields[i] || {};
            if (String(field.visibility || "public").toLowerCase() === "private") {
                continue;
            }
            if (String(field.storage_mode || "stored").toLowerCase() === "computed") {
                continue;
            }
            // Plugin-only fields are not operator inputs. Leaving them in the
            // form makes Save Extensions reject the whole batch.
            var access = field.access || {};
            if (access.plugin_only_write) {
                continue;
            }
            if (!field.code) {
                continue;
            }
            out.push(field);
        }
        return out;
    }

    function buildExtensionValueLookup(values) {
        var lookup = {};
        if (!Array.isArray(values)) {
            return lookup;
        }
        for (var i = 0; i < values.length; i++) {
            var item = values[i] || {};
            if (item.field_code) {
                lookup[item.field_code] = item.value;
            }
        }
        return lookup;
    }

    function renderProductExtensionsForm(fields, valueLookup, canWrite) {
        var html = "";
        for (var i = 0; i < fields.length; i++) {
            html += renderExtensionFieldWidget(fields[i], valueLookup[fields[i].code]);
        }
        if (canWrite) {
            html += '<div class="admin-form-actions"><button type="submit">Save Extensions</button></div>';
        }
        return html;
    }

    function renderExtensionFieldWidget(field, value) {
        var code = field.code || "";
        var label = esc(field.label || code);
        var desc = field.description ? '<span class="settings-scope-note">' + esc(field.description) + '</span>' : '';
        var required = field.validation && field.validation.required;
        var reqAttr = required ? " required" : "";
        var type = String(field.type || "string").toLowerCase();
        var attrs = ' data-extension-field="' + esc(code) + '" data-extension-type="' + esc(type) + '"';
        if (value == null) {
            value = "";
        }

        if (type === "bool") {
            var checked = value === true || value === "true" ? " checked" : "";
            return '<div class="extension-field">' +
                '<label><input type="checkbox"' + attrs + checked + reqAttr + '> ' + label + '</label>' +
                desc + '</div>';
        }
        if (type === "enum") {
            var options = (field.validation && field.validation.options) || [];
            var html = '<div class="extension-field"><label>' + label + '<select' + attrs + reqAttr + '>';
            if (!required) {
                html += '<option value="">—</option>';
            }
            for (var i = 0; i < options.length; i++) {
                var opt = options[i];
                var sel = String(value) === String(opt) ? " selected" : "";
                html += '<option value="' + esc(String(opt)) + '"' + sel + '>' + esc(String(opt)) + '</option>';
            }
            html += '</select></label>' + desc + '</div>';
            return html;
        }
        if (type === "int" || type === "money") {
            var min = field.validation && field.validation.min != null ? ' min="' + esc(String(field.validation.min)) + '"' : "";
            var max = field.validation && field.validation.max != null ? ' max="' + esc(String(field.validation.max)) + '"' : "";
            return '<div class="extension-field"><label>' + label +
                '<input type="number" step="1"' + attrs + ' value="' + esc(value === "" ? "" : String(value)) + '"' + min + max + reqAttr + '></label>' +
                desc + '</div>';
        }
        if (type === "json") {
            var jsonText = "";
            if (value !== "" && value != null) {
                jsonText = typeof value === "string" ? value : JSON.stringify(value, null, 2);
            }
            return '<div class="extension-field"><label>' + label +
                '<textarea rows="4"' + attrs + reqAttr + '>' + esc(jsonText) + '</textarea></label>' +
                desc + '</div>';
        }
        if (type === "date") {
            return '<div class="extension-field"><label>' + label +
                '<input type="date"' + attrs + ' value="' + esc(String(value)) + '"' + reqAttr + '></label>' +
                desc + '</div>';
        }
        if (type === "datetime") {
            return '<div class="extension-field"><label>' + label +
                '<input type="text"' + attrs + ' value="' + esc(String(value)) + '" placeholder="YYYY-MM-DDTHH:MM:SSZ"' + reqAttr + '></label>' +
                desc + '</div>';
        }
        var maxLen = field.validation && field.validation.max;
        if (maxLen != null && maxLen > 200) {
            return '<div class="extension-field"><label>' + label +
                '<textarea rows="3"' + attrs + reqAttr + '>' + esc(String(value)) + '</textarea></label>' +
                desc + '</div>';
        }
        return '<div class="extension-field"><label>' + label +
            '<input type="text"' + attrs + ' value="' + esc(String(value)) + '"' + reqAttr + '></label>' +
            desc + '</div>';
    }

    function collectExtensionValues(form) {
        var nodes = form.querySelectorAll("[data-extension-field]");
        var values = [];
        for (var i = 0; i < nodes.length; i++) {
            var el = nodes[i];
            var code = el.getAttribute("data-extension-field");
            var type = el.getAttribute("data-extension-type") || "string";
            var v;
            if (type === "bool") {
                v = !!el.checked;
                values.push({ field_code: code, value: v });
                continue;
            }
            if (type === "int" || type === "money") {
                var numRaw = String(el.value || "").trim();
                if (numRaw === "") {
                    continue;
                }
                v = Number(numRaw);
                values.push({ field_code: code, value: v });
                continue;
            }
            if (type === "json") {
                var jsonRaw = String(el.value || "").trim();
                if (jsonRaw === "") {
                    continue;
                }
                try {
                    v = JSON.parse(jsonRaw);
                } catch (parseErr) {
                    throw { error: { message: "Invalid JSON for extension field " + code + "." } };
                }
                values.push({ field_code: code, value: v });
                continue;
            }
            v = el.value;
            if (String(v).trim() === "" && type !== "string" && type !== "enum" && type !== "date" && type !== "datetime") {
                continue;
            }
            values.push({ field_code: code, value: v });
        }
        return { values: values };
    }

    var extensionFieldTargetTypes = [
        { value: "", label: "All scopes" },
        { value: "product", label: "Product" },
        { value: "variant", label: "Variant" },
        { value: "cart_item", label: "Cart item" },
        { value: "order_item", label: "Order item" },
        { value: "customer", label: "Customer" },
        { value: "pdp", label: "Product page (computed)" },
        { value: "plp_item", label: "Product card in lists (computed)" },
        { value: "cart_view", label: "Cart page (computed)" },
        { value: "checkout_view", label: "Checkout page (computed)" }
    ];

    // Field types in plain words; the value is what the API stores.
    var extensionFieldTypeOptions = [
        { value: "string", label: "Text" },
        { value: "int", label: "Whole number" },
        { value: "bool", label: "Yes / No" },
        { value: "enum", label: "List of options" },
        { value: "money", label: "Money" },
        { value: "date", label: "Date" },
        { value: "datetime", label: "Date and time" },
        { value: "json", label: "Structured data (JSON, for plugins)" }
    ];

    // EXTENSION_FIELD_HINTS explain the field form's choices (PR-1906e).
    var EXTENSION_FIELD_HINTS = {
        type: "Text, a whole number, Yes / No, or one of a list of options (fill in the options below). Money is a whole number in the smallest currency unit (1999 = 19.99). Structured data is for plugins.",
        scope: "Where the field belongs. Product and Variant: you fill it in on the product form. Customer: kept per customer account. Cart item and Order item: one line of a cart or an order, set by the shop or a plugin. The computed scopes (product page, product card, cart page, checkout page) are values a plugin works out for display.",
        visibility: "Public: the storefront and the public API can show it. Private: only the admin and plugins see it; it is left out of shop pages and public API answers.",
        storage: "Stored: the value is saved where it is entered. Computed: a plugin works it out when needed and nothing is saved, so no value can be typed in. Snapshot: for cart items, the value is copied onto the order line when the order is placed, so later changes do not alter past orders."
    };

    var extensionFieldFormTargetTypes = extensionFieldTargetTypes.filter(function (item) {
        return item.value !== "";
    });

    function renderExtensionFieldsGrid(container) {
        container.innerHTML =
            "<h2>Extension Fields</h2>" +
            "<p class=\"settings-scope-note\">Extension fields add your own fields where the shop has none — for example a warranty period on products, an engraving text kept with a cart line, or an internal supplier code. " +
            "Create a field here, then fill it in where it belongs: in the Extensions section of the product form and of each variant (" + adminScreenLink("/admin/products") + "). " +
            "Fields a plugin adds appear here too.</p>" +
            "<div id=\"extension-fields-grid\"></div>";

        var grid = document.getElementById("extension-fields-grid");
        var scopeFilter = "";

        function loadGrid() {
            var query = "/admin/extensions/fields?include_private=true";
            if (scopeFilter) {
                query += "&target_type=" + encodeURIComponent(scopeFilter);
            }
            api(query).then(function (body) {
                if (body && body.error && body.error.code === "forbidden") {
                    grid.innerHTML = "<p role=\"alert\">Your account does not have extensions access.</p>";
                    return;
                }
                if (body && body.error) {
                    grid.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(body, "Failed to load extension fields.")) + "</p>";
                    return;
                }
                var fields = body && body.data && body.data.fields;
                if (!Array.isArray(fields)) {
                    grid.innerHTML = "<p role=\"alert\">Failed to load extension fields.</p>";
                    return;
                }

                var html = "";
                if (userHasPermission("extensions.write")) {
                    html += "<div style=\"margin-bottom:1rem\"><a class=\"button\" href=\"/admin/settings/extension-fields/new\" data-link id=\"new-extension-field-btn\">New Extension Field</a></div>";
                }
                html += "<label>Filter by scope <select id=\"extension-field-scope-filter\">";
                for (var fi = 0; fi < extensionFieldTargetTypes.length; fi++) {
                    var opt = extensionFieldTargetTypes[fi];
                    html += "<option value=\"" + esc(opt.value) + "\"" + (opt.value === scopeFilter ? " selected" : "") + ">" + esc(opt.label) + "</option>";
                }
                html += "</select></label>";
                html += "<table class='admin-table admin-table-list' style=\"margin-top:1rem\"><thead><tr>" +
                    "<th>Code</th><th>Label</th><th>Type</th><th>Scope</th><th>Visibility</th><th>Storage</th>" +
                    "</tr></thead><tbody>";
                if (fields.length === 0) {
                    html += emptyStateCell(6, "No extension fields defined.");
                } else {
                    for (var i = 0; i < fields.length; i++) {
                        var field = fields[i] || {};
                        var editHref = "/admin/settings/extension-fields/" + encodeURIComponent(field.code || "");
                        html += "<tr>" +
                            "<td><a href=\"" + editHref + "\" data-link>" + esc(field.code || "") + "</a></td>" +
                            "<td>" + esc(field.label || "") + "</td>" +
                            "<td>" + esc(field.type || "") + "</td>" +
                            "<td>" + esc(field.scope || "") + "</td>" +
                            "<td>" + esc(field.visibility || "public") + "</td>" +
                            "<td>" + esc(field.storage_mode || "stored") + "</td>" +
                            "</tr>";
                    }
                }
                html += "</tbody></table>";
                grid.innerHTML = html;

                var filterEl = document.getElementById("extension-field-scope-filter");
                if (filterEl) {
                    filterEl.addEventListener("change", function () {
                        scopeFilter = filterEl.value;
                        loadGrid();
                    });
                }
            }).catch(function (err) {
                grid.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Failed to load extension fields.")) + "</p>";
            });
        }

        if (!userHasPermission("extensions.read")) {
            grid.innerHTML = "<p role=\"alert\">Your account does not have extensions access.</p>";
            return;
        }
        loadGrid();
    }

    function renderExtensionFieldFormFields(field) {
        var fieldType = field ? (field.type || "string") : "string";
        var scope = field ? (field.scope || "product") : "product";
        var visibility = field ? (field.visibility || "public") : "public";
        var storageMode = field ? (field.storage_mode || "stored") : "stored";
        var required = field && field.validation ? !!field.validation.required : false;
        var options = field && field.validation && Array.isArray(field.validation.options)
            ? field.validation.options.join(", ")
            : "";

        var html = "";
        if (!field) {
            html += "<label>Code<input name=\"code\" value=\"\" required placeholder=\"acme.gift.wrap_level\"></label>" +
                "<p class=\"settings-scope-note\">Use a namespaced code: lowercase segments separated by dots (e.g. <code>vendor.field_name</code>).</p>";
        } else {
            html += "<p><strong>Code:</strong> <code>" + esc(field.code || "") + "</code></p>";
        }
        html += "<label>Label<input name=\"label\" value=\"" + esc(field ? (field.label || "") : "") + "\" required></label>" +
            "<label>Description<textarea name=\"description\" rows=\"2\">" + esc(field ? (field.description || "") : "") + "</textarea></label>" +
            "<label>Type<select name=\"type\">";
        for (var ti = 0; ti < extensionFieldTypeOptions.length; ti++) {
            var t = extensionFieldTypeOptions[ti];
            html += "<option value=\"" + esc(t.value) + "\"" + (fieldType === t.value ? " selected" : "") + ">" + esc(t.label) + "</option>";
        }
        html += "</select></label>" +
            "<small class=\"admin-form-hint\">" + EXTENSION_FIELD_HINTS.type + "</small>" +
            "<label>Scope<select name=\"target_type\">";
        for (var si = 0; si < extensionFieldFormTargetTypes.length; si++) {
            var scopeOpt = extensionFieldFormTargetTypes[si];
            html += "<option value=\"" + esc(scopeOpt.value) + "\"" + (scope === scopeOpt.value ? " selected" : "") + ">" + esc(scopeOpt.label) + "</option>";
        }
        html += "</select></label>" +
            "<small class=\"admin-form-hint\">" + EXTENSION_FIELD_HINTS.scope + "</small>" +
            "<label>Visibility<select name=\"visibility\">" +
            "<option value=\"public\"" + (visibility === "public" ? " selected" : "") + ">Public</option>" +
            "<option value=\"private\"" + (visibility === "private" ? " selected" : "") + ">Private</option>" +
            "</select></label>" +
            "<small class=\"admin-form-hint\">" + EXTENSION_FIELD_HINTS.visibility + "</small>" +
            "<label>Storage mode<select name=\"storage_mode\">" +
            "<option value=\"stored\"" + (storageMode === "stored" ? " selected" : "") + ">Stored</option>" +
            "<option value=\"computed\"" + (storageMode === "computed" ? " selected" : "") + ">Computed</option>" +
            "<option value=\"snapshot\"" + (storageMode === "snapshot" ? " selected" : "") + ">Snapshot</option>" +
            "</select></label>" +
            "<small class=\"admin-form-hint\">" + EXTENSION_FIELD_HINTS.storage + "</small>" +
            "<label>Options for a list, comma-separated<input name=\"options\" value=\"" + esc(options) + "\"></label>" +
            "<label><input type=\"checkbox\" name=\"required\"" + (required ? " checked" : "") + "> Required</label>" +
            "<div style=\"margin-top:1rem\"><button type=\"submit\">Save</button>" +
            (field && userHasPermission("extensions.write") ? " <button type=\"button\" id=\"delete-extension-field-btn\" class=\"admin-button-danger\">Delete</button>" : "") +
            "</div>";
        return html;
    }

    function parseExtensionFieldOptions(raw) {
        if (!raw) {
            return [];
        }
        return raw.split(",").map(function (part) { return part.trim(); }).filter(function (part) { return part !== ""; });
    }

    function extensionFieldAccessPayload(existingField) {
        var access = existingField && existingField.access ? existingField.access : {};
        return {
            read_roles: Array.isArray(access.read_roles) ? access.read_roles.slice() : [],
            write_roles: Array.isArray(access.write_roles) ? access.write_roles.slice() : [],
            plugin_only_write: !!access.plugin_only_write
        };
    }

    function buildExtensionFieldPayload(form, fieldCode, existingField) {
        var validation = {
            required: form.elements.required.checked,
            options: parseExtensionFieldOptions(form.elements.options.value)
        };
        if (existingField && existingField.validation) {
            if (existingField.validation.min != null) {
                validation.min = existingField.validation.min;
            }
            if (existingField.validation.max != null) {
                validation.max = existingField.validation.max;
            }
            if (existingField.validation.regex) {
                validation.regex = existingField.validation.regex;
            }
        }
        var payload = {
            label: form.elements.label.value,
            description: form.elements.description.value,
            type: form.elements.type.value,
            target_type: form.elements.target_type.value,
            visibility: form.elements.visibility.value,
            storage_mode: form.elements.storage_mode.value,
            access: extensionFieldAccessPayload(existingField),
            validation: validation
        };
        if (!fieldCode) {
            payload.code = form.elements.code.value;
        }
        return payload;
    }

    function renderExtensionFieldCreate(container) {
        renderExtensionFieldForm(container, null);
    }

    function renderExtensionFieldEdit(container, fieldCode) {
        renderExtensionFieldForm(container, fieldCode);
    }

    function renderExtensionFieldForm(container, fieldCode) {
        var title = fieldCode ? "Edit Extension Field" : "New Extension Field";
        container.innerHTML =
            "<p class=\"admin-back\"><a href=\"/admin/settings/extension-fields\" data-link>Back to extension fields</a></p>" +
            "<h2>" + title + "</h2>" +
            "<div id=\"extension-field-form-msg\"></div>" +
            "<form id=\"extension-field-form\"><p>Loading…</p></form>";

        var msg = document.getElementById("extension-field-form-msg");
        var form = document.getElementById("extension-field-form");

        if (!userHasPermission("extensions.read")) {
            form.innerHTML = "<p role=\"alert\">Your account does not have extensions access.</p>";
            return;
        }
        if (!fieldCode && !userHasPermission("extensions.write")) {
            form.innerHTML = "<p role=\"alert\">Your account does not have extensions write access.</p>";
            return;
        }

        function bindForm(field) {
            form.innerHTML = renderExtensionFieldFormFields(field);
            if (fieldCode && !userHasPermission("extensions.write")) {
                var controls = form.querySelectorAll("input, select, textarea, button");
                for (var i = 0; i < controls.length; i++) {
                    controls[i].disabled = true;
                }
                form.insertAdjacentHTML("beforeend", "<p class=\"settings-scope-note\">Read-only — extensions write access required to edit definitions.</p>");
                return;
            }

            form.addEventListener("submit", function (e) {
                e.preventDefault();
                var payload = buildExtensionFieldPayload(form, fieldCode, field);
                var method = fieldCode ? "PUT" : "POST";
                var url = fieldCode
                    ? "/admin/extensions/fields/" + encodeURIComponent(fieldCode)
                    : "/admin/extensions/fields";
                api(url, { method: method, body: JSON.stringify(payload) }).then(function (body) {
                    if (body && body.error) {
                        msg.innerHTML = "<p role=\"alert\">" + esc(body.error.message || "Save failed.") + "</p>";
                        return;
                    }
                    navigateTo("/admin/settings/extension-fields");
                }).catch(function (err) {
                    msg.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Save failed.")) + "</p>";
                });
            });

            if (fieldCode && userHasPermission("extensions.write")) {
                var deleteBtn = document.getElementById("delete-extension-field-btn");
                if (deleteBtn) {
                    deleteBtn.addEventListener("click", function () {
                        confirmAdmin("Delete extension field \"" + fieldCode + "\"? Existing values may become orphaned.").then(function (confirmed) {
                            if (!confirmed) {
                                return;
                            }
                            api("/admin/extensions/fields/" + encodeURIComponent(fieldCode), { method: "DELETE" }).then(function (body) {
                                if (body && body.error) {
                                    msg.innerHTML = "<p role=\"alert\">" + esc(body.error.message || "Failed to delete extension field.") + "</p>";
                                    return;
                                }
                                navigateTo("/admin/settings/extension-fields");
                            }).catch(function (err) {
                                msg.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Failed to delete extension field.")) + "</p>";
                            });
                        });
                    });
                }
            }
        }

        if (!fieldCode) {
            bindForm(null);
            return;
        }

        api("/admin/extensions/fields/" + encodeURIComponent(fieldCode) + "?include_private=true").then(function (body) {
            if (body && body.error && body.error.code === "forbidden") {
                form.innerHTML = "<p role=\"alert\">Your account does not have extensions access.</p>";
                return;
            }
            if (body && body.error) {
                form.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(body, "Failed to load extension field.")) + "</p>";
                return;
            }
            var field = body && body.data && body.data.field;
            if (!field) {
                form.innerHTML = "<p role=\"alert\">Extension field not found.</p>";
                return;
            }
            bindForm(field);
        }).catch(function (err) {
            form.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Failed to load extension field.")) + "</p>";
        });
    }

    function setupProductReviewsPanel(productID) {
        var panel = document.getElementById("product-reviews-panel");
        var msg = document.getElementById("product-reviews-msg");
        var body = document.getElementById("product-reviews-body");
        if (!panel || !msg || !body) {
            return;
        }
        panel.style.display = "";
        if (!userHasPermission("products.read")) {
            body.innerHTML = '<p role="alert">Your account does not have products access.</p>';
            return;
        }

        body.innerHTML = "<p>Loading reviews…</p>";
        api("/admin/reviews?offset=0&limit=100").then(function (res) {
            if (res && res.error && res.error.code === "forbidden") {
                body.innerHTML = '<p role="alert">Your account does not have products access.</p>';
                return;
            }
            var reviews = filterReviewsByProduct(normalizeReviews(res && res.data && res.data.reviews), productID);
            var pending = 0;
            var approved = 0;
            for (var i = 0; i < reviews.length; i++) {
                var status = String(reviews[i].status || "").toLowerCase();
                if (status === "pending") {
                    pending += 1;
                } else if (status === "approved") {
                    approved += 1;
                }
            }
            var html = '<p><strong>' + esc(String(approved)) + "</strong> approved";
            if (pending > 0) {
                html += ', <strong>' + esc(String(pending)) + "</strong> pending moderation";
            }
            html += ".</p>";
            html += '<p><a href="/admin/catalog/reviews?product=' + encodeURIComponent(productID) + '" data-link>Moderate product reviews</a></p>';
            if (reviews.length === 0) {
                html += '<p class="settings-scope-note">No reviews submitted for this product yet.</p>';
            } else {
                html += '<table class="admin-table"><thead><tr><th scope="col">Rating</th><th scope="col">Title</th><th scope="col">Status</th><th scope="col">Submitted</th></tr></thead><tbody>';
                var previewLimit = 5;
                for (var j = 0; j < reviews.length && j < previewLimit; j++) {
                    var review = reviews[j];
                    html += "<tr>" +
                        "<td>" + renderReviewRatingStars(review.rating) + "</td>" +
                        "<td>" + esc(review.title || review.id || "") + "</td>" +
                        "<td>" + renderReviewStatusBadge(review.status) + "</td>" +
                        "<td>" + esc(formatDate(review.created_at)) + "</td>" +
                        "</tr>";
                }
                html += "</tbody></table>";
                if (reviews.length > previewLimit) {
                    html += '<p class="settings-scope-note">Showing ' + esc(String(previewLimit)) + " of " + esc(String(reviews.length)) + ' reviews. Open moderation for the full list.</p>';
                }
            }
            body.innerHTML = html;
        }).catch(function (err) {
            body.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load product reviews.")) + "</p>";
        });
    }

    function renderPagesGrid(container) {
        container.innerHTML = pageHeader('Pages', '<a class="button" href="/admin/content/pages/new" data-link id="new-page-btn">New Page</a>') + '<div id="pages-grid"></div>';

        var grid = document.getElementById("pages-grid");
        api("/admin/pages?offset=0&limit=50").then(function (body) {
            if (body && body.error && body.error.code === "forbidden") {
                grid.innerHTML = '<p role="alert">Your account does not have pages access.</p>';
                return;
            }

            var pagesRaw = body && body.data && body.data.pages;
            if (!Array.isArray(pagesRaw)) {
                grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Failed to load pages.')) + '</p>';
                return;
            }

            var pages = normalizePages(pagesRaw);
            var html = '';
            html += '<table class="admin-table admin-table-list"><thead><tr>' +
                '<th>Title</th><th>Slug</th><th>Language</th><th>Status</th><th>Updated</th>' +
                '</tr></thead><tbody>';

            if (pages.length === 0) {
                html += emptyStateCell(5, "No pages found.");
            } else {
                for (var i = 0; i < pages.length; i++) {
                    var page = pages[i];
                    var editHref = '/admin/content/pages/' + encodeURIComponent(page.id || '');
                    html += '<tr>' +
                        '<td><a href="' + editHref + '" data-link>' + esc(page.title || page.slug || page.id || '') + '</a></td>' +
                        '<td>' + esc(page.slug || '') + '</td>' +
                        '<td>' + esc(page.language || '—') + '</td>' +
                        '<td>' + statusBadge(page.is_active ? 'active' : 'draft') + '</td>' +
                        '<td>' + esc(formatDate(page.updated_at)) + '</td>' +
                        '</tr>';
                }
            }

            html += '</tbody></table>';
            grid.innerHTML = html;
        }).catch(function (err) {
            grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load pages.')) + '</p>';
        });
    }

    function renderPageCreate(container) {
        renderPageForm(container, null);
    }

    function renderPageEdit(container, pageID) {
        renderPageForm(container, pageID);
    }

    function renderPageFormFields(page) {
        var defaultLanguage = page ? (page.language || '') : (adminScope.language || '');
        var isActive = page ? !!page.is_active : true;
        return '' +
            '<label>Title<input name="title" value="' + esc(page ? (page.title || '') : '') + '" required></label>' +
            '<label>Slug<input name="slug" value="' + esc(page ? (page.slug || '') : '') + '" required></label>' +
            '<label>Language<input name="language" value="' + esc(defaultLanguage) + '" placeholder="e.g. en, fr (blank = default)"></label>' +
            '<label>Body<textarea name="content" rows="12">' + esc(page ? (page.content || '') : '') + '</textarea></label>' +
            '<label><input type="checkbox" name="is_active"' + (isActive ? ' checked' : '') + '> Active</label>' +
            '<div style="margin-top:1rem"><button type="submit">Save</button>' +
            (page ? ' <button type="button" id="delete-page-btn" class="admin-button-danger">Delete</button>' : '') +
            '</div>';
    }

    function renderPageForm(container, pageID) {
        var title = pageID ? 'Edit Page' : 'New Page';
        container.innerHTML =
            '<p class="admin-back"><a href="/admin/content/pages" data-link>Back to pages</a></p>' +
            '<h2>' + title + '</h2>' +
            '<div id="page-form-msg"></div>' +
            '<form id="page-form"><p>Loading…</p></form>' +
            (pageID ? '<section style="margin-top:2rem"><h3>Content blocks</h3>' +
                '<p class="settings-scope-note">Blocks render on this page in addition to the body above.</p>' +
                '<div id="page-block-placements"></div></section>' : '');

        var msg = document.getElementById('page-form-msg');
        var form = document.getElementById('page-form');

        function bindForm(page) {
            form.innerHTML = renderPageFormFields(page);

            form.addEventListener('submit', function (e) {
                e.preventDefault();
                var payload = {
                    title: form.elements.title.value,
                    slug: form.elements.slug.value,
                    language: form.elements.language.value,
                    content: form.elements.content.value,
                    is_active: form.elements.is_active.checked
                };
                var method = pageID ? 'PUT' : 'POST';
                var url = pageID ? '/admin/pages/' + encodeURIComponent(pageID) : '/admin/pages';
                api(url, { method: method, body: JSON.stringify(payload) }).then(function (body) {
                    if (body && body.error) {
                        msg.innerHTML = '<p role="alert">' + esc(body.error.message || 'Save failed.') + '</p>';
                        return;
                    }
                    msg.innerHTML = '<p>Saved.</p>';
                    var savedPage = normalizePage(body && body.data && body.data.page);
                    if (!pageID && savedPage && savedPage.id) {
                        navigateTo('/admin/content/pages/' + encodeURIComponent(savedPage.id));
                    }
                }).catch(function (err) {
                    msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Save failed.')) + '</p>';
                });
            });

            if (pageID) {
                var deleteBtn = document.getElementById('delete-page-btn');
                if (deleteBtn) {
                    deleteBtn.addEventListener('click', function () {
                        confirmAdmin('Delete ' + (page.title || page.slug || page.id) + '?').then(function (confirmed) {
                            if (!confirmed) {
                                return;
                            }
                            api('/admin/pages/' + encodeURIComponent(pageID), { method: 'DELETE' }).then(function (body) {
                                if (body && body.error) {
                                    msg.innerHTML = '<p role="alert">' + esc(body.error.message || 'Failed to delete page.') + '</p>';
                                    return;
                                }
                                navigateTo('/admin/content/pages');
                            }).catch(function (err) {
                                msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to delete page.')) + '</p>';
                            });
                        });
                    });
                }
            }
        }

        if (!pageID) {
            bindForm(null);
            return;
        }

        api('/admin/pages?offset=0&limit=100').then(function (body) {
            if (body && body.error && body.error.code === 'forbidden') {
                msg.innerHTML = '<p role="alert">Your account does not have pages access.</p>';
                form.innerHTML = '';
                return;
            }
            var pagesRaw = body && body.data && body.data.pages;
            if (!Array.isArray(pagesRaw)) {
                msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Failed to load page.')) + '</p>';
                form.innerHTML = '';
                return;
            }
            var pages = normalizePages(pagesRaw);
            var page = null;
            for (var i = 0; i < pages.length; i++) {
                if (pages[i].id === pageID) {
                    page = pages[i];
                    break;
                }
            }
            if (!page) {
                msg.innerHTML = '<p role="alert">Page not found.</p>';
                form.innerHTML = '';
                return;
            }
            bindForm(page);
            mountBlockPlacementsPanel(document.getElementById("page-block-placements"), "page", pageID);
        }).catch(function (err) {
            msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load page.')) + '</p>';
            form.innerHTML = '';
        });
    }

    function renderStoresGrid(container) {
        var canWrite = userHasPermission("settings.write");
        container.innerHTML = pageHeader('Stores', canWrite ? '<button type="button" id="stores-add-toggle">Add store</button>' : '') +
            '<div id="stores-msg"></div><div id="stores-editor" hidden></div><div id="stores-grid"></div>';
        var addToggle = document.getElementById("stores-add-toggle");
        if (addToggle) {
            addToggle.addEventListener("click", function () {
                renderStoreEditorForm(container, null);
            });
        }

        var grid = document.getElementById("stores-grid");
        api("/admin/stores").then(function (body) {
            if (body && body.error && body.error.code === "forbidden") {
                grid.innerHTML = '<p role="alert">Your account does not have stores access.</p>';
                return;
            }

            var storesRaw = body && body.data && body.data.stores;
            if (!Array.isArray(storesRaw)) {
                grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Failed to load stores.')) + '</p>';
                return;
            }

            var stores = normalizeStores(storesRaw);
            var html = '<table class="admin-table admin-table-list"><thead><tr>' +
                '<th>Name</th><th>Code</th><th>Domain</th><th>Language</th><th>Currency</th><th>Default</th>' +
                (canWrite ? '<th>Actions</th>' : '') +
                '</tr></thead><tbody>';

            if (stores.length === 0) {
                html += emptyStateCell(canWrite ? 7 : 6, canWrite ? "No stores yet. Use Add store to create one." : "No stores found.");
            } else {
                for (var i = 0; i < stores.length; i++) {
                    var store = stores[i];
                    html += '<tr>' +
                        '<td>' + esc(store.name || store.code || store.id || '') + '</td>' +
                        '<td>' + esc(store.code || '') + '</td>' +
                        '<td>' + esc(store.domain || '') + '</td>' +
                        '<td>' + esc((store.language || '') + (store.extra_languages && store.extra_languages.length ? ' (+ ' + store.extra_languages.join(', ') + ')' : '')) + '</td>' +
                        '<td>' + esc(store.currency || '') + '</td>' +
                        '<td>' + esc(store.is_default ? 'Yes' : 'No') + '</td>' +
                        (canWrite ? '<td><button type="button" class="stores-edit-btn" data-store-id="' + esc(store.id || '') + '">Edit</button> ' +
                            '<button type="button" class="stores-copy-btn secondary" data-store-id="' + esc(store.id || '') + '">Copy</button></td>' : '') +
                        '</tr>';
                }
            }

            html += '</tbody></table>';
            grid.innerHTML = html;
            if (!canWrite) {
                return;
            }
            var editButtons = grid.querySelectorAll('.stores-edit-btn');
            for (var b = 0; b < editButtons.length; b++) {
                editButtons[b].addEventListener('click', function () {
                    renderStoreEditorForm(container, findStoreByID(stores, this.getAttribute('data-store-id')));
                });
            }
            var copyButtons = grid.querySelectorAll('.stores-copy-btn');
            for (var c = 0; c < copyButtons.length; c++) {
                copyButtons[c].addEventListener('click', function () {
                    renderStoreCopyForm(container, findStoreByID(stores, this.getAttribute('data-store-id')));
                });
            }
            var editID = adminQueryParam("edit");
            if (editID && findStoreByID(stores, editID)) {
                renderStoreEditorForm(container, findStoreByID(stores, editID));
            }
        }).catch(function (err) {
            grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load stores.')) + '</p>';
        });
    }

    // renderStoreEditorForm opens the Settings → Store fields on the Stores
    // screen (PR-1970). store null adds a store; saving reloads the list and
    // the header store switcher.
    function renderStoreEditorForm(container, store) {
        var host = document.getElementById("stores-editor");
        if (!host || !storeInfoUI) {
            return;
        }
        var title = store ? 'Edit store ' + (store.name || store.code || store.id || '') : 'Add store';
        host.innerHTML = '<section><h3>' + esc(title) + '</h3><form id="stores-editor-form">' +
            storeInfoUI.generalStoreFieldsHTML() +
            '<div class="admin-form-actions"><button type="submit">Save store</button> ' +
            '<button type="button" class="secondary" id="stores-editor-cancel">Cancel</button></div>' +
            '</form></section>';
        host.hidden = false;
        var form = document.getElementById("stores-editor-form");
        storeInfoUI.applyGeneralStoreValues({
            code: form.elements.code,
            name: form.elements.name,
            domain: form.elements.domain,
            country: form.elements.country,
            language: form.elements.language,
            extra_languages: form.elements.extra_languages,
            currency: form.elements.currency,
            is_default: form.elements.is_default
        }, store || {});
        form.elements.code.focus();
        document.getElementById("stores-editor-cancel").addEventListener("click", function () {
            clearStoreEditQuery();
            host.hidden = true;
            host.innerHTML = '';
        });
        form.addEventListener("submit", function (e) {
            e.preventDefault();
            var payload = storeInfoUI.buildGeneralStorePutBody({
                code: form.elements.code.value,
                name: form.elements.name.value,
                domain: form.elements.domain.value,
                country: form.elements.country.value,
                language: form.elements.language.value,
                extra_languages: form.elements.extra_languages.value,
                currency: form.elements.currency.value,
                is_default: !!form.elements.is_default.checked
            });
            var target = storeInfoUI.storeSaveRequest(store && store.id);
            var submit = form.querySelector('button[type="submit"]');
            submit.disabled = true;
            api(target.path, { method: target.method, body: JSON.stringify(payload) }).then(function (response) {
                submit.disabled = false;
                if (response && response.error) {
                    setSettingsMessage('stores-msg', extractErrorMessage(response, 'Failed to save store.'), true);
                    return;
                }
                clearStoreEditQuery();
                renderStoresGrid(container);
                setSettingsMessage('stores-msg', 'Store saved.', false);
                loadContextSwitcherData();
            }).catch(function (err) {
                submit.disabled = false;
                setSettingsMessage('stores-msg', extractErrorMessage(err, 'Failed to save store.'), true);
            });
        });
    }

    // renderStoreCopyForm copies a store's settings into a new store
    // (PR-1986): the admin types the new code, the server copies the store
    // record and its per-store settings, then the copy opens in the editor.
    function renderStoreCopyForm(container, source) {
        var host = document.getElementById("stores-editor");
        if (!host || !source || !storeInfoUI) {
            return;
        }
        clearStoreEditQuery();
        host.innerHTML = '<section><h3>' + esc('Copy store ' + (source.name || source.code || source.id || '')) + '</h3>' +
            '<p class="settings-scope-note">Copies the store settings: country, language, currency, store information, addresses, tax IDs, site identity, email templates, and shipping and payment method settings. Prices and products are not copied. The copy has no domain and is not the default store.</p>' +
            '<form id="stores-copy-form">' + storeInfoUI.storeCopyFieldsHTML(source.name || '') +
            '<div class="admin-form-actions"><button type="submit">Copy store</button> ' +
            '<button type="button" class="secondary" id="stores-copy-cancel">Cancel</button></div>' +
            '</form></section>';
        host.hidden = false;
        var form = document.getElementById("stores-copy-form");
        form.elements.code.focus();
        document.getElementById("stores-copy-cancel").addEventListener("click", function () {
            host.hidden = true;
            host.innerHTML = '';
        });
        form.addEventListener("submit", function (e) {
            e.preventDefault();
            var req = storeInfoUI.storeCopyRequest(source.id, {
                code: form.elements.code.value,
                name: form.elements.name.value
            });
            var submit = form.querySelector('button[type="submit"]');
            submit.disabled = true;
            api(req.path, { method: req.method, body: JSON.stringify(req.body) }).then(function (response) {
                submit.disabled = false;
                if (response && response.error) {
                    setSettingsMessage('stores-msg', extractErrorMessage(response, 'Failed to copy store.'), true);
                    return;
                }
                var copied = normalizeStore(response && response.data && response.data.store);
                if (copied && copied.id) {
                    history.replaceState(null, "", storeInfoUI.storeEditHref(copied.id));
                }
                renderStoresGrid(container);
                setSettingsMessage('stores-msg', 'Store copied. Check its settings, for example the country, and save.', false);
                loadContextSwitcherData();
            }).catch(function (err) {
                submit.disabled = false;
                setSettingsMessage('stores-msg', extractErrorMessage(err, 'Failed to copy store.'), true);
            });
        });
    }

    // clearStoreEditQuery drops ?edit= so a reload of the list after save or
    // cancel does not reopen the editor.
    function clearStoreEditQuery() {
        if (adminQueryParam("edit")) {
            history.replaceState(null, "", location.pathname);
        }
    }

    // storeEditLinkCell links a Domains / Languages / Currencies row to the
    // store editor on the Stores screen (PR-1971).
    function storeEditLinkCell(store, canWrite) {
        if (!canWrite) {
            return '';
        }
        return '<td><a href="' + esc(storeInfoUI ? storeInfoUI.storeEditHref(store.id) : '/admin/store') + '" data-link>Edit</a></td>';
    }

    function renderStoreDomainsPage(container) {
        container.innerHTML = '<h2>Domains</h2><div id="store-domains-grid"></div>';
        var canWrite = userHasPermission("settings.write");

        var grid = document.getElementById('store-domains-grid');
        api('/admin/stores').then(function (body) {
            if (body && body.error && body.error.code === 'forbidden') {
                grid.innerHTML = '<p role="alert">Your account does not have stores access.</p>';
                return;
            }

            var storesRaw = body && body.data && body.data.stores;
            if (!Array.isArray(storesRaw)) {
                grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Failed to load store domains.')) + '</p>';
                return;
            }

            var stores = normalizeStores(storesRaw);
            var html = '<table class="admin-table admin-table-list"><thead><tr>' +
                '<th>Store</th><th>Domain</th><th>Language</th><th>Default</th>' +
                (canWrite ? '<th>Actions</th>' : '') +
                '</tr></thead><tbody>';

            if (stores.length === 0) {
                html += emptyStateCell(canWrite ? 5 : 4, "No store domains found.");
            } else {
                for (var i = 0; i < stores.length; i++) {
                    var store = stores[i];
                    html += '<tr>' +
                        '<td>' + esc(store.name || store.code || store.id || '') + '</td>' +
                        '<td>' + esc(store.domain || '') + '</td>' +
                        '<td>' + esc(store.language || '') + '</td>' +
                        '<td>' + esc(store.is_default ? 'Yes' : 'No') + '</td>' +
                        storeEditLinkCell(store, canWrite) +
                        '</tr>';
                }
            }

            html += '</tbody></table>';
            grid.innerHTML = html;
        }).catch(function (err) {
            grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load store domains.')) + '</p>';
        });
    }

    function renderStoreLanguagesPage(container) {
        container.innerHTML = '<h2>Languages</h2><div id="store-languages-grid"></div>';
        var canWrite = userHasPermission("settings.write");

        var grid = document.getElementById('store-languages-grid');
        api('/admin/stores').then(function (body) {
            if (body && body.error && body.error.code === 'forbidden') {
                grid.innerHTML = '<p role="alert">Your account does not have stores access.</p>';
                return;
            }

            var storesRaw = body && body.data && body.data.stores;
            if (!Array.isArray(storesRaw)) {
                grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Failed to load store languages.')) + '</p>';
                return;
            }

            var stores = normalizeStores(storesRaw);
            var html = '<table class="admin-table admin-table-list"><thead><tr>' +
                '<th>Store</th><th>Language</th><th>Domain</th><th>Default</th>' +
                (canWrite ? '<th>Actions</th>' : '') +
                '</tr></thead><tbody>';

            if (stores.length === 0) {
                html += emptyStateCell(canWrite ? 5 : 4, "No store languages found.");
            } else {
                for (var i = 0; i < stores.length; i++) {
                    var store = stores[i];
                    html += '<tr>' +
                        '<td>' + esc(store.name || store.code || store.id || '') + '</td>' +
                        '<td>' + esc(store.language || '') + '</td>' +
                        '<td>' + esc(store.domain || '') + '</td>' +
                        '<td>' + esc(store.is_default ? 'Yes' : 'No') + '</td>' +
                        storeEditLinkCell(store, canWrite) +
                        '</tr>';
                }
            }

            html += '</tbody></table>';
            grid.innerHTML = html;
        }).catch(function (err) {
            grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load store languages.')) + '</p>';
        });
    }

    function renderStoreCurrenciesPage(container) {
        container.innerHTML = '<h2>Currencies</h2><div id="store-currencies-grid"></div>';
        var canWrite = userHasPermission("settings.write");

        var grid = document.getElementById('store-currencies-grid');
        api('/admin/stores').then(function (body) {
            if (body && body.error && body.error.code === 'forbidden') {
                grid.innerHTML = '<p role="alert">Your account does not have stores access.</p>';
                return;
            }

            var storesRaw = body && body.data && body.data.stores;
            if (!Array.isArray(storesRaw)) {
                grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Failed to load store currencies.')) + '</p>';
                return;
            }

            var stores = normalizeStores(storesRaw);
            var html = '<table class="admin-table admin-table-list"><thead><tr>' +
                '<th>Store</th><th>Currency</th><th>Language</th><th>Domain</th><th>Default</th>' +
                (canWrite ? '<th>Actions</th>' : '') +
                '</tr></thead><tbody>';

            if (stores.length === 0) {
                html += emptyStateCell(canWrite ? 6 : 5, "No store currencies found.");
            } else {
                for (var i = 0; i < stores.length; i++) {
                    var store = stores[i];
                    html += '<tr>' +
                        '<td>' + esc(store.name || store.code || store.id || '') + '</td>' +
                        '<td>' + esc(store.currency || '') + '</td>' +
                        '<td>' + esc(store.language || '') + '</td>' +
                        '<td>' + esc(store.domain || '') + '</td>' +
                        '<td>' + esc(store.is_default ? 'Yes' : 'No') + '</td>' +
                        storeEditLinkCell(store, canWrite) +
                        '</tr>';
                }
            }

            html += '</tbody></table>';
            grid.innerHTML = html;
        }).catch(function (err) {
            grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load store currencies.')) + '</p>';
        });
    }

    function storeCreditApi(url, currency, options) {
        options = options || {};
        options.headers = options.headers || {};
        if (currency) {
            options.headers[ADMIN_CURRENCY_HEADER] = currency;
        }
        return api(url, options);
    }

    function collectStoreCurrencies(stores) {
        var seen = {};
        var out = [];
        for (var i = 0; i < stores.length; i++) {
            var currency = stores[i] && stores[i].currency;
            if (currency && !seen[currency]) {
                seen[currency] = true;
                out.push(currency);
            }
        }
        return out;
    }

    function normalizeStoreCreditLedger(entries) {
        if (!Array.isArray(entries)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < entries.length; i++) {
            var raw = entries[i] || {};
            out.push({
                id: pick(raw, "id", "ID") || "",
                kind: pick(raw, "kind", "Kind") || "",
                amount: Number(pick(raw, "amount", "Amount")) || 0,
                currency: pick(raw, "currency", "Currency") || "",
                order_id: pick(raw, "order_id", "OrderID") || "",
                note: pick(raw, "note", "Note") || "",
                created_at: pick(raw, "created_at", "CreatedAt")
            });
        }
        return out;
    }

    function mountCustomerStoreCreditPanel(mountEl, customerID) {
        if (!mountEl) {
            return;
        }
        mountEl.innerHTML = "<p>Loading store credit…</p>";

        api("/admin/stores").then(function (storesBody) {
            var stores = normalizeStores(storesBody && storesBody.data && storesBody.data.stores);
            var currencies = collectStoreCurrencies(stores);
            var selectedCurrency = adminScope.currency || (currencies[0] || "");
            if (selectedCurrency && currencies.indexOf(selectedCurrency) === -1) {
                currencies.unshift(selectedCurrency);
            }
            if (!selectedCurrency && currencies.length > 0) {
                selectedCurrency = currencies[0];
            }

            function loadPanel() {
                if (!selectedCurrency) {
                    mountEl.innerHTML = "<p role=\"alert\">Select a currency in the header switcher to manage store credit.</p>";
                    return;
                }

                storeCreditApi(
                    "/admin/customers/" + encodeURIComponent(customerID) + "/store-credit?offset=0&limit=20",
                    selectedCurrency
                ).then(function (body) {
                    if (body && body.error && body.error.code === "forbidden") {
                        mountEl.innerHTML = "<p role=\"alert\">Your account does not have customer access.</p>";
                        return;
                    }
                    if (body && body.error) {
                        mountEl.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(body, "Failed to load store credit.")) + "</p>";
                        return;
                    }

                    var balanceRaw = body && body.data && body.data.balance;
                    var balanceAmount = balanceRaw ? Number(balanceRaw.amount || 0) : 0;
                    var balanceCurrency = balanceRaw ? (balanceRaw.currency || selectedCurrency) : selectedCurrency;
                    var ledger = normalizeStoreCreditLedger(body && body.data && body.data.ledger);

                    var currencyOptions = "";
                    for (var c = 0; c < currencies.length; c++) {
                        var code = currencies[c];
                        currencyOptions += "<option value=\"" + esc(code) + "\"" +
                            (code === selectedCurrency ? " selected" : "") + ">" + esc(code) + "</option>";
                    }

                    var html = "<div id=\"customer-store-credit-msg\"></div>" +
                        "<p><strong>Balance:</strong> " + esc(formatMoney(balanceAmount, balanceCurrency)) + "</p>" +
                        "<label>Currency <select id=\"customer-store-credit-currency\">" + currencyOptions + "</select></label>" +
                        "<form id=\"customer-store-credit-issue-form\" style=\"margin-top:1rem\">" +
                        "<label>Issue amount<input name=\"amount\" type=\"number\" min=\"" + esc(ShopandaAdminMoney.moneyStep(balanceCurrency)) + "\" step=\"" + esc(ShopandaAdminMoney.moneyStep(balanceCurrency)) + "\" required></label>" +
                        "<p class=\"settings-scope-note\">Enter the amount in major units (e.g. " + esc(formatMoney(ShopandaAdminMoney.toMinorUnits(25, balanceCurrency), balanceCurrency)) + ").</p>" +
                        "<label>Note<input name=\"note\" placeholder=\"Goodwill credit\"></label>" +
                        "<div style=\"margin-top:0.75rem\"><button type=\"submit\">Issue credit</button></div>" +
                        "</form>" +
                        "<h4 style=\"margin-top:1.5rem\">Recent ledger</h4>";

                    if (ledger.length === 0) {
                        html += "<p class=\"settings-scope-note\">No store credit activity yet.</p>";
                    } else {
                        html += "<table class='admin-table'><thead><tr><th>Date</th><th>Kind</th><th>Amount</th><th>Note</th><th>Order</th></tr></thead><tbody>";
                        for (var i = 0; i < ledger.length; i++) {
                            var entry = ledger[i];
                            html += "<tr>" +
                                "<td>" + esc(formatDate(entry.created_at)) + "</td>" +
                                "<td>" + esc(entry.kind || "") + "</td>" +
                                "<td>" + esc(formatMoney(entry.amount, entry.currency || balanceCurrency)) + "</td>" +
                                "<td>" + esc(entry.note || "—") + "</td>" +
                                "<td>" + esc(entry.order_id || "—") + "</td>" +
                                "</tr>";
                        }
                        html += "</tbody></table>";
                    }

                    mountEl.innerHTML = html;

                    var currencySelect = document.getElementById("customer-store-credit-currency");
                    if (currencySelect) {
                        currencySelect.onchange = function () {
                            selectedCurrency = currencySelect.value;
                            loadPanel();
                        };
                    }

                    var issueForm = document.getElementById("customer-store-credit-issue-form");
                    var msg = document.getElementById("customer-store-credit-msg");
                    if (issueForm) {
                        issueForm.onsubmit = function (e) {
                            e.preventDefault();
                            var amountValue = parseFloat(issueForm.elements.amount.value);
                            if (isNaN(amountValue) || amountValue <= 0) {
                                msg.innerHTML = "<p role=\"alert\">Enter a positive amount.</p>";
                                return;
                            }
                            var payload = {
                                amount: ShopandaAdminMoney.toMinorUnits(amountValue, balanceCurrency),
                                note: issueForm.elements.note.value
                            };
                            storeCreditApi(
                                "/admin/customers/" + encodeURIComponent(customerID) + "/store-credit/issue",
                                selectedCurrency,
                                { method: "POST", body: JSON.stringify(payload) }
                            ).then(function (issueBody) {
                                if (issueBody && issueBody.error) {
                                    if (issueBody.error.code === "forbidden") {
                                        msg.innerHTML = "<p role=\"alert\">Your account does not have permission to issue store credit.</p>";
                                        return;
                                    }
                                    msg.innerHTML = "<p role=\"alert\">" + esc(issueBody.error.message || "Failed to issue store credit.") + "</p>";
                                    return;
                                }
                                msg.innerHTML = "<p>Store credit issued.</p>";
                                loadPanel();
                            }).catch(function (err) {
                                if (err && err.error && err.error.code === "forbidden") {
                                    msg.innerHTML = "<p role=\"alert\">Your account does not have permission to issue store credit.</p>";
                                    return;
                                }
                                msg.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Failed to issue store credit.")) + "</p>";
                            });
                        };
                    }
                }).catch(function (err) {
                    mountEl.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Failed to load store credit.")) + "</p>";
                });
            }

            loadPanel();
        }).catch(function () {
            mountEl.innerHTML = "<p role=\"alert\">Failed to load store currencies.</p>";
        });
    }

    function renderCustomerDetail(container, customerID) {
        container.innerHTML =
            '<p class="admin-back"><a href="/admin/customers" data-link>Back to customers</a></p>' +
            '<h2>Customer Detail</h2>' +
            '<div id="customer-detail-body">Loading…</div>';

        var bodyBox = document.getElementById("customer-detail-body");
        api("/admin/customers/" + encodeURIComponent(customerID)).then(function (body) {
            if (body && body.error && body.error.code === "forbidden") {
                bodyBox.innerHTML = '<p role="alert">Your account does not have customer access.</p>';
                return;
            }
            if (body && body.error && body.error.code === "not_found") {
                bodyBox.innerHTML = '<p role="alert">Customer not found.</p>';
                return;
            }

            var customer = normalizeCustomer(body && body.data && body.data.customer);
            if (!customer) {
                bodyBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Failed to load customer.')) + '</p>';
                return;
            }

            var fullName = ((customer.first_name || '') + ' ' + (customer.last_name || '')).trim();
            bodyBox.innerHTML = '' +
                '<div class="admin-detail-card">' +
                '<p><strong>Name:</strong> ' + esc(fullName || customer.email || customer.id || '') + '</p>' +
                '<p><strong>Email:</strong> ' + esc(customer.email || '') + '</p>' +
                '<p><strong>Role:</strong> ' + esc(customer.role || '') + '</p>' +
                '<p><strong>Status:</strong> ' + statusBadge(customer.status || 'unknown') + '</p>' +
                '<p><strong>Email Verification:</strong> ' + esc(customer.email_verified_at ? 'Verified' : 'Pending') + '</p>' +
                '<p><strong>Created:</strong> ' + esc(formatDate(customer.created_at)) + '</p>' +
                '<p><strong>Updated:</strong> ' + esc(formatDate(customer.updated_at)) + '</p>' +
                '<p><strong>Customer ID:</strong> ' + esc(customer.id || '') + '</p>' +
                '</div>' +
                '<section style="margin-top:2rem"><h3>Customer Group</h3><div id="customer-group-panel"></div></section>' +
                '<section style="margin-top:2rem"><h3>Store Credit</h3><div id="customer-store-credit"></div></section>' +
                '<div id="customer-download-grants-panel"></div>';
            mountCustomerGroupPanel(document.getElementById("customer-group-panel"), customerID);
            mountCustomerStoreCreditPanel(document.getElementById("customer-store-credit"), customerID);
            mountCustomerDownloadGrantsPanel(document.getElementById("customer-download-grants-panel"), customerID);
        }).catch(function (err) {
            bodyBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load customer.')) + '</p>';
        });
    }

    function renderMediaLibrary(container) {
        container.innerHTML =
            '<div class="media-toolbar">' +
            '<h2>Media Library</h2>' +
            '<input type="file" id="media-upload-input" accept="image/*,.ico,image/x-icon" multiple>' +
            '</div>' +
            '<label class="media-private-download"><input type="checkbox" id="media-private-download"> Private download (store under private/downloads/ for downloadable products)</label>' +
            '<div id="media-msg"></div>' +
            '<div id="media-dropzone" class="media-dropzone">Drop images or an .ico favicon here, or use the file picker.</div>' +
            '<progress id="media-upload-progress" value="0" max="100" style="display:none"></progress>' +
            '<div id="media-grid" class="media-grid"></div>';

        setupMediaManager({
            messageID: "media-msg",
            gridID: "media-grid",
            fileInputID: "media-upload-input",
            dropzoneID: "media-dropzone",
            progressID: "media-upload-progress",
            privateDownloadCheckboxID: "media-private-download"
        });
    }

    function renderSettingsPage(container) {
        container.innerHTML =
            '<h2>Settings</h2>' +
            '<div id="settings-global-msg"></div>' +
            '<div id="settings-scope-banner" class="settings-scope-banner"></div>' +
            '<p class="settings-scope-note">Operational configuration has moved to <a href="/admin/operations/shipping" data-link>Shipping</a> and <a href="/admin/operations/payments" data-link>Payments</a>. Legal name, contact emails, and tax IDs are under <a href="/admin/settings/store-information" data-link>Store Information</a>. Structured addresses are under <a href="/admin/settings/store-addresses" data-link>Store Addresses</a>. Logo and favicon are under <a href="/admin/appearance/site-identity" data-link>Site Identity</a>; legacy store.logo URLs remain until a media logo is set.</p>' +
            '<div class="settings-grid">' +
            '<section><h3>Store</h3><div id="settings-store-msg"></div><form id="settings-store-form"></form></section>' +
            '<section id="settings-email"><h3>Email</h3><div id="settings-email-msg"></div><form id="settings-email-form"></form></section>' +
            '<section><h3>Media</h3><div id="settings-media-msg"></div><form id="settings-media-form"></form></section>' +
            '</div>';

        Promise.all([
            api('/admin/stores'),
            api('/admin/config?group=email'),
            api('/admin/config?group=media')
        ]).then(function (results) {
            var stores = normalizeStores(results[0] && results[0].data && results[0].data.stores ? results[0].data.stores : []);
            var emailPayload = settingsPayloadFromResult(results[1]);
            var mediaPayload = settingsPayloadFromResult(results[2]);

            var activeScope = resolveSettingsScope([emailPayload, mediaPayload]);
            renderSettingsScopeBanner(stores, activeScope);

            var scopedStore = findStoreByID(stores, activeScope.storeID) || choosePrimaryStore(stores);
            renderStoreSettingsForm(container, scopedStore, activeScope.storeID);
            renderEmailSettingsForm(container, emailPayload.entries, emailPayload.fieldScopes, activeScope.storeID);
            renderMediaSettingsForm(container, mediaPayload.entries, mediaPayload.fieldScopes, activeScope.storeID);
        }).catch(function () {
            container.innerHTML = '<h2>Settings</h2><p role="alert">Failed to load settings.</p>';
        });
    }

    function parseShippingCountries(raw) {
        return String(raw || '').split(/[,\s]+/).map(function (code) {
            return code.trim().toUpperCase();
        }).filter(function (code) {
            return code.length > 0;
        });
    }

    function formatShippingCountries(countries) {
        return (countries || []).join(', ');
    }

    function setShippingZonesMessage(msgEl, text, isError) {
        if (!msgEl) {
            return;
        }
        if (!text) {
            msgEl.innerHTML = '';
            return;
        }
        msgEl.innerHTML = '<p role="' + (isError ? 'alert' : 'status') + '">' + esc(text) + '</p>';
    }

    function loadShippingZonesPanel() {
        var panel = document.getElementById('shipping-zones-panel');
        var msg = document.getElementById('shipping-zones-msg');
        if (!panel) {
            return;
        }
        panel.innerHTML = '<p>Loading shipping zones…</p>';
        api('/admin/shipping/zones').then(function (body) {
            if (body && body.error && body.error.code === 'forbidden') {
                panel.innerHTML = '<p role="alert">Your account does not have shipping access.</p>';
                return;
            }
            var zones = body && body.data && body.data.zones;
            if (!Array.isArray(zones)) {
                panel.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Failed to load shipping zones.')) + '</p>';
                return;
            }
            renderShippingZonesPanel(panel, msg, zones);
        }).catch(function (err) {
            panel.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load shipping zones.')) + '</p>';
        });
    }

    function renderShippingZonesPanel(panel, msgEl, zones) {
        var html = '' +
            '<p class="admin-form-hint">Countries on active zones are the ones shoppers can choose at checkout and on a saved address. Use two-letter codes, for example PL for Poland. Weight-based rates are stored with the zone; free shipping is the Free shipping method under Shipping methods. Prices use minor currency units (e.g. 500 = €5.00).</p>' +
            '<p><button type="button" id="shipping-zone-create-toggle">Add zone</button></p>' +
            '<div id="shipping-zone-create-form" hidden></div>' +
            '<table class="admin-table admin-table-list"><thead><tr>' +
            '<th>Name</th><th>Countries</th><th>Priority</th><th>Active</th><th>Actions</th>' +
            '</tr></thead><tbody>';

        if (zones.length === 0) {
            html += emptyStateCell(5, "No countries yet. Add a zone to choose where you sell.");
        } else {
            for (var i = 0; i < zones.length; i++) {
                var zone = zones[i];
                html += '<tr>' +
                    '<td>' + esc(zone.name || '') + '</td>' +
                    '<td>' + esc(formatShippingCountries(zone.countries)) + '</td>' +
                    '<td>' + esc(String(zone.priority || 0)) + '</td>' +
                    '<td>' + esc(zone.active ? 'yes' : 'no') + '</td>' +
                    '<td>' +
                    '<button type="button" class="shipping-zone-edit-btn" data-zone-id="' + esc(zone.id || '') + '">Edit</button> ' +
                    '<button type="button" class="shipping-zone-rates-btn" data-zone-id="' + esc(zone.id || '') + '">Rates</button> ' +
                    '<button type="button" class="shipping-zone-delete-btn admin-button-danger" data-zone-id="' + esc(zone.id || '') + '">Delete</button>' +
                    '</td></tr>';
            }
        }

        html += '</tbody></table>' +
            '<div id="shipping-zone-edit-form" hidden></div>' +
            '<div id="shipping-zone-rates-panel" hidden></div>';

        panel.innerHTML = html;

        var createToggle = document.getElementById('shipping-zone-create-toggle');
        if (createToggle) {
            createToggle.addEventListener('click', function () {
                renderShippingZoneForm(document.getElementById('shipping-zone-create-form'), msgEl, null, function () {
                    loadShippingZonesPanel();
                });
            });
        }

        var editButtons = panel.querySelectorAll('.shipping-zone-edit-btn');
        for (var e = 0; e < editButtons.length; e++) {
            editButtons[e].addEventListener('click', function () {
                var zoneID = this.getAttribute('data-zone-id');
                var zone = zones.filter(function (z) { return z.id === zoneID; })[0];
                if (!zone) {
                    return;
                }
                var editForm = document.getElementById('shipping-zone-edit-form');
                var ratesPanel = document.getElementById('shipping-zone-rates-panel');
                if (ratesPanel) {
                    ratesPanel.hidden = true;
                    ratesPanel.innerHTML = '';
                }
                renderShippingZoneForm(editForm, msgEl, zone, function () {
                    loadShippingZonesPanel();
                });
            });
        }

        var ratesButtons = panel.querySelectorAll('.shipping-zone-rates-btn');
        for (var r = 0; r < ratesButtons.length; r++) {
            ratesButtons[r].addEventListener('click', function () {
                var zoneID = this.getAttribute('data-zone-id');
                var zone = zones.filter(function (z) { return z.id === zoneID; })[0];
                if (!zone) {
                    return;
                }
                var editForm = document.getElementById('shipping-zone-edit-form');
                if (editForm) {
                    editForm.hidden = true;
                    editForm.innerHTML = '';
                }
                renderShippingZoneRatesPanel(document.getElementById('shipping-zone-rates-panel'), msgEl, zone);
            });
        }

        var deleteButtons = panel.querySelectorAll('.shipping-zone-delete-btn');
        for (var d = 0; d < deleteButtons.length; d++) {
            deleteButtons[d].addEventListener('click', function () {
                var zoneID = this.getAttribute('data-zone-id');
                confirmAdmin('Delete this shipping zone and all of its rate tiers?').then(function (confirmed) {
                    if (!confirmed) {
                        return;
                    }
                    api('/admin/shipping/zones/' + encodeURIComponent(zoneID), { method: 'DELETE' }).then(function (body) {
                        if (body && body.error) {
                            setShippingZonesMessage(msgEl, body.error.message || 'Failed to delete shipping zone.', true);
                            return;
                        }
                        setShippingZonesMessage(msgEl, 'Shipping zone deleted.', false);
                        loadShippingZonesPanel();
                    }).catch(function (err) {
                        setShippingZonesMessage(msgEl, extractErrorMessage(err, 'Failed to delete shipping zone.'), true);
                    });
                });
            });
        }
    }

    function renderShippingZoneForm(host, msgEl, zone, onSaved) {
        if (!host) {
            return;
        }
        host.hidden = false;
        var isEdit = !!zone;
        host.innerHTML = '' +
            '<h4>' + (isEdit ? 'Edit zone' : 'New zone') + '</h4>' +
            '<form id="shipping-zone-form">' +
            '<label>Name<input name="name" required value="' + esc(zone ? (zone.name || '') : '') + '"></label>' +
            '<label>Countries you sell to (ISO codes, comma-separated)<input name="countries" required value="' + esc(zone ? formatShippingCountries(zone.countries) : '') + '" placeholder="PL, DE"></label>' +
            '<label>Priority<input name="priority" type="number" value="' + esc(zone ? String(zone.priority || 0) : '0') + '"></label>' +
            (isEdit ? '<label><input type="checkbox" name="active"' + (zone.active ? ' checked' : '') + '> Active</label>' : '') +
            '<div style="margin-top:0.75rem">' +
            '<button type="submit">' + (isEdit ? 'Save zone' : 'Create zone') + '</button> ' +
            '<button type="button" class="shipping-zone-form-cancel">Cancel</button>' +
            '</div></form>';

        var form = host.querySelector('#shipping-zone-form');
        var cancelBtn = host.querySelector('.shipping-zone-form-cancel');
        if (cancelBtn) {
            cancelBtn.addEventListener('click', function () {
                host.hidden = true;
                host.innerHTML = '';
            });
        }
        form.addEventListener('submit', function (e) {
            e.preventDefault();
            var countries = parseShippingCountries(form.elements.countries.value);
            if (countries.length === 0) {
                setShippingZonesMessage(msgEl, 'Enter at least one country code.', true);
                return;
            }
            for (var i = 0; i < countries.length; i++) {
                if (countries[i].length !== 2) {
                    setShippingZonesMessage(msgEl, 'Country codes must be two letters: ' + countries[i], true);
                    return;
                }
            }
            var payload = {
                name: form.elements.name.value,
                countries: countries,
                priority: parseInt(form.elements.priority.value, 10) || 0
            };
            if (isEdit) {
                payload.active = form.elements.active.checked;
            }
            var method = isEdit ? 'PUT' : 'POST';
            var url = isEdit
                ? '/admin/shipping/zones/' + encodeURIComponent(zone.id)
                : '/admin/shipping/zones';
            api(url, { method: method, body: JSON.stringify(payload) }).then(function (body) {
                if (body && body.error) {
                    setShippingZonesMessage(msgEl, body.error.message || 'Failed to save shipping zone.', true);
                    return;
                }
                setShippingZonesMessage(msgEl, isEdit ? 'Shipping zone updated.' : 'Shipping zone created.', false);
                host.hidden = true;
                host.innerHTML = '';
                if (typeof onSaved === 'function') {
                    onSaved();
                }
            }).catch(function (err) {
                setShippingZonesMessage(msgEl, extractErrorMessage(err, 'Failed to save shipping zone.'), true);
            });
        });
    }

    function renderShippingZoneRatesPanel(host, msgEl, zone) {
        if (!host) {
            return;
        }
        host.hidden = false;
        host.innerHTML = '<h4>Rates for ' + esc(zone.name || zone.id || '') + '</h4><p>Loading rates…</p>';

        Promise.all([loadShopRegional(), api('/admin/shipping/zones/' + encodeURIComponent(zone.id) + '/rates')]).then(function (loaded) {
            var body = loaded[1];
            var unit = weightUnitLabel();
            if (body && body.error) {
                host.innerHTML = '<p role="alert">' + esc(body.error.message || 'Failed to load rate tiers.') + '</p>';
                return;
            }
            var rates = body && body.data && body.data.rates;
            if (!Array.isArray(rates)) {
                host.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, 'Failed to load rate tiers.')) + '</p>';
                return;
            }

            var html = '' +
                '<p class="admin-form-hint">Weight values are in ' + (unit === 'lb' ? 'pounds, up to 2 decimals' : 'kilograms, up to 3 decimals') + ', with a comma or a dot (e.g. 1,25). Max weight 0 or empty means no upper limit.</p>' +
                '<table class="admin-table"><thead><tr><th>Min ' + unit + '</th><th>Max ' + unit + '</th><th>Price</th><th>Actions</th></tr></thead><tbody>';
            if (rates.length === 0) {
                html += emptyStateCell(4, "No rate tiers yet.");
            } else {
                for (var i = 0; i < rates.length; i++) {
                    var rate = rates[i];
                    html += '<tr>' +
                        '<td>' + esc(ShopandaProductWeightField.formatWeightNumber(rate.min_weight, unit) || '0') + '</td>' +
                        '<td>' + (Number(rate.max_weight) > 0 ? esc(ShopandaProductWeightField.formatWeightNumber(rate.max_weight, unit)) : 'no limit') + '</td>' +
                        '<td>' + esc(formatMoney(Number(rate.price || 0), rate.currency || 'EUR')) + '</td>' +
                        '<td><button type="button" class="shipping-rate-delete-btn admin-button-danger" data-rate-id="' + esc(rate.id || '') + '">Delete</button></td>' +
                        '</tr>';
                }
            }
            html += '</tbody></table>' +
                '<h5>Add rate tier</h5>' +
                '<form id="shipping-rate-create-form">' +
                '<label>Min weight (' + unit + ')<input name="min_weight" type="text" inputmode="decimal" autocomplete="off" value="0"></label>' +
                '<label>Max weight (' + unit + ', 0 = unlimited)<input name="max_weight" type="text" inputmode="decimal" autocomplete="off" value="0"></label>' +
                '<label>Price, smallest currency unit (1999 = 19.99)<input name="price" type="number" min="0" required></label>' +
                '<label>Currency<input name="currency" value="EUR"></label>' +
                '<div style="margin-top:0.75rem"><button type="submit">Add rate</button></div>' +
                '</form>';

            host.innerHTML = html;

            var createForm = host.querySelector('#shipping-rate-create-form');
            createForm.addEventListener('submit', function (e) {
                e.preventDefault();
                var payload = {
                    // kg sent as typed: the server reads "1,25" or "1.25" and refuses
                    // anything else. lb is converted to kg text first (PR-2214).
                    min_weight: weightEntryToKgText(createForm.elements.min_weight.value),
                    max_weight: weightEntryToKgText(createForm.elements.max_weight.value),
                    price: parseInt(createForm.elements.price.value, 10) || 0,
                    currency: createForm.elements.currency.value || 'EUR'
                };
                api('/admin/shipping/zones/' + encodeURIComponent(zone.id) + '/rates', {
                    method: 'POST',
                    body: JSON.stringify(payload)
                }).then(function (resp) {
                    if (resp && resp.error) {
                        setShippingZonesMessage(msgEl, resp.error.message || 'Failed to create rate tier.', true);
                        return;
                    }
                    setShippingZonesMessage(msgEl, 'Rate tier added.', false);
                    renderShippingZoneRatesPanel(host, msgEl, zone);
                }).catch(function (err) {
                    setShippingZonesMessage(msgEl, extractErrorMessage(err, 'Failed to create rate tier.'), true);
                });
            });

            var deleteRateButtons = host.querySelectorAll('.shipping-rate-delete-btn');
            for (var d = 0; d < deleteRateButtons.length; d++) {
                deleteRateButtons[d].addEventListener('click', function () {
                    var rateID = this.getAttribute('data-rate-id');
                    confirmAdmin('Delete this rate tier?').then(function (confirmed) {
                        if (!confirmed) {
                            return;
                        }
                        api('/admin/shipping/zones/' + encodeURIComponent(zone.id) + '/rates/' + encodeURIComponent(rateID), {
                            method: 'DELETE'
                        }).then(function (resp) {
                            if (resp && resp.error) {
                                setShippingZonesMessage(msgEl, resp.error.message || 'Failed to delete rate tier.', true);
                                return;
                            }
                            setShippingZonesMessage(msgEl, 'Rate tier deleted.', false);
                            renderShippingZoneRatesPanel(host, msgEl, zone);
                        }).catch(function (err) {
                            setShippingZonesMessage(msgEl, extractErrorMessage(err, 'Failed to delete rate tier.'), true);
                        });
                    });
                });
            }
        }).catch(function (err) {
            host.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, 'Failed to load rate tiers.')) + '</p>';
        });
    }

    var checkoutMethodsUI = (typeof ShopandaCheckoutMethodsAdminUI !== "undefined") ? ShopandaCheckoutMethodsAdminUI : null;

    // loadCheckoutMethodsPanel mounts the method table and inline editor for kind
    // "shipping" or "payment" at the active settings scope (scope.storeID). The
    // flow lives in ShopandaCheckoutMethodsAdminUI.createController; this only binds the DOM.
    function loadCheckoutMethodsPanel(kind, panelID, msgID, scope, emptyText) {
        var panel = document.getElementById(panelID);
        var msg = document.getElementById(msgID);
        if (!panel) {
            return;
        }
        if (!checkoutMethodsUI) {
            panel.innerHTML = '<p role="alert">Method settings could not load because a page script is missing. Reload the page.</p>';
            return;
        }
        if (checkoutMethodsUI.apiVersion !== 3) {
            panel.innerHTML = '<p role="alert">Method settings could not load because a page script is out of date. Reload the page (Ctrl+F5 if it persists).</p>';
            return;
        }
        panel.innerHTML = '<div data-method-table><p>Loading methods…</p></div><div data-method-editor></div>';
        var tableEl = panel.querySelector('[data-method-table]');
        var editorEl = panel.querySelector('[data-method-editor]');
        var ctrl = null;

        function bindTable() {
            Array.prototype.forEach.call(tableEl.querySelectorAll('[data-method-switch]'), function (box) {
                // Never trust the browser's checkbox state after a repaint: the markup is the truth.
                box.checked = box.hasAttribute('checked');
                box.addEventListener('change', function () { ctrl.toggle(box.getAttribute('data-method-switch'), box.checked); });
            });
            Array.prototype.forEach.call(tableEl.querySelectorAll('[data-method-scope]'), function (btn) {
                btn.addEventListener('click', function () { ctrl.setDefaultScope(btn.getAttribute('data-method-scope') === 'default'); });
            });
            Array.prototype.forEach.call(tableEl.querySelectorAll('[data-method-edit]'), function (btn) {
                btn.addEventListener('click', function () { ctrl.edit(btn.getAttribute('data-method-edit')); });
            });
        }

        function bindEditor() {
            var form = editorEl.querySelector('form');
            if (!form) {
                return;
            }
            var escapeKey = function (key) {
                return (typeof CSS !== 'undefined' && CSS.escape) ? CSS.escape(key) : String(key).replace(/["\\]/g, '\\$&');
            };
            var syncInherit = function (toggle) {
                // Only toggles marked data-method-lock ("Use default") disable their field.
                if (!toggle.hasAttribute('data-method-lock')) {
                    return;
                }
                var field = form.querySelector('[data-method-field="' + escapeKey(toggle.getAttribute('data-method-inherit')) + '"]');
                if (field) {
                    field.disabled = toggle.checked;
                }
            };
            Array.prototype.forEach.call(form.querySelectorAll('[data-method-inherit]'), function (toggle) {
                syncInherit(toggle);
                toggle.addEventListener('change', function () { syncInherit(toggle); });
            });
            form.querySelector('[data-method-cancel]').addEventListener('click', function () { ctrl.cancel(); });
            var submit = function (force) {
                var state = { values: {}, inherit: {} };
                Array.prototype.forEach.call(form.querySelectorAll('[data-method-field]'), function (input) {
                    state.values[input.getAttribute('data-method-field')] = input.type === 'checkbox' ? input.checked : input.value;
                });
                Array.prototype.forEach.call(form.querySelectorAll('[data-method-inherit]'), function (toggle) {
                    state.inherit[toggle.getAttribute('data-method-inherit')] = toggle.checked;
                });
                ctrl.save(form.getAttribute('data-method-form'), state, force === true);
            };
            form.addEventListener('submit', function (ev) { ev.preventDefault(); submit(false); });
            var forceBtn = form.querySelector('[data-method-force]');
            forceBtn.style.display = 'none';
            forceBtn.addEventListener('click', function () { submit(true); });
            // Any edit after a warning withdraws the offer; the next Save warns again if needed.
            form.addEventListener('input', function () { forceBtn.hidden = true; forceBtn.style.display = 'none'; });
            form.addEventListener('change', function () { forceBtn.hidden = true; forceBtn.style.display = 'none'; });
        }

        ctrl = checkoutMethodsUI.createController({
            api: api,
            kind: kind,
            scope: scope,
            emptyText: emptyText,
            zonesURL: kind === 'shipping' ? '/admin/shipping/zones' : '',
            zoneHint: 'Countries could not be checked against your shipping zones here, so they are saved as entered.',
            confirm: function (text) { return confirmAdmin(text); },
            view: {
                renderTable: function (html) { tableEl.innerHTML = html; bindTable(); },
                // Reset the checkboxes in place so keyboard focus stays on the switch.
                restoreSwitches: function () {
                    Array.prototype.forEach.call(tableEl.querySelectorAll('[data-method-switch]'), function (box) {
                        box.checked = box.hasAttribute('checked');
                    });
                },
                renderEditor: function (html) { editorEl.innerHTML = html || ''; bindEditor(); },
                setMessage: function (text, isError) {
                    // While an editor is open its messages appear next to the form, not above the table.
                    var inner = editorEl.querySelector('[data-method-form-msg]');
                    if (inner && text) {
                        setShippingZonesMessage(msg, '', false);
                        setShippingZonesMessage(inner, text, isError);
                    } else {
                        if (inner) { setShippingZonesMessage(inner, '', false); }
                        setShippingZonesMessage(msg, text, isError);
                    }
                },
                offerForce: function (on) {
                    var btn = editorEl.querySelector('[data-method-force]');
                    if (btn) { btn.hidden = !on; btn.style.display = on ? '' : 'none'; }
                },
                setBusy: function (busy) {
                    panel.setAttribute('aria-busy', busy ? 'true' : 'false');
                    // The fieldset keeps each field's own locked state while the whole form is frozen.
                    var fields = editorEl.querySelector('[data-method-fields]');
                    if (fields) {
                        fields.disabled = busy;
                    }
                    Array.prototype.forEach.call(panel.querySelectorAll('[data-method-save], [data-method-force], [data-method-switch], [data-method-edit], [data-method-scope]'), function (el) {
                        if (el.hasAttribute('data-method-edit') || el.hasAttribute('data-method-scope') || el.hasAttribute('data-method-force')) {
                            el.disabled = busy;
                            return;
                        }
                        el.disabled = busy || el.hasAttribute('data-method-fixed') ||
                            (el.hasAttribute('data-method-switch') && editorEl.querySelector('form') !== null);
                    });
                },
                showLoadError: function (text, retryable) {
                    var canRetry = retryable !== false;
                    tableEl.innerHTML = '<p role="alert">' + esc(text) + (canRetry ? ' <button type="button" data-method-retry>Retry</button>' : '') + '</p>';
                    if (canRetry) {
                        tableEl.querySelector('[data-method-retry]').addEventListener('click', function () { ctrl.load(); });
                    }
                }
            }
        });
        ctrl.load();
    }

    function renderShippingSettingsPage(container) {
        container.innerHTML =
            '<h2>Shipping</h2>' +
            '<div id="shipping-scope-banner" class="settings-scope-banner"></div>' +
            '<div class="settings-grid">' +
            '<section><h3>Shipping methods</h3><div id="shipping-methods-msg"></div><div id="shipping-methods-panel"></div></section>' +
            '<section><h3>Tax rules</h3><p>Default tax class and whether prices include tax are set on ' +
            adminScreenLink('/admin/settings/tax') + ', next to the tax rates.</p></section>' +
            '<section><h3>EU Price Indication (Omnibus)</h3><div id="settings-legal-msg"></div><form id="settings-legal-form"></form></section>' +
            '<section><h3>Shipping Zones</h3><div id="shipping-zones-msg"></div><div id="shipping-zones-panel"></div></section>' +
            '</div>';

        Promise.all([
            api('/admin/stores'),
            api('/admin/config?group=legal')
        ]).then(function (results) {
            var stores = normalizeStores(results[0] && results[0].data && results[0].data.stores ? results[0].data.stores : []);
            var legalPayload = settingsPayloadFromResult(results[1]);
            var activeScope = resolveSettingsScope([legalPayload]);

            renderSettingsScopeBanner(stores, activeScope, 'shipping-scope-banner');
            renderLegalSettingsForm(container, legalPayload.entries, legalPayload.fieldScopes, activeScope.storeID);
            loadCheckoutMethodsPanel('shipping', 'shipping-methods-panel', 'shipping-methods-msg', activeScope, 'No shipping methods.');
            loadShippingZonesPanel();
        }).catch(function () {
            container.innerHTML = '<h2>Shipping</h2><p role="alert">Failed to load shipping settings.</p>';
        });
    }

    function renderPaymentSettingsPage(container) {
        container.innerHTML =
            '<h2>Payments</h2>' +
            '<div id="payments-scope-banner" class="settings-scope-banner"></div>' +
            '<div class="settings-grid">' +
            '<section><h3>Payment methods</h3><div id="payment-methods-msg"></div><div id="payment-methods-panel"></div></section>' +
            '<section><h3>Currency & Display</h3><div id="settings-currency-msg"></div><form id="settings-currency-form"></form></section>' +
            '</div>';

        // The methods panel must not depend on the currency settings call: a failure there
        // only affects the currency form, and the scope falls back to the header selection.
        Promise.all([
            api('/admin/stores').catch(function (err) { console.error('payments page: stores failed', err); return null; }),
            api('/admin/config?group=currency').catch(function (err) { console.error('payments page: currency failed', err); return null; })
        ]).then(function (results) {
            var stores = normalizeStores(results[0] && results[0].data && results[0].data.stores ? results[0].data.stores : []);
            var currencyPayload = null;
            if (results[1]) {
                try {
                    currencyPayload = settingsPayloadFromResult(results[1]);
                } catch (err) {
                    console.error('payments page: currency payload unreadable', err);
                }
            }
            var activeScope = resolveSettingsScope([currencyPayload]);

            if (results[0]) {
                renderSettingsScopeBanner(stores, activeScope, 'payments-scope-banner');
            } else {
                var banner = document.getElementById('payments-scope-banner');
                if (banner) {
                    banner.innerHTML = '<p role="alert">The store list could not be loaded, so the scope below may not be the one you expect. Reload the page.</p>';
                }
            }
            loadCheckoutMethodsPanel('payment', 'payment-methods-panel', 'payment-methods-msg', activeScope, 'No payment methods.');
            if (currencyPayload) {
                renderCurrencySettingsForm(container, currencyPayload.entries, currencyPayload.fieldScopes, activeScope.storeID);
            } else {
                var currencyMsg = document.getElementById('settings-currency-msg');
                if (currencyMsg) {
                    // One function renders the error and wires its Retry, so every failure gets a working button.
                    var showCurrencyError = function (text) {
                        currencyMsg.innerHTML = '<p role="alert">' + esc(text) + ' <button type="button" id="settings-currency-retry">Retry</button></p>';
                        document.getElementById('settings-currency-retry').addEventListener('click', retryCurrency);
                    };
                    var retryCurrency = function () {
                        api('/admin/config?group=currency').then(function (res) {
                            var payload = settingsPayloadFromResult(res);
                            currencyMsg.innerHTML = '';
                            renderCurrencySettingsForm(container, payload.entries, payload.fieldScopes, activeScope.storeID);
                        }).catch(function (err) {
                            console.error('payments page: currency retry failed', err);
                            showCurrencyError('Still could not load currency settings.');
                        });
                    };
                    showCurrencyError('Failed to load currency settings.');
                }
            }
        });
    }

    var emailTemplatesUI = (typeof ShopandaEmailTemplatesAdminUI !== "undefined")
        ? ShopandaEmailTemplatesAdminUI
        : null;

    var emailTemplateLabels = {
        order_confirmed: "Order confirmed",
        order_shipped: "Order shipped",
        invoice_created: "Invoice created",
        cart_recovery: "Cart recovery",
        back_in_stock: "Back in stock",
        back_in_stock_confirm: "Back-in-stock confirmation",
        password_reset: "Password reset",
        email_verification: "Email verification",
        security_verification: "Security verification",
        email_change_verification: "Email change verification",
        email_change_notice: "Email change notice",
        order_claim: "Order claim",
        voucher_issued: "Voucher issued"
    };

    function emailTemplateLabel(name) {
        return emailTemplateLabels[name] || name;
    }

    function formatEmailTemplateLocales(locales) {
        if (!Array.isArray(locales) || locales.length === 0) {
            return "—";
        }
        var fmt = emailTemplatesUI ? emailTemplatesUI.formatLocaleLabel : function (l) {
            return (l === "" || l == null) ? "default" : String(l);
        };
        var out = [];
        for (var i = 0; i < locales.length; i++) {
            out.push(fmt(locales[i]));
        }
        return out.join(", ");
    }

    // PR-2239b: Storefront wording — merchant overrides of language pack
    // texts per store language, on the PR-2239 API. Helpers (filter, paging,
    // markup, request bodies) live in wording_admin_ui.js.
    var WORDING_PAGE_SIZE = 50;

    function renderWordingPage(container) {
        var W = window.ShopandaWordingAdminUI;
        var canWrite = userHasPermission("content.write");
        container.innerHTML = '<h2>Storefront Wording</h2>' +
            '<p class="admin-form-hint">Replace any storefront, email or invoice text in a store language. ' +
            'Your text wins over the language packs and the theme. Pages in that language show it at once; emails and other servers within a minute. ' +
            'Keep placeholders such as <code>{name}</code>.</p>' +
            '<div class="wording-toolbar">' +
            '<label>Language <select id="wording-language" disabled></select></label>' +
            '<label>Search <input type="search" id="wording-search" placeholder="Text, pack or override"></label>' +
            '<label>Show <select id="wording-show">' +
            '<option value="all">All texts</option><option value="overridden">Overridden</option><option value="untranslated">Not translated</option>' +
            '</select></label></div>' +
            '<div id="wording-grid"><p aria-busy="true">Loading…</p></div>';

        var langSel = document.getElementById("wording-language");
        var search = document.getElementById("wording-search");
        var show = document.getElementById("wording-show");
        var grid = document.getElementById("wording-grid");
        var state = { language: "", messages: [], pluralForms: [], page: 1, visible: [], seq: 0 };

        function fail(body, fallback) {
            if (body && body.error && body.error.code === "forbidden") {
                grid.innerHTML = adminAlertHTML("Your account does not have content access.", "danger");
                return;
            }
            grid.innerHTML = adminAlertHTML(extractErrorMessage(body, fallback), "danger");
        }

        function wordingURL(lang) {
            return "/admin/wording/" + encodeURIComponent(lang);
        }

        function paint() {
            var filtered = W.filterMessages(state.messages, search.value, show.value);
            var p = W.pageSlice(filtered, state.page, WORDING_PAGE_SIZE);
            state.page = p.page;
            state.visible = p.items;
            var html = '<table class="admin-table admin-table-list wording-table"><thead><tr>' +
                "<th>Text</th><th>Pack text</th><th>Override</th></tr></thead><tbody>";
            if (p.items.length === 0) {
                html += emptyStateCell(3, "No texts match.");
            }
            for (var i = 0; i < p.items.length; i++) {
                html += W.rowHTML(p.items[i], i, state.pluralForms, canWrite);
            }
            html += "</tbody></table>";
            html += '<nav class="wording-pager" aria-label="Pages">' +
                '<button type="button" class="secondary outline" data-action="prev"' + (p.page <= 1 ? " disabled" : "") + ">Previous</button> " +
                "<span>Page " + p.page + " of " + p.pages + " (" + filtered.length + " texts)</span> " +
                '<button type="button" class="secondary outline" data-action="next"' + (p.page >= p.pages ? " disabled" : "") + ">Next</button></nav>";
            grid.innerHTML = html;
        }

        function load() {
            state.language = langSel.value;
            var seq = ++state.seq;
            grid.innerHTML = '<p aria-busy="true">Loading…</p>';
            api(wordingURL(state.language)).then(function (body) {
                if (seq !== state.seq) {
                    return;
                }
                var data = body && body.data;
                if (!data || !Array.isArray(data.messages)) {
                    fail(body, "Failed to load texts.");
                    return;
                }
                state.messages = data.messages;
                state.pluralForms = data.plural_forms || [];
                state.page = 1;
                paint();
            }).catch(function (err) {
                if (seq === state.seq) {
                    fail(err, "Failed to load texts.");
                }
            });
        }

        function setStatus(index, message) {
            var el = grid.querySelector('[data-status="' + index + '"]');
            if (el) {
                el.textContent = message;
            }
        }

        function save(index) {
            var m = state.visible[index];
            var values = {};
            var inputs = grid.querySelectorAll('input[data-index="' + index + '"]');
            for (var i = 0; i < inputs.length; i++) {
                values[inputs[i].getAttribute("data-form")] = inputs[i].value;
            }
            var res = W.putBody(m, values, state.pluralForms);
            if (!res.ok) {
                setStatus(index, res.error);
                return;
            }
            setStatus(index, "Saving…");
            var lang = state.language;
            api(wordingURL(lang), { method: "PUT", body: JSON.stringify(res.body) }).then(function (body) {
                if (!body || body.error) {
                    setStatus(index, extractErrorMessage(body, "Could not save."));
                    return;
                }
                m.override = res.body.forms ? { forms: res.body.forms } : { text: res.body.text };
                if (lang === state.language) {
                    paint();
                }
                showAdminToast("Saved. Pages in " + lang + " show the new text.", "success");
            }).catch(function (err) {
                setStatus(index, extractErrorMessage(err, "Could not save."));
            });
        }

        function reset(index) {
            var m = state.visible[index];
            var lang = state.language;
            confirmAdmin("Go back to the pack text for “" + m.msgid + "”?").then(function (confirmed) {
                if (!confirmed) {
                    return;
                }
                apiDelete(wordingURL(lang) + "?msgid=" + encodeURIComponent(m.msgid)).then(function (body) {
                    if (body && body.error) {
                        setStatus(index, extractErrorMessage(body, "Could not reset."));
                        return;
                    }
                    m.override = null;
                    if (lang === state.language) {
                        paint();
                    }
                    showAdminToast("Reset to the pack text.", "success");
                }).catch(function (err) {
                    setStatus(index, extractErrorMessage(err, "Could not reset."));
                });
            });
        }

        grid.addEventListener("click", function (e) {
            var btn = e.target.closest("button[data-action]");
            if (!btn || !grid.contains(btn)) {
                return;
            }
            var action = btn.getAttribute("data-action");
            var index = parseInt(btn.getAttribute("data-index"), 10);
            if (action === "prev" || action === "next") {
                state.page += action === "next" ? 1 : -1;
                paint();
            } else if (action === "save") {
                save(index);
            } else if (action === "reset") {
                reset(index);
            }
        });
        search.addEventListener("input", function () {
            state.page = 1;
            paint();
        });
        show.addEventListener("change", function () {
            state.page = 1;
            paint();
        });
        langSel.addEventListener("change", load);

        api("/admin/wording").then(function (body) {
            var langs = body && body.data && body.data.languages;
            if (!Array.isArray(langs)) {
                fail(body, "Failed to load store languages.");
                return;
            }
            if (langs.length === 0) {
                grid.innerHTML = adminAlertHTML("No store offers a language yet.", "info");
                return;
            }
            var html = "";
            var preferred = langs[0];
            for (var i = 0; i < langs.length; i++) {
                html += '<option value="' + esc(langs[i]) + '">' + esc(langs[i]) + "</option>";
                if (preferred === "en" && langs[i] !== "en") {
                    preferred = langs[i];
                }
            }
            langSel.innerHTML = html;
            langSel.value = preferred;
            langSel.disabled = false;
            load();
        }).catch(function (err) {
            fail(err, "Failed to load store languages.");
        });
    }

    function renderEmailTemplatesGrid(container) {
        container.innerHTML = '<h2>Email Templates</h2>' +
            '<p class="admin-form-hint">Transactional templates. Overrides apply for the default store. Auth, claim, and voucher templates are view-only.</p>' +
            '<div id="email-templates-grid"></div>';

        var grid = document.getElementById("email-templates-grid");
        api("/admin/email-templates").then(function (body) {
            if (body && body.error && body.error.code === "forbidden") {
                grid.innerHTML = '<p role="alert">Your account does not have content access.</p>';
                return;
            }
            var items = body && body.data;
            if (!Array.isArray(items)) {
                grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Failed to load email templates.")) + "</p>";
                return;
            }
            var html = '<table class="admin-table admin-table-list"><thead><tr>' +
                "<th>Template</th><th>Name</th><th>Source</th><th>Locales</th><th>Writable</th>" +
                "</tr></thead><tbody>";
            if (items.length === 0) {
                html += emptyStateCell(5, "No templates registered.");
            } else {
                for (var i = 0; i < items.length; i++) {
                    var item = items[i] || {};
                    var name = item.name || "";
                    var href = "/admin/content/email-templates/" + encodeURIComponent(name);
                    html += "<tr>" +
                        '<td><a href="' + href + '" data-link>' + esc(emailTemplateLabel(name)) + "</a></td>" +
                        "<td><code>" + esc(name) + "</code></td>" +
                        "<td>" + esc(item.source || "") + "</td>" +
                        "<td>" + esc(formatEmailTemplateLocales(item.locales)) + "</td>" +
                        "<td>" + (item.writable ? "Yes" : "No") + "</td>" +
                        "</tr>";
                }
            }
            html += "</tbody></table>";
            grid.innerHTML = html;
        }).catch(function (err) {
            grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load email templates.")) + "</p>";
        });
    }

    function renderEmailTemplateEdit(container, templateName) {
        container.innerHTML =
            '<p class="admin-back"><a href="/admin/content/email-templates" data-link>Back to email templates</a></p>' +
            "<h2>" + esc(emailTemplateLabel(templateName)) + "</h2>" +
            '<p class="admin-form-hint"><code>' + esc(templateName) + "</code></p>" +
            '<div id="email-template-msg"></div>' +
            '<div id="email-template-editor"><p>Loading…</p></div>';

        var msg = document.getElementById("email-template-msg");
        var editor = document.getElementById("email-template-editor");
        if (!emailTemplatesUI) {
            msg.innerHTML = '<p role="alert">Email template UI helpers failed to load.</p>';
            editor.innerHTML = "";
            return;
        }

        Promise.all([
            api("/admin/email-templates"),
            api("/admin/email-templates/" + encodeURIComponent(templateName)),
            api("/admin/stores")
        ]).then(function (results) {
            if (!editor.isConnected) {
                return;
            }
            var listResult = emailTemplatesUI.listLoadResult(results[0]);
            if (!listResult.ok) {
                msg.innerHTML = '<p role="alert">' + esc(listResult.forbidden
                    ? "Your account does not have content access."
                    : listResult.message) + "</p>";
                editor.innerHTML = "";
                return;
            }
            var getBody = results[1];
            if (getBody && getBody.error) {
                msg.innerHTML = '<p role="alert">' + esc(getBody.error.code === "forbidden"
                    ? "Your account does not have content access."
                    : extractErrorMessage(getBody, "Failed to load template.")) + "</p>";
                editor.innerHTML = "";
                return;
            }
            var storesBody = results[2];
            var storesRaw = (storesBody && storesBody.data && storesBody.data.stores)
                ? storesBody.data.stores
                : (Array.isArray(adminScopeStores) ? adminScopeStores : []);
            var stores = normalizeStores(storesRaw);
            var defaultStore = null;
            for (var s = 0; s < stores.length; s++) {
                if (stores[s].is_default) {
                    defaultStore = stores[s];
                    break;
                }
            }
            var meta = emailTemplatesUI.findListMeta(listResult.items, templateName);
            var tpl = (getBody && getBody.data) || {};
            var templateWritable = !!tpl.writable;
            var locales = (meta && Array.isArray(meta.locales)) ? meta.locales.slice() : [];
            bindEmailTemplateEditor(editor, msg, templateName, tpl, templateWritable, locales, defaultStore);
        }).catch(function (err) {
            if (!editor.isConnected) {
                return;
            }
            msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load template.")) + "</p>";
            editor.innerHTML = "";
        });
    }

    function bindEmailTemplateEditor(editor, msg, templateName, tpl, templateWritable, locales, defaultStore) {
        var ui = emailTemplatesUI;
        var hasContentWrite = userHasPermission("content.write");
        var canWrite = ui.canShowWriteControls(templateWritable, hasContentWrite);
        var session = ui.createScopedEditorSession(editor);
        var baseline = ui.baselineFromRow(tpl);
        var localeOptions = [];
        var seen = {};
        var loadingLocale = false;
        var writing = false;
        var testSendInFlight = false;

        function addLocaleOption(loc) {
            var key = loc == null ? "" : String(loc);
            if (seen[key]) {
                return false;
            }
            seen[key] = true;
            localeOptions.push(key);
            return true;
        }
        addLocaleOption("");
        for (var i = 0; i < locales.length; i++) {
            addLocaleOption(locales[i]);
        }
        addLocaleOption(baseline.locale);

        function metaHTML(row) {
            var parts = ["Source: <strong>" + esc(row.source || "") + "</strong>"];
            if (row.updated_at) {
                parts.push("Updated: " + esc(String(row.updated_at)));
            }
            if (row.updated_by) {
                parts.push("By: " + esc(String(row.updated_by)));
            }
            return '<p class="admin-form-hint" id="email-template-meta">' + parts.join(" · ") + "</p>";
        }

        function bannerHTML() {
            var defID = defaultStore && defaultStore.id ? defaultStore.id : "";
            if (!ui.defaultStoreBannerNeeded(adminScope.store_id, defID)) {
                return "";
            }
            var label = (defaultStore && defaultStore.name) ? defaultStore.name : "default store";
            return '<p class="admin-form-hint" role="status" id="email-template-store-banner">' +
                "Header store is not the default. Save, revert, and test-send still apply to the default store (" +
                esc(label) + ").</p>";
        }

        function rebuildLocaleSelect(fields, selected) {
            if (!fields.localeSelect) {
                return;
            }
            fields.localeSelect.innerHTML = ui.buildLocaleOptionsHTML(localeOptions, selected, esc);
            fields.localeSelect.value = selected;
        }

        function updateMeta(row) {
            var el = session.q("email-template-meta");
            if (el) {
                el.outerHTML = metaHTML(row || {});
            }
        }

        function collectFields() {
            var subjectInput = session.q("email-template-subject");
            var bodyInput = session.q("email-template-body");
            if (subjectInput) {
                subjectInput.dataset.ro = canWrite ? "0" : "1";
            }
            if (bodyInput) {
                bodyInput.dataset.ro = canWrite ? "0" : "1";
            }
            return {
                form: session.q("email-template-form"),
                localeSelect: session.q("email-template-locale"),
                subjectInput: subjectInput,
                bodyInput: bodyInput,
                saveBtn: session.q("email-template-save"),
                revertBtn: session.q("email-template-revert"),
                testBtn: session.q("email-template-test-send"),
                testToInput: session.q("email-template-test-to"),
                addLocaleBtn: session.q("email-template-add-locale"),
                newLocaleInput: session.q("email-template-new-locale"),
                previewBtn: session.q("email-template-preview-btn"),
                previewMeta: session.q("email-template-preview-meta"),
                previewSubject: session.q("email-template-preview-subject"),
                previewFrame: session.q("email-template-preview-frame")
            };
        }

        function restoreReadOnlyFields(fields) {
            if (!canWrite) {
                if (fields.subjectInput) {
                    fields.subjectInput.disabled = true;
                }
                if (fields.bodyInput) {
                    fields.bodyInput.disabled = true;
                }
            }
        }

        function unlockForm() {
            var fields = collectFields();
            ui.setWriteControlsLocked(fields, false);
            restoreReadOnlyFields(fields);
            syncTestSendEnabled(fields);
        }

        function syncTestSendEnabled(fields) {
            if (!canWrite || !fields.testBtn) {
                return;
            }
            var clean = ui.formMatchesBaseline(
                fields.subjectInput ? fields.subjectInput.value : "",
                fields.bodyInput ? fields.bodyInput.value : "",
                fields.localeSelect ? fields.localeSelect.value : "",
                baseline
            );
            ui.setTestSendEnabled(fields.testBtn, clean && !loadingLocale && !writing && !testSendInFlight);
        }

        function refreshPreview() {
            if (!session.alive()) {
                return;
            }
            var fields = collectFields();
            var locale = baseline.locale;
            var url = "/admin/email-templates/" + encodeURIComponent(templateName) + "/preview";
            if (locale) {
                url += "?locale=" + encodeURIComponent(locale);
            }
            var previewTicket = session.beginPreview();
            api(url, { method: "POST", body: "{}" }).then(function (body) {
                if (session.settlePreview(previewTicket) !== "apply") {
                    return;
                }
                if (body && body.error) {
                    if (fields.previewMeta) {
                        fields.previewMeta.innerHTML = '<span role="alert">' +
                            esc(extractErrorMessage(body, "Preview failed.")) + "</span>";
                    }
                    return;
                }
                ui.paintPreview({
                    meta: fields.previewMeta,
                    subject: fields.previewSubject,
                    frame: fields.previewFrame
                }, (body && body.data) || {}, previewTicket);
            }).catch(function (err) {
                if (session.settlePreview(previewTicket) !== "apply") {
                    return;
                }
                if (fields.previewMeta) {
                    fields.previewMeta.innerHTML = '<span role="alert">' +
                        esc(extractErrorMessage(err, "Preview failed.")) + "</span>";
                }
            });
        }

        function applyLoadedRow(row, statusHTML) {
            if (!session.alive()) {
                return;
            }
            var fields = collectFields();
            var loc = row.locale != null ? String(row.locale) : "";
            addLocaleOption(loc);
            rebuildLocaleSelect(fields, loc);
            baseline = ui.applyRowToFields(fields, row);
            updateMeta(row);
            loadingLocale = false;
            writing = false;
            ui.setWriteControlsLocked(fields, false);
            restoreReadOnlyFields(fields);
            syncTestSendEnabled(fields);
            if (statusHTML && msg && msg.isConnected) {
                msg.innerHTML = statusHTML;
            }
            refreshPreview();
        }

        function loadLocale(requestedLocale, statusHTML) {
            if (!session.alive()) {
                return;
            }
            var fields = collectFields();
            var previous = baseline.locale;
            if (fields.localeSelect) {
                fields.localeSelect.value = previous;
            }
            loadingLocale = true;
            ui.setWriteControlsLocked(fields, true);
            syncTestSendEnabled(fields);
            // Keep a pending status (e.g. revert) until applyLoadedRow; otherwise clear.
            if (!statusHTML && msg && msg.isConnected) {
                msg.innerHTML = "";
            }
            var ticket = session.beginLocaleLoad();
            var qs = requestedLocale ? ("?locale=" + encodeURIComponent(requestedLocale)) : "";
            api("/admin/email-templates/" + encodeURIComponent(templateName) + qs).then(function (body) {
                var outcome = session.settleLocaleLoad(ticket);
                if (outcome === "detached" || outcome === "stale-ignore") {
                    return;
                }
                if (outcome === "stale-unlock") {
                    loadingLocale = false;
                    unlockForm();
                    return;
                }
                if (body && body.error) {
                    loadingLocale = false;
                    writing = false;
                    fields = collectFields();
                    if (fields.localeSelect) {
                        fields.localeSelect.value = previous;
                    }
                    unlockForm();
                    if (msg && msg.isConnected) {
                        msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Failed to load locale.")) + "</p>";
                    }
                    return;
                }
                applyLoadedRow((body && body.data) || { locale: requestedLocale }, statusHTML);
            }).catch(function (err) {
                var outcome = session.settleLocaleLoad(ticket);
                if (outcome === "detached" || outcome === "stale-ignore") {
                    return;
                }
                loadingLocale = false;
                writing = false;
                if (outcome === "stale-unlock" || outcome === "apply") {
                    fields = collectFields();
                    if (fields.localeSelect) {
                        fields.localeSelect.value = previous;
                    }
                    unlockForm();
                }
                if (outcome === "apply" && msg && msg.isConnected) {
                    msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load locale.")) + "</p>";
                }
            });
        }

        editor.innerHTML = ui.editorShellHTML({
            canWrite: canWrite,
            templateWritable: templateWritable,
            hasContentWrite: hasContentWrite,
            selectedLocale: baseline.locale,
            localeOptions: localeOptions,
            escText: esc,
            metaHTML: metaHTML(tpl || {}),
            bannerHTML: bannerHTML()
        });

        var fields = collectFields();
        ui.applyRowToFields(fields, tpl || {});
        restoreReadOnlyFields(fields);
        syncTestSendEnabled(fields);

        if (fields.localeSelect) {
            fields.localeSelect.addEventListener("change", function () {
                loadLocale(fields.localeSelect.value);
            });
        }

        function runAddLocale() {
            var input = session.q("email-template-new-locale");
            var parsed = ui.normalizeLocaleInput(input ? input.value : "");
            if (!parsed.ok) {
                msg.innerHTML = '<p role="alert">Enter a valid locale (e.g. de). Tags like und are rejected.</p>';
                return;
            }
            if (parsed.locale === "") {
                msg.innerHTML = '<p role="alert">Enter a locale (e.g. de).</p>';
                return;
            }
            addLocaleOption(parsed.locale);
            rebuildLocaleSelect(collectFields(), baseline.locale);
            loadLocale(parsed.locale);
        }

        function finishTestSend(sideTicket, onApply) {
            var outcome = session.settleSideAction(sideTicket);
            var plan = ui.sideActionControlPlan(outcome, loadingLocale, writing);
            if (plan.clearInFlight) {
                testSendInFlight = false;
            }
            if (plan.unlockForm) {
                unlockForm();
            } else if (plan.syncOnly) {
                // Locale/write still owns the lock; only refresh the button flag.
                syncTestSendEnabled(collectFields());
            }
            if (plan.paintStatus && typeof onApply === "function") {
                onApply();
            }
            return plan;
        }

        function runTestSend() {
            var f = collectFields();
            if (!session.alive() || loadingLocale || writing) {
                return;
            }
            if (testSendInFlight) {
                msg.innerHTML = '<p role="status">Test send in progress…</p>';
                return;
            }
            // Dirty check before the disabled-button return so Enter in To still explains why.
            if (!ui.formMatchesBaseline(
                f.subjectInput ? f.subjectInput.value : "",
                f.bodyInput ? f.bodyInput.value : "",
                f.localeSelect ? f.localeSelect.value : "",
                baseline
            )) {
                msg.innerHTML = '<p role="alert">Save your edits before test-send. The mail uses the saved render.</p>';
                return;
            }
            if (f.testBtn && f.testBtn.disabled) {
                return;
            }
            var toInput = session.q("email-template-test-to");
            var to = toInput ? String(toInput.value || "").trim() : "";
            if (!to) {
                msg.innerHTML = '<p role="alert">Enter a test recipient email.</p>';
                return;
            }
            var sentLocale = baseline.locale;
            testSendInFlight = true;
            // Lock locale + To for the SMTP request (same lock set as locale/write).
            ui.setWriteControlsLocked(f, true);
            syncTestSendEnabled(f);
            var sideTicket = session.beginSideAction();
            api("/admin/email-templates/" + encodeURIComponent(templateName) + "/test-send", {
                method: "POST",
                body: JSON.stringify({ to: to, locale: sentLocale })
            }).then(function (body) {
                finishTestSend(sideTicket, function () {
                    if (body && body.error) {
                        var code = body.error.code || "";
                        var errMsg = extractErrorMessage(body, "Test send failed.");
                        if (code === "rate_limited") {
                            errMsg = "Test send rate limited. Wait about 30 seconds and try again.";
                        }
                        msg.innerHTML = '<p role="alert">' + esc(errMsg) + "</p>";
                        return;
                    }
                    var data = (body && body.data) || {};
                    var locLabel = ui.formatTestSendLocaleLabel(sentLocale, data);
                    msg.innerHTML = "<p>Test sent to " + esc(data.to || to) +
                        " (" + esc(locLabel) + ")" +
                        (data.subject ? (" — " + esc(data.subject)) : "") + ".</p>";
                });
            }).catch(function (err) {
                finishTestSend(sideTicket, function () {
                    msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Test send failed.")) + "</p>";
                });
            });
        }

        if (fields.addLocaleBtn) {
            fields.addLocaleBtn.addEventListener("click", function () {
                runAddLocale();
            });
        }
        if (fields.newLocaleInput) {
            fields.newLocaleInput.addEventListener("keydown", function (e) {
                if (e.key === "Enter") {
                    e.preventDefault();
                    runAddLocale();
                }
            });
        }

        if (fields.subjectInput) {
            fields.subjectInput.addEventListener("input", function () {
                syncTestSendEnabled(collectFields());
            });
        }
        if (fields.bodyInput) {
            fields.bodyInput.addEventListener("input", function () {
                syncTestSendEnabled(collectFields());
            });
        }

        if (canWrite && fields.form) {
            fields.form.addEventListener("submit", function (e) {
                e.preventDefault();
                if (loadingLocale || writing || !session.alive()) {
                    return;
                }
                var f = collectFields();
                var payload = {
                    subject: f.subjectInput ? f.subjectInput.value : "",
                    body: f.bodyInput ? f.bodyInput.value : "",
                    locale: baseline.locale
                };
                writing = true;
                var writeTicket = session.beginWrite();
                ui.setWriteControlsLocked(f, true);
                syncTestSendEnabled(f);
                api("/admin/email-templates/" + encodeURIComponent(templateName), {
                    method: "PUT",
                    body: JSON.stringify(payload)
                }).then(function (body) {
                    var outcome = session.settleWrite(writeTicket);
                    writing = false;
                    if (outcome !== "apply") {
                        return;
                    }
                    if (body && body.error) {
                        unlockForm();
                        msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Save failed.")) + "</p>";
                        return;
                    }
                    var saved = (body && body.data) || payload;
                    addLocaleOption(saved.locale != null ? String(saved.locale) : payload.locale);
                    applyLoadedRow(saved, "<p>Saved.</p>");
                }).catch(function (err) {
                    writing = false;
                    if (session.settleWrite(writeTicket) !== "apply") {
                        return;
                    }
                    unlockForm();
                    msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Save failed.")) + "</p>";
                });
            });

            if (fields.revertBtn) {
                fields.revertBtn.addEventListener("click", function () {
                    if (loadingLocale || writing || !session.alive()) {
                        return;
                    }
                    var locLabel = ui.formatLocaleLabel(baseline.locale);
                    confirmAdmin("Revert " + templateName + " (" + locLabel + ") to the file/builtin template?").then(function (confirmed) {
                        if (!confirmed) {
                            return;
                        }
                        var hadDb = baseline.source === "db";
                        var localeAtStart = baseline.locale;
                        var qs = localeAtStart ? ("?locale=" + encodeURIComponent(localeAtStart)) : "";
                        writing = true;
                        var writeTicket = session.beginWrite();
                        ui.setWriteControlsLocked(collectFields(), true);
                        syncTestSendEnabled(collectFields());
                        var statusHTML = "<p>" + esc(ui.revertMessage(hadDb)) + "</p>";
                        apiDelete("/admin/email-templates/" + encodeURIComponent(templateName) + qs).then(function (body) {
                            var outcome = session.settleWrite(writeTicket);
                            writing = false;
                            if (outcome !== "apply") {
                                return;
                            }
                            if (body && body.error) {
                                unlockForm();
                                msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Revert failed.")) + "</p>";
                                return;
                            }
                            loadLocale(localeAtStart, statusHTML);
                        }).catch(function (err) {
                            writing = false;
                            if (session.settleWrite(writeTicket) !== "apply") {
                                return;
                            }
                            unlockForm();
                            msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Revert failed.")) + "</p>";
                        });
                    });
                });
            }

            if (fields.testBtn) {
                fields.testBtn.addEventListener("click", function () {
                    runTestSend();
                });
            }
            var testTo = session.q("email-template-test-to");
            if (testTo) {
                testTo.addEventListener("keydown", function (e) {
                    if (e.key === "Enter") {
                        e.preventDefault();
                        runTestSend();
                    }
                });
            }
        }

        if (fields.previewBtn) {
            fields.previewBtn.addEventListener("click", function () {
                // Preview uses its own sequence — must not retire the locale lock ticket.
                refreshPreview();
            });
        }

        refreshPreview();
    }

    function renderAbandonedCartSettingsPage(container) {
        container.innerHTML =
            '<h2>Abandoned Cart</h2>' +
            '<p class="admin-form-hint">Send reminder emails to signed-in customers who leave items in their cart.</p>' +
            '<div class="settings-grid">' +
            '<section><h3>Recovery emails</h3><div id="abandoned-cart-msg"></div><form id="abandoned-cart-form"></form></section>' +
            '</div>';

        api('/admin/config?group=marketing').then(function (body) {
            if (body && body.error) {
                if (body.error.code === 'forbidden') {
                    container.innerHTML = '<h2>Abandoned Cart</h2><p role="alert">Your account does not have settings access.</p>';
                    return;
                }
                container.innerHTML = '<h2>Abandoned Cart</h2><p role="alert">' + esc(extractErrorMessage(body, 'Failed to load abandoned cart settings.')) + '</p>';
                return;
            }
            if (!body || !body.data || typeof body.data !== 'object') {
                container.innerHTML = '<h2>Abandoned Cart</h2><p role="alert">' + esc(extractErrorMessage(body, 'Failed to load abandoned cart settings.')) + '</p>';
                return;
            }
            var payload = settingsPayloadFromResult(body);
            renderAbandonedCartSettingsForm(payload.entries);
        }).catch(function (err) {
            container.innerHTML = '<h2>Abandoned Cart</h2><p role="alert">' + esc(extractErrorMessage(err, 'Failed to load abandoned cart settings.')) + '</p>';
        });
    }

    function renderAbandonedCartSettingsForm(settings) {
        var form = document.getElementById('abandoned-cart-form');
        if (!form) {
            return;
        }
        var enabled = truthy(valueOf(settings, 'marketing.cart_recovery.enabled', true));
        var delayHours = valueOf(settings, 'marketing.cart_recovery.delay_hours', 24);
        form.innerHTML = '' +
            '<label><input type="checkbox" name="cart_recovery_enabled" ' + (enabled ? 'checked' : '') + '> Send abandoned cart recovery emails</label>' +
            '<small class="admin-form-hint">When disabled, the scheduled recovery job skips sending emails. Carts stay active so shoppers can return anytime.</small>' +
            '<label>Delay (hours)<input type="number" name="cart_recovery_delay_hours" min="1" max="720" step="1" value="' + esc(String(delayHours)) + '"></label>' +
            '<small class="admin-form-hint">Hours of inactivity before the first recovery email is sent (1–720).</small>' +
            '<p class="admin-form-hint">Email template: <a href="/admin/content/email-templates/cart_recovery" data-link><strong>cart_recovery</strong></a> (“You left items in your cart”). Configure SMTP under ' + adminScreenLink('/admin/settings', { suffix: ' → Email', fragment: 'settings-email' }) + '.</p>' +
            '<button type="submit">Save</button>';
        form.addEventListener('submit', function (e) {
            e.preventDefault();
            var delay = parseInt(form.elements.cart_recovery_delay_hours.value, 10);
            if (!Number.isFinite(delay) || delay < 1 || delay > 720) {
                setSettingsMessage('abandoned-cart-msg', 'Delay must be between 1 and 720 hours.', true);
                return;
            }
            saveSettingsEntries('abandoned-cart-msg', {
                'marketing.cart_recovery.enabled': !!form.elements.cart_recovery_enabled.checked,
                'marketing.cart_recovery.delay_hours': delay
            });
        });
    }

    // PR-1979: storefront recommendation switches (Marketing → Recommendations).
    function renderRecommendationSettingsPage(container) {
        container.innerHTML =
            '<h2>Recommendations</h2>' +
            '<p class="admin-form-hint">Choose which product suggestions the storefront shows.</p>' +
            '<div class="settings-grid">' +
            '<section><h3>Product page</h3><div id="recommendations-msg"></div><form id="recommendations-form"></form></section>' +
            '</div>';

        api('/admin/config?group=marketing').then(function (body) {
            if (body && body.error) {
                if (body.error.code === 'forbidden') {
                    container.innerHTML = '<h2>Recommendations</h2><p role="alert">Your account does not have settings access.</p>';
                    return;
                }
                container.innerHTML = '<h2>Recommendations</h2><p role="alert">' + esc(extractErrorMessage(body, 'Failed to load recommendation settings.')) + '</p>';
                return;
            }
            if (!body || !body.data || typeof body.data !== 'object') {
                container.innerHTML = '<h2>Recommendations</h2><p role="alert">' + esc(extractErrorMessage(body, 'Failed to load recommendation settings.')) + '</p>';
                return;
            }
            renderRecommendationSettingsForm(settingsPayloadFromResult(body).entries);
        }).catch(function (err) {
            container.innerHTML = '<h2>Recommendations</h2><p role="alert">' + esc(extractErrorMessage(err, 'Failed to load recommendation settings.')) + '</p>';
        });
    }

    function renderRecommendationSettingsForm(settings) {
        var form = document.getElementById('recommendations-form');
        if (!form) {
            return;
        }
        var similar = truthy(valueOf(settings, 'marketing.similar_products.enabled', true));
        var upsell = truthy(valueOf(settings, 'marketing.upsell.enabled', true));
        var crossSell = truthy(valueOf(settings, 'marketing.cross_sell.enabled', true));
        form.innerHTML = '' +
            '<label><input type="checkbox" name="similar_products_enabled" ' + (similar ? 'checked' : '') + '> Show similar products on the product page</label>' +
            '<small class="admin-form-hint">Up to 8 products from the same category, the ones sharing the most attribute values first. Hidden and not purchasable products are left out.</small>' +
            '<label><input type="checkbox" name="upsell_enabled" ' + (upsell ? 'checked' : '') + '> Show upsells on the product page</label>' +
            '<small class="admin-form-hint">The products picked under Related products → Upsells on each product form (' + adminScreenLink('/admin/products') + '), in that order.</small>' +
            '<label><input type="checkbox" name="cross_sell_enabled" ' + (crossSell ? 'checked' : '') + '> Show cross-sells in the cart</label>' +
            '<small class="admin-form-hint">The cross-sells of the products in the cart, without products already in it.</small>' +
            '<button type="submit">Save</button>';
        form.addEventListener('submit', function (e) {
            e.preventDefault();
            saveSettingsEntries('recommendations-msg', {
                'marketing.similar_products.enabled': !!form.elements.similar_products_enabled.checked,
                'marketing.upsell.enabled': !!form.elements.upsell_enabled.checked,
                'marketing.cross_sell.enabled': !!form.elements.cross_sell_enabled.checked
            });
        });
    }

    var storeInfoUI = (typeof ShopandaStoreInformationAdminUI !== "undefined")
        ? ShopandaStoreInformationAdminUI
        : null;
    var storeInfoLoadGate = storeInfoUI && storeInfoUI.newStoreInfoLoadGate
        ? storeInfoUI.newStoreInfoLoadGate()
        : {
            start: function (storeID) {
                var captured = storeID || "";
                return {
                    storeID: captured,
                    isCurrent: function (currentStoreID) {
                        return captured === (currentStoreID || "");
                    }
                };
            }
        };
    var storeInfoTaxPanelGate = storeInfoUI && storeInfoUI.newTaxPanelLoadGate
        ? storeInfoUI.newTaxPanelLoadGate()
        : {
            start: function () {
                return { isCurrent: function () { return true; } };
            }
        };

    function storeInfoEscAttr(s) {
        if (storeInfoUI && storeInfoUI.escAttr) {
            return storeInfoUI.escAttr(s);
        }
        return esc(s);
    }

    function storeInfoScopeMatches(capturedStoreID) {
        if (storeInfoUI && storeInfoUI.shouldApplyWriteResult) {
            return storeInfoUI.shouldApplyWriteResult(capturedStoreID, adminScope.store_id);
        }
        return (capturedStoreID || "") === (adminScope.store_id || "");
    }

    function storeInfoSuccessReloadMessage(successMessage, errorMessage) {
        if (storeInfoUI && storeInfoUI.composeSuccessReloadMessage) {
            return storeInfoUI.composeSuccessReloadMessage(successMessage, errorMessage);
        }
        return (successMessage ? successMessage + " " : "") + "Reload failed: " + (errorMessage || "unknown error");
    }

    function normalizeTaxIdentifierTypes(raw) {
        if (!Array.isArray(raw)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < raw.length; i++) {
            var t = raw[i] || {};
            var code = pick(t, "code", "Code");
            if (!code) {
                continue;
            }
            out.push({
                code: code,
                label: pick(t, "label", "Label") || code,
                countries: pick(t, "countries", "Countries") || [],
                region: pick(t, "region", "Region") || "",
                format_hint: pick(t, "format_hint", "FormatHint") || ""
            });
        }
        return out;
    }

    function normalizeTaxIdentifiers(raw) {
        if (!Array.isArray(raw)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < raw.length; i++) {
            var ti = raw[i] || {};
            var typ = pick(ti, "type", "Type");
            if (!typ) {
                continue;
            }
            out.push({
                type: typ,
                value: pick(ti, "value", "Value") || ""
            });
        }
        return out;
    }

    function renderStoreInfoScopeBanner(store, storeID) {
        var banner = document.getElementById("store-info-scope-banner");
        if (!banner) {
            return;
        }
        var copy = storeInfoUI && storeInfoUI.scopeBannerCopy
            ? storeInfoUI.scopeBannerCopy(store, storeID)
            : { text: store ? ("Editing store: " + (store.name || store.id)) : (storeID ? ("Editing store id " + storeID) : "Select a store.") };
        banner.innerHTML = "<p><strong>" + esc(copy.text) + "</strong></p>";
    }

    var themesUI = (typeof ShopandaThemesAdminUI !== "undefined") ? ShopandaThemesAdminUI : null;
    var themesLoadGate = themesUI && themesUI.newThemesLoadGate
        ? themesUI.newThemesLoadGate()
        : { start: function (storeID) { return { storeID: storeID || "", isCurrent: function () { return true; } }; } };

    function renderThemesPage(container) {
        var ticket = themesLoadGate.start(adminScope.store_id || "");
        var shell = themesUI && themesUI.pageShellHTML ? themesUI.pageShellHTML() : "<h2>Themes</h2><div id=\"themes-grid-host\"></div>";
        container.innerHTML = shell;

        var catalogPayload = null;
        var previewObjectURLs = {};
        var previewControllers = {};
        var maxShot = (themesUI && themesUI.MAX_SCREENSHOT_BYTES) || (2 * 1024 * 1024);

        function revokeAllPreviews() {
            Object.keys(previewControllers).forEach(function (code) {
                try { previewControllers[code].abort(); } catch (e) { /* ignore */ }
            });
            previewControllers = {};
            Object.keys(previewObjectURLs).forEach(function (code) {
                try { URL.revokeObjectURL(previewObjectURLs[code]); } catch (e) { /* ignore */ }
            });
            previewObjectURLs = {};
        }

        // Wipe of #admin-content on navigation must not leak blob URLs.
        var previousUnload = container._themesPageCleanup;
        if (typeof previousUnload === "function") {
            previousUnload();
        }
        container._themesPageCleanup = revokeAllPreviews;

        function setThemesMessage(message, isError) {
            var el = document.getElementById("themes-msg");
            if (!el) {
                return;
            }
            if (!message) {
                el.innerHTML = "";
                return;
            }
            el.innerHTML = '<p role="alert"' + (isError ? ' class="error"' : "") + ">" + esc(message) + "</p>";
        }

        function showWarning(text) {
            var banner = document.getElementById("themes-warning");
            if (!banner) {
                return;
            }
            if (!text) {
                banner.hidden = true;
                banner.innerHTML = "";
                return;
            }
            banner.hidden = false;
            banner.innerHTML = "<p role=\"status\"><strong>" + esc(text) + "</strong></p>";
        }

        function paintScopeBanner(store, storeID) {
            var banner = document.getElementById("themes-scope-banner");
            if (!banner) {
                return;
            }
            if (!storeID) {
                banner.innerHTML = "<p><strong>Select a store in the header switcher to activate themes.</strong></p>";
                return;
            }
            var label = store ? (store.name || store.id) : storeID;
            banner.innerHTML = "<p><strong>Editing store: " + esc(label) + "</strong></p>";
        }

        function loadThemeScreenshots(host, themes) {
            if (!host || !themes || !themesUI) {
                return;
            }
            themes.forEach(function (theme) {
                if (!theme || !theme.has_screenshot || !theme.code) {
                    return;
                }
                var code = theme.code;
                var box = null;
                host.querySelectorAll("[data-theme-preview]").forEach(function (el) {
                    if (el.getAttribute("data-theme-preview") === code) {
                        box = el;
                    }
                });
                if (!box) {
                    return;
                }
                if (previewObjectURLs[code] && box.querySelector("img")) {
                    return;
                }
                if (previewControllers[code]) {
                    try { previewControllers[code].abort(); } catch (e) { /* ignore */ }
                }
                var controller = typeof AbortController !== "undefined" ? new AbortController() : null;
                if (controller) {
                    previewControllers[code] = controller;
                }
                var headers = buildHeaders({});
                fetch(API_BASE + "/admin/themes/" + encodeURIComponent(code) + "/screenshot", {
                    headers: headers,
                    signal: controller ? controller.signal : undefined
                }).then(function (res) {
                    if (!ticket.isCurrent(adminScope.store_id)) {
                        return null;
                    }
                    if (res.status === 401) {
                        clearToken();
                        setLoginMessage("Your session expired. Sign in again to continue.");
                        navigateTo("/admin");
                        return null;
                    }
                    if (!res.ok) {
                        themesUI.setPreviewFallback(box, "Preview unavailable");
                        return null;
                    }
                    var len = parseInt(res.headers.get("Content-Length") || "0", 10);
                    if (len > maxShot) {
                        themesUI.setPreviewFallback(box, "Preview unavailable");
                        return null;
                    }
                    return res.blob().then(function (blob) {
                        if (!blob || !ticket.isCurrent(adminScope.store_id)) {
                            return null;
                        }
                        if (blob.size > maxShot) {
                            themesUI.setPreviewFallback(box, "Preview unavailable");
                            return null;
                        }
                        if (previewObjectURLs[code]) {
                            try { URL.revokeObjectURL(previewObjectURLs[code]); } catch (e) { /* ignore */ }
                        }
                        var url = URL.createObjectURL(blob);
                        previewObjectURLs[code] = url;
                        themesUI.applyPreviewImage(box, url, theme.name || theme.code);
                        return null;
                    });
                }).catch(function (err) {
                    if (err && err.name === "AbortError") {
                        return;
                    }
                    if (!ticket.isCurrent(adminScope.store_id)) {
                        return;
                    }
                    themesUI.setPreviewFallback(box, "Preview unavailable");
                }).then(function () {
                    if (previewControllers[code] === controller) {
                        delete previewControllers[code];
                    }
                });
            });
        }

        // Bumped on every Activate click. Catalog GET handlers ignore stale gens.
        var activateGen = 0;
        var activateInFlight = "";

        // Apply activate result to local catalog before any refresh so the badge
        // matches the server even if GET fails afterward. Keep activateInFlight
        // so buttons stay disabled until the matching refresh settles.
        function applyLocalActive(active) {
            var themes = (catalogPayload && catalogPayload.themes) || [];
            var next = {
                code: "",
                warning: ""
            };
            if (typeof active === "string") {
                next.code = active;
            } else if (active && typeof active === "object") {
                next.code = String(active.code || "");
                next.warning = String(active.warning || "");
            }
            catalogPayload = { themes: themes, active: next };
            showWarning(next.warning);
            setActivatingState(activateInFlight);
        }

        function isCurrentActivate(gen) {
            return ticket.isCurrent(adminScope.store_id) && gen === activateGen;
        }

        function bindActivateButtons(host) {
            if (!host) {
                return;
            }
            host.querySelectorAll(".theme-activate-btn").forEach(function (btn) {
                btn.addEventListener("click", function () {
                    var code = btn.getAttribute("data-theme-code") || "";
                    if (!code || !ticket.isCurrent(adminScope.store_id)) {
                        return;
                    }
                    confirmAdmin("Activate theme \"" + code + "\" for the current store? " +
                        "That store's storefront switches to it on this process; other running processes pick it up on restart.", { danger: false }).then(function (confirmed) {
                        if (!confirmed) {
                            return;
                        }
                        activateGen += 1;
                        var gen = activateGen;
                        activateInFlight = code;
                        setThemesMessage("", false);
                        setActivatingState(code);
                        api("/admin/themes/active", {
                            method: "PUT",
                            body: JSON.stringify({ code: code })
                        }).then(function (body) {
                            if (!isCurrentActivate(gen)) {
                                return;
                            }
                            if (body && body.error && body.error.code === "forbidden") {
                                activateInFlight = "";
                                revokeAllPreviews();
                                container.innerHTML = "<h2>Themes</h2><p role=\"alert\">Your account does not have settings access.</p>";
                                return;
                            }
                            if (body && body.error) {
                                activateInFlight = "";
                                setThemesMessage(extractErrorMessage(body, "Failed to activate theme."), true);
                                setActivatingState("");
                                return;
                            }
                            var putActive = body && body.data && body.data.active
                                ? body.data.active
                                : { code: code, warning: "" };
                            applyLocalActive(putActive);
                            setThemesMessage("Theme activated.", false);
                            return refreshCatalog({
                                gen: gen,
                                successMessage: "Theme activated."
                            });
                        }).catch(function (err) {
                            if (!isCurrentActivate(gen)) {
                                return;
                            }
                            // api() already navigated away on 401; do not follow up with GET.
                            if (err && err.message === "unauthorized") {
                                activateInFlight = "";
                                return;
                            }
                            // PUT may have committed; trust the clicked code until refresh says otherwise.
                            applyLocalActive(code);
                            setThemesMessage("Network error after activate. Confirming current theme…", false);
                            return refreshCatalog({
                                gen: gen,
                                successMessage: "Theme status confirmed.",
                                refreshFailMessage: "Could not confirm theme status. The Active badge shows the last known selection; reload the page if unsure."
                            });
                        });
                    });
                });
            });
        }

        function setActivatingState(activatingCode) {
            var host = document.getElementById("themes-grid-host");
            if (!host || !themesUI || !catalogPayload) {
                return;
            }
            var normalized = themesUI.normalizeThemesPayload(catalogPayload);
            themesUI.updateActivateButtons(
                host,
                normalized.active.code,
                activatingCode || "",
                userHasPermission("settings.write")
            );
            bindActivateButtons(host);
        }

        function paintGrid(payload, activatingCode, opts) {
            opts = opts || {};
            var host = document.getElementById("themes-grid-host");
            if (!host || !themesUI) {
                return;
            }
            catalogPayload = payload;
            var normalized = themesUI.normalizeThemesPayload(payload);
            showWarning(normalized.active.warning);
            if (opts.rebuild !== false) {
                revokeAllPreviews();
                host.innerHTML = themesUI.themesGridHTML(normalized.themes, normalized.active.code, {
                    hasSettingsWrite: userHasPermission("settings.write"),
                    activatingCode: activatingCode || ""
                });
                loadThemeScreenshots(host, normalized.themes);
            } else {
                themesUI.updateActivateButtons(
                    host,
                    normalized.active.code,
                    activatingCode || "",
                    userHasPermission("settings.write")
                );
            }
            bindActivateButtons(host);
        }

        function refreshCatalog(opts) {
            opts = opts || {};
            var gen = opts.gen;
            return api("/admin/themes").then(function (fresh) {
                if (gen !== undefined && !isCurrentActivate(gen)) {
                    return;
                }
                if (!ticket.isCurrent(adminScope.store_id)) {
                    return;
                }
                if (fresh && fresh.error && fresh.error.code === "forbidden") {
                    activateInFlight = "";
                    revokeAllPreviews();
                    container.innerHTML = "<h2>Themes</h2><p role=\"alert\">Your account does not have settings access.</p>";
                    return;
                }
                if (fresh && fresh.error) {
                    if (gen !== undefined && !isCurrentActivate(gen)) {
                        return;
                    }
                    setThemesMessage(
                        extractErrorMessage(fresh, opts.refreshFailMessage || "Failed to refresh themes."),
                        true
                    );
                    // Badge already reflects applyLocalActive / PUT; clear spinner for this gen only.
                    activateInFlight = "";
                    setActivatingState("");
                    return;
                }
                if (gen !== undefined && !isCurrentActivate(gen)) {
                    return;
                }
                if (typeof opts.successMessage === "string") {
                    setThemesMessage(opts.successMessage, false);
                }
                activateInFlight = "";
                paintGrid((fresh && fresh.data) || {}, "", { rebuild: true });
            }).catch(function (err) {
                if (gen !== undefined && !isCurrentActivate(gen)) {
                    return;
                }
                if (!ticket.isCurrent(adminScope.store_id)) {
                    return;
                }
                if (err && err.message === "unauthorized") {
                    activateInFlight = "";
                    return;
                }
                setThemesMessage(
                    opts.refreshFailMessage || "Failed to refresh themes.",
                    true
                );
                activateInFlight = "";
                setActivatingState("");
            });
        }

        api("/admin/stores").then(function (storesResponse) {
            if (!ticket.isCurrent(adminScope.store_id)) {
                return;
            }
            if (storesResponse && storesResponse.error && storesResponse.error.code === "forbidden") {
                container.innerHTML = "<h2>Themes</h2><p role=\"alert\">Your account does not have settings access.</p>";
                return;
            }
            var stores = normalizeStores(storesResponse && storesResponse.data && storesResponse.data.stores);
            var storeID = ticket.storeID;
            paintScopeBanner(findStoreByID(stores, storeID), storeID);
            if (!storeID) {
                var host = document.getElementById("themes-grid-host");
                if (host) {
                    host.innerHTML = '<p role="alert">Select a store in the header switcher to view and activate themes. Theme activation is store-scoped.</p>';
                }
                return;
            }
            return api("/admin/themes").then(function (body) {
                if (!ticket.isCurrent(adminScope.store_id)) {
                    return;
                }
                if (body && body.error && body.error.code === "forbidden") {
                    container.innerHTML = "<h2>Themes</h2><p role=\"alert\">Your account does not have settings access.</p>";
                    return;
                }
                if (body && body.error) {
                    setThemesMessage(extractErrorMessage(body, "Failed to load themes."), true);
                    return;
                }
                paintGrid((body && body.data) || {}, "", { rebuild: true });
            });
        }).catch(function (err) {
            if (!ticket.isCurrent(adminScope.store_id)) {
                return;
            }
            setThemesMessage(extractErrorMessage(err, "Failed to load themes."), true);
        });
    }

    var siteIdentityUI = (typeof ShopandaSiteIdentityAdminUI !== "undefined") ? ShopandaSiteIdentityAdminUI : null;
    var siteIdentityLoadGate = siteIdentityUI && siteIdentityUI.newSiteIdentityLoadGate
        ? siteIdentityUI.newSiteIdentityLoadGate()
        : { start: function (storeID) { return { storeID: storeID || "", isCurrent: function () { return true; } }; } };

    var taxRatesUI = (typeof ShopandaTaxRatesAdminUI !== "undefined") ? ShopandaTaxRatesAdminUI : null;

    function renderTaxRatesPage(container) {
        var shell = taxRatesUI && taxRatesUI.pageHTML
            ? taxRatesUI.pageHTML()
            : "<h2>Tax</h2><p role=\"alert\">Tax settings UI failed to load.</p>";
        container.innerHTML = shell;
        var canWrite = userHasPermission("settings.write");
        var shownRates = [];
        var ratesHydrated = false;
        var taxWriteLock = false;
        function setTaxWriteLock(on) {
            taxWriteLock = on;
            var buttons = container.querySelectorAll("[data-tax-rate-delete], #tax-rates-save button");
            for (var i = 0; i < buttons.length; i++) {
                buttons[i].disabled = on;
            }
        }
        function taxListResult(listResult) {
            listResult.rates = shownRates.slice();
            listResult.hydrated = ratesHydrated;
            return listResult;
        }
        function setTaxMessage(text, isError) {
            var el = document.getElementById("tax-rates-msg");
            if (!el) {
                return;
            }
            el.innerHTML = text ? "<p" + (isError ? " role=\"alert\"" : "") + ">" + esc(text) + "</p>" : "";
        }
        function paintRates(rates, notices) {
            shownRates = Array.isArray(rates) ? rates.slice() : [];
            var host = document.getElementById("tax-rates-table");
            if (!host || !taxRatesUI || !taxRatesUI.tableHTML) {
                return;
            }
            var notes = taxRatesUI.noticesHTML ? taxRatesUI.noticesHTML(notices) : "";
            host.innerHTML = notes + taxRatesUI.tableHTML(shownRates, canWrite);
            paintRules();
        }
        function showTaxOutcome(outcome) {
            if (!outcome) {
                return;
            }
            setTaxMessage(outcome.message, outcome.isError);
            if (Array.isArray(outcome.rates)) {
                paintRates(outcome.rates, outcome.notices);
            }
        }
        function paintForm(stores, storesReady) {
            var formHost = document.getElementById("tax-rates-form");
            if (!formHost || !taxRatesUI || !taxRatesUI.formHTML) {
                return;
            }
            formHost.innerHTML = taxRatesUI.formHTML(canWrite, stores, storesReady, ratesHydrated);
            var reload = document.getElementById("tax-rates-reload");
            if (reload) {
                reload.addEventListener("click", function () {
                    loadTaxPage();
                });
            }
            var form = document.getElementById("tax-rates-save");
            if (!form || !taxRatesUI.buildSaveBody || !taxRatesUI.refreshAfterWrite) {
                return;
            }
            form.addEventListener("submit", function (event) {
                event.preventDefault();
                if (taxWriteLock || !ratesHydrated) {
                    return;
                }
                var built = taxRatesUI.buildSaveBody({
                    country: form.elements.country.value,
                    class: form.elements.class.value,
                    store_id: form.elements.store_id.value,
                    rate: form.elements.rate.value
                });
                if (built.error) {
                    setTaxMessage(built.error, true);
                    return;
                }
                runTaxWrite("save", function () {
                    return api("/admin/tax-rates", { method: "PUT", body: JSON.stringify(built.body) });
                }, function (response, listResult) {
                    return taxRatesUI.afterSave(response, listResult);
                }, "Failed to save tax rate.");
            });
        }
        var tableHost = document.getElementById("tax-rates-table");
        if (tableHost) {
            tableHost.addEventListener("click", function (event) {
                var btn = event.target && event.target.closest ? event.target.closest("[data-tax-rate-delete]") : null;
                if (!btn || !taxRatesUI || !taxRatesUI.afterDelete || !taxRatesUI.refreshAfterWrite) {
                    return;
                }
                var rateID = btn.getAttribute("data-tax-rate-delete");
                if (!rateID || taxWriteLock || !ratesHydrated) {
                    return;
                }
                confirmAdmin("Remove this tax rate? Deleting a standard rate leaves its digital row.").then(function (confirmed) {
                    if (!confirmed) {
                        return;
                    }
                    runTaxWrite("remove", function () {
                        return api("/admin/tax-rates/" + encodeURIComponent(rateID), { method: "DELETE" });
                    }, function (response, listResult) {
                        return taxRatesUI.afterDelete(response, listResult);
                    }, "Failed to remove tax rate.");
                });
            });
        }
        var rulesState = null;
        // paintRules renders the Tax rules form (PR-1913c). The class hints use
        // the rates on screen and the active store's country (default store
        // when no store is chosen). A repaint keeps an unsaved selection.
        function paintRules() {
            var form = document.getElementById("tax-rules-form");
            if (!form || !rulesState || !taxRatesUI || !taxRatesUI.rulesFormHTML) {
                return;
            }
            var switches = taxRatesUI.displaySwitches || [];
            var keepEdits = !!form.elements.default_class;
            var opts = {
                defaultClass: valueOf(rulesState.entries, "tax.default_class", "standard"),
                // PR-1913g: unset means on (prices include tax).
                included: truthy(valueOf(rulesState.entries, "tax.included", true))
            };
            if (keepEdits) {
                opts.defaultClass = form.elements.default_class.value;
                opts.included = !!form.elements.tax_included.checked;
            }
            var scopeKeys = ["tax.default_class", "tax.included"];
            var badges = {
                "class": renderFieldScopeBadge(rulesState.fieldScopes, "tax.default_class"),
                included: renderFieldScopeBadge(rulesState.fieldScopes, "tax.included")
            };
            // PR-1913d: product page VAT note; unset rate means on.
            for (var si = 0; si < switches.length; si++) {
                var sw = switches[si];
                opts[sw[1]] = keepEdits && form.elements[sw[0]] ?
                    !!form.elements[sw[0]].checked :
                    truthy(valueOf(rulesState.entries, sw[2], sw[2] === "tax.display_tax_rate"));
                scopeKeys.push(sw[2]);
                badges[sw[0]] = renderFieldScopeBadge(rulesState.fieldScopes, sw[2]);
            }
            opts.rates = shownRates;
            opts.country = rulesState.country;
            opts.storeID = rulesState.storeID;
            opts.canWrite = canWrite;
            opts.scopeNote = renderFormScopeNote(rulesState.fieldScopes, scopeKeys, rulesState.storeID);
            opts.badges = badges;
            form.innerHTML = taxRatesUI.rulesFormHTML(opts);
        }
        function loadRules(stores) {
            return api("/admin/config?group=tax").then(function (result) {
                if (result && result.error) {
                    setSettingsMessage("tax-rules-msg", extractErrorMessage(result, "Failed to load tax rules."), true);
                    return;
                }
                var payload = settingsPayloadFromResult(result);
                var scope = resolveSettingsScope([payload]);
                var list = normalizeStores(stores);
                var store = null;
                for (var i = 0; i < list.length; i++) {
                    if ((scope.storeID && list[i].id === scope.storeID) || (!scope.storeID && list[i].is_default)) {
                        store = list[i];
                    }
                }
                rulesState = {
                    entries: payload.entries,
                    fieldScopes: payload.fieldScopes,
                    storeID: scope.storeID,
                    country: store && store.country ? store.country : ""
                };
                paintRules();
            }).catch(function (err) {
                setSettingsMessage("tax-rules-msg", extractErrorMessage(err, "Failed to load tax rules."), true);
            });
        }
        var rulesForm = document.getElementById("tax-rules-form");
        if (rulesForm) {
            rulesForm.addEventListener("submit", function (event) {
                event.preventDefault();
                if (!canWrite || !taxRatesUI || !taxRatesUI.rulesSaveEntries) {
                    return;
                }
                var values = {
                    default_class: rulesForm.elements.default_class.value,
                    tax_included: !!rulesForm.elements.tax_included.checked
                };
                var switches = taxRatesUI.displaySwitches || [];
                for (var si = 0; si < switches.length; si++) {
                    var field = rulesForm.elements[switches[si][0]];
                    values[switches[si][0]] = !!(field && field.checked);
                }
                saveSettingsEntries("tax-rules-msg", taxRatesUI.rulesSaveEntries(values));
            });
        }
        var taxLoadInFlight = false;
        function runTaxWrite(kind, request, onSuccess, fallback) {
            setTaxWriteLock(true);
            var committed = false;
            return request().then(function (response) {
                if (response && response.error) {
                    setTaxMessage(extractErrorMessage(response, onSuccess(response, null).message), true);
                    return;
                }
                committed = true;
                return taxRatesUI.refreshAfterWrite(function () {
                    return api("/admin/tax-rates");
                }, function (listResult) {
                    return onSuccess(response, taxListResult(listResult));
                }).then(showTaxOutcome);
            }).catch(function (err) {
                if (committed) {
                    setTaxMessage(taxRatesUI.pageUpdateFailure(kind), true);
                    return;
                }
                setTaxMessage(extractErrorMessage(err, fallback), true);
            }).finally(function () {
                setTaxWriteLock(false);
            });
        }
        function loadTaxPage() {
            if (taxLoadInFlight) {
                return;
            }
            taxLoadInFlight = true;
            return Promise.all([
                api("/admin/tax-rates"),
                api("/admin/stores").then(function (storesResponse) {
                    return storesResponse;
                }, function () {
                    return { error: { code: "unavailable" } };
                })
            ]).then(function (parts) {
                var response = parts[0];
                var storesResponse = parts[1];
                var storesReady = !(storesResponse && storesResponse.error);
                var stores = storesReady && storesResponse.data ? storesResponse.data.stores : [];
                var loaded = taxRatesUI.afterLoad(response);
                if (loaded.forbidden) {
                    container.innerHTML = "<h2>Tax</h2><p role=\"alert\">Your account does not have settings access.</p>";
                    return;
                }
                if (!loaded.ok) {
                    ratesHydrated = false;
                    setTaxMessage(extractErrorMessage(response, loaded.message), true);
                    paintForm(stores, storesReady);
                    if (!rulesState) {
                        loadRules(stores);
                    }
                    return;
                }
                if (loaded.clearMessage) {
                    setTaxMessage("", false);
                }
                paintRates(loaded.rates, loaded.notices);
                ratesHydrated = true;
                paintForm(stores, storesReady);
                if (!rulesState) {
                    loadRules(stores);
                }
            }).catch(function (err) {
                ratesHydrated = false;
                setTaxMessage(extractErrorMessage(err, "Failed to load tax rates."), true);
                paintForm([], false);
            }).finally(function () {
                taxLoadInFlight = false;
            });
        }
        loadTaxPage();
    }

    function renderSiteIdentityPage(container) {
        var ticket = siteIdentityLoadGate.start(adminScope.store_id || "");
        var capturedStoreID = ticket.storeID || "";
        var capturedGen = ticket.generation;
        var shell = siteIdentityUI && siteIdentityUI.pageShellHTML
            ? siteIdentityUI.pageShellHTML()
            : "<h2>Site Identity</h2><div id=\"site-identity-form-host\"></div>";
        container.innerHTML = shell;

        // Language/currency do not remount (see headerContextChangeRequiresRemount),
        // so generation stays put across those changes. A same-store remount
        // (leave and re-enter the page) bumps the gate — drop the stale PUT paint.
        function siteIdentityWriteStillLive() {
            if (siteIdentityUI && siteIdentityUI.shouldApplyWriteResult) {
                var liveGen = ticket.isCurrent(adminScope.store_id) ? capturedGen : -1;
                return siteIdentityUI.shouldApplyWriteResult(
                    capturedStoreID,
                    adminScope.store_id,
                    capturedGen,
                    liveGen
                );
            }
            return ticket.isCurrent(adminScope.store_id);
        }

        function setMessage(text, isError) {
            var el = document.getElementById("site-identity-msg");
            if (!el) {
                return;
            }
            el.innerHTML = text
                ? "<p" + (isError ? ' role="alert"' : "") + ">" + esc(text) + "</p>"
                : "";
        }

        function paintScopeBanner(store, storeID) {
            var banner = document.getElementById("site-identity-scope-banner");
            if (!banner) {
                return;
            }
            var label = store
                ? ("Editing store: " + (store.name || store.id))
                : (storeID ? ("Editing store id " + storeID) : "Select a store.");
            banner.innerHTML = "<p><strong>" + esc(label) + "</strong></p>";
        }

        function bindForm(host, payload) {
            if (!host || !siteIdentityUI) {
                return;
            }
            host.innerHTML = siteIdentityUI.formHTML(payload, {
                hasSettingsWrite: userHasPermission("settings.write")
            });
            var form = document.getElementById("site-identity-form");
            if (!form) {
                return;
            }
            var pickLogo = document.getElementById("site-identity-pick-logo");
            var clearLogo = document.getElementById("site-identity-clear-logo");
            var pickFavicon = document.getElementById("site-identity-pick-favicon");
            var clearFavicon = document.getElementById("site-identity-clear-favicon");
            if (pickLogo) {
                pickLogo.addEventListener("click", function () {
                    openMediaPicker(function (asset) {
                        if (!siteIdentityWriteStillLive()) {
                            return;
                        }
                        siteIdentityUI.setMediaField(form, "logo_media_id", asset);
                    });
                });
            }
            if (clearLogo) {
                clearLogo.addEventListener("click", function () {
                    siteIdentityUI.setMediaField(form, "logo_media_id", null);
                });
            }
            if (pickFavicon) {
                pickFavicon.addEventListener("click", function () {
                    openMediaPicker(function (asset) {
                        if (!siteIdentityWriteStillLive()) {
                            return;
                        }
                        siteIdentityUI.setMediaField(form, "favicon_media_id", asset);
                    });
                });
            }
            if (clearFavicon) {
                clearFavicon.addEventListener("click", function () {
                    siteIdentityUI.setMediaField(form, "favicon_media_id", null);
                });
            }
            form.addEventListener("submit", function (e) {
                e.preventDefault();
                if (!siteIdentityWriteStillLive() || !userHasPermission("settings.write")) {
                    return;
                }
                setMessage("", false);
                var body = siteIdentityUI.buildPutBody(form);
                api("/admin/site-identity", {
                    method: "PUT",
                    body: JSON.stringify(body)
                }).then(function (res) {
                    if (!siteIdentityWriteStillLive()) {
                        return;
                    }
                    if (res && res.error && res.error.code === "forbidden") {
                        container.innerHTML = "<h2>Site Identity</h2><p role=\"alert\">Your account does not have settings access.</p>";
                        return;
                    }
                    if (res && res.error) {
                        setMessage(extractErrorMessage(res, "Failed to save site identity."), true);
                        return;
                    }
                    setMessage("Site identity saved.", false);
                    bindForm(host, (res && res.data) || body);
                }).catch(function (err) {
                    if (!siteIdentityWriteStillLive()) {
                        return;
                    }
                    setMessage(extractErrorMessage(err, "Failed to save site identity."), true);
                });
            });
        }

        api("/admin/stores").then(function (storesResponse) {
            if (!ticket.isCurrent(adminScope.store_id)) {
                return;
            }
            if (storesResponse && storesResponse.error && storesResponse.error.code === "forbidden") {
                container.innerHTML = "<h2>Site Identity</h2><p role=\"alert\">Your account does not have settings access.</p>";
                return;
            }
            var stores = normalizeStores(storesResponse && storesResponse.data && storesResponse.data.stores);
            var storeID = ticket.storeID;
            paintScopeBanner(findStoreByID(stores, storeID), storeID);
            var host = document.getElementById("site-identity-form-host");
            if (!storeID) {
                if (host) {
                    host.innerHTML = '<p role="alert">Select a store in the header switcher to edit site identity. Branding is store-scoped.</p>';
                }
                return;
            }
            return api("/admin/site-identity").then(function (body) {
                if (!ticket.isCurrent(adminScope.store_id)) {
                    return;
                }
                if (body && body.error && body.error.code === "forbidden") {
                    container.innerHTML = "<h2>Site Identity</h2><p role=\"alert\">Your account does not have settings access.</p>";
                    return;
                }
                if (body && body.error) {
                    setMessage(extractErrorMessage(body, "Failed to load site identity."), true);
                    return;
                }
                bindForm(host, (body && body.data) || {});
            });
        }).catch(function (err) {
            if (!ticket.isCurrent(adminScope.store_id)) {
                return;
            }
            setMessage(extractErrorMessage(err, "Failed to load site identity."), true);
        });
    }

    function renderStoreInformationPage(container) {
        var ticket = storeInfoLoadGate.start(adminScope.store_id || "");
        container.innerHTML =
            '<h2>Store Information</h2>' +
            '<div id="store-info-scope-banner" class="settings-scope-banner"></div>' +
            '<div id="store-info-global-msg"></div>' +
            '<div class="settings-grid">' +
            '<section><h3>Legal &amp; contact</h3><div id="store-identity-msg"></div><form id="store-identity-form"></form></section>' +
            '<section><h3>Tax identifiers</h3><div id="store-tax-msg"></div><div id="store-tax-panel"></div></section>' +
            '</div>';

        api('/admin/stores').then(function (storesResponse) {
            if (!ticket.isCurrent(adminScope.store_id)) {
                return;
            }
            if (storesResponse && storesResponse.error && storesResponse.error.code === 'forbidden') {
                container.innerHTML = '<h2>Store Information</h2><p role="alert">Your account does not have settings access.</p>';
                return;
            }
            var stores = normalizeStores(storesResponse && storesResponse.data && storesResponse.data.stores);
            var storeID = ticket.storeID;
            var activeStore = findStoreByID(stores, storeID);
            renderStoreInfoScopeBanner(activeStore, storeID);

            if (!storeID) {
                var grid = container.querySelector('.settings-grid');
                if (grid) {
                    grid.innerHTML = '<p role="alert">Select a store in the header switcher to edit store information. Identity and tax IDs are store-scoped; there is no global record.</p>';
                }
                return;
            }

            // Identity and tax load independently so one failure does not blank the other card.
            api('/admin/store-identity').then(function (identityResponse) {
                if (!ticket.isCurrent(adminScope.store_id)) {
                    return;
                }
                if (identityResponse && identityResponse.error && identityResponse.error.code === 'forbidden') {
                    container.innerHTML = '<h2>Store Information</h2><p role="alert">Your account does not have settings access.</p>';
                    return;
                }
                if (identityResponse && identityResponse.error) {
                    setSettingsMessage('store-identity-msg', extractErrorMessage(identityResponse, 'Failed to load store identity.'), true);
                    return;
                }
                renderStoreIdentityForm(container, (identityResponse && identityResponse.data) || {}, ticket);
            }).catch(function (err) {
                if (!ticket.isCurrent(adminScope.store_id)) {
                    return;
                }
                setSettingsMessage('store-identity-msg', extractErrorMessage(err, 'Failed to load store identity.'), true);
            });

            // Start the tax panel gate before the list GET so a slow response
            // cannot become "newest" after a later refresh already painted.
            var initialTaxPanelTicket = storeInfoTaxPanelGate.start();
            api('/admin/tax-identifiers').then(function (taxResponse) {
                if (!ticket.isCurrent(adminScope.store_id)) {
                    return;
                }
                if (!initialTaxPanelTicket.isCurrent()) {
                    return;
                }
                if (taxResponse && taxResponse.error && taxResponse.error.code === 'forbidden') {
                    setSettingsMessage('store-tax-msg', 'Your account does not have settings access.', true);
                    return;
                }
                if (taxResponse && taxResponse.error) {
                    setSettingsMessage('store-tax-msg', extractErrorMessage(taxResponse, 'Failed to load tax identifiers.'), true);
                    return;
                }
                var taxIDs = normalizeTaxIdentifiers(taxResponse && taxResponse.data && taxResponse.data.tax_identifiers);
                var country = (activeStore && activeStore.country) || '';
                return loadAndRenderTaxIdentifiersPanel(container, taxIDs, country, ticket, {
                    panelTicket: initialTaxPanelTicket
                });
            }).catch(function (err) {
                if (!ticket.isCurrent(adminScope.store_id)) {
                    return;
                }
                if (!initialTaxPanelTicket.isCurrent()) {
                    return;
                }
                setSettingsMessage('store-tax-msg', extractErrorMessage(err, 'Failed to load tax identifiers.'), true);
            });
        }).catch(function (err) {
            if (!ticket.isCurrent(adminScope.store_id)) {
                return;
            }
            container.innerHTML = '<h2>Store Information</h2><p role="alert">' + esc(extractErrorMessage(err, 'Failed to load store information.')) + '</p>';
        });
    }

    function identityFormTargets(form) {
        if (!form || !form.elements) {
            return null;
        }
        return {
            legal_name: form.elements.legal_name,
            phone: form.elements.phone,
            hours: form.elements.hours,
            email_general: form.elements.email_general,
            email_sales: form.elements.email_sales,
            email_support: form.elements.email_support
        };
    }

    function fillStoreIdentityForm(form, identity) {
        if (storeInfoUI && storeInfoUI.applyIdentityValues) {
            storeInfoUI.applyIdentityValues(identityFormTargets(form), identity);
            return;
        }
        if (!form || !form.elements) {
            return;
        }
        form.elements.legal_name.value = (identity && identity.legal_name) || "";
        form.elements.phone.value = (identity && identity.phone) || "";
        form.elements.hours.value = (identity && identity.hours) || "";
        form.elements.email_general.value = (identity && identity.email_general) || "";
        form.elements.email_sales.value = (identity && identity.email_sales) || "";
        form.elements.email_support.value = (identity && identity.email_support) || "";
    }

    function refreshStoreIdentityForm(ticket, opts) {
        opts = opts || {};
        return api('/admin/store-identity').then(function (res) {
            if (!storeInfoScopeMatches(ticket.storeID)) {
                return;
            }
            // Initial loads require the page ticket; post-write refreshes may outlive a same-store remount.
            if (!opts.afterWrite && !ticket.isCurrent(adminScope.store_id)) {
                return;
            }
            if (res && res.error) {
                setSettingsMessage('store-identity-msg', 'Saved, but reload failed: ' + extractErrorMessage(res, 'unknown error'), true);
                return;
            }
            var form = document.getElementById('store-identity-form');
            if (form) {
                fillStoreIdentityForm(form, (res && res.data) || {});
            }
        }).catch(function (err) {
            if (!storeInfoScopeMatches(ticket.storeID)) {
                return;
            }
            if (!opts.afterWrite && !ticket.isCurrent(adminScope.store_id)) {
                return;
            }
            setSettingsMessage('store-identity-msg', 'Saved, but reload failed: ' + extractErrorMessage(err, 'unknown error'), true);
        });
    }

    function renderStoreIdentityForm(container, identity, ticket) {
        var form = document.getElementById('store-identity-form');
        if (!form) {
            return;
        }
        form.innerHTML = '' +
            '<p class="settings-scope-note">Company legal name and contact emails shown on invoices, imprint, and the storefront. SMTP From stays under ' + adminScreenLink('/admin/settings', { suffix: ' → Email', fragment: 'settings-email' }) + '.</p>' +
            '<label>Legal name<input name="legal_name" maxlength="255"></label>' +
            '<label>Phone<input name="phone" maxlength="64"></label>' +
            '<label>Hours<textarea name="hours" maxlength="255" rows="3"></textarea></label>' +
            '<label>General email<input name="email_general" type="email" maxlength="254"></label>' +
            '<label>Sales email<input name="email_sales" type="email" maxlength="254"></label>' +
            '<label>Support email<input name="email_support" type="email" maxlength="254"></label>' +
            '<div class="admin-form-actions"><button type="submit">Save Store Information</button></div>';
        fillStoreIdentityForm(form, identity);

        form.addEventListener('submit', function (e) {
            e.preventDefault();
            // Cancel only on store switch — same-store generation bumps must not drop the write.
            if (!storeInfoScopeMatches(ticket.storeID)) {
                setSettingsMessage('store-identity-msg', 'Store scope changed; save cancelled.', true);
                return;
            }
            var btn = form.querySelector('button[type="submit"]');
            var payload = {
                legal_name: form.elements.legal_name.value,
                phone: form.elements.phone.value,
                hours: form.elements.hours.value,
                email_general: form.elements.email_general.value,
                email_sales: form.elements.email_sales.value,
                email_support: form.elements.email_support.value
            };
            withButtonBusy(btn, 'Saving…', function () {
                if (!storeInfoScopeMatches(ticket.storeID)) {
                    setSettingsMessage('store-identity-msg', 'Store scope changed; save cancelled.', true);
                    return Promise.resolve();
                }
                return api('/admin/store-identity', {
                    method: 'PUT',
                    body: JSON.stringify(payload)
                }).then(function (res) {
                    if (!storeInfoScopeMatches(ticket.storeID)) {
                        return;
                    }
                    if (res && res.error) {
                        setSettingsMessage('store-identity-msg', extractErrorMessage(res, 'Failed to save store information.'), true);
                        return;
                    }
                    setSettingsMessage('store-identity-msg', 'Store information saved.', false);
                    return refreshStoreIdentityForm(ticket, { afterWrite: true });
                }).catch(function (err) {
                    if (!storeInfoScopeMatches(ticket.storeID)) {
                        return;
                    }
                    setSettingsMessage('store-identity-msg', extractErrorMessage(err, 'Failed to save store information.'), true);
                });
            });
        });
    }

    // panelTicket must be created with storeInfoTaxPanelGate.start() before the
    // tax-identifiers list GET. Never start() here after that list returns.
    function loadAndRenderTaxIdentifiersPanel(container, taxIDs, country, pageTicket, opts) {
        opts = opts || {};
        var panelTicket = opts.panelTicket;
        if (!panelTicket) {
            return Promise.resolve();
        }
        var countryQ = country ? ('?country=' + encodeURIComponent(country)) : '';
        return Promise.all([
            api('/admin/tax-identifier-types' + countryQ),
            api('/admin/tax-identifier-types')
        ]).then(function (results) {
            if (!storeInfoScopeMatches(pageTicket.storeID)) {
                return;
            }
            // Page loads require the page ticket; post-write refreshes only need store + panel seq.
            if (!opts.afterWrite && !pageTicket.isCurrent(adminScope.store_id)) {
                return;
            }
            if (!panelTicket.isCurrent()) {
                return;
            }
            var countryRes = results[0];
            var allRes = results[1];
            if (allRes && allRes.error) {
                var typeErr = extractErrorMessage(allRes, 'Failed to load tax identifier types.');
                if (opts.successMessage) {
                    setSettingsMessage('store-tax-msg', storeInfoSuccessReloadMessage(opts.successMessage, typeErr), true);
                } else {
                    setSettingsMessage('store-tax-msg', typeErr, true);
                }
                return;
            }
            var allTypes = normalizeTaxIdentifierTypes(allRes && allRes.data && allRes.data.types);
            var countryFilterFailed = !!(countryRes && countryRes.error);
            var applicableRaw = countryFilterFailed
                ? []
                : normalizeTaxIdentifierTypes(countryRes && countryRes.data && countryRes.data.types);
            if (countryFilterFailed) {
                var filterMsg = 'Could not filter types by store country (' +
                    extractErrorMessage(countryRes, 'validation error') +
                    '). Showing all types.';
                if (opts.successMessage) {
                    setSettingsMessage('store-tax-msg', opts.successMessage + ' ' + filterMsg, true);
                } else if (!opts.preserveMessage) {
                    setSettingsMessage('store-tax-msg', filterMsg, true);
                }
            }
            var parts = storeInfoUI && storeInfoUI.partitionTaxTypes
                ? storeInfoUI.partitionTaxTypes(allTypes, applicableRaw, countryFilterFailed)
                : { applicable: countryFilterFailed ? allTypes : applicableRaw, other: [] };
            if (!storeInfoUI && !countryFilterFailed) {
                var codes = {};
                for (var a = 0; a < parts.applicable.length; a++) {
                    codes[parts.applicable[a].code] = true;
                }
                for (var i = 0; i < allTypes.length; i++) {
                    if (!codes[allTypes[i].code]) {
                        parts.other.push(allTypes[i]);
                    }
                }
            }
            renderTaxIdentifiersPanel(container, taxIDs, parts.applicable, parts.other, allTypes, country, pageTicket);
        }).catch(function (err) {
            if (!storeInfoScopeMatches(pageTicket.storeID)) {
                return;
            }
            if (!opts.afterWrite && !pageTicket.isCurrent(adminScope.store_id)) {
                return;
            }
            if (!panelTicket.isCurrent()) {
                return;
            }
            var catchErr = extractErrorMessage(err, 'Failed to load tax identifier types.');
            if (opts.successMessage) {
                setSettingsMessage('store-tax-msg', storeInfoSuccessReloadMessage(opts.successMessage, catchErr), true);
            } else {
                setSettingsMessage('store-tax-msg', catchErr, true);
            }
        });
    }

    function refreshTaxIdentifiersPanel(container, country, pageTicket, successMessage) {
        // Claim the panel sequence before the list GET so a slow earlier list
        // cannot start() later and paint over this refresh.
        var panelTicket = storeInfoTaxPanelGate.start();
        return api('/admin/tax-identifiers').then(function (taxResponse) {
            if (!storeInfoScopeMatches(pageTicket.storeID)) {
                return;
            }
            if (!panelTicket.isCurrent()) {
                return;
            }
            if (taxResponse && taxResponse.error) {
                setSettingsMessage('store-tax-msg', storeInfoSuccessReloadMessage(successMessage, extractErrorMessage(taxResponse, 'unknown error')), true);
                return;
            }
            if (successMessage) {
                setSettingsMessage('store-tax-msg', successMessage, false);
            }
            var taxIDs = normalizeTaxIdentifiers(taxResponse && taxResponse.data && taxResponse.data.tax_identifiers);
            // Return the type-list promise so withButtonBusy stays locked until the panel paints.
            return loadAndRenderTaxIdentifiersPanel(container, taxIDs, country, pageTicket, {
                afterWrite: true,
                preserveMessage: !!successMessage,
                successMessage: successMessage || "",
                panelTicket: panelTicket
            });
        }).catch(function (err) {
            if (!storeInfoScopeMatches(pageTicket.storeID)) {
                return;
            }
            if (!panelTicket.isCurrent()) {
                return;
            }
            setSettingsMessage('store-tax-msg', storeInfoSuccessReloadMessage(successMessage, extractErrorMessage(err, 'unknown error')), true);
        });
    }

    function renderTaxIdentifiersPanel(container, taxIDs, applicable, other, allTypes, country, ticket) {
        var panel = document.getElementById('store-tax-panel');
        if (!panel) {
            return;
        }
        var labelByCode = {};
        for (var j = 0; j < (allTypes || []).length; j++) {
            labelByCode[allTypes[j].code] = allTypes[j].label;
        }

        var html = '<p class="settings-scope-note">Types suggested for store country <strong>' + esc(country || '—') + '</strong>. Use Add other for non-local identifiers.</p>';
        html += '<table class="admin-table"><thead><tr><th>Type</th><th>Value</th><th></th></tr></thead><tbody>';
        if (!taxIDs || taxIDs.length === 0) {
            html += emptyStateCell(3, "No tax identifiers yet.");
        } else {
            for (var k = 0; k < taxIDs.length; k++) {
                var row = taxIDs[k];
                var label = labelByCode[row.type] || row.type;
                html += '<tr>' +
                    '<td>' + esc(label) + ' <code>' + esc(row.type) + '</code></td>' +
                    '<td>' + esc(row.value) + '</td>' +
                    '<td><button type="button" class="admin-button-danger" data-tax-delete="' + storeInfoEscAttr(row.type) + '">Delete</button></td>' +
                    '</tr>';
            }
        }
        html += '</tbody></table>';
        html += '<form id="store-tax-form">' +
            '<label>Type<select name="type" required>' +
            '<option value="">Select type…</option>' +
            '<optgroup label="Applicable">' + renderTaxTypeOptions(applicable) + '</optgroup>' +
            '<optgroup label="Add other">' + renderTaxTypeOptions(other) + '</optgroup>' +
            '</select></label>' +
            '<label>Value<input name="value" required maxlength="64"></label>' +
            '<button type="submit">Save tax ID</button>' +
            '</form>';
        panel.innerHTML = html;

        function storeTaxPanelActionControls() {
            var out = [];
            var dels = panel.querySelectorAll('[data-tax-delete]');
            for (var di = 0; di < dels.length; di++) {
                out.push(dels[di]);
            }
            var taxForm = panel.querySelector('#store-tax-form');
            if (taxForm) {
                if (taxForm.elements.type) {
                    out.push(taxForm.elements.type);
                }
                if (taxForm.elements.value) {
                    out.push(taxForm.elements.value);
                }
                var submit = taxForm.querySelector('button[type="submit"]');
                if (submit) {
                    out.push(submit);
                }
            }
            return out;
        }

        function lockStoreTaxPanelActions(locked) {
            if (storeInfoUI && storeInfoUI.setTaxPanelActionsLocked) {
                storeInfoUI.setTaxPanelActionsLocked(storeTaxPanelActionControls(), locked);
                return;
            }
            var controls = storeTaxPanelActionControls();
            for (var ci = 0; ci < controls.length; ci++) {
                controls[ci].disabled = !!locked;
            }
        }

        // Lock every tax action for the whole write so Save PUT and Delete cannot cross.
        function withStoreTaxPanelBusy(activeBtn, busyLabel, startAction) {
            if (!panel || panel.getAttribute('data-tax-busy') === '1') {
                return;
            }
            panel.setAttribute('data-tax-busy', '1');
            var originalLabel = activeBtn ? activeBtn.textContent : '';
            lockStoreTaxPanelActions(true);
            if (activeBtn) {
                activeBtn.textContent = busyLabel;
            }
            var restore = function () {
                // Successful refresh replaces the panel; skip unlock on a detached node.
                if (!panel.parentNode) {
                    return;
                }
                panel.removeAttribute('data-tax-busy');
                if (activeBtn) {
                    activeBtn.textContent = originalLabel;
                }
                lockStoreTaxPanelActions(false);
            };
            Promise.resolve().then(startAction).then(restore, restore);
        }

        var form = document.getElementById('store-tax-form');
        if (form) {
            var typeSelect = form.elements.type;
            var valueInput = form.elements.value;
            var submitBtn = form.querySelector('button[type="submit"]');

            function syncTaxUpsertUI() {
                var existing = storeInfoUI && storeInfoUI.existingTaxValue
                    ? storeInfoUI.existingTaxValue(taxIDs, typeSelect.value)
                    : null;
                if (existing != null) {
                    valueInput.value = existing;
                } else {
                    valueInput.value = "";
                }
                if (submitBtn && panel.getAttribute('data-tax-busy') !== '1') {
                    submitBtn.textContent = storeInfoUI && storeInfoUI.taxSubmitLabel
                        ? storeInfoUI.taxSubmitLabel(existing)
                        : (existing != null ? "Replace tax ID" : "Save tax ID");
                }
            }

            typeSelect.addEventListener("change", syncTaxUpsertUI);

            form.addEventListener('submit', function (e) {
                e.preventDefault();
                if (!storeInfoScopeMatches(ticket.storeID)) {
                    setSettingsMessage('store-tax-msg', 'Store scope changed; save cancelled.', true);
                    return;
                }
                var typ = typeSelect.value;
                var value = valueInput.value;
                var existing = storeInfoUI && storeInfoUI.existingTaxValue
                    ? storeInfoUI.existingTaxValue(taxIDs, typ)
                    : null;
                function saveTaxIdentifier() {
                withStoreTaxPanelBusy(submitBtn, 'Saving…', function () {
                    if (!storeInfoScopeMatches(ticket.storeID)) {
                        setSettingsMessage('store-tax-msg', 'Store scope changed; save cancelled.', true);
                        return;
                    }
                    return api('/admin/tax-identifiers', {
                        method: 'PUT',
                        body: JSON.stringify({ type: typ, value: value })
                    }).then(function (res) {
                        if (!storeInfoScopeMatches(ticket.storeID)) {
                            return;
                        }
                        if (res && res.error) {
                            setSettingsMessage('store-tax-msg', extractErrorMessage(res, 'Failed to save tax identifier.'), true);
                            return;
                        }
                        return refreshTaxIdentifiersPanel(container, country, ticket, 'Tax identifier saved.');
                    }).catch(function (err) {
                        if (!storeInfoScopeMatches(ticket.storeID)) {
                            return;
                        }
                        setSettingsMessage('store-tax-msg', extractErrorMessage(err, 'Failed to save tax identifier.'), true);
                    });
                });
                }
                if (!(storeInfoUI && storeInfoUI.shouldConfirmTaxOverwrite &&
                    storeInfoUI.shouldConfirmTaxOverwrite(existing, value))) {
                    saveTaxIdentifier();
                    return;
                }
                confirmAdmin('Replace existing ' + typ + ' value? This overwrites the stored identifier.').then(function (confirmed) {
                    if (confirmed) {
                        saveTaxIdentifier();
                    }
                });
            });
        }

        var deletes = panel.querySelectorAll('[data-tax-delete]');
        for (var d = 0; d < deletes.length; d++) {
            deletes[d].addEventListener('click', function (evt) {
                var typ = evt.currentTarget.getAttribute('data-tax-delete');
                if (!typ) {
                    return;
                }
                confirmAdmin('Delete tax identifier ' + typ + '?').then(function (confirmed) {
                if (!confirmed) {
                    return;
                }
                if (!storeInfoScopeMatches(ticket.storeID)) {
                    setSettingsMessage('store-tax-msg', 'Store scope changed; delete cancelled.', true);
                    return;
                }
                var delBtn = evt.currentTarget;
                withStoreTaxPanelBusy(delBtn, 'Deleting…', function () {
                    if (!storeInfoScopeMatches(ticket.storeID)) {
                        setSettingsMessage('store-tax-msg', 'Store scope changed; delete cancelled.', true);
                        return;
                    }
                    return apiDelete('/admin/tax-identifiers?type=' + encodeURIComponent(typ)).then(function (res) {
                        if (!storeInfoScopeMatches(ticket.storeID)) {
                            return;
                        }
                        if (res && res.error) {
                            setSettingsMessage('store-tax-msg', extractErrorMessage(res, 'Failed to delete tax identifier.'), true);
                            return;
                        }
                        return refreshTaxIdentifiersPanel(container, country, ticket, 'Tax identifier deleted.');
                    }).catch(function (err) {
                        if (!storeInfoScopeMatches(ticket.storeID)) {
                            return;
                        }
                        setSettingsMessage('store-tax-msg', extractErrorMessage(err, 'Failed to delete tax identifier.'), true);
                    });
                });
                });
            });
        }
    }

    function renderTaxTypeOptions(types) {
        var html = '';
        for (var i = 0; i < (types || []).length; i++) {
            var t = types[i];
            var hint = t.format_hint ? (' — ' + t.format_hint) : '';
            html += '<option value="' + storeInfoEscAttr(t.code) + '">' + esc(t.label) + ' (' + esc(t.code) + ')' + esc(hint) + '</option>';
        }
        return html;
    }

    var storeAddressesUI = (typeof ShopandaStoreAddressesAdminUI !== "undefined")
        ? ShopandaStoreAddressesAdminUI
        : null;
    var storeAddressesLoadGate = storeAddressesUI && storeAddressesUI.newStoreAddressesLoadGate
        ? storeAddressesUI.newStoreAddressesLoadGate()
        : {
            start: function (storeID) {
                var captured = storeID || "";
                return {
                    storeID: captured,
                    isCurrent: function (currentStoreID) {
                        return captured === (currentStoreID || "");
                    }
                };
            }
        };
    var storeAddressesFillGate = storeAddressesUI && storeAddressesUI.newAddressFillGate
        ? storeAddressesUI.newAddressFillGate()
        : {
            begin: function (storeID) {
                var captured = storeID || "";
                return {
                    storeID: captured,
                    isCurrent: function (currentStoreID) {
                        return captured === (currentStoreID || "");
                    },
                    acceptsResponse: function (currentStoreID, responseStoreID) {
                        if (captured !== (currentStoreID || "")) {
                            return false;
                        }
                        if (responseStoreID != null && responseStoreID !== "" &&
                            String(responseStoreID) !== captured) {
                            return false;
                        }
                        return true;
                    }
                };
            }
        };

    function storeAddressesScopeMatches(capturedStoreID) {
        if (storeAddressesUI && storeAddressesUI.storeScopeMatches) {
            return storeAddressesUI.storeScopeMatches(capturedStoreID, adminScope.store_id);
        }
        return (capturedStoreID || "") === (adminScope.store_id || "");
    }

    function liveStoreAddressRoleForm(role) {
        var form = document.getElementById("store-address-role-form");
        if (!form) {
            return null;
        }
        if ((form.getAttribute("data-role") || "") !== role) {
            return null;
        }
        return form;
    }

    function storeAddressFormIsReady(form) {
        return !!(form && form.elements && form.elements.line1);
    }

    function syncStoreAddressFallbackHint(form, role, addr) {
        if (!form) {
            return;
        }
        var nextHint = storeAddressesUI && storeAddressesUI.fallbackHintForRole
            ? storeAddressesUI.fallbackHintForRole(role, addr)
            : "";
        var hintEl = form.querySelector(".admin-form-hint");
        if (hintEl) {
            if (nextHint) {
                hintEl.textContent = nextHint;
            } else if (hintEl.parentNode) {
                hintEl.parentNode.removeChild(hintEl);
            }
            return;
        }
        if (!nextHint) {
            return;
        }
        var note = form.querySelector(".settings-scope-note");
        var p = document.createElement("p");
        p.className = "admin-form-hint";
        p.textContent = nextHint;
        if (note && note.nextSibling) {
            form.insertBefore(p, note.nextSibling);
        } else {
            form.insertBefore(p, form.firstChild);
        }
    }

    function refreshStoreAddressRoleForm(role, capturedStoreID) {
        var storeID = capturedStoreID || "";
        var fill = storeAddressesFillGate.begin(storeID);
        return api("/admin/store-addresses/" + encodeURIComponent(role)).then(function (res) {
            var responseStoreID = res && res.data ? res.data.store_id : "";
            var fillAccepted = storeAddressesUI && storeAddressesUI.shouldApplyAddressFill
                ? storeAddressesUI.shouldApplyAddressFill(fill, adminScope.store_id, responseStoreID)
                : fill.acceptsResponse(adminScope.store_id, responseStoreID);
            var live = liveStoreAddressRoleForm(role);
            var action = storeAddressesUI && storeAddressesUI.addressRefetchPaintAction
                ? storeAddressesUI.addressRefetchPaintAction(
                    fillAccepted,
                    !!live,
                    storeAddressFormIsReady(live),
                    !!(res && res.error)
                )
                : (fillAccepted && live
                    ? (storeAddressFormIsReady(live)
                        ? ((res && res.error) ? "error-ready" : "fill")
                        : ((res && res.error) ? "error-shell" : "build"))
                    : "skip");
            if (action === "skip") {
                return;
            }
            if (action === "error-ready" || action === "error-shell") {
                setSettingsMessage("store-address-role-msg", "Saved, but reload failed: " + extractErrorMessage(res, "unknown error"), true);
                if (action === "error-shell" && live) {
                    live.innerHTML = "";
                }
                return;
            }
            var addr = (res && res.data) || {};
            if (action === "fill") {
                fillStoreAddressRoleForm(live, addr);
                syncStoreAddressFallbackHint(live, role, addr);
                return;
            }
            // Remount left a Loading… shell: build the real form from this payload.
            var meta = storeAddressesUI.roleMeta(role) || { role: role, label: role, blurb: "" };
            var ticket = {
                storeID: storeID,
                isCurrent: function (currentStoreID) {
                    return storeID === (currentStoreID || "");
                }
            };
            renderStoreAddressRoleForm(null, role, meta, addr, ticket);
        }).catch(function (err) {
            if (!fill.isCurrent(adminScope.store_id)) {
                return;
            }
            var live = liveStoreAddressRoleForm(role);
            if (!live) {
                return;
            }
            setSettingsMessage("store-address-role-msg", "Saved, but reload failed: " + extractErrorMessage(err, "unknown error"), true);
            if (!storeAddressFormIsReady(live)) {
                live.innerHTML = "";
            }
        });
    }

    function refreshStoreAddressesIndex(capturedStoreID) {
        var storeID = capturedStoreID || "";
        var grid = document.getElementById("store-addresses-grid");
        if (!grid) {
            return Promise.resolve();
        }
        var fill = storeAddressesFillGate.begin(storeID);
        return api("/admin/store-addresses").then(function (res) {
            if (!fill.isCurrent(adminScope.store_id)) {
                return;
            }
            if (!document.getElementById("store-addresses-grid")) {
                return;
            }
            if (res && res.error) {
                setSettingsMessage("store-addresses-msg", "Saved, but reload failed: " + extractErrorMessage(res, "unknown error"), true);
                return;
            }
            var addresses = (res && res.data && res.data.addresses) || [];
            var responseStoreID = addresses[0] && addresses[0].store_id ? addresses[0].store_id : storeID;
            if (storeAddressesUI && storeAddressesUI.shouldApplyAddressFill &&
                !storeAddressesUI.shouldApplyAddressFill(fill, adminScope.store_id, responseStoreID)) {
                return;
            }
            renderStoreAddressesIndexCards(addresses);
        }).catch(function (err) {
            if (!fill.isCurrent(adminScope.store_id)) {
                return;
            }
            if (!document.getElementById("store-addresses-grid")) {
                return;
            }
            setSettingsMessage("store-addresses-msg", "Saved, but reload failed: " + extractErrorMessage(err, "unknown error"), true);
        });
    }

    function renderStoreAddressesScopeBanner(store, storeID) {
        var banner = document.getElementById("store-addresses-scope-banner");
        if (!banner) {
            return;
        }
        var copy = storeAddressesUI && storeAddressesUI.scopeBannerCopy
            ? storeAddressesUI.scopeBannerCopy(store, storeID)
            : { text: store ? ("Editing store: " + (store.name || store.id)) : (storeID ? ("Editing store id " + storeID) : "Select a store.") };
        banner.innerHTML = "<p><strong>" + esc(copy.text) + "</strong></p>";
    }

    function renderStoreAddressesIndexPage(container) {
        if (!storeAddressesUI) {
            container.innerHTML = '<h2>Store Addresses</h2><p role="alert">Store Addresses UI is unavailable.</p>';
            return;
        }
        var ticket = storeAddressesLoadGate.start(adminScope.store_id || "");
        var storeID = ticket.storeID;
        var fill = storeID ? storeAddressesFillGate.begin(storeID) : null;
        container.innerHTML =
            '<h2>Store Addresses</h2>' +
            '<div id="store-addresses-scope-banner" class="settings-scope-banner"></div>' +
            '<div id="store-addresses-msg"></div>' +
            '<div id="store-addresses-grid"><p class="settings-scope-note">Loading…</p></div>';

        var reqs = [api("/admin/stores")];
        if (storeID) {
            reqs.push(api("/admin/store-addresses"));
        }
        Promise.all(reqs).then(function (results) {
            var paint = storeAddressesUI.pageLoadPaintAction
                ? storeAddressesUI.pageLoadPaintAction(ticket, fill, adminScope.store_id)
                : (ticket.isCurrent(adminScope.store_id) ? "commit" : "skip");
            if (paint === "skip") {
                return;
            }
            var storesResponse = results[0];
            if (storesResponse && storesResponse.error && storesResponse.error.code === "forbidden") {
                if (paint !== "commit") {
                    return;
                }
                container.innerHTML = '<h2>Store Addresses</h2><p role="alert">Your account does not have settings access.</p>';
                return;
            }
            var stores = normalizeStores(storesResponse && storesResponse.data && storesResponse.data.stores);
            var activeStore = findStoreByID(stores, storeID);
            if (!(storesResponse && storesResponse.error)) {
                renderStoreAddressesScopeBanner(activeStore, storeID);
            }
            if (paint === "banner") {
                return;
            }

            if (!storeID) {
                document.getElementById("store-addresses-grid").innerHTML =
                    '<p role="alert">Select a store in the header switcher to edit store addresses. Addresses are store-scoped; there is no global record.</p>';
                return;
            }

            var addrResponse = results[1];
            if (addrResponse && addrResponse.error && addrResponse.error.code === "forbidden") {
                container.innerHTML = '<h2>Store Addresses</h2><p role="alert">Your account does not have settings access.</p>';
                return;
            }
            if (addrResponse && addrResponse.error) {
                setSettingsMessage("store-addresses-msg", extractErrorMessage(addrResponse, "Failed to load store addresses."), true);
                document.getElementById("store-addresses-grid").innerHTML = "";
                return;
            }
            var addresses = (addrResponse && addrResponse.data && addrResponse.data.addresses) || [];
            var responseStoreID = addresses[0] && addresses[0].store_id ? addresses[0].store_id : storeID;
            if (storeAddressesUI.shouldApplyAddressFill &&
                !storeAddressesUI.shouldApplyAddressFill(fill, adminScope.store_id, responseStoreID)) {
                return;
            }
            renderStoreAddressesIndexCards(addresses);
        }).catch(function (err) {
            if (!storeAddressesUI.shouldCommitPageLoadResult(ticket, fill, adminScope.store_id)) {
                return;
            }
            container.innerHTML = '<h2>Store Addresses</h2><p role="alert">' + esc(extractErrorMessage(err, "Failed to load store addresses.")) + "</p>";
        });
    }

    function renderStoreAddressesIndexCards(addresses) {
        var grid = document.getElementById("store-addresses-grid");
        if (!grid || !storeAddressesUI) {
            return;
        }
        var byRole = storeAddressesUI.indexByRole(addresses);
        var roles = storeAddressesUI.addressRoles();

        var html = '<p class="settings-scope-note">Your shop has four addresses: general, shipping origin, returns and invoice. If you leave one empty, invoices use the general address, and returns use the shipping origin, then the general address.</p>';
        html += '<div class="settings-grid">';
        for (var r = 0; r < roles.length; r++) {
            var meta = roles[r];
            var addr = byRole[meta.role] || { role: meta.role };
            var summary = storeAddressesUI.formatAddressSummary(addr);
            var hint = storeAddressesUI.fallbackHintForRole(meta.role, addr);
            html += "<section>" +
                "<h3>" + esc(meta.label) + "</h3>" +
                '<p class="settings-scope-note">' + esc(meta.blurb) + "</p>" +
                "<p>" + esc(summary) + "</p>" +
                (hint ? ('<p class="admin-form-hint">' + esc(hint) + "</p>") : "") +
                '<p><a href="/admin/settings/store-addresses/' + encodeURIComponent(meta.role) + '" data-link>Edit ' + esc(meta.label) + "</a></p>" +
                "</section>";
        }
        html += "</div>";
        grid.innerHTML = html;
    }

    function renderStoreAddressRolePage(container, role) {
        var normalizedRole = String(role || "").toLowerCase();
        if (!storeAddressesUI) {
            container.innerHTML = '<h2>Store Address</h2><p role="alert">Store Addresses UI is unavailable.</p>';
            return;
        }
        if (!storeAddressesUI.isValidAddressRole(normalizedRole)) {
            container.innerHTML = '<h2>Store Address</h2><p role="alert">Unknown address role.</p>' +
                '<p><a href="/admin/settings/store-addresses" data-link>Back to Store Addresses</a></p>';
            return;
        }
        var meta = storeAddressesUI.roleMeta(normalizedRole);
        var ticket = storeAddressesLoadGate.start(adminScope.store_id || "");
        var storeID = ticket.storeID;
        var fill = storeID ? storeAddressesFillGate.begin(storeID) : null;
        container.innerHTML =
            '<p class="admin-back"><a href="/admin/settings/store-addresses" data-link>Back to Store Addresses</a></p>' +
            "<h2>" + esc(meta.label || "Store Address") + "</h2>" +
            '<div id="store-addresses-scope-banner" class="settings-scope-banner"></div>' +
            '<div id="store-address-role-msg"></div>' +
            '<form id="store-address-role-form" data-role="' + storeAddressesUI.escAttr(normalizedRole) + '"><p class="settings-scope-note">Loading…</p></form>';

        var reqs = [api("/admin/stores")];
        if (storeID) {
            reqs.push(api("/admin/store-addresses/" + encodeURIComponent(normalizedRole)));
        }
        Promise.all(reqs).then(function (results) {
            var paint = storeAddressesUI.pageLoadPaintAction
                ? storeAddressesUI.pageLoadPaintAction(ticket, fill, adminScope.store_id)
                : (ticket.isCurrent(adminScope.store_id) ? "commit" : "skip");
            if (paint === "skip") {
                return;
            }
            var storesResponse = results[0];
            if (storesResponse && storesResponse.error && storesResponse.error.code === "forbidden") {
                if (paint !== "commit") {
                    return;
                }
                container.innerHTML = '<h2>Store Address</h2><p role="alert">Your account does not have settings access.</p>';
                return;
            }
            var stores = normalizeStores(storesResponse && storesResponse.data && storesResponse.data.stores);
            var activeStore = findStoreByID(stores, storeID);
            if (!(storesResponse && storesResponse.error)) {
                renderStoreAddressesScopeBanner(activeStore, storeID);
            }
            if (paint === "banner") {
                return;
            }

            if (!storeID) {
                document.getElementById("store-address-role-form").innerHTML =
                    '<p role="alert">Select a store in the header switcher to edit this address.</p>';
                return;
            }

            var addrResponse = results[1];
            if (addrResponse && addrResponse.error && addrResponse.error.code === "forbidden") {
                container.innerHTML = '<h2>Store Address</h2><p role="alert">Your account does not have settings access.</p>';
                return;
            }
            if (addrResponse && addrResponse.error) {
                setSettingsMessage("store-address-role-msg", extractErrorMessage(addrResponse, "Failed to load address."), true);
                var errForm = document.getElementById("store-address-role-form");
                if (errForm) {
                    errForm.innerHTML = "";
                }
                return;
            }
            var addr = (addrResponse && addrResponse.data) || {
                role: normalizedRole,
                store_id: storeID,
                country: (activeStore && activeStore.country) || "",
                persisted: false
            };
            if (storeAddressesUI.shouldApplyAddressFill &&
                !storeAddressesUI.shouldApplyAddressFill(fill, adminScope.store_id, addr.store_id || storeID)) {
                return;
            }
            if (!addr.country && activeStore && activeStore.country) {
                addr.country = activeStore.country;
            }
            renderStoreAddressRoleForm(container, normalizedRole, meta, addr, ticket);
        }).catch(function (err) {
            if (!storeAddressesUI.shouldCommitPageLoadResult(ticket, fill, adminScope.store_id)) {
                return;
            }
            container.innerHTML = '<h2>Store Address</h2><p role="alert">' + esc(extractErrorMessage(err, "Failed to load address.")) + "</p>";
        });
    }

    function fillStoreAddressRoleForm(form, addr) {
        if (!form || !form.elements) {
            return;
        }
        var targets = {
            line1: form.elements.line1,
            line2: form.elements.line2,
            city: form.elements.city,
            region: form.elements.region,
            postcode: form.elements.postcode,
            country: form.elements.country,
            phone: form.elements.phone
        };
        if (storeAddressesUI && storeAddressesUI.applyAddressValues) {
            storeAddressesUI.applyAddressValues(targets, addr);
            return;
        }
        form.elements.line1.value = (addr && addr.line1) || "";
        form.elements.line2.value = (addr && addr.line2) || "";
        form.elements.city.value = (addr && addr.city) || "";
        form.elements.region.value = (addr && addr.region) || "";
        form.elements.postcode.value = (addr && addr.postcode) || "";
        form.elements.country.value = (addr && addr.country) || "";
        form.elements.phone.value = (addr && addr.phone) || "";
    }

    function renderStoreAddressRoleForm(container, role, meta, addr, ticket) {
        var form = document.getElementById("store-address-role-form");
        if (!form || !storeAddressesUI) {
            return;
        }
        var max = storeAddressesUI.fieldMaxLengths();
        var hint = storeAddressesUI.fallbackHintForRole(role, addr);
        form.setAttribute("data-role", role);
        form.setAttribute("novalidate", "");
        form.innerHTML = "" +
            '<p class="settings-scope-note">' + esc(meta.blurb || "") + "</p>" +
            (hint ? ('<p class="admin-form-hint">' + esc(hint) + "</p>") : "") +
            '<label>Address line 1<input name="line1" maxlength="' + max.line1 + '" autocomplete="section-store address-line1"></label>' +
            '<label>Address line 2<input name="line2" maxlength="' + max.line2 + '" autocomplete="section-store address-line2"></label>' +
            '<label>City<input name="city" maxlength="' + max.city + '" autocomplete="section-store address-level2"></label>' +
            '<label>Region / state<input name="region" maxlength="' + max.region + '" autocomplete="section-store address-level1"></label>' +
            '<label>Postcode<input name="postcode" maxlength="' + max.postcode + '" autocomplete="section-store postal-code"></label>' +
            '<label>Country (ISO-2)<input name="country" maxlength="' + max.country + '" required autocomplete="section-store country"></label>' +
            '<label>Phone (optional)<input name="phone" maxlength="' + max.phone + '" autocomplete="section-store tel"></label>' +
            '<div class="admin-form-actions"><button type="submit">Save address</button></div>';
        fillStoreAddressRoleForm(form, addr);

        form.addEventListener("submit", function (e) {
            e.preventDefault();
            if (!storeAddressesScopeMatches(ticket.storeID)) {
                setSettingsMessage("store-address-role-msg", "Store scope changed; save cancelled.", true);
                return;
            }
            if (typeof form.reportValidity === "function" && !form.reportValidity()) {
                var validityMsg = storeAddressesUI.firstValidationMessage
                    ? storeAddressesUI.firstValidationMessage(form)
                    : "Fix the highlighted fields before saving.";
                setSettingsMessage("store-address-role-msg", validityMsg, true);
                return;
            }
            var btn = form.querySelector('button[type="submit"]');
            var fields = {
                line1: form.elements.line1.value,
                line2: form.elements.line2.value,
                city: form.elements.city.value,
                region: form.elements.region.value,
                postcode: form.elements.postcode.value,
                country: form.elements.country.value,
                phone: form.elements.phone.value
            };
            var payload = storeAddressesUI.buildAddressPutBody(fields);
            withButtonBusy(btn, "Saving…", function () {
                if (!storeAddressesScopeMatches(ticket.storeID)) {
                    setSettingsMessage("store-address-role-msg", "Store scope changed; save cancelled.", true);
                    return Promise.resolve();
                }
                return api("/admin/store-addresses/" + encodeURIComponent(role), {
                    method: "PUT",
                    body: JSON.stringify(payload)
                }).then(function (res) {
                    var live = liveStoreAddressRoleForm(role);
                    var liveRole = live ? live.getAttribute("data-role") : "";
                    var showFeedback = storeAddressesUI.shouldShowAddressWriteFeedback(
                        ticket.storeID,
                        adminScope.store_id,
                        liveRole,
                        role
                    );
                    var grid = document.getElementById("store-addresses-grid");
                    var refreshIndex = storeAddressesUI.shouldRefreshAddressIndexAfterWrite(
                        ticket.storeID,
                        adminScope.store_id,
                        !!(grid && grid.parentNode)
                    );

                    if (res && res.error) {
                        if (showFeedback) {
                            setSettingsMessage("store-address-role-msg", extractErrorMessage(res, "Failed to save address."), true);
                        }
                        return;
                    }

                    if (showFeedback) {
                        setSettingsMessage("store-address-role-msg", "Address saved.", false);
                        return refreshStoreAddressRoleForm(role, ticket.storeID);
                    }
                    if (refreshIndex) {
                        return refreshStoreAddressesIndex(ticket.storeID);
                    }
                }).catch(function (err) {
                    var live = liveStoreAddressRoleForm(role);
                    var liveRole = live ? live.getAttribute("data-role") : "";
                    if (!storeAddressesUI.shouldShowAddressWriteFeedback(
                        ticket.storeID,
                        adminScope.store_id,
                        liveRole,
                        role
                    )) {
                        return;
                    }
                    setSettingsMessage("store-address-role-msg", extractErrorMessage(err, "Failed to save address."), true);
                });
            });
        });
    }

    function renderLocalizationSettingsPage(container) {
        container.innerHTML =
            '<h2>Localization</h2>' +
            '<div id="localization-scope-banner" class="settings-scope-banner"></div>' +
            '<div class="settings-grid">' +
            '<section><h3>Currency & Display</h3><div id="settings-currency-msg"></div><form id="settings-currency-form"></form></section>' +
            '<section><h3>Regional settings</h3><div id="settings-regional-msg"></div><form id="settings-regional-form"></form></section>' +
            '<section><h3>Store Languages</h3><div id="localization-language-grid"></div></section>' +
            '</div>';

        Promise.all([
            api('/admin/stores'),
            api('/admin/config?group=currency'),
            api('/admin/config?group=regional')
        ]).then(function (results) {
            var storesResponse = results[0];
            var currencyResponse = results[1];
            var regionalResponse = results[2];

            if ((storesResponse && storesResponse.error && storesResponse.error.code === 'forbidden') ||
                (currencyResponse && currencyResponse.error && currencyResponse.error.code === 'forbidden')) {
                container.innerHTML = '<h2>Localization</h2><p role="alert">Your account does not have settings access.</p>';
                return;
            }

            var storesRaw = storesResponse && storesResponse.data && storesResponse.data.stores;
            if (!Array.isArray(storesRaw)) {
                container.innerHTML = '<h2>Localization</h2><p role="alert">' + esc(extractErrorMessage(storesResponse, 'Failed to load localization settings.')) + '</p>';
                return;
            }

            if (!currencyResponse || !currencyResponse.data || typeof currencyResponse.data !== 'object') {
                container.innerHTML = '<h2>Localization</h2><p role="alert">' + esc(extractErrorMessage(currencyResponse, 'Failed to load localization settings.')) + '</p>';
                return;
            }

            var stores = normalizeStores(storesRaw);
            var currencyPayload = settingsPayloadFromResult(currencyResponse);
            var activeScope = resolveSettingsScope([currencyPayload]);

            renderSettingsScopeBanner(stores, activeScope, 'localization-scope-banner');
            renderCurrencySettingsForm(container, currencyPayload.entries, currencyPayload.fieldScopes, activeScope.storeID);
            if (regionalResponse && regionalResponse.data && typeof regionalResponse.data === 'object') {
                var regionalPayload = settingsPayloadFromResult(regionalResponse);
                renderRegionalSettingsForm(regionalPayload.entries, regionalPayload.fieldScopes, activeScope.storeID);
            } else {
                setSettingsMessage('settings-regional-msg', extractErrorMessage(regionalResponse, 'Failed to load regional settings.'), true);
            }
            renderStoreLocalizationSummary(stores);
        }).catch(function () {
            container.innerHTML = '<h2>Localization</h2><p role="alert">Failed to load localization settings.</p>';
        });
    }

    function normalizeWebhookEndpoint(raw) {
        if (!raw) {
            return null;
        }
        var eventsRaw = pick(raw, "events", "Events");
        var events = [];
        if (Array.isArray(eventsRaw)) {
            events = eventsRaw.slice();
        }
        return {
            id: pick(raw, "id", "ID"),
            url: pick(raw, "url", "URL") || "",
            events: events,
            active: pick(raw, "active", "Active") !== false,
            description: pick(raw, "description", "Description") || "",
            secret_prefix: pick(raw, "secret_prefix", "SecretPrefix") || "",
            created_at: pick(raw, "created_at", "CreatedAt"),
            updated_at: pick(raw, "updated_at", "UpdatedAt")
        };
    }

    function normalizeWebhookEndpoints(raw) {
        if (!Array.isArray(raw)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < raw.length; i++) {
            var endpoint = normalizeWebhookEndpoint(raw[i]);
            if (endpoint) {
                out.push(endpoint);
            }
        }
        return out;
    }

    function renderWebhookSecretNotice(secret) {
        if (!secret) {
            return "";
        }
        return '<div class="webhook-secret-notice" role="alert">' +
            "<p><strong>Signing secret (copy now — shown once):</strong></p>" +
            "<code>" + esc(secret) + "</code>" +
            "</div>";
    }

    function renderWebhookEventFields(events, selectedEvents) {
        var selectedMap = {};
        var selected = selectedEvents || [];
        for (var i = 0; i < selected.length; i++) {
            selectedMap[selected[i]] = true;
        }
        var html = "<fieldset><legend>Subscribed events</legend>";
        if (!events || events.length === 0) {
            html += "<p class=\"settings-scope-note\">No webhook events available.</p>";
        } else {
            for (var j = 0; j < events.length; j++) {
                var eventName = events[j];
                var checked = selectedMap[eventName] ? " checked" : "";
                html += "<label><input type=\"checkbox\" name=\"webhook_event\" value=\"" + esc(eventName) + "\"" + checked + "> " + esc(eventName) + "</label>";
            }
        }
        html += "</fieldset>";
        return html;
    }

    function readWebhookEventsFromForm(form) {
        var inputs = form.querySelectorAll('input[name="webhook_event"]:checked');
        var out = [];
        for (var i = 0; i < inputs.length; i++) {
            if (inputs[i].value) {
                out.push(inputs[i].value);
            }
        }
        return out;
    }

    function renderIntegrationIdempotencyGrid(container) {
        container.innerHTML =
            "<p class=\"admin-back\"><a href=\"/admin/integrations\" data-link>Back to integrations</a></p>" +
            "<h2>Inbound Idempotency</h2>" +
            "<p class=\"settings-scope-note\">Shows stored responses for integration callbacks that used <code>Idempotency-Key</code>. Completed records replay the stored HTTP response on ERP retries.</p>" +
            "<div id=\"idempotency-grid\"></div>";

        var grid = document.getElementById("idempotency-grid");
        api("/admin/integrations/idempotency?offset=0&limit=50").then(function (body) {
            if (body && body.error && body.error.code === "forbidden") {
                grid.innerHTML = "<p role=\"alert\">Your account does not have settings access.</p>";
                return;
            }
            if (body && body.error) {
                grid.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(body, "Failed to load idempotency records.")) + "</p>";
                return;
            }

            var records = body && body.data && body.data.records;
            if (!Array.isArray(records)) {
                grid.innerHTML = "<p role=\"alert\">Failed to load idempotency records.</p>";
                return;
            }

            var html = "<table class='admin-table admin-table-list'><thead><tr>" +
                "<th>Plugin</th><th>Key</th><th>Method</th><th>Path</th><th>Status</th><th>Completed</th><th>Created</th>" +
                "</tr></thead><tbody>";
            if (records.length === 0) {
                html += emptyStateCell(7, "No idempotency records yet.");
            } else {
                for (var i = 0; i < records.length; i++) {
                    var record = records[i];
                    var detailHref = "/admin/integrations/idempotency/" +
                        encodeURIComponent(record.plugin_slug || "") + "/" +
                        encodeURIComponent(record.idempotency_key || "");
                    html += "<tr>" +
                        "<td>" + esc(record.plugin_slug || "") + "</td>" +
                        "<td><a href=\"" + detailHref + "\" data-link>" + esc(record.idempotency_key || "") + "</a></td>" +
                        "<td>" + esc(record.method || "") + "</td>" +
                        "<td>" + esc(record.path || "") + "</td>" +
                        "<td>" + esc(String(record.status_code || "")) + "</td>" +
                        "<td>" + statusBadge(record.completed ? "active" : "inactive", record.completed ? "yes" : "no") + "</td>" +
                        "<td>" + esc(record.created_at ? String(record.created_at).substring(0, 19) : "") + "</td>" +
                        "</tr>";
                }
            }
            html += "</tbody></table>";
            grid.innerHTML = html;
        }).catch(function (err) {
            grid.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Failed to load idempotency records.")) + "</p>";
        });
    }

    function renderIntegrationIdempotencyDetail(container, pluginSlug, idempotencyKey) {
        container.innerHTML =
            "<p class=\"admin-back\"><a href=\"/admin/integrations/idempotency\" data-link>Back to idempotency list</a></p>" +
            "<h2>Idempotency Record</h2>" +
            "<div id=\"idempotency-detail\"></div>";

        var panel = document.getElementById("idempotency-detail");
        var url = "/admin/integrations/idempotency/" +
            encodeURIComponent(pluginSlug) + "/" + encodeURIComponent(idempotencyKey);
        api(url).then(function (body) {
            if (body && body.error && body.error.code === "forbidden") {
                panel.innerHTML = "<p role=\"alert\">Your account does not have settings access.</p>";
                return;
            }
            if (body && body.error) {
                panel.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(body, "Failed to load idempotency record.")) + "</p>";
                return;
            }
            var record = body && body.data && body.data.record;
            if (!record) {
                panel.innerHTML = "<p role=\"alert\">Idempotency record not found.</p>";
                return;
            }

            var html = "<dl>" +
                "<dt>Plugin</dt><dd>" + esc(record.plugin_slug || "") + "</dd>" +
                "<dt>Key</dt><dd><code>" + esc(record.idempotency_key || "") + "</code></dd>" +
                "<dt>Method</dt><dd>" + esc(record.method || "") + "</dd>" +
                "<dt>Path</dt><dd><code>" + esc(record.path || "") + "</code></dd>" +
                "<dt>Request hash</dt><dd><code>" + esc(record.request_hash || "") + "</code></dd>" +
                "<dt>Status</dt><dd>" + esc(String(record.status_code || "")) + "</dd>" +
                "<dt>Completed</dt><dd>" + esc(record.completed ? "yes" : "no") + "</dd>" +
                "<dt>Created</dt><dd>" + esc(record.created_at || "") + "</dd>" +
                "<dt>Expires</dt><dd>" + esc(record.expires_at || "") + "</dd>" +
                "</dl>";

            if (record.can_replay) {
                html += "<p><button type=\"button\" id=\"idempotency-replay-btn\">Preview replay response</button></p>" +
                    "<pre id=\"idempotency-replay-output\" class=\"code-block\"></pre>";
            } else {
                html += "<p class=\"settings-scope-note\">Record is still in progress — no stored response to replay yet.</p>";
            }

            panel.innerHTML = html;

            if (record.can_replay) {
                document.getElementById("idempotency-replay-btn").addEventListener("click", function () {
                    var replayURL = url + "/replay";
                    api(replayURL, { method: "POST" }).then(function (replayBody) {
                        var out = document.getElementById("idempotency-replay-output");
                        if (replayBody && replayBody.error) {
                            out.textContent = extractErrorMessage(replayBody, "Replay failed.");
                            return;
                        }
                        var payload = replayBody && replayBody.data ? replayBody.data : {};
                        out.textContent = JSON.stringify(payload, null, 2);
                    }).catch(function (err) {
                        document.getElementById("idempotency-replay-output").textContent =
                            extractErrorMessage(err, "Replay failed.");
                    });
                });
            }
        }).catch(function (err) {
            panel.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Failed to load idempotency record.")) + "</p>";
        });
    }

    function renderWebhooksGrid(container) {
        container.innerHTML =
            "<p class=\"admin-back\"><a href=\"/admin/integrations\" data-link>Back to integrations</a></p>" +
            "<h2>Outbound Webhooks</h2>" +
            "<div id=\"webhooks-grid\"></div>";

        var grid = document.getElementById("webhooks-grid");
        api("/admin/webhooks").then(function (body) {
            if (body && body.error && body.error.code === "forbidden") {
                grid.innerHTML = "<p role=\"alert\">Your account does not have settings access.</p>";
                return;
            }
            if (body && body.error) {
                grid.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(body, "Failed to load webhooks.")) + "</p>";
                return;
            }

            var endpoints = normalizeWebhookEndpoints(body && body.data && body.data.endpoints);
            var html = "<div style=\"margin-bottom:1rem\"><a class=\"button\" href=\"/admin/integrations/webhooks/new\" data-link id=\"new-webhook-btn\">New webhook</a></div>";
            html += "<table class='admin-table admin-table-list'><thead><tr>" +
                "<th>URL</th><th>Events</th><th>Status</th><th>Updated</th>" +
                "</tr></thead><tbody>";

            if (endpoints.length === 0) {
                html += emptyStateCell(4, "No webhook endpoints configured.");
            } else {
                for (var i = 0; i < endpoints.length; i++) {
                    var endpoint = endpoints[i];
                    var editHref = "/admin/integrations/webhooks/" + encodeURIComponent(endpoint.id || "");
                    var eventsText = (endpoint.events || []).join(", ");
                    html += "<tr>" +
                        "<td><a href=\"" + editHref + "\" data-link>" + esc(endpoint.url || endpoint.id || "") + "</a></td>" +
                        "<td>" + esc(eventsText || "—") + "</td>" +
                        "<td>" + statusBadge(endpoint.active ? "active" : "inactive") + "</td>" +
                        "<td>" + esc(formatDate(endpoint.updated_at)) + "</td>" +
                        "</tr>";
                }
            }

            html += "</tbody></table>";
            grid.innerHTML = html;
        }).catch(function (err) {
            grid.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Failed to load webhooks.")) + "</p>";
        });
    }

    function renderWebhookCreate(container) {
        renderWebhookForm(container, null);
    }

    function renderWebhookEdit(container, webhookID) {
        renderWebhookForm(container, webhookID);
    }

    function renderWebhookFormFields(endpoint, events) {
        var isActive = endpoint ? !!endpoint.active : true;
        var html = "" +
            "<label>URL<input name=\"url\" type=\"url\" value=\"" + esc(endpoint ? (endpoint.url || "") : "") + "\" required placeholder=\"https://example.com/webhooks\"></label>" +
            "<label>Description<input name=\"description\" value=\"" + esc(endpoint ? (endpoint.description || "") : "") + "\"></label>" +
            renderWebhookEventFields(events, endpoint ? endpoint.events : []) +
            "<label><input type=\"checkbox\" name=\"active\"" + (isActive ? " checked" : "") + "> Active</label>";
        if (endpoint && endpoint.secret_prefix) {
            html += "<p class=\"settings-scope-note\">Current signing secret prefix: <code>" + esc(endpoint.secret_prefix) + "</code></p>";
        }
        if (endpoint) {
            html += "<label><input type=\"checkbox\" name=\"rotate_secret\"> Rotate signing secret</label>";
        }
        html += "<div style=\"margin-top:1rem\"><button type=\"submit\">Save</button>" +
            (endpoint ? " <button type=\"button\" id=\"delete-webhook-btn\" class=\"admin-button-danger\">Delete</button>" : "") +
            "</div>";
        return html;
    }

    function renderWebhookForm(container, webhookID) {
        var isCreate = !webhookID;
        var title = isCreate ? "New Webhook" : "Edit Webhook";
        container.innerHTML =
            "<p class=\"admin-back\"><a href=\"/admin/integrations/webhooks\" data-link>Back to webhooks</a></p>" +
            "<h2>" + title + "</h2>" +
            "<div id=\"webhook-form-msg\"></div>" +
            "<form id=\"webhook-form\"><p>Loading…</p></form>";

        var msg = document.getElementById("webhook-form-msg");
        var form = document.getElementById("webhook-form");

        function bindForm(endpoint, events) {
            form.innerHTML = renderWebhookFormFields(endpoint, events || []);

            form.onsubmit = function (e) {
                e.preventDefault();
                var payload = {
                    url: form.elements.url.value,
                    description: form.elements.description.value,
                    events: readWebhookEventsFromForm(form),
                    active: form.elements.active.checked
                };
                if (!isCreate && form.elements.rotate_secret) {
                    payload.rotate_secret = form.elements.rotate_secret.checked;
                }
                var method = isCreate ? "POST" : "PUT";
                var url = isCreate
                    ? "/admin/webhooks"
                    : "/admin/webhooks/" + encodeURIComponent(webhookID);
                api(url, { method: method, body: JSON.stringify(payload) }).then(function (body) {
                    if (body && body.error) {
                        msg.innerHTML = "<p role=\"alert\">" + esc(body.error.message || "Save failed.") + "</p>";
                        return;
                    }
                    var savedEndpoint = normalizeWebhookEndpoint(body && body.data && body.data.endpoint);
                    var secret = body && body.data && body.data.secret;
                    var notice = renderWebhookSecretNotice(secret);
                    if (isCreate && savedEndpoint && savedEndpoint.id) {
                        msg.innerHTML = notice || "<p>Webhook saved.</p>";
                        form.innerHTML = "<p>Webhook endpoint created. " +
                            "<a href=\"/admin/integrations/webhooks/" + encodeURIComponent(savedEndpoint.id) + "\" data-link>Edit endpoint</a> | " +
                            "<a href=\"/admin/integrations/webhooks\" data-link>Back to list</a></p>";
                        form.onsubmit = null;
                        return;
                    }
                    msg.innerHTML = notice || "<p>Webhook saved.</p>";
                    if (savedEndpoint) {
                        bindForm(savedEndpoint, events);
                    }
                }).catch(function (err) {
                    msg.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Save failed.")) + "</p>";
                });
            };

            if (!isCreate) {
                var deleteBtn = document.getElementById("delete-webhook-btn");
                if (deleteBtn) {
                    deleteBtn.onclick = function () {
                        confirmAdmin("Delete webhook endpoint " + (endpoint.url || endpoint.id) + "?").then(function (confirmed) {
                            if (!confirmed) {
                                return;
                            }
                            api("/admin/webhooks/" + encodeURIComponent(webhookID), { method: "DELETE" }).then(function (body) {
                                if (body && body.error) {
                                    msg.innerHTML = "<p role=\"alert\">" + esc(body.error.message || "Failed to delete webhook.") + "</p>";
                                    return;
                                }
                                navigateTo("/admin/integrations/webhooks");
                            }).catch(function (err) {
                                msg.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Failed to delete webhook.")) + "</p>";
                            });
                        });
                    };
                }
            }
        }

        var requests = [api("/admin/webhooks/events")];
        if (isCreate) {
            requests.push(Promise.resolve(null));
        } else {
            requests.push(api("/admin/webhooks/" + encodeURIComponent(webhookID)));
        }

        Promise.all(requests).then(function (results) {
            var eventsBody = results[0];
            var endpointBody = results[1];

            if ((eventsBody && eventsBody.error && eventsBody.error.code === "forbidden") ||
                (endpointBody && endpointBody.error && endpointBody.error.code === "forbidden")) {
                msg.innerHTML = "<p role=\"alert\">Your account does not have settings access.</p>";
                form.innerHTML = "";
                return;
            }
            if (eventsBody && eventsBody.error) {
                msg.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(eventsBody, "Failed to load webhook events.")) + "</p>";
                form.innerHTML = "";
                return;
            }

            var events = eventsBody && eventsBody.data && eventsBody.data.events;
            if (!Array.isArray(events)) {
                msg.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(eventsBody, "Failed to load webhook events.")) + "</p>";
                form.innerHTML = "";
                return;
            }

            if (isCreate) {
                bindForm(null, events);
                return;
            }

            if (endpointBody && endpointBody.error) {
                msg.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(endpointBody, "Failed to load webhook.")) + "</p>";
                form.innerHTML = "";
                return;
            }
            var endpoint = normalizeWebhookEndpoint(endpointBody && endpointBody.data && endpointBody.data.endpoint);
            if (!endpoint || !endpoint.id) {
                msg.innerHTML = "<p role=\"alert\">Webhook endpoint not found.</p>";
                form.innerHTML = "";
                return;
            }
            bindForm(endpoint, events);
        }).catch(function (err) {
            form.innerHTML = "";
            msg.innerHTML = "<p role=\"alert\">" + esc(extractErrorMessage(err, "Failed to load webhook form.")) + "</p>";
        });
    }

    function renderIntegrationsPage(container) {
        container.innerHTML = '<h2>Integrations</h2><div id="integrations-grid"></div>';

        var grid = document.getElementById('integrations-grid');
        Promise.all([
            api('/admin/config?group=email'),
            api('/admin/config?group=media'),
            api('/admin/config?group=plugins'),
            api('/admin/webhooks')
        ]).then(function (results) {
            var emailResponse = results[0];
            var mediaResponse = results[1];
            var pluginsResponse = results[2];
            var webhooksResponse = results[3];

            if ((emailResponse && emailResponse.error && emailResponse.error.code === 'forbidden') ||
                (mediaResponse && mediaResponse.error && mediaResponse.error.code === 'forbidden')) {
                grid.innerHTML = '<p role="alert">Your account does not have settings access.</p>';
                return;
            }

            if (!emailResponse || !emailResponse.data || typeof emailResponse.data !== 'object' ||
                !mediaResponse || !mediaResponse.data || typeof mediaResponse.data !== 'object') {
                grid.innerHTML = '<p role="alert">Failed to load integrations.</p>';
                return;
            }

            var emailPayload = settingsPayloadFromResult(emailResponse);
            var mediaPayload = settingsPayloadFromResult(mediaResponse);
            var pluginsPayload = pluginsResponse && pluginsResponse.data && typeof pluginsResponse.data === 'object'
                ? settingsPayloadFromResult(pluginsResponse)
                : { entries: {}, fieldScopes: {}, fieldDefs: [] };
            if (pluginsResponse && pluginsResponse.data && Array.isArray(pluginsResponse.data.field_defs)) {
                pluginsPayload.fieldDefs = pluginsResponse.data.field_defs;
            }

            var smtpHost = valueOf(emailPayload.entries, 'mail.smtp.host', '');
            var smtpFrom = valueOf(emailPayload.entries, 'mail.smtp.from', '');
            var mediaStorage = valueOf(mediaPayload.entries, 'media.storage', 'local');
            var mediaEndpoint = mediaStorage === 's3'
                ? (valueOf(mediaPayload.entries, 'media.s3.bucket', '') || valueOf(mediaPayload.entries, 'media.s3.base_url', '') || valueOf(mediaPayload.entries, 'media.s3.endpoint', ''))
                : (valueOf(mediaPayload.entries, 'media.local.base_url', '') || valueOf(mediaPayload.entries, 'media.local.base_path', ''));

            var pluginSectionHTML = renderPluginConfigSection(pluginsPayload);
            var webhookCount = 0;
            if (webhooksResponse && webhooksResponse.data && Array.isArray(webhooksResponse.data.endpoints)) {
                webhookCount = webhooksResponse.data.endpoints.length;
            }

            grid.innerHTML = '' +
                '<div class="settings-grid">' +
                '<section>' +
                '<h3>Email Delivery</h3>' +
                '<p><strong>Status:</strong> ' + esc(smtpHost ? 'Configured' : 'Needs configuration') + '</p>' +
                '<p><strong>SMTP Host:</strong> ' + esc(smtpHost || 'Not set') + '</p>' +
                '<p><strong>From Address:</strong> ' + esc(smtpFrom || 'Not set') + '</p>' +
                '<p><a href="/admin/settings" data-link>Open settings</a></p>' +
                '</section>' +
                '<section>' +
                '<h3>Outbound Webhooks</h3>' +
                '<p><strong>Configured endpoints:</strong> ' + esc(String(webhookCount)) + '</p>' +
                '<p><a href="/admin/integrations/webhooks" data-link>Manage webhooks</a></p>' +
                '</section>' +
                '<section>' +
                '<h3>Inbound Idempotency</h3>' +
                '<p>Inspect ERP-safe retry keys for integration callbacks.</p>' +
                '<p><a href="/admin/integrations/idempotency" data-link>View idempotency records</a></p>' +
                '</section>' +
                '<section>' +
                '<h3>Media Storage</h3>' +
                '<p><strong>Backend:</strong> ' + esc(mediaStorage || 'local') + '</p>' +
                '<p><strong>Endpoint:</strong> ' + esc(mediaEndpoint || 'Not set') + '</p>' +
                '<p><a href="/admin/settings" data-link>Open settings</a></p>' +
                '</section>' +
                '<section>' +
                '<h3>Operational Providers</h3>' +
                '<p>Shipping and payment provider configuration is managed under ' + adminScreenLink('/admin/operations/shipping') + ' and ' + adminScreenLink('/admin/operations/payments') + '.</p>' +
                '</section>' +
                pluginSectionHTML +
                '</div>';
        }).catch(function () {
            grid.innerHTML = '<p role="alert">Failed to load integrations.</p>';
        });
    }

    function renderPluginConfigSection(pluginsPayload) {
        var defs = pluginsPayload.fieldDefs || [];
        if (!defs.length) {
            return '<section>' +
                '<h3>Plugin Extensions</h3>' +
                '<p>Plugin integrations are registered at application boot. No plugin settings are exposed in admin for the current configuration.</p>' +
                '</section>';
        }

        var fieldsHTML = '';
        for (var i = 0; i < defs.length; i++) {
            var field = defs[i];
            var value = valueOf(pluginsPayload.entries, field.key, '');
            var inputType = field.type === 'int' ? 'number' : (field.type === 'bool' ? 'checkbox' : 'text');
            var inputHTML;
            if (field.type === 'bool') {
                inputHTML = '<input type="checkbox" id="plugin-' + esc(field.key) + '" data-plugin-key="' + esc(field.key) + '"' + (value ? ' checked' : '') + '>';
            } else {
                inputHTML = '<input type="' + esc(inputType) + '" id="plugin-' + esc(field.key) + '" data-plugin-key="' + esc(field.key) + '" value="' + esc(value) + '">';
            }
            fieldsHTML += '<label for="plugin-' + esc(field.key) + '"><strong>' + esc(field.label || field.key) + '</strong></label>';
            if (field.description) {
                fieldsHTML += '<p class="hint">' + esc(field.description) + '</p>';
            }
            fieldsHTML += inputHTML;
            fieldsHTML += '<p class="hint">Plugin: ' + esc(field.plugin || '') + '</p>';
        }

        return '<section>' +
            '<h3>Plugin Settings</h3>' +
            '<form id="integrations-plugin-form" class="settings-form">' +
            fieldsHTML +
            '<button type="submit">Save plugin settings</button>' +
            '<div id="integrations-plugin-msg"></div>' +
            '</form>' +
            '</section>';
    }

    document.addEventListener('submit', function (evt) {
        var form = evt.target;
        if (!form || form.id !== 'integrations-plugin-form') {
            return;
        }
        evt.preventDefault();
        var entries = {};
        var inputs = form.querySelectorAll('[data-plugin-key]');
        for (var i = 0; i < inputs.length; i++) {
            var input = inputs[i];
            var key = input.getAttribute('data-plugin-key');
            if (!key) {
                continue;
            }
            if (input.type === 'checkbox') {
                entries[key] = input.checked;
            } else if (input.type === 'number') {
                entries[key] = parseInt(input.value, 10) || 0;
            } else {
                entries[key] = input.value;
            }
        }
        saveSettingsEntries('integrations-plugin-msg', entries);
    }, true);

    function settingsPayloadFromResult(result) {
        var data = result && result.data ? result.data : {};
        var scope = data.scope || {};
        return {
            entries: data.entries || {},
            fieldScopes: data.field_scopes || {},
            storeID: scope.store_id || '',
            language: scope.language || '',
            currency: scope.currency || ''
        };
    }

    function resolveSettingsScope(payloads) {
        var out = {
            storeID: '',
            language: '',
            currency: ''
        };
        for (var i = 0; i < payloads.length; i++) {
            if (!payloads[i]) {
                continue;
            }
            if (!out.storeID && payloads[i].storeID) {
                out.storeID = payloads[i].storeID;
            }
            if (!out.language && payloads[i].language) {
                out.language = payloads[i].language;
            }
            if (!out.currency && payloads[i].currency) {
                out.currency = payloads[i].currency;
            }
        }
        if (!out.storeID) {
            out.storeID = adminScope.store_id || '';
        }
        if (!out.language) {
            out.language = adminScope.language || '';
        }
        if (!out.currency) {
            out.currency = adminScope.currency || '';
        }
        return out;
    }

    function renderSettingsScopeBanner(stores, scope, bannerID) {
        var targetID = bannerID || 'settings-scope-banner';
        var banner = document.getElementById(targetID);
        if (!banner) {
            return;
        }
        var storeID = scope && scope.storeID ? scope.storeID : '';
        var language = scope && scope.language ? scope.language : '';
        var currency = scope && scope.currency ? scope.currency : '';
        var storeName = '';
        for (var i = 0; i < stores.length; i++) {
            if (stores[i] && stores[i].id === storeID) {
                storeName = stores[i].name || stores[i].code || stores[i].id;
                break;
            }
        }
        var contextMeta = '';
        if (language) {
            contextMeta += ' Language: <strong>' + esc(language) + '</strong>.';
        }
        if (currency) {
            contextMeta += ' Currency: <strong>' + esc(currency) + '</strong>.';
        }
        if (storeID) {
            banner.innerHTML = '<p><strong>Current settings scope:</strong> Store override for <strong>' + esc(storeName || storeID) + '</strong>.' + contextMeta + ' Change store in the header switcher to edit another store override.</p>';
            return;
        }
        banner.innerHTML = '<p><strong>Current settings scope:</strong> Global defaults.' + contextMeta + ' Select a store in the header switcher to edit store-specific overrides.</p>';
    }

    function fieldScopeType(fieldScopes, key) {
        if (fieldScopes && fieldScopes[key]) {
            return fieldScopes[key];
        }
        return 'global';
    }

    function renderFieldScopeBadge(fieldScopes, key) {
        var scope = fieldScopeType(fieldScopes, key);
        if (scope === 'store') {
            return ' <span class="settings-scope-badge settings-scope-badge-store">Store-scoped</span>';
        }
        if (scope === 'translatable') {
            return ' <span class="settings-scope-badge settings-scope-badge-translatable">Translatable</span>';
        }
        return ' <span class="settings-scope-badge settings-scope-badge-global">Global</span>';
    }

    function renderFormScopeNote(fieldScopes, keys, storeID) {
        var hasStoreScoped = false;
        for (var i = 0; i < keys.length; i++) {
            if (fieldScopeType(fieldScopes, keys[i]) === 'store') {
                hasStoreScoped = true;
                break;
            }
        }
        if (hasStoreScoped) {
            if (storeID) {
                return '<p class="settings-scope-note">Edits to store-scoped fields save as overrides for the current store context.</p>';
            }
            return '<p class="settings-scope-note">Store-scoped fields currently save as global defaults because no store context is active.</p>';
        }
        return '<p class="settings-scope-note">These fields are global and apply across stores.</p>';
    }

    function choosePrimaryStore(stores) {
        if (!stores || stores.length === 0) {
            return null;
        }
        for (var i = 0; i < stores.length; i++) {
            if (stores[i].is_default) {
                return stores[i];
            }
        }
        return stores[0];
    }

    function renderStoreSettingsForm(container, store, activeStoreID) {
        var form = document.getElementById('settings-store-form');
        var scopeNote = activeStoreID
            ? 'Editing the store selected in the header switcher (or the default when none matches).'
            : 'No store selected in the header; editing the primary/default store.';
        form.innerHTML = '' +
            '<p class="settings-scope-note">Store code, name, domain, country, language, and currency. Legal contact fields are on <a href="/admin/settings/store-information" data-link>Store Information</a>. ' + esc(scopeNote) + '</p>' +
            storeInfoUI.generalStoreFieldsHTML() +
            '<div class="admin-form-actions"><button type="submit">Save Store</button></div>';
        if (storeInfoUI && storeInfoUI.applyGeneralStoreValues) {
            storeInfoUI.applyGeneralStoreValues({
                code: form.elements.code,
                name: form.elements.name,
                domain: form.elements.domain,
                country: form.elements.country,
                language: form.elements.language,
                extra_languages: form.elements.extra_languages,
                currency: form.elements.currency,
                is_default: form.elements.is_default
            }, store || {});
        } else if (store) {
            form.elements.code.value = store.code || "";
            form.elements.name.value = store.name || "";
            form.elements.domain.value = store.domain || "";
            form.elements.country.value = store.country || "";
            form.elements.language.value = store.language || "";
            form.elements.currency.value = store.currency || "";
            form.elements.is_default.checked = !!store.is_default;
        }
        setupStorePriceCurrencyWarning(form, store);

        form.addEventListener('submit', function (e) {
            e.preventDefault();
            var fields = {
                code: form.elements.code.value,
                name: form.elements.name.value,
                domain: form.elements.domain.value,
                country: form.elements.country.value,
                language: form.elements.language.value,
                extra_languages: form.elements.extra_languages.value,
                currency: form.elements.currency.value,
                is_default: !!form.elements.is_default.checked
            };
            var payload = storeInfoUI && storeInfoUI.buildGeneralStorePutBody
                ? storeInfoUI.buildGeneralStorePutBody(fields)
                : fields;
            var target = storeInfoUI.storeSaveRequest(store && store.id);
            var storeReq = api(target.path, { method: target.method, body: JSON.stringify(payload) });
            storeReq.then(function (response) {
                if (response && response.error) {
                    setSettingsMessage('settings-store-msg', extractErrorMessage(response, 'Failed to save store settings.'), true);
                    return;
                }
                setSettingsMessage('settings-store-msg', 'Store settings saved.', false);
                renderSettingsPage(container);
            }).catch(function (err) {
                setSettingsMessage('settings-store-msg', extractErrorMessage(err, 'Failed to save store settings.'), true);
            });
        });
    }

    // PR-1972: warn on Settings → Store when price rows are in another
    // currency than the store, and offer to relabel them (amount unchanged).
    function setupStorePriceCurrencyWarning(form, store) {
        var ui = (typeof ShopandaPriceCurrencyAdminUI !== "undefined") ? ShopandaPriceCurrencyAdminUI : null;
        if (!ui || !form || !form.parentNode || !store || !store.id || !userHasPermission("products.read")) {
            return;
        }
        var old = document.getElementById('settings-store-price-currency');
        if (old && old.parentNode) {
            old.parentNode.removeChild(old);
        }
        var host = document.createElement('div');
        host.id = 'settings-store-price-currency';
        form.parentNode.insertBefore(host, form);
        loadStorePriceCurrencyWarning(ui, host, store.id, '');
    }

    function loadStorePriceCurrencyWarning(ui, host, storeID, notice) {
        var noticeHTML = notice ? '<p class="admin-alert" role="status">' + esc(notice) + '</p>' : '';
        api(ui.mixURL(storeID)).then(function (body) {
            var mix = body && !body.error ? body.data : null;
            if (!mix) {
                host.innerHTML = noticeHTML;
                return;
            }
            host.innerHTML = noticeHTML + ui.warningHTML(mix, userHasPermission("products.write"));
            var btn = document.getElementById('price-currency-relabel');
            if (btn) {
                btn.addEventListener('click', function () {
                    relabelStorePriceCurrency(ui, host, storeID, mix, btn);
                });
            }
        }).catch(function () {
            host.innerHTML = noticeHTML;
        });
    }

    function relabelStorePriceCurrency(ui, host, storeID, mix, btn) {
        confirmAdmin(ui.confirmText(mix), { danger: false, confirmLabel: 'Move prices' }).then(function (confirmed) {
            if (!confirmed) {
                return;
            }
            btn.disabled = true;
            api(ui.relabelURL(storeID), {
                method: 'POST',
                body: JSON.stringify({ currency: mix.store_currency })
            }).then(function (res) {
                if (!res || res.error || !res.data) {
                    btn.disabled = false;
                    showAdminToast(extractErrorMessage(res, 'Failed to move prices.'), 'danger');
                    return;
                }
                loadStorePriceCurrencyWarning(ui, host, storeID, ui.resultText(res.data));
            }).catch(function (err) {
                btn.disabled = false;
                showAdminToast(extractErrorMessage(err, 'Failed to move prices.'), 'danger');
            });
        });
    }

    function renderStoreLocalizationSummary(stores) {
        var grid = document.getElementById('localization-language-grid');
        if (!grid) {
            return;
        }

        var html = '<p class="settings-scope-note">Review the assigned language and default currency for each store.</p>' +
            '<table class="admin-table admin-table-list"><thead><tr><th>Store</th><th>Language</th><th>Currency</th><th>Domain</th></tr></thead><tbody>';

        if (!stores || stores.length === 0) {
            html += emptyStateCell(4, "No stores found.");
        } else {
            for (var i = 0; i < stores.length; i++) {
                var store = stores[i];
                html += '<tr>' +
                    '<td>' + esc(store.name || store.code || store.id || '') + '</td>' +
                    '<td>' + esc(store.language || '') + '</td>' +
                    '<td>' + esc(store.currency || '') + '</td>' +
                    '<td>' + esc(store.domain || '') + '</td>' +
                    '</tr>';
            }
        }

        html += '</tbody></table>';
        grid.innerHTML = html;
    }

    function renderEmailSettingsForm(container, settings, fieldScopes, activeStoreID) {
        var form = document.getElementById('settings-email-form');
        var passwordValue = valueOf(settings, 'mail.smtp.password', '');
        form.innerHTML = '' +
            renderFormScopeNote(fieldScopes, ['mail.smtp.host', 'mail.smtp.port', 'mail.smtp.user', 'mail.smtp.password', 'mail.smtp.from'], activeStoreID) +
            '<label>SMTP Host' + renderFieldScopeBadge(fieldScopes, 'mail.smtp.host') + '<input name="host" value="' + esc(valueOf(settings, 'mail.smtp.host', '')) + '"></label>' +
            '<label>SMTP Port' + renderFieldScopeBadge(fieldScopes, 'mail.smtp.port') + '<input name="port" type="number" min="1" value="' + esc(String(valueOf(settings, 'mail.smtp.port', 0) || '')) + '"></label>' +
            '<label>SMTP User' + renderFieldScopeBadge(fieldScopes, 'mail.smtp.user') + '<input name="user" value="' + esc(valueOf(settings, 'mail.smtp.user', '')) + '"></label>' +
            '<label>SMTP Password' + renderFieldScopeBadge(fieldScopes, 'mail.smtp.password') + '<input name="password" type="password" value="' + esc(passwordValue) + '"></label>' +
            '<label>From Address' + renderFieldScopeBadge(fieldScopes, 'mail.smtp.from') + '<input name="from" value="' + esc(valueOf(settings, 'mail.smtp.from', '')) + '"></label>' +
            '<label>Test Recipient<input name="test_to" type="email" placeholder="merchant@example.com"></label>' +
            '<div class="admin-form-actions settings-actions">' +
            '<button type="submit">Save Email Settings</button>' +
            '<button type="button" id="settings-test-email" class="secondary">Send Test Email</button>' +
            '</div>';

        form.addEventListener('submit', function (e) {
            e.preventDefault();
            var entries = {
                'mail.smtp.host': form.elements.host.value,
                'mail.smtp.port': Number(form.elements.port.value || 0),
                'mail.smtp.user': form.elements.user.value,
                'mail.smtp.from': form.elements.from.value
            };
            if (form.elements.password.value !== '***') {
                entries['mail.smtp.password'] = form.elements.password.value;
            }
            saveSettingsEntries('settings-email-msg', entries);
        });

        document.getElementById('settings-test-email').addEventListener('click', function () {
            var payload = {
                to: form.elements.test_to.value,
                host: form.elements.host.value,
                port: Number(form.elements.port.value || 0),
                user: form.elements.user.value,
                from: form.elements.from.value
            };
            if (form.elements.password.value !== '***') {
                payload.password = form.elements.password.value;
            }
            api('/admin/config/test-email', {
                method: 'POST',
                body: JSON.stringify(payload)
            }).then(function (body) {
                if (body && body.error) {
                    setSettingsMessage('settings-email-msg', body.error.message || 'Failed to send test email.', true);
                    return;
                }
                setSettingsMessage('settings-email-msg', 'Test email sent.', false);
            }).catch(function (err) {
                setSettingsMessage('settings-email-msg', extractErrorMessage(err, 'Failed to send test email.'), true);
            });
        });
    }

    function renderMediaSettingsForm(container, settings, fieldScopes, activeStoreID) {
        var form = document.getElementById('settings-media-form');
        form.innerHTML = '' +
            renderFormScopeNote(fieldScopes, ['media.storage', 'media.local.base_path', 'media.local.base_url', 'media.s3.endpoint', 'media.s3.bucket', 'media.s3.region', 'media.s3.base_url', 'media.s3.public_acl'], activeStoreID) +
            '<label>Storage' + renderFieldScopeBadge(fieldScopes, 'media.storage') + '<select name="storage">' +
            renderSelectOptions(['local', 's3'], valueOf(settings, 'media.storage', 'local')) +
            '</select></label>' +
            '<label>Local Base Path' + renderFieldScopeBadge(fieldScopes, 'media.local.base_path') + '<input name="local_base_path" value="' + esc(valueOf(settings, 'media.local.base_path', '')) + '"></label>' +
            '<label>Local Base URL' + renderFieldScopeBadge(fieldScopes, 'media.local.base_url') + '<input name="local_base_url" value="' + esc(valueOf(settings, 'media.local.base_url', '')) + '"></label>' +
            '<label>S3 Endpoint' + renderFieldScopeBadge(fieldScopes, 'media.s3.endpoint') + '<input name="s3_endpoint" value="' + esc(valueOf(settings, 'media.s3.endpoint', '')) + '"></label>' +
            '<label>S3 Bucket' + renderFieldScopeBadge(fieldScopes, 'media.s3.bucket') + '<input name="s3_bucket" value="' + esc(valueOf(settings, 'media.s3.bucket', '')) + '"></label>' +
            '<label>S3 Region' + renderFieldScopeBadge(fieldScopes, 'media.s3.region') + '<input name="s3_region" value="' + esc(valueOf(settings, 'media.s3.region', '')) + '"></label>' +
            '<label>S3 Base URL' + renderFieldScopeBadge(fieldScopes, 'media.s3.base_url') + '<input name="s3_base_url" value="' + esc(valueOf(settings, 'media.s3.base_url', '')) + '"></label>' +
            '<label><input type="checkbox" name="s3_public_acl" ' + (truthy(valueOf(settings, 'media.s3.public_acl', false)) ? 'checked' : '') + '> S3 Public ACL' + renderFieldScopeBadge(fieldScopes, 'media.s3.public_acl') + '</label>' +
            '<div class="admin-form-actions"><button type="submit">Save Media Settings</button></div>';

        form.addEventListener('submit', function (e) {
            e.preventDefault();
            saveSettingsEntries('settings-media-msg', {
                'media.storage': form.elements.storage.value,
                'media.local.base_path': form.elements.local_base_path.value,
                'media.local.base_url': form.elements.local_base_url.value,
                'media.s3.endpoint': form.elements.s3_endpoint.value,
                'media.s3.bucket': form.elements.s3_bucket.value,
                'media.s3.region': form.elements.s3_region.value,
                'media.s3.base_url': form.elements.s3_base_url.value,
                'media.s3.public_acl': !!form.elements.s3_public_acl.checked
            });
        });
    }

    function renderCurrencySettingsForm(container, settings, fieldScopes, activeStoreID) {
        var form = document.getElementById('settings-currency-form');
        form.innerHTML = '' +
            renderFormScopeNote(fieldScopes, ['default_currency'], activeStoreID) +
            '<label>Default Currency' + renderFieldScopeBadge(fieldScopes, 'default_currency') + '<input name="default_currency" value="' + esc(valueOf(settings, 'default_currency', 'EUR')) + '"></label>' +
            '<small class="admin-form-hint">Shoppers see prices formatted for the store language and country, for example "$1,234.50" or "1234,50 zł".</small>' +
            '<div class="admin-form-actions"><button type="submit">Save Currency Settings</button></div>';
        form.addEventListener('submit', function (e) {
            e.preventDefault();
            saveSettingsEntries('settings-currency-msg', {
                'default_currency': form.elements.default_currency.value
            });
        });
    }

    // PR-2210: format locale, time zone, weight unit and first day of the
    // week. "" = automatic (from the store language and country); for a
    // store, a blank time zone uses the shop value.
    function renderRegionalSettingsForm(settings, fieldScopes, activeStoreID) {
        var form = document.getElementById('settings-regional-form');
        if (!form) {
            return;
        }
        var keys = ['locale.format', 'locale.time_zone', 'locale.weight_unit', 'locale.first_day_of_week'];
        var zones = (typeof Intl !== 'undefined' && typeof Intl.supportedValuesOf === 'function') ? Intl.supportedValuesOf('timeZone') : [];
        var zoneOptions = '';
        for (var i = 0; i < zones.length; i++) {
            zoneOptions += '<option value="' + esc(zones[i]) + '"></option>';
        }
        var choice = function (name, current, options) {
            var html = '<select name="' + name + '">';
            for (var j = 0; j < options.length; j++) {
                html += '<option value="' + esc(options[j][0]) + '"' + (options[j][0] === current ? ' selected' : '') + '>' + esc(options[j][1]) + '</option>';
            }
            return html + '</select>';
        };
        form.innerHTML = '' +
            renderFormScopeNote(fieldScopes, keys, activeStoreID) +
            '<label>Format locale' + renderFieldScopeBadge(fieldScopes, 'locale.format') + '<input name="format" value="' + esc(valueOf(settings, 'locale.format', '')) + '" placeholder="Automatic, e.g. en-US"></label>' +
            '<small class="admin-form-hint">A locale such as en-US or pl-PL. Leave blank to use the store language and country.</small>' +
            '<label>Time zone' + renderFieldScopeBadge(fieldScopes, 'locale.time_zone') + '<input name="time_zone" list="settings-regional-zones" value="' + esc(valueOf(settings, 'locale.time_zone', 'Europe/Warsaw')) + '"' + (activeStoreID ? '' : ' required') + '></label>' +
            '<datalist id="settings-regional-zones">' + zoneOptions + '</datalist>' +
            '<small class="admin-form-hint">An IANA name such as Europe/Warsaw. Promotion date, day of the week and time of day conditions use the time zone of the cart\'s store.' + (activeStoreID ? ' Leave blank to use the shop time zone.' : '') + '</small>' +
            '<label>Weight unit' + renderFieldScopeBadge(fieldScopes, 'locale.weight_unit') + choice('weight_unit', String(valueOf(settings, 'locale.weight_unit', '')), [['', 'Automatic (lb in US, LR, MM; else kg)'], ['kg', 'Kilograms (kg)'], ['lb', 'Pounds (lb)']]) + '</label>' +
            '<label>First day of the week' + renderFieldScopeBadge(fieldScopes, 'locale.first_day_of_week') + choice('first_day_of_week', String(valueOf(settings, 'locale.first_day_of_week', '')), [['', 'Automatic (from the store country)'], ['monday', 'Monday'], ['sunday', 'Sunday'], ['saturday', 'Saturday']]) + '</label>' +
            '<div class="admin-form-actions"><button type="submit">Save Regional Settings</button></div>';
        form.addEventListener('submit', function (e) {
            e.preventDefault();
            var zone = String(form.elements.time_zone.value || '').trim();
            if (!zone && !activeStoreID) {
                setSettingsMessage('settings-regional-msg', 'Enter a time zone such as Europe/Warsaw.', true);
                return;
            }
            saveSettingsEntries('settings-regional-msg', {
                'locale.format': String(form.elements.format.value || '').trim(),
                'locale.time_zone': zone,
                'locale.weight_unit': form.elements.weight_unit.value,
                'locale.first_day_of_week': form.elements.first_day_of_week.value
            });
        });
    }

    function downloadEprReport(storeID) {
        var url = API_BASE + '/admin/reports/epr';
        if (storeID) {
            url += '?store_id=' + encodeURIComponent(storeID);
        }
        var headers = buildHeaders({});
        fetch(url, { headers: headers }).then(function (res) {
            if (res.status === 401) {
                clearToken();
                setLoginMessage('Your session expired. Sign in again to continue.');
                navigateTo('/admin');
                return Promise.reject(new Error('unauthorized'));
            }
            if (!res.ok) {
                return res.json().then(function (body) {
                    throw new Error((body && body.error && body.error.message) || 'EPR export failed.');
                });
            }
            return res.blob();
        }).then(function (blob) {
            if (!blob) {
                return;
            }
            var link = document.createElement('a');
            link.href = URL.createObjectURL(blob);
            link.download = 'epr-packaging.csv';
            link.click();
            URL.revokeObjectURL(link.href);
        }).catch(function (err) {
            setSettingsMessage('settings-legal-msg', extractErrorMessage(err, 'EPR export failed.'), true);
        });
    }

    function downloadOssReport(fromDate, toDate, summary) {
        var url = API_BASE + '/admin/reports/oss';
        var params = [];
        if (fromDate) {
            params.push('from=' + encodeURIComponent(fromDate));
        }
        if (toDate) {
            params.push('to=' + encodeURIComponent(toDate));
        }
        if (summary) {
            params.push('summary=true');
        }
        if (params.length) {
            url += '?' + params.join('&');
        }
        var headers = buildHeaders({});
        fetch(url, { headers: headers }).then(function (res) {
            if (res.status === 401) {
                clearToken();
                setLoginMessage('Your session expired. Sign in again to continue.');
                navigateTo('/admin');
                return Promise.reject(new Error('unauthorized'));
            }
            if (!res.ok) {
                return res.json().then(function (body) {
                    throw new Error((body && body.error && body.error.message) || 'OSS export failed.');
                });
            }
            return res.blob();
        }).then(function (blob) {
            if (!blob) {
                return;
            }
            var link = document.createElement('a');
            link.href = URL.createObjectURL(blob);
            link.download = summary ? 'oss-tax-summary.csv' : 'oss-tax-detail.csv';
            link.click();
            URL.revokeObjectURL(link.href);
        }).catch(function (err) {
            setSettingsMessage('settings-legal-msg', extractErrorMessage(err, 'OSS export failed.'), true);
        });
    }

    function renderLegalSettingsForm(container, settings, fieldScopes, activeStoreID) {
        var form = document.getElementById('settings-legal-form');
        form.innerHTML = '' +
            renderFormScopeNote(fieldScopes, ['legal.omnibus_enabled', 'legal.weee_enabled', 'legal.weee_producer_registration', 'legal.epr_enabled', 'legal.epr_scheme_registration_id', 'legal.gpsr_enabled', 'legal.gpsr_manufacturer_name', 'legal.gpsr_manufacturer_contact', 'legal.oss_enabled'], activeStoreID) +
            '<label><input type="checkbox" name="omnibus_enabled" ' + (truthy(valueOf(settings, 'legal.omnibus_enabled', true)) ? 'checked' : '') + '> Show lowest price in last 30 days on discounted products (EU Omnibus)' + renderFieldScopeBadge(fieldScopes, 'legal.omnibus_enabled') + '</label>' +
            '<small class="admin-form-hint">When enabled, product and listing pages show the lowest prior price when the current price is reduced.</small>' +
            '<label><input type="checkbox" name="weee_enabled" ' + (truthy(valueOf(settings, 'legal.weee_enabled', false)) ? 'checked' : '') + '> Show WEEE recycling disclosure on product pages' + renderFieldScopeBadge(fieldScopes, 'legal.weee_enabled') + '</label>' +
            '<small class="admin-form-hint">Enable for electronics sellers. Configure per-product WEEE fields via ' + adminScreenLink('/admin/catalog/attributes') + ' and the product form.</small>' +
            '<label>Default producer registration number' + renderFieldScopeBadge(fieldScopes, 'legal.weee_producer_registration') + '<input name="weee_producer_registration" value="' + esc(valueOf(settings, 'legal.weee_producer_registration', '')) + '" placeholder="e.g. PL-WEEE-12345"></label>' +
            '<small class="admin-form-hint">Used on the storefront footer and as a fallback when a product has no producer registration attribute.</small>' +
            '<label><input type="checkbox" name="epr_enabled" ' + (truthy(valueOf(settings, 'legal.epr_enabled', false)) ? 'checked' : '') + '> Track EPR packaging metadata' + renderFieldScopeBadge(fieldScopes, 'legal.epr_enabled') + '</label>' +
            '<small class="admin-form-hint">Enable for merchants reporting packaging placed on market. Configure fields via ' + adminScreenLink('/admin/catalog/attributes') + ' and export below.</small>' +
            '<label>Default EPR scheme registration ID' + renderFieldScopeBadge(fieldScopes, 'legal.epr_scheme_registration_id') + '<input name="epr_scheme_registration_id" value="' + esc(valueOf(settings, 'legal.epr_scheme_registration_id', '')) + '" placeholder="e.g. DE-LUCID-12345"></label>' +
            '<label><input type="checkbox" name="gpsr_enabled" ' + (truthy(valueOf(settings, 'legal.gpsr_enabled', false)) ? 'checked' : '') + '> Show GPSR product safety disclosure on product pages' + renderFieldScopeBadge(fieldScopes, 'legal.gpsr_enabled') + '</label>' +
            '<small class="admin-form-hint">Enable for EU product safety (GPSR). Configure per-product fields via ' + adminScreenLink('/admin/catalog/attributes') + ' and the product form.</small>' +
            '<label>Default manufacturer name' + renderFieldScopeBadge(fieldScopes, 'legal.gpsr_manufacturer_name') + '<input name="gpsr_manufacturer_name" value="' + esc(valueOf(settings, 'legal.gpsr_manufacturer_name', '')) + '" placeholder="e.g. Demo Apparel GmbH"></label>' +
            '<label>Default manufacturer EU contact' + renderFieldScopeBadge(fieldScopes, 'legal.gpsr_manufacturer_contact') + '<input name="gpsr_manufacturer_contact" value="' + esc(valueOf(settings, 'legal.gpsr_manufacturer_contact', '')) + '" placeholder="e.g. safety@merchant.example"></label>' +
            '<label><input type="checkbox" name="oss_enabled" ' + (truthy(valueOf(settings, 'legal.oss_enabled', false)) ? 'checked' : '') + '> Enable OSS/IOSS tax export helpers' + renderFieldScopeBadge(fieldScopes, 'legal.oss_enabled') + '</label>' +
            '<small class="admin-form-hint">Export paid-order VAT breakdown by shipping destination country for OSS return filing (external accounting).</small>' +
            '<label>OSS report from<input type="date" name="oss_from"></label>' +
            '<label>OSS report to<input type="date" name="oss_to"></label>' +
            '<div class="admin-form-actions">' +
            '<button type="submit">Save Legal Settings</button>' +
            '<button type="button" id="oss-export-btn" class="secondary">Download OSS tax detail CSV</button>' +
            '<button type="button" id="oss-summary-export-btn" class="secondary">Download OSS tax summary CSV</button>' +
            '<button type="button" id="epr-export-btn" class="secondary">Download EPR packaging CSV</button>' +
            '</div>';
        document.getElementById('epr-export-btn').addEventListener('click', function () {
            downloadEprReport(activeStoreID);
        });
        document.getElementById('oss-export-btn').addEventListener('click', function () {
            downloadOssReport(form.elements.oss_from.value, form.elements.oss_to.value, false);
        });
        document.getElementById('oss-summary-export-btn').addEventListener('click', function () {
            downloadOssReport(form.elements.oss_from.value, form.elements.oss_to.value, true);
        });
        form.addEventListener('submit', function (e) {
            e.preventDefault();
            saveSettingsEntries('settings-legal-msg', {
                'legal.omnibus_enabled': !!form.elements.omnibus_enabled.checked,
                'legal.weee_enabled': !!form.elements.weee_enabled.checked,
                'legal.weee_producer_registration': form.elements.weee_producer_registration.value,
                'legal.epr_enabled': !!form.elements.epr_enabled.checked,
                'legal.epr_scheme_registration_id': form.elements.epr_scheme_registration_id.value,
                'legal.gpsr_enabled': !!form.elements.gpsr_enabled.checked,
                'legal.gpsr_manufacturer_name': form.elements.gpsr_manufacturer_name.value,
                'legal.gpsr_manufacturer_contact': form.elements.gpsr_manufacturer_contact.value,
                'legal.oss_enabled': !!form.elements.oss_enabled.checked
            });
        });
    }

    function saveSettingsEntries(messageID, entries) {
        api('/admin/config', {
            method: 'PUT',
            body: JSON.stringify({ entries: entries })
        }).then(function (body) {
            if (body && body.error) {
                setSettingsMessage(messageID, body.error.message || 'Failed to save settings.', true);
                return;
            }
            setSettingsMessage(messageID, 'Settings saved.', false);
        }).catch(function (err) {
            setSettingsMessage(messageID, extractErrorMessage(err, 'Failed to save settings.'), true);
        });
    }

    function setSettingsMessage(id, message, isError) {
        var el = document.getElementById(id);
        if (!el) {
            return;
        }
        ShopandaAdminFeedback.applySettingsMessage(el, message, isError);
    }

    function renderSelectOptions(values, selected) {
        var html = '';
        for (var i = 0; i < values.length; i++) {
            html += '<option value="' + esc(values[i]) + '"' + (String(values[i]) === String(selected) ? ' selected' : '') + '>' + esc(values[i]) + '</option>';
        }
        return html;
    }

    function valueOf(obj, key, fallback) {
        if (obj && obj[key] != null) {
            return obj[key];
        }
        return fallback;
    }

    function truthy(value) {
        return value === true || value === 'true' || value === 1 || value === '1';
    }

    function setupMediaManager(options) {
        var msg = document.getElementById(options.messageID);
        var grid = document.getElementById(options.gridID);
        var fileInput = document.getElementById(options.fileInputID);
        var dropzone = document.getElementById(options.dropzoneID);
        var progress = document.getElementById(options.progressID);

        function showMessage(text, isError) {
            msg.innerHTML = text ? '<p' + (isError ? ' role="alert"' : '') + '>' + esc(text) + '</p>' : '';
        }

        function loadAssets() {
            api("/admin/media?offset=0&limit=100").then(function (body) {
                var assets = normalizeAssets(body && body.data && body.data.assets ? body.data.assets : []);
                renderMediaAssets(grid, assets, options.onSelect, loadAssets, showMessage);
            }).catch(function () {
                grid.innerHTML = '<p role="alert">Failed to load media library.</p>';
            });
        }

        function handleFiles(files) {
            if (!files || files.length === 0) {
                return;
            }
            var queue = Array.prototype.slice.call(files);
            progress.style.display = "block";
            progress.value = 0;

            function next(index) {
                if (index >= queue.length) {
                    progress.style.display = "none";
                    progress.value = 0;
                    fileInput.value = "";
                    loadAssets();
                    showMessage(queue.length + ' file(s) uploaded.', false);
                    return;
                }
                var privateDownload = false;
                if (options.privateDownload) {
                    privateDownload = true;
                } else if (options.privateDownloadCheckboxID) {
                    var box = document.getElementById(options.privateDownloadCheckboxID);
                    privateDownload = !!(box && box.checked);
                }
                uploadAsset(queue[index], function (percent) {
                    progress.value = percent;
                }, { privateDownload: privateDownload }).then(function () {
                    next(index + 1);
                }).catch(function (err) {
                    progress.style.display = "none";
                    showMessage(extractErrorMessage(err, 'Upload failed.'), true);
                });
            }

            next(0);
        }

        fileInput.addEventListener("change", function () {
            handleFiles(fileInput.files);
        });

        dropzone.addEventListener("dragover", function (e) {
            e.preventDefault();
            dropzone.classList.add("is-dragover");
        });
        dropzone.addEventListener("dragleave", function () {
            dropzone.classList.remove("is-dragover");
        });
        dropzone.addEventListener("drop", function (e) {
            e.preventDefault();
            dropzone.classList.remove("is-dragover");
            handleFiles(e.dataTransfer.files);
        });

        loadAssets();
    }

    function renderMediaAssets(container, assets, onSelect, reload, showMessage) {
        if (!assets || assets.length === 0) {
            container.innerHTML = '<p>No media uploaded yet.</p>';
            return;
        }

        var html = '';
        for (var i = 0; i < assets.length; i++) {
            var asset = assets[i];
            var previewURL = asset.thumbnails.small || asset.thumbnails.medium || asset.url;
            html += '' +
                '<article class="media-card" data-asset-id="' + esc(asset.id) + '">' +
                '<div class="media-card-preview">' +
                (previewURL ? '<img src="' + esc(previewURL) + '" alt="' + esc(asset.filename || 'asset') + '">' : '<div class="media-card-fallback">No preview</div>') +
                '</div>' +
                '<div class="media-card-body">' +
                '<strong>' + esc(asset.filename || asset.id) + '</strong>' +
                '<small>' + esc(formatBytes(asset.size)) + '</small>' +
                '<div class="media-card-actions">' +
                '<button type="button" class="secondary media-preview-btn">Preview</button>' +
                '<button type="button" class="secondary media-copy-btn">Copy URL</button>' +
                (onSelect ? '<button type="button" class="media-select-btn">Select</button>' : '') +
                '<button type="button" class="admin-button-danger media-delete-btn">Delete</button>' +
                '</div>' +
                '</div>' +
                '</article>';
        }
        container.innerHTML = html;

        var cards = container.querySelectorAll(".media-card");
        for (var j = 0; j < cards.length; j++) {
            (function (card) {
                var assetID = card.getAttribute("data-asset-id");
                var asset = findAssetByID(assets, assetID);
                card.querySelector(".media-preview-btn").addEventListener("click", function () {
                    openAssetPreview(asset, onSelect);
                });
                card.querySelector(".media-copy-btn").addEventListener("click", function () {
                    copyText(asset.url);
                    showMessage('Copied URL for ' + (asset.filename || asset.id) + '.', false);
                });
                if (onSelect) {
                    card.querySelector(".media-select-btn").addEventListener("click", function () {
                        onSelect(asset);
                    });
                }
                card.querySelector(".media-delete-btn").addEventListener("click", function () {
                    confirmAdmin('Delete ' + (asset.filename || asset.id) + '?').then(function (confirmed) {
                        if (!confirmed) {
                            return;
                        }
                        api('/admin/media/' + encodeURIComponent(asset.id), { method: 'DELETE' }).then(function (body) {
                            if (body && body.error) {
                                showMessage(body.error.message || 'Delete failed.', true);
                                return;
                            }
                            showMessage('Deleted ' + (asset.filename || asset.id) + '.', false);
                            reload();
                        }).catch(function (err) {
                            showMessage(extractErrorMessage(err, 'Delete failed.'), true);
                        });
                    });
                });
            })(cards[j]);
        }
    }

    var MEDIA_PICKER_PAGE_SIZE = 24;

    function openMediaPicker(onSelect) {
        var paging = ShopandaMediaPickerPaging;
        var overlay = document.createElement("div");
        overlay.className = "media-modal-overlay";
        overlay.innerHTML = '' +
            '<div class="media-modal">' +
            '<header><h3>Select Image</h3><button type="button" id="close-media-modal" class="secondary">Close</button></header>' +
            '<div id="media-picker-upload"></div>' +
            '<div id="media-picker-search"></div>' +
            '<div id="media-picker-msg"></div>' +
            '<div id="media-picker-grid" class="media-grid"></div>' +
            '<div id="media-picker-pager"></div>' +
            '</div>';
        document.body.appendChild(overlay);

        function close() {
            document.body.removeChild(overlay);
        }

        document.getElementById("close-media-modal").addEventListener("click", close);
        overlay.addEventListener("click", function (e) {
            if (e.target === overlay) {
                close();
            }
        });

        var msg = document.getElementById("media-picker-msg");
        var grid = document.getElementById("media-picker-grid");
        var pager = document.getElementById("media-picker-pager");
        var searchBox = document.getElementById("media-picker-search");
        var state = { search: "", offset: 0 };

        function choose(asset) {
            onSelect(asset);
            close();
        }

        function showMessage(text, isError) {
            msg.innerHTML = text ? '<p' + (isError ? ' role="alert"' : '') + '>' + esc(text) + '</p>' : '';
        }

        mountMediaPickerUpload(document.getElementById("media-picker-upload"), msg, choose);

        searchBox.innerHTML = paging.searchHTML(state.search);
        var searchForm = searchBox.querySelector("[data-media-picker-search]");
        searchForm.addEventListener("submit", function (e) {
            e.preventDefault();
            state.search = searchForm.elements.q.value.trim();
            state.offset = 0;
            showMessage("", false);
            load();
        });

        function load() {
            pager.innerHTML = "";
            api(paging.listURL(state.search, state.offset, MEDIA_PICKER_PAGE_SIZE)).then(function (body) {
                if (body && body.error) {
                    grid.innerHTML = '<p role="alert">' + esc(body.error.message || 'Failed to load media library.') + '</p>';
                    return;
                }
                var page = paging.pageSlice(normalizeAssets(body && body.data && body.data.assets ? body.data.assets : []), MEDIA_PICKER_PAGE_SIZE);
                if (page.rows.length === 0 && state.offset > 0) {
                    state.offset = Math.max(0, state.offset - MEDIA_PICKER_PAGE_SIZE);
                    load();
                    return;
                }
                if (page.rows.length === 0) {
                    grid.innerHTML = '<p>' + esc(paging.emptyText(state.search)) + '</p>';
                } else {
                    renderMediaAssets(grid, page.rows, choose, load, showMessage);
                }
                pager.innerHTML = paging.pagerHTML(state.offset, MEDIA_PICKER_PAGE_SIZE, page.rows.length, page.hasNext);
                var buttons = pager.querySelectorAll("[data-media-picker-page]");
                for (var i = 0; i < buttons.length; i++) {
                    buttons[i].addEventListener("click", function () {
                        var step = this.getAttribute("data-media-picker-page") === "next" ? MEDIA_PICKER_PAGE_SIZE : -MEDIA_PICKER_PAGE_SIZE;
                        state.offset = Math.max(0, state.offset + step);
                        load();
                    });
                }
            }).catch(function () {
                grid.innerHTML = '<p role="alert">Failed to load media library.</p>';
            });
        }
        load();
    }

    // mountMediaPickerUpload adds "Upload new" to the media picker (PR-1974).
    // The uploaded file is selected right away, as if picked from the list.
    function mountMediaPickerUpload(host, msg, onUploaded) {
        if (!host || typeof ShopandaMediaPickerUpload === "undefined") {
            return;
        }
        host.innerHTML = ShopandaMediaPickerUpload.controlsHTML();
        ShopandaMediaPickerUpload.bind(
            document.getElementById("media-picker-upload-input"),
            document.getElementById("media-picker-upload-progress"),
            {
                upload: function (file, onProgress) {
                    return uploadAsset(file, onProgress);
                },
                normalize: normalizeAssets,
                onUploaded: onUploaded,
                showMessage: function (text, isError) {
                    msg.innerHTML = text ? '<p' + (isError ? ' role="alert"' : '') + '>' + esc(text) + '</p>' : '';
                },
                errorMessage: extractErrorMessage
            }
        );
    }

    function openAssetPreview(asset, onSelect) {
        var overlay = document.createElement("div");
        overlay.className = "media-modal-overlay";
        var previewURL = asset.thumbnails.medium || asset.thumbnails.small || asset.url;
        overlay.innerHTML = '' +
            '<div class="media-modal media-preview-modal">' +
            '<header><h3>' + esc(asset.filename || asset.id) + '</h3><button type="button" id="close-asset-preview" class="secondary">Close</button></header>' +
            '<div class="media-preview-body">' +
            (previewURL ? '<img src="' + esc(previewURL) + '" alt="' + esc(asset.filename || asset.id) + '">' : '<p>No preview available.</p>') +
            '<p><strong>URL:</strong> ' + esc(asset.url || '') + '</p>' +
            '<div class="media-card-actions">' +
            '<button type="button" id="copy-asset-url" class="secondary">Copy URL</button>' +
            (onSelect ? '<button type="button" id="select-preview-asset">Select</button>' : '') +
            '</div>' +
            '</div>' +
            '</div>';
        document.body.appendChild(overlay);

        function close() {
            document.body.removeChild(overlay);
        }

        document.getElementById("close-asset-preview").addEventListener("click", close);
        document.getElementById("copy-asset-url").addEventListener("click", function () {
            copyText(asset.url);
        });
        if (onSelect) {
            document.getElementById("select-preview-asset").addEventListener("click", function () {
                onSelect(asset);
                close();
            });
        }
        overlay.addEventListener("click", function (e) {
            if (e.target === overlay) {
                close();
            }
        });
    }

    function findAssetByID(assets, assetID) {
        for (var i = 0; i < assets.length; i++) {
            if (assets[i].id === assetID) {
                return assets[i];
            }
        }
        return null;
    }

    function copyText(text) {
        if (navigator.clipboard && navigator.clipboard.writeText) {
            navigator.clipboard.writeText(text || "");
        }
    }

    function formatBytes(size) {
        var value = Number(size || 0);
        if (value < 1024) {
            return value + ' B';
        }
        if (value < 1024 * 1024) {
            return (value / 1024).toFixed(1) + ' KB';
        }
        return (value / (1024 * 1024)).toFixed(1) + ' MB';
    }

    function extractErrorMessage(err, fallback) {
        if (err && err.error && err.error.message) {
            return err.error.message;
        }
        if (err && err.message) {
            return err.message;
        }
        return fallback;
    }

    function normalizeOrderInvoices(invoices) {
        if (!Array.isArray(invoices)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < invoices.length; i++) {
            var raw = invoices[i] || {};
            out.push({
                id: pick(raw, "id", "ID") || "",
                invoice_number: Number(pick(raw, "invoice_number", "InvoiceNumber")) || 0,
                order_id: pick(raw, "order_id", "OrderID") || "",
                created_at: pick(raw, "created_at", "CreatedAt")
            });
        }
        return out;
    }

    function downloadInvoicePdf(invoiceID, filename, onError) {
        var headers = buildHeaders({});
        fetch(API_BASE + "/admin/invoices/" + encodeURIComponent(invoiceID) + "/pdf", { headers: headers })
            .then(function (res) {
                if (res.status === 401) {
                    clearToken();
                    setLoginMessage("Your session expired. Sign in again to continue.");
                    navigateTo("/admin");
                    return Promise.reject(new Error("unauthorized"));
                }
                if (!res.ok) {
                    return res.json().then(function (body) {
                        throw body;
                    }).catch(function (err) {
                        if (err && err.error) {
                            throw err;
                        }
                        throw { error: { message: "Failed to download invoice PDF." } };
                    });
                }
                return res.blob();
            })
            .then(function (blob) {
                if (!blob) {
                    return;
                }
                var url = URL.createObjectURL(blob);
                var link = document.createElement("a");
                link.href = url;
                link.download = filename || "invoice.pdf";
                document.body.appendChild(link);
                link.click();
                link.remove();
                URL.revokeObjectURL(url);
            })
            .catch(function (err) {
                if (onError) {
                    onError(err);
                }
            });
    }

    function downloadGrantAdminUI() {
        return (typeof ShopandaDownloadGrantAdminUI !== "undefined") ? ShopandaDownloadGrantAdminUI : null;
    }

    function voucherUI() {
        return (typeof ShopandaVoucherAdminUI !== "undefined") ? ShopandaVoucherAdminUI : null;
    }

    function downloadVoucherPdf(path, filename, onError) {
        var headers = buildHeaders({});
        fetch(API_BASE + path, { headers: headers })
            .then(function (res) {
                if (res.status === 401) {
                    clearToken();
                    setLoginMessage("Your session expired. Sign in again to continue.");
                    navigateTo("/admin");
                    return Promise.reject(new Error("unauthorized"));
                }
                if (!res.ok) {
                    return res.json().then(function (body) {
                        throw body;
                    }).catch(function (err) {
                        if (err && err.error) {
                            throw err;
                        }
                        throw { error: { message: "Failed to download voucher PDF." } };
                    });
                }
                return res.blob();
            })
            .then(function (blob) {
                if (!blob) {
                    return;
                }
                var url = URL.createObjectURL(blob);
                var link = document.createElement("a");
                link.href = url;
                link.download = filename || "voucher.pdf";
                document.body.appendChild(link);
                link.click();
                link.remove();
                URL.revokeObjectURL(url);
            })
            .catch(function (err) {
                if (onError) {
                    onError(err);
                }
            });
    }

    function bindVoucherActions(host, reload) {
        if (!host) { return; }
        var canWrite = userHasPermission("vouchers.write");
        host.querySelectorAll("[data-download-voucher-pdf]").forEach(function (btn) {
            if (btn.getAttribute("data-bound")) { return; }
            btn.setAttribute("data-bound", "1");
            btn.addEventListener("click", function () {
                var id = btn.getAttribute("data-download-voucher-pdf") || "";
                if (!id) { return; }
                downloadVoucherPdf(
                    "/admin/vouchers/" + encodeURIComponent(id) + "/pdf",
                    "voucher-" + id + ".pdf",
                    function (err) {
                        window.alert((err && err.error && err.error.message) || "Failed to download voucher PDF.");
                    }
                );
            });
        });
        host.querySelectorAll("[data-download-order-vouchers-pdf]").forEach(function (btn) {
            if (btn.getAttribute("data-bound")) { return; }
            btn.setAttribute("data-bound", "1");
            btn.addEventListener("click", function () {
                var orderID = btn.getAttribute("data-download-order-vouchers-pdf") || "";
                if (!orderID) { return; }
                downloadVoucherPdf(
                    "/admin/orders/" + encodeURIComponent(orderID) + "/vouchers/pdf",
                    "vouchers-" + orderID + ".pdf",
                    function (err) {
                        window.alert((err && err.error && err.error.message) || "Failed to download voucher PDF.");
                    }
                );
            });
        });
        host.querySelectorAll("[data-reissue-order-vouchers]").forEach(function (btn) {
            if (btn.getAttribute("data-bound")) { return; }
            btn.setAttribute("data-bound", "1");
            btn.addEventListener("click", function () {
                if (!canWrite) { return; }
                var orderID = btn.getAttribute("data-reissue-order-vouchers") || "";
                if (!orderID || btn.disabled) { return; }
                btn.disabled = true;
                api("/admin/orders/" + encodeURIComponent(orderID) + "/vouchers/reissue", {
                    method: "POST",
                    body: "{}"
                }).then(function (body) {
                    btn.disabled = false;
                    if (body && body.error) {
                        window.alert(body.error.message || "Failed to reissue");
                        return;
                    }
                    if (reload) { reload(); }
                }).catch(function () {
                    btn.disabled = false;
                    window.alert("Failed to reissue");
                });
            });
        });
        host.querySelectorAll("[data-resend-order-vouchers-email]").forEach(function (btn) {
            if (btn.getAttribute("data-bound")) { return; }
            btn.setAttribute("data-bound", "1");
            btn.addEventListener("click", function () {
                if (!canWrite) { return; }
                var orderID = btn.getAttribute("data-resend-order-vouchers-email") || "";
                if (!orderID || btn.disabled) { return; }
                confirmAdmin("Resend the voucher pack email to the buyer?", { danger: false }).then(function (confirmed) {
                    if (!confirmed) {
                        return;
                    }
                    btn.disabled = true;
                    api("/admin/orders/" + encodeURIComponent(orderID) + "/vouchers/resend-email", {
                        method: "POST",
                        body: JSON.stringify({ force: true })
                    }).then(function (body) {
                        btn.disabled = false;
                        if (body && body.error) {
                            window.alert(body.error.message || "Failed to resend email");
                            return;
                        }
                        window.alert("Voucher email queued.");
                    }).catch(function () {
                        btn.disabled = false;
                        window.alert("Failed to resend email");
                    });
                });
            });
        });
        if (!canWrite) {
            return;
        }
        host.querySelectorAll("[data-redeem-voucher]").forEach(function (btn) {
            if (btn.getAttribute("data-bound")) { return; }
            btn.setAttribute("data-bound", "1");
            btn.addEventListener("click", function () {
                if (btn.disabled) { return; }
                var id = btn.getAttribute("data-redeem-voucher");
                var note = window.prompt("Note (optional):", "");
                if (note == null) { return; }
                btn.disabled = true;
                api("/admin/vouchers/" + encodeURIComponent(id) + "/redeem", {
                    method: "POST",
                    body: JSON.stringify({ note: String(note).trim() })
                }).then(function (body) {
                    btn.disabled = false;
                    if (body && body.error) {
                        window.alert(body.error.message || "Failed to redeem");
                        return;
                    }
                    if (reload) { reload(); }
                }).catch(function () {
                    btn.disabled = false;
                    window.alert("Failed to redeem");
                });
            });
        });
        host.querySelectorAll("[data-unredeem-voucher]").forEach(function (btn) {
            if (btn.getAttribute("data-bound")) { return; }
            btn.setAttribute("data-bound", "1");
            btn.addEventListener("click", function () {
                if (btn.disabled) { return; }
                var id = btn.getAttribute("data-unredeem-voucher");
                var note = window.prompt("Reason for unredeem:", "");
                if (note == null || !String(note).trim()) { return; }
                btn.disabled = true;
                api("/admin/vouchers/" + encodeURIComponent(id) + "/unredeem", {
                    method: "POST",
                    body: JSON.stringify({ note: String(note).trim() })
                }).then(function (body) {
                    btn.disabled = false;
                    if (body && body.error) {
                        window.alert(body.error.message || "Failed to unredeem");
                        return;
                    }
                    if (reload) { reload(); }
                }).catch(function () {
                    btn.disabled = false;
                    window.alert("Failed to unredeem");
                });
            });
        });
    }

    function mountOrderVouchersPanel(mountEl, orderID) {
        if (!mountEl) { return; }
        if (!userHasPermission("vouchers.read")) {
            mountEl.innerHTML = "";
            return;
        }
        var ui = voucherUI();
        var canWrite = userHasPermission("vouchers.write");
        mountEl.innerHTML = ui
            ? ui.panelHTML("Vouchers", { orderID: orderID, canWrite: canWrite })
            : "<section><h3>Vouchers</h3><p>UI unavailable</p></section>";
        var body = mountEl.querySelector("[data-vouchers-body]");
        var msg = mountEl.querySelector("[data-vouchers-msg]");
        function load() {
            api("/admin/orders/" + encodeURIComponent(orderID) + "/vouchers").then(function (res) {
                if (!body) { return; }
                if (res && res.error) {
                    body.innerHTML = "<p role=\"alert\">" + esc((res.error && res.error.message) || "Failed to load vouchers") + "</p>";
                    return;
                }
                var rows = (res && res.vouchers) || [];
                body.innerHTML = ui ? ui.vouchersTableHTML(rows, canWrite, { list: false }) : "";
                bindVoucherActions(mountEl, load);
            });
        }
        load();
        if (msg) { msg.innerHTML = ""; }
    }

    function renderVouchersGrid(container) {
        if (!userHasPermission("vouchers.read")) {
            container.innerHTML = "<h1>Vouchers</h1><p>Your account does not have voucher access.</p>";
            return;
        }
        var ui = voucherUI();
        var canWrite = userHasPermission("vouchers.write");
        container.innerHTML =
            '<h1>Vouchers</h1>' +
            '<form id="voucher-lookup-form" style="margin-bottom:1rem">' +
            '<label>Lookup code <input name="code" placeholder="XXXX-XXXX-XXXX" required></label> ' +
            '<button type="submit">Lookup</button></form>' +
            '<div id="voucher-lookup-result"></div>' +
            '<div id="voucher-grid-msg"></div>' +
            '<div id="voucher-grid-body">Loading…</div>';
        function loadList() {
            api("/admin/vouchers?limit=50").then(function (res) {
                var body = document.getElementById("voucher-grid-body");
                if (!body) { return; }
                if (res && res.error) {
                    body.innerHTML = "<p role=\"alert\">" + esc((res.error && res.error.message) || "Failed") + "</p>";
                    return;
                }
                body.innerHTML = ui ? ui.vouchersTableHTML((res && res.vouchers) || [], canWrite) : "";
                bindVoucherActions(container, loadList);
            });
        }
        loadList();
        var form = document.getElementById("voucher-lookup-form");
        if (form) {
            form.addEventListener("submit", function (e) {
                e.preventDefault();
                var code = form.elements.code.value;
                api("/admin/vouchers/lookup?code=" + encodeURIComponent(code)).then(function (res) {
                    var box = document.getElementById("voucher-lookup-result");
                    if (!box) { return; }
                    if (res && res.error) {
                        box.innerHTML = "<p role=\"alert\">" + esc((res.error && res.error.message) || "Not found") + "</p>";
                        return;
                    }
                    box.innerHTML = ui ? ui.vouchersTableHTML([res], canWrite) : "";
                    bindVoucherActions(box, function () {
                        form.dispatchEvent(new Event("submit", { cancelable: true }));
                    });
                });
            });
        }
    }

    function refreshVouchersNavVisibility() {
        var visible = userHasPermission("vouchers.read");
        var link = document.querySelector('.admin-sidebar a[href="/admin/marketing/vouchers"]');
        if (link && link.parentElement) {
            link.parentElement.style.display = visible ? "" : "none";
        }
    }

    function bindDownloadGrantActions(host, reload) {
        var canWrite = userHasPermission("downloads.write");
        if (!canWrite || !host) {
            return;
        }
        host.querySelectorAll("[data-revoke-grant]").forEach(function (btn) {
            if (btn.getAttribute("data-bound")) { return; }
            btn.setAttribute("data-bound", "1");
            btn.addEventListener("click", function () {
                var id = btn.getAttribute("data-revoke-grant") || "";
                var reason = window.prompt("Reason for revoke:", "");
                if (!id || reason == null || !String(reason).trim()) { return; }
                api("/admin/download-grants/" + encodeURIComponent(id) + "/revoke", {
                    method: "POST",
                    body: JSON.stringify({ reason: String(reason).trim() })
                }).then(function (body) {
                    if (body && body.error) {
                        window.alert(body.error.message || "Failed to revoke");
                        return;
                    }
                    reload();
                }).catch(function () {
                    window.alert("Failed to revoke");
                });
            });
        });
        host.querySelectorAll("[data-reissue-grant]").forEach(function (btn) {
            if (btn.getAttribute("data-bound")) { return; }
            btn.setAttribute("data-bound", "1");
            btn.addEventListener("click", function () {
                var id = btn.getAttribute("data-reissue-grant") || "";
                var daysRaw = window.prompt("Extend by how many days?", "30");
                if (!id || daysRaw == null) { return; }
                var days = parseInt(String(daysRaw).trim(), 10);
                if (!(days >= 1)) {
                    window.alert("expiry_days must be at least 1");
                    return;
                }
                var reason = window.prompt("Reason for re-issue:", "");
                if (reason == null || !String(reason).trim()) { return; }
                api("/admin/download-grants/" + encodeURIComponent(id) + "/reissue", {
                    method: "POST",
                    body: JSON.stringify({
                        expiry_days: days,
                        reset_count: true,
                        reason: String(reason).trim()
                    })
                }).then(function (body) {
                    if (body && body.error) {
                        window.alert(body.error.message || "Failed to re-issue");
                        return;
                    }
                    reload();
                }).catch(function () {
                    window.alert("Failed to re-issue");
                });
            });
        });
    }

    function mountOrderDownloadGrantsPanel(mountEl, orderID) {
        if (!mountEl) { return; }
        var ui = downloadGrantAdminUI();
        if (!userHasPermission("downloads.read")) {
            mountEl.innerHTML = "";
            return;
        }
        if (!ui) {
            mountEl.innerHTML = '<section style="margin-top:2rem"><h3>Download grants</h3><p role="alert">Download grant UI failed to load.</p></section>';
            return;
        }
        mountEl.innerHTML = ui.panelHTML("Download grants");
        var body = mountEl.querySelector("[data-download-grants-body]");
        var msg = mountEl.querySelector("[data-download-grants-msg]");
        function load() {
            api("/admin/orders/" + encodeURIComponent(orderID) + "/download-grants").then(function (res) {
                if (res && res.error) {
                    body.innerHTML = '<p role="alert">' + esc((res.error && res.error.message) || "Failed to load grants.") + "</p>";
                    return;
                }
                var grants = (res && res.data && res.data.grants) || [];
                body.innerHTML = ui.grantsTableHTML(grants, userHasPermission("downloads.write"));
                bindDownloadGrantActions(body, load);
                if (msg) { msg.innerHTML = ""; }
            }).catch(function () {
                body.innerHTML = '<p role="alert">Failed to load grants.</p>';
            });
        }
        load();
    }

    function mountCustomerDownloadGrantsPanel(mountEl, customerID) {
        if (!mountEl) { return; }
        var ui = downloadGrantAdminUI();
        if (!userHasPermission("downloads.read")) {
            mountEl.innerHTML = "";
            return;
        }
        if (!ui) {
            mountEl.innerHTML = '<section style="margin-top:2rem"><h3>Download grants</h3><p role="alert">Download grant UI failed to load.</p></section>';
            return;
        }
        mountEl.innerHTML = ui.panelHTML("Download grants");
        var body = mountEl.querySelector("[data-download-grants-body]");
        function load() {
            api("/admin/download-grants?customer_id=" + encodeURIComponent(customerID)).then(function (res) {
                if (res && res.error) {
                    body.innerHTML = '<p role="alert">' + esc((res.error && res.error.message) || "Failed to load grants.") + "</p>";
                    return;
                }
                var grants = (res && res.data && res.data.grants) || [];
                body.innerHTML = ui.grantsTableHTML(grants, userHasPermission("downloads.write"));
                bindDownloadGrantActions(body, load);
            }).catch(function () {
                body.innerHTML = '<p role="alert">Failed to load grants.</p>';
            });
        }
        load();
    }

    function mountOrderInvoicesPanel(mountEl, orderID) {
        if (!mountEl) {
            return;
        }
        mountEl.innerHTML = "<p>Loading invoices…</p>";

        api("/admin/orders/" + encodeURIComponent(orderID) + "/invoices").then(function (body) {
            if (body && body.error && body.error.code === "forbidden") {
                mountEl.innerHTML = '<p role="alert">Your account does not have invoice access.</p>';
                return;
            }
            if (body && body.error) {
                mountEl.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Failed to load invoices.")) + "</p>";
                return;
            }

            var invoices = normalizeOrderInvoices(body && body.data && body.data.invoices);
            if (invoices.length === 0) {
                mountEl.innerHTML = '<p class="settings-scope-note">No invoice has been issued for this order yet.</p>';
                return;
            }

            var html = '<table class="admin-table"><thead><tr><th>Invoice #</th><th>Created</th><th>Action</th></tr></thead><tbody>';
            for (var i = 0; i < invoices.length; i++) {
                var inv = invoices[i];
                var filename = "invoice-" + String(inv.invoice_number || inv.id || "download") + ".pdf";
                html += "<tr>" +
                    "<td>" + esc(String(inv.invoice_number || inv.id || "")) + "</td>" +
                    "<td>" + esc(formatDate(inv.created_at)) + "</td>" +
                    '<td><button type="button" class="order-invoice-download-btn" data-invoice-id="' + esc(inv.id || "") + '" data-filename="' + esc(filename) + '">Download PDF</button></td>' +
                    "</tr>";
            }
            html += "</tbody></table><div id=\"order-invoices-msg\"></div>";
            mountEl.innerHTML = html;

            var msg = document.getElementById("order-invoices-msg");
            var buttons = mountEl.querySelectorAll(".order-invoice-download-btn");
            for (var b = 0; b < buttons.length; b++) {
                buttons[b].onclick = function () {
                    var invoiceID = this.getAttribute("data-invoice-id");
                    var file = this.getAttribute("data-filename");
                    if (!invoiceID) {
                        return;
                    }
                    downloadInvoicePdf(invoiceID, file, function (err) {
                        if (err && err.error && err.error.code === "forbidden") {
                            msg.innerHTML = '<p role="alert">Your account does not have invoice access.</p>';
                            return;
                        }
                        msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to download invoice PDF.")) + "</p>";
                    });
                };
            }
        }).catch(function (err) {
            mountEl.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load invoices.")) + "</p>";
        });
    }

    function findPaymentForOrder(orderID) {
        return api("/admin/payments?order_id=" + encodeURIComponent(orderID)).then(function (body) {
            if (body && body.error) {
                return { error: body };
            }
            var payments = normalizePayments(body && body.data && body.data.payments);
            for (var i = 0; i < payments.length; i++) {
                if (payments[i].order_id === orderID) {
                    return { payment: payments[i] };
                }
            }
            return { payment: null };
        });
    }

    // PR-2103: a pending plugin payment (method loaded, renamed or removed) can be
    // marked paid or failed by hand.
    function renderOrderSettleForm(payment) {
        if (!payment || payment.settle_by_hand !== true || !userHasPermission("orders.write")) {
            return "";
        }
        return '<div id="order-settle"><h4>Settle by hand</h4>' +
            '<p class="settings-scope-note">This payment uses the plugin method <strong>' + esc(payment.method || "") + '</strong> and is still pending. ' +
            'Mark it paid when the provider or your bank confirms the money (enter its transaction id). ' +
            'Mark it failed when the money will not arrive: the order fails and its stock, coupon use and store credit go back.</p>' +
            '<label>Reference <input id="order-settle-reference" maxlength="128" autocomplete="off"></label> ' +
            '<button type="button" id="order-mark-paid-btn">Mark payment paid</button>' +
            '<label>Reason (optional) <input id="order-settle-reason" maxlength="500" autocomplete="off"></label> ' +
            '<button type="button" id="order-mark-failed-btn">Mark payment failed</button>' +
            '<div id="order-settle-msg"></div></div>';
    }

    function bindOrderSettleForm(payment, onDone) {
        var paidBtn = document.getElementById("order-mark-paid-btn");
        var failedBtn = document.getElementById("order-mark-failed-btn");
        var msg = document.getElementById("order-settle-msg");
        if (!paidBtn || !failedBtn || !msg || !payment) {
            return;
        }
        function send(action, body, buttons) {
            buttons.forEach(function (b) { b.disabled = true; });
            msg.innerHTML = "<p>Saving…</p>";
            api("/admin/payments/" + encodeURIComponent(payment.id) + "/" + action, {
                method: "POST",
                body: JSON.stringify(body)
            }).then(function (res) {
                if (res && res.error) {
                    msg.innerHTML = '<p role="alert">' + esc(res.error.message || "Failed to update the payment.") + "</p>";
                    buttons.forEach(function (b) { b.disabled = false; });
                    return;
                }
                onDone();
            }).catch(function (err) {
                msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to update the payment.")) + "</p>";
                buttons.forEach(function (b) { b.disabled = false; });
            });
        }
        paidBtn.onclick = function () {
            var reference = String(document.getElementById("order-settle-reference").value || "").trim();
            if (!reference) {
                msg.innerHTML = '<p role="alert">Enter the reference of the payment (provider or bank transaction id).</p>';
                return;
            }
            confirmAdmin("Mark this payment paid with reference " + reference + "? The order becomes paid.").then(function (ok) {
                if (ok) {
                    send("mark-paid", { reference: reference }, [paidBtn, failedBtn]);
                }
            });
        };
        failedBtn.onclick = function () {
            var reason = String(document.getElementById("order-settle-reason").value || "").trim();
            confirmAdmin("Mark this payment failed? The order fails and its stock, coupon use and store credit go back.").then(function (ok) {
                if (ok) {
                    send("mark-failed", { reason: reason }, [paidBtn, failedBtn]);
                }
            });
        };
    }

    function probeRefundRoute(orderID) {
        var headers = buildHeaders({ "Content-Type": "application/json" });
        return fetch(API_BASE + "/admin/orders/" + encodeURIComponent(orderID) + "/refund", {
            method: "POST",
            headers: headers,
            body: "{}"
        }).then(function (res) {
            if (res.status === 404) {
                return false;
            }
            return true;
        }).catch(function () {
            return false;
        });
    }

    function evaluateOrderRefundEligibility(order, payment, refundRouteAvailable) {
        if (!order || order.status !== "paid") {
            return {
                eligible: false,
                reason: "Refunds are only available for paid orders."
            };
        }
        if (!payment) {
            return {
                eligible: false,
                reason: "No payment record found for this order."
            };
        }
        if (payment.status === "refunded") {
            return {
                eligible: false,
                reason: "This payment has already been refunded."
            };
        }
        if (payment.method !== "stripe") {
            return {
                eligible: false,
                reason: "Online refunds are only supported for Stripe payments. Record manual refunds in your payment provider."
            };
        }
        if (payment.status !== "completed") {
            return {
                eligible: false,
                reason: "Payment is not in a refundable state (status: " + (payment.status || "unknown") + ")."
            };
        }
        if (!payment.provider_ref) {
            return {
                eligible: false,
                reason: "Payment has no provider reference, so an online refund cannot be issued."
            };
        }
        if (!refundRouteAvailable) {
            return {
                eligible: false,
                reason: "Refund API is not available. Stripe must be installed and keyed in the server environment; ask your technical operator."
            };
        }
        if (!userHasPermission("orders.write")) {
            return {
                eligible: false,
                reason: "Your account does not have permission to issue refunds."
            };
        }
        return { eligible: true, payment: payment };
    }

    function mountOrderRefundPanel(mountEl, order) {
        if (!mountEl || !order || !order.id) {
            return;
        }
        mountEl.innerHTML = "<p>Loading payment…</p>";

        findPaymentForOrder(order.id).then(function (result) {
            if (result.error) {
                if (result.error.error && result.error.error.code === "forbidden") {
                    mountEl.innerHTML = '<p role="alert">Your account does not have orders access.</p>';
                    return;
                }
                mountEl.innerHTML = '<p role="alert">' + esc(extractErrorMessage(result.error, "Failed to load payment details.")) + "</p>";
                return;
            }

            var payment = result.payment;
            var paymentSummary = payment
                ? "<p><strong>Method:</strong> " + esc(payment.method || "—") +
                  " · <strong>Status:</strong> " + esc(payment.status || "—") +
                  " · <strong>Amount:</strong> " + esc(formatMoney(Number(payment.amount || 0), payment.currency || order.currency)) + "</p>"
                : "<p class=\"settings-scope-note\">No payment record found in the transaction ledger.</p>";

            return probeRefundRoute(order.id).then(function (refundRouteAvailable) {
                var eligibility = evaluateOrderRefundEligibility(order, payment, refundRouteAvailable);
                var html = '<div id="order-refund-msg"></div>' + paymentSummary + renderOrderSettleForm(payment);

                if (eligibility.eligible && payment) {
                    var refundLabel = formatMoney(Number(payment.amount || 0), payment.currency || order.currency);
                    html += '<p class="settings-scope-note">Only full refunds are supported. The refund amount must match the captured Stripe payment (' + esc(refundLabel) + ").</p>" +
                        (Number(order.store_credit_applied || 0) > 0
                            ? '<p class="settings-scope-note">Store credit used on this order goes back to the customer\'s balance (less what refunded returns already gave back).</p>'
                            : "") +
                        '<button type="button" id="order-refund-btn">Issue full refund</button>';
                } else if (eligibility.reason) {
                    html += '<p class="settings-scope-note">' + esc(eligibility.reason) + "</p>";
                }

                mountEl.innerHTML = html;
                bindOrderSettleForm(payment, handleRoute);

                var refundBtn = document.getElementById("order-refund-btn");
                var refundMsg = document.getElementById("order-refund-msg");
                if (!refundBtn || !payment) {
                    return;
                }

                refundBtn.onclick = function () {
                    var amount = Number(payment.amount || 0);
                    var confirmLabel = formatMoney(amount, payment.currency || order.currency);
                    confirmAdmin("Issue a full refund of " + confirmLabel + " to the customer's payment method? This action cannot be undone from admin.").then(function (confirmed) {
                        if (!confirmed) {
                            return;
                        }

                        refundBtn.disabled = true;
                        refundMsg.innerHTML = "<p>Issuing refund…</p>";

                        api("/admin/orders/" + encodeURIComponent(order.id) + "/refund", {
                            method: "POST",
                            body: JSON.stringify({ amount: amount })
                        }).then(function (body) {
                            if (body && body.error) {
                                if (body.error.code === "forbidden") {
                                    refundMsg.innerHTML = '<p role="alert">Your account does not have permission to issue refunds.</p>';
                                } else {
                                    refundMsg.innerHTML = '<p role="alert">' + esc(body.error.message || "Refund failed.") + "</p>";
                                }
                                refundBtn.disabled = false;
                                return;
                            }
                            refundMsg.innerHTML = "<p>Refund issued successfully.</p>";
                            mountOrderRefundPanel(mountEl, order);
                        }).catch(function (err) {
                            if (err && err.error && err.error.code === "forbidden") {
                                refundMsg.innerHTML = '<p role="alert">Your account does not have permission to issue refunds.</p>';
                            } else {
                                refundMsg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Refund failed.")) + "</p>";
                            }
                            refundBtn.disabled = false;
                        });
                    });
                };
            });
        }).catch(function (err) {
            mountEl.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load payment details.")) + "</p>";
        });
    }

    function renderOrderDetail(container, orderID) {
        container.innerHTML =
            '<p class="admin-back"><a href="/admin/orders" data-link>Back to orders</a></p>' +
            '<h2 id="order-detail-title">Order Detail</h2>' +
            '<div id="order-detail-msg"></div>' +
            '<div id="order-detail-body">Loading…</div>';

        var msg = document.getElementById("order-detail-msg");
        var bodyBox = document.getElementById("order-detail-body");

        function load() {
            api("/admin/orders/" + encodeURIComponent(orderID)).then(function (res) {
                var order = normalizeOrder(res && res.data && res.data.order);
                if (!order) {
                    bodyBox.innerHTML = '<p role="alert">Order not found.</p>';
                    return;
                }

                var next = getNextOrderStatuses(order.status);
                var statusForm = '<p class="admin-muted">No further status transitions available.</p>';
                if (next.length > 0) {
                    statusForm = '<form id="order-status-form">' +
                        '<label>Change Status<select name="status">';
                    for (var i = 0; i < next.length; i++) {
                        statusForm += '<option value="' + esc(next[i]) + '">' + esc(next[i]) + '</option>';
                    }
                    statusForm += '</select></label><div class="admin-form-actions"><button type="submit">Update</button></div></form>';
                }

                var items = order.items || [];
                var hasExtensions = items.some(function (item) { return item && item.extensions && item.extensions.length > 0; });
                var itemColumns = hasExtensions ? 7 : 6;
                var itemsHtml = '<table class="admin-table"><thead><tr><th scope="col">Product</th><th scope="col">SKU</th><th scope="col" class="num">Qty</th><th scope="col" class="num">Price</th><th scope="col" class="num">Discount</th><th scope="col" class="num">Line Total</th>' +
                    (hasExtensions ? '<th scope="col">Extensions</th>' : '') + '</tr></thead><tbody>';
                if (items.length === 0) {
                    itemsHtml += emptyStateCell(itemColumns, "No items.");
                } else {
                    for (var j = 0; j < items.length; j++) {
                        var it = items[j];
                        var qty = Number(it.quantity || 0);
                        var unit = Number(it.unit_price || 0);
                        var lineDiscount = Number(it.discount_amount || 0);
                        var extList = it.extensions || [];
                        var extHtml = "—";
                        if (extList.length > 0) {
                            extHtml = '<ul class="order-item-extensions">';
                            for (var k = 0; k < extList.length; k++) {
                                var ext = extList[k] || {};
                                var extLabel = ext.label || ext.field_code || "Extension";
                                extHtml += '<li><strong>' + esc(extLabel) + ':</strong> ' + esc(String(ext.value != null ? ext.value : "")) + '</li>';
                            }
                            extHtml += "</ul>";
                        }
                        itemsHtml += '<tr>' +
                            '<td>' + esc(it.name || '') + orderLineBackorderNote(it) + '</td>' +
                            '<td>' + esc(it.sku || '') + '</td>' +
                            '<td class="num">' + esc(String(qty)) + '</td>' +
                            '<td class="num">' + formatMoney(unit, it.currency || order.currency) + '</td>' +
                            '<td class="num">' + (lineDiscount > 0 ? '-' + formatMoney(lineDiscount, it.currency || order.currency) : '—') + '</td>' +
                            '<td class="num">' + formatMoney(unit * qty - lineDiscount, it.currency || order.currency) + '</td>' +
                            (hasExtensions ? '<td>' + extHtml + '</td>' : '') +
                            '</tr>';
                    }
                }
                itemsHtml += '</tbody></table>';

                function totalRow(label, value, cls) {
                    return '<dt' + (cls ? ' class="' + cls + '"' : '') + '>' + label + '</dt>' +
                        '<dd' + (cls ? ' class="' + cls + '"' : '') + '>' + value + '</dd>';
                }
                // PR-1913g: a tax-inclusive order shows the shelf amounts
                // (goods and shipping with VAT) and the VAT inside the total.
                var taxIncluded = !!order.tax_included;
                var shownSubtotal = orderSubtotal(order);
                var shownShipping = Number(order.shipping_amount || 0);
                if (taxIncluded) {
                    shownSubtotal = 0;
                    for (var si = 0; si < items.length; si++) {
                        shownSubtotal += Number(items[si].unit_price || 0) * Number(items[si].quantity || 0);
                    }
                    shownShipping += Number(order.shipping_tax_amount || 0);
                }
                var totalsHtml = '<dl class="order-totals">' +
                    totalRow('Subtotal', formatMoney(shownSubtotal, order.currency)) +
                    (Number(order.discount_amount || 0) > 0
                        ? totalRow('Discount', '-' + formatMoney(Number(order.discount_amount), order.currency))
                        : '') +
                    totalRow('Shipping', formatMoney(shownShipping, order.currency)) +
                    (Number(order.fee_amount || 0) > 0
                        ? totalRow('Fees', formatMoney(Number(order.fee_amount), order.currency))
                        : '') +
                    totalRow(taxIncluded ? 'Including VAT' : 'Tax', formatMoney(Number(order.tax_amount || 0), order.currency)) +
                    totalRow('Total', formatMoney(orderGrandTotal(order), order.currency), 'order-total') +
                    (Number(order.store_credit_applied || 0) > 0
                        ? totalRow('Store credit', formatMoney(Number(order.store_credit_applied), order.currency)) +
                          totalRow('Charged', formatMoney(Number(order.payable_amount || 0), order.currency))
                        : '') +
                    '</dl>';

                var title = document.getElementById("order-detail-title");
                if (title) title.textContent = "Order " + shortRef(order.id);

                // Two columns from 1024px (PR-1319): items, totals, payment, and
                // invoices on the left; the order record and shipping on the right.
                bodyBox.innerHTML =
                    '<div class="order-detail">' +
                    '<div class="order-detail-main">' +
                    '<section class="admin-panel"><h3>Items</h3>' + itemsHtml + totalsHtml + '</section>' +
                    '<section class="admin-panel"><h3>Payment & Refund</h3><div id="order-refund-panel"></div></section>' +
                    '<section class="admin-panel"><h3>Invoices</h3><div id="order-invoices-panel"></div></section>' +
                    '<div id="order-download-grants-panel"></div>' +
                    '<div id="order-vouchers-panel"></div>' +
                    '</div>' +
                    '<div class="order-detail-side">' +
                    '<section class="admin-panel"><h3>Order</h3>' +
                    '<dl class="admin-dl">' +
                    '<dt>Status</dt><dd>' + statusBadge(order.status) + '</dd>' +
                    '<dt>Placed</dt><dd>' + esc(formatDateTime(order.created_at)) + '</dd>' +
                    '<dt>Customer</dt><dd>' + (order.customer_id
                        ? '<a href="/admin/customers/' + esc(encodeURIComponent(order.customer_id)) + '" data-link><code class="admin-ref" title="' + esc(order.customer_id) + '">' + esc(shortRef(order.customer_id)) + '</code></a>'
                        : '<span class="admin-muted">Guest</span>') + '</dd>' +
                    '<dt>ID</dt><dd><code class="admin-ref">' + esc(order.id) + '</code></dd>' +
                    '</dl>' +
                    statusForm +
                    '</section>' +
                    '<section class="admin-panel"><h3>Shipping</h3><div id="order-shipment-panel">Loading shipment…</div></section>' +
                    '</div>' +
                    '</div>';

                mountOrderShipmentPanel(document.getElementById("order-shipment-panel"), order.id, msg);
                mountOrderRefundPanel(document.getElementById("order-refund-panel"), order);
                mountOrderInvoicesPanel(document.getElementById("order-invoices-panel"), order.id);
                mountOrderDownloadGrantsPanel(document.getElementById("order-download-grants-panel"), order.id);
                mountOrderVouchersPanel(document.getElementById("order-vouchers-panel"), order.id);

                var form = document.getElementById("order-status-form");
                if (form) {
                    form.addEventListener("submit", function (e) {
                        e.preventDefault();
                        var nextStatus = form.elements.status.value;
                        api("/admin/orders/" + encodeURIComponent(order.id), {
                            method: "PUT",
                            body: JSON.stringify({ status: nextStatus })
                        }).then(function (updateResp) {
                            if (updateResp && updateResp.error) {
                                msg.innerHTML = '<p role="alert">' + esc(updateResp.error.message || "Failed to update status") + '</p>';
                                return;
                            }
                            msg.innerHTML = '<p>Status updated.</p>';
                            load();
                        }).catch(function () {
                            msg.innerHTML = '<p role="alert">Failed to update status.</p>';
                        });
                    });
                }
            }).catch(function () {
                bodyBox.innerHTML = '<p role="alert">Failed to load order.</p>';
            });
        }

        load();
    }

    function getNextOrderStatuses(current) {
        if (current === "pending") {
            return ["confirmed", "failed", "cancelled"];
        }
        if (current === "confirmed") {
            return ["paid", "cancelled"];
        }
        return [];
    }

    function mountOrderShipmentPanel(mountEl, orderID, msgEl) {
        if (!mountEl) {
            return;
        }
        function renderShipment(sh) {
            if (!sh) {
                mountEl.innerHTML = "<p>No shipment for this order (digital or not created).</p>";
                return;
            }
            var html = '<dl class="admin-dl">' +
                "<dt>Status</dt><dd>" + statusBadge(sh.status || "") + "</dd>" +
                "<dt>Method</dt><dd>" + esc(sh.method || "") + "</dd>";
            if (sh.tracking_number) {
                html += "<dt>Tracking</dt><dd>" + esc(sh.tracking_number) + "</dd>";
            }
            if (sh.provider_ref) {
                html += "<dt>Provider ref</dt><dd>" + esc(sh.provider_ref) + "</dd>";
            }
            html += "</dl>";
            if (sh.status === "pending") {
                html += '<form id="order-shipment-ship-form">' +
                    '<label>Tracking number <input name="tracking_number" required autocomplete="off"></label> ' +
                    '<label>Provider ref <input name="provider_ref" autocomplete="off"></label> ' +
                    '<div class="admin-form-actions"><button type="submit">Mark shipped</button></div></form>' +
                    '<p class="admin-form-hint">Cancel is permanent for this order (no re-ship without database repair).</p>' +
                    '<form id="order-shipment-cancel-form">' +
                    '<div class="admin-form-actions"><button type="submit" class="admin-button-danger">Cancel shipment</button></div></form>';
            } else if (sh.status === "shipped") {
                html += '<form id="order-shipment-deliver-form">' +
                    '<div class="admin-form-actions"><button type="submit">Mark delivered</button></div></form>';
            } else if (sh.status === "cancelled") {
                html += "<p>Shipment cancelled — cannot re-ship this order.</p>";
            }
            mountEl.innerHTML = html;

            function putStatus(body, submitBtn) {
                if (submitBtn) {
                    submitBtn.disabled = true;
                }
                return api("/admin/orders/" + encodeURIComponent(orderID) + "/shipment", {
                    method: "PUT",
                    body: JSON.stringify(body)
                }).then(function (resp) {
                    if (resp && resp.error) {
                        if (submitBtn) {
                            submitBtn.disabled = false;
                        }
                        if (msgEl) {
                            msgEl.innerHTML = '<p role="alert">' + esc(resp.error.message || "Failed to update shipment") + "</p>";
                        }
                        return;
                    }
                    if (msgEl) {
                        msgEl.innerHTML = "<p>Shipment updated.</p>";
                    }
                    loadShipment();
                }).catch(function () {
                    if (submitBtn) {
                        submitBtn.disabled = false;
                    }
                    if (msgEl) {
                        msgEl.innerHTML = '<p role="alert">Failed to update shipment.</p>';
                    }
                });
            }

            var shipForm = document.getElementById("order-shipment-ship-form");
            if (shipForm) {
                shipForm.addEventListener("submit", function (e) {
                    e.preventDefault();
                    putStatus({
                        status: "shipped",
                        tracking_number: shipForm.elements.tracking_number.value,
                        provider_ref: shipForm.elements.provider_ref.value
                    }, shipForm.querySelector('button[type="submit"]'));
                });
            }
            var deliverForm = document.getElementById("order-shipment-deliver-form");
            if (deliverForm) {
                deliverForm.addEventListener("submit", function (e) {
                    e.preventDefault();
                    putStatus({ status: "delivered" }, deliverForm.querySelector('button[type="submit"]'));
                });
            }
            var cancelForm = document.getElementById("order-shipment-cancel-form");
            if (cancelForm) {
                cancelForm.addEventListener("submit", function (e) {
                    e.preventDefault();
                    confirmAdmin("Cancel this shipment permanently? You cannot mark it shipped again for this order.").then(function (confirmed) {
                        if (!confirmed) {
                            return;
                        }
                        putStatus({ status: "cancelled" }, cancelForm.querySelector('button[type="submit"]'));
                    });
                });
            }
        }

        function loadShipment() {
            api("/admin/orders/" + encodeURIComponent(orderID) + "/shipment").then(function (res) {
                if (res && res.error) {
                    if (res.error.code === "not_found") {
                        renderShipment(null);
                        return;
                    }
                    mountEl.innerHTML = '<p role="alert">' + esc((res.error && res.error.message) || "Failed to load shipment.") + "</p>";
                    return;
                }
                renderShipment(res && res.data && res.data.shipment);
            }).catch(function () {
                mountEl.innerHTML = '<p role="alert">Failed to load shipment.</p>';
            });
        }

        loadShipment();
    }

    function derivePaymentStatus(orderStatus) {
        if (orderStatus === "paid") {
            return "paid";
        }
        if (orderStatus === "failed") {
            return "failed";
        }
        if (orderStatus === "cancelled") {
            return "cancelled";
        }
        return "pending";
    }

    function adminAlertHTML(message, tone) {
        return ShopandaAdminFeedback.adminAlertHTML(message, tone);
    }

    function adminSkeletonRows(cols, count) {
        var html = "";
        var n = count || 3;
        for (var i = 0; i < n; i++) {
            html += '<tr class="admin-skeleton"><td colspan="' + cols + '"><span></span></td></tr>';
        }
        return html;
    }

    function confirmAdmin(message, options) {
        return ShopandaAdminFeedback.confirmAdmin(message, options);
    }

    function showAdminToast(message, tone) {
        ShopandaAdminFeedback.showAdminToast(message, tone);
    }

    function setStat(id, value) {
        var el = document.getElementById(id);
        if (el) el.querySelector("p").textContent = value;
    }

    // shortRef shows a record id as its first UUID block, e.g. "#aa2e03ee" (PR-1318).
    function shortRef(id) {
        var raw = id == null ? "" : String(id);
        if (!raw) return "";
        return "#" + raw.split("-")[0].slice(0, 8);
    }

    // refCell renders a short id cell; the full id stays in the title.
    function refCell(id, href) {
        var raw = id == null ? "" : String(id);
        if (!raw) return "<td></td>";
        var ref = '<code class="admin-ref">' + esc(shortRef(raw)) + "</code>";
        return '<td title="' + esc(raw) + '">' +
            (href ? '<a href="' + esc(href) + '" data-link>' + ref + "</a>" : ref) + "</td>";
    }

    // customerCell links a registered customer and marks a guest order.
    function customerCell(customerID) {
        if (!customerID) return '<td class="admin-muted">Guest</td>';
        return refCell(customerID, "/admin/customers/" + encodeURIComponent(customerID));
    }

    // formatDateTime shows a timestamp as a local date and time (order detail).
    function formatDateTime(value) {
        if (!value) return "";
        var d = new Date(value);
        if (isNaN(d.getTime())) return String(value);
        return d.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
    }

    // formatDate shows a timestamp as a short local date ("5 Dec 2026").
    function formatDate(value) {
        if (!value) return "";
        var d = new Date(value);
        if (isNaN(d.getTime())) return String(value).substring(0, 10);
        return d.toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" });
    }

    // formatMoney shows minor units in the currency's decimals and the
    // browser locale ("$1,234.50", "¥1,235"); see admin_money.js (PR-2204).
    function formatMoney(amount, currency) {
        return ShopandaAdminMoney.formatMoney(amount, currency);
    }

    function esc(str) {
        if (!str) return "";
        var d = document.createElement("div");
        d.appendChild(document.createTextNode(str));
        return d.innerHTML;
    }

    function statusTone(status) {
        return ShopandaAdminStatus.statusTone(status);
    }

    function statusBadge(status, label) {
        return ShopandaAdminStatus.statusBadge(status, label);
    }

    function emptyStateCell(colspan, message) {
        return ShopandaAdminStatus.emptyStateCell(colspan, message);
    }

    // --- Jobs ---

    var JOB_STATUS_OPTIONS = ["pending", "processing", "done", "failed", "cancelled"];
    var JOBS_PAGE_SIZE = 50;

    // withButtonBusy disables btn and swaps its label for the duration of
    // startAction()'s promise, guarding against a fast double-click firing
    // the same POST twice — the backend's status guard would reject a
    // second retry/cancel/trigger as a conflict, which would otherwise
    // show as a spurious error banner for what was actually a successful
    // first click. Re-enables regardless of outcome, then runs optional
    // afterRestore so a caller that owns disabled state (cache all-clear
    // type-to-confirm) can re-apply it after this helper's restore.
    function withButtonBusy(btn, busyLabel, startAction, afterRestore) {
        if (btn.disabled) {
            return;
        }
        var originalLabel = btn.textContent;
        btn.disabled = true;
        btn.textContent = busyLabel;
        var restore = function () {
            btn.disabled = false;
            btn.textContent = originalLabel;
            if (typeof afterRestore === "function") {
                afterRestore();
            }
        };
        startAction().then(restore, restore);
    }

    function renderJobsGrid(container) {
        if (!userHasPermission("jobs.read")) {
            container.innerHTML = '<h2>Jobs</h2><p role="alert">Your account does not have jobs access.</p>';
            return;
        }

        var statusOptions = '<option value="">All</option>';
        for (var s = 0; s < JOB_STATUS_OPTIONS.length; s++) {
            statusOptions += '<option value="' + JOB_STATUS_OPTIONS[s] + '">' + JOB_STATUS_OPTIONS[s] + '</option>';
        }

        container.innerHTML =
            '<h2>Jobs</h2>' +
            '<form id="jobs-filter-form" style="margin-bottom:1rem">' +
            '<label>Type <input type="text" name="type" placeholder="e.g. email.send"></label> ' +
            '<label>Status <select name="status">' + statusOptions + '</select></label> ' +
            '<button type="submit">Filter</button>' +
            '</form>' +
            '<div id="jobs-grid-msg"></div>' +
            '<div id="jobs-grid"></div>' +
            '<p id="jobs-grid-more"></p>';

        var grid = document.getElementById("jobs-grid");
        var msg = document.getElementById("jobs-grid-msg");
        var moreBox = document.getElementById("jobs-grid-more");
        var filterForm = document.getElementById("jobs-filter-form");
        var canWrite = userHasPermission("jobs.write");
        var currentType = "";
        var currentStatus = "";
        var allJobs = [];

        function buildQuery(offset) {
            var query = "/admin/jobs?offset=" + offset + "&limit=" + JOBS_PAGE_SIZE;
            if (currentType) {
                query += "&type=" + encodeURIComponent(currentType);
            }
            if (currentStatus) {
                query += "&status=" + encodeURIComponent(currentStatus);
            }
            return query;
        }

        // loadRows resets to the first page (used on initial load and on
        // filter change); loadMore appends the next page to what's already
        // shown. Neither replaces jobs-grid-msg's content unless it's a
        // fresh load-failure — action results write there separately (see
        // renderJobsTable), so a filter/reload never clobbers a still-
        // relevant action message and vice versa.
        function loadRows() {
            allJobs = [];
            moreBox.innerHTML = "";
            grid.innerHTML = "<p>Loading…</p>";
            api(buildQuery(0)).then(function (body) {
                if (body && body.error && body.error.code === "forbidden") {
                    grid.innerHTML = '<p role="alert">Your account does not have jobs access.</p>';
                    return;
                }
                var jobList = body && body.data && body.data.jobs;
                if (!Array.isArray(jobList)) {
                    grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Failed to load jobs.")) + "</p>";
                    return;
                }
                allJobs = jobList;
                renderJobsTable(grid, msg, allJobs, canWrite, loadRows);
                renderJobsMoreControl(moreBox, jobList.length, loadMore);
            }).catch(function (err) {
                grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load jobs.")) + "</p>";
            });
        }

        function loadMore() {
            moreBox.innerHTML = "<p>Loading…</p>";
            api(buildQuery(allJobs.length)).then(function (body) {
                var jobList = body && body.data && body.data.jobs;
                if (!Array.isArray(jobList)) {
                    moreBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Failed to load more jobs.")) + "</p>";
                    return;
                }
                allJobs = allJobs.concat(jobList);
                renderJobsTable(grid, msg, allJobs, canWrite, loadRows);
                renderJobsMoreControl(moreBox, jobList.length, loadMore);
            }).catch(function (err) {
                moreBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load more jobs.")) + "</p>";
            });
        }

        filterForm.addEventListener("submit", function (e) {
            e.preventDefault();
            currentType = filterForm.elements.type.value.trim();
            currentStatus = filterForm.elements.status.value;
            loadRows();
        });
        loadRows();
    }

    // renderJobsMoreControl shows a "Load more" button only when the most
    // recently fetched page came back full — a short page means there's
    // nothing further to fetch. Reviews use Previous/Next (.admin-pagination).
    // Jobs stay append-only because the queue is consumed from the top.
    function renderJobsMoreControl(moreBox, lastPageLength, loadMore) {
        if (lastPageLength < JOBS_PAGE_SIZE) {
            moreBox.innerHTML = "";
            return;
        }
        moreBox.innerHTML = '<div class="admin-pagination"><button type="button" id="jobs-load-more">Load more</button></div>';
        document.getElementById("jobs-load-more").addEventListener("click", loadMore);
    }

    function renderJobsTable(grid, msg, jobList, canWrite, reload) {
        var html = "<table class='admin-table admin-table-list'><thead><tr>" +
            "<th>ID</th><th>Type</th><th>Status</th><th>Attempts</th><th>Run at</th><th>Action</th>" +
            "</tr></thead><tbody>";
        if (jobList.length === 0) {
            html += emptyStateCell(6, "No jobs found.");
        } else {
            for (var i = 0; i < jobList.length; i++) {
                var job = jobList[i];
                var actions = '<a href="/admin/operations/jobs/' + esc(job.id) + '" data-link>View</a>';
                if (canWrite && job.status === "failed") {
                    actions += ' <button type="button" class="chip job-row-action" data-id="' + esc(job.id) + '" data-action="retry">Retry</button>';
                } else if (canWrite && job.status === "pending") {
                    actions += ' <button type="button" class="chip job-row-action" data-id="' + esc(job.id) + '" data-action="cancel">Cancel</button>';
                }
                html += "<tr>" +
                    "<td>" + esc(job.id || "") + "</td>" +
                    "<td>" + esc(job.type || "") + "</td>" +
                    "<td>" + statusBadge(job.status || "") + "</td>" +
                    "<td>" + esc(String(job.attempts != null ? job.attempts : 0)) + "</td>" +
                    "<td>" + esc(formatJobTimestamp(job.run_at)) + "</td>" +
                    "<td>" + actions + "</td>" +
                    "</tr>";
            }
        }
        html += "</tbody></table>";
        grid.innerHTML = html;

        var buttons = grid.querySelectorAll(".job-row-action");
        for (var k = 0; k < buttons.length; k++) {
            buttons[k].addEventListener("click", function () {
                var btn = this;
                var id = btn.getAttribute("data-id");
                var action = btn.getAttribute("data-action");
                var busyLabel = action === "retry" ? "Retrying…" : "Cancelling…";
                withButtonBusy(btn, busyLabel, function () {
                    return api("/admin/jobs/" + encodeURIComponent(id) + "/" + action, { method: "POST" }).then(function (res) {
                        if (res && res.error) {
                            msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(res, action + " failed.")) + "</p>";
                            return;
                        }
                        msg.innerHTML = "";
                        reload();
                    }).catch(function () {
                        msg.innerHTML = '<p role="alert">' + esc(action) + " failed.</p>";
                    });
                });
            });
        }
    }

    function formatJobTimestamp(value) {
        if (!value) {
            return "";
        }
        return String(value).replace("T", " ").replace("Z", " UTC").substring(0, 19 + 4);
    }

    function renderJobDetail(container, jobID) {
        container.innerHTML =
            '<p class="admin-back"><a href="/admin/operations/jobs" data-link>Back to jobs</a></p>' +
            "<h2>Job Detail</h2>" +
            '<div id="job-detail-msg"></div>' +
            '<div id="job-detail"></div>';
        var panel = document.getElementById("job-detail");
        var msg = document.getElementById("job-detail-msg");
        var canWrite = userHasPermission("jobs.write");

        function load() {
            api("/admin/jobs/" + encodeURIComponent(jobID)).then(function (body) {
                if (body && body.error) {
                    panel.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Job not found.")) + "</p>";
                    return;
                }
                var job = body && body.data;
                if (!job) {
                    panel.innerHTML = '<p role="alert">Job not found.</p>';
                    return;
                }
                renderJobDetailPanel(panel, job, canWrite, load, msg);
            }).catch(function () {
                panel.innerHTML = '<p role="alert">Failed to load job.</p>';
            });
        }
        load();
    }

    function renderJobDetailPanel(panel, job, canWrite, reload, msg) {
        var html = "<dl>" +
            "<dt>ID</dt><dd>" + esc(job.id || "") + "</dd>" +
            "<dt>Type</dt><dd>" + esc(job.type || "") + "</dd>" +
            "<dt>Status</dt><dd>" + statusBadge(job.status || "") + "</dd>" +
            "<dt>Attempts</dt><dd>" + esc(String(job.attempts != null ? job.attempts : 0)) +
            " / " + esc(String(job.max_retries != null ? job.max_retries : 0)) + "</dd>" +
            "<dt>Run at</dt><dd>" + esc(formatJobTimestamp(job.run_at)) + "</dd>" +
            "<dt>Created</dt><dd>" + esc(formatJobTimestamp(job.created_at)) + "</dd>" +
            "<dt>Updated</dt><dd>" + esc(formatJobTimestamp(job.updated_at)) + "</dd>" +
            "</dl>";
        if (job.last_error) {
            html += "<h3>Last error</h3><pre class=\"code-block\">" + esc(job.last_error) + "</pre>";
        }
        html += "<h3>Payload</h3><pre class=\"code-block\">" + esc(JSON.stringify(job.payload || {}, null, 2)) + "</pre>";

        if (canWrite && job.status === "failed") {
            html += '<p><button type="button" id="job-detail-retry">Retry</button></p>';
        } else if (canWrite && job.status === "pending") {
            html += '<p><button type="button" id="job-detail-cancel">Cancel</button></p>';
        }
        panel.innerHTML = html;

        var retryBtn = document.getElementById("job-detail-retry");
        if (retryBtn) {
            retryBtn.addEventListener("click", function () {
                withButtonBusy(retryBtn, "Retrying…", function () {
                    return api("/admin/jobs/" + encodeURIComponent(job.id) + "/retry", { method: "POST" }).then(function (res) {
                        if (res && res.error) {
                            msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(res, "Retry failed.")) + "</p>";
                            return;
                        }
                        msg.innerHTML = "<p>Job queued for retry.</p>";
                        reload();
                    }).catch(function () {
                        msg.innerHTML = '<p role="alert">Retry failed.</p>';
                    });
                });
            });
        }
        var cancelBtn = document.getElementById("job-detail-cancel");
        if (cancelBtn) {
            cancelBtn.addEventListener("click", function () {
                withButtonBusy(cancelBtn, "Cancelling…", function () {
                    return api("/admin/jobs/" + encodeURIComponent(job.id) + "/cancel", { method: "POST" }).then(function (res) {
                        if (res && res.error) {
                            msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(res, "Cancel failed.")) + "</p>";
                            return;
                        }
                        msg.innerHTML = "<p>Job cancelled.</p>";
                        reload();
                    }).catch(function () {
                        msg.innerHTML = '<p role="alert">Cancel failed.</p>';
                    });
                });
            });
        }
    }

    // --- Schedules ---

    // describeCronSpec best-effort translates the handful of cron shapes
    // actually used by this codebase's registered tasks into plain
    // English; anything else falls back to the raw spec string rather
    // than guessing.
    function describeCronSpec(spec) {
        if (!spec) {
            return "";
        }
        var everyMinutesMatch = spec.match(/^\*\/(\d+) \* \* \* \*$/);
        if (everyMinutesMatch) {
            return "every " + everyMinutesMatch[1] + " minutes";
        }
        var dailyAtMatch = spec.match(/^(\d+) (\d+) \* \* \*$/);
        if (dailyAtMatch) {
            var hh = ("0" + dailyAtMatch[2]).slice(-2);
            var mm = ("0" + dailyAtMatch[1]).slice(-2);
            return "daily at " + hh + ":" + mm;
        }
        var hourlyAtMatch = spec.match(/^(\d+) \* \* \* \*$/);
        if (hourlyAtMatch) {
            return "hourly at :" + ("0" + hourlyAtMatch[1]).slice(-2);
        }
        if (spec === "* * * * *") {
            return "every minute";
        }
        return spec;
    }

    function renderSchedulesGrid(container) {
        if (!userHasPermission("jobs.read")) {
            container.innerHTML = '<h2>Schedules</h2><p role="alert">Your account does not have jobs access.</p>';
            return;
        }

        container.innerHTML = "<h2>Schedules</h2>" +
            '<div id="schedules-msg"></div>' +
            '<div id="schedules-grid"></div>';
        var grid = document.getElementById("schedules-grid");
        var msg = document.getElementById("schedules-msg");
        var canWrite = userHasPermission("jobs.write");

        function loadRows() {
            grid.innerHTML = "<p>Loading…</p>";
            api("/admin/schedules").then(function (body) {
                if (body && body.error && body.error.code === "forbidden") {
                    grid.innerHTML = '<p role="alert">Your account does not have jobs access.</p>';
                    return;
                }
                var scheduleList = body && body.data && body.data.schedules;
                if (!Array.isArray(scheduleList)) {
                    grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Failed to load schedules.")) + "</p>";
                    return;
                }
                renderSchedulesTable(grid, msg, scheduleList, canWrite, loadRows);
            }).catch(function (err) {
                grid.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load schedules.")) + "</p>";
            });
        }
        loadRows();
    }

    function renderSchedulesTable(grid, msg, scheduleList, canWrite, reload) {
        var html = "<table class='admin-table admin-table-list'><thead><tr>" +
            "<th>Name</th><th>Spec</th><th>Next run</th><th>Enabled</th><th>Actions</th>" +
            "</tr></thead><tbody>";
        if (scheduleList.length === 0) {
            html += emptyStateCell(5, "No scheduled tasks registered.");
        } else {
            for (var i = 0; i < scheduleList.length; i++) {
                var sched = scheduleList[i];
                var actions = "";
                if (canWrite) {
                    actions = '<button type="button" class="chip schedule-trigger" data-name="' + esc(sched.name) + '">Trigger now</button> ' +
                        '<button type="button" class="chip schedule-toggle" data-name="' + esc(sched.name) + '" data-enabled="' + (sched.enabled ? "1" : "0") + '">' +
                        (sched.enabled ? "Disable" : "Enable") + "</button>";
                }
                html += "<tr>" +
                    "<td>" + esc(sched.name || "") + "</td>" +
                    "<td title=\"" + esc(sched.spec || "") + "\">" + esc(describeCronSpec(sched.spec)) + "</td>" +
                    "<td>" + esc(formatJobTimestamp(sched.next_run)) + "</td>" +
                    "<td>" + statusBadge(sched.enabled ? "enabled" : "disabled") + "</td>" +
                    "<td>" + actions + "</td>" +
                    "</tr>";
            }
        }
        html += "</tbody></table>";
        grid.innerHTML = html;

        var triggerButtons = grid.querySelectorAll(".schedule-trigger");
        for (var t = 0; t < triggerButtons.length; t++) {
            triggerButtons[t].addEventListener("click", function () {
                var btn = this;
                var name = btn.getAttribute("data-name");
                confirmAdmin('Trigger schedule "' + name + '" now? This runs its task immediately.', { danger: false }).then(function (confirmed) {
                    if (!confirmed) {
                        return;
                    }
                    withButtonBusy(btn, "Triggering…", function () {
                        return api("/admin/schedules/" + encodeURIComponent(name) + "/trigger", { method: "POST" }).then(function (res) {
                            if (res && res.error) {
                                msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(res, "Trigger failed.")) + "</p>";
                                return;
                            }
                            msg.innerHTML = "<p>Triggered.</p>";
                            reload();
                        }).catch(function () {
                            msg.innerHTML = '<p role="alert">Trigger failed.</p>';
                        });
                    });
                });
            });
        }
        var toggleButtons = grid.querySelectorAll(".schedule-toggle");
        for (var g = 0; g < toggleButtons.length; g++) {
            toggleButtons[g].addEventListener("click", function () {
                var btn = this;
                var name = btn.getAttribute("data-name");
                var currentlyEnabled = btn.getAttribute("data-enabled") === "1";
                var action = currentlyEnabled ? "disable" : "enable";
                var busyLabel = currentlyEnabled ? "Disabling…" : "Enabling…";
                withButtonBusy(btn, busyLabel, function () {
                    return api("/admin/schedules/" + encodeURIComponent(name) + "/" + action, { method: "POST" }).then(function (res) {
                        if (res && res.error) {
                            msg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(res, action + " failed.")) + "</p>";
                            return;
                        }
                        msg.innerHTML = "";
                        reload();
                    }).catch(function () {
                        msg.innerHTML = '<p role="alert">' + esc(action) + " failed.</p>";
                    });
                });
            });
        }
    }

    // --- Search reindex (PR-1038) ---

    var REINDEX_HISTORY_PAGE_SIZE = 20;
    // reindexPollDelayMS is fixed, not backoff — a run's total_count is
    // usually small enough (single-digit thousands) that a run finishes
    // within seconds to low minutes; unlike categoryIndexRetryBaseDelay's
    // server-side retry (a different concern — recovering from a transient
    // engine failure), this is just "how often to refresh a progress bar."
    var reindexPollDelayMS = 2000;
    // searchReindexGeneration is bumped once per renderSearchReindexPage
    // call; see that function's own myGeneration doc comment for why a
    // poll loop compares against it instead of relying on location.pathname.
    var searchReindexGeneration = 0;

    function parseReindexIDs(raw) {
        if (!raw) {
            return [];
        }
        return raw.split(",").map(function (part) { return part.trim(); }).filter(function (part) { return part !== ""; });
    }

    function renderSearchReindexPage(container) {
        if (!userHasPermission("search.reindex")) {
            container.innerHTML = '<h2>Search</h2><p role="alert">Your account does not have search reindex access.</p>';
            return;
        }

        container.innerHTML =
            '<h2>Search</h2>' +
            '<form id="reindex-trigger-form" style="margin-bottom:1rem">' +
            '<label>Scope <select name="scope" id="reindex-scope-select">' +
            '<option value="all">All</option>' +
            '<option value="products">Products</option>' +
            '<option value="categories">Categories</option>' +
            '<option value="since">Changed since</option>' +
            '</select></label> ' +
            '<span id="reindex-ids-field"><label>IDs (comma-separated) <input type="text" name="ids" placeholder="id-1, id-2"></label></span> ' +
            '<span id="reindex-since-field"><label>Since <input type="datetime-local" name="since"></label></span> ' +
            '<button type="submit">Trigger reindex</button>' +
            '</form>' +
            '<div id="reindex-trigger-msg"></div>' +
            '<div id="reindex-progress"></div>' +
            '<h3>Run history</h3>' +
            '<div id="reindex-history-msg"></div>' +
            '<div id="reindex-history"></div>' +
            '<div id="reindex-history-more"></div>';

        var form = document.getElementById("reindex-trigger-form");
        var scopeSelect = document.getElementById("reindex-scope-select");
        var idsField = document.getElementById("reindex-ids-field");
        var sinceField = document.getElementById("reindex-since-field");
        var triggerMsg = document.getElementById("reindex-trigger-msg");
        var progressBox = document.getElementById("reindex-progress");
        var historyMsg = document.getElementById("reindex-history-msg");
        var historyBox = document.getElementById("reindex-history");
        var historyMoreBox = document.getElementById("reindex-history-more");
        var allRuns = [];
        var ownPath = "/admin/operations/search";
        // myGeneration pins this call's own render to searchReindexGeneration
        // at the moment it ran. pollRun checks both this and location.pathname
        // — neither alone is enough: location.pathname stops a poll as soon
        // as the admin leaves this screen and never returns, but a return
        // visit before a pending setTimeout fires makes the pathname check
        // pass again even though this render's DOM is long gone (handleRoute
        // never tears down the previous screen, so nothing else invalidates
        // the old closure) — that's what myGeneration catches, since a fresh
        // render bumps the shared counter. Dropping either check reopens the
        // other's failure mode: pathname-only lets a stale re-render's poll
        // resume; generation-only never stops a poll if the admin simply
        // never comes back (searchReindexGeneration only changes on a new
        // render of this same screen).
        var myGeneration = ++searchReindexGeneration;

        function updateFieldVisibility() {
            var scope = scopeSelect.value;
            idsField.style.display = (scope === "products" || scope === "categories") ? "" : "none";
            sinceField.style.display = (scope === "since") ? "" : "none";
        }
        scopeSelect.addEventListener("change", updateFieldVisibility);
        updateFieldVisibility();

        function loadHistory() {
            allRuns = [];
            historyMoreBox.innerHTML = "";
            historyMsg.innerHTML = "";
            historyBox.innerHTML = "<p>Loading…</p>";
            api("/admin/search/reindex?offset=0&limit=" + REINDEX_HISTORY_PAGE_SIZE).then(function (body) {
                if (body && body.error) {
                    historyBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Failed to load run history.")) + "</p>";
                    return;
                }
                var runList = body && body.data && body.data.runs;
                if (!Array.isArray(runList)) {
                    historyBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Failed to load run history.")) + "</p>";
                    return;
                }
                allRuns = runList;
                renderReindexHistoryTable(historyBox, allRuns);
                renderReindexHistoryMoreControl(historyMoreBox, runList.length, loadMoreHistory);
            }).catch(function (err) {
                historyBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load run history.")) + "</p>";
            });
        }

        function loadMoreHistory() {
            historyMoreBox.innerHTML = "<p>Loading…</p>";
            api("/admin/search/reindex?offset=" + allRuns.length + "&limit=" + REINDEX_HISTORY_PAGE_SIZE).then(function (body) {
                var runList = body && body.data && body.data.runs;
                if (!Array.isArray(runList)) {
                    historyMoreBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Failed to load more runs.")) + "</p>";
                    return;
                }
                allRuns = allRuns.concat(runList);
                renderReindexHistoryTable(historyBox, allRuns);
                renderReindexHistoryMoreControl(historyMoreBox, runList.length, loadMoreHistory);
            }).catch(function (err) {
                historyMoreBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load more runs.")) + "</p>";
            });
        }

        function renderProgress(run) {
            var total = run.total_count || 0;
            var processed = run.processed_count || 0;
            var pct = total > 0 ? Math.round((processed / total) * 100) : (run.status === "processing" ? 0 : 100);
            progressBox.innerHTML =
                '<p>Run <code>' + esc(run.id) + '</code> — ' + statusBadge(run.status) + '</p>' +
                '<div class="reindex-progress-track" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow="' + pct + '" aria-live="polite" aria-label="Reindex progress">' +
                '<div class="reindex-progress-fill" style="width:' + pct + '%"></div></div>' +
                '<p>' + esc(String(processed)) + ' / ' + esc(String(total)) + ' processed</p>' +
                (run.status === "failed" && run.last_error ? '<p role="alert">' + esc(run.last_error) + '</p>' : '');
        }

        // pollRun stops itself once the run reaches a terminal status, or
        // if either guard trips (see myGeneration's own doc comment for why
        // both are needed, not just one).
        function stopPolling() {
            return location.pathname !== ownPath || myGeneration !== searchReindexGeneration;
        }
        function pollRun(runID) {
            if (stopPolling()) {
                return;
            }
            api("/admin/search/reindex/" + encodeURIComponent(runID)).then(function (body) {
                if (stopPolling()) {
                    return;
                }
                if (body && body.error) {
                    progressBox.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Failed to load run progress.")) + "</p>";
                    return;
                }
                var run = body && body.data;
                if (!run) {
                    return;
                }
                renderProgress(run);
                if (run.status === "processing") {
                    setTimeout(function () { pollRun(runID); }, reindexPollDelayMS);
                } else {
                    loadHistory();
                }
            }).catch(function () {
                progressBox.innerHTML = '<p role="alert">Failed to load run progress.</p>';
            });
        }

        form.addEventListener("submit", function (e) {
            e.preventDefault();
            var scope = scopeSelect.value;
            var payload = { scope: scope };
            if (scope === "products" || scope === "categories") {
                var ids = parseReindexIDs(form.elements.ids.value);
                if (ids.length === 0) {
                    triggerMsg.innerHTML = '<p role="alert">Enter at least one ID.</p>';
                    return;
                }
                payload.ids = ids;
            } else if (scope === "since") {
                var sinceRaw = form.elements.since.value;
                if (!sinceRaw) {
                    triggerMsg.innerHTML = '<p role="alert">Choose a "since" date/time.</p>';
                    return;
                }
                payload.since = new Date(sinceRaw).toISOString();
            }

            var submitBtn = form.querySelector('button[type="submit"]');
            triggerMsg.innerHTML = "";
            progressBox.innerHTML = "";
            withButtonBusy(submitBtn, "Triggering…", function () {
                return api("/admin/search/reindex", { method: "POST", body: JSON.stringify(payload) }).then(function (body) {
                    if (body && body.error) {
                        triggerMsg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Trigger failed.")) + "</p>";
                        return;
                    }
                    var data = body && body.data;
                    if (data && data.run_id) {
                        triggerMsg.innerHTML = "<p>Queued — tracking progress below.</p>";
                        pollRun(data.run_id);
                    } else if (data && data.status === "indexed") {
                        var label = data.product_id ? ("product " + data.product_id) : ("category " + data.category_id);
                        triggerMsg.innerHTML = "<p>Indexed " + esc(label) + " immediately.</p>";
                        loadHistory();
                    } else {
                        triggerMsg.innerHTML = "<p>Done.</p>";
                        loadHistory();
                    }
                }).catch(function () {
                    triggerMsg.innerHTML = '<p role="alert">Trigger failed.</p>';
                });
            });
        });

        loadHistory();
    }

    // renderReindexHistoryMoreControl mirrors renderJobsMoreControl: shows
    // a "Load more" button only when the most recently fetched page came
    // back full — a short page means there's nothing further to fetch.
    function renderReindexHistoryMoreControl(moreBox, lastPageLength, loadMore) {
        if (lastPageLength < REINDEX_HISTORY_PAGE_SIZE) {
            moreBox.innerHTML = "";
            return;
        }
        moreBox.innerHTML = '<button type="button" id="reindex-history-load-more">Load more</button>';
        document.getElementById("reindex-history-load-more").addEventListener("click", loadMore);
    }

    function renderReindexHistoryTable(container, runList) {
        var html = "<table class='admin-table admin-table-list'><thead><tr>" +
            "<th>ID</th><th>Scope</th><th>Status</th><th>Progress</th><th>Started</th><th>Finished</th>" +
            "</tr></thead><tbody>";
        if (runList.length === 0) {
            html += emptyStateCell(6, "No reindex runs yet.");
        } else {
            for (var i = 0; i < runList.length; i++) {
                var run = runList[i];
                html += "<tr>" +
                    "<td>" + esc(run.id || "") + "</td>" +
                    "<td>" + esc(run.scope || "") + "</td>" +
                    "<td>" + statusBadge(run.status || "") + "</td>" +
                    "<td>" + esc(String(run.processed_count != null ? run.processed_count : 0)) + " / " + esc(String(run.total_count != null ? run.total_count : 0)) + "</td>" +
                    "<td>" + esc(formatJobTimestamp(run.started_at)) + "</td>" +
                    "<td>" + esc(formatJobTimestamp(run.finished_at)) + "</td>" +
                    "</tr>";
            }
        }
        html += "</tbody></table>";
        container.innerHTML = html;
    }

    function formatCacheCount(n) {
        if (n == null) {
            return "—";
        }
        return String(n);
    }

    function formatCacheBytes(n) {
        if (n == null) {
            return "—";
        }
        var units = ["B", "KiB", "MiB", "GiB"];
        var v = Number(n);
        if (!isFinite(v) || v < 0) {
            return "—";
        }
        var i = 0;
        while (v >= 1024 && i < units.length - 1) {
            v = v / 1024;
            i++;
        }
        var shown = i === 0 ? String(Math.round(v)) : v.toFixed(1);
        return shown + " " + units[i];
    }

    function renderCacheAdminPage(container) {
        if (!userHasPermission("cache.read")) {
            container.innerHTML = '<h2>Cache</h2><p role="alert">Your account does not have cache access.</p>';
            return;
        }

        var cacheUI = window.ShopandaCacheAdminUI;
        if (!cacheUI) {
            container.innerHTML = '<h2>Cache</h2><p role="alert">Cache admin UI failed to load.</p>';
            return;
        }
        var canWrite = userHasPermission("cache.write");
        var canClearAll = userHasPermission("cache.clear_all");
        var modes = cacheUI.modeOptions(canWrite, canClearAll);
        var modeLabels = { prefix: "Prefix", tag: "Tag", key: "Key", all: "All (full flush)" };
        var modeOptionsHtml = "";
        for (var mi = 0; mi < modes.length; mi++) {
            modeOptionsHtml += '<option value="' + modes[mi] + '">' + modeLabels[modes[mi]] + "</option>";
        }

        var clearForm = "";
        if (modes.length > 0) {
            clearForm =
                "<h3>Clear cache</h3>" +
                '<form id="cache-clear-form">' +
                '<label>Mode <select name="mode" id="cache-clear-mode">' + modeOptionsHtml + "</select></label> " +
                '<span id="cache-clear-value-field" class="cache-clear-value-field"><label>Value <input type="text" name="value" id="cache-clear-value" autocomplete="off"></label></span>' +
                '<div id="cache-clear-all-confirm" class="cache-confirm-all" hidden>' +
                '<p id="cache-clear-all-help">This empties the shared cache and this server\'s memory cache. Shop pages load more slowly until they are stored again. Other servers keep their memory cache until its entries expire. Type <strong>CLEAR ALL</strong> to enable the button — a single click is not enough.</p>' +
                '<label>Confirmation <input type="text" name="confirm" id="cache-clear-confirm" autocomplete="off" placeholder="CLEAR ALL" aria-describedby="cache-clear-all-help"></label>' +
                "</div> " +
                '<button type="submit" id="cache-clear-submit">Clear</button>' +
                "</form>" +
                '<div id="cache-clear-msg"></div>';
        }

        container.innerHTML =
            "<h2>Cache</h2>" +
            '<p class="settings-scope-note">The numbers show what is stored, not how often it is used. With the database as shared cache the entry count can be an estimate. Clearing everything empties the memory cache of this server only; other servers keep theirs until its entries expire, and the command line cannot empty it. Who may clear the cache follows the built-in roles.</p>' +
            '<div id="cache-stats-msg"></div>' +
            '<div id="cache-stats-cards" class="stats-cards"><p>Loading…</p></div>' +
            "<h3>This server's memory cache (L1)</h3>" +
            '<div id="cache-l1"></div>' +
            "<h3>Stored pages (full-page cache, this server)</h3>" +
            '<p class="settings-scope-note">Hit rate is hits/(hits+misses); bypasses are separate. Backend Get errors are <code>shopanda_fpc_backend_get_errors_total</code> (and this process&rsquo;s <code>backend_get_errors</code>), not a request outcome. <code>pages_stored</code> tracks keys this process stored with their expiry (hard TTL refill of the same key does not inflate it). Counters are lifetime for this API process only. Tag-invalidation totals here exclude purges that ran on a worker process — scrape <code>shopanda_fpc_purge_total</code> on both serve and worker for the full picture. Prefer Prometheus for historical rates.</p>' +
            '<div id="cache-fpc"></div>' +
            '<p><button type="button" id="cache-stats-refresh">Refresh stats</button></p>' +
            clearForm;

        var statsMsg = document.getElementById("cache-stats-msg");
        var statsCards = document.getElementById("cache-stats-cards");
        var l1Box = document.getElementById("cache-l1");
        var fpcBox = document.getElementById("cache-fpc");
        var refreshBtn = document.getElementById("cache-stats-refresh");
        var statsGate = cacheUI.newStatsLoadGate();

        function formatHitRate(rate) {
            if (rate == null || !isFinite(Number(rate))) {
                return "—";
            }
            return (Number(rate) * 100).toFixed(1) + "%";
        }

        function renderStats(snap) {
            var l2 = (snap && snap.l2) || {};
            var approx = l2.approximate ? " " + statusBadge("approximate") : "";
            statsCards.innerHTML =
                '<article class="stat-card"><header>Shared cache (L2)</header><p>' + esc(l2.backend || "—") + "</p></article>" +
                '<article class="stat-card"><header>Shared cache entries</header><p>' + esc(formatCacheCount(l2.keys)) + approx + "</p></article>" +
                '<article class="stat-card"><header>Shared cache tags</header><p>' + esc(formatCacheCount(l2.tag_rows)) + "</p></article>" +
                '<article class="stat-card"><header>Shared cache memory</header><p>' + esc(formatCacheBytes(l2.memory_used_bytes)) + "</p></article>";

            var l1 = cacheUI.normalizeL1(snap && snap.l1);
            if (l1 == null) {
                l1Box.innerHTML = '<p role="alert">Failed to load the memory cache statistics.</p>';
            } else {
                var html = "<table class='admin-table'><thead><tr><th>Name</th><th>Entries</th><th>Hits</th><th>Misses</th></tr></thead><tbody>";
                if (l1.length === 0) {
                    html += emptyStateCell(4, "This server has no memory cache.");
                } else {
                    for (var i = 0; i < l1.length; i++) {
                        var row = l1[i];
                        html += "<tr>" +
                            "<td>" + esc(row.name || "") + "</td>" +
                            "<td>" + esc(formatCacheCount(row.entries)) + "</td>" +
                            "<td>" + esc(formatCacheCount(row.hits)) + "</td>" +
                            "<td>" + esc(formatCacheCount(row.misses)) + "</td>" +
                            "</tr>";
                    }
                }
                html += "</tbody></table>";
                l1Box.innerHTML = html;
            }

            var fpc = snap && snap.fpc;
            if (!fpc) {
                fpcBox.innerHTML = "<p>No stored-page statistics on this server: the full-page cache is off here.</p>";
                return;
            }
            var purges = fpc.purges || {};
            var fpcHtml =
                '<div class="stats-cards">' +
                '<article class="stat-card"><header>Pages stored (est.)</header><p>' + esc(formatCacheCount(fpc.pages_stored)) + "</p></article>" +
                '<article class="stat-card"><header>Backend Get errors</header><p>' + esc(formatCacheCount(fpc.backend_get_errors)) + "</p></article>" +
                '<article class="stat-card"><header>Keys purged (tag)</header><p>' + esc(formatCacheCount(purges.tag_invalidation)) + "</p></article>" +
                '<article class="stat-card"><header>Keys purged (URL)</header><p>' + esc(formatCacheCount(purges.manual_url)) + "</p></article>" +
                "</div>" +
                "<table class='admin-table'><thead><tr><th>Route</th><th>Hits</th><th>Misses</th><th>Bypasses</th><th>Hit rate</th></tr></thead><tbody>";
            var routes = Array.isArray(fpc.routes) ? fpc.routes : [];
            if (routes.length === 0) {
                fpcHtml += emptyStateCell(5, "No page requests recorded on this server yet.");
            } else {
                for (var ri = 0; ri < routes.length; ri++) {
                    var rr = routes[ri] || {};
                    fpcHtml += "<tr>" +
                        "<td>" + esc(rr.route || "") + "</td>" +
                        "<td>" + esc(formatCacheCount(rr.hits)) + "</td>" +
                        "<td>" + esc(formatCacheCount(rr.misses)) + "</td>" +
                        "<td>" + esc(formatCacheCount(rr.bypasses)) + "</td>" +
                        "<td>" + esc(formatHitRate(rr.hit_rate)) + "</td>" +
                        "</tr>";
                }
            }
            fpcHtml += "</tbody></table>";
            fpcBox.innerHTML = fpcHtml;
        }

        function loadStats() {
            var req = statsGate.start();
            statsMsg.innerHTML = "";
            return api("/admin/cache/stats").then(function (body) {
                if (!req.isCurrent()) {
                    return;
                }
                if (body && body.error) {
                    statsCards.innerHTML = "";
                    l1Box.innerHTML = "";
                    fpcBox.innerHTML = "";
                    statsMsg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(body, "Failed to load cache stats.")) + "</p>";
                    return;
                }
                var snap = body && body.data;
                if (!snap) {
                    statsCards.innerHTML = "";
                    l1Box.innerHTML = "";
                    fpcBox.innerHTML = "";
                    statsMsg.innerHTML = '<p role="alert">Failed to load cache stats.</p>';
                    return;
                }
                renderStats(snap);
            }).catch(function (err) {
                if (!req.isCurrent()) {
                    return;
                }
                statsCards.innerHTML = "";
                l1Box.innerHTML = "";
                fpcBox.innerHTML = "";
                statsMsg.innerHTML = '<p role="alert">' + esc(extractErrorMessage(err, "Failed to load cache stats.")) + "</p>";
            });
        }

        refreshBtn.addEventListener("click", function () {
            withButtonBusy(refreshBtn, "Refreshing…", function () {
                return loadStats();
            });
        });

        var form = document.getElementById("cache-clear-form");
        if (form) {
            var clearMsg = document.getElementById("cache-clear-msg");
            cacheUI.bindClearForm({
                form: form,
                modeSelect: document.getElementById("cache-clear-mode"),
                valueField: document.getElementById("cache-clear-value-field"),
                valueInput: document.getElementById("cache-clear-value"),
                confirmBox: document.getElementById("cache-clear-all-confirm"),
                confirmInput: document.getElementById("cache-clear-confirm"),
                submitBtn: document.getElementById("cache-clear-submit")
            }, {
                withBusy: withButtonBusy,
                loadStats: loadStats,
                onMessage: function (kind, text) {
                    if (kind === "error") {
                        clearMsg.innerHTML = '<p role="alert">' + esc(text || "Clear failed.") + "</p>";
                    } else {
                        clearMsg.innerHTML = "<p>" + esc(text || "") + "</p>";
                    }
                },
                clear: function (payload) {
                    return api("/admin/cache/clear", { method: "POST", body: JSON.stringify(payload) }).then(function (body) {
                        if (body && body.error) {
                            return { error: extractErrorMessage(body, "Clear failed.") };
                        }
                        var data = body && body.data;
                        var bits = ["Cleared " + ((data && data.mode) || "cache")];
                        if (data && data.target) {
                            bits.push("(" + data.target + ")");
                        }
                        if (data && data.deleted != null) {
                            bits.push("— deleted " + data.deleted);
                        }
                        return { message: bits.join(" ") };
                    });
                }
            });
        }

        loadStats();
    }

    // --- Logout ---

    function handleLogout(e) {
        e.preventDefault();
        var token = getToken();
        clearToken();
        adminScopeStores = [];
        renderContextSwitcher();
        if (token) {
            fetch(API_BASE + "/auth/logout", {
                method: "POST",
                headers: {
                    "Content-Type": "application/json",
                    "Authorization": "Bearer " + token
                }
            }).catch(function () { /* best effort */ });
        }
        navigateTo("/admin");
    }

    // --- Init ---

    function bindAdminThemeToggle() {
        if (!window.ShopandaAdminTheme) {
            return;
        }
        if (typeof window.ShopandaAdminTheme.bindAdminSkipLink === "function") {
            window.ShopandaAdminTheme.bindAdminSkipLink();
        }
        if (typeof window.ShopandaAdminTheme.bindAdminThemeToggle === "function") {
            window.ShopandaAdminTheme.bindAdminThemeToggle();
        }
    }

    function init() {
        bindAdminThemeToggle();
        bindContextSwitcher();
        bindNavDrawer();

        if (typeof ShopandaAdminScreenLink !== "undefined") {
            ShopandaAdminScreenLink.configure({ can: userHasPermission });
        }

        // Intercept sidebar link clicks for client-side navigation.
        document.addEventListener("click", function (e) {
            var link = e.target.closest("a[data-link]");
            if (link) {
                e.preventDefault();
                navigateTo(link.getAttribute("href"));
            }
        });

        var logoutBtn = document.getElementById("admin-logout");
        if (logoutBtn) {
            logoutBtn.addEventListener("click", handleLogout);
        }

        window.addEventListener("popstate", handleRoute);
        loadCurrentUser().then(function () {
            return loadContextSwitcherData();
        }).then(function () {
            refreshCustomerGroupsNavVisibility();
            refreshJobsNavVisibility();
            refreshSearchNavVisibility();
            refreshCacheNavVisibility();
            refreshAssignmentsNavVisibility();
            refreshVouchersNavVisibility();
            handleRoute();
        });
    }

    if (document.readyState === "loading") {
        document.addEventListener("DOMContentLoaded", init);
    } else {
        init();
    }
})();
