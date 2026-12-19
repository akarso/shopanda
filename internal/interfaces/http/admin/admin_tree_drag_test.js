const test = require("node:test");
const assert = require("node:assert/strict");

require("./dist/admin_icon_button.js");

function load() {
    const resolved = require.resolve("./dist/admin_tree_drag.js");
    delete require.cache[resolved];
    return require(resolved);
}

// Display order: a, a1, a2, b, c
function items() {
    return [
        { id: "a", parent_id: "", position: 0 },
        { id: "a1", parent_id: "a", position: 0 },
        { id: "a2", parent_id: "a", position: 1 },
        { id: "b", parent_id: "", position: 1 },
        { id: "c", parent_id: "", position: 2 }
    ];
}

function shape(list) {
    return list.map((it) => it.id + ":" + (it.parent_id || "-") + ":" + it.position).join(" ");
}

test("drop before a sibling reorders and renumbers the group", () => {
    const tree = load();
    const out = tree.moveItem(items(), "c", "a", "before");
    assert.equal(shape(out), "c:-:0 a:-:1 a1:a:0 a2:a:1 b:-:2");
});

test("drop inside nests as the last child", () => {
    const tree = load();
    const out = tree.moveItem(items(), "b", "a", "inside");
    assert.equal(shape(out), "a:-:0 a1:a:0 a2:a:1 b:a:2 c:-:1");
});

test("drop after a child moves an item out of the root", () => {
    const tree = load();
    const out = tree.moveItem(items(), "c", "a1", "after");
    assert.equal(shape(out), "a:-:0 a1:a:0 c:a:1 a2:a:2 b:-:1");
});

test("a node cannot be dropped on itself or inside its own subtree", () => {
    const tree = load();
    assert.equal(tree.moveItem(items(), "a", "a", "inside"), null);
    assert.equal(tree.moveItem(items(), "a", "a2", "after"), null);
    assert.equal(tree.moveItem(items(), "zz", "a", "inside"), null);
});

test("input is not mutated and other fields are kept", () => {
    const tree = load();
    const input = items();
    input[0].label = "A";
    const out = tree.moveItem(input, "c", "a", "before");
    assert.equal(shape(input), "a:-:0 a1:a:0 a2:a:1 b:-:1 c:-:2");
    assert.equal(out.find((it) => it.id === "a").label, "A");
});

test("an unknown parent counts as top level", () => {
    const tree = load();
    const out = tree.moveItem([
        { id: "x", parent_id: "gone", position: 0 },
        { id: "y", parent_id: "", position: 1 }
    ], "y", "x", "before");
    assert.equal(shape(out), "y:-:0 x:-:1");
});

test("keyboard: up and down swap with the neighbour sibling", () => {
    const tree = load();
    assert.equal(shape(tree.moveByKey(items(), "b", "up")), "b:-:0 a:-:1 a1:a:0 a2:a:1 c:-:2");
    assert.equal(shape(tree.moveByKey(items(), "a1", "down")), "a:-:0 a2:a:0 a1:a:1 b:-:1 c:-:2");
    assert.equal(tree.moveByKey(items(), "a", "up"), null);
    assert.equal(tree.moveByKey(items(), "c", "down"), null);
});

test("keyboard: in nests under the previous sibling, out moves after the parent", () => {
    const tree = load();
    assert.equal(shape(tree.moveByKey(items(), "b", "in")), "a:-:0 a1:a:0 a2:a:1 b:a:2 c:-:1");
    assert.equal(shape(tree.moveByKey(items(), "a1", "out")), "a:-:0 a2:a:0 a1:-:1 b:-:2 c:-:3");
    assert.equal(tree.moveByKey(items(), "a", "in"), null);
    assert.equal(tree.moveByKey(items(), "a", "out"), null);
});

test("availableMoves lists only the moves that apply", () => {
    const tree = load();
    assert.deepEqual(tree.availableMoves(items(), "a"), ["down"]);
    assert.deepEqual(tree.availableMoves(items(), "b"), ["up", "down", "in"]);
    assert.deepEqual(tree.availableMoves(items(), "a2"), ["up", "in", "out"]);
});

test("dropPlace splits a row into before, inside and after bands", () => {
    const tree = load();
    assert.equal(tree.dropPlace(100, 40, 102), "before");
    assert.equal(tree.dropPlace(100, 40, 120), "inside");
    assert.equal(tree.dropPlace(100, 40, 138), "after");
});

test("changedItems returns only rows whose parent or position moved", () => {
    const tree = load();
    const before = items();
    const after = tree.moveByKey(before, "a1", "down");
    assert.deepEqual(tree.changedItems(before, after).map((it) => it.id), ["a2", "a1"]);
});

test("flattenTree turns nested nodes into display-order items (PR-1977b)", () => {
    const tree = load();
    const flat = tree.flattenTree([
        { id: "a", parent_id: null, position: 3, name: "A", children: [
            { id: "a1", parent_id: "a", position: 0, name: "A1", children: [] }
        ] },
        { id: "b", position: 5, name: "B" }
    ]);
    assert.deepEqual(flat, [
        { id: "a", parent_id: "", position: 3, name: "A" },
        { id: "a1", parent_id: "a", position: 0, name: "A1" },
        { id: "b", parent_id: "", position: 5, name: "B" }
    ]);
    const moved = tree.moveByKey(flat, "b", "in");
    // The group b left is renumbered too, so a moves from 3 to 0.
    assert.deepEqual(tree.changedItems(flat, moved).map((it) => [it.id, it.parent_id, it.position]), [["a", "", 0], ["b", "a", 1]]);
});

test("moveButtons are admin icon buttons named by aria-label and title (PR-1905, PR-2159)", () => {
    const tree = load();
    const html = tree.moveButtons(["up", "down", "in", "out"], "category Shoes");
    const buttons = html.match(/<button[^>]*>.*?<\/button>/g);
    assert.equal(buttons.length, 4);
    const want = [
        ["up", "arrow-up", "Move category Shoes up"],
        ["down", "arrow-down", "Move category Shoes down"],
        ["in", "arrow-right", "Move category Shoes in, under the item above"],
        ["out", "arrow-left", "Move category Shoes out, after its parent"]
    ];
    want.forEach(([move, icon, label], i) => {
        const b = buttons[i];
        assert.ok(b.startsWith('<button type="button" class="admin-icon-button" data-tree-move="' + move + '"'), b);
        assert.ok(b.includes('aria-label="' + label + '"'), b);
        assert.ok(b.includes('title="' + label + '"'), b);
        assert.ok(b.includes('<svg class="admin-icon" aria-hidden="true" focusable="false"><use href="/admin/icons.svg#' + icon + '"></use></svg>'), b);
        assert.equal(b.replace(/<[^>]*>/g, ""), "", "no visible text label: " + b);
    });
    assert.equal(tree.moveButtons([], "x"), "");
    // The name is plain text: the button escapes it once.
    assert.ok(tree.moveButtons(["up"], 'menu item "A&B"').includes('aria-label="Move menu item &quot;A&amp;B&quot; up"'));
});
