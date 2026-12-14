const { test } = require("node:test");
const assert = require("node:assert/strict");
const ui = require("./dist/checkout_methods_admin_ui.js");

const flatRate = (over) => Object.assign({
    code: "flat_rate", kind: "shipping", registered: true, title_default: "Flat rate",
    schema: { fields: [
        { key: "amount", label: "Amount", type: "money", scope: "store", secret: false },
        { key: "note", label: "Note", type: "text", scope: "global", secret: false },
        { key: "api_key", label: "API key", type: "string", scope: "global", secret: true }
    ] },
    global: { revision: 3, title: null, enabled: true, sort_order: null, allowed_countries: null, min_order_total: null, max_order_total: null, fields: { note: "hi" } },
    store: null,
    effective: { enabled: true, title: "Flat rate", sort_order: 20, allowed_countries: [], min_order_total: null, max_order_total: null, fields: { amount: 500, note: "hi" } },
    secrets: { api_key: { env_var: "SHIP_KEY", set: false } }
}, over || {});

test("parseMoneyInput accepts comma and dot, rejects the rest", () => {
    assert.equal(ui.parseMoneyInput("7,00"), 700);
    assert.equal(ui.parseMoneyInput("7.5"), 750);
    assert.equal(ui.parseMoneyInput("7"), 700);
    assert.equal(ui.parseMoneyInput("-1"), null);
    assert.equal(ui.parseMoneyInput("7,001"), null);
    assert.equal(ui.parseMoneyInput("abc"), null);
});

test("parseCountries validates codes and the sell-to list", () => {
    assert.deepEqual(ui.parseCountries("pl, de uk", ["PL", "DE", "GB"]).codes, ["PL", "DE", "GB"]);
    assert.deepEqual(ui.parseCountries("", ["PL"]).codes, []);
    assert.match(ui.parseCountries("XYZ").error, /Invalid country code/);
    assert.deepEqual(ui.parseCountries("FR, pl", ["PL"]).outside, ["FR"]);
    assert.equal(ui.parseCountries("FR", ["PL"]).error, "", "outside the zones is a warning, not an error");
});

test("table shows switch state, not-installed badge and edit only for installed methods", () => {
    const off = flatRate({ effective: Object.assign({}, flatRate().effective, { enabled: false }) });
    const html = ui.methodsTableHTML([flatRate(), off, { code: "old", registered: false, effective: { enabled: true, sort_order: 0 } }], {});
    assert.equal((html.match(/data-method-switch="flat_rate"[^>]*checked/g) || []).length, 1);
    assert.match(html, /data-method-switch="old"[^>]*disabled/);
    assert.match(html, /not installed/);
    assert.doesNotMatch(html, /data-method-edit="old"/);
    assert.match(html, /data-method-edit="flat_rate"/);
    assert.match(ui.methodsTableHTML([], { emptyText: "No shipping methods." }), /No shipping methods\./);
});

test("store scope renders Use default, read-only global field and no secret input", () => {
    const html = ui.methodEditFormHTML(flatRate(), { storeID: "s1", currency: "PLN" });
    assert.match(html, /data-method-inherit="amount"[^>]*checked/);
    assert.match(html, /data-method-inherit="title"[^>]*checked/);
    assert.match(html, /name="note"[^>]*disabled/);
    assert.match(html, /Set in default scope/);
    assert.doesNotMatch(html, /data-method-inherit="note"/);
    assert.match(html, /Minimum order total \(PLN\)/);
    assert.match(html, /Set in environment: no \(<code>SHIP_KEY<\/code>\)/);
    assert.doesNotMatch(html, /name="api_key"/);
});

test("default scope hides min/max and disables per-store amounts", () => {
    const html = ui.methodEditFormHTML(flatRate(), {});
    assert.doesNotMatch(html, /Minimum order total/);
    assert.doesNotMatch(html, /Use default/);
    assert.match(html, /name="amount"[^>]*disabled/);
    assert.match(html, /Select a store in the header switcher/);
    assert.match(html, /<textarea[^>]*name="note"/);
});

test("store payload: unchecked Use default sends a parsed amount, checked sends inherit", () => {
    const m = flatRate({ store: { revision: 9, fields: { amount: 900 }, title: "Kurier", enabled: null, sort_order: null, allowed_countries: null, min_order_total: null, max_order_total: null } });
    const opts = { storeID: "s1", currency: "PLN", sellTo: ["PL"] };
    const res = ui.buildUpdatePayload(m, {
        values: { amount: "7,00", title: "Kurier", min_order_total: "10", allowed_countries: "pl" },
        inherit: { amount: false, title: true, min_order_total: false, allowed_countries: false, sort_order: true, max_order_total: true }
    }, opts);
    assert.deepEqual(res.errors, []);
    assert.equal(res.payload.revision, 9);
    assert.deepEqual(res.payload.values, { amount: 700, min_order_total: 1000, allowed_countries: ["PL"] });
    assert.deepEqual(res.payload.inherit, ["title"]);
});

test("payload never contains secret or read-only keys", () => {
    const res = ui.buildUpdatePayload(flatRate(), {
        values: { api_key: "leak", note: "changed", amount: "1", title: "T" }, inherit: {}
    }, {});
    assert.deepEqual(res.payload.values, { title: "T", note: "changed" });
    assert.equal(res.payload.revision, 3);
    assert.ok(!JSON.stringify(res.payload).includes("api_key"));
    assert.ok(!JSON.stringify(res.payload).includes("amount"));
});

test("invalid input is reported and nothing is built", () => {
    const opts = { storeID: "s1", sellTo: ["PL"] };
    const bad = ui.buildUpdatePayload(flatRate(), { values: { amount: "x", allowed_countries: "FR" }, inherit: { amount: false, allowed_countries: false } }, opts);
    assert.equal(bad.payload, null);
    assert.equal(bad.errors.length, 1);
    assert.match(ui.buildUpdatePayload(flatRate(), { values: { allowed_countries: "FR" }, inherit: { allowed_countries: false } }, opts).warnings[0], /FR is not in your shipping zones/);
    const swap = ui.buildUpdatePayload(flatRate(), { values: { min_order_total: "20", max_order_total: "10" }, inherit: { min_order_total: false, max_order_total: false } }, opts);
    assert.match(swap.errors[0].message, /cannot exceed/);
    const same = ui.buildUpdatePayload(flatRate(), { values: {}, inherit: {} }, {});
    assert.equal(same.nothing, true);
});

test("switch payload targets the active scope revision", () => {
    assert.deepEqual(ui.switchPayload(flatRate(), false, ""), { revision: 3, values: { enabled: false } });
    assert.deepEqual(ui.switchPayload(flatRate(), true, "s1"), { revision: 0, values: { enabled: true } });
});

test("a stale save explains the reload", () => {
    assert.match(ui.saveErrorMessage({ error: { code: "precondition_failed", message: "x" } }), /changed elsewhere/);
    assert.equal(ui.saveErrorMessage({ error: { code: "validation", message: "bad" } }), "bad");
});

test("money follows the system-wide hundredths convention; exponent is an explicit override", () => {
    assert.equal(ui.exponentFor, undefined, "browser currency data must not decide the exponent");
    const m = flatRate();
    const store = { storeID: "s1" };
    // The currency code alone never changes the exponent, so it cannot disagree with the server.
    for (const currency of ["JPY", "ISK", "HUF", "KWD", "PLN"]) {
        const res = ui.buildUpdatePayload(m, { values: { amount: "7,5" }, inherit: { amount: false } }, Object.assign({ currency }, store));
        assert.equal(res.payload.values.amount, 750, currency);
    }
    assert.equal(ui.parseMoneyInput("700", 0), 700);
    assert.equal(ui.parseMoneyInput("7,5", 0), null);
    assert.equal(ui.parseMoneyInput("7,123", 3), 7123);
    assert.equal(ui.parseMoneyInput("7,1234", 3), null);
    assert.equal(ui.formatMoneyInput(700, 0), "700");
    assert.equal(ui.formatMoneyInput(7123, 3), "7.123");
    const kwd = ui.buildUpdatePayload(m, { values: { amount: "7,5" }, inherit: { amount: false } }, { storeID: "s1", exponent: 3 });
    assert.equal(kwd.payload.values.amount, 7500);
    const isk = ui.buildUpdatePayload(m, { values: { amount: "700" }, inherit: { amount: false } }, { storeID: "s1", exponent: 0 });
    assert.equal(isk.payload.values.amount, 700);
});

