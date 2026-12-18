// PR-1960c: rich text editor toolbar, cleaner and textarea sync.
const test = require("node:test");
const assert = require("node:assert/strict");
const path = require("node:path");

const rte = require(path.join(__dirname, "dist/rich_text_editor.js"));

// el and text build DOM-like nodes for cleanNodes.
function el(tag, attrs, children, ns) {
    return {
        nodeType: 1,
        localName: tag,
        namespaceURI: ns || "http://www.w3.org/1999/xhtml",
        attributes: Object.keys(attrs || {}).map((name) => ({ name, value: attrs[name] })),
        childNodes: children || [],
    };
}
function text(v) {
    return { nodeType: 3, nodeValue: v };
}

test("cleanNodes keeps the CMS allow-list and nothing else", () => {
    const out = rte.cleanNodes([
        el("h2", { id: "Intro!", onclick: "x()" }, [text("Hi & <you>")]),
        el("p", { style: "color:red", class: "lead" }, [
            el("b", {}, [text("bold")]),
            el("a", { href: "javascript:alert(1)" }, [text("bad")]),
            el("a", { href: "https://x.test/a?b=1&c=2", target: "_BLANK", rel: "opener" }, [text("ok")]),
            el("font", { color: "red" }, [text("kept text")]),
        ]),
        el("script", {}, [text("alert(1)")]),
        el("svg", {}, [el("a", { href: "/x" }, [text("in svg")])], "http://www.w3.org/2000/svg"),
        el("img", { src: "http://x.test/a.png", alt: "a" }, []),
        el("img", { src: "/media/a.png", alt: 'say "hi"', width: "120", height: "9x", loading: "LAZY" }, []),
        el("img", { src: "https://x.test/a.png", srcset: "https://x.test/a.png 1x, /b.png 2x", sizes: "100vw" }, []),
        el("img", { src: "https://x.test/a.png", srcset: "javascript:x 1x" }, []),
        el("th", { scope: "COL", colspan: "2", rowspan: "123456" }, [text("h")]),
        el("td", { scope: "row" }, [text("d")]),
        { nodeType: 8, nodeValue: "comment" },
    ]);
    assert.equal(out,
        '<h2 id="content-Intro">Hi &amp; &lt;you&gt;</h2>' +
        '<p class="lead"><b>bold</b><a>bad</a><a href="https://x.test/a?b=1&amp;c=2" target="_blank" rel="noopener noreferrer">ok</a>kept text</p>' +
        '<img alt="a">' +
        '<img src="/media/a.png" alt="say &quot;hi&quot;" width="120" loading="lazy">' +
        '<img src="https://x.test/a.png" srcset="https://x.test/a.png 1x, /b.png 2x" sizes="100vw">' +
        '<img src="https://x.test/a.png">' +
        '<th scope="col" colspan="2">h</th>' +
        "<td>d</td>");
    assert.equal(rte.cleanNodes([el("h3", { id: "content-x" }, [])]), '<h3 id="content-x"></h3>');
    assert.equal(rte.cleanNodes([el("h3", { id: "!!" }, [])]), "<h3></h3>");
    assert.equal(rte.cleanNodes([el("a", { target: "_self" }, [])]), "<a></a>");
    assert.equal(rte.cleanNodes([el("br", {}, [text("x")])]), "<br>");
    assert.equal(rte.cleanNodes([{ nodeType: 1, nodeName: "EM", attributes: [], childNodes: [text("e")] }]), "<em>e</em>");
    assert.equal(rte.cleanNodes([el("a", { href: "http://x.test" }, []), el("a", { href: "mailto:a@b.test" }, [])]),
        '<a href="http://x.test"></a><a href="mailto:a@b.test"></a>');
    assert.equal(rte.cleanNodes([el("img", { loading: "Eager" }, []), el("th", { scope: "everything" }, [])]),
        '<img loading="eager"><th></th>');
    assert.equal(rte.cleanNodes([el("p", {}, [text("m")], "http://www.w3.org/1998/Math/MathML"), el("p", {}, [text("x")], null)]),
        "<p>x</p>", "an element from another namespace is dropped with its content");
});

test("srcset keeps only well-formed https candidates", () => {
    const srcset = (v) => rte.cleanNodes([el("img", { srcset: v }, [])]);
    assert.equal(srcset("https://a.test/a.png 480w,/b.png"), '<img srcset="https://a.test/a.png 480w, /b.png">');
    assert.equal(srcset("https://a.test/a.png 1x, "), "<img>", "an empty candidate");
    assert.equal(srcset("https://a.test/a.png 1x 2x"), "<img>", "three fields");
    assert.equal(srcset("https://a.test/a.png huge"), "<img>", "a bad descriptor");
});

