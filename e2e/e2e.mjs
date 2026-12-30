// End-to-end check of the diskmap UI in headless chromium over CDP.
// Usage: node e2e/e2e.mjs <diskmap-binary> <shots-dir>
// Builds a scratch fixture under ~/.cache/diskmap-e2e, drives the real UI
// (list, breadcrumb, treemap hover/click, selection, cancel, trash,
// permanent delete, partial failure) and saves screenshots. CHROME=<path>
// picks the browser binary (default /usr/bin/chromium). Items it trashes
// are removed from ~/.local/share/Trash again at the end. Exit 0 = all pass.
import { spawn } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { openBrowser } from "./browser.mjs";
import { copyChecks } from "./copy.mjs";
import { openChecks } from "./open.mjs";
import { makeFixture } from "./fixture.mjs";
import { shieldChecks } from "./shield.mjs";

const [bin, shots] = process.argv.slice(2);
if (!bin || !shots) throw new Error("usage: e2e.mjs <diskmap-binary> <shots-dir>");
fs.mkdirSync(shots, { recursive: true });

const stamp = Date.now();
const trashFiles = path.join(os.homedir(), ".local", "share", "Trash", "files");
const trashInfo = path.join(os.homedir(), ".local", "share", "Trash", "info");
const fixture = makeFixture(stamp);
const { root, photos, fakeDir, fakePk } = fixture;

const results = [];
const check = (name, ok, detail = "") => {
  results.push({ name, ok });
  console.log(`${ok ? "PASS" : "FAIL"} ${name} ${detail}`);
};

const port = 18000 + (stamp % 1000);
const dm = spawn(bin, ["--root", root, "--port", String(port), "--no-browser"], {
  stdio: ["ignore", "pipe", "inherit"], env: { ...process.env, DISKMAP_PKEXEC: fakePk, PATH: `${fakeDir}:${process.env.PATH}` },
});
const url = await new Promise((res) => dm.stdout.once("data", (d) => res(d.toString().trim())));
console.error(`[e2e] diskmap at ${url}`);
const page = await openBrowser(stamp, shots);
const { browser, chrome, evalJS, sleep, waitFor, shot, mouse, click, clickSel, rowPaths, cdp } = page;
const exists = (p) => fs.existsSync(p);

