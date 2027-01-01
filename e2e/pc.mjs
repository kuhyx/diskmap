// End-to-end check of the PC page in headless chromium over CDP.
// Usage: node e2e/pc.mjs <diskmap-binary> <shots-dir>
// It only reads: the history is the one of this user, which a running
// diskmap-recorder fills. Exit 0 = all pass.
import { spawn } from "node:child_process";
import fs from "node:fs";
import { openBrowser } from "./browser.mjs";

const [bin, shots] = process.argv.slice(2);
if (!bin || !shots) throw new Error("usage: pc.mjs <diskmap-binary> <shots-dir>");
fs.mkdirSync(shots, { recursive: true });
let failed = 0;
const check = (name, ok, detail = "") => { if (!ok) failed++; console.log(`${ok ? "PASS" : "FAIL"} ${name} ${detail}`); };

const stamp = Date.now();
const dm = spawn(bin, ["--pc", "--no-browser", "--port", String(19000 + (stamp % 1000))], { stdio: ["ignore", "pipe", "inherit"] });
const url = await new Promise((res) => dm.stdout.once("data", (d) => res(d.toString().trim())));
const { browser, chrome, cdp, evalJS, mouse, shot, sleep, waitFor } = await openBrowser(stamp, shots);
const drawn = (what) => waitFor(`document.body.dataset.drawn === "${what}"`);

try {
  await cdp("Emulation.setDeviceMetricsOverride", { width: 1366, height: 768, deviceScaleFactor: 1, mobile: false });
  await cdp("Page.navigate", { url });
  check("the page draws the CPU", await drawn("cpu/1h"));
  await waitFor(`document.querySelectorAll("#rows tr").length > 3`);
  check("programs are ranked by CPU", await evalJS(`(() => { const v = [...document.querySelectorAll("#rows tr td:nth-child(2)")].map((t) => parseFloat(t.textContent)); return v.length > 3 && v.every((x, i) => !i || x <= v[i - 1]); })()`));
  for (const part of ["cpu", "mem", "gpu", "net", "disk", "heat"]) {
    await evalJS(`document.querySelector('[data-part="${part}"]').click(), true`);
    check(`${part} draws`, await drawn(`${part}/1h`) && await evalJS(`pcView.bands.length > 0 && document.querySelectorAll("#facts dd").length > 0`));
    check(`${part} fits`, await evalJS(`document.documentElement.scrollWidth <= innerWidth && document.documentElement.scrollHeight <= innerHeight`));
    await shot(`pc-${part}`);
  }
  if (fs.existsSync("/run/diskmap/gpu.json")) {
    await evalJS(`document.querySelector('[data-part="gpu"]').click(), true`);
    check("the GPU has a load", await drawn("gpu/1h") && await evalJS(`pcView.h.s.gpu.mean.some((v) => Number.isFinite(v)) && [...document.querySelectorAll("#facts dt")].some((t) => t.textContent === "Load")`));
  }
  await evalJS(`document.querySelector('button[data-part="cpu"]').click(), true`);
  for (const range of ["1d", "1mo", "1y"]) {
    const from = Date.now();
    await evalJS(`document.querySelector('[data-range="${range}"]').click(), true`);
    const ok = await waitFor(`pcView.h.to - pcView.h.from > ${{ "1d": 8e4, "1mo": 2e6, "1y": 3e7 }[range]} && document.body.dataset.drawn === "cpu/${range}"`);
    check(`${range} loads`, ok && Date.now() - from < 5000, `${Date.now() - from} ms`);
    await shot(`pc-cpu-${range}`);
  }
  await evalJS(`document.querySelector('[data-range="1d"]').click(), true`);
  await waitFor(`pcView.h.to - pcView.h.from < 1e5`);
  const box = await evalJS(`(() => { const r = document.getElementById("chart").getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height }; })()`);
  const y = box.y + box.h / 2;
  await mouse("mouseMoved", box.x + box.w * 0.8, y);
  check("pointing shows the numbers", await waitFor(`!document.getElementById("tip").hidden && document.querySelectorAll("#tip div").length > 1`), await evalJS(`document.getElementById("tip").textContent`));
  await shot("pc-hover");
  await mouse("mousePressed", box.x + box.w * 0.5, y);
  await mouse("mouseMoved", box.x + box.w * 0.7, y);
  await mouse("mouseReleased", box.x + box.w * 0.7, y);
  check("a drag looks closer", await drawn("cpu/zoom") && await evalJS(`Math.abs(pcView.h.to - pcView.h.from - 0.2 * 86400) < 4000`));
  await evalJS(`document.getElementById("back").click(), true`);
  check("back to now", await drawn("cpu/1d"));
  await evalJS(`document.querySelector('button[data-part="procs"]').click(), true`);
  check("processes are listed", await waitFor(`document.querySelectorAll("#rows tr").length > 20`));
  await evalJS(`(() => { const f = document.getElementById("find"); f.value = "diskmap"; f.oninput(); return true; })()`);
  check("find narrows them", await evalJS(`document.querySelectorAll("#rows tr").length`) < 20);
  await shot("pc-procs");
  await evalJS(`document.getElementById("tomap").click(), true`);
  check("the map is one click away", await waitFor(`document.getElementById("topc") && location.pathname === "/"`));
} finally {
  await sleep(100);
  browser?.close?.();
  chrome?.kill?.();
  dm.kill();
}
process.exit(failed ? 1 : 0);