test("money near the safe-integer boundary is rejected, not rounded", () => {
    assert.equal(ui.parseMoneyInput("90071992547409,91"), 9007199254740991);
    assert.equal(ui.parseMoneyInput("90071992547409,93"), null);
    assert.equal(ui.parseMoneyInput("99999999999999999999"), null);
});

test("enabled has Use default at store scope and rows show the override badge", () => {
    const withOverride = flatRate({ store: { revision: 4, enabled: false, fields: {} } });
    const html = ui.methodEditFormHTML(withOverride, { storeID: "s1", currency: "PLN" });
    assert.match(html, /data-method-inherit="enabled"[^>]*aria-label="Use default for Enabled"(?![^>]*checked)/);
    const back = ui.buildUpdatePayload(withOverride, { values: {}, inherit: { enabled: true } }, { storeID: "s1" });
    assert.deepEqual(back.payload, { revision: 4, inherit: ["enabled"] });
    assert.match(ui.methodsTableHTML([withOverride], { storeID: "s1" }), /store override/);
    assert.doesNotMatch(ui.methodsTableHTML([flatRate()], { storeID: "s1" }), /store override/);
});

test("a stale default-scope amount can only be removed", () => {
    const stale = flatRate({ global: { revision: 3, enabled: null, fields: { amount: 900, note: "hi" } } });
    const html = ui.methodEditFormHTML(stale, {});
    assert.match(html, /name="amount"[^>]*disabled/);
    assert.match(html, /aria-label="Remove stored default for Amount"/);
    const res = ui.buildUpdatePayload(stale, { values: { amount: "1" }, inherit: { amount: true } }, {});
    assert.deepEqual(res.payload, { revision: 3, inherit: ["amount"] });
    assert.equal(ui.buildUpdatePayload(stale, { values: { amount: "1" }, inherit: {} }, {}).nothing, true);
});

test("sort order and integers are range checked", () => {
    const m = flatRate({ schema: { fields: [{ key: "per", label: "Per", type: "int", scope: "global" }] }, effective: { enabled: true, title: "x", sort_order: 1, allowed_countries: [], fields: {} } });
    assert.match(ui.buildUpdatePayload(m, { values: { sort_order: "2147483648" } }, {}).errors[0].message, /up to 2147483647/);
    assert.match(ui.buildUpdatePayload(m, { values: { per: "9007199254740993" } }, {}).errors[0].message, /whole number/);
    assert.equal(ui.buildUpdatePayload(m, { values: { sort_order: "-5" } }, {}).payload.values.sort_order, -5);
});

test("each Use default checkbox names its field", () => {
    const html = ui.methodEditFormHTML(flatRate(), { storeID: "s1", currency: "PLN" });
    assert.match(html, /aria-label="Use default for Amount"/);
    assert.match(html, /aria-label="Use default for Title"/);
});

// ---- controller ----

function harness(responses, scope) {
    const log = { puts: [], messages: [], tables: [], editors: [], busy: [], loadErrors: [] };
    const queue = Object.assign({ list: [], zones: [], put: [] }, responses);
    const api = (url, options) => {
        if (options && options.method === "PUT") {
            log.puts.push({ url, body: JSON.parse(options.body) });
            const next = queue.put.shift();
            return next instanceof Error ? Promise.reject(next) : Promise.resolve(next);
        }
        const bucket = url.indexOf("/shipping/zones") >= 0 ? queue.zones : queue.list;
        const next = bucket.length > 1 ? bucket.shift() : bucket[0];
        return next instanceof Error ? Promise.reject(next) : Promise.resolve(next);
    };
    const ctrl = ui.createController({
        api, kind: (scope && scope.kind) || "shipping", scope: scope || { storeID: "s1", currency: "PLN" }, emptyText: "No shipping methods.",
        zonesURL: scope && scope.kind === "payment" ? "" : "/admin/shipping/zones", zoneHint: "ZONE HINT",
        view: {
            renderTable: (h) => log.tables.push(h),
            renderEditor: (h) => log.editors.push(h),
            setMessage: (t, e) => log.messages.push([t, e]),
            setBusy: (b) => log.busy.push(b),
            showLoadError: (t) => log.loadErrors.push(t)
        }
    });
    return { ctrl, log };
}
const listOf = (...methods) => ({ data: { methods } });
const zonesOf = (...countries) => ({ data: { zones: [{ active: true, countries }] } });
const lastMessage = (log) => log.messages[log.messages.length - 1];

test("controller: load paints the table; unreadable zones skip country validation with a hint", async () => {
    const h = harness({ list: [listOf(flatRate())], zones: [{ error: { code: "forbidden" } }] });
    await h.ctrl.load();
    assert.match(h.log.tables[0], /data-method-switch="flat_rate"/);
    h.ctrl.edit("flat_rate");
    assert.match(h.log.editors[h.log.editors.length - 1], /ZONE HINT/);
    const res = await h.ctrl.save("flat_rate", { values: { allowed_countries: "FR" }, inherit: { allowed_countries: false } });
    assert.equal(res, undefined);
    assert.deepEqual(h.log.puts[0].body.values.allowed_countries, ["FR"]);
});

test("controller: a forbidden or failed list shows one visible error", async () => {
    const forbidden = harness({ list: [{ error: { code: "forbidden" } }] });
    await forbidden.ctrl.load();
    assert.match(forbidden.log.loadErrors[0], /does not have access/);
    const broken = harness({ list: [new TypeError("network down")] });
    await broken.ctrl.load();
    assert.match(broken.log.loadErrors[0], /Could not reach the server|Failed to load methods/);
    assert.doesNotMatch(broken.log.loadErrors[0], /network down/);
});

test("controller: switch saves at the scope revision, reloads and reports success", async () => {
    const h = harness({ list: [listOf(flatRate())], zones: [zonesOf("PL")], put: [{ data: { revision: 5 } }] });
    await h.ctrl.load();
    await h.ctrl.toggle("flat_rate", false);
    assert.deepEqual(h.log.puts[0].body, { revision: 0, values: { enabled: false } });
    assert.match(h.log.puts[0].url, /checkout-methods\/shipping\/flat_rate\?store_id=s1/);
    assert.deepEqual(lastMessage(h.log), ["Saved.", false]);
    assert.deepEqual(h.log.busy.filter((b) => b === true).length, 1);
});

test("controller: switches are locked while the editor is open", async () => {
    const h = harness({ list: [listOf(flatRate())], zones: [zonesOf("PL")] });
    await h.ctrl.load();
    h.ctrl.edit("flat_rate");
    assert.match(h.log.tables[h.log.tables.length - 1], /data-method-switch="flat_rate"[^>]*disabled/);
    await h.ctrl.toggle("flat_rate", false);
    assert.equal(h.log.puts.length, 0);
});

test("controller: 422 and network errors keep the editor open and the input intact", async () => {
    const h = harness({
        list: [listOf(flatRate())], zones: [zonesOf("PL")],
        put: [{ error: { code: "validation", message: "amount is too large" } }, new TypeError("Failed to fetch")]
    });
    await h.ctrl.load();
    h.ctrl.edit("flat_rate");
    const editorsBefore = h.log.editors.length;
    await h.ctrl.save("flat_rate", { values: { amount: "7" }, inherit: { amount: false } });
    assert.deepEqual(lastMessage(h.log), ["amount is too large", true]);
    assert.equal(h.log.editors.length, editorsBefore, "editor must not be re-rendered or closed");
    await h.ctrl.save("flat_rate", { values: { amount: "7" }, inherit: { amount: false } });
    assert.deepEqual(lastMessage(h.log), ["Could not reach the server. Check your connection and try again.", true]);
    assert.equal(h.log.editors.length, editorsBefore);
    assert.equal(h.log.busy[h.log.busy.length - 1], false);
});