test("the allow-list matches the server (PR-1960b)", () => {
    assert.deepEqual(Object.keys(rte.ALLOWED).sort(), ("p br hr h1 h2 h3 h4 h5 h6 strong b em i u s sub sup small mark blockquote ul ol li dl dt dd " +
        "a img figure figcaption code pre table caption thead tbody tfoot tr th td div span").split(" ").sort());
});

test("safeURL refuses other schemes and control characters", () => {
    const links = ["http", "https", "mailto", "tel"];
    assert.equal(rte.safeURL(" https://x.test ", links), "https://x.test");
    assert.equal(rte.safeURL("java\tscript:alert(1)", links), null);
    assert.equal(rte.safeURL("JAVASCRIPT:alert(1)", links), null);
    assert.equal(rte.safeURL("/path:with/colon", links), "/path:with/colon");
    assert.equal(rte.safeURL("a?b:c", links), "a?b:c");
    assert.equal(rte.safeURL("x\u0001y", links), null);
    assert.equal(rte.safeURL("", links), null);
    assert.equal(rte.safeURL(null, links), null);
    assert.equal(rte.safeURL("mailto:a@b.test", links), "mailto:a@b.test");
    assert.equal(rte.safeURL("https://x\r\n.test", links), "https://x.test");
    assert.equal(rte.safeURL("HTTPS://x.test", links), "HTTPS://x.test");
    assert.equal(rte.safeURL(":x", links), null, "an empty scheme is not a path");
});

test("linkURL adds https to a bare host and explains refusals", () => {
    assert.deepEqual(rte.linkURL("example.com/a"), { ok: true, url: "https://example.com/a" });
    assert.deepEqual(rte.linkURL(" /pages/about "), { ok: true, url: "/pages/about" });
    assert.deepEqual(rte.linkURL("#top"), { ok: true, url: "#top" });
    assert.deepEqual(rte.linkURL("tel:+48123"), { ok: true, url: "tel:+48123" });
    assert.deepEqual(rte.linkURL("about"), { ok: true, url: "about" });
    assert.deepEqual(rte.linkURL("mailto:a@b.co"), { ok: true, url: "mailto:a@b.co" });
    assert.equal(rte.linkURL("").ok, false);
    assert.match(rte.linkURL("javascript:alert(1)").error, /http, https, mailto or tel/);
    assert.match(rte.linkURL(null).error, /Enter a web address/);
});

test("imageURL turns this shop's address into a path and needs https otherwise", () => {
    const origin = "http://127.0.0.1:8080";
    assert.deepEqual(rte.imageURL("http://127.0.0.1:8080/media/a.png", origin), { ok: true, url: "/media/a.png" });
    assert.deepEqual(rte.imageURL("https://cdn.test/a.png", origin), { ok: true, url: "https://cdn.test/a.png" });
    assert.equal(rte.imageURL("http://cdn.test/a.png", origin).ok, false);
    assert.equal(rte.imageURL("http://127.0.0.1:8080/media/a.png", "").ok, false);
    assert.equal(rte.imageURL("http://127.0.0.1:80800/a.png", origin).ok, false, "a longer host is not this shop");
    assert.match(rte.imageURL(undefined, origin).error, /https/);
});

test("Squire paths give tags and the innermost block", () => {
    assert.deepEqual(rte.pathTags("DIV#a>P.x.y>B[dir=rtl]"), ["DIV", "P", "B"]);
    assert.deepEqual(rte.pathTags("(selection)"), []);
    assert.deepEqual(rte.pathTags(""), []);
    assert.equal(rte.pathHas("BLOCKQUOTE>UL>LI", "UL"), true);
    assert.equal(rte.pathHas("BLOCKQUOTE>UL>LI", "OL"), false);
    assert.equal(rte.blockOf("BLOCKQUOTE>H2>B"), "H2");
    assert.equal(rte.blockOf("UL>LI>B"), "LI");
    assert.equal(rte.blockOf("B"), "");
    assert.equal(rte.blockOf("DIV>P>B"), "P", "the innermost block wins");
});

