// product_documents_section.js — PDF documents on the product form (PR-1962c2).
// Loaded before admin.js. CommonJS-exported for Node tests.
(function (root) {
    var MAX_DOCUMENTS = 20;
    var MAX_TITLE = 200;

    function esc(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    // rowFrom reads a document of the API answer, or a picked media asset.
    function rowFrom(raw) {
        raw = raw || {};
        var titles = {};
        var src = raw.titles || {};
        Object.keys(src).forEach(function (lang) {
            titles[lang] = String(src[lang] == null ? "" : src[lang]);
        });
        return {
            asset_id: String(raw.asset_id || raw.id || ""),
            filename: String(raw.filename || ""),
            url: String(raw.url || ""),
            size: Number(raw.size || 0),
            title: String(raw.title || ""),
            titles: titles
        };
    }

    // storeLanguages lists every store language (primary, then extra) once,
    // in store order.
    function storeLanguages(stores) {
        var out = [];
        (stores || []).forEach(function (s) {
            [s && s.language].concat((s && s.extra_languages) || []).forEach(function (lang) {
                if (lang && out.indexOf(lang) < 0) {
                    out.push(lang);
                }
            });
        });
        return out;
    }

    // addDocument returns a new list with the picked asset at the end;
    // unchanged when it is already listed or the list is full.
    function addDocument(list, asset) {
        list = list || [];
        var row = rowFrom(asset);
        if (!row.asset_id || list.length >= MAX_DOCUMENTS) {
            return list;
        }
        for (var i = 0; i < list.length; i++) {
            if (list[i].asset_id === row.asset_id) {
                return list;
            }
        }
        return list.concat([row]);
    }

    function removeDocument(list, id) {
        return (list || []).filter(function (row) { return row.asset_id !== id; });
    }

    // moveDocument moves id by delta (-1 up, +1 down) within bounds.
    function moveDocument(list, id, delta) {
        list = (list || []).slice();
        for (var i = 0; i < list.length; i++) {
            if (list[i].asset_id !== id) {
                continue;
            }
            var j = i + delta;
            if (j < 0 || j >= list.length) {
                return list;
            }
            var tmp = list[i];
            list[i] = list[j];
            list[j] = tmp;
            return list;
        }
        return list;
    }

    // payloadFrom is the PUT body: titles keep only filled-in languages.
    function payloadFrom(list) {
        return {
            documents: (list || []).map(function (row) {
                var titles = {};
                Object.keys(row.titles || {}).forEach(function (lang) {
                    var t = String(row.titles[lang] || "").trim();
                    if (t) {
                        titles[lang] = t;
                    }
                });
                return { asset_id: row.asset_id, title: String(row.title || "").trim(), titles: titles };
            })
        };
    }

    function sizeText(bytes) {
        if (!bytes) {
            return "";
        }
        if (bytes < 1024 * 1024) {
            return Math.max(1, Math.round(bytes / 1024)) + " KB";
        }
        return (Math.round(bytes * 10 / (1024 * 1024)) / 10) + " MB";
    }

    function rowHTML(row, i, count, state) {
        var id = esc(row.asset_id);
        var name = row.filename || row.asset_id;
        var ro = state.canWrite ? "" : " readonly";
        var html = '<li data-document-id="' + id + '">' +
            '<p>' + (row.url ? '<a href="' + esc(row.url) + '" target="_blank" rel="noopener">' + esc(name) + '</a>' : esc(name) + ' <em>(no longer a public PDF)</em>') +
            (row.size ? ' <span class="settings-scope-note">' + esc(sizeText(row.size)) + '</span>' : '') + '</p>' +
            '<label>Title <input data-doc-title data-id="' + id + '" maxlength="' + MAX_TITLE + '" placeholder="' + esc(name) + '" value="' + esc(row.title) + '"' + ro + '></label>';
        if (state.languages.length > 1) {
            var filled = state.languages.some(function (lang) { return row.titles[lang]; });
            html += '<details' + (filled ? ' open' : '') + '><summary>Title per language</summary>';
            state.languages.forEach(function (lang) {
                html += '<label>' + esc(lang) + ' <input data-doc-title-lang="' + esc(lang) + '" data-id="' + id + '" maxlength="' + MAX_TITLE + '" value="' + esc(row.titles[lang] || "") + '"' + ro + '></label>';
            });
            html += '</details>';
        }
        if (state.canWrite) {
            // PR-2159: the admin icon buttons (admin_icon_button.js).
            var icons = root.ShopandaAdminIcons;
            html += '<div class="product-documents__actions">' + icons.group(
                icons.button("arrow-up", "Move " + name + " up", { attrs: 'data-doc-move="-1" data-id="' + id + '"', disabled: i === 0 }) +
                icons.button("arrow-down", "Move " + name + " down", { attrs: 'data-doc-move="1" data-id="' + id + '"', disabled: i === count - 1 }) +
                icons.button("x", "Remove " + name, { kind: "danger", attrs: 'data-doc-remove data-id="' + id + '"' })) +
                '</div>';
        }
        return html + '</li>';
    }

    function sectionHTML(state) {
        var list = state.list;
        var html = '<h3>Documents</h3><div data-documents-msg></div>' +
            '<p class="settings-scope-note">PDF files from the media library, shown on the product page under “Documents” in this order (up to ' + MAX_DOCUMENTS + '). An empty title shows the file name' +
            (state.languages.length > 1 ? '; a title per language is used in that language' : '') + '.</p>';
        if (!list.length) {
            html += '<p class="settings-scope-note">None yet.</p>';
        } else {
            html += '<ol class="product-documents">';
            for (var i = 0; i < list.length; i++) {
                html += rowHTML(list[i], i, list.length, state);
            }
            html += '</ol>';
        }
        if (state.canWrite) {
            html += '<div class="admin-form-actions">' +
                '<button type="button" class="secondary" data-documents-add' + (list.length >= MAX_DOCUMENTS ? ' disabled' : '') + '>+ Add document</button>' +
                '<button type="button" data-documents-save>Save documents</button></div>';
        }
        return html;
    }

    function findRow(list, id) {
        for (var i = 0; i < list.length; i++) {
            if (list[i].asset_id === id) {
                return list[i];
            }
        }
        return null;
    }

    // bindDocumentsSection loads the list and wires add (opts.pickFile(cb)
    // opens the PDF picker), titles, reorder, remove and save (PUT of the
    // whole list). opts: {productID, api, canWrite, languages, pickFile}.
    function bindDocumentsSection(host, opts) {
        opts = opts || {};
        if (!host || !opts.productID || typeof opts.api !== "function") {
            return null;
        }
        var base = "/admin/products/" + encodeURIComponent(opts.productID) + "/documents";
        var state = { list: [], canWrite: !!opts.canWrite, languages: opts.languages || [] };

        function setMessage(text, isError) {
            var el = host.querySelector("[data-documents-msg]");
            if (el) {
                el.innerHTML = text ? '<p' + (isError ? ' role="alert"' : ' role="status"') + '>' + esc(text) + '</p>' : "";
            }
        }

        function applyList(body) {
            if (!body || body.error) {
                throw new Error((body && body.error && body.error.message) || "Failed to load documents.");
            }
            state.list = ((body.data && body.data.documents) || []).map(rowFrom);
        }

        function render() {
            host.innerHTML = sectionHTML(state);
            host.querySelectorAll("[data-doc-title]").forEach(function (input) {
                input.addEventListener("input", function () {
                    var row = findRow(state.list, input.getAttribute("data-id"));
                    if (row) {
                        row.title = input.value || "";
                    }
                });
            });
            host.querySelectorAll("[data-doc-title-lang]").forEach(function (input) {
                input.addEventListener("input", function () {
                    var row = findRow(state.list, input.getAttribute("data-id"));
                    if (row) {
                        row.titles[input.getAttribute("data-doc-title-lang")] = input.value || "";
                    }
                });
            });
            host.querySelectorAll("[data-doc-move]").forEach(function (btn) {
                btn.addEventListener("click", function () {
                    state.list = moveDocument(state.list, btn.getAttribute("data-id"), parseInt(btn.getAttribute("data-doc-move"), 10));
                    render();
                });
            });
            host.querySelectorAll("[data-doc-remove]").forEach(function (btn) {
                btn.addEventListener("click", function () {
                    state.list = removeDocument(state.list, btn.getAttribute("data-id"));
                    render();
                });
            });
            var add = host.querySelector("[data-documents-add]");
            if (add && typeof opts.pickFile === "function") {
                add.addEventListener("click", function () {
                    opts.pickFile(function (asset) {
                        state.list = addDocument(state.list, asset);
                        render();
                    });
                });
            }
            var save = host.querySelector("[data-documents-save]");
            if (save) {
                save.addEventListener("click", function () {
                    save.disabled = true;
                    return opts.api(base, { method: "PUT", body: JSON.stringify(payloadFrom(state.list)) }).then(function (body) {
                        applyList(body);
                        render();
                        setMessage("Documents saved.", false);
                    }).catch(function (err) {
                        save.disabled = false;
                        setMessage((err && err.message) || "Failed to save documents.", true);
                    });
                });
            }
        }

        host.innerHTML = '<p class="settings-scope-note">Loading documents…</p>';
        return opts.api(base).then(applyList).then(render).catch(function (err) {
            render();
            setMessage((err && err.message) || "Failed to load documents.", true);
        });
    }

    var api = {
        MAX_DOCUMENTS: MAX_DOCUMENTS,
        rowFrom: rowFrom,
        storeLanguages: storeLanguages,
        addDocument: addDocument,
        removeDocument: removeDocument,
        moveDocument: moveDocument,
        payloadFrom: payloadFrom,
        sizeText: sizeText,
        sectionHTML: sectionHTML,
        bindDocumentsSection: bindDocumentsSection
    };
    root.ShopandaProductDocumentsSection = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof window !== "undefined" ? window : globalThis);
