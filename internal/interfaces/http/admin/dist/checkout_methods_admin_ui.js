// checkout_methods_admin_ui.js — shipping/payment method settings (PR-2006).
// Pure render and parse helpers for /admin/checkout-methods, plus a DOM-free
// controller that owns the load/switch/edit/save flow. No DOM required.
(function (root) {
    "use strict";

    var MAX_SORT = 2147483647;

    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/"/g, "&quot;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;");
    }

    // The whole system counts amounts in hundredths (storefront prices, invoices
    // and the rest of the admin all divide by 100); the backend has no per-currency
    // exponent. Money here follows that convention. opts.exponent exists so the
    // single place changes when the API starts exposing one; browser currency data
    // is deliberately not used, since it could disagree with the server.
    var DEFAULT_EXPONENT = 2;

    function expOf(opts) {
        return opts && opts.exponent != null ? opts.exponent : DEFAULT_EXPONENT;
    }

    // parseMoneyInput turns "7,00", "7.5" or "7" into minor units for the currency
    // exponent (default 2: 700, 750, 700). Returns null for anything else
    // (negative, too many decimals, text, beyond the safe integer range).
    function parseMoneyInput(input, exponent) {
        var exp = exponent == null ? 2 : exponent;
        var s = String(input == null ? "" : input).trim();
        var m = /^(\d+)(?:[.,](\d+))?$/.exec(s);
        if (!m || (m[2] || "").length > exp) {
            return null;
        }
        var minor = Number(m[1] + ((m[2] || "") + "0".repeat(exp)).slice(0, exp));
        return Number.isSafeInteger(minor) ? minor : null;
    }

    function formatMoneyInput(minor, exponent) {
        var exp = exponent == null ? 2 : exponent;
        return (Number(minor) / Math.pow(10, exp)).toFixed(exp);
    }

    // parseCountries reads a comma list of ISO codes. Codes outside a non-empty sellTo
    // are reported in outside (a warning: the server does not check them against zones).
    // Empty input is a valid empty list.
    function parseCountries(input, sellTo) {
        var tokens = String(input == null ? "" : input).split(/[\s,;]+/).filter(Boolean);
        var codes = [];
        var outside = [];
        for (var i = 0; i < tokens.length; i++) {
            var code = tokens[i].toUpperCase();
            if (code === "UK") {
                code = "GB";
            }
            if (!/^[A-Z]{2}$/.test(code)) {
                return { codes: null, error: "Invalid country code: " + tokens[i] };
            }
            if (Array.isArray(sellTo) && sellTo.length > 0 && sellTo.indexOf(code) < 0 && outside.indexOf(code) < 0) {
                outside.push(code);
            }
            if (codes.indexOf(code) < 0) {
                codes.push(code);
            }
        }
        return { codes: codes, error: "", outside: outside };
    }

    function layerOf(method, storeID) {
        return (storeID ? method.store : method.global) || null;
    }

    function isSet(layer, key, common) {
        if (!layer) {
            return false;
        }
        if (common) {
            return layer[key] !== undefined && layer[key] !== null;
        }
        return !!layer.fields && layer.fields[key] !== undefined && layer.fields[key] !== null;
    }

    function toRaw(type, value, exp) {
        if (value === undefined || value === null) {
            return type === "bool" ? false : "";
        }
        if (type === "money") {
            return formatMoneyInput(value, exp);
        }
        if (type === "countries") {
            return value.join(", ");
        }
        return type === "bool" ? !!value : String(value);
    }

    var COMMON = [
        { key: "enabled", label: "Enabled", type: "bool" },
        { key: "title", label: "Title", type: "string" },
        { key: "sort_order", label: "Sort order", type: "sort" },
        { key: "allowed_countries", label: "Only these countries (empty = all countries you sell to)", type: "countries" },
        { key: "min_order_total", label: "Minimum order total", type: "money", storeOnly: true },
        { key: "max_order_total", label: "Maximum order total", type: "money", storeOnly: true }
    ];

    // fieldModel lists the fields of one method at the active scope.
    // opts: { storeID, currency, exponent }. Used by rendering and payload building.
    function fieldModel(method, opts) {
        opts = opts || {};
        var storeID = opts.storeID || "";
        var exp = expOf(opts);
        var layer = layerOf(method, storeID);
        var effective = method.effective || {};
        var out = [];

        COMMON.forEach(function (c) {
            if (c.storeOnly && !storeID) {
                return;
            }
            var set = isSet(layer, c.key, true);
            var value = set ? layer[c.key] : effective[c.key];
            out.push({
                key: c.key, label: c.label, type: c.type, common: true, readOnly: false,
                inheritable: !!storeID, layerSet: set, initial: toRaw(c.type, value, exp),
                suffix: c.type === "money" && storeID ? (opts.currency || "") : ""
            });
        });

        var fields = (method.schema && method.schema.fields) || [];
        fields.forEach(function (f) {
            var effFields = effective.fields || {};
            if (f.secret) {
                var st = (method.secrets || {})[f.key] || {};
                out.push({ key: f.key, label: f.label || f.key, type: "secret", common: false, readOnly: true,
                    secret: true, envVar: st.env_var || "", envSet: !!st.set, description: f.description || "" });
                return;
            }
            var set = isSet(layer, f.key, false);
            var value = set ? layer.fields[f.key] : effFields[f.key];
            var entry = {
                key: f.key, label: f.label || f.key, type: f.type, common: false, readOnly: false, note: "",
                inheritable: !!storeID && f.scope === "store", layerSet: set, options: f.options || [],
                description: f.description || "", initial: toRaw(f.type, value, exp),
                suffix: f.type === "money" && storeID ? (opts.currency || "") : ""
            };
            if (storeID && f.scope === "global") {
                entry.readOnly = true;
                entry.note = "Set in default scope. Use \"Edit default settings for all stores\" above the table.";
            } else if (!storeID && f.type === "money") {
                // Amounts are per store; a stale stored default can only be removed.
                entry.readOnly = true;
                entry.note = "Amount is set per store. Select a store in the header switcher.";
                if (set) {
                    entry.clearOnly = true;
                    entry.note = "A default amount is stored but unused. Amounts are set per store.";
                }
            }
            out.push(entry);
        });
        return out;
    }

    function inputHTML(f, id) {
        var disabled = f.readOnly ? " disabled" : "";
        var name = ' name="' + esc(f.key) + '" id="' + esc(id) + '" data-method-field="' + esc(f.key) + '"';
        if (f.type === "bool") {
            return '<input type="checkbox"' + name + (f.initial ? " checked" : "") + disabled + ">";
        }
        if (f.type === "text") {
            return "<textarea" + name + disabled + ">" + esc(f.initial) + "</textarea>";
        }
        if (f.type === "select") {
            var blank = f.initial === "" ? '<option value="" selected>—</option>' : "";
            var opts = blank + f.options.map(function (o) {
                return '<option value="' + esc(o) + '"' + (o === f.initial ? " selected" : "") + ">" + esc(o) + "</option>";
            }).join("");
            return "<select" + name + disabled + ">" + opts + "</select>";
        }
        var type = (f.type === "int" || f.type === "sort") ? "number" : "text";
        var extra = f.type === "int" ? ' min="0" step="1"' : (f.type === "sort" ? ' step="1"' : "");
        var mode = f.type === "money" ? ' inputmode="decimal"' : "";
        return '<input type="' + type + '"' + name + extra + mode + ' value="' + esc(f.initial) + '"' + disabled + ">";
    }

    // methodEditFormHTML renders the inline editor. opts adds sellToUnknown when
    // the shipping zones could not be read (country codes are then checked by the server).
    function methodEditFormHTML(method, opts) {
        opts = opts || {};
        var model = fieldModel(method, opts);
        var html = '<form class="checkout-method-form admin-form" data-method-form="' + esc(method.code) + '"><div data-method-form-msg aria-live="polite"></div><fieldset data-method-fields>';
        model.forEach(function (f) {
            var id = "cm-" + method.code + "-" + f.key;
            if (f.secret) {
                html += '<p class="admin-form-hint"><strong>' + esc(f.label) + ":</strong> Set in environment: " +
                    (f.envSet ? "yes" : "no") + (f.envVar ? " (<code>" + esc(f.envVar) + "</code>)" : "") +
                    (f.envSet ? "" : " <strong>Not set in the environment. Ask your technical operator.</strong>") + "</p>";
                return;
            }
            html += '<div class="form-row admin-field"><label for="' + esc(id) + '">' + esc(f.label) +
                (f.suffix ? " (" + esc(f.suffix) + ")" : "") + "</label> " + inputHTML(f, id);
            if (f.inheritable) {
                html += ' <label class="inline"><input type="checkbox" data-method-inherit="' + esc(f.key) + '" data-method-lock' +
                    ' aria-label="Use default for ' + esc(f.label) + '"' + (f.layerSet ? "" : " checked") + "> Use default</label>";
            } else if (f.clearOnly) {
                html += ' <label class="inline"><input type="checkbox" data-method-inherit="' + esc(f.key) + '"' +
                    ' aria-label="Remove stored default for ' + esc(f.label) + '"> Remove stored amount</label>';
            }
            if (f.note) {
                html += ' <span class="admin-form-hint">' + esc(f.note) + "</span>";
            } else if (f.key === "allowed_countries" && opts.sellToUnknown && opts.sellToHint) {
                html += ' <span class="admin-form-hint">' + esc(opts.sellToHint) + "</span>";
            } else if (f.description) {
                html += ' <span class="admin-form-hint">' + esc(f.description) + "</span>";
            }
            if (f.type === "money" && !f.readOnly) {
                html += ' <span class="admin-form-hint">Amount with two decimals, e.g. 7,00.</span>';
            }
            html += "</div>";
        });
        html += '</fieldset><p><button type="submit" data-method-save>Save</button> <button type="button" data-method-force hidden>Save anyway</button> <button type="button" data-method-cancel="' + esc(method.code) + '">Cancel</button></p></form>';
        return html;
    }

    // methodsTableHTML: opts { storeID, emptyText, lockSwitches }.
    function scopeSwitchHTML(opts) {
        if (opts.inDefaultScope) {
            return '<p role="status" class="settings-scope-banner"><strong>Default settings for all stores.</strong> Changes here apply to every store that has no override of its own.' +
                (opts.canSwitchScope ? ' <button type="button" data-method-scope="store">Back to this store</button>' : "") + "</p>";
        }
        return opts.canSwitchScope
            ? '<p class="admin-form-hint"><button type="button" data-method-scope="default">Edit default settings for all stores</button></p>'
            : "";
    }

    function methodsTableHTML(methods, opts) {
        return scopeSwitchHTML(opts || {}) + methodsTableOnlyHTML(methods, opts);
    }

    // freeWithoutCountries: the free shipping method lists no countries. With no
    // minimum order total too, every order ships free (PR-2116). The minimum is
    // set per store, so only a store view can tell.
    function freeWithoutCountries(m) {
        var eff = (m && m.effective) || {};
        return !!m && m.code === "free_shipping" && !(eff.allowed_countries && eff.allowed_countries.length > 0);
    }

    function freeForEveryOrder(m, eff, storeID) {
        return !!storeID && freeWithoutCountries(m) && !!eff.enabled && !eff.min_order_total;
    }

    var FREE_FOR_EVERY_ORDER = "Free shipping is on with no minimum order total and no country list, so every order in this store ships free. " +
        "Edit it to set a minimum order total or countries, or switch it off.";

    function methodsTableOnlyHTML(methods, opts) {
        opts = opts || {};
        var warnFree = false;
        var html = '<table class="admin-table admin-table-list"><thead><tr>' +
            "<th>On</th><th>Title</th><th>Code</th><th>Sort order</th><th>Status</th><th>Actions</th></tr></thead><tbody>";
        if (!methods || methods.length === 0) {
            return html + '<tr><td colspan="6" class="empty-state">' + esc(opts.emptyText || "No methods.") + "</td></tr></tbody></table>";
        }
        methods.forEach(function (m) {
            var eff = m.effective || {};
            var title = eff.title || m.title_default || m.code;
            var locked = !m.registered || opts.lockSwitches;
            var badges = "";
            if (!m.registered) {
                badges += '<span class="badge badge-muted">not installed</span>';
            } else if (opts.storeID && hasOverrides(m.store)) {
                badges += '<span class="badge badge-accent">store override</span>';
            }
            if (m.registered && freeForEveryOrder(m, eff, opts.storeID)) {
                badges += ' <span class="badge badge-warning">free for every order</span>';
                warnFree = true;
            }
            html += '<tr data-method-code="' + esc(m.code) + '"><td>' +
                '<input type="checkbox" data-method-switch="' + esc(m.code) + '"' + (eff.enabled ? " checked" : "") + (locked ? " disabled" : "") + (m.registered ? "" : " data-method-fixed") +
                ' aria-label="Enable ' + esc(title) + '"></td>' +
                "<td>" + esc(title) + "</td><td><code>" + esc(m.code) + "</code></td><td>" + esc(eff.sort_order) + "</td><td>" + badges + "</td><td>" +
                (m.registered ? '<button type="button" data-method-edit="' + esc(m.code) + '" aria-label="Edit ' + esc(title) + '">Edit</button>' : "") +
                "</td></tr>";
        });
        html += "</tbody></table>";
        if (warnFree) {
            html += '<p role="status" class="settings-scope-note">' + esc(FREE_FOR_EVERY_ORDER) + "</p>";
        }
        return html;
    }

    // hasOverrides reports whether a store row overrides anything at all.
    function hasOverrides(layer) {
        if (!layer) {
            return false;
        }
        var common = ["enabled", "title", "sort_order", "allowed_countries", "min_order_total", "max_order_total"];
        for (var i = 0; i < common.length; i++) {
            if (layer[common[i]] !== undefined && layer[common[i]] !== null) {
                return true;
            }
        }
        return !!layer.fields && Object.keys(layer.fields).length > 0;
    }

    function same(type, a, b) {
        return type === "bool" ? !!a === !!b : String(a).trim() === String(b).trim();
    }

    function parseValue(f, raw, sellTo, exp) {
        var text = String(raw == null ? "" : raw).trim();
        switch (f.type) {
            case "bool":
                return { ok: true, value: !!raw };
            case "money": {
                var minor = parseMoneyInput(text, exp);
                return minor === null
                    ? { ok: false, error: f.label + " must be an amount" + (exp > 0 ? " with at most " + exp + " decimals." : " without decimals.") }
                    : { ok: true, value: minor };
            }
            case "int": {
                var n = /^\d+$/.test(text) ? Number(text) : NaN;
                return Number.isSafeInteger(n) ? { ok: true, value: n } : { ok: false, error: f.label + " must be a whole number." };
            }
            case "sort": {
                var k = /^-?\d+$/.test(text) ? Number(text) : NaN;
                return Number.isSafeInteger(k) && Math.abs(k) <= MAX_SORT
                    ? { ok: true, value: k } : { ok: false, error: f.label + " must be a whole number up to " + MAX_SORT + "." };
            }
            case "countries": {
                var r = parseCountries(text, sellTo);
                return r.error ? { ok: false, error: r.error } : { ok: true, value: r.codes, outside: r.outside };
            }
            case "select":
                return f.options.indexOf(text) >= 0 ? { ok: true, value: text } : { ok: false, error: f.label + " has an invalid choice." };
            default:
                return { ok: true, value: text };
        }
    }

    // buildUpdatePayload turns form state into a PUT body.
    // state: { values: {key: string|bool}, inherit: {key: bool} }
    // opts: { storeID, currency, exponent, sellTo }. Returns { payload, errors, nothing }.
    // Secret and read-only fields are never sent (a stored default amount can only be removed).
    function buildUpdatePayload(method, state, opts) {
        opts = opts || {};
        var storeID = opts.storeID || "";
        var exp = expOf(opts);
        var layer = layerOf(method, storeID);
        var values = {};
        var inherit = [];
        var errors = [];
        var warnings = [];

        fieldModel(method, opts).forEach(function (f) {
            if (f.secret) {
                return;
            }
            var wantsInherit = !!(state.inherit && state.inherit[f.key]);
            if (f.clearOnly) {
                if (wantsInherit) {
                    inherit.push(f.key);
                }
                return;
            }
            if (f.readOnly) {
                return;
            }
            var raw = state.values ? state.values[f.key] : undefined;
            if (raw === undefined) {
                raw = f.initial;
            }
            if (f.inheritable && wantsInherit) {
                if (f.layerSet) {
                    inherit.push(f.key);
                }
                return;
            }
            // Unchecking "Use default" on an unset store field is an explicit override.
            var forceSend = f.inheritable && !f.layerSet && !!state.inherit && state.inherit[f.key] === false;
            if (same(f.type, raw, f.initial) && !forceSend) {
                return;
            }
            var empty = f.type !== "bool" && f.type !== "countries" && String(raw).trim() === "";
            if (empty) {
                if (f.layerSet) {
                    inherit.push(f.key);
                }
                return;
            }
            var parsed = parseValue(f, raw, opts.sellTo, exp);
            if (!parsed.ok) {
                errors.push({ key: f.key, message: parsed.error });
                return;
            }
            if (parsed.outside && parsed.outside.length > 0) {
                warnings.push(parsed.outside.join(", ") + (parsed.outside.length > 1 ? " are" : " is") + " not in your shipping zones.");
            }
            values[f.key] = parsed.value;
        });

        if (values.min_order_total != null && values.max_order_total != null && values.min_order_total > values.max_order_total) {
            errors.push({ key: "min_order_total", message: "Minimum order total cannot exceed the maximum." });
        }
        if (errors.length > 0) {
            return { payload: null, errors: errors, warnings: warnings, nothing: false };
        }
        if (Object.keys(values).length === 0 && inherit.length === 0) {
            return { payload: null, errors: [], warnings: [], nothing: true };
        }
        var payload = { revision: layer && layer.revision ? layer.revision : 0 };
        if (Object.keys(values).length > 0) {
            payload.values = values;
        }
        if (inherit.length > 0) {
            payload.inherit = inherit;
        }
        return { payload: payload, errors: [], warnings: warnings, nothing: false };
    }

    // switchPayload builds the immediate save for the on/off switch.
    function switchPayload(method, enabled, storeID) {
        var layer = layerOf(method, storeID || "");
        return { revision: layer && layer.revision ? layer.revision : 0, values: { enabled: !!enabled } };
    }

    function isStale(body) {
        return !!(body && body.error && body.error.code === "precondition_failed");
    }

    function saveErrorMessage(body, fallback) {
        if (isStale(body)) {
            return "These settings were changed elsewhere. They were reloaded; review and try again.";
        }
        var err = body && body.error;
        return (err && err.message) || fallback || "Failed to save.";
    }

    // thrownMessage maps request failures to fixed texts; raw error text never reaches admins.
    // request wraps an API call so failures of the request itself are told apart from
    // bugs in this module's own code.
    function tagRequest(promise) {
        return promise.catch(function (err) {
            if (err && typeof err === "object") {
                try { err.requestFailed = true; } catch (e) { /* frozen error: treated as own-code */ }
            }
            throw err;
        });
    }

    function thrownMessage(err, fallback) {
        if (!err || err.requestFailed !== true) {
            return "Something went wrong. Reload the page and try again.";
        }
        var text = err && err.message ? String(err.message) : "";
        if (text === "unauthorized") {
            return "Your session expired. Sign in again to continue.";
        }
        if (err && err.name === "SyntaxError") {
            return "The server returned an unexpected response. Try again in a moment.";
        }
        if (err && err.name === "TypeError") {
            return "Could not reach the server. Check your connection and try again.";
        }
        return fallback;
    }

    // createController owns the load, switch, edit and save flow without touching the DOM.
    //   deps.api(url, options) -> Promise<body>   (rejects on network errors)
    //   deps.kind, deps.scope {storeID, currency}, deps.emptyText
    //   deps.zonesURL (optional): zones to validate country codes against; deps.zoneHint:
    //              text shown when they could not be read
    //   deps.view: renderTable(html), renderEditor(html|null), setMessage(text, isError),
    //              setBusy(bool), showLoadError(text)
    // An editor stays open on validation or network errors so typed input is not lost;
    // only a stale revision (412) reloads and closes it. Switches are locked while editing.
    function createController(deps) {
        var view = deps.view;
        var headerStoreID = (deps.scope && deps.scope.storeID) || "";
        var storeID = headerStoreID; // "" while editing the default scope for all stores
        var pinned = null;           // the method object the open editor was built from
        var currency = (deps.scope && deps.scope.currency) || "";
        var methods = [];
        var sellTo = null; // null: zones unreadable or not used, countries are not checked here
        var zonesLoaded = false;
        var editing = null;
        var saving = false;
        var toggling = false;
        var confirming = false;
        var warnedKey = ""; // the payload the visible warning was about; Save anyway only honours that one
        var generation = 0;

        function opts() {
            return { storeID: storeID, currency: currency, sellTo: sellTo || [],
                sellToUnknown: !!deps.zonesURL && sellTo === null, sellToHint: deps.zoneHint || "",
                emptyText: deps.emptyText, lockSwitches: editing !== null,
                canSwitchScope: headerStoreID !== "", inDefaultScope: storeID === "" };
        }
        function find(code) {
            for (var i = 0; i < methods.length; i++) {
                if (methods[i].code === code) {
                    return methods[i];
                }
            }
            return null;
        }
        // restoreSwitches resets the checkboxes to the saved state. When the view can do it in place
        // it does (focus stays on the switch); otherwise the table is repainted.
        function restoreSwitches() {
            if (view.restoreSwitches) {
                view.restoreSwitches();
            } else {
                paintTable();
            }
        }
        function paintTable() {
            view.renderTable(methodsTableHTML(methods, opts()));
        }
        function put(code, payload) {
            var url = "/admin/checkout-methods/" + encodeURIComponent(deps.kind) + "/" + encodeURIComponent(code) +
                (storeID ? "?store_id=" + encodeURIComponent(storeID) : "");
            return tagRequest(Promise.resolve().then(function () { return deps.api(url, { method: "PUT", body: JSON.stringify(payload) }); }));
        }

        function load(keepMessage) {
            generation += 1;
            var mine = generation;
            editing = null;
            pinned = null;
            warnedKey = "";
            view.renderEditor(null);
            if (!keepMessage) {
                view.setMessage("", false);
            }
            var listURL = "/admin/checkout-methods?kind=" + encodeURIComponent(deps.kind) +
                (storeID ? "&store_id=" + encodeURIComponent(storeID) : "");
            var needZones = !!deps.zonesURL && !zonesLoaded;
            return Promise.all([
                tagRequest(Promise.resolve().then(function () { return deps.api(listURL); })),
                needZones ? deps.api(deps.zonesURL).catch(function () { return null; }) : Promise.resolve(null)
            ]).then(function (results) {
                if (mine !== generation) {
                    return;
                }
                var body = results[0];
                if (body && body.error && body.error.code === "forbidden") {
                    methods = [];
                    view.showLoadError("Your account does not have access to these methods.", false);
                    return;
                }
                var list = body && body.data && body.data.methods;
                if (!Array.isArray(list)) {
                    methods = [];
                    view.showLoadError((body && body.error && body.error.message) || "Failed to load methods.");
                    return;
                }
                methods = list;
                if (needZones) {
                    applyZones(results[1]);
                }
                paintTable();
            }).catch(function (err) {
                if (mine === generation) {
                    report(err);
                    methods = [];
                    view.showLoadError(thrownMessage(err, "Failed to load methods."));
                }
            });
        }

        // applyZones keeps the list of countries the shop sells to. An unreadable answer
        // means "unknown", never a restriction.
        function applyZones(body) {
            var zones = body && body.data && body.data.zones;
            if (!Array.isArray(zones)) {
                sellTo = null;
                return;
            }
            sellTo = [];
            zonesLoaded = true;
            zones.forEach(function (zone) {
                if (zone && zone.active !== false && Array.isArray(zone.countries)) {
                    zone.countries.forEach(function (c) {
                        if (sellTo.indexOf(c) < 0) {
                            sellTo.push(c);
                        }
                    });
                }
            });
        }
        function refreshZones() {
            if (!deps.zonesURL) {
                return Promise.resolve();
            }
            return Promise.resolve().then(function () { return deps.api(deps.zonesURL); }).catch(function () { return null; }).then(applyZones);
        }
        function report(err) {
            if (typeof console !== "undefined" && console.error) {
                console.error("checkout methods:", err);
            }
        }

        // setDefaultScope switches between the selected store and the default for all stores.
        function setDefaultScope(flag) {
            if (saving || toggling || headerStoreID === "") {
                return Promise.resolve();
            }
            if (editing !== null) {
                view.setMessage("Save or cancel the open editor before changing scope.", true);
                return Promise.resolve();
            }
            storeID = flag ? "" : headerStoreID;
            return load(false);
        }

        function toggle(code, checked, confirmed) {
            var m = find(code);
            if (confirming) {
                // Any switch while a question is open (also enabling) is refused: the answer decides first.
                restoreSwitches();
                view.setMessage("A confirmation is still waiting. If no dialog is visible, reload the page.", true);
                return Promise.resolve({ cancelled: true });
            }
            if (!m || editing !== null || toggling || saving) {
                paintTable(); // restore the checkbox the browser already flipped
                return Promise.resolve();
            }
            // Only methods that look usable count: installed, enabled, and no secret missing.
            // Country and amount limits are not considered, so this is a hint, not a guarantee.
            var others = 0;
            methods.forEach(function (x) {
                var missing = false;
                Object.keys(x.secrets || {}).forEach(function (k) {
                    if (x.secrets[k] && x.secrets[k].set === false) {
                        missing = true;
                    }
                });
                if (x.code !== code && x.registered && x.effective && x.effective.enabled && !missing) {
                    others += 1;
                }
            });
            var lastEnabled = !checked && others === 0 && !!(m.effective && m.effective.enabled);
            var freeOn = checked && freeForEveryOrder(m, { enabled: true, min_order_total: (m.effective || {}).min_order_total }, storeID);
            if (!confirmed && (storeID === "" || lastEnabled || freeOn) && deps.confirm) {
                // The default scope changes every store without its own setting: ask first (async dialog).
                // The panel is not locked while asking, so a dialog that never answers cannot freeze it;
                // a second attempt says so and points to a reload.
                confirming = true;
                restoreSwitches(); // the switch shows the saved state while the question is open
                var askedStore = storeID;
                var askedGeneration = generation;
                var shown = (m.effective && m.effective.title) || m.title_default || code;
                var question = (checked ? "Enable " : "Disable ") + shown +
                    (storeID === "" ? " for every store without its own setting?" : "?");
                if (lastEnabled) {
                    question += deps.kind === "shipping"
                        ? " It looks like the last usable shipping method, so shoppers with physical items may be unable to choose shipping."
                        : " It looks like the last usable payment method, so shoppers may be unable to pay.";
                }
                if (freeOn) {
                    question += " It has no minimum order total and no country list, so every order ships free.";
                } else if (checked && storeID === "" && freeWithoutCountries(m)) {
                    question += " It has no country list. Stores with no minimum order total will ship every order free.";
                }
                return Promise.resolve().then(function () { return deps.confirm(question); }).then(function (ok) {
                    confirming = false;
                    if (!ok) {
                        restoreSwitches();
                        return { cancelled: true };
                    }
                    // A late answer must not act on a different scope, list or open editor.
                    if (storeID !== askedStore || generation !== askedGeneration || editing !== null) {
                        paintTable();
                        view.setMessage("The page changed while waiting for confirmation. Nothing was saved; try the switch again.", true);
                        return { cancelled: true, stale: true };
                    }
                    return toggle(code, checked, true);
                }, function (err) {
                    confirming = false;
                    report(err);
                    paintTable();
                    view.setMessage("Something went wrong. Reload the page and try again.", true);
                    return { cancelled: true };
                });
            }
            toggling = true;
            view.setBusy(true);
            var finish = function () { toggling = false; view.setBusy(false); };
            return put(code, switchPayload(m, checked, storeID)).then(function (resp) {
                if (resp && resp.error) {
                    return load(true).then(function () { view.setMessage(saveErrorMessage(resp), true); });
                }
                return load(false).then(function () { view.setMessage("Saved.", false); });
            }).catch(function (err) {
                report(err);
                return load(true).then(function () { view.setMessage(thrownMessage(err, "Failed to save."), true); });
            }).then(finish, finish);
        }

        function edit(code) {
            var m = find(code);
            if (!m || saving || toggling) {
                return;
            }
            if (editing !== null) {
                if (editing !== code) {
                    view.setMessage("Save or cancel the open editor before editing another method.", true);
                }
                return;
            }
            editing = code;
            pinned = m;
            view.setMessage("", false);
            view.renderEditor(methodEditFormHTML(m, opts()));
            paintTable();
        }

        function cancel() {
            if (saving || toggling) {
                return;
            }
            editing = null;
            pinned = null;
            warnedKey = "";
            view.renderEditor(null);
            paintTable();
        }

        function save(code, formState, force) {
            if (saving || toggling) {
                return Promise.resolve({ ignored: true });
            }
            // Build from the method the editor was opened with, so its revision and baseline
            // match what the admin saw; a newer list never slips in under a stale form.
            var m = (editing === code && pinned) || find(code);
            if (!m) {
                return Promise.resolve({ ignored: true });
            }
            saving = true;
            view.setBusy(true);
            var finish = function () { saving = false; view.setBusy(false); };
            // Zones may have changed on the same page since the list loaded.
            var build = function () { return buildUpdatePayload(m, formState, opts()); };
            return Promise.resolve().then(function () {
                var first = build();
                // Zones matter only when the countries are being written.
                if (first.payload && first.payload.values && first.payload.values.allowed_countries) {
                    return refreshZones().then(build);
                }
                return first;
            }).then(function (built) {
                if (built.errors.length > 0) {
                    view.setMessage(built.errors.map(function (e) { return e.message; }).join(" "), true);
                    return { invalid: true };
                }
                if (built.nothing) {
                    view.setMessage("Nothing to change.", false);
                    return { nothing: true };
                }
                var key = code + "|" + JSON.stringify(built.payload);
                if (built.warnings.length > 0 && !(force && warnedKey === key)) {
                    // A warning, not an error: explain and offer "Save anyway" for exactly this payload.
                    warnedKey = key;
                    view.setMessage(built.warnings.join(" ") + " Check the countries, or use Save anyway.", true);
                    if (view.offerForce) { view.offerForce(true); }
                    return { warned: true };
                }
                warnedKey = "";
                if (view.offerForce) { view.offerForce(false); }
                return put(code, built.payload).then(function (resp) {
                    if (isStale(resp)) {
                        return load(true).then(function () { view.setMessage(saveErrorMessage(resp), true); });
                    }
                    if (resp && resp.error) {
                        view.setMessage(saveErrorMessage(resp), true); // keep the editor and its input
                        return;
                    }
                    return load(false).then(function () { view.setMessage("Saved.", false); });
                });
            }).catch(function (err) {
                report(err);
                view.setMessage(thrownMessage(err, "Failed to save."), true);
            }).then(function (r) { finish(); return r; });
        }

        return { load: load, toggle: toggle, edit: edit, cancel: cancel, save: save, setDefaultScope: setDefaultScope };
    }

    var api = {
        parseMoneyInput: parseMoneyInput,
        formatMoneyInput: formatMoneyInput,
        parseCountries: parseCountries,
        fieldModel: fieldModel,
        methodsTableHTML: methodsTableHTML,
        methodEditFormHTML: methodEditFormHTML,
        buildUpdatePayload: buildUpdatePayload,
        switchPayload: switchPayload,
        saveErrorMessage: saveErrorMessage,
        createController: createController
    };

    api.apiVersion = 3; // admin.js refuses an older cached copy of this script
    root.ShopandaCheckoutMethodsAdminUI = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
