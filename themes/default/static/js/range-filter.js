// Listing range filters (PR-1335; was inline in _listing_filters.html).
// Keeps the two sliders and the From/To fields in step and submits the form
// when a slider is released. The form works without this script.
// Listens on the document (PR-1978) so a filter panel swapped in place by
// listing-filters.js keeps working.
(function () {
    function slider(event) {
        var input = event.target;
        if (!input || !input.matches || !input.matches("[data-range-filter] [data-range]")) { return null; }
        var form = input.closest("[data-range-filter]");
        var p = {
            minRange: form.querySelector("[data-range='min']"),
            maxRange: form.querySelector("[data-range='max']"),
            minNum: form.querySelector("[data-range-number='min']"),
            maxNum: form.querySelector("[data-range-number='max']")
        };
        if (!p.minRange || !p.maxRange || !p.minNum || !p.maxNum) { return null; }
        return { input: input, form: form, p: p };
    }
    document.addEventListener("input", function (event) {
        var s = slider(event);
        if (!s) { return; }
        var p = s.p;
        if (Number(p.minRange.value) > Number(p.maxRange.value)) {
            if (s.input === p.minRange) { p.maxRange.value = p.minRange.value; }
            else { p.minRange.value = p.maxRange.value; }
        }
        p.minNum.value = p.minRange.value;
        p.maxNum.value = p.maxRange.value;
    });
    document.addEventListener("change", function (event) {
        var s = slider(event);
        if (!s) { return; }
        if (s.form.requestSubmit) { s.form.requestSubmit(); return; }
        s.form.submit();
    });
})();
