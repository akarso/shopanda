const { test } = require("node:test");
const assert = require("node:assert/strict");
const ui = require("./dist/voucher_admin_ui.js");

test("vouchersTableHTML empty row and status badge", () => {
    const empty = ui.vouchersTableHTML([], false);
    assert.match(empty, /class="admin-table admin-table-list"/);
    assert.match(empty, /class="empty-state"/);
    assert.match(empty, /colspan="5"/);
    assert.match(empty, /No vouchers\./);

    const redeemed = ui.vouchersTableHTML([{ id: "v1", code: "ABC", status: "redeemed" }], false);
    assert.match(redeemed, /class="badge badge-success">redeemed</);
    assert.doesNotMatch(redeemed, /badge-redeemed/);
});

test("order voucher panel drops the list min-width", () => {
    const html = ui.vouchersTableHTML([], false, { list: false });
    assert.match(html, /class="admin-table"/);
    assert.doesNotMatch(html, /admin-table-list/);
    assert.match(html, /class="empty-state"/);
});
