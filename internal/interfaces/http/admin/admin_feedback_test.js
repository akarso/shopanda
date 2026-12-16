const test = require("node:test");
const assert = require("node:assert/strict");

function load() {
    const resolved = require.resolve("./dist/admin_feedback.js");
    delete require.cache[resolved];
    return require(resolved);
}

async function opened() {
    await Promise.resolve();
    await Promise.resolve();
}

function fakeButton(value) {
    return {
        value: value,
        textContent: "",
        focused: false,
        classes: {},
        classList: {
            toggle(name, on) { this.owner.classes[name] = !!on; }
        },
        focus() { this.focused = true; }
    };
}

function fakeDialog() {
    const listeners = [];
    const cancel = fakeButton("cancel");
    const confirm = fakeButton("confirm");
    cancel.classList.owner = cancel;
    confirm.classList.owner = confirm;
    const dialog = {
        returnValue: "stale",
        open: false,
        events: [],
        addEventListener(type, fn) {
            if (type === "close") listeners.push(fn);
        },
        removeEventListener(type, fn) {
            if (type !== "close") return;
            const at = listeners.indexOf(fn);
            if (at >= 0) listeners.splice(at, 1);
        },
        querySelector(sel) {
            if (sel.indexOf("cancel") >= 0) return cancel;
            if (sel.indexOf("confirm") >= 0) return confirm;
            return null;
        },
        showModal() {
            this.events.push("show");
            this.open = true;
        },
        // HTML dialog.close() does not clear returnValue.
        close() {
            this.events.push("close");
            this.open = false;
            listeners.slice().forEach(function (fn) { fn(); });
        },
        submit(value) {
            this.returnValue = value;
            this.close();
        }
    };
    return dialog;
}

function fakeMessage() {
    return { textContent: "" };
}

function install(dialog, messageEl) {
    global.document = {
        getElementById(id) {
            if (id === "admin-confirm") return dialog;
            if (id === "admin-confirm-message") return messageEl;
            return null;
        }
    };
}

test.afterEach(() => {
    delete global.document;
    delete global.window;
});

test("Escape after a previous Confirm resolves false", async () => {
    const ui = load();
    const dialog = fakeDialog();
    const messageEl = fakeMessage();
    install(dialog, messageEl);
    const accepted = ui.confirmAdmin("Delete Clothing?");
    await opened();
    assert.equal(dialog.returnValue, "");
    assert.equal(dialog.querySelector('[value="cancel"]').focused, true);
    assert.equal(dialog.querySelector('[value="confirm"]').classes["admin-button-danger"], true);
    dialog.submit("confirm");
    assert.equal(await accepted, true);

    const escaped = ui.confirmAdmin("Delete Clothing?");
    await opened();
    assert.equal(dialog.open, true);
    assert.equal(dialog.returnValue, "");
    dialog.close();
    assert.equal(await escaped, false);
});

test("Cancel resolves false and Confirm resolves true", async () => {
    const ui = load();
    const dialog = fakeDialog();
    const messageEl = fakeMessage();
    install(dialog, messageEl);
    const cancelled = ui.confirmAdmin("Delete Clothing?");
    await opened();
    dialog.submit("cancel");
    assert.equal(await cancelled, false);

    const accepted = ui.confirmAdmin("Delete Clothing?");
    await opened();
    dialog.submit("confirm");
    assert.equal(await accepted, true);
});

test("a second confirm waits, and does not close the open dialog to start", async () => {
    const ui = load();
    const dialog = fakeDialog();
    const messageEl = fakeMessage();
    install(dialog, messageEl);
    const first = ui.confirmAdmin("First?");
    const second = ui.confirmAdmin("Second?");
    await opened();
    assert.deepEqual(dialog.events, ["show"]);
    assert.equal(messageEl.textContent, "First?");
    dialog.submit("confirm");
    assert.equal(await first, true);
    await opened();
    assert.equal(messageEl.textContent, "Second?");
    assert.equal(dialog.events.filter(function (name) { return name === "show"; }).length, 2);
    dialog.close();
    assert.equal(await second, false);
});

