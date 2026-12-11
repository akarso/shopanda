// Show/hide button for every admin password field (PR-1968). Admin pages
// render later through innerHTML, so new fields are picked up by a
// MutationObserver. The field stays type="password" until the button is
// pressed, and goes back to masked when its form is submitted.
(function (factory) {
    var api = factory();
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    if (typeof document !== "undefined" && typeof window !== "undefined") {
        api.bind(document, window);
    }
})(function () {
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
        button.textContent = "Show password";
        button.setAttribute("aria-label", "Show password");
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

    function bind(doc, win) {
        enhanceAll(doc, doc);
        if (!win.MutationObserver || !doc.body) {
            return;
        }
        var observer = new win.MutationObserver(function () {
            enhanceAll(doc, doc);
        });
        observer.observe(doc.body, { childList: true, subtree: true });
    }

    return { enhance: enhance, enhanceAll: enhanceAll, bind: bind };
});
