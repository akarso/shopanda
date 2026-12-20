const { test } = require("node:test");
const assert = require("node:assert/strict");
const money = require("./dist/admin_money.js");

// PR-2204: amounts are minor units in the currency's own decimals.
test("formatMoney uses the currency's decimals", () => {
    assert.equal(money.formatMoney(123450, "USD", "en-US"), "$1,234.50");
    assert.equal(money.formatMoney(1235, "JPY", "en-US"), "¥1,235");
    assert.equal(money.formatMoney(1234, "KWD", "en-US"), "KWD 1.234");
    assert.equal(money.formatMoney(-200, "EUR", "en-US"), "-€2.00");
    assert.equal(money.formatMoney(2829, "eur", "en-US"), "€28.29");
});

test("formatMoney without a usable currency keeps two decimals", () => {
    assert.equal(money.formatMoney(2829, ""), "28.29");
    assert.equal(money.formatMoney(2829, "EURO"), "EURO 28.29");
});

test("currencyDigits and toMinorUnits follow ISO decimals", () => {
    assert.equal(money.currencyDigits("EUR"), 2);
    assert.equal(money.currencyDigits("JPY"), 0);
    assert.equal(money.currencyDigits("KWD"), 3);
    assert.equal(money.currencyDigits("bad code"), 2);
    assert.equal(money.toMinorUnits("25.00", "EUR"), 2500);
    assert.equal(money.toMinorUnits("1000", "JPY"), 1000);
    assert.equal(money.toMinorUnits("1.234", "KWD"), 1234);
    assert.equal(money.toMinorUnits("0.29", "EUR"), 29);
});

test("moneyStep matches the decimals", () => {
    assert.equal(money.moneyStep("EUR"), "0.01");
    assert.equal(money.moneyStep("JPY"), "1");
    assert.equal(money.moneyStep("KWD"), "0.001");
});

test("a value entered and sent reads back the same", () => {
    for (const [entered, code, shown] of [["25.50", "EUR", "€25.50"], ["1000", "JPY", "¥1,000"], ["1.234", "KWD", "KWD 1.234"]]) {
        assert.equal(money.formatMoney(money.toMinorUnits(entered, code), code, "en-US"), shown);
    }
});

// PR-1906d: price fields explain the smallest unit by example.
test("minorUnitsExample shows 1999 in the currency", () => {
    assert.equal(money.minorUnitsExample("USD", "en-US"), "1999 = $19.99");
    assert.equal(money.minorUnitsExample("JPY", "en-US"), "1999 = ¥1,999");
    assert.equal(money.minorUnitsExample("", "en-US"), "1999 = 19.99");
});