test("controller: 412 reloads, closes the editor and explains", async () => {
    const h = harness({
        list: [listOf(flatRate())], zones: [zonesOf("PL")],
        put: [{ error: { code: "precondition_failed", message: "changed" } }]
    });
    await h.ctrl.load();
    h.ctrl.edit("flat_rate");
    await h.ctrl.save("flat_rate", { values: { title: "New" }, inherit: {} });
    assert.equal(h.log.editors[h.log.editors.length - 1], null);
    assert.match(lastMessage(h.log)[0], /changed elsewhere/);
    assert.equal(lastMessage(h.log)[1], true);
});

test("controller: a second submit while saving is ignored", async () => {
    let release;
    const pending = new Promise((resolve) => { release = resolve; });
    const slow = ui.createController({
        api: (url, o) => (o && o.method === "PUT" ? pending : Promise.resolve(url.indexOf("zones") >= 0 ? zonesOf("PL") : listOf(flatRate()))),
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID: "s1", currency: "PLN" }, emptyText: "x",
        view: { renderTable() {}, renderEditor() {}, setMessage() {}, setBusy() {}, showLoadError() {} }
    });
    await slow.load();
    const first = slow.save("flat_rate", { values: { title: "A" }, inherit: { title: false } });
    const second = await slow.save("flat_rate", { values: { title: "B" }, inherit: { title: false } });
    assert.deepEqual(second, { ignored: true });
    release({ data: { revision: 1 } });
    await first;
});

test("controller: invalid input and no-ops do not call the API", async () => {
    const h = harness({ list: [listOf(flatRate())], zones: [zonesOf("PL")] });
    await h.ctrl.load();
    h.ctrl.edit("flat_rate");
    await h.ctrl.save("flat_rate", { values: { amount: "abc" }, inherit: { amount: false } });
    assert.match(lastMessage(h.log)[0], /must be an amount/);
    await h.ctrl.save("flat_rate", { values: {}, inherit: {} });
    assert.equal(lastMessage(h.log)[0], "Nothing to change.");
    assert.equal(h.log.puts.length, 0);
});

test("controller: a newer load wins over a slow older one and messages are cleared", async () => {
    let resolveSlow;
    const slowList = new Promise((r) => { resolveSlow = r; });
    const calls = [];
    const painted = [];
    const c = ui.createController({
        api: (url) => {
            calls.push(url);
            if (url.indexOf("zones") >= 0) { return Promise.resolve(zonesOf("PL")); }
            return calls.filter((u) => u.indexOf("checkout-methods") >= 0).length === 1 ? slowList : Promise.resolve(listOf(flatRate({ code: "second" })));
        },
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID: "s1" }, emptyText: "x",
        view: { renderTable: (h) => painted.push(h), renderEditor() {}, setMessage: (t) => painted.push("msg:" + t), setBusy() {}, showLoadError() {} }
    });
    const first = c.load();
    const second = c.load();
    await second;
    resolveSlow(listOf(flatRate({ code: "first" })));
    await first;
    const tables = painted.filter((p) => p.indexOf("<table") >= 0);
    assert.equal(tables.length, 1);
    assert.match(tables[0], /data-method-switch="second"/);
    assert.ok(painted.includes("msg:"), "a new load clears the message area");
});

test("store override badge covers any overridden setting, not only enabled", () => {
    const base = { revision: 1, enabled: null, title: null, sort_order: null, allowed_countries: null, min_order_total: null, max_order_total: null, fields: {} };
    const badge = /store override/;
    assert.match(ui.methodsTableHTML([flatRate({ store: Object.assign({}, base, { title: "Kurier" }) })], { storeID: "s1" }), badge);
    assert.match(ui.methodsTableHTML([flatRate({ store: Object.assign({}, base, { min_order_total: 1000 }) })], { storeID: "s1" }), badge);
    assert.match(ui.methodsTableHTML([flatRate({ store: Object.assign({}, base, { fields: { amount: 900 } }) })], { storeID: "s1" }), badge);
    assert.doesNotMatch(ui.methodsTableHTML([flatRate({ store: base })], { storeID: "s1" }), badge);
    assert.doesNotMatch(ui.methodsTableHTML([flatRate({ store: Object.assign({}, base, { title: "x" }) })], {}), badge);
});

test("a select without a value renders an empty option and an untouched form sends nothing", () => {
    const m = flatRate({
        schema: { fields: [{ key: "carrier", label: "Carrier", type: "select", scope: "global", options: ["dhl", "ups"] }] },
        global: { revision: 2, fields: {} }, effective: { enabled: true, title: "x", sort_order: 1, allowed_countries: [], fields: {} }
    });
    const html = ui.methodEditFormHTML(m, {});
    assert.match(html, /<option value="" selected>—<\/option>/);
    assert.equal(ui.buildUpdatePayload(m, { values: { carrier: "" }, inherit: {} }, {}).nothing, true);
    assert.equal(ui.buildUpdatePayload(m, { values: { carrier: "ups" }, inherit: {} }, {}).payload.values.carrier, "ups");
    const withValue = flatRate({ schema: m.schema, global: { revision: 2, fields: { carrier: "dhl" } }, effective: Object.assign({}, m.effective, { fields: { carrier: "dhl" } }) });
    assert.doesNotMatch(ui.methodEditFormHTML(withValue, {}), /<option value="" selected>/);
});

test("Use default checkboxes carry the lock marker, Remove stored amount does not", () => {
    const html = ui.methodEditFormHTML(flatRate(), { storeID: "s1" });
    assert.match(html, /data-method-inherit="title" data-method-lock/);
    const stale = ui.methodEditFormHTML(flatRate({ global: { revision: 3, fields: { amount: 900 } } }), {});
    assert.match(stale, /data-method-inherit="amount" aria-label="Remove stored default/);
    assert.doesNotMatch(stale, /data-method-inherit="amount" data-method-lock/);
    assert.match(html, /<fieldset data-method-fields>/);
});

test("controller: edit is refused while a switch save is in flight and while another editor is open", async () => {
    let release;
    const pending = new Promise((resolve) => { release = resolve; });
    const messages = [];
    const editors = [];
    const other = flatRate({ code: "pickup", title_default: "Pickup" });
    const c = ui.createController({
        api: (url, o) => (o && o.method === "PUT" ? pending : Promise.resolve(url.indexOf("zones") >= 0 ? zonesOf("PL") : listOf(flatRate(), other))),
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID: "s1" }, emptyText: "x",
        view: { renderTable() {}, renderEditor: (h) => editors.push(h), setMessage: (t) => messages.push(t), setBusy() {}, showLoadError() {} }
    });
    await c.load();
    const toggle = c.toggle("flat_rate", false);
    const before = editors.length;
    c.edit("pickup");
    assert.equal(editors.length, before, "edit must not open while a switch is saving");
    release({ data: { revision: 1 } });
    await toggle;
    c.edit("flat_rate");
    const opened = editors.length;
    c.edit("pickup");
    assert.equal(editors.length, opened);
    assert.match(messages[messages.length - 1], /Save or cancel the open editor/);
});

test("controller: raw JS errors never reach the admin", async () => {
    const cases = [
        [new Error("unauthorized"), /session expired/],
        [new SyntaxError("Unexpected token < in JSON at position 0"), /unexpected response/],
        [new TypeError("Failed to fetch"), /Could not reach the server/],
        [new Error("boom: internal detail"), /^Failed to save\.$/]
    ];
    for (const [err, want] of cases) {
        const h = harness({ list: [listOf(flatRate())], zones: [zonesOf("PL")], put: [err] });
        await h.ctrl.load();
        h.ctrl.edit("flat_rate");
        await h.ctrl.save("flat_rate", { values: { title: "T" }, inherit: { title: false } });
        const text = lastMessage(h.log)[0];
        assert.match(text, want);
        assert.doesNotMatch(text, /internal detail|Unexpected token/);
    }
});

