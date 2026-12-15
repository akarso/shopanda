// Show/hide button for account password fields (PR-1968). The field stays
// type="password" until the button is pressed, and goes back to masked when
// its form is submitted. Without JavaScript no button is shown.
(function (factory) {
    var api = factory();
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    if (typeof document !== "undefined") {
        api.enhanceAll(document, document);
    }
})(function () {
    // t is the page's text for msgid (i18n.js, PR-2236), else the msgid.
    function t(msgid, values) {
        return typeof ShopandaI18n !== "undefined" ? ShopandaI18n.t(msgid, values) : msgid;
    }
    var MARK = "data-password-toggle";
    var SELECTOR = 'input[type="password"]:not([' + MARK + "])";
    var seq = 0;

    function setShown(input, button, shown) {
        input.setAttribute("type", shown ? "text" : "password");
        button.setAttribute("aria-pressed", shown ? "true" : "false");
    }

    // enhance adds the button after the field's label (outside it, so the
    // field's accessible name stays the label text). Returns the button, or
    // null when the field already has one.
    function enhance(doc, input) {
        if (input.hasAttribute(MARK)) {
            return null;
        }
        input.setAttribute(MARK, "");
        if (!input.id) {
            seq++;
            input.id = "password-field-" + seq;
        }
        var button = doc.createElement("button");
        button.setAttribute("type", "button");
        button.className = "password-toggle";
        button.textContent = t("Show password");
        button.setAttribute("aria-label", t("Show password"));
        button.setAttribute("aria-controls", input.id);
        button.setAttribute("aria-pressed", "false");
        button.addEventListener("click", function () {
            setShown(input, button, input.getAttribute("type") === "password");
        });
        if (input.form) {
            input.form.addEventListener("submit", function () {
                setShown(input, button, false);
            });
        }
        var anchor = input.closest("label") || input;
        anchor.parentNode.insertBefore(button, anchor.nextSibling);
        return button;
    }

    function enhanceAll(doc, root) {
        var inputs = root.querySelectorAll(SELECTOR);
        for (var i = 0; i < inputs.length; i++) {
            enhance(doc, inputs[i]);
        }
    }

    return { enhance: enhance, enhanceAll: enhanceAll };
});
