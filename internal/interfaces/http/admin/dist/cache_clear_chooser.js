// cache_clear_chooser.js: Operations → Cache, Clear by tag or prefix
// picks from what the shop writes (PR-1906c). GET /admin/cache/catalog
// lists the tag families and key prefixes. A fixed entry is the value; an
// entry built from an id shows its picker: product, content page and
// content block search as you type, category, store and language are a
// select. The built value is shown read-only ("Will clear tag …") and
// written to the form's value input, which buildPayload sends. Other
// value… shows that input for plugin tags and advanced use; Key mode keeps
// it as the only field. A lookup the account may not use, or a catalog
// that does not load, leaves the free text. Loaded before admin.js.
(function (root) {
    "use strict";

    var OTHER = "__other";
    var MIN_SEARCH = 2;
    var LIMIT = 10;
    var DEBOUNCE_MS = 300;
    var NOUNS = {
        product: "products",
        category: "categories",
        page: "content pages",
        content_block: "content blocks",
        store: "stores",
        language: "languages"
    };
    var SEARCHED = { product: true, page: true, content_block: true };

    function esc(value) {
        return String(value == null ? "" : value)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function pick(obj, a, b) {
        return obj[a] != null ? obj[a] : obj[b];
    }

    // buildValue is the tag or prefix for an entry and id, as the server's
    // CatalogEntry.Build ("" without an id).
    function buildValue(entry, id) {
        if (!entry.picker) {
            return String(entry.value || "");
        }
        var v = String(id == null ? "" : id).trim();
        if (!v) {
            return "";
        }
        return String(entry.prefix || "") + (entry.lower_case_id ? v.toLowerCase() : v) + String(entry.suffix || "");
    }

    // entriesFor is the catalog's list for a mode (both lists are checked
    // when the catalog loads).
    function entriesFor(catalog, mode) {
        return catalog[mode === "prefix" ? "prefixes" : "tags"];
    }

    // searchURLs are the lookups for a search picker and text.
    function searchURLs(picker, text) {
        var q = encodeURIComponent(text);
        if (picker === "product") {
            return ["/admin/products?offset=0&limit=" + LIMIT + "&name=" + q, "/admin/products?offset=0&limit=" + LIMIT + "&sku=" + q];
        }
        if (picker === "page") {
            return ["/admin/pages?offset=0&limit=" + LIMIT + "&title=" + q];
        }
        return ["/admin/content-blocks?offset=0&limit=" + LIMIT + "&title=" + q];
    }

    // searchItems reads a search answer as [{id, label}].
    function searchItems(picker, data) {
        var rows = data && data[picker === "product" ? "products" : picker === "page" ? "pages" : "blocks"];
        if (!Array.isArray(rows)) {
            return null;
        }
        return rows.map(function (r) {
            r = r || {};
            var id = String(pick(r, "id", "ID") || "");
            if (picker === "product") {
                var skus = Array.isArray(r.skus) && r.skus.length ? " (" + r.skus.join(", ") + ")" : "";
                return { id: id, label: String(pick(r, "name", "Name") || id) + skus };
            }
            var title = String(r.title || "");
            return { id: id, label: picker === "page" && r.slug ? title + " (/" + r.slug + ")" : title || id };
        }).filter(function (i) { return i.id; });
    }

    function categoryItems(nodes, depth, out) {
        (Array.isArray(nodes) ? nodes : []).forEach(function (n) {
            n = n || {};
            var id = String(pick(n, "id", "ID") || "");
            if (id) {
                out.push({ id: id, label: new Array(depth + 1).join("— ") + String(pick(n, "name", "Name") || id) });
            }
            categoryItems(n.children, depth + 1, out);
        });
        return out;
    }

    // listItems reads a select picker's answer as [{id, label}].
    function listItems(picker, data) {
        if (picker === "category") {
            return data && Array.isArray(data.categories) ? categoryItems(data.categories, 0, []) : null;
        }
        var stores = data && data.stores;
        if (!Array.isArray(stores)) {
            return null;
        }
        if (picker === "store") {
            return stores.map(function (s) {
                s = s || {};
                var id = String(pick(s, "id", "ID") || "");
                var code = String(pick(s, "code", "Code") || "");
                return { id: id, label: String(pick(s, "name", "Name") || code || id) + (code ? " (" + code + ")" : "") };
            }).filter(function (i) { return i.id; });
        }
        var seen = {};
        stores.forEach(function (s) {
            s = s || {};
            var extra = pick(s, "extra_languages", "ExtraLanguages");
            [pick(s, "language", "Language")].concat(Array.isArray(extra) ? extra : []).forEach(function (l) {
                var code = String(l || "").trim().toLowerCase();
                if (code) {
                    seen[code] = true;
                }
            });
        });
        return Object.keys(seen).sort().map(function (c) { return { id: c, label: c }; });
    }

    function listURL(picker) {
        return picker === "category" ? "/admin/categories" : "/admin/stores";
    }

    function failText(picker, body) {
        var noun = NOUNS[picker] || "values";
        if (body && body.error && body.error.code === "forbidden") {
            return "Your account cannot look up " + noun + ". Choose Other value… and type the id.";
        }
        return "Could not load " + noun + ". Choose Other value… and type the id.";
    }

    function previewHTML(mode, value) {
        return value ? "Will clear " + mode + " <code>" + esc(value) + "</code>." : "";
    }

    // mount wires the chooser. opts: {host, otherField, valueInput, api,
    // setTimeout, clearTimeout}. Returns {setMode(mode), reset(), ready}.
    function mount(opts) {
        var later = opts.setTimeout || root.setTimeout;
        var cancel = opts.clearTimeout || root.clearTimeout;
        var catalog = null;
        var failed = false;
        var mode = "";
        var choice = "";
        var picked = null;
        var search = "";
        var items = null;
        var note = "";
        var timer = null;
        var seq = 0;

        function entry() {
            var list = entriesFor(catalog, mode);
            for (var i = 0; i < list.length; i++) {
                if (list[i].code === choice) {
                    return list[i];
                }
            }
            return null;
        }

        function setValue(v) {
            opts.valueInput.value = v;
        }

        function pickerHTML(e) {
            var noun = NOUNS[e.picker] || "values";
            if (picked) {
                return '<p>Selected: <strong>' + esc(picked.label) + '</strong> <button type="button" class="secondary outline" data-cache-change>Change</button></p>';
            }
            var html = "";
            if (SEARCHED[e.picker]) {
                html += '<label>Find ' + esc(noun) + ' <input type="search" data-cache-search value="' + esc(search) + '" autocomplete="off"></label>';
                if (items && items.length) {
                    html += '<ul class="cache-clear-results">' + items.map(function (i, n) {
                        return '<li><button type="button" class="secondary outline" data-cache-pick="' + n + '">' + esc(i.label) + "</button></li>";
                    }).join("") + "</ul>";
                } else if (items) {
                    html += '<p class="admin-muted">No ' + esc(noun) + " found.</p>";
                } else if (!note) {
                    html += '<p class="admin-muted">Type at least ' + MIN_SEARCH + " characters.</p>";
                }
            } else if (items) {
                html += '<label>' + esc(e.label) + ' <select data-cache-pick-select><option value="">Choose…</option>' + items.map(function (i) {
                    return '<option value="' + esc(i.id) + '">' + esc(i.label) + "</option>";
                }).join("") + "</select></label>";
                if (!items.length) {
                    html += '<p class="admin-muted">No ' + esc(noun) + " yet.</p>";
                }
            } else if (!note) {
                html += "<p>Loading " + esc(noun) + "…</p>";
            }
            return html + (note ? '<p role="alert">' + esc(note) + "</p>" : "");
        }

        function paint() {
            var choosing = (mode === "tag" || mode === "prefix") && catalog;
            opts.otherField.hidden = !!choosing && choice !== OTHER;
            if (!choosing) {
                opts.host.innerHTML = (mode === "tag" || mode === "prefix") && failed ?
                    '<p class="admin-muted">The list of ' + mode + "s did not load; type the value.</p>" : "";
                return;
            }
            var html = '<label>' + (mode === "tag" ? "Tag" : "Prefix") + ' <select data-cache-choice><option value="">Choose…</option>';
            entriesFor(catalog, mode).forEach(function (e) {
                html += '<option value="' + esc(e.code) + '"' + (e.code === choice ? " selected" : "") + ">" + esc(e.label) + "</option>";
            });
            html += '<option value="' + OTHER + '"' + (choice === OTHER ? " selected" : "") + ">Other value…</option></select></label>";
            var e = entry();
            if (e) {
                html += '<p class="admin-muted">' + esc(e.description) + "</p>";
                if (e.picker) {
                    html += pickerHTML(e);
                }
                html += '<p data-cache-preview>' + previewHTML(mode, opts.valueInput.value) + "</p>";
            }
            opts.host.innerHTML = html;
            bind();
        }

        function loadList(e) {
            var mine = ++seq;
            var done = function (body) {
                if (mine !== seq) {
                    return;
                }
                var list = listItems(e.picker, body && body.data);
                if (list) {
                    items = list;
                } else {
                    note = failText(e.picker, body);
                }
                paint();
            };
            Promise.resolve(opts.api(listURL(e.picker))).then(done, function () { done(null); });
        }

        function runSearch(e) {
            var text = search.trim();
            var mine = ++seq;
            if (text.length < MIN_SEARCH) {
                items = null;
                note = "";
                paint();
                return;
            }
            Promise.all(searchURLs(e.picker, text).map(function (u) {
                return Promise.resolve(opts.api(u)).then(null, function () { return null; });
            })).then(function (bodies) {
                if (mine !== seq) {
                    return;
                }
                var merged = [];
                var seen = {};
                var bad = null;
                bodies.forEach(function (body) {
                    var found = searchItems(e.picker, body && body.data);
                    if (!found) {
                        bad = bad || body || {};
                        return;
                    }
                    found.forEach(function (i) {
                        if (!seen[i.id]) {
                            seen[i.id] = true;
                            merged.push(i);
                        }
                    });
                });
                items = bad && !merged.length ? null : merged;
                note = bad && !merged.length ? failText(e.picker, bad) : "";
                paint();
                var again = opts.host.querySelector("[data-cache-search]");
                if (again) {
                    again.focus();
                }
            });
        }

        function choose(id) {
            var found = (items || []).filter(function (i) { return i.id === id; })[0];
            if (!found) {
                return;
            }
            picked = found;
            setValue(buildValue(entry(), id));
            paint();
        }

        function bind() {
            var sel = opts.host.querySelector("[data-cache-choice]");
            if (sel) {
                sel.addEventListener("change", function () {
                    choice = String(sel.value || "");
                    picked = null;
                    search = "";
                    items = null;
                    note = "";
                    seq++;
                    var e = entry();
                    setValue(e ? buildValue(e, "") : "");
                    paint();
                    if (e && e.picker && !SEARCHED[e.picker]) {
                        loadList(e);
                    }
                    if (choice === OTHER && typeof opts.valueInput.focus === "function") {
                        opts.valueInput.focus();
                    }
                });
            }
            var input = opts.host.querySelector("[data-cache-search]");
            if (input) {
                input.addEventListener("input", function () {
                    search = String(input.value || "");
                    if (timer) {
                        cancel(timer);
                    }
                    var e = entry();
                    timer = later(function () {
                        timer = null;
                        runSearch(e);
                    }, DEBOUNCE_MS);
                });
            }
            Array.prototype.forEach.call(opts.host.querySelectorAll("[data-cache-pick]"), function (btn) {
                btn.addEventListener("click", function () {
                    var found = items[Number(btn.getAttribute("data-cache-pick"))];
                    choose(found.id);
                });
            });
            var list = opts.host.querySelector("[data-cache-pick-select]");
            if (list) {
                list.addEventListener("change", function () {
                    choose(String(list.value || ""));
                });
            }
            var change = opts.host.querySelector("[data-cache-change]");
            if (change) {
                change.addEventListener("click", function () {
                    var e = entry();
                    picked = null;
                    setValue("");
                    paint();
                    if (!SEARCHED[e.picker]) {
                        loadList(e);
                    }
                });
            }
        }

        // reset starts the mode over (after a clear, or a new mode).
        function reset() {
            choice = "";
            picked = null;
            search = "";
            items = null;
            note = "";
            seq++;
            paint();
        }

        var ready = Promise.resolve(opts.api("/admin/cache/catalog")).then(function (body) {
            var data = body && body.data;
            if (data && Array.isArray(data.tags) && Array.isArray(data.prefixes)) {
                catalog = data;
            } else {
                failed = true;
            }
        }, function () {
            failed = true;
        }).then(paint);

        return {
            setMode: function (next) {
                mode = next;
                setValue("");
                reset();
            },
            reset: reset,
            ready: ready
        };
    }

    var api = {
        OTHER: OTHER,
        buildValue: buildValue,
        searchURLs: searchURLs,
        searchItems: searchItems,
        listItems: listItems,
        mount: mount
    };

    root.ShopandaCacheClearChooser = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