test("controller: zones are read once, an unreadable list is retried, payment never asks", async () => {
    let zoneCalls = 0;
    const mk = (kind, zonesURL, zoneResult) => ui.createController({
        api: (url) => {
            if (url.indexOf("zones") >= 0) { zoneCalls += 1; return zoneResult(); }
            return Promise.resolve(listOf(flatRate()));
        },
        kind, zonesURL, scope: { storeID: "s1" }, emptyText: "x",
        view: { renderTable() {}, renderEditor() {}, setMessage() {}, setBusy() {}, showLoadError() {} }
    });
    const ok = mk("shipping", "/admin/shipping/zones", () => Promise.resolve(zonesOf("PL")));
    await ok.load(); await ok.load(); await ok.load();
    assert.equal(zoneCalls, 1);
    zoneCalls = 0;
    const bad = mk("shipping", "/admin/shipping/zones", () => Promise.resolve({ error: { code: "forbidden" } }));
    await bad.load(); await bad.load();
    assert.equal(zoneCalls, 2, "unreadable zones are retried on reload");
    zoneCalls = 0;
    const pay = mk("payment", "", () => Promise.resolve(null));
    await pay.load();
    assert.equal(zoneCalls, 0);
});

test("controller: payment shows no zone hint when countries cannot be checked", async () => {
    const h = harness({ list: [listOf(flatRate({ kind: "payment" }))], zones: [] }, { storeID: "s1", currency: "PLN", kind: "payment" });
    await h.ctrl.load();
    h.ctrl.edit("flat_rate");
    assert.doesNotMatch(h.log.editors[h.log.editors.length - 1], /ZONE HINT/);
});

function gated() {
    let release;
    const p = new Promise((r) => { release = r; });
    return { p, release };
}

test("controller: edit and second save are refused while the post-save and post-toggle reload runs", async () => {
    const reload = gated();
    let lists = 0;
    const puts = [];
    const editors = [];
    const busy = [];
    const c = ui.createController({
        api: (url, o) => {
            if (o && o.method === "PUT") { puts.push(o.body); return Promise.resolve({ data: { revision: 2 } }); }
            if (url.indexOf("zones") >= 0) { return Promise.resolve(zonesOf("PL")); }
            lists += 1;
            return lists === 1 ? Promise.resolve(listOf(flatRate())) : reload.p.then(() => listOf(flatRate()));
        },
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID: "s1" }, emptyText: "x",
        view: { renderTable() {}, renderEditor: (h) => editors.push(h), setMessage() {}, setBusy: (b) => busy.push(b), showLoadError() {} }
    });
    await c.load();
    c.edit("flat_rate");
    const saveP = c.save("flat_rate", { values: { title: "A" }, inherit: { title: false } });
    await new Promise((r) => setTimeout(r, 5)); // PUT done, reload pending
    assert.equal(puts.length, 1);
    const second = await c.save("flat_rate", { values: { title: "B" }, inherit: { title: false } });
    assert.equal(second.ignored, true, "no second PUT during the reload");
    const n = editors.length;
    c.edit("flat_rate");
    assert.equal(editors.length, n, "no editor during the reload");
    assert.equal(busy[busy.length - 1], true, "busy until the reload resolves");
    reload.release();
    await saveP;
    assert.equal(puts.length, 1);
    assert.equal(busy[busy.length - 1], false);

    // same window after a switch
    const r2 = gated();
    lists = 1;
    const c2 = ui.createController({
        api: (url, o) => {
            if (o && o.method === "PUT") { return Promise.resolve({ data: { revision: 2 } }); }
            if (url.indexOf("zones") >= 0) { return Promise.resolve(zonesOf("PL")); }
            lists += 1;
            return lists === 2 ? Promise.resolve(listOf(flatRate())) : r2.p.then(() => listOf(flatRate()));
        },
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID: "s1" }, emptyText: "x",
        view: { renderTable() {}, renderEditor: (h) => editors.push(h), setMessage() {}, setBusy() {}, showLoadError() {} }
    });
    await c2.load();
    const t = c2.toggle("flat_rate", false);
    await new Promise((r) => setTimeout(r, 5));
    const m = editors.length;
    c2.edit("flat_rate");
    assert.equal(editors.length, m, "no editor during the post-toggle reload");
    r2.release();
    await t;
});

test("controller: save builds from the method the editor was opened with", async () => {
    const bodies = [];
    let lists = 0;
    const c = ui.createController({
        api: (url, o) => {
            if (o && o.method === "PUT") { bodies.push(JSON.parse(o.body)); return Promise.resolve({ data: { revision: 5 } }); }
            if (url.indexOf("zones") >= 0) { return Promise.resolve(zonesOf("PL")); }
            lists += 1;
            return Promise.resolve(listOf(flatRate({ store: { revision: lists === 1 ? 3 : 9, fields: {} } })));
        },
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID: "s1" }, emptyText: "x",
        view: { renderTable() {}, renderEditor() {}, setMessage() {}, setBusy() {}, showLoadError() {} }
    });
    await c.load();
    c.edit("flat_rate");
    await c.save("flat_rate", { values: { title: "T" }, inherit: { title: false } });
    assert.equal(bodies[0].revision, 3, "the revision the admin saw, so a concurrent change gives 412");
});

test("controller: zones added after load are honoured at save; unreadable zones never restrict", async () => {
    let zones = zonesOf("PL");
    const bodies = [];
    const msgs = [];
    const c = ui.createController({
        api: (url, o) => {
            if (o && o.method === "PUT") { bodies.push(JSON.parse(o.body)); return Promise.resolve({ data: { revision: 2 } }); }
            if (url.indexOf("zones") >= 0) { return zones instanceof Error ? Promise.reject(zones) : Promise.resolve(zones); }
            return Promise.resolve(listOf(flatRate()));
        },
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID: "s1" }, emptyText: "x",
        view: { renderTable() {}, renderEditor() {}, setMessage: (t, e) => msgs.push([t, e]), setBusy() {}, showLoadError() {} }
    });
    await c.load();
    c.edit("flat_rate");
    const state = { values: { allowed_countries: "DE" }, inherit: { allowed_countries: false } };
    const first = await c.save("flat_rate", state);
    assert.equal(first.warned, true, "DE is not in a zone yet: warn, do not save");
    assert.equal(bodies.length, 0);
    zones = zonesOf("PL", "DE"); // a zone was added on the same page
    await c.save("flat_rate", state);
    assert.equal(bodies.length, 1, "no warning once the zone exists");
    zones = new Error("down");
    c.edit("flat_rate");
    await c.save("flat_rate", { values: { allowed_countries: "FR" }, inherit: { allowed_countries: false } });
    assert.equal(bodies.length, 2, "unknown zones do not block");
});

test("controller: scope switch, load-error retry data reset and console logging", async () => {
    const urls = [];
    let fail = false;
    const errors = [];
    const origErr = console.error;
    console.error = (...a) => errors.push(a);
    const shown = [];
    const c = ui.createController({
        api: (url) => {
            if (url.indexOf("zones") >= 0) { return Promise.resolve(zonesOf("PL")); }
            urls.push(url);
            return fail ? Promise.reject(new TypeError("Failed to fetch")) : Promise.resolve(listOf(flatRate()));
        },
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID: "s1" }, emptyText: "x",
        view: { renderTable: (h) => shown.push(h), renderEditor() {}, setMessage() {}, setBusy() {}, showLoadError: (t) => shown.push("ERR:" + t) }
    });
    await c.load();
    assert.match(shown[shown.length - 1], /data-method-scope="default"/);
    await c.setDefaultScope(true);
    assert.ok(urls[urls.length - 1].indexOf("store_id") < 0, "default scope reads without a store");
    assert.match(shown[shown.length - 1], /data-method-scope="store"/);
    await c.setDefaultScope(false);
    assert.ok(urls[urls.length - 1].indexOf("store_id=s1") >= 0);
    fail = true;
    await c.load();
    assert.match(shown[shown.length - 1], /^ERR:Could not reach/);
    assert.equal(errors.length > 0, true, "raw error logged for support");
    console.error = origErr;
});