try {
  await cdp("Page.navigate", { url });
  check("C3 progress ends in finished state", await waitFor(`document.body.dataset.done === "1" && !document.getElementById("ok").hidden`));
  await waitFor(`document.querySelectorAll('#rows tr').length > 0`);
  await shot("c4-list-and-map");

  const sizes = await evalJS(`[...document.querySelectorAll('#rows tr[data-path]')].map(r => r.querySelector('.size').textContent)`);
  const paths = await rowPaths();
  const bars = await evalJS(`[...document.querySelectorAll('#rows td.share progress')].map(d => [d.value, d.getBoundingClientRect().width])`);
  check("C4 size bars proportional", bars[0][1] > 100 && Math.abs(bars[1][0] / bars[0][0] - 1949696 / 7892992) < 0.05, JSON.stringify(bars));
  check("C4 list biggest first", paths[0] === path.join(root, "videos") && paths[1] === path.join(root, photos), JSON.stringify(sizes));

  await evalJS(`document.querySelector('#rows tr[data-path="${path.join(root, "videos")}"]').click(), true`);
  await waitFor(`document.body.dataset.path === ${JSON.stringify(path.join(root, "videos"))}`);
  const vk = await rowPaths();
  check("C5 click folder shows children biggest first", vk[0].endsWith("a.mkv") && vk[1].endsWith("b.mkv") && vk[2].endsWith("clips"), JSON.stringify(vk));
  const crumbs = await evalJS(`[...document.querySelectorAll('#crumbs button')].map(b => b.dataset.path)`);
  await shot("c5-drilled");
  await evalJS(`document.querySelector('#crumbs button[data-path="${root}"]').click(), true`);
  check("C5 breadcrumb goes back up", crumbs.includes(root) && await waitFor(`document.body.dataset.path === ${JSON.stringify(root)}`));

  // Treemap: hover the photos rect, read the tooltip, click to drill in.
  const box = await evalJS(`(() => { const c = document.getElementById('map').getBoundingClientRect();
    const r = window.diskmapState.rects.find(r => r.node && r.node.path === ${JSON.stringify(path.join(root, photos))});
    return { x: c.left + r.x + r.w / 2, y: c.top + r.y + 8, area: r.w * r.h }; })()`);
  await mouse("mouseMoved", box.x, box.y);
  await sleep(150);
  const tip = await evalJS(`document.getElementById('tip').hidden ? '' : document.getElementById('tip').textContent`);
  check("C6 hover shows path and size", tip.includes(path.join(root, photos)) && /MiB|KiB/.test(tip), tip);
  await shot("c6-treemap-hover");
  const areas = await evalJS(`window.diskmapState.rects.filter(r => r.depth === 0 && r.node).map(r => [r.node.size, r.w * r.h])`);
  const ratio = areas.map(([s, a]) => a / s);
  check("C6 rect area proportional to size", Math.max(...ratio) / Math.min(...ratio) < 1.02, JSON.stringify(areas));
  await click(box.x, box.y);
  check("C6 click drills into folder", await waitFor(`document.body.dataset.path === ${JSON.stringify(path.join(root, photos))}`));
  check("C6 the tooltip does not stay over the new map", await evalJS(`document.getElementById("tip").hidden`));
  await evalJS(`document.querySelector('#crumbs button[data-path="${root}"]').click(), true`);
  await waitFor(`document.body.dataset.path === ${JSON.stringify(root)}`);

  await copyChecks(fixture, page, { url, check });

  await openChecks(fixture, page, { check });

  // Selection + cancel.
  const tName = path.join(root, `trash-me-${stamp}.bin`);
  const okName = path.join(root, `ok-${stamp}.bin`);
  const sel = (p) => evalJS(`document.querySelector('#rows tr[data-path="${p}"] input').click(), true`);
  await sel(tName); await sel(path.join(root, photos));
  const selInfo = await evalJS(`[document.getElementById('sel').hidden, document.getElementById('selcount').textContent, document.getElementById('selsize').textContent]`);
  check("C7 selection shows total and delete button", !selInfo[0] && selInfo[1] === "2" && /^2\.\d+ MiB$/.test(selInfo[2]), JSON.stringify(selInfo));
  await shot("c7-selection");
  await clickSel("#del");
  const listed = await evalJS(`[document.getElementById('confirm').open, document.querySelectorAll('#clist li').length, document.getElementById('ctotal').textContent]`);
  await shot("c8-confirm");
  await clickSel("#cancel");
  check("C8 confirm lists paths + total; cancel removes nothing",
    listed[0] && listed[1] === 2 && listed[2] === selInfo[2] && exists(tName) && exists(path.join(root, photos, "x.jpg")), JSON.stringify(listed));

  // Trash.
  await clickSel("#del");
  await clickSel("#dotrash");
  await waitFor(`!document.querySelector('#rows tr[data-path="${tName}"]')`);
  await shot("c9-trashed");
  check("C9 success needs no dialog", !(await evalJS(`!!document.querySelector('dialog[open]')`)));
  const gone = !(await rowPaths()).includes(tName) && !(await rowPaths()).includes(path.join(root, photos));
  const inTrash = exists(path.join(trashFiles, path.basename(tName))) && fs.existsSync(path.join(trashInfo, `${path.basename(tName)}.trashinfo`))
    && fs.readFileSync(path.join(trashInfo, `${path.basename(tName)}.trashinfo`), "utf8").includes(`Path=${tName}`);
  check("C9 trash: gone from list, in ~/.local/share/Trash with trashinfo", gone && !exists(tName) && inTrash);
  check("S10 own file: no shield state", !(await evalJS(`document.getElementById('confirm').classList.contains('shield')`)));

  // Permanent: first press arms, second deletes.
  const totals = () => evalJS(`[Number(document.getElementById("pfiles").textContent.replace(/\\D/g, "")), document.getElementById("pbytes").textContent]`);
  const drops = async (from, files) => {
    await waitFor(`Number(document.getElementById("pfiles").textContent.replace(/\\D/g, "")) === ${from[0] - files}`);
    const now = await totals();
    return [now[0] === from[0] - files && now[1] !== from[1], `${from.join(", ")} -> ${now.join(", ")}`];
  };
  let was = await totals();
  const pName = path.join(root, `perm-me-${stamp}.bin`);
  await sel(pName);
  await clickSel("#del");
  await clickSel("#perm");
  const armed = await evalJS(`document.getElementById('confirm').classList.contains('armed') && document.getElementById('confirm').open`);
  await shot("c10-perm-armed");
  const stillThere = exists(pName);
  await clickSel("#perm");
  await waitFor(`!document.querySelector('#rows tr[data-path="${pName}"]')`);
  check("C10 permanent needs second press; gone and not in trash", armed && stillThere && !exists(pName) && !exists(path.join(trashFiles, path.basename(pName))));
  check("C10 file and byte totals in the header drop", ...await drops(was, 1));

  // A shred too big to be instant: the row goes at once, the header shows the
  // progress until the disk is done, and the page then shows the new total.
  const many = path.join(root, "many");
  was = await totals();
  await sel(many);
  await clickSel("#del");
  await clickSel("#perm");
  const big = await evalJS(`new Promise((res) => {
    const seen = { values: [] };
    const wipe = document.getElementById("wipe"), bar = document.getElementById("wbar");
    const inMap = () => window.diskmapState.map.kids.some((k) => k.path === ${JSON.stringify(many)});
    const t0 = performance.now();
    document.getElementById("perm").click();
    const tick = () => {
      const t = Math.round(performance.now() - t0);
      const row = document.querySelector('#rows tr[data-path="${many}"]');
      if (seen.rowGone === undefined && (!row || row.hidden)) seen.rowGone = t;
      if (seen.mapGone === undefined && !inMap()) seen.mapGone = t;
      if (!wipe.hidden) { seen.shown ??= t; seen.text = document.getElementById("wcount").textContent; if (bar.hasAttribute("value")) seen.values.push(bar.value / bar.max); }
      if ((seen.shown !== undefined && wipe.hidden) || t > 20000) { seen.end = t; res(seen); } else requestAnimationFrame(tick);
    };
    tick();
  })`);
  const rising = big.values.every((v, i) => i === 0 || v >= big.values[i - 1]);
  check("C12 big shred: row and map box gone in under 100 ms", big.rowGone < 100 && big.mapGone < 100, `row ${big.rowGone} ms, map ${big.mapGone} ms`);
  check("C12 big shred: progress shown until the disk is done", big.shown < 200 && big.values.length > 0 && rising && !exists(many),
    JSON.stringify({ shown: big.shown, end: big.end, steps: new Set(big.values).size, text: big.text }));

  check("C12 big shred: file and byte totals in the header drop", ...await drops(was, 40000));

  await shieldChecks(fixture, page, { sel, check, exists });

  // Partial failure that is not permission denied: no shield.
  const vName = path.join(root, `vanish-${stamp}.bin`);
  await sel(vName); await sel(okName);
  fs.rmSync(vName);
  await clickSel("#del");
  await clickSel("#dotrash");
  await waitFor(`document.getElementById('results').open`);
  const rs = await evalJS(`[...document.querySelectorAll('#rlist li')].map(l => l.dataset.ok + ' ' + l.textContent)`);
  await shot("c11-partial-failure");
  check("C11 non-permission failure: error icon, no shield; other item handled",
    !(await evalJS(`document.getElementById('confirm').open`))
    && rs.some((r) => r.startsWith("0") && r.includes(path.basename(vName))) && rs.some((r) => r.startsWith("1") && r.includes(path.basename(okName)))
    && !exists(okName), JSON.stringify(rs));
  await clickSel("#rclose");

  // The server dies: the row must come back, not look deleted.
  const videos = path.join(root, "videos");
  dm.kill();
  await sleep(200);
  await sel(videos);
  await clickSel("#del");
  await clickSel("#dotrash");
  await waitFor(`document.getElementById('results').open`);
  check("C13 no server: error shown, row, map box and selection back", exists(videos)
    && await evalJS(`window.diskmapState.map.kids.some((k) => k.path === ${JSON.stringify(videos)})`)
    && await evalJS(`(() => { const r = document.querySelector('#rows tr[data-path="${videos}"]'); return !!r && !r.hidden && r.getAttribute("aria-selected") === "true"; })()`));

  const errs = await evalJS(`document.body.innerText.includes('[object Object]') || document.body.innerText.includes('undefined')`);
  check("no [object Object]/undefined in page", !errs);
} finally {
  // Remove only trash entries whose trashinfo points into this fixture.
  for (const info of fs.existsSync(trashInfo) ? fs.readdirSync(trashInfo) : []) {
    const body = fs.readFileSync(path.join(trashInfo, info), "utf8");
    if (!body.includes(`Path=${root}/`)) continue;
    fs.rmSync(path.join(trashFiles, info.replace(/\.trashinfo$/, "")), { recursive: true, force: true });
    fs.rmSync(path.join(trashInfo, info), { force: true });
  }
  fs.chmodSync(path.join(root, "locked"), 0o755);
  fs.rmSync(root, { recursive: true, force: true });
  fs.rmSync(fakeDir, { recursive: true, force: true });
  browser.close();
  chrome.kill();
  dm.kill();
}
const failed = results.filter((r) => !r.ok).length;
console.log(`${results.length - failed}/${results.length} passed`);
process.exit(failed ? 1 : 0);
