// Headless chromium driven over CDP: start it, open one tab, return helpers.
import { spawn } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

export async function openBrowser(stamp, shots) {
  const chromeBin = process.env.CHROME || "/usr/bin/chromium";
  const log = (m) => console.error(`[e2e] ${m}`);
  const chrome = spawn(chromeBin, [
    "--headless=new", "--remote-debugging-port=0", `--user-data-dir=${path.join(os.tmpdir(), `dm-e2e-${stamp}`)}`,
    "--window-size=1600,1000", "--no-first-run", "--disable-extensions", "about:blank",
  ], { stdio: ["ignore", "ignore", "pipe"] });
  const wsUrl = await new Promise((res) => {
    let buf = "";
    chrome.stderr.on("data", (d) => {
      buf += d;
      const m = buf.match(/DevTools listening on (ws:\S+)/);
      if (m) res(m[1]);
    });
  });

  log(`devtools ${wsUrl}`);
  const browser = new WebSocket(wsUrl);
  await new Promise((r) => (browser.onopen = r));
  let id = 0;
  const pending = new Map();
  browser.onmessage = (ev) => {
    const m = JSON.parse(ev.data);
    if (m.id && pending.has(m.id)) { pending.get(m.id)(m); pending.delete(m.id); }
  };
  const send = (method, params = {}, sessionId) => new Promise((res, rej) => {
    const mid = ++id;
    pending.set(mid, (m) => (m.error ? rej(new Error(`${method}: ${m.error.message}`)) : res(m.result)));
    browser.send(JSON.stringify({ id: mid, method, params, sessionId }));
  });
  const { targetId } = await send("Target.createTarget", { url: "about:blank" });
  const { sessionId } = await send("Target.attachToTarget", { targetId, flatten: true });
  const cdp = (m, p) => send(m, p, sessionId);
  await cdp("Emulation.setDeviceMetricsOverride", { width: 1600, height: 1000, deviceScaleFactor: 1, mobile: false });
  await cdp("Runtime.enable");
  const evalJS = async (expr) => {
    const r = await cdp("Runtime.evaluate", { expression: expr, awaitPromise: true, returnByValue: true });
    if (r.exceptionDetails) throw new Error(`${expr}: ${r.exceptionDetails.exception?.description}`);
    return r.result.value;
  };
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  const waitFor = async (expr, ms = 10000) => {
    for (let t = 0; t < ms; t += 100) { if (await evalJS(expr).catch(() => false)) return true; await sleep(100); }
    return false;
  };
  const shot = async (name) => {
    const { data } = await cdp("Page.captureScreenshot", { format: "png" });
    fs.writeFileSync(path.join(shots, `${name}.png`), Buffer.from(data, "base64"));
  };
  const mouse = async (type, x, y, extra = {}) => cdp("Input.dispatchMouseEvent", { type, x, y, button: "left", clickCount: 1, ...extra });
  const click = async (x, y) => { await mouse("mousePressed", x, y); await mouse("mouseReleased", x, y); };
  const clickSel = (sel) => evalJS(`document.querySelector(${JSON.stringify(sel)}).click(), true`);
  const rowPaths = () => evalJS(`[...document.querySelectorAll('#rows tr[data-path]')].map(r => r.dataset.path)`);
  return { browser, chrome, evalJS, sleep, waitFor, shot, mouse, click, clickSel, rowPaths, cdp };
}