test("a stored select value can be cleared at default scope through inherit", () => {
    const m = flatRate({
        schema: { fields: [{ key: "carrier", label: "Carrier", type: "select", scope: "global", options: ["dhl", "ups"] }] },
        global: { revision: 2, fields: { carrier: "dhl" } }, effective: { enabled: true, title: "x", sort_order: 1, allowed_countries: [], fields: { carrier: "dhl" } }
    });
    const res = ui.buildUpdatePayload(m, { values: { carrier: "ups" }, inherit: {} }, {});
    assert.equal(res.payload.values.carrier, "ups");
});

test("money fields carry the hundredths hint and global-only fields point to the default scope switch", () => {
    assert.match(ui.methodEditFormHTML(flatRate(), { storeID: "s1" }), /two decimals/);
    const withGlobal = flatRate({ schema: { fields: [{ key: "note", label: "Note", type: "string", scope: "global" }] } });
    assert.match(ui.methodEditFormHTML(withGlobal, { storeID: "s1" }), /Edit default settings for all stores/);
});

test("controller: a warned save needs the explicit Save anyway; a plain second Save warns again", async () => {
    const bodies = [];
    const msgs = [];
    const offers = [];
    const c = ui.createController({
        api: (url, o) => {
            if (o && o.method === "PUT") { bodies.push(1); return Promise.resolve({ data: { revision: 2 } }); }
            return Promise.resolve(url.indexOf("zones") >= 0 ? zonesOf("PL") : listOf(flatRate()));
        },
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID: "s1" }, emptyText: "x",
        view: { renderTable() {}, renderEditor() {}, setMessage: (t) => msgs.push(t), offerForce: (b) => offers.push(b), setBusy() {}, showLoadError() {} }
    });
    await c.load();
    c.edit("flat_rate");
    const state = { values: { allowed_countries: "FR" }, inherit: { allowed_countries: false } };
    await c.save("flat_rate", state);
    await c.save("flat_rate", state); // Enter pressed twice
    assert.equal(bodies.length, 0, "no save without the explicit button");
    assert.match(msgs[msgs.length - 1], /use Save anyway/i);
    assert.equal(offers[offers.length - 1], true);
    await c.save("flat_rate", state, true);
    assert.equal(bodies.length, 1);
});

test("controller: zones are not fetched when countries are not written", async () => {
    let zoneCalls = 0;
    const c = ui.createController({
        api: (url, o) => {
            if (o && o.method === "PUT") { return Promise.resolve({ data: { revision: 2 } }); }
            if (url.indexOf("zones") >= 0) { zoneCalls += 1; return Promise.resolve(zonesOf("PL")); }
            return Promise.resolve(listOf(flatRate()));
        },
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID: "s1" }, emptyText: "x",
        view: { renderTable() {}, renderEditor() {}, setMessage() {}, setBusy() {}, showLoadError() {} }
    });
    await c.load();
    const afterLoad = zoneCalls;
    c.edit("flat_rate");
    await c.save("flat_rate", { values: { title: "T" }, inherit: { title: false } });
    assert.equal(zoneCalls, afterLoad);
});

test("controller: scope change is refused while an editor is open; default-scope switch asks first", async () => {
    const msgs = [];
    const puts = [];
    let answer = false;
    const asked = [];
    const c = ui.createController({
        api: (url, o) => {
            if (o && o.method === "PUT") { puts.push(url); return Promise.resolve({ data: { revision: 2 } }); }
            return Promise.resolve(url.indexOf("zones") >= 0 ? zonesOf("PL") : listOf(flatRate()));
        },
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID: "s1" }, emptyText: "x",
        confirm: (t) => { asked.push(t); return Promise.resolve(answer); },
        view: { renderTable() {}, renderEditor() {}, setMessage: (t) => msgs.push(t), setBusy() {}, showLoadError() {} }
    });
    await c.load();
    c.edit("flat_rate");
    await c.setDefaultScope(true);
    assert.match(msgs[msgs.length - 1], /Save or cancel the open editor before changing scope/);
    c.cancel();
    await c.setDefaultScope(true);
    const r = await c.toggle("flat_rate", false);
    assert.equal(r.cancelled, true);
    assert.equal(puts.length, 0);
    assert.match(asked[0], /Disable .* for every store/);
    answer = true;
    await c.toggle("flat_rate", false);
    assert.equal(puts.length, 1);
    await c.setDefaultScope(false);
    asked.length = 0;
    await c.toggle("flat_rate", true);
    assert.equal(asked.length, 0, "no confirm when enabling in store scope");
});

test("controller: own-code bugs are not reported as connection problems; forbidden has no retry", async () => {
    const shown = [];
    const origErr = console.error;
    console.error = () => {};
    const c = ui.createController({
        api: (url) => Promise.resolve(url.indexOf("zones") >= 0 ? zonesOf("PL") : { error: { code: "forbidden" } }),
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID: "s1" }, emptyText: "x",
        view: { renderTable() {}, renderEditor() {}, setMessage() {}, setBusy() {}, showLoadError: (t, retry) => shown.push([t, retry]) }
    });
    await c.load();
    assert.equal(shown[0][1], false);
    const msgs = [];
    const bug = ui.createController({
        api: (url) => Promise.resolve(url.indexOf("zones") >= 0 ? zonesOf("PL") : listOf(flatRate())),
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID: "s1" }, emptyText: "x",
        view: { renderTable() {}, renderEditor() {}, setMessage: (t) => msgs.push(t), setBusy() {}, showLoadError() {} }
    });
    await bug.load();
    bug.edit("flat_rate");
    await bug.save("flat_rate", null); // a bug in the form state handling, not a request failure
    console.error = origErr;
    assert.match(msgs[msgs.length - 1], /Something went wrong/);
    assert.doesNotMatch(msgs[msgs.length - 1], /reach the server/);
});

test("default scope: no currency suffix and a visible banner", () => {
    const html = ui.methodEditFormHTML(flatRate(), { currency: "PLN" });
    assert.doesNotMatch(html, /\(PLN\)/);
    assert.match(ui.methodsTableHTML([flatRate()], { canSwitchScope: true, inDefaultScope: true }), /Default settings for all stores/);
});

test("controller: a rejecting confirm leaves the panel usable; default scope asks even without a header store", async () => {
    const origErr = console.error;
    console.error = () => {};
    const busy = [];
    const msgs = [];
    const asked = [];
    let reject = true;
    const mk = (storeID) => ui.createController({
        api: (url, o) => Promise.resolve(o && o.method === "PUT" ? { data: { revision: 2 } } : (url.indexOf("zones") >= 0 ? zonesOf("PL") : listOf(flatRate({ effective: { enabled: true, title: "Kurier", sort_order: 1, allowed_countries: [], fields: {} } })))),
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID }, emptyText: "x",
        confirm: (t) => { asked.push(t); return reject ? Promise.reject(new Error("dialog")) : Promise.resolve(true); },
        view: { renderTable() {}, renderEditor() {}, setMessage: (t) => msgs.push(t), setBusy: (b) => busy.push(b), showLoadError() {} }
    });
    const c = mk("");
    await c.load();
    await c.toggle("flat_rate", false);
    assert.match(msgs[msgs.length - 1], /Something went wrong/);
    assert.match(asked[0], /Disable Kurier for every store/, "effective title, asked with no header store");
    reject = false;
    const r = await c.toggle("flat_rate", false);
    assert.equal(asked.length, 2, "asks again after a failed dialog");
    assert.equal(r && r.cancelled, undefined);
    console.error = origErr;
});