test("toolbar is a labelled toolbar with one tab stop and pressed states", () => {
    const html = rte.toolbarHTML("ed-1");
    assert.match(html, /^<div class="rich-text-toolbar" role="toolbar" aria-label="Formatting" aria-controls="ed-1">/);
    const buttons = html.match(/<button [^>]*>/g);
    assert.equal(buttons.length, rte.COMMANDS.length);
    assert.equal(buttons.filter((b) => b.includes('tabindex="0"')).length, 1);
    assert.ok(buttons[0].includes('tabindex="0"'));
    for (const name of ["Paragraph", "Heading 2", "Heading 3", "Bold", "Italic", "Bulleted list", "Numbered list", "Quote", "Link", "Image", "Clear formatting", "Undo", "Redo", "HTML"]) {
        assert.ok(html.includes('aria-label="' + name + '"'), name);
    }
    assert.ok(html.includes('title="Bold (Ctrl+B)"'));
    assert.ok(html.includes('title="Link (Ctrl+K)"'));
    assert.ok(!/data-rte="undo"[^>]*aria-pressed/.test(html));
    assert.ok(/data-rte="bold"[^>]*aria-pressed="false"/.test(html));
    assert.ok(html.includes('href="/admin/icons.svg#heading-2"'));
    assert.ok(html.includes('aria-controls="ed-1"'));
    assert.ok(rte.toolbarHTML('"x').includes('aria-controls="&quot;x"'));
});

test("rovingIndex wraps and ignores other keys", () => {
    assert.equal(rte.rovingIndex("ArrowRight", 2, 3), 0);
    assert.equal(rte.rovingIndex("ArrowLeft", 0, 3), 2);
    assert.equal(rte.rovingIndex("Home", 2, 3), 0);
    assert.equal(rte.rovingIndex("End", 0, 3), 2);
    assert.equal(rte.rovingIndex("Enter", 0, 3), -1);
});

test("dialogs escape what they show", () => {
    const link = rte.linkDialogHTML('https://x.test/"><img src=x>', true);
    assert.ok(link.includes('value="https://x.test/&quot;&gt;&lt;img src=x&gt;"'));
    assert.ok(link.includes('name="new_tab" checked'));
    assert.ok(link.includes('value="remove"'));
    assert.ok(!rte.linkDialogHTML("", false).includes('value="remove"'));
    assert.ok(!rte.linkDialogHTML("", false).includes("checked"));
    const img = rte.imageDialogHTML('/a.png"', "<b>");
    assert.ok(img.includes('src="/a.png&quot;"'));
    assert.ok(img.includes('value="&lt;b&gt;"'));
    assert.deepEqual(rte.linkAttributes(true), { target: "_blank", rel: "noopener noreferrer" });
    assert.deepEqual(rte.linkAttributes(false), {});
});

// stubEditor records calls and answers like Squire.
function stubEditor(state) {
    const calls = [];
    const handlers = {};
    const keys = {};
    const ed = {
        calls, handlers, keys,
        html: "",
        path: state.path || "P",
        formats: state.formats || {},
        setHTML(h) { calls.push(["setHTML", h]); this.html = "<p>" + h + "</p>"; },
        getHTML() { return this.html; },
        getPath() { return this.path; },
        hasFormat(tag) { return !!this.formats[tag]; },
        getSelection() { return state.range || { startContainer: null }; },
        setSelection(r) { calls.push(["setSelection", r]); },
        getRoot() { return state.root || null; },
        addEventListener(type, fn) { handlers[type] = fn; },
        setKeyHandler(key, fn) { keys[key] = fn; },
        focus() { calls.push(["focus"]); },
        modifyBlocks(fn) { calls.push(["modifyBlocks", fn]); },
    };
    for (const m of ["bold", "removeBold", "italic", "removeItalic", "makeUnorderedList", "makeOrderedList", "removeList",
        "increaseQuoteLevel", "decreaseQuoteLevel", "removeAllFormatting", "undo", "redo", "removeLink"]) {
        ed[m] = function () { calls.push([m]); };
    }
    ed.makeLink = function (url, attrs) { calls.push(["makeLink", url, attrs]); };
    ed.insertImage = function (src, attrs) { calls.push(["insertImage", src, attrs]); };
    return ed;
}

function fakeNode() {
    const attrs = {};
    const listeners = {};
    return {
        attrs, listeners, hidden: false, disabled: false, tabIndex: -1, focused: 0, textContent: "",
        setAttribute(k, v) { attrs[k] = String(v); },
        getAttribute(k) { return Object.prototype.hasOwnProperty.call(attrs, k) ? attrs[k] : null; },
        hasAttribute(k) { return Object.prototype.hasOwnProperty.call(attrs, k); },
        removeAttribute(k) { delete attrs[k]; },
        addEventListener(type, fn, capture) { listeners[type] = { fn, capture }; },
        focus() { this.focused++; doc.activeElement = this; },
    };
}
const doc = { activeElement: null };

