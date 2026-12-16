// Promotion rules editor (PR-1981b): edit a promotion's conditions tree
// ({"type":"combine",...}, PR-1981) and the action's apply_to filter with
// selects and inputs instead of JSON. Pure helpers build and change the tree;
// mount() renders it into a container and handles its events (no inline
// handlers, CSP). The condition types come from
// GET /api/v1/admin/promotions/rule-types.
(function (root) {
    "use strict";

    var WEEKDAYS = [["mon", "Mon"], ["tue", "Tue"], ["wed", "Wed"], ["thu", "Thu"], ["fri", "Fri"], ["sat", "Sat"], ["sun", "Sun"]];
    var WEEK_STARTS = { monday: "mon", sunday: "sun", saturday: "sat" };

    // weekdayOrder lists the weekday keys starting on the shop's first day of
    // the week (PR-2216: "monday", "sunday" or "saturday"; else Monday).
    function weekdayOrder(firstDay) {
        var start = 0;
        for (var i = 0; i < WEEKDAYS.length; i++) {
            if (WEEKDAYS[i][0] === WEEK_STARTS[firstDay]) {
                start = i;
            }
        }
        var out = [];
        for (var j = 0; j < WEEKDAYS.length; j++) {
            out.push(WEEKDAYS[(start + j) % WEEKDAYS.length][0]);
        }
        return out;
    }

    function weekdayLabel(key) {
        for (var i = 0; i < WEEKDAYS.length; i++) {
            if (WEEKDAYS[i][0] === key) {
                return WEEKDAYS[i][1];
            }
        }
        return key;
    }

    function weekdayIndex(key) {
        for (var i = 0; i < WEEKDAYS.length; i++) {
            if (WEEKDAYS[i][0] === key) {
                return i;
            }
        }
        return WEEKDAYS.length;
    }

    var LINE_COUNT_OPS = [["gte", "at least"], ["gt", "more than"], ["eq", "exactly"], ["lte", "at most"], ["lt", "less than"]];
    var LOOKUP_OPERANDS = { category: "categories", product: "products", store: "stores" };
    var PRODUCT_RESULTS = 20;

    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function clone(v) {
        return v == null ? v : JSON.parse(JSON.stringify(v));
    }

    function emptyGroup() {
        return { type: "combine", aggregator: "all", value: true, conditions: [] };
    }

    function newLinesNode() {
        return { type: "cart_lines", measure: "lines", operator: "gte", count: 1, aggregator: "all", value: true, conditions: [] };
    }

    function isGroup(node) {
        return !!node && (node.type === "combine" || node.type === "cart_lines");
    }

    function isTree(node) {
        return !!node && typeof node === "object" && node.type === "combine";
    }

    function isListOp(op) {
        return op === "in" || op === "not_in";
    }

    function isOrderingOp(op) {
        return op === "gt" || op === "gte" || op === "lt" || op === "lte" || op === "between";
    }

    function usesNumbers(operand, op) {
        return operand === "number" || operand === "money" || (operand === "text" && isOrderingOp(op));
    }

    function parsePath(str) {
        if (str == null || str === "") {
            return [];
        }
        return String(str).split(".").map(Number);
    }

    function nodeAt(tree, path) {
        var node = tree;
        for (var i = 0; i < path.length; i++) {
            if (!node || !Array.isArray(node.conditions)) {
                return null;
            }
            node = node.conditions[path[i]];
        }
        return node || null;
    }

    function addChild(tree, path, child) {
        var out = clone(tree);
        var group = nodeAt(out, path);
        if (!isGroup(group)) {
            return out;
        }
        if (!Array.isArray(group.conditions)) {
            group.conditions = [];
        }
        group.conditions.push(child);
        return out;
    }

    function removeAt(tree, path) {
        var out = clone(tree);
        if (path.length === 0) {
            return out;
        }
        var parent = nodeAt(out, path.slice(0, -1));
        if (parent && Array.isArray(parent.conditions)) {
            parent.conditions.splice(path[path.length - 1], 1);
        }
        return out;
    }

    function setField(tree, path, field, value) {
        var out = clone(tree);
        var node = nodeAt(out, path);
        if (node) {
            node[field] = value;
        }
        return out;
    }

    function defaultScalar(operand) {
        if (operand === "number" || operand === "money") {
            return 0;
        }
        return "";
    }

    function defaultValue(operand, op) {
        if (operand === "bool") {
            return true;
        }
        if (isListOp(op)) {
            return [];
        }
        if (op === "between") {
            return [defaultScalar(operand), defaultScalar(operand)];
        }
        return defaultScalar(operand);
    }

    // coerceValue keeps what it can of value when the operator changes shape
    // (single value, list, or a from/to pair).
    function coerceValue(operand, op, value) {
        if (operand === "bool") {
            return value === false ? false : true;
        }
        var list = Array.isArray(value) ? value.slice() : (value === "" || value == null ? [] : [value]);
        if (isListOp(op)) {
            return list.map(String);
        }
        if (op === "between") {
            var from = list.length > 0 ? list[0] : defaultScalar(operand);
            var to = list.length > 1 ? list[1] : from;
            return [from, to];
        }
        return list.length > 0 ? list[0] : defaultScalar(operand);
    }

    function newCondition(def, currency) {
        var ops = def.operators || [];
        // "at least" reads best for amounts and counts; else the first one.
        var amount = def.operand === "number" || def.operand === "money";
        var op = amount && ops.indexOf("gte") >= 0 ? "gte" : (ops.length ? ops[0] : "eq");
        var node = { type: def.id, operator: op, value: defaultValue(def.operand, op) };
        if (def.key_label) {
            node.key = "";
        }
        if (def.operand === "money") {
            node.currency = currency || "";
        }
        return node;
    }

    function scalarFromText(operand, op, text) {
        var s = String(text == null ? "" : text).trim();
        if (usesNumbers(operand, op)) {
            if (s === "") {
                return "";
            }
            var n = Number(s.replace(",", "."));
            // Not a number: keep the text so the server names the problem.
            return isFinite(n) ? n : s;
        }
        return s;
    }

    // valueFromParts turns the editor's inputs into the stored value. parts
    // holds input values, checked boxes or selected options, in order; a
    // single text input for a list holds comma-separated values.
    function valueFromParts(operand, op, parts) {
        parts = parts || [];
        if (operand === "bool") {
            return parts[0] !== "false";
        }
        if (isListOp(op)) {
            var out = [];
            for (var i = 0; i < parts.length; i++) {
                var bits = String(parts[i]).split(",");
                for (var j = 0; j < bits.length; j++) {
                    var b = bits[j].trim();
                    if (b !== "") {
                        out.push(operand === "currency" ? b.toUpperCase() : b);
                    }
                }
            }
            if (operand === "weekday") {
                // Stored in mon…sun order whatever the display order (PR-2216).
                out.sort(function (a, b) { return weekdayIndex(a) - weekdayIndex(b); });
            }
            return out;
        }
        if (op === "between") {
            return [scalarFromText(operand, op, parts[0]), scalarFromText(operand, op, parts[1])];
        }
        return scalarFromText(operand, op, parts[0]);
    }

    // fromGuided maps the guided form's condition (always, min_quantity,
    // min_cart_total) to a tree and an apply_to filter with the same meaning.
    function fromGuided(conditionType, conditionValue, currency) {
        var value = Number(conditionValue) || 0;
        if (conditionType === "min_cart_total") {
            var tree = emptyGroup();
            tree.conditions.push({ type: "cart_subtotal", operator: "gte", value: value, currency: currency || "" });
            return { conditions: tree, applyTo: null };
        }
        if (conditionType === "min_quantity") {
            var filter = emptyGroup();
            filter.conditions.push({ type: "line_quantity", operator: "gte", value: value });
            return { conditions: emptyGroup(), applyTo: filter };
        }
        return { conditions: emptyGroup(), applyTo: null };
    }

    // fromStored reads stored conditions/actions JSON (tree or a single
    // condition saved before PR-1981).
    function fromStored(conditions, actions) {
        var applyTo = actions && isTree(actions.apply_to) ? clone(actions.apply_to) : null;
        if (isTree(conditions)) {
            return { conditions: clone(conditions), applyTo: applyTo };
        }
        var c = conditions || {};
        var rules = fromGuided(c.type || "always", c.value, c.currency);
        if (applyTo && rules.applyTo) {
            applyTo.conditions = rules.applyTo.conditions.concat(applyTo.conditions || []);
        }
        return { conditions: rules.conditions, applyTo: applyTo || rules.applyTo };
    }

    // productIDs lists the product ids used by product conditions in trees,
    // once each, so admin.js can look up their names.
    function productIDs(trees, ctx) {
        var types = typesById(ctx);
        var seen = {};
        var out = [];
        function walk(node) {
            if (!node) {
                return;
            }
            if (isGroup(node)) {
                (node.conditions || []).forEach(walk);
                return;
            }
            var def = types[node.type];
            if (def && def.operand === "product" && Array.isArray(node.value)) {
                node.value.forEach(function (id) {
                    id = String(id);
                    if (id && !seen[id]) {
                        seen[id] = true;
                        out.push(id);
                    }
                });
            }
        }
        (trees || []).forEach(walk);
        return out;
    }

    function addProduct(tree, path, id) {
        var node = nodeAt(tree, path);
        if (!node || !id) {
            return tree;
        }
        var list = Array.isArray(node.value) ? node.value.map(String) : [];
        if (list.indexOf(String(id)) >= 0) {
            return tree;
        }
        return setField(tree, path, "value", list.concat([String(id)]));
    }

    function removeProduct(tree, path, id) {
        var node = nodeAt(tree, path);
        if (!node) {
            return tree;
        }
        var list = Array.isArray(node.value) ? node.value.map(String) : [];
        return setField(tree, path, "value", list.filter(function (v) { return v !== String(id); }));
    }

    function actionsWithApplyTo(actions, applyTo) {
        var out = clone(actions) || {};
        delete out.apply_to;
        if (applyTo) {
            out.apply_to = clone(applyTo);
        }
        return out;
    }

    // ── rendering ─────────────────────────────────────────────────────────

    function typesById(ctx) {
        var map = {};
        var list = (ctx && ctx.types) || [];
        for (var i = 0; i < list.length; i++) {
            map[list[i].id] = list[i];
        }
        return map;
    }

    function operatorLabel(ctx, op) {
        var list = (ctx && ctx.operators) || [];
        for (var i = 0; i < list.length; i++) {
            if (list[i].id === op) {
                return list[i].label;
            }
        }
        return op;
    }

    function option(value, label, selected) {
        return '<option value="' + esc(value) + '"' + (selected ? " selected" : "") + ">" + esc(label) + "</option>";
    }

    function inputType(operand) {
        if (operand === "date") {
            return "date";
        }
        if (operand === "time") {
            return "time";
        }
        if (operand === "number" || operand === "money") {
            return "number";
        }
        return "text";
    }

    function scalarInput(operand, op, value, label, part) {
        var type = usesNumbers(operand, op) ? "number" : inputType(operand);
        var extra = operand === "money" ? ' min="0" step="1"' : (type === "number" ? ' step="any"' : "");
        return '<input type="' + type + '" data-field="value" data-part="' + part + '"' + extra +
            ' aria-label="' + esc(label) + '" value="' + esc(value == null ? "" : value) + '">';
    }

    function lookupSelect(items, selected, label) {
        var chosen = {};
        var i;
        for (i = 0; i < selected.length; i++) {
            chosen[String(selected[i])] = true;
        }
        var html = '<select multiple data-field="value" aria-label="' + esc(label) + '" size="' + Math.min(6, Math.max(2, items.length + 1)) + '">';
        var known = {};
        for (i = 0; i < items.length; i++) {
            known[items[i].value] = true;
            html += option(items[i].value, items[i].label, !!chosen[items[i].value]);
        }
        for (i = 0; i < selected.length; i++) {
            if (!known[String(selected[i])]) {
                html += option(selected[i], selected[i], true);
            }
        }
        return html + "</select>";
    }

    function productLabel(ctx, id) {
        var labels = ctx.productLabels || {};
        return labels[id] || id;
    }

    // productPicker: chosen products by name, and a search box whose
    // results (productResultsHTML) come from the server (PR-2112b).
    function productPicker(list, ctx, label) {
        var html = '<div class="promo-rule-products">';
        if (list.length) {
            html += '<ul class="promo-rule-chosen">';
            for (var i = 0; i < list.length; i++) {
                var id = String(list[i]);
                var name = productLabel(ctx, id);
                html += "<li><span>" + esc(name) + '</span> <button type="button" class="secondary" data-act="product-remove" data-product-id="' +
                    esc(id) + '" aria-label="Remove ' + esc(name) + '">Remove</button></li>';
            }
            html += "</ul>";
        } else {
            html += '<p class="hint">No products chosen.</p>';
        }
        return html + '<input type="search" data-field="product-search" autocomplete="off" aria-label="' + esc(label) +
            ' search" placeholder="Search by name, slug or SKU"><div data-product-results></div></div>';
    }

    // productResultsHTML renders one search's state: status, or up to
    // PRODUCT_RESULTS matches not chosen yet.
    function productResultsHTML(search, key, chosen) {
        var status = search.status(key);
        if (status === "searching") {
            return '<p class="hint" role="status">Searching…</p>';
        }
        if (status === "none") {
            return '<p class="hint" role="status">No products match.</p>';
        }
        if (status === "error") {
            return '<p role="alert">' + esc(search.error(key) || "Search failed.") + "</p>";
        }
        var results = search.results(key) || [];
        if (!results.length) {
            return "";
        }
        var skip = {};
        (chosen || []).forEach(function (id) { skip[String(id)] = true; });
        var html = "";
        var shown = 0;
        for (var i = 0; i < results.length && shown < PRODUCT_RESULTS; i++) {
            var p = results[i];
            if (!p || !p.id || skip[p.id]) {
                continue;
            }
            var name = p.name || p.id;
            html += '<li><button type="button" class="secondary" data-act="product-add" data-product-id="' + esc(p.id) +
                '" data-product-label="' + esc(name) + '">' + esc(name) + "</button>" + (p.slug ? " <code>" + esc(p.slug) + "</code>" : "") + "</li>";
            shown++;
        }
        if (!shown) {
            return '<p class="hint" role="status">All matches are already chosen.</p>';
        }
        return '<ul class="promo-rule-results">' + html + "</ul>";
    }

    function valueControls(def, node, ctx, label) {
        var operand = def.operand;
        var op = node.operator;
        var value = node.value;
        if (operand === "bool") {
            return '<select data-field="value" aria-label="' + esc(label) + '">' +
                option("true", "yes", value !== false) + option("false", "no", value === false) + "</select>";
        }
        if (isListOp(op)) {
            var list = Array.isArray(value) ? value : [];
            if (operand === "weekday") {
                var boxes = "";
                var days = weekdayOrder(ctx.firstDayOfWeek);
                for (var i = 0; i < days.length; i++) {
                    boxes += '<label class="promo-rule-check"><input type="checkbox" data-field="value" value="' + days[i] + '"' +
                        (list.indexOf(days[i]) >= 0 ? " checked" : "") + "> " + weekdayLabel(days[i]) + "</label>";
                }
                return '<fieldset class="promo-rule-days"><legend class="promo-rule-hidden">' + esc(label) + "</legend>" + boxes + "</fieldset>";
            }
            if (operand === "product" && typeof ctx.createProductSearch === "function") {
                return productPicker(list, ctx, label);
            }
            var lookup = LOOKUP_OPERANDS[operand] && ctx.lookups ? ctx.lookups[LOOKUP_OPERANDS[operand]] : null;
            if (lookup && lookup.length) {
                return lookupSelect(lookup, list, label);
            }
            return '<input type="text" data-field="value" data-part="0" aria-label="' + esc(label) + '" placeholder="value, value" value="' +
                esc(list.join(", ")) + '">';
        }
        if (op === "between") {
            var pair = Array.isArray(value) ? value : ["", ""];
            return scalarInput(operand, op, pair[0], label + " from", 0) + ' <span>and</span> ' + scalarInput(operand, op, pair[1], label + " to", 1);
        }
        return scalarInput(operand, op, value, label, 0);
    }

    function keyControl(def, node, ctx) {
        var attrs = (ctx.lookups && ctx.lookups.attributes) || [];
        var label = def.key_label || "Key";
        if (!attrs.length) {
            return '<input type="text" data-field="key" aria-label="' + esc(label) + '" placeholder="' + esc(label) + '" value="' + esc(node.key || "") + '">';
        }
        var html = '<select data-field="key" aria-label="' + esc(label) + '">' + option("", "Choose…", !node.key);
        var found = false;
        for (var i = 0; i < attrs.length; i++) {
            found = found || attrs[i].value === node.key;
            html += option(attrs[i].value, attrs[i].label, attrs[i].value === node.key);
        }
        if (node.key && !found) {
            html += option(node.key, node.key, true);
        }
        return html + "</select>";
    }

    function renderLeaf(node, path, ctx, types) {
        var def = types[node.type];
        var p = path.join(".");
        if (!def) {
            return '<li class="promo-rule-leaf" data-path="' + p + '"><span class="promo-rule-label">Unknown condition “' + esc(node.type) +
                '” (its plugin may be off)</span> <button type="button" class="secondary" data-act="remove">Remove</button></li>';
        }
        var html = '<li class="promo-rule-leaf" data-path="' + p + '"><span class="promo-rule-label">' + esc(def.label) + "</span> ";
        if (def.key_label) {
            html += keyControl(def, node, ctx) + " ";
        }
        html += '<select data-field="operator" aria-label="' + esc(def.label) + ' operator">';
        for (var i = 0; i < def.operators.length; i++) {
            html += option(def.operators[i], operatorLabel(ctx, def.operators[i]), def.operators[i] === node.operator);
        }
        html += "</select> " + valueControls(def, node, ctx, def.label + " value");
        if (def.operand === "money") {
            html += ' <input type="text" data-field="currency" maxlength="3" size="4" placeholder="EUR" aria-label="' + esc(def.label) +
                ' currency" value="' + esc(node.currency || "") + '"> <span class="hint">smallest currency unit (1999 = 19.99)</span>';
        }
        return html + ' <button type="button" class="secondary" data-act="remove" aria-label="Remove ' + esc(def.label) + '">Remove</button></li>';
    }

    function addRow(ctx, inLines) {
        var list = ctx.types || [];
        var cart = "";
        var line = "";
        for (var i = 0; i < list.length; i++) {
            var opt = option("type:" + list[i].id, list[i].label, false);
            if (list[i].scope === "line") {
                line += opt;
            } else {
                cart += opt;
            }
        }
        var structure = option("group:combine", "Group of conditions", false);
        if (ctx.allowLines && !inLines) {
            structure += option("group:cart_lines", "Cart lines matching… (count lines or items)", false);
        }
        return '<div class="promo-rule-add"><select data-field="add" aria-label="Condition to add">' +
            (cart ? '<optgroup label="Cart">' + cart + "</optgroup>" : "") +
            (line ? '<optgroup label="Product in the cart line">' + line + "</optgroup>" : "") +
            '<optgroup label="Structure">' + structure + "</optgroup></select> " +
            '<button type="button" class="secondary" data-act="add">Add</button></div>';
    }

    function renderGroup(node, path, ctx, types, inLines) {
        var p = path.join(".");
        var lines = node.type === "cart_lines";
        var html = '<div class="promo-rule-group' + (lines ? " promo-rule-group--lines" : "") + '" data-path="' + p + '">' +
            '<div class="promo-rule-head">';
        if (lines) {
            html += "<span>Cart lines: the number of</span> " +
                '<select data-field="measure" aria-label="Count">' + option("lines", "lines", node.measure !== "quantity") +
                option("quantity", "items (quantity)", node.measure === "quantity") + "</select> <span>is</span> " +
                '<select data-field="operator" aria-label="Comparison">';
            for (var i = 0; i < LINE_COUNT_OPS.length; i++) {
                html += option(LINE_COUNT_OPS[i][0], LINE_COUNT_OPS[i][1], (node.operator || "gte") === LINE_COUNT_OPS[i][0]);
            }
            html += '</select> <input type="number" min="0" step="1" data-field="count" aria-label="Number" value="' +
                esc(node.count == null ? 1 : node.count) + '"> <span>where</span> ';
        } else {
            html += "<span>" + esc(path.length ? "If" : (ctx.rootLabel || "If")) + "</span> ";
        }
        html += '<select data-field="aggregator" aria-label="All or any">' + option("all", "all", node.aggregator !== "any") +
            option("any", "any", node.aggregator === "any") + "</select> <span>of these conditions are</span> " +
            '<select data-field="value" aria-label="True or false">' + option("true", "true", node.value !== false) +
            option("false", "false", node.value === false) + "</select>";
        if (path.length) {
            html += ' <button type="button" class="secondary" data-act="remove" aria-label="Remove group">Remove group</button>';
        }
        html += '</div><ul class="promo-rule-children">';
        var children = Array.isArray(node.conditions) ? node.conditions : [];
        if (!children.length) {
            html += '<li class="promo-rule-empty hint">No conditions: always true.</li>';
        }
        for (var c = 0; c < children.length; c++) {
            var childPath = path.concat([c]);
            if (isGroup(children[c])) {
                html += "<li>" + renderGroup(children[c], childPath, ctx, types, inLines || lines) + "</li>";
            } else {
                html += renderLeaf(children[c], childPath, ctx, types);
            }
        }
        return html + "</ul>" + addRow(ctx, inLines || lines) + "</div>";
    }

    function renderEditor(tree, ctx) {
        ctx = ctx || {};
        return renderGroup(isTree(tree) ? tree : emptyGroup(), [], ctx, typesById(ctx), false);
    }

    // ── DOM binding ───────────────────────────────────────────────────────

    function readParts(container) {
        var els = container.querySelectorAll('[data-field="value"]');
        var parts = [];
        for (var i = 0; i < els.length; i++) {
            var el = els[i];
            if (el.type === "checkbox") {
                if (el.checked) {
                    parts.push(el.value);
                }
            } else if (el.multiple) {
                for (var j = 0; j < el.options.length; j++) {
                    if (el.options[j].selected) {
                        parts.push(el.options[j].value);
                    }
                }
            } else {
                parts.push(el.value);
            }
        }
        return parts;
    }

    // applyChange returns the tree after the control field on node at path
    // got raw (string) or parts (value inputs).
    function applyChange(tree, path, field, raw, parts, ctx) {
        var node = nodeAt(tree, path);
        if (!node) {
            return tree;
        }
        if (isGroup(node)) {
            if (field === "value") {
                return setField(tree, path, "value", raw !== "false");
            }
            if (field === "count") {
                var n = parseInt(raw, 10);
                return setField(tree, path, "count", isFinite(n) && n >= 0 ? n : 0);
            }
            return setField(tree, path, field, raw);
        }
        var def = typesById(ctx)[node.type];
        if (!def) {
            return tree;
        }
        if (field === "operator") {
            var out = setField(tree, path, "operator", raw);
            return setField(out, path, "value", coerceValue(def.operand, raw, node.value));
        }
        if (field === "value") {
            return setField(tree, path, "value", valueFromParts(def.operand, node.operator, parts));
        }
        if (field === "currency") {
            return setField(tree, path, "currency", String(raw || "").trim().toUpperCase());
        }
        return setField(tree, path, field, String(raw || "").trim());
    }

    // mount renders tree into container and keeps it in sync. options:
    // ctx (types, operators, lookups, allowLines, rootLabel, productLabels,
    // createProductSearch(onChange) → {set, results, status, error}),
    // defaultCurrency (function), onChange(tree).
    function mount(container, tree, options) {
        options = options || {};
        var ctx = options.ctx || {};
        var state = isTree(tree) ? clone(tree) : emptyGroup();
        var search = typeof ctx.createProductSearch === "function" ? ctx.createProductSearch(renderResults) : null;

        // renderResults redraws the results of the product search at path key.
        function renderResults(key) {
            var box = container.querySelector('[data-path="' + key + '"] [data-product-results]');
            var node = nodeAt(state, parsePath(key));
            if (box && node && search) {
                box.innerHTML = productResultsHTML(search, key, node.value);
            }
        }

        function render(focus) {
            container.innerHTML = renderEditor(state, ctx);
            if (focus) {
                var sel = '[data-path="' + focus.path + '"] [data-field="' + focus.field + '"]';
                var target = container.querySelector(sel);
                if (target && typeof target.focus === "function") {
                    target.focus();
                }
            }
        }

        function update(next, focus) {
            state = next;
            render(focus);
            if (typeof options.onChange === "function") {
                options.onChange(clone(state));
            }
        }

        container.addEventListener("change", function (e) {
            var el = e.target;
            var field = el && el.getAttribute ? el.getAttribute("data-field") : null;
            if (!field || field === "add" || field === "product-search") {
                return;
            }
            var holder = el.closest("[data-path]");
            if (!holder) {
                return;
            }
            var pathText = holder.getAttribute("data-path");
            var parts = field === "value" ? readParts(holder) : null;
            update(applyChange(state, parsePath(pathText), field, el.value, parts, ctx), { path: pathText, field: field });
        });

        container.addEventListener("input", function (e) {
            var el = e.target;
            if (!search || !el || !el.getAttribute || el.getAttribute("data-field") !== "product-search") {
                return;
            }
            var holder = el.closest("[data-path]");
            if (!holder) {
                return;
            }
            var key = holder.getAttribute("data-path");
            search.set(key, el.value);
            renderResults(key);
        });

        // Enter in a product search must not submit the promotion form.
        container.addEventListener("keydown", function (e) {
            var el = e.target;
            if (e.key === "Enter" && el && el.getAttribute && el.getAttribute("data-field") === "product-search") {
                e.preventDefault();
            }
        });

        container.addEventListener("click", function (e) {
            var btn = e.target && e.target.closest ? e.target.closest("[data-act]") : null;
            if (!btn || !container.contains(btn)) {
                return;
            }
            var holder = btn.closest("[data-path]");
            var path = parsePath(holder ? holder.getAttribute("data-path") : "");
            var act = btn.getAttribute("data-act");
            var pathText = holder ? holder.getAttribute("data-path") : "";
            if (act === "product-add") {
                var id = btn.getAttribute("data-product-id");
                ctx.productLabels = ctx.productLabels || {};
                ctx.productLabels[id] = btn.getAttribute("data-product-label") || id;
                if (search) {
                    search.set(pathText, "");
                }
                update(addProduct(state, path, id), { path: pathText, field: "product-search" });
                return;
            }
            if (act === "product-remove") {
                update(removeProduct(state, path, btn.getAttribute("data-product-id")), { path: pathText, field: "product-search" });
                return;
            }
            if (act === "remove") {
                update(removeAt(state, path));
                return;
            }
            if (act === "add") {
                var select = btn.parentNode.querySelector('[data-field="add"]');
                var choice = select ? select.value : "";
                var child = null;
                if (choice === "group:combine") {
                    child = emptyGroup();
                } else if (choice === "group:cart_lines") {
                    child = newLinesNode();
                } else if (choice.indexOf("type:") === 0) {
                    var def = typesById(ctx)[choice.slice(5)];
                    var currency = typeof options.defaultCurrency === "function" ? options.defaultCurrency() : "";
                    child = def ? newCondition(def, currency) : null;
                }
                if (child) {
                    var holderPath = holder ? holder.getAttribute("data-path") : "";
                    update(addChild(state, path, child), { path: holderPath, field: "add" });
                }
            }
        });

        render();
        return {
            getTree: function () {
                return clone(state);
            },
            setTree: function (next) {
                state = isTree(next) ? clone(next) : emptyGroup();
                render();
            },
            // refresh redraws, e.g. after product names arrived.
            refresh: function () {
                render();
            }
        };
    }

    var api = {
        emptyGroup: emptyGroup,
        newLinesNode: newLinesNode,
        newCondition: newCondition,
        isTree: isTree,
        parsePath: parsePath,
        nodeAt: nodeAt,
        addChild: addChild,
        removeAt: removeAt,
        setField: setField,
        defaultValue: defaultValue,
        coerceValue: coerceValue,
        valueFromParts: valueFromParts,
        fromGuided: fromGuided,
        fromStored: fromStored,
        actionsWithApplyTo: actionsWithApplyTo,
        productIDs: productIDs,
        addProduct: addProduct,
        removeProduct: removeProduct,
        productResultsHTML: productResultsHTML,
        applyChange: applyChange,
        renderEditor: renderEditor,
        mount: mount,
        weekdayOrder: weekdayOrder
    };

    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    root.ShopandaPromoRules = api;
})(typeof window !== "undefined" ? window : this);
