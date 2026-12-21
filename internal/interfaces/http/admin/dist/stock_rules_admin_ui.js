// stock_rules_admin_ui.js — shop and product stock rules (PR-1982:
// backorders; PR-1983: zero stock display; PR-1984: back-in-stock alerts;
// PR-1982b: stock tracking). Loaded before admin.js. CommonJS-exported for Node tests.
(function (root) {
    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    // screenLink is the sidebar link from admin_screen_link.js (PR-1906b), or
    // fallback text when that module is not loaded (Node tests).
    function screenLink(path, fallback, opts) {
        var link = root.ShopandaAdminScreenLink;
        if (link) {
            try {
                return link.html(path, opts);
            } catch (err) {
                // unknown path: plain text below
            }
        }
        return esc(fallback + (opts && opts.suffix ? opts.suffix : ""));
    }

    function optionsHTML(choices, selected) {
        return choices.map(function (c) {
            return '<option value="' + esc(c[0]) + '"' + (c[0] === selected ? " selected" : "") + ">" + esc(c[1]) + "</option>";
        }).join("");
    }

    var SHOP_BACKORDER_CHOICES = [
        ["refuse", "Refuse: stop selling at zero stock"],
        ["allow", "Allow: keep selling below zero (backorder)"]
    ];

    var PRODUCT_BACKORDER_CHOICES = [
        ["", "Use shop setting"],
        ["allow", "Allow"],
        ["refuse", "Refuse"]
    ];

    var PRODUCT_TRACK_STOCK_CHOICES = [
        ["", "Use shop setting"],
        ["on", "Track stock"],
        ["off", "Don't track stock"]
    ];

    function trackStockValue(v) {
        return v === "on" || v === "off" ? v : "";
    }

    var SHOP_ZERO_STOCK_CHOICES = [
        ["out_of_stock", "Show as out of stock"],
        ["show_zero", "Show with quantity 0"],
        ["hide", "Hide from listings, search and product blocks"]
    ];

    var PRODUCT_ZERO_STOCK_CHOICES = [
        ["", "Use shop setting"],
        ["out_of_stock", "Show as out of stock"],
        ["show_zero", "Show with quantity 0"],
        ["hide", "Hide"]
    ];

    var SHOP_IN_STOCK_FILTER_CHOICES = [
        ["show", "Show, off until the shopper turns it on"],
        ["on", "Show, on until the shopper turns it off"],
        ["hide", "Hide"]
    ];

    function inStockFilterValue(v) {
        return v === "hide" || v === "on" ? v : "show";
    }

    function zeroStockValue(v) {
        return v === "hide" || v === "show_zero" ? v : "out_of_stock";
    }

    function zeroStockLabel(v) {
        return { hide: "Hide", show_zero: "Show with quantity 0" }[v] || "Show as out of stock";
    }

    function shopLabel(mode) {
        return mode === "allow" ? "Allow" : "Refuse";
    }

    // shopFormHTML is the Settings → Inventory form.
    function shopFormHTML(settings) {
        settings = settings || {};
        var mode = settings.backorders === "allow" ? "allow" : "refuse";
        return '' +
            '<div class="admin-field admin-form-wide"><label><input type="checkbox" name="track_stock" value="1"' + (settings.track_stock === false ? "" : " checked") + "> Track stock</label>" +
            '<small class="admin-form-hint">When off, products are always for sale: stock is not reserved or reduced, and backorder and out-of-stock settings do not apply. A product can follow this setting or choose its own on the product page. With Meilisearch search, run a search reindex after changing this.</small></div>' +
            '<div class="admin-field admin-form-wide"><label>Backorders<select name="backorders">' + optionsHTML(SHOP_BACKORDER_CHOICES, mode) + "</select></label>" +
            '<small class="admin-form-hint">When allowed, shoppers can buy a product at zero stock. Stock then goes below zero: a negative number is units you owe. A product can follow this setting or choose its own on the product page.</small></div>' +
            '<div class="admin-field admin-form-wide"><label>Products with no stock<select name="zero_stock_display">' + optionsHTML(SHOP_ZERO_STOCK_CHOICES, zeroStockValue(settings.zero_stock_display)) + "</select></label>" +
            '<small class="admin-form-hint">Hide keeps the product out of listings, search and product blocks; its own page still opens and says “Out of stock”. Products that allow backorders are never hidden. With Meilisearch search, run a search reindex after changing this.</small></div>' +
            '<div class="admin-field admin-form-wide"><label>“In stock only” filter<select name="in_stock_filter">' + optionsHTML(SHOP_IN_STOCK_FILTER_CHOICES, inStockFilterValue(settings.in_stock_filter)) + "</select></label>" +
            '<small class="admin-form-hint">The filter on category, search and product list pages that lists only products shoppers can buy now. Products sold only on backorder are left out. When it starts on, a shopper who turns it off sees every product.</small></div>' +
            '<div class="admin-field admin-form-wide"><label><input type="checkbox" name="back_in_stock" value="1"' + (settings.back_in_stock === true ? " checked" : "") + "> Back-in-stock alerts</label>" +
            '<small class="admin-form-hint">A product with no stock shows a “Notify me” form. Guests confirm their address by email first. Each shopper gets one email when the product is back, then the alert ends. The email text is under ' + screenLink("/admin/content/email-templates", "Content → Email Templates", { subpath: "/back_in_stock", suffix: " (“Back in stock”)" }) + '.</small></div>' +
            '<button type="submit">Save</button>';
    }

    function shopPayloadFromForm(form) {
        var out = { backorders: form.elements.backorders.value === "allow" ? "allow" : "refuse" };
        if (form.elements.zero_stock_display) {
            out.zero_stock_display = zeroStockValue(form.elements.zero_stock_display.value);
        }
        if (form.elements.back_in_stock) {
            out.back_in_stock = !!form.elements.back_in_stock.checked;
        }
        if (form.elements.track_stock) {
            out.track_stock = !!form.elements.track_stock.checked;
        }
        if (form.elements.in_stock_filter) {
            out.in_stock_filter = inStockFilterValue(form.elements.in_stock_filter.value);
        }
        return out;
    }

    // parseLimit reads the backorder limit field: empty = no limit.
    function parseLimit(raw) {
        var text = String(raw == null ? "" : raw).trim();
        if (text === "") {
            return { value: null };
        }
        if (!/^\d+$/.test(text)) {
            return { error: "Backorder limit must be a whole number, 0 or more." };
        }
        var n = parseInt(text, 10);
        if (n > 1000000) {
            return { error: "Backorder limit must be at most 1000000." };
        }
        return { value: n };
    }

    // productSectionHTML is the "Stock rules" section on the product form.
    function productSectionHTML(settings) {
        settings = settings || {};
        var mode = settings.backorders === "allow" || settings.backorders === "refuse" ? settings.backorders : "";
        var limit = settings.backorder_limit == null ? "" : String(settings.backorder_limit);
        var shopMode = settings.shop && settings.shop.backorders;
        var display = settings.zero_stock_display === "hide" || settings.zero_stock_display === "show_zero" ||
            settings.zero_stock_display === "out_of_stock" ? settings.zero_stock_display : "";
        var shopDisplay = settings.shop && settings.shop.zero_stock_display;
        return '' +
            '<form data-stock-rules-form class="admin-form">' +
            trackStockHTML(settings) +
            '<div class="admin-field"><label>Backorders<select name="backorders">' + optionsHTML(PRODUCT_BACKORDER_CHOICES, mode) + "</select></label>" +
            '<small class="admin-form-hint">Shop setting: <strong data-stock-rules-shop>' + esc(shopLabel(shopMode)) + "</strong>. Allowed means the product stays on sale at zero stock and shows “Available on backorder”.</small></div>" +
            '<div class="admin-field"><label>Backorder limit<input name="backorder_limit" type="number" min="0" max="1000000" step="1" value="' + esc(limit) + '" placeholder="No limit"></label>' +
            '<small class="admin-form-hint">Most units the stock may go below zero, per variant. Leave empty for no limit. Does not apply to grouped products or bundles with dynamic stock.</small></div>' +
            '<div class="admin-field"><label>When out of stock<select name="zero_stock_display">' + optionsHTML(PRODUCT_ZERO_STOCK_CHOICES, display) + "</select></label>" +
            '<small class="admin-form-hint">Shop setting: <strong data-stock-rules-shop-display>' + esc(zeroStockLabel(shopDisplay)) + "</strong>. Hide does not apply while the product allows backorders.</small></div>" +
            backInStockHTML(settings) +
            '<button type="submit">Save stock rules</button>' +
            "</form>";
    }

    // trackStockHTML is the stock tracking part of the product section.
    function trackStockHTML(settings) {
        var shopOn = !(settings.shop && settings.shop.track_stock === false);
        return '<div class="admin-field admin-form-wide"><label>Track stock<select name="track_stock">' + optionsHTML(PRODUCT_TRACK_STOCK_CHOICES, trackStockValue(settings.track_stock)) + "</select></label>" +
            '<small class="admin-form-hint">Shop setting: <strong data-stock-rules-shop-track>' + (shopOn ? "Track stock" : "Don't track stock") + "</strong>. " +
            "Not tracked means the product is always for sale (made to order, drop-shipped): stock is not reserved or reduced, and the backorder and out-of-stock rules below do not apply. " +
            "The stock quantity stays as it was; set it before you turn tracking back on.</small></div>";
    }

    var PRODUCT_BACK_IN_STOCK_CHOICES = [
        ["", "Use shop setting"],
        ["off", "Off"]
    ];

    // backInStockHTML is the back-in-stock part of the product section.
    function backInStockHTML(settings) {
        var mode = settings.back_in_stock === "off" ? "off" : "";
        var shopOn = !!(settings.shop && settings.shop.back_in_stock === true);
        var w = settings.back_in_stock_waiting;
        var waiting = "";
        if (w) {
            waiting = '<small class="admin-form-hint">Waiting for this product: <strong data-stock-rules-waiting>' +
                esc(String(Number(w.confirmed) || 0)) + " waiting</strong>" +
                ((Number(w.pending) || 0) > 0 ? ", " + esc(String(Number(w.pending))) + " not confirmed yet" : "") + ".</small>";
        }
        return '<div class="admin-field"><label>Back-in-stock alert<select name="back_in_stock">' + optionsHTML(PRODUCT_BACK_IN_STOCK_CHOICES, mode) + "</select></label>" +
            '<small class="admin-form-hint">Shop setting: <strong data-stock-rules-shop-bis>' + (shopOn ? "On" : "Off") + "</strong>. Off hides the “Notify me” form for this product.</small>" +
            waiting + "</div>";
    }

    function productPayloadFromForm(form) {
        var mode = form.elements.backorders.value;
        if (mode !== "allow" && mode !== "refuse") {
            mode = "";
        }
        var limit = parseLimit(form.elements.backorder_limit.value);
        if (limit.error) {
            return { error: limit.error };
        }
        var display = form.elements.zero_stock_display ? form.elements.zero_stock_display.value : "";
        if (display !== "hide" && display !== "show_zero" && display !== "out_of_stock") {
            display = "";
        }
        var bis = form.elements.back_in_stock && form.elements.back_in_stock.value === "off" ? "off" : "";
        var track = form.elements.track_stock ? trackStockValue(form.elements.track_stock.value) : "";
        return { payload: { backorders: mode, backorder_limit: limit.value, zero_stock_display: display, back_in_stock: bis, track_stock: track } };
    }

    function messageHTML(text, isError) {
        if (!text) {
            return "";
        }
        return '<p role="' + (isError ? "alert" : "status") + '">' + esc(text) + "</p>";
    }

    function errorText(body, fallback) {
        if (body && body.error && body.error.message) {
            return body.error.message;
        }
        if (body && body.message) {
            return body.message;
        }
        return fallback;
    }

    // mountShopPage renders Settings → Inventory into container.
    function mountShopPage(container, api) {
        container.innerHTML = '<h2>Inventory Settings</h2>' +
            '<div class="settings-grid"><section><h3>Selling at zero stock</h3>' +
            '<div data-stock-settings-msg></div><form data-stock-settings-form class="admin-form"><p>Loading…</p></form>' +
            "</section></div>";
        var msg = container.querySelector("[data-stock-settings-msg]");
        var form = container.querySelector("[data-stock-settings-form]");
        api("/admin/stock-settings").then(function (body) {
            if (!body || body.error || !body.data) {
                form.innerHTML = messageHTML(errorText(body, "Failed to load inventory settings."), true);
                return;
            }
            form.innerHTML = shopFormHTML(body.data);
        }).catch(function (err) {
            form.innerHTML = messageHTML(errorText(err, "Failed to load inventory settings."), true);
        });
        form.addEventListener("submit", function (e) {
            e.preventDefault();
            if (!form.elements.backorders) {
                return;
            }
            api("/admin/stock-settings", { method: "PUT", body: JSON.stringify(shopPayloadFromForm(form)) }).then(function (body) {
                msg.innerHTML = body && body.error
                    ? messageHTML(errorText(body, "Save failed."), true)
                    : messageHTML("Saved.", false);
            }).catch(function (err) {
                msg.innerHTML = messageHTML(errorText(err, "Save failed."), true);
            });
        });
    }

    // mountProductSection renders the product "Stock rules" section into host.
    function mountProductSection(host, productID, api) {
        host.innerHTML = "<h3>Stock rules</h3><div data-stock-rules-msg></div><div data-stock-rules-body><p>Loading…</p></div>";
        var msg = host.querySelector("[data-stock-rules-msg]");
        var bodyEl = host.querySelector("[data-stock-rules-body]");
        var path = "/admin/products/" + encodeURIComponent(productID) + "/stock-settings";
        api(path).then(function (body) {
            if (!body || body.error || !body.data) {
                bodyEl.innerHTML = messageHTML(errorText(body, "Failed to load stock rules."), true);
                return;
            }
            bodyEl.innerHTML = productSectionHTML(body.data);
            var form = bodyEl.querySelector("[data-stock-rules-form]");
            form.addEventListener("submit", function (e) {
                e.preventDefault();
                var parsed = productPayloadFromForm(form);
                if (parsed.error) {
                    msg.innerHTML = messageHTML(parsed.error, true);
                    return;
                }
                api(path, { method: "PUT", body: JSON.stringify(parsed.payload) }).then(function (res) {
                    msg.innerHTML = res && res.error
                        ? messageHTML(errorText(res, "Save failed."), true)
                        : messageHTML("Stock rules saved.", false);
                }).catch(function (err) {
                    msg.innerHTML = messageHTML(errorText(err, "Save failed."), true);
                });
            });
        }).catch(function (err) {
            bodyEl.innerHTML = messageHTML(errorText(err, "Failed to load stock rules."), true);
        });
    }

    // quantityCellHTML shows a sellable quantity; a negative number is units
    // owed on backorder and is marked so it stands out in stock lists.
    function quantityCellHTML(n) {
        var q = Number(n) || 0;
        if (q < 0) {
            return '<span class="badge badge-danger" title="Units owed to customers (backorder)">' + esc(String(q)) + " (owed)</span>";
        }
        return esc(String(q));
    }

    var api = {
        esc: esc,
        shopFormHTML: shopFormHTML,
        shopPayloadFromForm: shopPayloadFromForm,
        parseLimit: parseLimit,
        productSectionHTML: productSectionHTML,
        productPayloadFromForm: productPayloadFromForm,
        mountShopPage: mountShopPage,
        mountProductSection: mountProductSection,
        quantityCellHTML: quantityCellHTML
    };

    root.ShopandaStockRulesAdminUI = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof window !== "undefined" ? window : global);