function setup(opts) {
    opts = opts || {};
    const buttons = rte.COMMANDS.map((c) => {
        const b = fakeNode();
        b.setAttribute("data-rte", c.name);
        return b;
    });
    const parts = { toolbar: fakeNode(), content: fakeNode(), errorEl: fakeNode(), buttons };
    const form = fakeNode();
    const textarea = fakeNode();
    textarea.hidden = true; // buildEditor hides it
    textarea.value = opts.value === undefined ? "Hello" : opts.value;
    textarea.form = form;
    textarea.isConnected = true;
    if (opts.required) {
        textarea.setAttribute("required", "");
    }
    const editor = stubEditor(opts);
    const dialogs = [];
    const deps = {
        doc,
        origin: "http://shop.test",
        hasContent: (h) => h.replace(/<[^>]*>/g, "").trim() !== "",
        openDialog: (html, check) => {
            const d = { html, check };
            dialogs.push(d);
            return Promise.resolve(opts.dialogAnswer ? opts.dialogAnswer(d) : { choice: "cancel" });
        },
        pickImage: opts.pickImage,
    };
    const handle = rte.wire(parts, textarea, editor, deps);
    const button = (name) => buttons[rte.COMMANDS.findIndex((c) => c.name === name)];
    return { handle, parts, textarea, editor, form, dialogs, button };
}

test("wire loads the textarea and syncs only after a change", () => {
    const s = setup({ required: true });
    assert.deepEqual(s.editor.calls[0], ["setHTML", "Hello"]);
    assert.equal(s.textarea.hasAttribute("required"), false);
    assert.equal(s.textarea.value, "Hello", "untouched content is saved as it was");
    s.form.listeners.submit.fn({ preventDefault() { throw new Error("blocked"); }, stopImmediatePropagation() {} });
    assert.equal(s.textarea.value, "Hello");
    assert.equal(s.form.listeners.submit.capture, true);
    s.editor.html = "<p>Changed</p>";
    s.editor.handlers.input();
    assert.equal(s.textarea.value, "<p>Changed</p>");
    s.editor.html = "<p>Later</p>";
    s.form.listeners.submit.fn({ preventDefault() {}, stopImmediatePropagation() {} });
    assert.equal(s.textarea.value, "<p>Later</p>");
    assert.equal(s.parts.content.hasAttribute("aria-invalid"), false);
});

test("a required empty body stops the save with a message", () => {
    const s = setup({ required: true, value: "" });
    s.editor.html = "<p><br></p>";
    s.editor.handlers.input();
    let prevented = 0;
    let stopped = 0;
    s.form.listeners.submit.fn({ preventDefault() { prevented++; }, stopImmediatePropagation() { stopped++; } });
    assert.equal(prevented, 1);
    assert.equal(stopped, 1);
    assert.equal(s.parts.errorEl.textContent, "Add some text before saving.");
    assert.equal(s.parts.errorEl.hidden, false);
    assert.equal(s.parts.content.getAttribute("aria-invalid"), "true");
    assert.equal(s.parts.content.focused, 1);
    const optional = setup({ value: "" });
    optional.form.listeners.submit.fn({ preventDefault() { throw new Error("optional body blocked"); } });
});

test("a replaced field does not block the form", () => {
    const s = setup({ required: true, value: "" });
    s.textarea.isConnected = false;
    s.form.listeners.submit.fn({ preventDefault() { throw new Error("blocked"); } });
});

test("buttons run their commands and show pressed states", () => {
    const s = setup({ path: "BLOCKQUOTE>UL>LI>B", formats: { B: true } });
    assert.equal(s.button("bold").getAttribute("aria-pressed"), "true");
    assert.equal(s.button("italic").getAttribute("aria-pressed"), "false");
    assert.equal(s.button("ul").getAttribute("aria-pressed"), "true");
    assert.equal(s.button("quote").getAttribute("aria-pressed"), "true");
    assert.equal(s.button("ol").getAttribute("aria-pressed"), "false");
    assert.equal(s.button("paragraph").getAttribute("aria-pressed"), "false");
    assert.equal(s.button("link").getAttribute("aria-pressed"), "false");
    s.editor.formats.A = true;
    s.editor.handlers.pathChange();
    assert.equal(s.button("link").getAttribute("aria-pressed"), "true", "pathChange refreshes the states");
    assert.equal(typeof s.editor.handlers.select, "function");
    const runs = { bold: "removeBold", italic: "italic", ul: "removeList", ol: "makeOrderedList", quote: "decreaseQuoteLevel", clear: "removeAllFormatting", undo: "undo", redo: "redo" };
    for (const [name, method] of Object.entries(runs)) {
        s.editor.calls.length = 0;
        s.handle.run(name);
        assert.equal(s.editor.calls[0][0], method, name);
        assert.ok(s.editor.calls.some((c) => c[0] === "focus"), name);
    }
    assert.notEqual(s.textarea.value, "Hello", "a command marks the body changed");
    const plain = setup({ path: "P" });
    for (const [name, method] of Object.entries({ bold: "bold", italic: "italic", ul: "makeUnorderedList", quote: "increaseQuoteLevel" })) {
        plain.editor.calls.length = 0;
        plain.handle.run(name);
        assert.equal(plain.editor.calls[0][0], method, name);
    }
    plain.editor.formats.I = true;
    plain.editor.calls.length = 0;
    plain.handle.run("italic");
    assert.equal(plain.editor.calls[0][0], "removeItalic");
    plain.editor.path = "OL>LI";
    plain.handle.run("ol");
    assert.ok(plain.editor.calls.some((c) => c[0] === "removeList"));
    assert.equal(plain.handle.run("nope"), null);
});