test("controller: a confirmation that never answers does not lock the panel and says what to do", async () => {
    const msgs = [];
    const busy = [];
    let editors = 0;
    const c = ui.createController({
        api: (url) => Promise.resolve(url.indexOf("zones") >= 0 ? zonesOf("PL") : listOf(flatRate())),
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID: "" }, emptyText: "x",
        confirm: () => new Promise(() => {}),
        view: { renderTable() {}, renderEditor: (h) => { if (h) editors += 1; }, setMessage: (t) => msgs.push(t), setBusy: (b) => busy.push(b), showLoadError() {} }
    });
    await c.load();
    c.toggle("flat_rate", false); // never settles
    await new Promise((r) => setTimeout(r, 5));
    assert.equal(busy.includes(true), false, "panel is not locked while waiting");
    const again = await c.toggle("flat_rate", false);
    assert.equal(again.cancelled, true);
    assert.match(msgs[msgs.length - 1], /reload the page/i);
    c.edit("flat_rate");
    assert.equal(editors, 1, "editing still works");
});

test("controller: Save anyway only honours the payload that was warned about", async () => {
    const bodies = [];
    const msgs = [];
    const c = ui.createController({
        api: (url, o) => {
            if (o && o.method === "PUT") { bodies.push(JSON.parse(o.body)); return Promise.resolve({ data: { revision: 2 } }); }
            return Promise.resolve(url.indexOf("zones") >= 0 ? zonesOf("PL") : listOf(flatRate()));
        },
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID: "s1" }, emptyText: "x",
        view: { renderTable() {}, renderEditor() {}, setMessage: (t) => msgs.push(t), offerForce() {}, setBusy() {}, showLoadError() {} }
    });
    await c.load();
    c.edit("flat_rate");
    const st = (v) => ({ values: { allowed_countries: v }, inherit: { allowed_countries: false } });
    await c.save("flat_rate", st("JP"));
    const other = await c.save("flat_rate", st("CN, KR"), true); // changed after the warning
    assert.equal(other.warned, true, "new countries warn again");
    assert.equal(bodies.length, 0);
    assert.match(msgs[msgs.length - 1], /CN, KR are not in your shipping zones/);
    const noWarn = await c.save("flat_rate", st("JP"), true); // force without a warning for this payload
    assert.equal(noWarn.warned, true);
    assert.equal(bodies.length, 0);
    await c.save("flat_rate", st("JP"), true);
    assert.equal(bodies.length, 1);
    assert.deepEqual(bodies[0].values.allowed_countries, ["JP"]);
});

test("a default scope without a header store still shows the banner but no scope button", () => {
    const html = ui.methodsTableHTML([flatRate()], { canSwitchScope: false, inDefaultScope: true });
    assert.match(html, /Default settings for all stores/);
    assert.doesNotMatch(html, /data-method-scope/);
});

test("the form has its own message area and a hidden Save anyway button", () => {
    const html = ui.methodEditFormHTML(flatRate(), { storeID: "s1" });
    assert.match(html, /data-method-form-msg/);
    assert.match(html, /<button type="button" data-method-force hidden>Save anyway<\/button>/);
});

test("controller: a late confirmation after a scope change or with an editor open is dropped with a message", async () => {
    const puts = [];
    const msgs = [];
    let answer;
    const mk = () => ui.createController({
        api: (url, o) => Promise.resolve(o && o.method === "PUT" ? (puts.push(url), { data: { revision: 2 } }) : (url.indexOf("zones") >= 0 ? zonesOf("PL") : listOf(flatRate()))),
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID: "s1" }, emptyText: "x",
        confirm: () => new Promise((resolve) => { answer = resolve; }),
        view: { renderTable() {}, renderEditor() {}, setMessage: (t) => msgs.push(t), setBusy() {}, showLoadError() {} }
    });
    // scope changed while asking
    const a = mk();
    await a.load();
    await a.setDefaultScope(true);
    const p1 = a.toggle("flat_rate", false);
    await new Promise((r) => setTimeout(r, 5));
    await a.setDefaultScope(false); // back to the store scope while the dialog is pending
    answer(true);
    const r1 = await p1;
    assert.equal(r1.stale, true);
    assert.equal(puts.length, 0, "no store override written from a default-scope question");
    assert.match(msgs[msgs.length - 1], /page changed while waiting/);
    // editor opened while asking
    const b = mk();
    await b.load();
    await b.setDefaultScope(true);
    const p2 = b.toggle("flat_rate", false);
    await new Promise((r) => setTimeout(r, 5));
    b.edit("flat_rate");
    answer(true);
    const r2 = await p2;
    assert.equal(r2.stale, true);
    assert.equal(puts.length, 0);
});

const stripe = () => ({
    code: "stripe", kind: "payment", registered: true, title_default: "Card payment (Stripe)",
    schema: { fields: [
        { key: "secret_key", label: "Secret key", type: "string", scope: "global", secret: true },
        { key: "webhook_secret", label: "Webhook secret", type: "string", scope: "global", secret: true }
    ] },
    global: { revision: 4, enabled: false, fields: {} }, store: null,
    effective: { enabled: false, title: "", sort_order: 20, allowed_countries: [], fields: {} },
    secrets: { secret_key: { env_var: "SHOPANDA_PAYMENT_STRIPE_SECRET_KEY", set: true }, webhook_secret: { env_var: "SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET", set: false } }
});
const manual = () => ({
    code: "manual", kind: "payment", registered: true, title_default: "Bank transfer",
    schema: { fields: [{ key: "instructions", label: "Instructions", type: "text", scope: "store", secret: false }] },
    global: null, store: null,
    effective: { enabled: true, title: "", sort_order: 10, allowed_countries: [], fields: { instructions: "Pay to IBAN" } }, secrets: {}
});

test("payment: Stripe secrets show env status and never an input or payload key", () => {
    const html = ui.methodEditFormHTML(stripe(), { storeID: "s1", currency: "PLN" });
    assert.match(html, /Set in environment: yes \(<code>SHOPANDA_PAYMENT_STRIPE_SECRET_KEY<\/code>\)/);
    assert.match(html, /Set in environment: no \(<code>SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET<\/code>\)/);
    assert.doesNotMatch(html, /data-method-field="secret_key"|data-method-field="webhook_secret"/);
    const built = ui.buildUpdatePayload(stripe(), { values: { secret_key: "leak", webhook_secret: "leak", title: "Karta" }, inherit: { title: false } }, { storeID: "s1" });
    assert.equal(JSON.stringify(built.payload).includes("leak"), false);
    assert.equal(built.payload.values.title, "Karta");
});

test("payment: manual instructions render as a textarea and save at store scope", () => {
    const html = ui.methodEditFormHTML(manual(), { storeID: "s1" });
    assert.match(html, /<textarea[^>]*data-method-field="instructions"[^>]*>Pay to IBAN<\/textarea>/);
    const built = ui.buildUpdatePayload(manual(), { values: { instructions: "Pay to IBAN 123" }, inherit: { instructions: false } }, { storeID: "s1" });
    assert.equal(built.payload.values.instructions, "Pay to IBAN 123");
    const table = ui.methodsTableHTML([stripe(), manual()], { storeID: "s1", emptyText: "No payment methods." });
    assert.match(table, /Card payment \(Stripe\)/);
    assert.match(table, /Bank transfer/);
});

test("controller: payment kind reads payment methods and never requests zones, before or after edit and save", async () => {
    const urls = [];
    const puts = [];
    const c = ui.createController({
        api: (url, o) => {
            urls.push(url);
            if (o && o.method === "PUT") { puts.push(url); return Promise.resolve({ data: { revision: 2 } }); }
            return Promise.resolve({ data: { methods: [manual(), stripe()] } });
        },
        kind: "payment", scope: { storeID: "s1", currency: "PLN" }, emptyText: "No payment methods.",
        view: { renderTable() {}, renderEditor() {}, setMessage() {}, setBusy() {}, showLoadError() {} }
    });
    await c.load();
    c.edit("manual");
    await c.save("manual", { values: { allowed_countries: "FR", instructions: "x" }, inherit: { allowed_countries: false, instructions: false } });
    assert.equal(urls.some((u) => u.indexOf("zones") >= 0), false, "no zones request at any point");
    assert.equal(urls.every((u) => u.indexOf("kind=payment") >= 0 || u.indexOf("/checkout-methods/payment/") >= 0), true);
    assert.equal(puts.length, 1, "countries are saved without a zone warning for payment");
});

