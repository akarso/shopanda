// tax_rates_admin_ui.js — Settings → Tax (Phase 12 PR-1091).
(function (root) {
    "use strict";

    var MAX_BPS = 10000;

    function escText(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;");
    }

    function escAttr(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/"/g, "&quot;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;");
    }

    function pageHTML() {
        return '<h2>Tax</h2>' +
            '<section class="tax-rules"><h3>Tax rules</h3><div id="tax-rules-msg"></div><form id="tax-rules-form" class="admin-form"></form></section>' +
            '<h3>Tax rates</h3>' +
            '<p>Rates are in hundredths of a percent: 2300 is 23%, 550 is 5.5%. Class <code>zero</code> is exactly 0. Other classes are 1 to 10000 (100%). ' +
            'A non-zero <code>standard</code> save creates a missing <code>digital</code> row and does not change a digital rate that is already stored, including 0. ' +
            'A digital rate of 0 still blocks digital checkout. The list flags that, and a standard rate with no digital row. ' +
            'Store is a known store, or global. Remove deletes that one row. Removing standard does not remove digital.</p>' +
            '<div id="tax-rates-msg"></div>' +
            '<div id="tax-rates-table"></div>' +
            '<div id="tax-rates-form"></div>';
    }

    function noticesHTML(notices) {
        var rows = Array.isArray(notices) ? notices : [];
        if (rows.length === 0) {
            return "";
        }
        var html = '<ul role="alert">';
        for (var i = 0; i < rows.length; i++) {
            html += "<li>" + escText(rows[i] && rows[i].message) + "</li>";
        }
        return html + "</ul>";
    }

    function tableHTML(rates, canWrite) {
        var rows = Array.isArray(rates) ? rates : [];
        if (rows.length === 0) {
            return "<p>No tax rates stored yet.</p>";
        }
        var html = "<table class='admin-table admin-table-list'><thead><tr><th>Country</th><th>Class</th><th>Store</th><th>Rate (2300 = 23%)</th>";
        if (canWrite) {
            html += "<th></th>";
        }
        html += "</tr></thead><tbody>";
        for (var i = 0; i < rows.length; i++) {
            var row = rows[i] || {};
            var store = row.store_id ? row.store_id : "(global)";
            html += "<tr><td>" + escText(row.country) + "</td><td>" + escText(row.class) +
                "</td><td>" + escText(store) + "</td><td>" + escText(row.rate) + "</td>";
            if (canWrite && row.id) {
                html += '<td><button type="button" class="admin-button-danger" data-tax-rate-delete="' + escAttr(row.id) + '">Remove</button></td>';
            } else if (canWrite) {
                html += "<td></td>";
            }
            html += "</tr>";
        }
        return html + "</tbody></table>";
    }

    function storeChoices(stores) {
        if (!Array.isArray(stores)) {
            return [];
        }
        var out = [];
        for (var i = 0; i < stores.length; i++) {
            var raw = stores[i] || {};
            var id = raw.id || raw.ID || "";
            if (!id) {
                continue;
            }
            var name = raw.name || raw.Name || id;
            var code = raw.code || raw.Code || "";
            out.push({
                id: String(id),
                label: code ? String(name) + " (" + String(code) + ")" : String(name)
            });
        }
        return out;
    }

    function formHTML(canWrite, stores, storesReady, listReady) {
        if (listReady === false) {
            var blocked = '<p role="alert">The rate list did not load. Saving and removing are unavailable until the list loads.</p>' +
                '<div class="admin-form-actions"><button type="button" id="tax-rates-reload">Reload rates</button></div>';
            if (!canWrite) {
                blocked += '<p class="theme-card-meta">Read only — settings.write required</p>';
            }
            return blocked;
        }
        if (!canWrite) {
            return '<p class="theme-card-meta">Read only — settings.write required</p>';
        }
        if (storesReady === false) {
            return '<p role="alert">Stores could not be loaded. Saving is unavailable until the store list loads.</p>';
        }
        var options = '<option value="">(global)</option>';
        var choices = storeChoices(stores);
        for (var i = 0; i < choices.length; i++) {
            options += '<option value="' + escAttr(choices[i].id) + '">' + escText(choices[i].label) + "</option>";
        }
        return '<form id="tax-rates-save" class="admin-form">' +
            '<label>Country <input name="country" maxlength="2" required></label> ' +
            '<label>Class <select name="class">' +
            '<option value="standard">standard</option>' +
            '<option value="reduced">reduced</option>' +
            '<option value="digital">digital</option>' +
            '<option value="zero">zero</option>' +
            '</select></label> ' +
            '<label>Store <select name="store_id">' + options + "</select></label> " +
            '<label>Rate (2300 = 23%) <input name="rate" inputmode="numeric" required></label> ' +
            '<div class="admin-form-actions"><button type="submit">Save rate</button></div>' +
            "</form>";
    }

    function buildSaveBody(form) {
        var raw = String(form.rate == null ? "" : form.rate).trim();
        if (raw === "") {
            return { error: "Rate is required." };
        }
        if (!/^-?\d+$/.test(raw)) {
            return { error: "Rate must be a whole number: 2300 for 23%." };
        }
        var rate = Number(raw);
        if (!Number.isSafeInteger(rate)) {
            return { error: "Rate must be a whole number: 2300 for 23%." };
        }
        if (rate < 0) {
            return { error: "Rate must not be negative." };
        }
        var cls = String(form.class || "").trim().toLowerCase();
        if (cls === "zero") {
            if (rate !== 0) {
                return { error: "Class zero stores a rate of 0." };
            }
        } else if (rate === 0) {
            return { error: "A rate of 0 is allowed only for class zero. Remove the row to clear a rate." };
        } else if (rate > MAX_BPS) {
            return { error: "Rate must be at most 10000 (100%)." };
        }
        return {
            body: {
                country: String(form.country || "").trim(),
                class: cls,
                store_id: String(form.store_id || "").trim(),
                rate: rate
            }
        };
    }

    function successCopy(body) {
        var cls = String((body && body.class) || "").trim().toLowerCase();
        var rate = body && body.rate;
        if (cls === "standard" && rate > 0) {
            return "Saved. A missing digital row is created at this rate. An existing digital rate is left unchanged, including 0, and a digital rate of 0 still blocks digital checkout.";
        }
        return "Saved.";
    }

    function removedCopy() {
        return "Removed. Deleting a standard rate leaves its digital row. Remove that digital row separately when it should go too.";
    }

    function placeKey(row) {
        return String((row && row.country) || "").toUpperCase() + "\n" + String((row && row.store_id) || "");
    }

    function noticesFor(rates) {
        var rows = Array.isArray(rates) ? rates : [];
        var places = [];
        var byPlace = {};
        for (var i = 0; i < rows.length; i++) {
            var row = rows[i] || {};
            var key = placeKey(row);
            if (!byPlace[key]) {
                byPlace[key] = { country: String(row.country || "").toUpperCase(), store_id: String(row.store_id || ""), positiveStandard: false, digital: null };
                places.push(key);
            }
            var bucket = byPlace[key];
            if (row.class === "standard" && row.rate > 0) {
                bucket.positiveStandard = true;
            }
            if (row.class === "digital") {
                bucket.digital = row;
            }
        }
        var notices = [];
        for (var p = 0; p < places.length; p++) {
            var item = byPlace[places[p]];
            var place = item.store_id ? item.country + " / " + item.store_id : item.country + " (global)";
            if (item.digital && item.digital.rate === 0) {
                notices.push({
                    country: item.country,
                    store_id: item.store_id,
                    code: "digital_zero",
                    message: place + " has a digital rate of 0. Checkout refuses digital goods there until that digital rate is greater than 0. Saving standard does not change it."
                });
            } else if (item.positiveStandard && !item.digital) {
                notices.push({
                    country: item.country,
                    store_id: item.store_id,
                    code: "digital_missing",
                    message: place + " has a standard rate and no digital rate. Checkout refuses digital goods there."
                });
            }
        }
        notices.sort(function (a, b) {
            if (a.country !== b.country) {
                return a.country < b.country ? -1 : 1;
            }
            if (a.store_id !== b.store_id) {
                return a.store_id < b.store_id ? -1 : 1;
            }
            return a.code < b.code ? -1 : a.code > b.code ? 1 : 0;
        });
        return notices;
    }

    function patchAfterSave(rates, saved) {
        var next = Array.isArray(rates) ? rates.slice() : [];
        var row = {
            id: saved && saved.id,
            country: String((saved && saved.country) || "").toUpperCase(),
            class: String((saved && saved.class) || "").toLowerCase(),
            store_id: String((saved && saved.store_id) || ""),
            rate: saved && saved.rate
        };
        var replaced = false;
        for (var i = 0; i < next.length; i++) {
            if (placeKey(next[i]) === placeKey(row) && String(next[i].class || "") === row.class) {
                next[i] = row;
                replaced = true;
                break;
            }
        }
        if (!replaced) {
            next.push(row);
        }
        if (row.class === "standard" && row.rate > 0) {
            var hasDigital = false;
            for (var j = 0; j < next.length; j++) {
                if (String(next[j].class || "") === "digital" && placeKey(next[j]) === placeKey(row)) {
                    hasDigital = true;
                    break;
                }
            }
            if (!hasDigital) {
                next.push({ country: row.country, class: "digital", store_id: row.store_id, rate: row.rate });
            }
        }
        return next;
    }

    function patchAfterDelete(rates, rateID) {
        var rows = Array.isArray(rates) ? rates : [];
        var next = [];
        for (var i = 0; i < rows.length; i++) {
            if (String(rows[i] && rows[i].id) !== String(rateID)) {
                next.push(rows[i]);
            }
        }
        return next;
    }

    function applyList(message, refreshMessage, listResult, patch) {
        var failed = !listResult || listResult.failed || !listResult.response || listResult.response.error;
        if (!failed) {
            var data = listResult.response.data || {};
            failed = !Array.isArray(data.rates);
        }
        if (failed) {
            if (listResult && listResult.hydrated === false) {
                return {
                    saved: true,
                    isError: true,
                    message: refreshMessage + " The rate list never loaded, so the table was not updated."
                };
            }
            var rates = patch ? patch() : ((listResult && listResult.rates) || []);
            return {
                saved: true,
                isError: true,
                message: refreshMessage,
                rates: rates,
                notices: noticesFor(rates)
            };
        }
        var body = listResult.response.data || {};
        return {
            saved: true,
            isError: false,
            message: message,
            rates: body.rates,
            notices: Array.isArray(body.notices) ? body.notices : []
        };
    }

    function refreshFailure(lead, detail) {
        var extra = "";
        var prefix = lead.split(",")[0] + ". ";
        if (detail.indexOf(prefix) === 0) {
            extra = detail.slice(prefix.length);
        }
        return extra ? lead + " " + extra : lead;
    }

    function afterSave(putResponse, listResult) {
        if (!putResponse || putResponse.error) {
            return { saved: false, isError: true, message: "Failed to save tax rate." };
        }
        var detail = successCopy(putResponse.data || {});
        return applyList(detail, refreshFailure("Saved, but the list could not be refreshed.", detail), listResult, function () {
            return patchAfterSave(listResult && listResult.rates, putResponse.data || {});
        });
    }

    function pageUpdateFailure(kind) {
        if (kind === "remove") {
            return "Removed, but the page could not be updated.";
        }
        return "Saved, but the page could not be updated.";
    }

    function afterLoad(response) {
        if (response && response.error && response.error.code === "forbidden") {
            return { forbidden: true, clearMessage: false };
        }
        var rates = response && response.data && response.data.rates;
        if (!Array.isArray(rates)) {
            return { ok: false, clearMessage: false, message: "Failed to load tax rates." };
        }
        return {
            ok: true,
            clearMessage: true,
            rates: rates,
            notices: Array.isArray(response.data.notices) ? response.data.notices : []
        };
    }

    function refreshAfterWrite(load, decide) {
        function attempt() {
            return Promise.resolve().then(load).then(function (list) {
                return decide({ response: list });
            }, function () {
                return decide({ failed: true });
            });
        }
        return attempt().then(function (outcome) {
            if (!outcome || !outcome.saved || !outcome.isError) {
                return outcome;
            }
            return Promise.resolve().then(load).then(function (list) {
                var retried = decide({ response: list });
                if (retried && !retried.isError) {
                    return retried;
                }
                return outcome;
            }, function () {
                return outcome;
            });
        });
    }

    function afterDelete(deleteResponse, listResult) {
        if (!deleteResponse || deleteResponse.error) {
            return { saved: false, isError: true, message: "Failed to remove tax rate." };
        }
        var detail = removedCopy();
        var rateID = deleteResponse.data && deleteResponse.data.id;
        return applyList(detail, refreshFailure("Removed, but the list could not be refreshed.", detail), listResult, function () {
            return patchAfterDelete(listResult && listResult.rates, rateID);
        });
    }

    // --- Tax rules: default class and "Prices include tax" (PR-1913c) ---

    var KNOWN_CLASSES = ["standard", "reduced", "zero", "digital"];
    var CLASS_NAMES = { standard: "Standard", reduced: "Reduced", zero: "Zero", digital: "Digital" };

    // formatRatePercent turns basis points into a percentage: 2300 → "23%".
    function formatRatePercent(bps) {
        var n = Number(bps) || 0;
        var whole = Math.floor(n / 100);
        var rest = n % 100;
        if (rest === 0) {
            return whole + "%";
        }
        return whole + "." + (rest < 10 ? "0" + rest : String(rest)).replace(/0$/, "") + "%";
    }

    // rateFor returns the rate row that applies to a store: its own row for
    // the country and class, else the global one, else null.
    function rateFor(rates, country, cls, storeID) {
        var rows = Array.isArray(rates) ? rates : [];
        var c = String(country || "").toUpperCase();
        var global = null;
        for (var i = 0; i < rows.length; i++) {
            var row = rows[i] || {};
            if (String(row.country || "").toUpperCase() !== c || row.class !== cls) {
                continue;
            }
            if (storeID && row.store_id === storeID) {
                return row;
            }
            if (!row.store_id) {
                global = row;
            }
        }
        return global;
    }

    function classOptionLabel(cls, rates, country, storeID) {
        var name = CLASS_NAMES[cls] || cls;
        var c = String(country || "").toUpperCase();
        if (!c) {
            return name;
        }
        var row = rateFor(rates, c, cls, storeID);
        if (!row) {
            return name + " — no rate for " + c + " yet";
        }
        return name + " — " + formatRatePercent(row.rate) + " in " + c;
    }

    // DISPLAY_SWITCHES are the product page VAT note switches (PR-1913d):
    // form field, option name, config key, label.
    var DISPLAY_SWITCHES = [
        ["display_tax_rate", "displayTaxRate", "tax.display_tax_rate", "Show tax rate (\u201cincl. 23% VAT\u201d)"],
        ["display_net_price", "displayNetPrice", "tax.display_net_price", "Show net price"],
        ["display_tax_amount", "displayTaxAmount", "tax.display_tax_amount", "Show tax amount"]
    ];

    // rulesFormHTML renders the Tax rules form. o: defaultClass, included,
    // displayTaxRate, displayNetPrice, displayTaxAmount, rates, country
    // (store country for the hints), storeID, canWrite, scopeNote (trusted
    // HTML from admin.js), badges {class, included, display_*}.
    function rulesFormHTML(o) {
        o = o || {};
        var current = String(o.defaultClass || "").trim().toLowerCase();
        if (KNOWN_CLASSES.indexOf(current) < 0) {
            current = "standard";
        }
        var badges = o.badges || {};
        var disabled = o.canWrite ? "" : " disabled";
        var html = (o.scopeNote || "") +
            '<p class="settings-scope-note">A tax class is a kind of goods, not a percentage. The percentage comes from the ' +
            '<a href="#tax-rates-table">rates below</a>, for the shipping country and the class. Products use the default class; ' +
            "downloadable products use Digital.</p>" +
            '<div class="admin-field admin-form-wide"><label>Default tax class' + (badges["class"] || "") + '<select name="default_class"' + disabled + ">";
        for (var i = 0; i < KNOWN_CLASSES.length; i++) {
            var cls = KNOWN_CLASSES[i];
            html += '<option value="' + cls + '"' + (cls === current ? " selected" : "") + ">" +
                escText(classOptionLabel(cls, o.rates, o.country, o.storeID)) + "</option>";
        }
        html += "</select></label>" +
            '<small class="admin-form-hint">Standard: most goods. Reduced: goods your country taxes at a lower rate, such as books or food. ' +
            "Zero: goods taxed at 0% or exempt. Digital: electronic services and downloads.</small></div>" +
            '<div class="admin-field admin-form-wide"><label><input type="checkbox" name="tax_included"' + (o.included ? " checked" : "") + disabled + "> Prices include tax" +
            (badges.included || "") + "</label>" +
            '<small class="admin-form-hint">On: the prices you enter (products and shipping) already contain VAT; checkout shows the VAT part inside the total. ' +
            "Off: VAT is added on top at checkout. Orders already placed keep their amounts.</small></div>" +
            '<fieldset class="tax-display"><legend>Price on the product page</legend>' +
            '<small class="admin-form-hint">The product page always shows the price the shopper pays, with VAT. ' +
            "Choose what to show under it.</small>";
        for (var d = 0; d < DISPLAY_SWITCHES.length; d++) {
            var sw = DISPLAY_SWITCHES[d];
            html += '<label><input type="checkbox" name="' + sw[0] + '"' + (o[sw[1]] ? " checked" : "") + disabled + "> " +
                escText(sw[3]) + (badges[sw[0]] || "") + "</label>";
        }
        html += "</fieldset>";
        if (o.canWrite) {
            html += '<div class="admin-form-actions"><button type="submit">Save tax rules</button></div>';
        }
        return html;
    }

    function rulesSaveEntries(values) {
        values = values || {};
        return {
            "tax.default_class": String(values.default_class || "").trim().toLowerCase(),
            "tax.included": !!values.tax_included,
            "tax.display_tax_rate": !!values.display_tax_rate,
            "tax.display_net_price": !!values.display_net_price,
            "tax.display_tax_amount": !!values.display_tax_amount
        };
    }

    var api = {
        escText: escText,
        escAttr: escAttr,
        pageHTML: pageHTML,
        noticesHTML: noticesHTML,
        tableHTML: tableHTML,
        storeChoices: storeChoices,
        formHTML: formHTML,
        buildSaveBody: buildSaveBody,
        successCopy: successCopy,
        removedCopy: removedCopy,
        noticesFor: noticesFor,
        patchAfterSave: patchAfterSave,
        patchAfterDelete: patchAfterDelete,
        afterSave: afterSave,
        afterDelete: afterDelete,
        afterLoad: afterLoad,
        pageUpdateFailure: pageUpdateFailure,
        refreshAfterWrite: refreshAfterWrite,
        formatRatePercent: formatRatePercent,
        rateFor: rateFor,
        classOptionLabel: classOptionLabel,
        displaySwitches: DISPLAY_SWITCHES,
        rulesFormHTML: rulesFormHTML,
        rulesSaveEntries: rulesSaveEntries
    };

    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    root.ShopandaTaxRatesAdminUI = api;
})(typeof globalThis !== "undefined" ? globalThis : this);