test("block buttons change the selected blocks", () => {
    const s = setup({ path: "H2>B" });
    assert.equal(s.button("h2").getAttribute("aria-pressed"), "true");
    assert.equal(s.button("h3").getAttribute("aria-pressed"), "false");
    s.handle.run("h3");
    const modify = s.editor.calls.find((c) => c[0] === "modifyBlocks")[1];
    const made = [];
    const kids = (n) => n.children;
    const node = (name, children) => ({ nodeType: 1, nodeName: name, children: children || [], get firstChild() { return this.children[0] || null; } });
    const frag = {
        childNodes: [node("P", ["a"]), node("UL", ["li"]), { nodeType: 3, nodeName: "#text" }, node("H2", ["b", "c"])],
        ownerDocument: { createElement: (t) => { const e = node(t); e.appendChild = function (c) { this.children.push(c); }; made.push(e); return e; } },
        replaceChild(n, old) { this.childNodes[this.childNodes.indexOf(old)] = n; },
    };
    for (const n of frag.childNodes) {
        if (n.children) {
            const orig = n.children;
            Object.defineProperty(n, "firstChild", { get() { return orig[0] || null; } });
            n.removeFirst = () => orig.shift();
        }
    }
    // appendChild moves the child: drop it from the old parent.
    frag.ownerDocument.createElement = (t) => {
        const e = node(t);
        e.appendChild = function (c) {
            for (const n of frag.childNodes) {
                if (n.children && n.children[0] === c && n !== e) {
                    n.children.shift();
                }
            }
            this.children.push(c);
        };
        made.push(e);
        return e;
    };
    assert.equal(modify(frag), frag);
    assert.deepEqual(frag.childNodes.map((n) => n.nodeName), ["H3", "UL", "#text", "H3"]);
    assert.deepEqual(kids(frag.childNodes[0]), ["a"]);
    assert.deepEqual(kids(frag.childNodes[3]), ["b", "c"]);
    assert.deepEqual(kids(frag.childNodes[1]), ["li"]);

    for (const [name, tag] of [["h2", "H2"], ["paragraph", "P"]]) {
        s.editor.calls.length = 0;
        s.handle.run(name);
        const fn = s.editor.calls.find((c) => c[0] === "modifyBlocks")[1];
        const one = { childNodes: [node("H3")], ownerDocument: { createElement: (t) => node(t) }, replaceChild(n) { this.childNodes = [n]; } };
        fn(one);
        assert.equal(one.childNodes[0].nodeName, tag, name);
    }
});

