// PR-1960c: rich text editor for the page body and the rich text block body.
// Squire (vendor/squire.js) is the engine; this file is the toolbar, the
// dialogs, the HTML view and the textarea sync. The textarea stays in the
// form and is what is saved, so the API does not change.
(function (root) {
    "use strict";

    // The CMS allow-list (internal/domain/cms/html_sanitize.go, PR-1960b).
    // The server cleans again on save and render; this copy only makes the
    // editor show what will be kept.
    var ALLOWED = {
        p: [], br: [], hr: [],
        h1: ["id"], h2: ["id"], h3: ["id"], h4: ["id"], h5: ["id"], h6: ["id"],
        strong: [], b: [], em: [], i: [], u: [], s: [],
        sub: [], sup: [], small: [], mark: [],
        blockquote: [], ul: [], ol: [], li: [], dl: [], dt: [], dd: [],
        a: ["href", "title", "target"],
        img: ["src", "alt", "width", "height", "srcset", "sizes", "loading"],
        figure: [], figcaption: [], code: [], pre: [],
        table: [], caption: [], thead: [], tbody: [], tfoot: [], tr: [],
        th: ["colspan", "rowspan", "scope"],
        td: ["colspan", "rowspan"],
        div: [], span: []
    };
    var DROPPED_WITH_CONTENT = ("script style template noscript iframe frame frameset object embed applet svg math " +
        "textarea select option button input title head meta link base audio video source track canvas map area " +
        "xmp plaintext noembed noframes").split(" ");
    var VOID = ["br", "hr", "img"];
    var HTML_NS = "http://www.w3.org/1999/xhtml";
    var HEADING_ID_PREFIX = "content-";
    var LINK_SCHEMES = ["http", "https", "mailto", "tel"];
    var IMAGE_SCHEMES = ["https"];

    function own(obj, key) {
        return Object.prototype.hasOwnProperty.call(obj, key);
    }

    function escapeHTML(s) {
        return String(s).replace(/[&<>"']/g, function (c) {
            return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
        });
    }

    // safeURL mirrors the server: tabs and newlines removed, other control
    // characters refused, and a scheme before the first / ? # must be listed.
    function safeURL(raw, schemes) {
        var v = String(raw == null ? "" : raw).replace(/[\t\n\r]/g, "").replace(/^[\u0000- ]+|[\u0000- ]+$/g, "");
        if (v === "" || /[\u0000-\u001f\u007f]/.test(v)) {
            return null;
        }
        var head = v.split(/[/?#]/)[0];
        var colon = head.indexOf(":");
        if (colon >= 0 && schemes.indexOf(head.slice(0, colon).toLowerCase()) < 0) {
            return null;
        }
        return v;
    }

    function safeSrcset(raw) {
        var out = [];
        var parts = String(raw).split(",");
        for (var i = 0; i < parts.length; i++) {
            var fields = parts[i].trim().split(/\s+/).filter(Boolean);
            if (fields.length > 2) { // an empty candidate fails safeURL below
                return null;
            }
            var u = safeURL(fields[0], IMAGE_SCHEMES);
            if (u === null || (fields.length === 2 && !/^[0-9.]+[wx]$/.test(fields[1]))) {
                return null;
            }
            out.push(fields.length === 2 ? u + " " + fields[1] : u);
        }
        return out.join(", ");
    }

    function cleanAttr(key, value) {
        var v = String(value);
        switch (key) {
        case "class": case "title": case "alt": case "sizes":
            return v;
        case "href":
            return safeURL(v, LINK_SCHEMES);
        case "src":
            return safeURL(v, IMAGE_SCHEMES);
        case "srcset":
            return safeSrcset(v);
        case "target":
            return v.trim().toLowerCase() === "_blank" ? "_blank" : null;
        case "width": case "height": case "colspan": case "rowspan":
            v = v.trim();
            return /^[0-9]{1,5}$/.test(v) ? v : null;
        case "loading":
            v = v.trim().toLowerCase();
            return v === "lazy" || v === "eager" ? v : null;
        case "scope":
            v = v.trim().toLowerCase();
            return ["row", "col", "rowgroup", "colgroup"].indexOf(v) >= 0 ? v : null;
        case "id":
            v = v.replace(/[^A-Za-z0-9_-]/g, "");
            if (v === "") {
                return null;
            }
            return v.indexOf(HEADING_ID_PREFIX) === 0 ? v : HEADING_ID_PREFIX + v;
        }
        return null;
    }

    // cleanNodes writes the allowed parts of DOM-like nodes as HTML: a
    // dropped element loses its content, an unknown one keeps its children.
    function cleanNodes(nodes) {
        var out = "";
        for (var i = 0; i < nodes.length; i++) {
            out += cleanNode(nodes[i]);
        }
        return out;
    }

    function cleanNode(node) {
        if (node.nodeType === 3) {
            return escapeHTML(node.nodeValue);
        }
        if (node.nodeType !== 1) {
            return "";
        }
        var tag = String(node.localName || node.nodeName || "").toLowerCase();
        if ((node.namespaceURI && node.namespaceURI !== HTML_NS) || DROPPED_WITH_CONTENT.indexOf(tag) >= 0) {
            return "";
        }
        var children = node.childNodes || [];
        if (!own(ALLOWED, tag)) {
            return cleanNodes(children);
        }
        var html = "<" + tag;
        var blank = false;
        var attrs = node.attributes || [];
        for (var i = 0; i < attrs.length; i++) {
            var key = String(attrs[i].name).toLowerCase();
            if (key !== "class" && ALLOWED[tag].indexOf(key) < 0) {
                continue;
            }
            var value = cleanAttr(key, attrs[i].value);
            if (value === null) {
                continue;
            }
            if (key === "target") {
                blank = true;
            }
            html += " " + key + '="' + escapeHTML(value) + '"';
        }
        if (blank) {
            html += ' rel="noopener noreferrer"';
        }
        html += ">";
        if (VOID.indexOf(tag) >= 0) {
            return html;
        }
        return html + cleanNodes(children) + "</" + tag + ">";
    }

    // cleanHTML parses html in an inert document (no scripts run, nothing
    // loads) and returns its allowed parts.
    function cleanHTML(html, doc) {
        var d = doc || root.document;
        var inert = d.implementation.createHTMLDocument("");
        inert.body.innerHTML = String(html == null ? "" : html);
        return cleanNodes(inert.body.childNodes).trim();
    }

    // sanitizeToDOMFragment is Squire's paste and setHTML cleaner.
    function sanitizeToDOMFragment(html, doc) {
        var d = doc || root.document;
        var tpl = d.createElement("template");
        tpl.innerHTML = cleanHTML(html, d);
        return d.importNode(tpl.content, true);
    }

    // linkURL checks a link typed in the dialog. A bare host gets https://.
    function linkURL(raw) {
        var v = String(raw == null ? "" : raw).trim();
        if (v === "") {
            return { ok: false, error: "Enter a web address." };
        }
        if (!/^[a-z][a-z0-9+.-]*:/i.test(v) && /^[^/?#.\s][^/?#\s]*\.[a-z]{2,}([/?#]|$)/i.test(v)) {
            v = "https://" + v;
        }
        var safe = safeURL(v, LINK_SCHEMES);
        if (safe === null) {
            return { ok: false, error: "Use an http, https, mailto or tel address, or a path on this shop." };
        }
        return { ok: true, url: safe };
    }

    // imageURL makes a media library address one the shop keeps: an address
    // on this shop becomes a path; anything else must be https.
    function imageURL(raw, origin) {
        var v = String(raw == null ? "" : raw).trim();
        if (origin && v.indexOf(origin + "/") === 0) {
            v = v.slice(origin.length);
        }
        var safe = safeURL(v, IMAGE_SCHEMES);
        if (safe === null) {
            return { ok: false, error: "This image address is not https, so the page would drop it. Use media storage with an https address." };
        }
        return { ok: true, url: safe };
    }

    // pathTags are the element names in a Squire path ("DIV>P.x>B#y" →
    // DIV, P, B); a selection over several nodes has none.
    function pathTags(path) {
        return String(path || "").split(">").map(function (part) {
            return part.split(/[#.[]/)[0];
        }).filter(function (tag) {
            return /^[A-Z][A-Z0-9]*$/.test(tag);
        });
    }

    function pathHas(path, tag) {
        return pathTags(path).indexOf(tag) >= 0;
    }

    // blockOf is the innermost block element of the path.
    function blockOf(path) {
        var tags = pathTags(path);
        for (var i = tags.length - 1; i >= 0; i--) {
            if (/^(P|DIV|H[1-6]|LI|PRE)$/.test(tags[i])) {
                return tags[i];
            }
        }
        return "";
    }

    // setBlockTag turns the selected top-level blocks into tag.
    function setBlockTag(editor, tag) {
        editor.modifyBlocks(function (frag) {
            var doc = frag.ownerDocument;
            var nodes = Array.prototype.slice.call(frag.childNodes);
            for (var i = 0; i < nodes.length; i++) {
                var n = nodes[i];
                if (n.nodeType !== 1 || !/^(P|DIV|H[1-6])$/.test(n.nodeName)) {
                    continue;
                }
                var el = doc.createElement(tag);
                while (n.firstChild) {
                    el.appendChild(n.firstChild);
                }
                frag.replaceChild(el, n);
            }
            return frag;
        });
    }

    function childList(node) {
        return node ? Array.prototype.slice.call(node.childNodes) : [];
    }

    // dropStrayBlock undoes a Squire quirk: when a block command covers every
    // block, modifyBlocks briefly empties the editor and its cursor fix adds
    // an empty <div><br></div> that stays after the result. A new last block
    // of just that, without the caret in it, is removed; older ones are the
    // merchant's own empty lines and stay.
    function dropStrayBlock(editor, before) {
        var root = editor.getRoot();
        var last = root && root.lastChild;
        if (!last || before.indexOf(last) >= 0 || last.nodeName !== "DIV" ||
            last.childNodes.length !== 1 || last.firstChild.nodeName !== "BR") {
            return;
        }
        var range = editor.getSelection();
        if (range && last.contains(range.startContainer)) {
            return;
        }
        root.removeChild(last);
    }

    function toggle(editor, has, on, off) {
        return has ? editor[off]() : editor[on]();
    }

    // COMMANDS: label, icon, whether it shows a pressed state, run, active.
    var COMMANDS = [
        { name: "paragraph", label: "Paragraph", icon: "pilcrow", pressed: true,
            run: function (e) { setBlockTag(e, "P"); }, active: function (e, p) { return blockOf(p) === "P"; } },
        { name: "h2", label: "Heading 2", icon: "heading-2", pressed: true,
            run: function (e) { setBlockTag(e, "H2"); }, active: function (e, p) { return blockOf(p) === "H2"; } },
        { name: "h3", label: "Heading 3", icon: "heading-3", pressed: true,
            run: function (e) { setBlockTag(e, "H3"); }, active: function (e, p) { return blockOf(p) === "H3"; } },
        { name: "bold", label: "Bold", icon: "bold", pressed: true, key: "b",
            run: function (e) { toggle(e, e.hasFormat("B"), "bold", "removeBold"); }, active: function (e) { return e.hasFormat("B"); } },
        { name: "italic", label: "Italic", icon: "italic", pressed: true, key: "i",
            run: function (e) { toggle(e, e.hasFormat("I"), "italic", "removeItalic"); }, active: function (e) { return e.hasFormat("I"); } },
        { name: "ul", label: "Bulleted list", icon: "list", pressed: true,
            run: function (e, p) { toggle(e, pathHas(p, "UL"), "makeUnorderedList", "removeList"); }, active: function (e, p) { return pathHas(p, "UL"); } },
        { name: "ol", label: "Numbered list", icon: "list-ordered", pressed: true,
            run: function (e, p) { toggle(e, pathHas(p, "OL"), "makeOrderedList", "removeList"); }, active: function (e, p) { return pathHas(p, "OL"); } },
        { name: "quote", label: "Quote", icon: "text-quote", pressed: true,
            run: function (e, p) { toggle(e, pathHas(p, "BLOCKQUOTE"), "increaseQuoteLevel", "decreaseQuoteLevel"); }, active: function (e, p) { return pathHas(p, "BLOCKQUOTE"); } },
        { name: "link", label: "Link", icon: "link", pressed: true, key: "k", dialog: "link",
            active: function (e) { return e.hasFormat("A"); } },
        { name: "image", label: "Image", icon: "image", dialog: "image" },
        { name: "clear", label: "Clear formatting", icon: "remove-formatting",
            run: function (e) { e.removeAllFormatting(); } },
        { name: "undo", label: "Undo", icon: "undo-2", run: function (e) { e.undo(); } },
        { name: "redo", label: "Redo", icon: "redo-2", run: function (e) { e.redo(); } },
        { name: "html", label: "HTML", icon: "code-xml", pressed: true, source: true }
    ];

    function commandByName(name) {
        for (var i = 0; i < COMMANDS.length; i++) {
            if (COMMANDS[i].name === name) {
                return COMMANDS[i];
            }
        }
        return null;
    }

    function iconHTML(id) {
        var tree = root.ShopandaTreeDrag;
        if (tree && typeof tree.iconSVG === "function") {
            return tree.iconSVG(id);
        }
        return '<svg class="admin-icon" aria-hidden="true" focusable="false"><use href="/admin/icons.svg#' + id + '"></use></svg>';
    }

    function toolbarHTML(id) {
        var html = '<div class="rich-text-toolbar" role="toolbar" aria-label="Formatting" aria-controls="' + escapeHTML(id) + '">';
        for (var i = 0; i < COMMANDS.length; i++) {
            var c = COMMANDS[i];
            html += '<button type="button" class="admin-icon-button rich-text-button" data-rte="' + c.name + '"' +
                ' tabindex="' + (i === 0 ? "0" : "-1") + '"' +
                ' aria-label="' + escapeHTML(c.label) + '" title="' + escapeHTML(c.label + (c.key ? " (Ctrl+" + c.key.toUpperCase() + ")" : "")) + '"' +
                (c.pressed ? ' aria-pressed="false"' : "") + ">" + iconHTML(c.icon) + "</button>";
        }
        return html + "</div>";
    }

    // rovingIndex is the button index after key on index i of n.
    function rovingIndex(key, i, n) {
        switch (key) {
        case "ArrowRight": return (i + 1) % n;
        case "ArrowLeft": return (i - 1 + n) % n;
        case "Home": return 0;
        case "End": return n - 1;
        }
        return -1;
    }

    function linkDialogHTML(url, newTab) {
        return '<form method="dialog" class="rich-text-dialog-form">' +
            "<h3>Link</h3>" +
            '<label>Web address<input name="url" type="text" inputmode="url" autocomplete="off" value="' + escapeHTML(url || "") + '"></label>' +
            '<label><input type="checkbox" name="new_tab"' + (newTab ? " checked" : "") + "> Open in a new tab</label>" +
            '<p class="rich-text-dialog-error" role="alert" hidden></p>' +
            '<div class="admin-form-actions"><button type="submit" value="ok">Apply</button> ' +
            (url ? '<button type="submit" value="remove" class="secondary" data-link-remove>Remove link</button> ' : "") +
            '<button type="submit" value="cancel" class="secondary">Cancel</button></div></form>';
    }

    function imageDialogHTML(src, alt) {
        return '<form method="dialog" class="rich-text-dialog-form">' +
            "<h3>Image</h3>" +
            '<p><img src="' + escapeHTML(src) + '" alt="" class="rich-text-dialog-preview"></p>' +
            '<label>Alt text (what the image shows, for people who cannot see it)<input name="alt" type="text" value="' + escapeHTML(alt || "") + '"></label>' +
            '<p class="rich-text-dialog-error" role="alert" hidden></p>' +
            '<div class="admin-form-actions"><button type="submit" value="ok">Insert</button> ' +
            '<button type="submit" value="cancel" class="secondary">Cancel</button></div></form>';
    }

    // openDialog shows html in a modal <dialog>; check(form, button value)
    // returns an error text to keep it open, or "" to close and resolve.
    function openDialog(doc, html, check) {
        return new Promise(function (resolve) {
            var dialog = doc.createElement("dialog");
            dialog.className = "rich-text-dialog";
            dialog.innerHTML = html;
            doc.body.appendChild(dialog);
            var form = dialog.querySelector("form");
            var errorEl = dialog.querySelector(".rich-text-dialog-error");
            var result = null;
            form.addEventListener("submit", function (ev) {
                var choice = ev.submitter ? ev.submitter.value : "ok";
                if (choice === "ok") {
                    var err = check(form);
                    if (err) {
                        ev.preventDefault();
                        errorEl.textContent = err;
                        errorEl.hidden = false;
                        return;
                    }
                }
                result = { choice: choice, form: form };
            });
            dialog.addEventListener("close", function () {
                var r = result || { choice: "cancel", form: form };
                var values = { choice: r.choice };
                Array.prototype.forEach.call(form.elements, function (el) {
                    if (el.name) {
                        values[el.name] = el.type === "checkbox" ? el.checked : el.value;
                    }
                });
                if (dialog.parentNode) {
                    dialog.parentNode.removeChild(dialog);
                }
                resolve(values);
            });
            dialog.showModal();
            var first = form.querySelector("input");
            if (first) {
                first.focus();
            }
        });
    }

    // currentLink is the href and target of the link around the selection.
    function currentLink(editor) {
        var range = editor.getSelection();
        var node = range && range.startContainer;
        while (node && node !== editor.getRoot()) {
            if (node.nodeName === "A") {
                return { href: node.getAttribute("href") || "", newTab: node.getAttribute("target") === "_blank" };
            }
            node = node.parentNode;
        }
        return { href: "", newTab: false };
    }

    // linkAttributes are the extra attributes of a new link; makeLink
    // replaces the old link, so no attributes means none.
    function linkAttributes(newTab) {
        return newTab ? { target: "_blank", rel: "noopener noreferrer" } : {};
    }

    // hasContent reports whether html keeps any text or image once cleaned.
    function hasContent(html, doc) {
        var d = doc || root.document;
        var inert = d.implementation.createHTMLDocument("");
        inert.body.innerHTML = cleanHTML(html, d);
        return inert.body.textContent.trim() !== "" || inert.body.querySelector("img") !== null;
    }

    // buildEditor puts the toolbar, the editable area and an error line
    // after the textarea's label and hides the textarea.
    function buildEditor(doc, textarea) {
        var label = textarea.closest ? textarea.closest("label") : null;
        var anchor = label || textarea;
        var labelID = (label && label.id) || ("rte-label-" + Math.random().toString(36).slice(2));
        if (label && !label.id) {
            label.id = labelID;
        }
        var editorID = labelID + "-editor";
        var wrap = doc.createElement("div");
        wrap.className = "rich-text-editor";
        wrap.innerHTML = toolbarHTML(editorID) +
            '<div class="rich-text-content" id="' + editorID + '" role="textbox" aria-multiline="true" aria-labelledby="' + labelID + '"></div>' +
            '<p class="rich-text-error" role="alert" hidden></p>';
        anchor.parentNode.insertBefore(wrap, anchor.nextSibling);
        textarea.hidden = true;
        var toolbar = wrap.querySelector(".rich-text-toolbar");
        return {
            toolbar: toolbar,
            content: wrap.querySelector(".rich-text-content"),
            errorEl: wrap.querySelector(".rich-text-error"),
            buttons: Array.prototype.slice.call(toolbar.querySelectorAll("button"))
        };
    }

    // wire connects the parts to the engine. deps: doc, openDialog(html,
    // check), hasContent(html), pickImage(callback(asset)), origin.
    function wire(parts, textarea, editor, deps) {
        var toolbar = parts.toolbar;
        var content = parts.content;
        var errorEl = parts.errorEl;
        var buttons = parts.buttons;
        var required = textarea.hasAttribute("required");
        textarea.removeAttribute("required");
        editor.setHTML(textarea.value);
        var dirty = false;
        var source = false;

        function sync() {
            if (!source) {
                textarea.value = editor.getHTML();
            }
            dirty = true;
        }

        function refresh() {
            var path = editor.getPath();
            buttons.forEach(function (b) {
                var c = commandByName(b.getAttribute("data-rte"));
                if (c.source) {
                    b.setAttribute("aria-pressed", source ? "true" : "false");
                    return;
                }
                b.disabled = source;
                if (c.pressed) {
                    b.setAttribute("aria-pressed", !source && c.active(editor, path) ? "true" : "false");
                }
            });
        }

        function showError(text) {
            errorEl.textContent = text || "";
            errorEl.hidden = !text;
        }

        function setSource(on) {
            if (on === source) {
                return;
            }
            if (on) {
                if (dirty) {
                    textarea.value = editor.getHTML();
                }
                source = true;
                content.hidden = true;
                textarea.hidden = false;
                textarea.focus();
            } else {
                source = false;
                editor.setHTML(textarea.value);
                textarea.hidden = true;
                content.hidden = false;
                dirty = true;
                textarea.value = editor.getHTML();
                editor.focus();
            }
            refresh();
        }

        function editLink() {
            var cur = currentLink(editor);
            var saved = editor.getSelection();
            return deps.openDialog(linkDialogHTML(cur.href, cur.newTab), function (form) {
                var r = linkURL(form.elements.url.value);
                return r.ok ? "" : r.error;
            }).then(function (v) {
                editor.setSelection(saved);
                if (v.choice === "remove") {
                    editor.removeLink();
                    sync();
                } else if (v.choice === "ok") {
                    editor.makeLink(linkURL(v.url).url, linkAttributes(v.new_tab));
                    sync();
                }
                editor.focus();
                refresh();
                return v;
            });
        }

        function addImage() {
            if (typeof deps.pickImage !== "function") {
                return Promise.resolve(null);
            }
            var saved = editor.getSelection();
            return new Promise(function (resolve) {
                deps.pickImage(function (asset) {
                    var src = imageURL(asset && asset.url, deps.origin);
                    if (!src.ok) {
                        showError(src.error);
                        resolve(null);
                        return;
                    }
                    deps.openDialog(imageDialogHTML(src.url, asset.alt_text || asset.alt || ""), function (form) {
                        return form.elements.alt.value.trim() === "" ? "Describe the image in a few words." : "";
                    }).then(function (v) {
                        editor.setSelection(saved);
                        if (v.choice === "ok") {
                            editor.insertImage(src.url, { alt: v.alt.trim() });
                            sync();
                        }
                        editor.focus();
                        resolve(v);
                    });
                });
            });
        }

        function run(name) {
            var c = commandByName(name);
            if (!c) {
                return null;
            }
            showError("");
            if (c.source) {
                setSource(!source);
                return null;
            }
            if (source) {
                return null;
            }
            if (c.dialog === "link") {
                return editLink();
            }
            if (c.dialog === "image") {
                return addImage();
            }
            var before = childList(editor.getRoot());
            c.run(editor, editor.getPath());
            dropStrayBlock(editor, before);
            editor.focus();
            sync();
            refresh();
            return null;
        }

        function onKeydown(ev) {
            var i = buttons.indexOf(deps.doc.activeElement);
            var next = i < 0 ? -1 : rovingIndex(ev.key, i, buttons.length);
            if (next < 0) {
                return;
            }
            ev.preventDefault();
            buttons[i].tabIndex = -1;
            buttons[next].tabIndex = 0;
            buttons[next].focus();
        }

        // onSubmit runs in the capture phase, before the form's own handler
        // reads the textarea.
        function onSubmit(ev) {
            if (!textarea.isConnected) {
                return; // the field was replaced (another block type)
            }
            if (!source && dirty) {
                textarea.value = editor.getHTML();
            }
            if (required && !deps.hasContent(textarea.value)) {
                ev.preventDefault();
                ev.stopImmediatePropagation();
                showError("Add some text before saving.");
                content.setAttribute("aria-invalid", "true");
                (source ? textarea : content).focus();
                return;
            }
            content.removeAttribute("aria-invalid");
        }

        toolbar.addEventListener("click", function (ev) {
            var b = ev.target.closest ? ev.target.closest("button[data-rte]") : null;
            if (b && !b.disabled) {
                run(b.getAttribute("data-rte"));
            }
        });
        toolbar.addEventListener("keydown", onKeydown);
        editor.addEventListener("input", sync);
        editor.addEventListener("pathChange", refresh);
        editor.addEventListener("select", refresh);
        // Squire already binds Ctrl+B, Ctrl+I, Ctrl+Z and Ctrl+Y.
        editor.setKeyHandler("Ctrl-k", function (self, ev) { ev.preventDefault(); run("link"); });
        editor.setKeyHandler("Meta-k", function (self, ev) { ev.preventDefault(); run("link"); });
        if (textarea.form) {
            textarea.form.addEventListener("submit", onSubmit, true);
        }
        refresh();

        return {
            editor: editor,
            run: run,
            refresh: refresh,
            setSource: setSource,
            isSource: function () { return source; },
            sync: sync,
            onKeydown: onKeydown,
            onSubmit: onSubmit
        };
    }

    // mount turns a textarea into the editor. opts: Squire (the engine
    // class), pickImage(callback(asset)), document. Returns a handle, or
    // null when the engine is missing (the textarea then stays as it is).
    function mount(textarea, opts) {
        opts = opts || {};
        var Engine = opts.Squire || root.Squire;
        var doc = opts.document || (textarea && textarea.ownerDocument) || root.document;
        if (typeof Engine !== "function" || !textarea || textarea.getAttribute("data-rich-text") === "mounted") {
            return null;
        }
        textarea.setAttribute("data-rich-text", "mounted");
        var parts = buildEditor(doc, textarea);
        var editor = new Engine(parts.content, {
            blockTag: "P",
            sanitizeToDOMFragment: function (html) { return sanitizeToDOMFragment(html, doc); }
        });
        return wire(parts, textarea, editor, {
            doc: doc,
            origin: doc.location ? doc.location.origin : "",
            pickImage: opts.pickImage,
            openDialog: function (html, check) { return openDialog(doc, html, check); },
            hasContent: function (html) { return hasContent(html, doc); }
        });
    }

    // load adds vendor/squire.js once; it resolves with the engine, or null
    // when it cannot load (the forms then keep the plain textarea).
    var loading = null;
    function load(src) {
        if (root.Squire) {
            return Promise.resolve(root.Squire);
        }
        if (loading) {
            return loading;
        }
        loading = new Promise(function (resolve) {
            var doc = root.document;
            var s = doc.createElement("script");
            s.src = src || "/admin/vendor/squire.js";
            s.onload = function () { resolve(root.Squire || null); };
            s.onerror = function () { loading = null; resolve(null); };
            doc.head.appendChild(s);
        });
        return loading;
    }

    var api = {
        ALLOWED: ALLOWED,
        COMMANDS: COMMANDS,
        cleanNodes: cleanNodes,
        cleanHTML: cleanHTML,
        sanitizeToDOMFragment: sanitizeToDOMFragment,
        safeURL: safeURL,
        linkURL: linkURL,
        imageURL: imageURL,
        pathTags: pathTags,
        pathHas: pathHas,
        hasContent: hasContent,
        blockOf: blockOf,
        setBlockTag: setBlockTag,
        commandByName: commandByName,
        toolbarHTML: toolbarHTML,
        rovingIndex: rovingIndex,
        linkDialogHTML: linkDialogHTML,
        imageDialogHTML: imageDialogHTML,
        linkAttributes: linkAttributes,
        currentLink: currentLink,
        wire: wire,
        mount: mount,
        load: load
    };

    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    root.ShopandaRichText = api;
})(typeof globalThis !== "undefined" ? globalThis : this);
