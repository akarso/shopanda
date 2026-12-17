// Shared list status tones. Loaded before admin.js and the list UI scripts.
(function (root) {
    function esc(str) {
        return String(str == null ? "" : str)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;");
    }

    function statusTone(status) {
        var key = String(status || "").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
        if (key === "pending" || key === "draft" || key === "low-stock" || key === "inactive" || key === "on-hold" || key === "refunded" || key === "expired") return "warning";
        if (key === "confirmed" || key === "processing" || key === "running" || key === "queued" || key === "issued") return "accent";
        if (key === "paid" || key === "done" || key === "completed" || key === "shipped" || key === "delivered" || key === "succeeded" || key === "success" || key === "active" || key === "approved" || key === "in-stock" || key === "enabled" || key === "redeemed" || key === "assigned" || key === "live") return "success";
        if (key === "cancelled" || key === "canceled" || key === "failed" || key === "rejected" || key === "out-of-stock" || key === "disabled" || key === "void" || key === "revoked" || key === "exhausted" || key === "error") return "danger";
        return "muted";
    }

    function statusBadge(status, label) {
        var raw = status == null ? "" : String(status);
        var text = label == null ? (raw || "unknown") : String(label);
        var slug = raw.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "") || "unknown";
        return '<span class="badge badge-' + statusTone(slug) + '">' + esc(text) + "</span>";
    }

    function emptyStateCell(colspan, message) {
        return '<tr><td class="empty-state" colspan="' + colspan + '">' + esc(message) + "</td></tr>";
    }

    var api = {
        statusTone: statusTone,
        statusBadge: statusBadge,
        emptyStateCell: emptyStateCell
    };
    root.ShopandaAdminStatus = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
