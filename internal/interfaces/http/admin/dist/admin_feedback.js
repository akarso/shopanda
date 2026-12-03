// Admin toasts, alerts, and the confirm dialog. Loaded before admin.js.
(function (root) {
    var MAX_TOASTS = 3;
    var TOAST_MS = 4000;
    var confirmChain = Promise.resolve();

    function esc(str) {
        return String(str == null ? "" : str)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function adminAlertHTML(message, tone) {
        var kind = tone || "info";
        if (kind !== "info" && kind !== "success" && kind !== "warning" && kind !== "danger") {
            kind = "info";
        }
        var role = (kind === "danger" || kind === "warning") ? "alert" : "status";
        return '<p class="admin-alert admin-alert-' + kind + '" role="' + role + '">' + esc(message) + "</p>";
    }

    function button(dialog, value) {
        if (!dialog || typeof dialog.querySelector !== "function") {
            return null;
        }
        return dialog.querySelector('[value="' + value + '"]');
    }

    function paintConfirm(dialog, messageEl, message, options) {
        options = options || {};
        if (messageEl) {
            messageEl.textContent = message == null ? "" : String(message);
        }
        var cancelBtn = button(dialog, "cancel");
        var confirmBtn = button(dialog, "confirm");
        if (cancelBtn) {
            cancelBtn.textContent = options.cancelLabel || "Cancel";
        }
        if (confirmBtn) {
            confirmBtn.textContent = options.confirmLabel || "Confirm";
            if (confirmBtn.classList && typeof confirmBtn.classList.toggle === "function") {
                confirmBtn.classList.toggle("admin-button-danger", options.danger !== false);
            }
        }
    }

    function restoreConfirm(dialog) {
        paintConfirm(dialog, null, "", { danger: false, cancelLabel: "Cancel", confirmLabel: "Confirm" });
    }

    // Escape and dialog.close() leave returnValue untouched. Clear it before
    // showModal so a previous Confirm cannot satisfy the next dialog.
    function openConfirmDialog(dialog, messageEl, message, options) {
        options = options || {};
        paintConfirm(dialog, messageEl, message, options);
        dialog.returnValue = "";
        return new Promise(function (resolve) {
            function finish() {
                dialog.removeEventListener("close", finish);
                var value = dialog.returnValue;
                restoreConfirm(dialog);
                if (value !== "confirm" && value !== "cancel") {
                    value = "";
                }
                resolve(value);
            }
            dialog.addEventListener("close", finish);
            dialog.showModal();
            var cancelBtn = button(dialog, "cancel");
            if (cancelBtn && typeof cancelBtn.focus === "function") {
                cancelBtn.focus();
            }
        });
    }

    function fallbackConfirm(message, options) {
        var browserWindow = root.window;
        var confirmFn = browserWindow && typeof browserWindow.confirm === "function"
            ? browserWindow.confirm
            : null;
        var ok = confirmFn ? !!confirmFn(message) : false;
        if (options && options.raw) {
            // window.confirm has no abort distinct from Cancel. Cancel resolves
            // "" so a missing dialog cannot PUT. OK is the only retarget choice.
            return Promise.resolve(ok ? "confirm" : "");
        }
        return Promise.resolve(ok);
    }

    function confirmAdmin(message, options) {
        options = options || {};
        var run = function () {
            var doc = root.document;
            var dialog = doc && typeof doc.getElementById === "function" ? doc.getElementById("admin-confirm") : null;
            var messageEl = doc && typeof doc.getElementById === "function" ? doc.getElementById("admin-confirm-message") : null;
            if (!dialog || typeof dialog.showModal !== "function" || !messageEl) {
                return fallbackConfirm(message, options);
            }
            return openConfirmDialog(dialog, messageEl, message, options).then(function (value) {
                if (options.raw) {
                    return value;
                }
                return value === "confirm";
            });
        };
        var result = confirmChain.then(run, run);
        confirmChain = result.then(function () {}, function () {});
        return result;
    }

    function showAdminToast(message, tone) {
        var kind = tone || "info";
        if (kind !== "info" && kind !== "success" && kind !== "warning" && kind !== "danger") {
            kind = "info";
        }
        var doc = root.document;
        var host = doc && typeof doc.getElementById === "function" ? doc.getElementById("admin-toasts") : null;
        if (!host || typeof doc.createElement !== "function") {
            return;
        }
        var item = doc.createElement("div");
        item.className = "admin-toast admin-toast-" + kind;
        if (typeof item.setAttribute === "function") {
            item.setAttribute("role", "status");
        }
        var text = doc.createElement("p");
        text.textContent = message == null ? "" : String(message);
        var close = doc.createElement("button");
        close.type = "button";
        close.className = "admin-toast-close";
        close.textContent = "Dismiss";
        if (typeof close.addEventListener === "function") {
            close.addEventListener("click", function () {
                if (item.parentNode && typeof item.parentNode.removeChild === "function") {
                    item.parentNode.removeChild(item);
                }
            });
        }
        item.appendChild(text);
        item.appendChild(close);
        host.appendChild(item);
        while (host.children && host.children.length > MAX_TOASTS) {
            var oldest = host.children[0];
            if (!oldest || !oldest.parentNode) {
                break;
            }
            oldest.parentNode.removeChild(oldest);
        }
        if (kind === "success" || kind === "info") {
            var timer = root.window && typeof root.window.setTimeout === "function" ? root.window.setTimeout : setTimeout;
            timer(function () {
                if (item.parentNode && typeof item.parentNode.removeChild === "function") {
                    item.parentNode.removeChild(item);
                }
            }, TOAST_MS);
        }
    }

    function applySettingsMessage(el, message, isError) {
        if (!el) {
            return;
        }
        if (!message) {
            el.innerHTML = "";
            return;
        }
        if (isError) {
            el.innerHTML = adminAlertHTML(message, "danger");
            return;
        }
        el.innerHTML = "";
        showAdminToast(message, "success");
    }

    var api = {
        adminAlertHTML: adminAlertHTML,
        openConfirmDialog: openConfirmDialog,
        confirmAdmin: confirmAdmin,
        showAdminToast: showAdminToast,
        applySettingsMessage: applySettingsMessage,
        TOAST_MS: TOAST_MS,
        MAX_TOASTS: MAX_TOASTS
    };
    root.ShopandaAdminFeedback = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
