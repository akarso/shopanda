"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");

function load() {
    const resolved = require.resolve("./dist/media_picker_upload.js");
    delete require.cache[resolved];
    return require(resolved);
}

function fakeInput(files) {
    const listeners = {};
    return {
        files: files,
        value: files && files.length ? "C:\\fakepath\\" + files[0].name : "",
        disabled: false,
        addEventListener(type, fn) { listeners[type] = fn; },
        fire(type) { return listeners[type](); },
    };
}

function fakeProgress() {
    return { hidden: true, value: 0 };
}

function deps(overrides) {
    const calls = { uploaded: [], messages: [], uploads: [] };
    const d = Object.assign({
        upload(file, onProgress) {
            calls.uploads.push(file);
            onProgress(40);
            return Promise.resolve({ data: { id: "a1", filename: file.name, url: "/media/a1.png", mime_type: "image/png" } });
        },
        normalize(list) { return list.map((a) => Object.assign({ normalized: true }, a)); },
        onUploaded(asset) { calls.uploaded.push(asset); },
        showMessage(text, isError) { calls.messages.push({ text, isError: !!isError }); },
        errorMessage(err, fallback) { return (err && err.error && err.error.message) || fallback; },
    }, overrides || {});
    return { d, calls };
}

test("the PDF picker accepts PDF only; an unknown kind means images", () => {
    const ui = load();
    assert.match(ui.controlsHTML("pdf"), /accept="\.pdf,application\/pdf"/);
    assert.match(ui.controlsHTML("zip"), /accept="image\/\*,\.ico,image\/x-icon,\.svg,image\/svg\+xml"/);
});

test("the PDF picker selects a PDF and refuses an image", async () => {
    const ui = load();
    for (const [mime, selected] of [["application/pdf", 1], ["image/png", 0], ["application/pdfx", 0]]) {
        const input = fakeInput([{ name: "manual.pdf" }]);
        const { d, calls } = deps({
            kind: "pdf",
            upload() { return Promise.resolve({ data: { id: "d1", filename: "manual.pdf", mime_type: mime } }); },
        });
        ui.bind(input, fakeProgress(), d);
        await input.fire("change");
        assert.equal(calls.uploaded.length, selected, mime);
        if (!selected) {
            assert.match(calls.messages[calls.messages.length - 1].text, /saved to the media library, but it is not a PDF/);
        }
    }
});

test("controls use the same file types as the Media screen, one file", () => {
    const ui = load();
    const html = ui.controlsHTML();
    assert.match(html, /type="file"/);
    assert.match(html, /accept="image\/\*,\.ico,image\/x-icon,\.svg,image\/svg\+xml"/);
    assert.doesNotMatch(html, /multiple/);
    assert.match(html, /Upload new/);
    assert.match(html, /id="media-picker-upload-input"/);
    assert.match(html, /id="media-picker-upload-progress"/);
});

test("assetFromUploadBody reads the created asset", () => {
    const ui = load();
    assert.deepEqual(ui.assetFromUploadBody({ data: { id: "a1" } }), { id: "a1" });
    assert.deepEqual(ui.assetFromUploadBody({ data: { asset: { id: "a2" } } }), { id: "a2" });
    assert.equal(ui.assetFromUploadBody({ data: {} }), null);
    assert.equal(ui.assetFromUploadBody(null), null);
});

test("a chosen file is uploaded and handed back as the selected asset", async () => {
    const ui = load();
    const input = fakeInput([{ name: "logo.png" }]);
    const progress = fakeProgress();
    const { d, calls } = deps();
    ui.bind(input, progress, d);
    await input.fire("change");
    assert.equal(calls.uploads.length, 1);
    assert.equal(calls.uploaded.length, 1);
    assert.equal(calls.uploaded[0].id, "a1");
    assert.equal(calls.uploaded[0].normalized, true);
    assert.equal(input.value, "");
    assert.equal(input.disabled, false);
    assert.equal(progress.hidden, true);
});

test("a refused upload shows the server message and selects nothing", async () => {
    const ui = load();
    const input = fakeInput([{ name: "notes.txt" }]);
    const progress = fakeProgress();
    const { d, calls } = deps({
        upload() { return Promise.reject({ error: { message: "unsupported file type" } }); },
    });
    ui.bind(input, progress, d);
    await input.fire("change");
    assert.equal(calls.uploaded.length, 0);
    assert.deepEqual(calls.messages[calls.messages.length - 1], { text: "unsupported file type", isError: true });
    assert.equal(input.disabled, false);
    assert.equal(progress.hidden, true);
});

test("an answer without an asset id is an error, not a selection", async () => {
    const ui = load();
    const input = fakeInput([{ name: "logo.png" }]);
    const { d, calls } = deps({ upload() { return Promise.resolve({ data: {} }); } });
    ui.bind(input, fakeProgress(), d);
    await input.fire("change");
    assert.equal(calls.uploaded.length, 0);
    assert.equal(calls.messages[calls.messages.length - 1].isError, true);
});

test("a file that is not an image is saved but not selected", async () => {
    const ui = load();
    for (const mime of ["application/pdf", "x-image/png", "", undefined]) {
        const input = fakeInput([{ name: "manual.pdf" }]);
        const { d, calls } = deps({
            upload() { return Promise.resolve({ data: { id: "d1", filename: "manual.pdf", mime_type: mime } }); },
        });
        ui.bind(input, fakeProgress(), d);
        await input.fire("change");
        assert.equal(calls.uploaded.length, 0, String(mime));
        const last = calls.messages[calls.messages.length - 1];
        assert.equal(last.isError, true);
        assert.match(last.text, /saved to the media library, but it is not an image/);
        assert.equal(input.disabled, false);
    }
});

test("no file chosen does nothing", async () => {
    const ui = load();
    const input = fakeInput([]);
    const { d, calls } = deps();
    ui.bind(input, fakeProgress(), d);
    await input.fire("change");
    assert.equal(calls.uploads.length, 0);
});
