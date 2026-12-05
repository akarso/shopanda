"use strict";

const { spawn } = require("node:child_process");
const fs = require("node:fs");
const http = require("node:http");
const os = require("node:os");
const path = require("node:path");

const pageURL = process.env.PAGE_URL;
const chromePath = process.env.CHROME_PATH;
if (!pageURL || !chromePath) {
    console.error("PAGE_URL and CHROME_PATH are required");
    process.exit(1);
}

function httpJSON(method, url) {
    return new Promise((resolve, reject) => {
        const req = http.request(url, { method }, (res) => {
            const chunks = [];
            res.on("data", (chunk) => chunks.push(chunk));
            res.on("end", () => {
                const body = Buffer.concat(chunks).toString("utf8");
                if (res.statusCode < 200 || res.statusCode >= 300) {
                    reject(new Error(method + " " + url + " -> " + res.statusCode + " " + body));
                    return;
                }
                resolve(body ? JSON.parse(body) : null);
            });
        });
        req.on("error", reject);
        req.end();
    });
}

function waitForMatch(stream, pattern) {
    return new Promise((resolve, reject) => {
        let buf = "";
        const onData = (chunk) => {
            buf += chunk.toString("utf8");
            const match = buf.match(pattern);
            if (match) {
                stream.off("data", onData);
                resolve(match);
            }
        };
        stream.on("data", onData);
        stream.on("end", () => reject(new Error("chrome exited before " + pattern)));
    });
}

async function main() {
    const profile = fs.mkdtempSync(path.join(os.tmpdir(), "shopanda-minicart-"));
    const chrome = spawn(chromePath, [
        "--headless=new",
        "--disable-gpu",
        "--no-first-run",
        "--no-default-browser-check",
        "--disable-dev-shm-usage",
        "--remote-debugging-port=0",
        "--remote-allow-origins=*",
        "--user-data-dir=" + profile,
        "about:blank",
    ], { stdio: ["ignore", "ignore", "pipe"] });
    let settled = false;
    const killChrome = () => {
        if (!settled) {
            settled = true;
            chrome.kill("SIGKILL");
        }
        fs.rmSync(profile, { recursive: true, force: true });
    };
    try {
        const match = await waitForMatch(chrome.stderr, /DevTools listening on ws:\/\/127\.0\.0\.1:(\d+)\//);
        const port = match[1];
        const targets = await httpJSON("GET", "http://127.0.0.1:" + port + "/json/list");
        const page = targets.find((target) => target.type === "page");
        if (!page || !page.webSocketDebuggerUrl) {
            throw new Error("chrome did not expose a page target");
        }
        const result = await drive(page.webSocketDebuggerUrl, pageURL);
        if (result !== "ok") {
            throw new Error("reopen check returned " + result);
        }
    } finally {
        killChrome();
    }
}

function drive(wsURL, url) {
    const ws = new WebSocket(wsURL);
    let next = 0;
    const pending = new Map();
    const events = [];

    function send(method, params, sessionId) {
        const id = ++next;
        const message = { id, method };
        if (params) {
            message.params = params;
        }
        if (sessionId) {
            message.sessionId = sessionId;
        }
        return new Promise((resolve, reject) => {
            pending.set(id, { resolve, reject });
            ws.send(JSON.stringify(message));
        });
    }

    function waitEvent(method) {
        const existing = events.find((event) => event.method === method);
        if (existing) {
            return Promise.resolve(existing);
        }
        return new Promise((resolve) => {
            const timer = setInterval(() => {
                const found = events.find((event) => event.method === method);
                if (found) {
                    clearInterval(timer);
                    resolve(found);
                }
            }, 10);
        });
    }

    return new Promise((resolve, reject) => {
        const timer = setTimeout(() => reject(new Error("chrome devtools timed out")), 20000);
        ws.addEventListener("message", (ev) => {
            const message = JSON.parse(ev.data);
            if (message.id && pending.has(message.id)) {
                const waiter = pending.get(message.id);
                pending.delete(message.id);
                if (message.error) {
                    waiter.reject(new Error(JSON.stringify(message.error)));
                } else {
                    waiter.resolve(message.result);
                }
                return;
            }
            if (message.method) {
                events.push(message);
            }
        });
        ws.addEventListener("error", () => reject(new Error("devtools websocket failed")));
        ws.addEventListener("open", async () => {
            try {
                await send("Page.enable");
                await send("Runtime.enable");
                await send("Emulation.setDeviceMetricsOverride", {
                    width: 1280,
                    height: 800,
                    deviceScaleFactor: 1,
                    mobile: false,
                });
                const loaded = waitEvent("Page.loadEventFired");
                await send("Page.navigate", { url });
                await loaded;
                const evaluated = await send("Runtime.evaluate", {
                    awaitPromise: true,
                    returnByValue: true,
                    expression: `(async () => {
                        const count = async () => {
                            const response = await fetch("/count");
                            const body = await response.json();
                            return body.n;
                        };
                        const waitFor = async (want) => {
                            for (let i = 0; i < 40; i++) {
                                if (await count() === want) {
                                    return;
                                }
                                await new Promise((resolve) => setTimeout(resolve, 50));
                            }
                            throw new Error("mini-cart requests stayed at " + await count() + ", want " + want);
                        };
                        if (!window.htmx) {
                            throw new Error("htmx did not load");
                        }
                        if (await count() !== 0) {
                            throw new Error("mini-cart fetched while the preview was closed");
                        }
                        document.querySelector(".cart-widget__toggle").click();
                        await waitFor(1);
                        document.querySelector(".cart-widget__toggle").click();
                        document.body.dispatchEvent(new Event("cart-updated"));
                        await new Promise((resolve) => setTimeout(resolve, 250));
                        if (await count() !== 1) {
                            throw new Error("cart-updated fetched while the preview was closed");
                        }
                        document.querySelector(".cart-widget__toggle").click();
                        await waitFor(2);
                        return "ok";
                    })()`,
                });
                clearTimeout(timer);
                if (evaluated.exceptionDetails) {
                    reject(new Error(JSON.stringify(evaluated.exceptionDetails)));
                    return;
                }
                resolve(evaluated.result && evaluated.result.value);
            } catch (err) {
                clearTimeout(timer);
                reject(err);
            }
        });
    });
}

main().catch((err) => {
    console.error(err && err.stack ? err.stack : err);
    process.exit(1);
});