test("a block command drops the empty block Squire leaves behind", () => {
    const br = { nodeName: "BR" };
    const block = (name, kids) => ({ nodeName: name, childNodes: kids, firstChild: kids[0] || null, contains: (n) => n === "caret-in-" + name });
    const fakeRoot = (kids) => ({
        childNodes: kids.slice(),
        get lastChild() { return this.childNodes[this.childNodes.length - 1] || null; },
        removeChild(n) { this.childNodes.splice(this.childNodes.indexOf(n), 1); },
    });
    const run = (rootNode, after, range) => {
        const s = setup({ root: rootNode, range: range || { startContainer: "elsewhere" } });
        s.editor.removeAllFormatting = () => { rootNode.childNodes = after; };
        s.handle.run("clear");
        return rootNode.childNodes.map((n) => n.nodeName + n.childNodes.length);
    };
    const ul = block("UL", [{ nodeName: "LI" }]);
    assert.deepEqual(run(fakeRoot([block("P", [])]), [ul, block("DIV", [br])]), ["UL1"], "the new empty div goes");
    const own = block("DIV", [br]);
    assert.deepEqual(run(fakeRoot([ul, own]), [ul, own]), ["UL1", "DIV1"], "an empty line that was there stays");
    assert.deepEqual(run(fakeRoot([]), [ul, block("DIV", [{ nodeName: "#text" }])]), ["UL1", "DIV1"], "a div with text stays");
    assert.deepEqual(run(fakeRoot([]), [ul, block("DIV", [br, br])]), ["UL1", "DIV2"]);
    assert.deepEqual(run(fakeRoot([]), [ul, block("P", [br])]), ["UL1", "P1"], "only Squire's DIV");
    assert.deepEqual(run(fakeRoot([]), [ul, block("DIV", [br])], { startContainer: "caret-in-DIV" }), ["UL1", "DIV1"], "not where the caret is");
    assert.deepEqual(run(fakeRoot([]), [], null), []);
    const noRange = setup({ root: fakeRoot([]) });
    noRange.editor.getSelection = () => null;
    const r = noRange.editor.getRoot();
    noRange.editor.removeAllFormatting = () => { r.childNodes = [block("DIV", [br])]; };
    noRange.handle.run("clear");
    assert.equal(r.childNodes.length, 0, "no selection: still removed");
});

test("HTML view shows the source, disables formatting and reloads on return", () => {
    const s = setup();
    s.handle.run("html");
    assert.equal(s.handle.isSource(), true);
    assert.equal(s.textarea.hidden, false);
    assert.equal(s.parts.content.hidden, true);
    assert.equal(s.textarea.value, "Hello", "unchanged content is shown as stored");
    assert.equal(s.button("html").getAttribute("aria-pressed"), "true");
    assert.equal(s.button("bold").disabled, true);
    assert.equal(s.button("html").disabled, false);
    assert.equal(s.handle.run("bold"), null);
    assert.ok(!s.editor.calls.some((c) => c[0] === "bold"));
    s.editor.html = "<p>typed</p>";
    s.editor.handlers.input();
    assert.equal(s.textarea.value, "Hello", "the editor does not overwrite the source being typed");
    s.textarea.value = "<h2>Source</h2>";
    s.handle.setSource(true);
    s.handle.run("html");
    assert.equal(s.handle.isSource(), false);
    assert.deepEqual(s.editor.calls.filter((c) => c[0] === "setHTML").at(-1), ["setHTML", "<h2>Source</h2>"]);
    assert.equal(s.textarea.value, "<p><h2>Source</h2></p>");
    assert.equal(s.textarea.hidden, true);
    assert.equal(s.button("bold").disabled, false);
    s.handle.setSource(false);

    const changed = setup();
    changed.editor.html = "<p>new</p>";
    changed.editor.handlers.input();
    changed.editor.html = "<p>newer</p>"; // a change without an input event
    changed.handle.setSource(true);
    assert.equal(changed.textarea.value, "<p>newer</p>");

    const bold = setup({ formats: { B: true } });
    assert.equal(bold.button("bold").getAttribute("aria-pressed"), "true");
    bold.handle.setSource(true);
    assert.equal(bold.button("bold").getAttribute("aria-pressed"), "false", "no pressed state while the source is shown");
});

test("the link dialog checks the address and applies or removes the link", async () => {
    const link = { nodeName: "A", getAttribute: (k) => ({ href: "https://old.test", target: "_blank" })[k], parentNode: null };
    const range = { startContainer: { nodeName: "#text", parentNode: link } };
    const s = setup({
        range,
        root: {},
        dialogAnswer: (d) => {
            assert.equal(d.check({ elements: { url: { value: "javascript:x" } } }), rte.linkURL("javascript:x").error);
            assert.equal(d.check({ elements: { url: { value: "new.test" } } }), "");
            return { choice: "ok", url: "new.test", new_tab: false };
        },
    });
    await s.handle.run("link");
    assert.ok(s.dialogs[0].html.includes('value="https://old.test"'));
    assert.ok(s.dialogs[0].html.includes("checked"));
    assert.deepEqual(s.editor.calls.find((c) => c[0] === "makeLink"), ["makeLink", "https://new.test", {}]);
    assert.ok(s.editor.calls.some((c) => c[0] === "setSelection" && c[1] === range));
    assert.notEqual(s.textarea.value, "Hello");

    const r = setup({ dialogAnswer: () => ({ choice: "remove" }) });
    await r.handle.run("link");
    assert.ok(r.editor.calls.some((c) => c[0] === "removeLink"));
    assert.ok(!r.dialogs[0].html.includes('value="remove"'), "no link → no remove button");

    const c = setup({ dialogAnswer: () => ({ choice: "cancel" }) });
    await c.handle.run("link");
    assert.ok(!c.editor.calls.some((x) => x[0] === "makeLink" || x[0] === "removeLink"));
    assert.equal(c.textarea.value, "Hello");

    const t = setup({ dialogAnswer: () => ({ choice: "ok", url: "/a", new_tab: true }) });
    t.editor.keys["Ctrl-k"](t.editor, { preventDefault() {} });
    await new Promise((res) => setTimeout(res, 0));
    assert.deepEqual(t.editor.calls.find((x) => x[0] === "makeLink"), ["makeLink", "/a", { target: "_blank", rel: "noopener noreferrer" }]);
    assert.equal(typeof t.editor.keys["Meta-k"], "function");
});

