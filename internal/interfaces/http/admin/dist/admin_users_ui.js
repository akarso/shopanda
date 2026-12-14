// admin_users_ui.js — Settings → Users & Roles: change an admin user's role,
// including demotion to customer (Phase 19 PR-1997).
(function (root) {
    "use strict";

    var ROLES = [
        { value: "admin", label: "Admin" },
        { value: "manager", label: "Manager" },
        { value: "editor", label: "Editor" },
        { value: "support", label: "Support" },
        { value: "customer", label: "Customer (no admin access)" }
    ];

    function escAttr(s) {
        return String(s == null ? "" : s)
            .replace(/&/g, "&amp;")
            .replace(/"/g, "&quot;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;");
    }

    function roleCellHTML(user) {
        var u = user || {};
        var id = escAttr(u.id);
        var html = '<select class="admin-user-role" data-user-id="' + id + '" aria-label="Role for ' + escAttr(u.email || u.id) + '">';
        for (var i = 0; i < ROLES.length; i++) {
            html += '<option value="' + ROLES[i].value + '"' + (ROLES[i].value === u.role ? " selected" : "") + ">" +
                ROLES[i].label + "</option>";
        }
        return html + "</select> " +
            '<button type="button" class="admin-user-role-save" data-user-id="' + id + '">Save role</button>';
    }

    function updateBody(user, role) {
        var u = user || {};
        return {
            first_name: u.first_name || "",
            last_name: u.last_name || "",
            role: role,
            status: u.status || "active"
        };
    }

    function confirmText(user, role) {
        if (role !== "customer") {
            return "";
        }
        return "Remove admin access for " + ((user && (user.email || user.id)) || "this user") +
            "? The account becomes an ordinary customer and is signed out.";
    }

    function findUser(users, id) {
        for (var i = 0; i < users.length; i++) {
            if (users[i] && users[i].id === id) {
                return users[i];
            }
        }
        return null;
    }

    function cssString(s) {
        return String(s).replace(/\\/g, "\\\\").replace(/"/g, '\\"');
    }

    // wire handles "Save role" clicks in grid. deps: api(url, opts) → Promise
    // of the JSON body, confirm(text) → bool or Promise<bool>, onDone(),
    // onError(message).
    function wire(grid, users, deps) {
        var list = Array.isArray(users) ? users : [];
        grid.addEventListener("click", function (ev) {
            var btn = ev && ev.target && ev.target.closest ? ev.target.closest(".admin-user-role-save") : null;
            if (!btn) {
                return Promise.resolve();
            }
            var id = btn.getAttribute("data-user-id");
            var user = findUser(list, id);
            var select = grid.querySelector('select.admin-user-role[data-user-id="' + cssString(id) + '"]');
            if (!user || !select || select.value === user.role) {
                return Promise.resolve();
            }
            var role = select.value;
            var question = confirmText(user, role);
            var asked = question ? Promise.resolve(deps.confirm(question)) : Promise.resolve(true);
            return asked.then(function (ok) {
                if (!ok) {
                    return;
                }
                return save(id, user, role, deps);
            });
        });
    }

    function save(id, user, role, deps) {
        return deps.api("/admin/users/" + encodeURIComponent(id), {
            method: "PUT",
            body: JSON.stringify(updateBody(user, role))
        }).then(function (body) {
            if (body && body.error) {
                deps.onError(body.error.message || "Failed to change the role.");
                return;
            }
            deps.onDone();
        }, function (err) {
            deps.onError((err && err.message) || "Failed to change the role.");
        });
    }

    var PAGE_SIZE = 100; // server cap for GET /admin/users

    // loadAll reads every admin user (role other than customer) page by page
    // from GET /admin/users (PR-2110). Resolves { users } or { error }.
    function loadAll(apiFn) {
        var users = [];
        function next(offset) {
            return apiFn("/admin/users?offset=" + offset + "&limit=" + PAGE_SIZE).then(function (body) {
                if (body && body.error) {
                    return { error: body.error };
                }
                var page = body && body.data && body.data.users;
                if (!Array.isArray(page)) {
                    return { error: { message: "Failed to load users and roles." } };
                }
                users = users.concat(page);
                if (page.length < PAGE_SIZE) {
                    return { users: users };
                }
                return next(offset + PAGE_SIZE);
            });
        }
        return next(0);
    }

    var api = {
        loadAll: loadAll,
        roleCellHTML: roleCellHTML,
        updateBody: updateBody,
        confirmText: confirmText,
        wire: wire
    };

    root.ShopandaAdminUsersUI = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