test("file replace choices are explicit and Escape does not PUT", async () => {
    const ui = load();
    const dialog = fakeDialog();
    const messageEl = fakeMessage();
    install(dialog, messageEl);
    const choice = ui.confirmAdmin("Replace this file?", {
        raw: true,
        danger: false,
        cancelLabel: "Without retarget",
        confirmLabel: "Retarget globally"
    });
    await opened();
    assert.equal(dialog.querySelector('[value="cancel"]').textContent, "Without retarget");
    assert.equal(dialog.querySelector('[value="confirm"]').textContent, "Retarget globally");
    assert.equal(dialog.querySelector('[value="confirm"]').classes["admin-button-danger"], false);
    dialog.close();
    assert.equal(await choice, "");

    const without = ui.confirmAdmin("Replace this file?", { raw: true, danger: false });
    await opened();
    dialog.submit("cancel");
    assert.equal(await without, "cancel");

    const withRetarget = ui.confirmAdmin("Replace this file?", { raw: true, danger: false });
    await opened();
    dialog.submit("confirm");
    assert.equal(await withRetarget, "confirm");
    assert.equal(dialog.querySelector('[value="cancel"]').textContent, "Cancel");
});

test("a missing dialog aborts raw Cancel and confirms only on OK", async () => {
    const ui = load();
    const answers = [false, true, false];
    global.window = {
        confirm() { return answers.shift(); }
    };
    global.document = { getElementById() { return null; } };
    assert.equal(await ui.confirmAdmin("Replace this file?", { raw: true }), "");
    assert.equal(await ui.confirmAdmin("Replace this file?", { raw: true }), "confirm");
    assert.equal(await ui.confirmAdmin("Delete Clothing?"), false);
});

test("settings errors stay inline and success toasts dismiss", async () => {
    const ui = load();
    const kids = [];
    const host = {
        get children() { return kids; },
        appendChild(el) { kids.push(el); el.parentNode = host; return el; },
        removeChild(el) {
            const at = kids.indexOf(el);
            if (at >= 0) kids.splice(at, 1);
            el.parentNode = null;
        }
    };
    const timers = [];
    global.window = {
        setTimeout(fn, ms) { timers.push({ fn: fn, ms: ms }); return timers.length; }
    };
    global.document = {
        getElementById(id) { return id === "admin-toasts" ? host : null; },
        createElement() {
            return {
                className: "",
                textContent: "",
                type: "",
                parentNode: null,
                children: [],
                setAttribute() {},
                appendChild(child) { this.children.push(child); child.parentNode = this; return child; },
                addEventListener(type, fn) { this["on" + type] = fn; }
            };
        }
    };
    const el = { innerHTML: "old" };
    ui.applySettingsMessage(el, "Store settings could not be saved.", true);
    assert.match(el.innerHTML, /admin-alert-danger/);
    assert.match(el.innerHTML, /role="alert"/);
    assert.equal(kids.length, 0);

    ui.applySettingsMessage(el, "Store settings saved.", false);
    assert.equal(el.innerHTML, "");
    assert.equal(kids.length, 1);
    assert.equal(timers[0].ms, ui.TOAST_MS);
    timers[0].fn();
    assert.equal(kids.length, 0);

    for (let i = 0; i < 5; i++) {
        ui.showAdminToast("again " + i, "danger");
    }
    assert.equal(kids.length, ui.MAX_TOASTS);
});

test("alerts and toasts carry their kind; unknown kinds are info (green)", () => {
    const ui = load();
    const kids = [];
    global.document = {
        getElementById(id) { return id === "admin-toasts" ? { appendChild(el) { kids.push(el); return el; }, children: kids } : null; },
        createElement() {
            return {
                className: "",
                attrs: {},
                children: [],
                setAttribute(n, v) { this.attrs[n] = v; },
                appendChild(child) { this.children.push(child); return child; },
                addEventListener() {}
            };
        }
    };
    global.window = { setTimeout() { return 1; } };
    const cases = [
        ["success", "success", "status"],
        ["warning", "warning", "alert"],
        ["danger", "danger", "alert"],
        [undefined, "info", "status"],
        ["bogus", "info", "status"]
    ];
    for (const [tone, kind, role] of cases) {
        const html = ui.adminAlertHTML("Hi", tone);
        assert.ok(html.includes('class="admin-alert admin-alert-' + kind + '"'), html);
        assert.ok(html.includes('role="' + role + '"'), html);
        ui.showAdminToast("Hi", tone);
        const toast = kids[kids.length - 1];
        assert.equal(toast.className, "admin-toast admin-toast-" + kind);
        assert.equal(toast.attrs.role, "status");
    }
});