test("currentLink stops at the editor root", () => {
    const rootNode = { nodeName: "DIV", parentNode: { nodeName: "A", getAttribute: () => "x" } };
    const ed = stubEditor({ range: { startContainer: { nodeName: "#text", parentNode: rootNode } }, root: rootNode });
    assert.deepEqual(rte.currentLink(ed), { href: "", newTab: false });
    const noRange = stubEditor({ range: null });
    noRange.getSelection = () => null;
    assert.deepEqual(rte.currentLink(noRange), { href: "", newTab: false });
});

test("the image button needs https and alt text", async () => {
    const s = setup({
        pickImage: (done) => done({ url: "http://shop.test/media/a.png", alt_text: "Old alt" }),
        dialogAnswer: (d) => {
            assert.equal(d.check({ elements: { alt: { value: "  " } } }), "Describe the image in a few words.");
            assert.equal(d.check({ elements: { alt: { value: "A cat" } } }), "");
            return { choice: "ok", alt: " A cat " };
        },
    });
    await s.handle.run("image");
    assert.ok(s.dialogs[0].html.includes('src="/media/a.png"'));
    assert.ok(s.dialogs[0].html.includes('value="Old alt"'));
    assert.deepEqual(s.editor.calls.find((c) => c[0] === "insertImage"), ["insertImage", "/media/a.png", { alt: "A cat" }]);
    const sel = s.editor.calls.findIndex((c) => c[0] === "setSelection");
    assert.ok(sel >= 0 && sel < s.editor.calls.findIndex((c) => c[0] === "insertImage"), "the caret is put back before inserting");

    const bad = setup({ pickImage: (done) => done({ url: "http://cdn.test/a.png" }) });
    assert.equal(await bad.handle.run("image"), null);
    assert.equal(bad.dialogs.length, 0);
    assert.match(bad.parts.errorEl.textContent, /not https/);
    assert.equal(bad.parts.errorEl.hidden, false);
    bad.handle.run("bold");
    assert.equal(bad.parts.errorEl.hidden, true, "the next action clears the message");

    const cancel = setup({ pickImage: (done) => done({ url: "https://cdn.test/a.png" }), dialogAnswer: () => ({ choice: "cancel" }) });
    await cancel.handle.run("image");
    assert.ok(!cancel.editor.calls.some((c) => c[0] === "insertImage"));
    assert.ok(cancel.dialogs[0].html.includes('value=""'));

    const none = setup();
    assert.equal(await none.handle.run("image"), null);
});

test("arrow keys move the single tab stop along the toolbar", () => {
    const s = setup();
    const b = s.parts.buttons;
    b[0].tabIndex = 0;
    doc.activeElement = b[0];
    let prevented = 0;
    s.handle.onKeydown({ key: "ArrowLeft", preventDefault() { prevented++; } });
    assert.equal(b[0].tabIndex, -1);
    assert.equal(b[b.length - 1].tabIndex, 0);
    assert.equal(doc.activeElement, b[b.length - 1]);
    s.handle.onKeydown({ key: "a", preventDefault() { prevented++; } });
    assert.equal(prevented, 1);
    doc.activeElement = null;
    s.handle.onKeydown({ key: "ArrowRight", preventDefault() { prevented++; } });
    assert.equal(prevented, 1);
});

test("toolbar clicks run the button, not disabled ones", () => {
    const s = setup();
    const click = s.parts.toolbar.listeners.click.fn;
    const bold = s.button("bold");
    click({ target: { closest: () => bold } });
    assert.ok(s.editor.calls.some((c) => c[0] === "bold"));
    s.editor.calls.length = 0;
    bold.disabled = true;
    click({ target: { closest: () => bold } });
    click({ target: { closest: () => null } });
    click({ target: {} });
    assert.equal(s.editor.calls.length, 0);
});

