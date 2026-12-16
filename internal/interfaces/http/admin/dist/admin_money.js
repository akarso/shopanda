// Admin money in the currency's own decimals (PR-2204): API amounts are
// minor units (EUR 2 digits, JPY 0, KWD 3). Display uses the browser locale,
// like formatDate. Loaded before admin.js.
(function (root) {
    function currencyCode(currency) {
        return String(currency == null ? "" : currency).trim().toUpperCase();
    }

    // currencyDigits returns the ISO minor-unit digits; 2 for a code Intl
    // does not accept.
    function currencyDigits(currency) {
        try {
            return new Intl.NumberFormat("en", { style: "currency", currency: currencyCode(currency) })
                .resolvedOptions().maximumFractionDigits;
        } catch (e) {
            return 2;
        }
    }

    // formatMoney shows minor units: "$1,234.50", "¥1,235". Without a
    // currency it shows the number with two decimals, as before.
    function formatMoney(amount, currency, locale) {
        var n = Number(amount) || 0;
        var code = currencyCode(currency);
        if (!code) return (n / 100).toFixed(2);
        var digits = currencyDigits(code);
        var major = n / Math.pow(10, digits);
        try {
            return new Intl.NumberFormat(locale, { style: "currency", currency: code }).format(major);
        } catch (e) {
            return code + " " + major.toFixed(digits);
        }
    }

    // toMinorUnits turns an entered major amount ("25.00") into minor units.
    function toMinorUnits(major, currency) {
        return Math.round(Number(major) * Math.pow(10, currencyDigits(currency)));
    }

    // moneyStep is the input step for one minor unit: "0.01", "1", "0.001".
    function moneyStep(currency) {
        var digits = currencyDigits(currency);
        return digits === 0 ? "1" : (1 / Math.pow(10, digits)).toFixed(digits);
    }

    // minorUnitsExample shows by example how to type a price kept in the
    // currency's smallest unit (PR-1906d): "1999 = $19.99", "1999 = ¥1,999".
    // Without a currency: "1999 = 19.99".
    function minorUnitsExample(currency, locale) {
        return "1999 = " + formatMoney(1999, currency, locale);
    }

    var api = {
        currencyDigits: currencyDigits,
        minorUnitsExample: minorUnitsExample,
        formatMoney: formatMoney,
        toMinorUnits: toMinorUnits,
        moneyStep: moneyStep
    };
    root.ShopandaAdminMoney = api;
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
})(typeof globalThis !== "undefined" ? globalThis : this);
