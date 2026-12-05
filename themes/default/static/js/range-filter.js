// Listing range filters (PR-1335; was inline in _listing_filters.html).
// Keeps the two sliders and the From/To fields in step and submits the form
// when a slider is released. The form works without this script.
(function () {
    document.querySelectorAll("[data-range-filter]").forEach(function (form) {
        var minRange = form.querySelector("[data-range='min']");
        var maxRange = form.querySelector("[data-range='max']");
        var minNum = form.querySelector("[data-range-number='min']");
        var maxNum = form.querySelector("[data-range-number='max']");
        if (!minRange || !maxRange || !minNum || !maxNum) { return; }
        function sync(changed) {
            var lo = Number(minRange.value);
            var hi = Number(maxRange.value);
            if (lo > hi) {
                if (changed === minRange) { maxRange.value = minRange.value; }
                else { minRange.value = maxRange.value; }
            }
            minNum.value = minRange.value;
            maxNum.value = maxRange.value;
        }
        function submit() {
            if (form.requestSubmit) { form.requestSubmit(); return; }
            form.submit();
        }
        minRange.addEventListener("input", function () { sync(minRange); });
        maxRange.addEventListener("input", function () { sync(maxRange); });
        minRange.addEventListener("change", submit);
        maxRange.addEventListener("change", submit);
    });
})();
