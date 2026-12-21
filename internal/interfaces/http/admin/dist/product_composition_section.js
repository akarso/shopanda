// product_composition_section.js — Bundle and grouped product form sections (PR-1066).
// Loaded before admin.js. CommonJS-exported for Node tests.
// Bundle mode fields are core product fields (pricing_mode, stock_mode,
// explode_order_lines) collected by collectProductPayload when type is bundle.
// Component and member links use their own admin routes and are edit-only.
(function (root) {
    // Components and members must be leaf products; the add grid passes
    // them as one comma-separated type filter (PR-1947).
    var LEAF_TYPES = ["simple", "virtual", "downloadable"];
    var LEAF_TYPE_FILTER = LEAF_TYPES.join(",");
    var SECTION_BUNDLE = "bundle";
    var SECTION_GROUPED = "grouped";
    var MODE_OPTIONS = ["fixed", "dynamic"];

    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function field(raw, snake, pascal) {
        if (!raw) {
            return undefined;
        }
        if (raw[snake] != null) {
            return raw[snake];
        }
        if (raw[pascal] != null) {
            return raw[pascal];
        }
        return undefined;
    }

    function modesFromProduct(product) {
        var pricing = field(product, "pricingMode", "pricing_mode");
        if (pricing == null) {
            pricing = field(product, "PricingMode", "PricingMode");
        }
        if (product && pricing == null && product.pricing_mode == null && product.PricingMode != null) {
            pricing = product.PricingMode;
        }
        var stock = product && (product.stockMode != null ? product.stockMode : (product.stock_mode != null ? product.stock_mode : product.StockMode));
        var explode = false;
        if (product) {
            if (product.explodeOrderLines != null) {
                explode = !!product.explodeOrderLines;
            } else if (product.explode_order_lines != null) {
                explode = !!product.explode_order_lines;
            } else if (product.ExplodeOrderLines != null) {
                explode = !!product.ExplodeOrderLines;
            }
        }
        return {
            pricing_mode: String(pricing || "fixed"),
            stock_mode: String(stock || "fixed"),
            explode_order_lines: !!explode
        };
    }

    function explodeEnabled(pricing, stock) {
        return pricing === "dynamic" && stock === "dynamic";
    }

    function selectOptions(selected) {
        var html = "";
        for (var i = 0; i < MODE_OPTIONS.length; i++) {
            var value = MODE_OPTIONS[i];
            html += '<option value="' + value + '"' + (value === selected ? " selected" : "") + ">" + value + "</option>";
        }
        return html;
    }

    function renderBundleModesHTML(modes) {
        modes = modes || modesFromProduct(null);
        var enabled = explodeEnabled(modes.pricing_mode, modes.stock_mode);
        var checked = enabled && modes.explode_order_lines ? " checked" : "";
        var disabled = enabled ? "" : " disabled";
        return '' +
            '<div class="product-bundle-modes admin-form">' +
            '<label>Pricing mode<select id="product-bundle-pricing-mode">' + selectOptions(modes.pricing_mode) + "</select></label>" +
            '<label>Stock mode<select id="product-bundle-stock-mode">' + selectOptions(modes.stock_mode) + "</select></label>" +
            '<label><input type="checkbox" id="product-bundle-explode-order-lines"' + checked + disabled + "> Explode order lines</label>" +
            '<p class="settings-scope-note">Explode order lines is available only when pricing and stock are both dynamic. These fields save with the product.</p>' +
            "</div>";
    }

    function renderBundleSectionHTML(modes, isEdit) {
        var html = renderBundleModesHTML(modes);
        if (!isEdit) {
            html += '<p class="settings-scope-note">Save the product to add bundle components.</p>';
            return html;
        }
        html += '<div data-bundle-picker></div>';
        return html;
    }

    function renderGroupedSectionHTML(isEdit) {
        if (!isEdit) {
            return '<p class="settings-scope-note">Save the product to add grouped members.</p>';
        }
        return '<div data-grouped-picker></div>';
    }

    function collectModes(root, productType) {
        if (String(productType || "") !== "bundle") {
            return null;
        }
        if (!root || typeof root.querySelector !== "function") {
            return null;
        }
        var pricing = root.querySelector("#product-bundle-pricing-mode");
        var stock = root.querySelector("#product-bundle-stock-mode");
        if (!pricing || !stock) {
            return null;
        }
        var pricingVal = pricing.value || "fixed";
        var stockVal = stock.value || "fixed";
        var explodeEl = root.querySelector("#product-bundle-explode-order-lines");
        var explode = false;
        if (explodeEl && explodeEnabled(pricingVal, stockVal)) {
            explode = !!explodeEl.checked;
        }
        return {
            pricing_mode: pricingVal,
            stock_mode: stockVal,
            explode_order_lines: explode
        };
    }

    function syncExplodeControl(pricingEl, stockEl, explodeEl) {
        if (!pricingEl || !stockEl || !explodeEl) {
            return;
        }
        var enabled = explodeEnabled(pricingEl.value, stockEl.value);
        explodeEl.disabled = !enabled;
        if (!enabled) {
            explodeEl.checked = false;
        }
    }

    function bindBundleModes(root) {
        if (!root || typeof root.querySelector !== "function") {
            return;
        }
        var pricing = root.querySelector("#product-bundle-pricing-mode");
        var stock = root.querySelector("#product-bundle-stock-mode");
        var explode = root.querySelector("#product-bundle-explode-order-lines");
        function refresh() {
            syncExplodeControl(pricing, stock, explode);
        }
        if (pricing && pricing.addEventListener) {
            pricing.addEventListener("change", refresh);
        }
        if (stock && stock.addEventListener) {
            stock.addEventListener("change", refresh);
        }
        refresh();
    }

    function bundleAssignmentRequest(parentID, componentID, checked, quantity, required) {
        if (checked) {
            var qty = parseInt(quantity, 10);
            if (!qty || qty < 1) {
                qty = 1;
            }
            return {
                method: "POST",
                path: "/admin/products/" + encodeURIComponent(parentID) + "/bundle-components",
                body: {
                    component_product_id: componentID,
                    quantity: qty,
                    required: !!required
                }
            };
        }
        return {
            method: "DELETE",
            path: "/admin/products/" + encodeURIComponent(parentID) + "/bundle-components/" + encodeURIComponent(componentID),
            body: null
        };
    }

    function groupedAssignmentRequest(parentID, memberID, checked) {
        if (checked) {
            return {
                method: "POST",
                path: "/admin/products/" + encodeURIComponent(parentID) + "/grouped-members",
                body: { member_product_id: memberID }
            };
        }
        return {
            method: "DELETE",
            path: "/admin/products/" + encodeURIComponent(parentID) + "/grouped-members/" + encodeURIComponent(memberID),
            body: null
        };
    }

    function rowLabel(row, idKey) {
        return String(row.name || row.slug || row[idKey] || "");
    }

    function productCellHTML(row, idKey) {
        return "<td><strong>" + esc(rowLabel(row, idKey)) + "</strong>" +
            (row.slug ? ' <span class="settings-scope-note">/' + esc(row.slug) + "</span>" : "") + "</td>";
    }

    // renderBundleChosenHTML lists the bundle's components with quantity,
    // required and Remove (PR-1947). Changes save at once.
    function renderBundleChosenHTML(rows, canWrite) {
        rows = rows || [];
        if (!rows.length) {
            return '<p class="settings-scope-note">No components yet.</p>';
        }
        var dis = canWrite ? "" : " disabled";
        var html = '<table class="admin-table"><thead><tr><th scope="col">Product</th><th scope="col">Type</th>' +
            '<th scope="col">Qty</th><th scope="col">Required</th>' + (canWrite ? '<th scope="col"></th>' : "") + "</tr></thead><tbody>";
        for (var i = 0; i < rows.length; i++) {
            var row = rows[i] || {};
            var id = esc(row.component_product_id || "");
            var label = esc(rowLabel(row, "component_product_id"));
            html += "<tr>" + productCellHTML(row, "component_product_id") + "<td>" + esc(row.type) + "</td>" +
                '<td><input type="number" min="1" max="9999" data-bundle-qty="' + id + '" value="' + esc(String(row.quantity || 1)) +
                '" aria-label="Quantity of ' + label + '"' + dis + "></td>" +
                '<td><input type="checkbox" data-bundle-required="' + id + '" aria-label="' + label + ' is required"' +
                (row.required !== false ? " checked" : "") + dis + "></td>" +
                (canWrite ? '<td><button type="button" class="admin-button-danger" data-bundle-remove="' + id + '">Remove</button></td>' : "") +
                "</tr>";
        }
        return html + "</tbody></table>";
    }

    // renderGroupedChosenHTML lists the grouped product's members with Remove.
    function renderGroupedChosenHTML(rows, canWrite) {
        rows = rows || [];
        if (!rows.length) {
            return '<p class="settings-scope-note">No members yet.</p>';
        }
        var html = '<table class="admin-table"><thead><tr><th scope="col">Product</th><th scope="col">Type</th>' +
            (canWrite ? '<th scope="col"></th>' : "") + "</tr></thead><tbody>";
        for (var i = 0; i < rows.length; i++) {
            var row = rows[i] || {};
            html += "<tr>" + productCellHTML(row, "member_product_id") + "<td>" + esc(row.type) + "</td>" +
                (canWrite ? '<td><button type="button" class="admin-button-danger" data-grouped-remove="' + esc(row.member_product_id || "") + '">Remove</button></td>' : "") +
                "</tr>";
        }
        return html + "</tbody></table>";
    }

    // pickerBodyHTML is the chosen table slot and, with write access, the
    // grid that adds leaf products.
    function pickerBodyHTML(kind, canWrite, noun, addNote) {
        var html = '<div class="product-' + kind + '-picker">';
        if (!canWrite) {
            html += '<p class="settings-scope-note">Your account can view ' + noun + "s but cannot change them without products write access.</p>";
        }
        html += "<p data-" + kind + "-msg></p>";
        html += "<div data-" + kind + "-chosen><p>Loading…</p></div>";
        if (canWrite) {
            html += "<h4>Add " + noun + "s</h4>" +
                '<p class="settings-scope-note">Only simple, virtual and downloadable products can be added. Products already added are marked.' +
                (addNote ? " " + addNote : "") + "</p>" +
                "<div data-" + kind + "-grid></div>";
        }
        return html + "</div>";
    }

    function renderBundlePickerBody(canWrite) {
        return pickerBodyHTML("bundle", canWrite, "component", "New components start at quantity 1 and required; change that in the table.");
    }

    function renderGroupedPickerBody(canWrite) {
        return pickerBodyHTML("grouped", canWrite, "member", "");
    }

    function bindBundleRows(slot, ctx) {
        function save(id) {
            var qtyEl = slot.querySelector('[data-bundle-qty="' + id + '"]');
            var reqEl = slot.querySelector('[data-bundle-required="' + id + '"]');
            var req = bundleAssignmentRequest(ctx.productID, id, true, qtyEl ? qtyEl.value : 1, reqEl ? reqEl.checked : true);
            ctx.send(req).then(function (body) {
                if (body && body.error) {
                    return ctx.fail(body);
                }
                if (qtyEl) {
                    qtyEl.value = String(req.body.quantity);
                }
                ctx.setMessage("Component saved", false);
            }).catch(function () {
                return ctx.fail(null);
            });
        }
        Array.prototype.forEach.call(slot.querySelectorAll("[data-bundle-qty]"), function (el) {
            el.addEventListener("change", function () { save(el.getAttribute("data-bundle-qty")); });
        });
        Array.prototype.forEach.call(slot.querySelectorAll("[data-bundle-required]"), function (el) {
            el.addEventListener("change", function () { save(el.getAttribute("data-bundle-required")); });
        });
        Array.prototype.forEach.call(slot.querySelectorAll("[data-bundle-remove]"), function (el) {
            el.addEventListener("click", function () {
                ctx.remove(bundleAssignmentRequest(ctx.productID, el.getAttribute("data-bundle-remove"), false), "Component removed");
            });
        });
    }

    function bindGroupedRows(slot, ctx) {
        Array.prototype.forEach.call(slot.querySelectorAll("[data-grouped-remove]"), function (el) {
            el.addEventListener("click", function () {
                ctx.remove(groupedAssignmentRequest(ctx.productID, el.getAttribute("data-grouped-remove"), false), "Member removed");
            });
        });
    }

    // bindChosenPicker renders the chosen rows and mounts the shared product
    // grid (PR-1918) under them, limited to leaf types; chosen products are
    // marked in the grid (PR-1947). Returns {reload} or null.
    function bindChosenPicker(container, opts, cfg) {
        opts = opts || {};
        var host = container && container.querySelector ? container.querySelector("[data-" + cfg.kind + "-picker]") : null;
        if (!host || !opts.productID || typeof opts.api !== "function") {
            return null;
        }
        if (host.getAttribute("data-composition-picker-bound") === "1") {
            return null;
        }
        host.setAttribute("data-composition-picker-bound", "1");
        var canWrite = !!opts.canWrite;
        var rows = [];
        var grid = null;
        var listPath = "/admin/products/" + encodeURIComponent(opts.productID) + "/" + cfg.route;
        host.innerHTML = cfg.bodyHTML(canWrite);

        function setMessage(text, isError) {
            var el = host.querySelector("[data-" + cfg.kind + "-msg]");
            if (el) {
                el.innerHTML = text ? "<span" + (isError ? ' role="alert"' : "") + ">" + esc(text) + "</span>" : "";
            }
        }
        function send(req) {
            var options = { method: req.method };
            if (req.body) {
                options.body = JSON.stringify(req.body);
            }
            return opts.api(req.path, options);
        }
        function isChosen(id) {
            for (var i = 0; i < rows.length; i++) {
                if (String(rows[i][cfg.idKey]) === String(id)) {
                    return true;
                }
            }
            return false;
        }
        function loadChosen() {
            var slot = host.querySelector("[data-" + cfg.kind + "-chosen]");
            function failSlot(message) {
                if (slot) {
                    slot.innerHTML = '<p role="alert">' + esc(message || cfg.loadError) + "</p>";
                }
            }
            return opts.api(listPath).then(function (body) {
                if (!body || body.error) {
                    failSlot(body && body.error && body.error.message);
                    return;
                }
                rows = (body.data && body.data[cfg.rowsKey]) || [];
                if (slot) {
                    slot.innerHTML = cfg.chosenHTML(rows, canWrite);
                    if (canWrite) {
                        cfg.bindRows(slot, ctx);
                    }
                }
            }).catch(function (err) {
                failSlot(err && err.message);
            });
        }
        function reload() {
            return loadChosen().then(function () {
                return grid ? grid.reload() : undefined;
            });
        }
        function fail(body) {
            var message = (body && body.error && body.error.message) || "Save failed";
            return reload().then(function () {
                setMessage(message, true);
            });
        }
        var ctx = {
            productID: opts.productID,
            send: send,
            setMessage: setMessage,
            fail: fail,
            remove: function (req, doneText) {
                send(req).then(function (body) {
                    if (body && body.error) {
                        return fail(body);
                    }
                    return reload().then(function () {
                        setMessage(doneText, false);
                    });
                }).catch(function () {
                    return fail(null);
                });
            }
        };

        loadChosen().then(function () {
            var gridHost = host.querySelector("[data-" + cfg.kind + "-grid]");
            // The grid slot exists only with write access (pickerBodyHTML).
            if (!gridHost) {
                return;
            }
            var picker = root.ShopandaProductGridPicker;
            if (!picker) {
                gridHost.innerHTML = '<p role="alert">The product grid could not be loaded.</p>';
                return;
            }
            var lastError = "";
            grid = picker.mount({
                host: gridHost,
                api: opts.api,
                base: { type: LEAF_TYPE_FILTER },
                prefix: cfg.kind + "-add",
                actionLabel: "Add selected",
                emptyText: "No simple, virtual or downloadable products match.",
                marked: function (id) {
                    return isChosen(id) ? "Added" : "";
                },
                onAction: function (id) {
                    return send(cfg.addRequest(opts.productID, id)).then(function (body) {
                        if (body && body.error) {
                            lastError = body.error.message || "";
                            return false;
                        }
                        return true;
                    });
                },
                onDone: function (ok, failed) {
                    var text = "Added " + ok + " " + cfg.noun + (ok === 1 ? "" : "s") + ".";
                    if (failed) {
                        text += " " + failed + " could not be added and stay selected." + (lastError ? " " + lastError : "");
                    }
                    lastError = "";
                    reload().then(function () {
                        setMessage(text, failed > 0);
                    });
                }
            });
        });
        return { reload: reload };
    }

    function bindBundlePicker(container, opts) {
        return bindChosenPicker(container, opts, {
            kind: "bundle",
            noun: "component",
            route: "bundle-components",
            rowsKey: "components",
            idKey: "component_product_id",
            loadError: "Failed to load components",
            bodyHTML: renderBundlePickerBody,
            chosenHTML: renderBundleChosenHTML,
            bindRows: bindBundleRows,
            addRequest: function (parentID, id) {
                return bundleAssignmentRequest(parentID, id, true, 1, true);
            }
        });
    }

    function bindGroupedPicker(container, opts) {
        return bindChosenPicker(container, opts, {
            kind: "grouped",
            noun: "member",
            route: "grouped-members",
            rowsKey: "members",
            idKey: "member_product_id",
            loadError: "Failed to load members",
            bodyHTML: renderGroupedPickerBody,
            chosenHTML: renderGroupedChosenHTML,
            bindRows: bindGroupedRows,
            addRequest: function (parentID, id) {
                return groupedAssignmentRequest(parentID, id, true);
            }
        });
    }

    var api = {
        LEAF_TYPES: LEAF_TYPES,
        LEAF_TYPE_FILTER: LEAF_TYPE_FILTER,
        SECTION_BUNDLE: SECTION_BUNDLE,
        SECTION_GROUPED: SECTION_GROUPED,
        modesFromProduct: modesFromProduct,
        explodeEnabled: explodeEnabled,
        renderBundleModesHTML: renderBundleModesHTML,
        renderBundleSectionHTML: renderBundleSectionHTML,
        renderGroupedSectionHTML: renderGroupedSectionHTML,
        collectModes: collectModes,
        syncExplodeControl: syncExplodeControl,
        bindBundleModes: bindBundleModes,
        bundleAssignmentRequest: bundleAssignmentRequest,
        groupedAssignmentRequest: groupedAssignmentRequest,
        renderBundleChosenHTML: renderBundleChosenHTML,
        renderGroupedChosenHTML: renderGroupedChosenHTML,
        renderBundlePickerBody: renderBundlePickerBody,
        renderGroupedPickerBody: renderGroupedPickerBody,
        bindBundlePicker: bindBundlePicker,
        bindGroupedPicker: bindGroupedPicker
    };

    root.ShopandaProductCompositionSection = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