test("mount needs the engine and mounts once", () => {
    assert.equal(rte.mount(null, { Squire: function () {} }), null);
    const ta = fakeNode();
    assert.equal(rte.mount(ta, { Squire: null }), null);
    ta.setAttribute("data-rich-text", "mounted");
    assert.equal(rte.mount(ta, { Squire: function () {} }), null);
});

// fakeDoc parses only the strings it is given in parsed.
function fakeDoc(parsed) {
    const textOf = (nodes) => nodes.map((n) => (n.nodeType === 3 ? n.nodeValue : textOf(n.childNodes || []))).join("");
    const hasImg = (nodes) => nodes.some((n) => n.localName === "img" || hasImg(n.childNodes || []));
    const body = () => {
        let nodes = [];
        return {
            set innerHTML(v) {
                assert.ok(Object.prototype.hasOwnProperty.call(parsed, v), "unexpected parse of " + JSON.stringify(v));
                nodes = parsed[v];
            },
            get childNodes() { return nodes; },
            get textContent() { return textOf(nodes); },
            querySelector(sel) { assert.equal(sel, "img"); return hasImg(nodes) ? {} : null; },
        };
    };
    return {
        implementation: { createHTMLDocument: () => ({ body: body() }) },
        createElement(tag) {
            assert.equal(tag, "template");
            return { set innerHTML(v) { this.content = { html: v }; } };
        },
        importNode(content, deep) { return { imported: content.html, deep }; },
    };
}

test("cleanHTML parses inertly and trims; hasContent counts text and images", () => {
    const d = fakeDoc({
        " <b>x</b><script>y</script> ": [text(" "), el("b", {}, [text("x")]), el("script", {}, [text("y")]), text(" ")],
        "<b>x</b>": [el("b", {}, [text("x")])],
        "<p> </p>": [el("p", {}, [text(" ")])],
        "<p><img alt=\"a\"></p>": [el("p", {}, [el("img", { alt: "a" }, [])])],
    });
    assert.equal(rte.cleanHTML(" <b>x</b><script>y</script> ", d), "<b>x</b>");
    assert.deepEqual(rte.sanitizeToDOMFragment(" <b>x</b><script>y</script> ", d), { imported: "<b>x</b>", deep: true });
    assert.equal(rte.hasContent("<b>x</b>", d), true);
    assert.equal(rte.hasContent("<p> </p>", d), false);
    assert.equal(rte.hasContent("<p><img alt=\"a\"></p>", d), true, "an image alone is content");
});

test("mount builds the editor once and gives Squire our cleaner", () => {
    const made = [];
    const toolbar = fakeNode();
    toolbar.querySelectorAll = () => rte.COMMANDS.map((c) => { const b = fakeNode(); b.setAttribute("data-rte", c.name); return b; });
    const content = fakeNode();
    const errorEl = fakeNode();
    const d = Object.assign(fakeDoc({ "<i>z</i>": [el("i", {}, [text("z")])] }), {
        location: { origin: "http://shop.test" },
        createElement(tag) {
            if (tag === "template") {
                return { set innerHTML(v) { this.content = { html: v }; } };
            }
            const wrap = { tag, querySelector: (sel) => ({ ".rich-text-toolbar": toolbar, ".rich-text-content": content, ".rich-text-error": errorEl })[sel] };
            made.push(wrap);
            return wrap;
        },
    });
    const label = fakeNode();
    const inserted = [];
    label.parentNode = { insertBefore: (n, ref) => inserted.push([n, ref]) };
    label.nextSibling = "next";
    const ta = fakeNode();
    ta.value = "Body";
    ta.closest = (sel) => (sel === "label" ? label : null);
    let engineArgs = null;
    function Engine(root, opts) { engineArgs = { root, opts }; return stubEditor({}); }
    const handle = rte.mount(ta, { Squire: Engine, document: d });
    assert.ok(handle);
    assert.equal(ta.getAttribute("data-rich-text"), "mounted");
    assert.equal(ta.hidden, true);
    assert.equal(inserted[0][0], made[0]);
    assert.equal(inserted[0][1], "next", "the editor goes right after the label");
    assert.match(label.id, /^rte-label-/);
    assert.ok(made[0].innerHTML.includes('aria-labelledby="' + label.id + '"'));
    assert.equal(engineArgs.root, content);
    assert.equal(engineArgs.opts.blockTag, "P");
    assert.deepEqual(engineArgs.opts.sanitizeToDOMFragment("<i>z</i>"), { imported: "<i>z</i>", deep: true });
    assert.equal(rte.mount(ta, { Squire: Engine, document: d }), null, "a second mount is refused");
});