const realStripe = () => ({
    code: "stripe", kind: "payment", registered: true, title_default: "Stripe",
    schema: { fields: [
        { key: "publishable_key", label: "Publishable key", type: "string", scope: "global", secret: false },
        { key: "secret_key", label: "", type: "string", scope: "global", secret: true },
        { key: "webhook_secret", label: "", type: "string", scope: "global", secret: true }
    ] },
    global: { revision: 4, enabled: true, fields: {} }, store: null,
    effective: { enabled: true, title: "", sort_order: 20, allowed_countries: [], fields: { publishable_key: "pk_test_1" } },
    secrets: { secret_key: { env_var: "SECRET_ENV", set: true }, webhook_secret: { env_var: "WH_ENV", set: false } }
});

test("payment default scope: store-only text is editable, global fields editable, no Use default, secrets still never sent", () => {
    const html = ui.methodEditFormHTML(manual(), { storeID: "" });
    assert.match(html, /<textarea[^>]*data-method-field="instructions"(?![^>]*disabled)/);
    assert.doesNotMatch(html, /data-method-inherit/);
    const stripeHTML = ui.methodEditFormHTML(realStripe(), { storeID: "" });
    assert.match(stripeHTML, /data-method-field="publishable_key"(?![^>]*disabled)/);
    const built = ui.buildUpdatePayload(realStripe(), { values: { publishable_key: "pk_live_9", secret_key: "leak" }, inherit: {} }, { storeID: "" });
    assert.equal(built.payload.values.publishable_key, "pk_live_9");
    assert.equal(JSON.stringify(built.payload).includes("leak"), false);
    assert.equal(built.payload.revision, 4, "default scope uses the global revision");
});

test("payment store scope: global publishable key is read-only with the default-scope note; missing secret is flagged", () => {
    const html = ui.methodEditFormHTML(realStripe(), { storeID: "s1" });
    assert.match(html, /data-method-field="publishable_key"[^>]*disabled/);
    assert.match(html, /Set in default scope/);
    assert.match(html, /WH_ENV<\/code>\) <strong>Not set in the environment\. Ask your technical operator/);
    assert.doesNotMatch(html, /SECRET_ENV<\/code>\) <strong>Not set/);
    const none = ui.buildUpdatePayload(realStripe(), { values: { publishable_key: "pk_other" }, inherit: {} }, { storeID: "s1" });
    assert.equal(none.nothing, true, "a read-only global field is never sent from a store");
});

test("payment: a stale save (412) reloads and closes the editor like shipping", async () => {
    let listCalls = 0;
    const msgs = [];
    const editors = [];
    const c = ui.createController({
        api: (url, o) => {
            if (o && o.method === "PUT") { return Promise.resolve({ error: { code: "precondition_failed", message: "stale" } }); }
            listCalls += 1;
            return Promise.resolve({ data: { methods: [manual(), realStripe()] } });
        },
        kind: "payment", scope: { storeID: "s1" }, emptyText: "x",
        view: { renderTable() {}, renderEditor: (h) => editors.push(h), setMessage: (t) => msgs.push(t), setBusy() {}, showLoadError() {} }
    });
    await c.load();
    c.edit("manual");
    await c.save("manual", { values: { instructions: "new" }, inherit: { instructions: false } });
    assert.equal(listCalls, 2);
    assert.equal(editors[editors.length - 1], null);
    assert.match(msgs[msgs.length - 1], /changed elsewhere/);
});

test("payment: merchant text is escaped in the instructions textarea and the table", () => {
    const evil = "</textarea><script>alert(1)</script>";
    const m = manual();
    m.effective.fields.instructions = evil;
    m.title_default = "<b>x</b>";
    const form = ui.methodEditFormHTML(m, { storeID: "s1" });
    assert.doesNotMatch(form, /<script>/);
    assert.match(form, /&lt;\/textarea&gt;&lt;script&gt;/);
    const table = ui.methodsTableHTML([m], { storeID: "s1" });
    assert.doesNotMatch(table, /<b>x<\/b>/);
});

test("controller: disabling the last enabled method asks first; enabling or a second enabled method does not", async () => {
    const mk = (list, answers) => {
        const asked = [];
        const puts = [];
        const c = ui.createController({
            api: (url, o) => Promise.resolve(o && o.method === "PUT" ? (puts.push(url), { data: { revision: 2 } }) : { data: { methods: list } }),
            kind: "payment", scope: { storeID: "s1" }, emptyText: "x",
            confirm: (t) => { asked.push(t); return Promise.resolve(answers); },
            view: { renderTable() {}, renderEditor() {}, setMessage() {}, setBusy() {}, showLoadError() {} }
        });
        return { c, asked, puts };
    };
    const on = (code) => Object.assign(flatRate({ code, kind: "payment", secrets: {} }), { effective: { enabled: true, title: "T", sort_order: 1, allowed_countries: [], fields: {} } });
    const off = (code) => Object.assign(flatRate({ code, kind: "payment", secrets: {} }), { effective: { enabled: false, title: "T", sort_order: 1, allowed_countries: [], fields: {} } });

    const last = mk([on("manual"), off("stripe")], false);
    await last.c.load();
    const r = await last.c.toggle("manual", false);
    assert.equal(r.cancelled, true);
    assert.match(last.asked[0], /last usable payment method, so shoppers may be unable to pay/);
    assert.equal(last.puts.length, 0);

    const yes = mk([on("manual"), off("stripe")], true);
    await yes.c.load();
    await yes.c.toggle("manual", false);
    assert.equal(yes.puts.length, 1);

    const two = mk([on("manual"), on("stripe")], true);
    await two.c.load();
    await two.c.toggle("manual", false);
    assert.equal(two.asked.length, 0);
    assert.equal(two.puts.length, 1);

    const enabling = mk([off("manual"), off("stripe")], true);
    await enabling.c.load();
    await enabling.c.toggle("manual", true);
    assert.equal(enabling.asked.length, 0);
});

test("controller: usable means installed, enabled and no missing secret; shipping has its own wording", async () => {
    const mk = (kind, list) => {
        const asked = [];
        const c = ui.createController({
            api: (url, o) => Promise.resolve(o && o.method === "PUT" ? { data: { revision: 2 } } : { data: { methods: list } }),
            kind, scope: { storeID: "s1" }, emptyText: "x",
            confirm: (t) => { asked.push(t); return Promise.resolve(false); },
            view: { renderTable() {}, renderEditor() {}, setMessage() {}, setBusy() {}, showLoadError() {} }
        });
        return { c, asked };
    };
    const base = (code, over) => Object.assign(flatRate({ code }), { effective: { enabled: true, title: "T", sort_order: 1, allowed_countries: [], fields: {} } }, over || {});
    // a second method that is on but has an unset secret does not count as usable
    const broken = mk("payment", [base("manual"), base("stripe", { secrets: { secret_key: { env_var: "E", set: false } } })]);
    await broken.c.load();
    await broken.c.toggle("manual", false);
    assert.equal(broken.asked.length, 1);
    // an uninstalled second method does not count either
    const gone = mk("payment", [base("manual"), base("old", { registered: false })]);
    await gone.c.load();
    await gone.c.toggle("manual", false);
    assert.equal(gone.asked.length, 1);
    const ship = mk("shipping", [base("flat_rate")]);
    await ship.c.load();
    await ship.c.toggle("flat_rate", false);
    assert.match(ship.asked[0], /shoppers with physical items may be unable to choose shipping/);
    assert.doesNotMatch(ship.asked[0], /pay/);
});

