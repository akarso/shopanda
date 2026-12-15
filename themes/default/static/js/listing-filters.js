// Listing filters in place (PR-1978).
//
// With JS, a click on a filter chip, category, sort, view, pagination link or
// the price form inside a listing fetches the same URL the link has, swaps the
// page content (<main>) and pushes that URL to the history. Back and forward
// load the listing again. Any failure falls back to a normal page load.
//
// The filter panel and the facet groups the shopper opened stay open: after a
// swap, and after a full page load (state kept in sessionStorage).
//
// The server sends the normal full page, so the full-page cache sees nothing
// new. Without JS the links and the form work as plain navigation.
(function (factory) {
    var api = factory();
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    if (typeof document !== "undefined" && typeof window !== "undefined") {
        api.bind(document, window);
    }
})(function () {
    // t is the page's text for msgid (i18n.js, PR-2236), else the msgid.
    function t(msgid, values) {
        return typeof ShopandaI18n !== "undefined" ? ShopandaI18n.t(msgid, values) : msgid;
    }
    var STORE_KEY = "shopanda-listing-filters";
    var REGIONS = ".listing-filters, .listing-toolbar, .pagination, .category-subnav";

    function isPlainClick(event) {
        return !event.defaultPrevented && (event.button === undefined || event.button === 0) &&
            !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey;
    }

    // buildFormURL gives the URL a GET form submission would open.
    function buildFormURL(action, base, entries) {
        var url = new URL(action || base, base);
        var params = new URLSearchParams();
        for (var i = 0; i < entries.length; i++) {
            if (typeof entries[i][1] === "string") {
                params.append(entries[i][0], entries[i][1]);
            }
        }
        url.search = params.toString();
        url.hash = "";
        return url.href;
    }

    // labelText is the visible label of a control without its count badge.
    function labelText(el) {
        var text = "";
        var nodes = el.childNodes || [];
        for (var i = 0; i < nodes.length; i++) {
            if (nodes[i].nodeType === 3) {
                text += nodes[i].nodeValue;
            }
        }
        text = text.trim();
        return text || String(el.textContent || "").trim();
    }

    function groupName(details) {
        var summary = details && details.querySelector("summary");
        return summary ? String(summary.textContent || "").trim() : "";
    }

    function emptyIntents() {
        return { panel: null, open: [], closed: [] };
    }

    function without(list, name) {
        var out = [];
        for (var i = 0; i < list.length; i++) {
            if (list[i] !== name) {
                out.push(list[i]);
            }
        }
        return out;
    }

    // addIntent records that the shopper opened or closed a facet group.
    function addIntent(intents, name, open) {
        if (!name) {
            return intents;
        }
        intents.open = without(intents.open, name);
        intents.closed = without(intents.closed, name);
        (open ? intents.open : intents.closed).push(name);
        return intents;
    }

    // applyIntents opens the groups the shopper opened and closes the ones
    // they closed (never a group with a selected value). The panel opens when
    // panelOpen is true and closes only when closePanel is set.
    function applyIntents(root, intents, panelOpen, closePanel) {
        var panel = root.querySelector(".listing-filters-disclosure");
        if (panel) {
            if (panelOpen === true) {
                panel.setAttribute("open", "");
            } else if (panelOpen === false && closePanel) {
                panel.removeAttribute("open");
            }
        }
        if (!intents) {
            return;
        }
        var groups = root.querySelectorAll("details.facet-group");
        for (var i = 0; i < groups.length; i++) {
            var name = groupName(groups[i]);
            if (intents.open.indexOf(name) >= 0) {
                groups[i].setAttribute("open", "");
            } else if (intents.closed.indexOf(name) >= 0 && !groups[i].querySelector("[aria-current]")) {
                groups[i].removeAttribute("open");
            }
        }
    }

    function readIntents(win) {
        try {
            var raw = win.sessionStorage ? win.sessionStorage.getItem(STORE_KEY) : null;
            var parsed = raw ? JSON.parse(raw) : null;
            if (parsed && Array.isArray(parsed.open) && Array.isArray(parsed.closed)) {
                return { panel: typeof parsed.panel === "boolean" ? parsed.panel : null, open: parsed.open, closed: parsed.closed };
            }
        } catch (e) {
            // Blocked or broken storage: start empty.
        }
        return emptyIntents();
    }

    function writeIntents(win, intents) {
        try {
            if (win.sessionStorage) {
                win.sessionStorage.setItem(STORE_KEY, JSON.stringify(intents));
            }
        } catch (e) {
            // Blocked storage: state lasts for this page only.
        }
    }

    // focusKey remembers which control was used, so the same control in the
    // new content gets focus. Pagination moves focus to the results instead.
    function focusKey(el) {
        if (el.closest(".pagination")) {
            return null;
        }
        var region = el.closest(REGIONS);
        return {
            region: region ? region.className : "",
            group: groupName(el.closest("details.facet-group")),
            text: labelText(el),
        };
    }

    function findFocusTarget(root, key) {
        if (!key) {
            return null;
        }
        var candidates = root.querySelectorAll("a[href], button");
        for (var i = 0; i < candidates.length; i++) {
            var el = candidates[i];
            var region = el.closest(REGIONS);
            if (!region || region.className !== key.region) {
                continue;
            }
            if (groupName(el.closest("details.facet-group")) !== key.group) {
                continue;
            }
            if (labelText(el) === key.text) {
                return el;
            }
        }
        return null;
    }

    function liveRegion(doc) {
        var live = doc.querySelector("[data-listing-live]");
        if (live) {
            return live;
        }
        live = doc.createElement("div");
        live.className = "sr-only";
        live.setAttribute("role", "status");
        live.setAttribute("aria-live", "polite");
        live.setAttribute("data-listing-live", "");
        doc.body.appendChild(live);
        return live;
    }

    function bind(doc, win) {
        var main = doc.querySelector("main#content");
        if (!main || !main.querySelector(".listing-layout") || !win.fetch || !win.DOMParser || !win.history || !win.history.pushState) {
            return null;
        }
        var intents = readIntents(win);
        applyIntents(main, intents, intents.panel === true ? true : null, false);

        var seq = 0;
        var controller = null;

        function remember() {
            writeIntents(win, intents);
        }

        // swap puts the new page's <main> in place. Returns false when the
        // response is not a listing page.
        function swap(html) {
            var parsed = new win.DOMParser().parseFromString(html, "text/html");
            var next = parsed.querySelector("main#content");
            if (!next || !next.querySelector(".listing-layout")) {
                return false;
            }
            var scripts = next.querySelectorAll("script");
            for (var i = 0; i < scripts.length; i++) {
                scripts[i].parentNode.removeChild(scripts[i]);
            }
            var panel = main.querySelector(".listing-filters-disclosure");
            var panelOpen = panel ? !!panel.open : null;
            main.innerHTML = next.innerHTML;
            if (parsed.title) {
                doc.title = parsed.title;
            }
            applyIntents(main, intents, panelOpen, true);
            if (win.htmx && typeof win.htmx.process === "function") {
                win.htmx.process(main);
            }
            var summary = main.querySelector("[data-listing-summary]");
            if (summary) {
                liveRegion(doc).textContent = String(summary.textContent || "").trim();
            }
            return true;
        }

        function moveFocus(key) {
            var target = findFocusTarget(main, key);
            if (target) {
                // A link in a closed menu (sort) cannot take focus: use its summary.
                var hidden = target.closest("details:not([open])");
                var summary = hidden ? hidden.querySelector("summary") : null;
                (summary || target).focus();
                return;
            }
            var results = main.querySelector(".listing-results") || main;
            if (!results.hasAttribute("tabindex")) {
                results.setAttribute("tabindex", "-1");
            }
            results.focus();
            if (!key && typeof results.scrollIntoView === "function") {
                results.scrollIntoView({ block: "start" });
            }
        }

        function load(url, push, key) {
            seq++;
            var mine = seq;
            if (controller) {
                controller.abort();
            }
            controller = typeof win.AbortController === "function" ? new win.AbortController() : null;
            main.setAttribute("aria-busy", "true");
            return win.fetch(url, {
                credentials: "same-origin",
                headers: { Accept: "text/html" },
                signal: controller ? controller.signal : undefined,
            }).then(function (res) {
                var type = res.headers && res.headers.get ? String(res.headers.get("Content-Type") || "") : "";
                if (!res.ok || res.redirected || type.indexOf("text/html") < 0) {
                    throw new Error("listing fetch: unusable response");
                }
                return res.text();
            }).then(function (html) {
                if (mine !== seq) {
                    return;
                }
                if (!swap(html)) {
                    throw new Error("listing fetch: not a listing page");
                }
                main.removeAttribute("aria-busy");
                if (push) {
                    win.history.pushState({ shopandaListing: true }, "", url);
                    moveFocus(key);
                }
            }).catch(function (err) {
                if (mine !== seq || (err && err.name === "AbortError")) {
                    return;
                }
                main.removeAttribute("aria-busy");
                win.location.assign(url);
            });
        }

        doc.addEventListener("click", function (event) {
            var target = event.target;
            if (!target || typeof target.closest !== "function") {
                return;
            }
            var summary = target.closest("summary");
            if (summary && main.contains(summary)) {
                var details = summary.parentNode;
                if (details && details.classList && details.classList.contains("facet-group")) {
                    addIntent(intents, groupName(details), !details.open);
                    remember();
                } else if (details && details.classList && details.classList.contains("listing-filters-disclosure")) {
                    intents.panel = !details.open;
                    remember();
                }
                return;
            }
            var link = target.closest("a[href]");
            if (!link || !main.contains(link) || !link.closest(REGIONS) || !isPlainClick(event)) {
                return;
            }
            if (link.getAttribute("target") || link.hasAttribute("download")) {
                return;
            }
            var url = new URL(link.getAttribute("href"), win.location.href);
            if (url.origin !== win.location.origin) {
                return;
            }
            event.preventDefault();
            var group = link.closest("details.facet-group");
            if (group) {
                addIntent(intents, groupName(group), true);
                remember();
            }
            load(url.href, true, focusKey(link));
        });

        doc.addEventListener("submit", function (event) {
            var form = event.target;
            if (!form || typeof form.closest !== "function" || !form.matches("form[data-range-filter]") || !main.contains(form)) {
                return;
            }
            if (event.defaultPrevented || String(form.getAttribute("method") || "get").toLowerCase() !== "get") {
                return;
            }
            var entries = [];
            new win.FormData(form).forEach(function (value, name) {
                entries.push([name, value]);
            });
            var url = buildFormURL(form.getAttribute("action"), win.location.href, entries);
            event.preventDefault();
            var group = form.closest("details.facet-group");
            if (group) {
                addIntent(intents, groupName(group), true);
                remember();
            }
            load(url, true, { region: "listing-filters", group: groupName(group), text: t("Apply") });
        });

        if (!win.history.state) {
            win.history.replaceState({ shopandaListing: true }, "", win.location.href);
        }
        win.addEventListener("popstate", function (event) {
            if (event.state && event.state.shopandaListing) {
                load(win.location.href, false, null);
            }
        });

        return { load: load, swap: swap, intents: intents };
    }

    return {
        bind: bind,
        buildFormURL: buildFormURL,
        labelText: labelText,
        addIntent: addIntent,
        applyIntents: applyIntents,
        readIntents: readIntents,
        writeIntents: writeIntents,
        isPlainClick: isPlainClick,
    };
});
