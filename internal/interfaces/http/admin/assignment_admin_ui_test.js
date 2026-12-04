const { test } = require("node:test");
const assert = require("node:assert/strict");
const ui = require("./dist/assignment_admin_ui.js");

test("pageHTML has parent and child forms with status filter", () => {
    const html = ui.pageHTML();
    assert.match(html, /assignment-parent-form/);
    assert.match(html, /assignment-child-form/);
    assert.match(html, /assignment-assign-form/);
    assert.match(html, /name="status"/);
    assert.match(html, /option value="revoked"/);
});

test("assignmentTableHTML revoke button for assigned", () => {
    const html = ui.assignmentTableHTML([{
        id: "a1",
        child_order_item_id: "o1/v1",
        parent_order_item_id: "o2/v2",
        status: "assigned"
    }], { canWrite: true });
    assert.match(html, /data-revoke-id="a1"/);
});

test("assignmentTableHTML revoke button for unassigned", () => {
    const html = ui.assignmentTableHTML([{
        id: "a2",
        child_order_item_id: "o3/v3",
        parent_order_item_id: "",
        status: "unassigned"
    }], { canWrite: true });
    assert.match(html, /data-revoke-id="a2"/);
});

test("assignmentTableHTML no revoke for revoked", () => {
    const html = ui.assignmentTableHTML([{
        id: "a3",
        child_order_item_id: "o4/v4",
        parent_order_item_id: "o5/v5",
        status: "revoked"
    }], { canWrite: true });
    assert.doesNotMatch(html, /data-revoke-id/);
});

test("assignmentTableHTML load more when hasMore", () => {
    const html = ui.assignmentTableHTML([], { hasMore: true, nextOffset: 100 });
    assert.match(html, /data-assignment-load-more/);
    assert.match(html, /data-offset="100"/);
});

test("assignmentTableHTML empty row and status badge", () => {
    const empty = ui.assignmentTableHTML([], { canWrite: false });
    assert.match(empty, /class="empty-state"/);
    assert.match(empty, /colspan="7"/);
    assert.match(empty, /No assignments\./);
    const assigned = ui.assignmentTableHTML([{
        id: "a1",
        status: "assigned",
        child_order_item_id: "o1/v1",
        parent_order_item_id: "o2/v2"
    }], { canWrite: false });
    assert.match(assigned, /class="badge badge-success">assigned</);
    assert.doesNotMatch(assigned, /badge-assigned/);
    const revoked = ui.assignmentTableHTML([{
        id: "a3",
        status: "revoked"
    }], { canWrite: false });
    assert.match(revoked, /class="badge badge-danger">revoked</);
});

test("assignmentTableHTML escapes hostile reason", () => {
    const html = ui.assignmentTableHTML([{
        id: "a1",
        child_order_item_id: "o1/v1",
        parent_order_item_id: "o2/v2",
        status: "assigned",
        forced: true,
        reason: '<script>alert(1)</script>'
    }], { canWrite: false });
    assert.match(html, /&lt;script&gt;/);
    assert.doesNotMatch(html, /<script>alert/);
});
