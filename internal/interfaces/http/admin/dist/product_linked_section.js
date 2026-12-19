// product_linked_section.js — Linked eligibility product form section (PR-1073).
// Loaded before admin.js. CommonJS-exported for Node tests.
(function (root) {
    var SECTION_LINKED = "linked";

    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function renderLinkedSectionHTML(isEdit, requiresLinkedParent) {
        var flagNote = "";
        if (isEdit) {
            flagNote = '<p class="settings-scope-note" data-linked-requires-flag>' +
                (requiresLinkedParent
                    ? "Requires linked parent is on — the product is not purchasable until an assignment context is present."
                    : "Requires linked parent is off. Toggle it on the product form above.") +
                "</p>";
        }
        if (!isEdit) {
            return '<p class="settings-scope-note">Save the product to define linked eligibility rules. Use the Requires linked parent checkbox on create/update to gate purchasability.</p>';
        }
        return '' +
            '<div data-linked-eligibility>' +
            flagNote +
            '<h4>Eligible parent products</h4>' +
            '<div data-linked-parents></div>' +
            '<div data-linked-parent-picker></div>' +
            '<h4>Eligible categories</h4>' +
            '<div data-linked-categories></div>' +
            '<p class="settings-scope-note">A ticket (child) may list explicit parent products and/or categories. This Linked eligibility section appears on every product edit form (type-agnostic). Assignment is instance-level and uses the Assignments page.</p>' +
            '</div>';
    }

    function parentRowHTML(row) {
        row = row || {};
        return '<tr data-parent-id="' + esc(row.parent_product_id || "") + '">' +
            '<td>' + esc(row.name || row.parent_product_id || "") + '</td>' +
            '<td>' + esc(row.slug || "") + '</td>' +
            '<td>' + esc(row.type || "") + '</td>' +
            '<td><button type="button" class="admin-button-danger" data-remove-parent="' + esc(row.parent_product_id || "") + '">Remove</button></td>' +
            '</tr>';
    }

    function categoryRowHTML(row) {
        row = row || {};
        return '<tr data-category-id="' + esc(row.category_id || "") + '">' +
            '<td>' + esc(row.name || row.category_id || "") + '</td>' +
            '<td>' + esc(row.slug || "") + '</td>' +
            '<td><button type="button" class="admin-button-danger" data-remove-category="' + esc(row.category_id || "") + '">Remove</button></td>' +
            '</tr>';
    }

    function parentsTableHTML(rows) {
        rows = rows || [];
        var html = '<table class="admin-table"><thead><tr><th>Name</th><th>Slug</th><th>Type</th><th></th></tr></thead><tbody>';
        if (!rows.length) {
            html += '<tr><td class="empty-state" colspan="4">No parent allowlist rows.</td></tr>';
        } else {
            for (var i = 0; i < rows.length; i++) {
                html += parentRowHTML(rows[i]);
            }
        }
        html += '</tbody></table>';
        html += '<form data-add-parent-form class="admin-form">' +
            '<label>Parent product id <input name="parent_product_id" required></label> ' +
            '<div class="admin-form-actions"><button type="submit">Add parent</button></div></form>' +
            '<p class="settings-scope-note">Paste a product id, or pick products in the grid below.</p>';
        return html;
    }

    function categoriesTableHTML(rows, categoryOptions) {
        rows = rows || [];
        var html = '<table class="admin-table"><thead><tr><th>Name</th><th>Slug</th><th></th></tr></thead><tbody>';
        if (!rows.length) {
            html += '<tr><td class="empty-state" colspan="3">No category rules.</td></tr>';
        } else {
            for (var i = 0; i < rows.length; i++) {
                html += categoryRowHTML(rows[i]);
            }
        }
        html += '</tbody></table>';
        html += '<form data-add-category-form class="admin-form">' +
            '<label>Category <select name="category_id"><option value="">Select…</option>';
        categoryOptions = categoryOptions || [];
        for (var j = 0; j < categoryOptions.length; j++) {
            var c = categoryOptions[j] || {};
            html += '<option value="' + esc(c.id || "") + '">' + esc(c.name || c.slug || c.id || "") + '</option>';
        }
        html += '</select></label><div class="admin-form-actions"><button type="submit">Add category</button></div></form>';
        return html;
    }

    // bindLinkedParentPicker mounts the shared product grid (PR-1918) under
    // the parents table (PR-1947). opts: {productID, api, isParent(id),
    // onAdd(id) → Promise of true / false, onDone(added, failed)}. The
    // product itself and products already allowed are marked. Returns
    // {reload} or null.
    function bindLinkedParentPicker(container, opts) {
        opts = opts || {};
        var host = container && container.querySelector ? container.querySelector("[data-linked-parent-picker]") : null;
        if (!host || typeof opts.api !== "function" || typeof opts.onAdd !== "function") {
            return null;
        }
        if (host.getAttribute("data-linked-picker-bound") === "1") {
            return null;
        }
        host.setAttribute("data-linked-picker-bound", "1");
        host.innerHTML = '<p class="settings-scope-note">Tick products to allow as parents. Products already allowed are marked.</p>' +
            "<p data-linked-picker-msg></p><div data-linked-parent-grid></div>";
        var picker = root.ShopandaProductGridPicker;
        var gridHost = host.querySelector("[data-linked-parent-grid]");
        if (!picker) {
            gridHost.innerHTML = '<p role="alert">The product grid could not be loaded.</p>';
            return null;
        }
        var isParent = typeof opts.isParent === "function" ? opts.isParent : function () { return false; };
        return picker.mount({
            host: gridHost,
            api: opts.api,
            base: {},
            prefix: "linked-parent-add",
            actionLabel: "Add selected",
            emptyText: "No products match.",
            marked: function (id) {
                if (opts.productID && String(id) === String(opts.productID)) {
                    return "This product";
                }
                return isParent(id) ? "Added" : "";
            },
            onAction: opts.onAdd,
            onDone: function (ok, failed) {
                var msg = host.querySelector("[data-linked-picker-msg]");
                if (msg) {
                    var text = "Added " + ok + " parent" + (ok === 1 ? "" : "s") + ".";
                    if (failed) {
                        text += " " + failed + " could not be added and stay selected; try again.";
                    }
                    msg.innerHTML = "<span" + (failed ? ' role="alert"' : "") + ">" + esc(text) + "</span>";
                }
                if (opts.onDone) {
                    opts.onDone(ok, failed);
                }
            }
        });
    }

    var api = {
        SECTION_LINKED: SECTION_LINKED,
        renderLinkedSectionHTML: renderLinkedSectionHTML,
        parentsTableHTML: parentsTableHTML,
        categoriesTableHTML: categoriesTableHTML,
        parentRowHTML: parentRowHTML,
        categoryRowHTML: categoryRowHTML,
        bindLinkedParentPicker: bindLinkedParentPicker,
        esc: esc
    };

    root.ShopandaProductLinkedSection = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof window !== "undefined" ? window : global);
