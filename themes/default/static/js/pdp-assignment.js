// Linked-card choice on the product page (PR-1334; was inline in product.html).
// Each [data-assignment-child] fieldset picks "Assign later" or an owned card;
// Add to cart stays off until every fieldset has a choice. The owned-card list
// loads only when the fieldset has data-assignment-signed-in="1".
(function () {
    // t is the page's text for msgid (i18n.js, PR-2236), else the msgid.
    function t(msgid, values) {
        return typeof ShopandaI18n !== "undefined" ? ShopandaI18n.t(msgid, values) : msgid;
    }
    document.querySelectorAll("[data-assignment-child]").forEach(function (root) {
        var form = root.closest("form");
        var add = form ? form.querySelector('button[type="submit"]') : null;
        var deferred = root.querySelector("[data-assignment-deferred]");
        var select = root.querySelector("[data-assignment-unit]");
        var status = root.querySelector("[data-assignment-list-status]");
        // showStatus fills the list status line with its kind (PR-1907:
        // info is green, warning orange, error red); empty text clears it.
        function showStatus(kind, text) {
            if (!status) { return; }
            status.textContent = text;
            if (text) {
                status.setAttribute("data-kind", kind);
            } else {
                status.removeAttribute("data-kind");
            }
        }
        function chosen() {
            var mode = root.querySelector("[data-assignment-choice]:checked");
            return mode ? mode.value : "";
        }
        if (form) {
            form.shopandaFinishAssignmentAdd = function (status) {
                if (status >= 200 && status < 300) {
                    form.setAttribute("data-assignment-added", "1");
                    if (add) { add.disabled = true; }
                    if (form.querySelectorAll) {
                        form.querySelectorAll("[data-assignment-deferred], [data-assignment-unit], [data-assignment-choice]").forEach(function (el) {
                            el.disabled = true;
                        });
                    } else {
                        if (deferred) { deferred.disabled = true; }
                        if (select) { select.disabled = true; }
                    }
                    return;
                }
            };
        }
        function listClosed() {
            return form && form.getAttribute("data-assignment-added") === "1";
        }
        function rootReady(node) {
            var modeEl = node.querySelector("[data-assignment-choice]:checked");
            var mode = modeEl ? modeEl.value : "";
            var nodeSelect = node.querySelector("[data-assignment-unit]");
            return mode === "defer" || (mode === "unit" && nodeSelect && nodeSelect.value);
        }
        function apply() {
            if (listClosed()) {
                if (add) { add.disabled = true; }
                if (deferred) { deferred.disabled = true; }
                if (select) { select.disabled = true; }
                return;
            }
            var mode = chosen();
            var unit = mode === "unit";
            if (deferred) { deferred.disabled = mode !== "defer"; }
            if (select) {
                select.disabled = !unit;
                select.required = unit;
            }
            if (add) {
                var ready = mode === "defer" || (unit && select && select.value);
                if (form && form.querySelectorAll) {
                    ready = true;
                    form.querySelectorAll("[data-assignment-child]").forEach(function (other) {
                        if (!rootReady(other)) { ready = false; }
                    });
                }
                var outOfStock = form && form.getAttribute("data-out-of-stock") === "1";
                add.disabled = !ready || outOfStock;
            }
        }
        root.addEventListener("change", apply);
        if (select) { select.addEventListener("change", apply); }
        if (root.getAttribute("data-assignment-signed-in") === "1" && select) {
            var child = root.getAttribute("data-assignment-child");
            var pagesLeft = 5;
            function cappedNote() {
                if (!status) { return; }
                if (!select || select.options.length < 2) {
                    showStatus("warning", t("No owned cards are available. Choose Assign later, or ask staff to bind the ticket."));
                    return;
                }
                showStatus("info", t("Showing the newest matches."));
            }
            function loadCards(before, beforeID) {
                if (listClosed()) { return; }
                if (pagesLeft <= 0) {
                    cappedNote();
                    return;
                }
                pagesLeft -= 1;
                if (!before && !beforeID && status) {
                    showStatus("info", t("Loading owned cards…"));
                }
                var url = "/api/v1/account/assignment-parents?child_product_id=" + encodeURIComponent(child) + "&limit=20";
                if (before && beforeID) {
                    url += "&before=" + encodeURIComponent(before) + "&before_id=" + encodeURIComponent(beforeID);
                }
                fetch(url, {
                    credentials: "same-origin",
                    headers: { "Accept": "application/json" }
                }).then(function (res) {
                    if (!res.ok) { throw new Error("owned cards failed"); }
                    return res.json();
                }).then(function (body) {
                    if (listClosed()) { return; }
                    var parents = (body && body.parents) || [];
                    parents.forEach(function (p) {
                        if (!p || !p.unit_id) { return; }
                        var opt = document.createElement("option");
                        opt.value = p.unit_id;
                        var label = p.name || t("Card");
                        if (p.order_id) { label += " · order " + p.order_id; }
                        opt.textContent = label;
                        select.appendChild(opt);
                    });
                    if (body && body.has_more && body.next_before && body.next_before_id) {
                        if (pagesLeft <= 0) {
                            cappedNote();
                            return;
                        }
                        return loadCards(body.next_before, body.next_before_id);
                    }
                    if (!status) { return; }
                    if (select.options.length < 2) {
                        showStatus("warning", t("No owned cards are available. Choose Assign later, or ask staff to bind the ticket."));
                    } else {
                        showStatus("", "");
                    }
                }).catch(function () {
                    if (listClosed()) { return; }
                    if (!status) { return; }
                    if (select && select.options.length >= 2) {
                        showStatus("error", t("The rest of the list could not be loaded."));
                        return;
                    }
                    showStatus("error", t("Owned cards could not be loaded. Choose Assign later, or try again."));
                });
            }
            loadCards("", "");
        }
        apply();
    });
})();