test("controller: a second toggle while a confirmation is unanswered repaints the table with the saved state", async () => {
    const tables = [];
    const msgs = [];
    const c = ui.createController({
        api: (url) => Promise.resolve({ data: { methods: [Object.assign(flatRate(), { effective: { enabled: true, title: "T", sort_order: 1, allowed_countries: [], fields: {} } })] } }),
        kind: "payment", scope: { storeID: "" }, emptyText: "x",
        confirm: () => new Promise(() => {}),
        view: { renderTable: (h) => tables.push(h), renderEditor() {}, setMessage: (t) => msgs.push(t), setBusy() {}, showLoadError() {} }
    });
    await c.load();
    c.toggle("flat_rate", false);
    const before = tables.length;
    await c.toggle("flat_rate", true);
    assert.equal(tables.length, before + 1, "repainted from saved state");
    assert.match(tables[tables.length - 1], /data-method-switch="flat_rate" checked/);
    assert.match(msgs[msgs.length - 1], /reload the page/i);
});

test("controller: while a confirmation is open the table shows the saved state and even enabling is refused", async () => {
    const tables = [];
    const puts = [];
    let answer;
    const m = Object.assign(flatRate({ secrets: {} }), { effective: { enabled: true, title: "T", sort_order: 1, allowed_countries: [], fields: {} } });
    const c = ui.createController({
        api: (url, o) => Promise.resolve(o && o.method === "PUT" ? (puts.push(url), { data: { revision: 2 } }) : { data: { methods: [m] } }),
        kind: "payment", scope: { storeID: "" }, emptyText: "x",
        confirm: () => new Promise((r) => { answer = r; }),
        view: { renderTable: (h) => tables.push(h), renderEditor() {}, setMessage() {}, setBusy() {}, showLoadError() {} }
    });
    await c.load();
    const asked = c.toggle("flat_rate", false);
    await new Promise((r) => setTimeout(r, 5));
    assert.match(tables[tables.length - 1], /data-method-switch="flat_rate" checked/, "saved state shown while asking");
    // the checkbox looks off (delayed dialog event), so the next click means "enable"
    const second = await c.toggle("flat_rate", true);
    assert.equal(second.cancelled, true);
    assert.equal(puts.length, 0, "no write while the question is open");
    answer(false);
    await asked;
    assert.equal(puts.length, 0);
});

test("controller: with an in-place restore the table is not repainted while asking (focus stays), cancel restores again", async () => {
    let tables = 0;
    let restores = 0;
    let answer;
    const m = Object.assign(flatRate({ secrets: {} }), { effective: { enabled: true, title: "T", sort_order: 1, allowed_countries: [], fields: {} } });
    const c = ui.createController({
        api: () => Promise.resolve({ data: { methods: [m] } }),
        kind: "payment", scope: { storeID: "" }, emptyText: "x",
        confirm: () => new Promise((r) => { answer = r; }),
        view: { renderTable: () => { tables += 1; }, restoreSwitches: () => { restores += 1; }, renderEditor() {}, setMessage() {}, setBusy() {}, showLoadError() {} }
    });
    await c.load();
    const loaded = tables;
    const asked = c.toggle("flat_rate", false);
    await new Promise((r) => setTimeout(r, 5));
    assert.equal(tables, loaded, "no repaint while asking");
    assert.equal(restores, 1);
    answer(false);
    await asked;
    assert.equal(tables, loaded, "no repaint on cancel either");
    assert.equal(restores, 2);
});

// PR-2116: free shipping with no minimum and no country list is free for every order.
const freeShipping = (eff, over) => Object.assign(flatRate({
    code: "free_shipping", title_default: "Free shipping", schema: { fields: [] }, secrets: {},
    effective: Object.assign({ enabled: true, title: "", sort_order: 20, allowed_countries: [], min_order_total: null, max_order_total: null, fields: {} }, eff || {})
}), over || {});

test("store scope warns when free shipping is on with no minimum and no countries", () => {
    const html = ui.methodsTableHTML([flatRate(), freeShipping()], { storeID: "s1" });
    assert.match(html, /data-method-code="free_shipping"[\s\S]*badge-warning[^>]*>free for every order</);
    assert.match(html, /role="status"[^>]*>[^<]*Free shipping is on with no minimum order total and no country list/);
    assert.equal((html.match(/badge-warning/g) || []).length, 1, "flat rate gets no warning");
});

test("no free shipping warning when a limit is set, it is off, or in default scope", () => {
    const quiet = [
        ["minimum set", [freeShipping({ min_order_total: 20000 })], { storeID: "s1" }],
        ["countries set", [freeShipping({ allowed_countries: ["PL"] })], { storeID: "s1" }],
        ["switched off", [freeShipping({ enabled: false })], { storeID: "s1" }],
        ["not installed", [freeShipping({}, { registered: false })], { storeID: "s1" }],
        ["default scope: stores may set a minimum", [freeShipping()], {}]
    ];
    quiet.forEach(([name, methods, opts]) => {
        const html = ui.methodsTableHTML(methods, opts);
        assert.doesNotMatch(html, /badge-warning|free for every order|Free shipping is on/, name);
    });
});

function freeShippingController(storeID, eff, answer) {
    const asked = [];
    const puts = [];
    const c = ui.createController({
        api: (url, o) => {
            if (o && o.method === "PUT") {
                puts.push(JSON.parse(o.body));
                return Promise.resolve({ data: { revision: 2 } });
            }
            return Promise.resolve(url.indexOf("zones") >= 0 ? zonesOf("PL") : listOf(flatRate({ secrets: {} }), freeShipping(eff)));
        },
        kind: "shipping", zonesURL: "/admin/shipping/zones", scope: { storeID, currency: "PLN" }, emptyText: "x",
        confirm: (t) => { asked.push(t); return Promise.resolve(answer); },
        view: { renderTable() {}, renderEditor() {}, setMessage() {}, setBusy() {}, showLoadError() {} }
    });
    return { c, asked, puts };
}

test("controller: switching free shipping on without limits asks first in a store", async () => {
    const no = freeShippingController("s1", { enabled: false }, false);
    await no.c.load();
    await no.c.toggle("free_shipping", true);
    assert.equal(no.asked.length, 1);
    assert.match(no.asked[0], /Enable Free shipping\?.*no minimum order total and no country list.*every order ships free/);
    assert.equal(no.puts.length, 0, "cancelled: nothing saved");

    const yes = freeShippingController("s1", { enabled: false }, true);
    await yes.c.load();
    await yes.c.toggle("free_shipping", true);
    assert.equal(yes.puts.length, 1);
    assert.deepEqual(yes.puts[0].values, { enabled: true });
});

test("controller: free shipping with a limit, or switched off, switches without asking in a store", async () => {
    const limited = freeShippingController("s1", { enabled: false, min_order_total: 20000 }, false);
    await limited.c.load();
    await limited.c.toggle("free_shipping", true);
    assert.equal(limited.asked.length, 0);
    assert.equal(limited.puts.length, 1);

    const off = freeShippingController("s1", {}, false);
    await off.c.load();
    await off.c.toggle("free_shipping", false);
    assert.equal(off.asked.length, 0, "flat rate is still on, so switching off needs no question");
    assert.equal(off.puts.length, 1);
});

test("controller: default scope question mentions stores without limits", async () => {
    const d = freeShippingController("", { enabled: false }, false);
    await d.c.load();
    await d.c.toggle("free_shipping", true);
    assert.match(d.asked[0], /for every store without its own setting\?/);
    assert.match(d.asked[0], /Stores with no minimum order total will ship every order free/);

    const withCountries = freeShippingController("", { enabled: false, allowed_countries: ["PL"] }, false);
    await withCountries.c.load();
    await withCountries.c.toggle("free_shipping", true);
    assert.doesNotMatch(withCountries.asked[0], /ship every order free/);
});

test("the module reports the api version admin.js requires", () => {
    assert.equal(ui.apiVersion, 3);
});
