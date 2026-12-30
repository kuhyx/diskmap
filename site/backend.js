// Browser version: answers the UI's /api calls in the page, with no server.
// The tree is an invented sample or a folder the visitor picks. Nothing here
// can touch a real file: delete only takes items off the kept list.
import { buildTree, fileCount, remove, view } from "./tree.js";

const M = 1024 * 1024;
const SAMPLE = [
  ["videos/holiday-2025.mkv", 4200 * M], ["videos/concert.mp4", 1900 * M], ["videos/clips/cat.mp4", 310 * M],
  ["games/space-miner/assets.pak", 3600 * M], ["games/space-miner/miner.bin", 90 * M],
  ["photos/lake.raw", 48 * M], ["photos/forest.raw", 46 * M], ["photos/city.jpg", 9 * M],
  ["projects/shop/node_modules/big-lib/index.js", 420 * M], ["projects/shop/app.js", 2 * M],
  ["downloads/linux.iso", 2400 * M], ["downloads/old-backup.zip", 1300 * M], ["notes.txt", M / 64],
];

const db = new Promise((res, rej) => {
  const r = indexedDB.open("diskmap", 1);
  r.onupgradeneeded = () => r.result.createObjectStore("kv");
  r.onsuccess = () => res(r.result);
  r.onerror = () => rej(r.error);
});
const kv = async (mode, run) => {
  const tx = (await db).transaction("kv", mode);
  const req = run(tx.objectStore("kv"));
  return new Promise((res, rej) => { tx.oncomplete = () => res(req.result); tx.onerror = () => rej(tx.error); });
};
const save = (s) => kv("readwrite", (o) => o.put(s, "scan")).catch(() => {});
const sample = () => ({ root: buildTree("/sample", SAMPLE), files: SAMPLE.length, ms: 0 });
const ready = kv("readonly", (o) => o.get("scan")).catch(() => null).then((s) => s || sample());

const realFetch = window.fetch.bind(window);
window.fetch = async (url, opts) => {
  const u = new URL(url, location.href);
  if (!u.pathname.startsWith("/api/")) return realFetch(url, opts);
  const scan = await ready;
  const q = u.searchParams;
  if (u.pathname === "/api/progress") {
    return Response.json({ progress: { files: scan.files, bytes: scan.root.size, ms: scan.ms, done: true }, roots: [scan.root.name] });
  }
  if (u.pathname === "/api/tree") {
    const node = view(scan.root, q.get("path"), Number(q.get("depth")), Number(q.get("limit")), Number(q.get("parts")));
    return node ? Response.json(node) : new Response("", { status: 404 });
  }
  const out = JSON.parse(opts.body).paths.map((p) => remove(scan.root, p));
  scan.files = fileCount(scan.root);
  await save(scan);
  return Response.json({ done: true, results: out });
};

async function show(scan) {
  await save(scan);
  history.replaceState(null, "", location.pathname);
  location.reload();
}

const pick = document.getElementById("pick");
document.getElementById("open").onclick = () => pick.click();
document.getElementById("sample").onclick = () => show(sample());
pick.onchange = () => {
  if (!pick.files.length) return;
  const t0 = performance.now();
  // A browser that cannot pick folders hands over loose files, without a path.
  const all = [...pick.files].map((f) => [f.webkitRelativePath || `files/${f.name}`, f.size]);
  const top = all[0][0].split("/")[0];
  const root = buildTree(`/${top}`, all.map(([p, s]) => [p.slice(top.length + 1), s]));
  show({ root, files: all.length, ms: performance.now() - t0 });
};
