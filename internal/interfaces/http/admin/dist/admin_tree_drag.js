// Drag-and-drop tree editing (PR-1977): reorder and nest flat items
// ({id, parent_id, position}) by dragging a row's handle, with Move up /
// down / in / out buttons as the keyboard alternative. Pure functions take
// items in display order (depth first) and return a new list in display
// order; positions are renumbered only in the groups that changed.
(function (root) {
    function key(value) {
        return value == null ? "" : String(value);
    }

    // buildTree groups items by parent. An unknown parent counts as top level.
    function buildTree(items) {
        var byId = {};
        var children = { "": [] };
        var i;
        for (i = 0; i < items.length; i++) {
            byId[key(items[i].id)] = items[i];
        }
        for (i = 0; i < items.length; i++) {
            var parent = key(items[i].parent_id);
            if (!byId[parent] || parent === key(items[i].id)) {
                parent = "";
            }
            if (!children[parent]) {
                children[parent] = [];
            }
            children[parent].push(key(items[i].id));
        }
        return { byId: byId, children: children };
    }

    function parentOf(tree, id) {
        var groups = Object.keys(tree.children);
        for (var i = 0; i < groups.length; i++) {
            if (tree.children[groups[i]].indexOf(id) >= 0) {
                return groups[i];
            }
        }
        return null;
    }

    function isInSubtree(tree, ancestor, id) {
        var stack = (tree.children[ancestor] || []).slice();
        while (stack.length) {
            var next = stack.pop();
            if (next === id) {
                return true;
            }
            stack = stack.concat(tree.children[next] || []);
        }
        return false;
    }

    // flatten writes the tree back as a new list; touched groups get
    // positions 0..n-1, other items keep theirs.
    function flatten(tree, touched) {
        var out = [];
        function walk(parent) {
            var ids = tree.children[parent] || [];
            for (var i = 0; i < ids.length; i++) {
                var copy = Object.assign({}, tree.byId[ids[i]]);
                copy.parent_id = parent;
                if (touched[parent]) {
                    copy.position = i;
                }
                out.push(copy);
                walk(ids[i]);
            }
        }
        walk("");
        return out;
    }

    function detach(tree, id) {
        var from = parentOf(tree, id);
        var list = tree.children[from];
        list.splice(list.indexOf(id), 1);
        return from;
    }

    // moveItem moves dragId before, after, or inside (as last child of)
    // targetId. Returns null when the move is not possible.
    function moveItem(items, dragId, targetId, place) {
        var tree = buildTree(items);
        dragId = key(dragId);
        targetId = key(targetId);
        if (!tree.byId[dragId] || !tree.byId[targetId] || dragId === targetId) {
            return null;
        }
        if (isInSubtree(tree, dragId, targetId)) {
            return null;
        }
        var touched = {};
        touched[detach(tree, dragId)] = true;
        if (place === "inside") {
            if (!tree.children[targetId]) {
                tree.children[targetId] = [];
            }
            tree.children[targetId].push(dragId);
            touched[targetId] = true;
        } else if (place === "before" || place === "after") {
            var group = parentOf(tree, targetId);
            var list = tree.children[group];
            var at = list.indexOf(targetId) + (place === "after" ? 1 : 0);
            list.splice(at, 0, dragId);
            touched[group] = true;
        } else {
            return null;
        }
        return flatten(tree, touched);
    }

    // moveByKey is the keyboard alternative: "up" / "down" swap with a
    // sibling, "in" nests under the previous sibling, "out" moves the item
    // after its parent.
    function moveByKey(items, id, action) {
        var tree = buildTree(items);
        id = key(id);
        if (!tree.byId[id]) {
            return null;
        }
        var parent = parentOf(tree, id);
        var siblings = tree.children[parent];
        var at = siblings.indexOf(id);
        if (action === "up") {
            return at > 0 ? moveItem(items, id, siblings[at - 1], "before") : null;
        }
        if (action === "down") {
            return at < siblings.length - 1 ? moveItem(items, id, siblings[at + 1], "after") : null;
        }
        if (action === "in") {
            return at > 0 ? moveItem(items, id, siblings[at - 1], "inside") : null;
        }
        if (action === "out") {
            return parent !== "" ? moveItem(items, id, parent, "after") : null;
        }
        return null;
    }

    function availableMoves(items, id) {
        var out = [];
        var actions = ["up", "down", "in", "out"];
        for (var i = 0; i < actions.length; i++) {
            if (moveByKey(items, id, actions[i])) {
                out.push(actions[i]);
            }
        }
        return out;
    }

    // dropPlace maps a pointer y over a row to a drop: the top quarter is
    // "before", the bottom quarter "after", the middle "inside".
    function dropPlace(top, height, y) {
        var offset = y - top;
        if (offset < height / 4) {
            return "before";
        }
        if (offset > height * 3 / 4) {
            return "after";
        }
        return "inside";
    }

    // changedItems returns the items of after whose parent or position
    // differs from before.
    function changedItems(before, after) {
        var old = {};
        for (var i = 0; i < before.length; i++) {
            old[key(before[i].id)] = before[i];
        }
        return after.filter(function (item) {
            var prev = old[key(item.id)];
            return !prev || key(prev.parent_id) !== key(item.parent_id) || Number(prev.position) !== Number(item.position);
        });
    }

    // flattenTree turns nested nodes ({id, parent_id, position, children})
    // into display-order items without children; a missing parent_id is "".
    function flattenTree(nodes, out) {
        out = out || [];
        for (var i = 0; i < (nodes || []).length; i++) {
            var copy = Object.assign({}, nodes[i]);
            var children = copy.children;
            delete copy.children;
            copy.parent_id = key(copy.parent_id);
            out.push(copy);
            flattenTree(children, out);
        }
        return out;
    }

    var DROP_CLASSES = ["tree-drop-before", "tree-drop-inside", "tree-drop-after"];

    function clearDrop(rootEl) {
        var marked = rootEl.querySelectorAll(".tree-drop-before, .tree-drop-inside, .tree-drop-after");
        for (var i = 0; i < marked.length; i++) {
            marked[i].classList.remove.apply(marked[i].classList, DROP_CLASSES);
        }
    }

    // bindTreeDrag wires HTML drag-and-drop under rootEl. A row is an
    // element with data-tree-id; its drop zone is the [data-tree-row]
    // element inside it, and dragging starts from its [data-tree-handle].
    // onMove(dragId, targetId, place) applies the move.
    function bindTreeDrag(rootEl, onMove) {
        var dragId = "";
        var rows = rootEl.querySelectorAll("[data-tree-id]");
        for (var i = 0; i < rows.length; i++) {
            bindRow(rows[i]);
        }

        function rowOf(el) {
            return el && el.closest ? el.closest("[data-tree-id]") : null;
        }

        function bindRow(row) {
            var handle = row.querySelector("[data-tree-handle]");
            var zone = row.querySelector("[data-tree-row]") || row;
            if (handle) {
                handle.addEventListener("mousedown", function () {
                    row.setAttribute("draggable", "true");
                });
                handle.addEventListener("mouseup", function () {
                    row.removeAttribute("draggable");
                });
            }
            row.addEventListener("dragstart", function (e) {
                if (e.target !== row) {
                    return;
                }
                dragId = row.getAttribute("data-tree-id") || "";
                row.classList.add("tree-dragging");
                if (e.dataTransfer) {
                    e.dataTransfer.effectAllowed = "move";
                    e.dataTransfer.setData("text/plain", dragId);
                }
            });
            row.addEventListener("dragend", function () {
                dragId = "";
                row.removeAttribute("draggable");
                row.classList.remove("tree-dragging");
                clearDrop(rootEl);
            });
            zone.addEventListener("dragover", function (e) {
                var target = rowOf(zone);
                if (!dragId || !target || target.getAttribute("data-tree-id") === dragId) {
                    return;
                }
                e.preventDefault();
                e.stopPropagation();
                if (e.dataTransfer) {
                    e.dataTransfer.dropEffect = "move";
                }
                var rect = zone.getBoundingClientRect();
                clearDrop(rootEl);
                zone.classList.add("tree-drop-" + dropPlace(rect.top, rect.height, e.clientY));
            });
            zone.addEventListener("dragleave", function () {
                zone.classList.remove.apply(zone.classList, DROP_CLASSES);
            });
            zone.addEventListener("drop", function (e) {
                var target = rowOf(zone);
                if (!dragId || !target) {
                    return;
                }
                e.preventDefault();
                e.stopPropagation();
                var rect = zone.getBoundingClientRect();
                var moved = dragId;
                dragId = "";
                clearDrop(rootEl);
                onMove(moved, target.getAttribute("data-tree-id") || "", dropPlace(rect.top, rect.height, e.clientY));
            });
        }
    }

    var MOVE_ARIA = { up: " up", down: " down", "in": " in, under the item above", out: " out, after its parent" };
    // PR-1905: in points right (under the item above), out points left.
    var MOVE_ICONS = { up: "arrow-up", down: "arrow-down", "in": "arrow-right", out: "arrow-left" };

    // moveButtons renders the keyboard alternative for one row as small
    // arrow buttons; the words are the aria-label and the title. name must
    // already be HTML-escaped.
    function moveButtons(moves, name) {
        var html = "";
        for (var i = 0; i < moves.length; i++) {
            var label = "Move " + name + MOVE_ARIA[moves[i]];
            html += '<button type="button" class="tree-move-btn admin-icon-button" data-tree-move="' + moves[i] +
                '" aria-label="' + label + '" title="' + label + '">' + iconSVG(MOVE_ICONS[moves[i]]) + "</button>";
        }
        return html;
    }

    // iconSVG is a decorative icon from the admin sprite.
    function iconSVG(id) {
        return '<svg class="admin-icon" aria-hidden="true" focusable="false"><use href="/admin/icons.svg#' + id + '"></use></svg>';
    }

    var api = {
        moveItem: moveItem,
        moveByKey: moveByKey,
        availableMoves: availableMoves,
        dropPlace: dropPlace,
        changedItems: changedItems,
        flattenTree: flattenTree,
        moveButtons: moveButtons,
        iconSVG: iconSVG,
        bindTreeDrag: bindTreeDrag
    };

    root.ShopandaTreeDrag = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
