"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const link = require("./dist/admin_screen_link.js");

// fakeNav builds the parts of the sidebar DOM screensFromNav reads.
function fakeNav(groups) {
    const links = [];
    for (const g of groups) {
        const group = { label: g.label, querySelector: () => (g.label ? { textContent: g.label } : null) };
        for (const e of g.entries) {
            const item = { style: { display: e.hidden ? "none" : "" }, parentElement: null, getAttribute: () => null };
            links.push({
                getAttribute: (name) => (name === "href" ? e.href : null),
                querySelector: () => ({ textContent: "  " + e.label + "\n" }),
                closest: () => (g.label ? group : null),
                textContent: e.label,
                style: { display: "" },
                parentElement: item
            });
        }
    }
    return { querySelectorAll: () => links };
}

// screensFromIndex reads the real sidebar labels from index.html.
function screensFromIndex() {
    const html = fs.readFileSync(path.join(__dirname, "dist", "index.html"), "utf8");
    const out = {};
    const sections = html.split('<section class="nav-group"');
    for (const part of sections) {
        const g = /class="nav-group-label">([^<]+)</.exec(part);
        const re = /<a href="(\/admin[^"]*)" data-link>[\s\S]*?<span class="nav-label">([^<]+)<\/span>/g;
        let m;
        while ((m = re.exec(part))) {
            const label = m[2].replace(/&amp;/g, "&");
            out[m[1]] = { label: g ? g[1] + " → " + label : label, hidden: false };
        }
    }
    return out;
}

test("screensFromNav uses group and entry labels and marks hidden entries", () => {
    const nav = fakeNav([
        { label: "", entries: [{ href: "/admin/dashboard", label: "Dashboard" }] },
        { label: "Catalog", entries: [{ href: "/admin/catalog/attributes", label: "Attributes" }] },
        { label: "Sales", entries: [{ href: "/admin/sales/assignments", label: "Assignments", hidden: true }] }
    ]);
    assert.deepEqual(link.screensFromNav(nav), {
        "/admin/dashboard": { label: "Dashboard", hidden: false },
        "/admin/catalog/attributes": { label: "Catalog → Attributes", hidden: false },
        "/admin/sales/assignments": { label: "Sales → Assignments", hidden: true }
    });
});

test("html links with the sidebar label from index.html", () => {
    const screens = screensFromIndex();
    assert.equal(link.html("/admin/catalog/attributes", { screens }),
        '<a href="/admin/catalog/attributes" data-link>Catalog → Attributes</a>');
    assert.equal(link.html("/admin/settings", { screens, suffix: " → Email", fragment: "settings-email" }),
        '<a href="/admin/settings#settings-email" data-link>Settings → General → Email</a>');
    assert.equal(link.html("/admin/content/email-templates", { screens, subpath: "/back_in_stock" }),
        '<a href="/admin/content/email-templates/back_in_stock" data-link>Content → Email Templates</a>');
});

test("every screen with a permission rule is in the sidebar", () => {
    const screens = screensFromIndex();
    for (const p of Object.keys(link.PERMISSIONS)) {
        assert.ok(screens[p], p + " is not a sidebar entry");
    }
});

test("html is plain text without the permission or when the sidebar hides the screen", () => {
    const screens = screensFromIndex();
    const can = (perm) => perm !== "categories.read";
    assert.equal(link.html("/admin/catalog/attributes", { screens, can }), "Catalog → Attributes");
    assert.match(link.html("/admin/settings/tax", { screens, can }), /^<a href="\/admin\/settings\/tax"/);
    const hidden = Object.assign({}, screens, { "/admin/sales/assignments": { label: "Sales → Assignments", hidden: true } });
    assert.equal(link.html("/admin/sales/assignments", { screens: hidden }), "Sales → Assignments");
    const amp = { "/admin/settings/users": { label: "Settings → Users & Roles", hidden: true } };
    assert.equal(link.html("/admin/settings/users", { screens: amp }), "Settings → Users &amp; Roles");
});

test("html throws for a path the sidebar does not have", () => {
    assert.throws(() => link.html("/admin/settings/old-screen", { screens: screensFromIndex() }), /no sidebar entry for \/admin\/settings\/old-screen/);
});

test("scrollToHash scrolls once the target appears and can be cancelled", async () => {
    let el = null;
    let scrolled = 0;
    const doc = { getElementById: (id) => (id === "settings-email" ? el : null) };
    link.scrollToHash(doc, "#settings-email", { delay: 1, tries: 20 });
    el = { scrollIntoView: () => { scrolled++; } };
    await new Promise((r) => setTimeout(r, 20));
    assert.equal(scrolled, 1);

    el = null;
    const cancel = link.scrollToHash(doc, "#settings-email", { delay: 1, tries: 20 });
    cancel();
    el = { scrollIntoView: () => { scrolled++; } };
    await new Promise((r) => setTimeout(r, 20));
    assert.equal(scrolled, 1, "cancelled scroll does not run");
});
