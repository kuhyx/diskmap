// diskmap UI: biggest-first list + squarified treemap; delete.js deletes.
// Plain ES module, no build step: the Go binary embeds this file as is.

import { $, TOKEN, api, fmtBytes, fmtNum, state } from "./base.js";
import { setupCopy } from "./copy.js";
import { setupDelete } from "./delete.js";
import { openPath, setupOpen } from "./open.js";
import { chainName, colorFor, layout, target } from "./treemap.js";

// ---- progress -------------------------------------------------------------

async function showProgress() {
  const res = await api("/api/progress");
  const p = res.progress;
  state.canOpen = !!res.open;
  $("opendir").hidden = !state.canOpen;
  $("pfiles").textContent = fmtNum(p.files);
  $("pbytes").textContent = fmtBytes(p.bytes);
  $("ptime").textContent = `${(p.ms / 1000).toFixed(1)} s`;
  return res;
}

async function pollProgress() {
  for (;;) {
    const { progress: p, roots } = await showProgress();
    if (p.done) {
      $("spin").hidden = true;
      $("ok").hidden = false;
      document.body.dataset.done = "1";
      return roots;
    }
    await new Promise((r) => setTimeout(r, 250));
  }
}

// ---- navigation -----------------------------------------------------------

function go(path) {
  state.path = path;
  history.replaceState(null, "", `#${encodeURIComponent(path)}`);
  render();
}

function parentOf(path, roots) {
  if (roots.includes(path)) return roots.length > 1 ? "" : path;
  const i = path.lastIndexOf("/");
  return i <= 0 ? "/" : path.slice(0, i);
}

function crumbs(path, roots) {
  const nav = $("crumbs");
  nav.replaceChildren();
  const root = roots.filter((r) => path === r || path.startsWith(r === "/" ? "/" : `${r}/`))
    .sort((a, b) => b.length - a.length)[0];
  const parts = [];
  if (roots.length > 1) parts.push(["⌂", ""]);
  if (root !== undefined) {
    parts.push([root, root]);
    let acc = root;
    for (const seg of path.slice(root.length).split("/").filter(Boolean)) {
      acc = acc === "/" ? `/${seg}` : `${acc}/${seg}`;
      parts.push([seg, acc]);
    }
  }
  parts.forEach(([label, target], i) => {
    if (i > 0) {
      const s = document.createElement("span");
      s.className = "sep";
      s.textContent = "›";
      s.setAttribute("aria-hidden", "true");
      nav.append(s);
    }
    const b = document.createElement("button");
    b.className = "btn-quiet btn-small";
    b.textContent = label;
    b.dataset.path = target;
    b.onclick = () => go(target);
    nav.append(b);
  });
}

// ---- list -----------------------------------------------------------------

// The name is a button, so the keys open what a click on the row opens (its
// click bubbles to the row) and the menu key finds its path.
function nameButton(td, name) {
  const b = document.createElement("button");
  b.className = "btn-quiet name-btn";
  b.append(...td.childNodes, name);
  return b;
}

// A rebuilt list or path drops the focus: put it back where it was, else on
// the first item.
function keepFocus() {
  const old = document.activeElement;
  if (!old?.closest("#rows, #crumbs, #up")) return () => {};
  const path = old.closest("#rows [data-path]")?.dataset.path;
  return () => {
    if (old.isConnected && !old.disabled) return;
    const rows = [...$("rows").children];
    const row = rows.find((tr) => tr.dataset.path === path) ?? rows[0];
    (row?.querySelector(".name-btn") ?? $("up")).focus();
  };
}

const ICON_DIR = '<svg class="dir" viewBox="0 0 24 24"><path d="M10 4H4a2 2 0 00-2 2v12a2 2 0 002 2h16a2 2 0 002-2V8a2 2 0 00-2-2h-8z"/></svg>';
const ICON_FILE = '<svg viewBox="0 0 24 24"><path d="M14 2H6a2 2 0 00-2 2v16a2 2 0 002 2h12a2 2 0 002-2V8zm-1 7V3.5L18.5 9z"/></svg>';
const ICON_LOCK = '<svg viewBox="0 0 24 24" aria-label="Unreadable"><path d="M18 8h-1V6A5 5 0 007 6v2H6a2 2 0 00-2 2v10a2 2 0 002 2h12a2 2 0 002-2V10a2 2 0 00-2-2zM9 6a3 3 0 016 0v2H9z"/></svg>';

function renderList(node) {
  const tbody = $("rows");
  tbody.replaceChildren();
  const max = node.kids?.[0]?.size || 1;
  for (const k of node.kids || []) {
    // The row of a chain counts all of its first folder, but stands for the
    // folder at its end: that is what a click, a tick or a copy takes.
    const t = target(k);
    const tr = document.createElement("tr");
    tr.dataset.path = t.path;
    tr.classList.add("tap");
    tr.setAttribute("aria-selected", state.sel.has(t.path));
    if (state.failed.has(t.path)) tr.classList.add("failed");
    const chk = document.createElement("input");
    chk.type = "checkbox";
    chk.checked = state.sel.has(t.path);
    chk.setAttribute("aria-label", `Select ${t.path}`);
    chk.onclick = (ev) => { ev.stopPropagation(); toggleSel(t); };
    const cells = [
      ["chk", chk],
      ["size", fmtBytes(k.size)],
      ["share", `<progress value="${Math.max(0.5, (100 * k.size) / max)}" max="100" aria-label="Share of the biggest"></progress>`],
      ["name", (k.dir ? ICON_DIR : ICON_FILE) + (k.err ? ICON_LOCK : "")],
      ["count", k.dir ? fmtNum(k.count) : ""],
    ];
    for (const [cls, content] of cells) {
      const td = document.createElement("td");
      td.className = cls;
      if (content instanceof Node) td.append(content);
      else if (cls === "size" || cls === "count") td.textContent = content;
      else td.innerHTML = content;
      if (cls === "name") td.replaceChildren(nameButton(td, chainName(k)));
      tr.append(td);
    }
    tr.onmousedown = (ev) => { if (ev.detail > 1) ev.preventDefault(); }; // fast clicks must not mark the name
    tr.onclick = (ev) => {
      if (ev.ctrlKey || ev.metaKey || k.mount || (!k.dir && !state.canOpen)) { toggleSel(t); return; }
      for (const other of tbody.children) other.classList.toggle("hit", other === tr);
      if (k.dir) go(t.path);
      else if (ev.detail < 2) openPath(k.path); // fast clicks down the folders must not open a file
    };
    tbody.append(tr);
  }
  if (node.more) {
    const tr = document.createElement("tr");
    const td = document.createElement("td");
    td.colSpan = 5;
    td.className = "more";
    td.textContent = `+${fmtNum(node.more)} · ${fmtBytes(node.moreSize)}`;
    tr.append(td);
    tbody.append(tr);
  }
}

// ---- selection ------------------------------------------------------------

function toggleSel(e) {
  if (state.sel.has(e.path)) state.sel.delete(e.path);
  else state.sel.set(e.path, e.size);
  syncSel();
}

function syncSel() {
  // An item inside a selected folder is already covered; count it once.
  const paths = [...state.sel.keys()];
  let total = 0;
  for (const p of paths) {
    if (!paths.some((q) => q !== p && p.startsWith(q === "/" ? "/" : `${q}/`))) total += state.sel.get(p);
  }
  $("sel").hidden = state.sel.size === 0;
  $("selcount").textContent = fmtNum(state.sel.size);
  $("selsize").textContent = fmtBytes(total);
  for (const tr of $("rows").children) {
    const on = state.sel.has(tr.dataset.path);
    if (tr.dataset.path) tr.setAttribute("aria-selected", on);
    const c = tr.querySelector("input");
    if (c) c.checked = on;
  }
  drawMap();
  return total;
}

// ---- treemap --------------------------------------------------------------

function drawMap() {
  const canvas = $("map");
  const dpr = window.devicePixelRatio || 1;
  const { width, height } = canvas.getBoundingClientRect();
  canvas.width = Math.round(width * dpr);
  canvas.height = Math.round(height * dpr);
  const ctx = canvas.getContext("2d");
  ctx.scale(dpr, dpr);
  ctx.fillStyle = "#211D1B";
  ctx.fillRect(0, 0, width, height);
  setHover(null);
  state.rects = [];
  if (!state.map) return;
  layout(state.map, 0, 0, width, height, 0, state.rects);
  ctx.font = "13px system-ui, sans-serif";
  ctx.textBaseline = "top";
  for (const r of state.rects) {
    const k = r.node;
    ctx.fillStyle = !k ? "#463E3A" : k.dir ? (r.depth % 2 ? "#38312E" : "#2B2624") : colorFor(k.name);
    ctx.fillRect(r.x, r.y, r.w, r.h);
    ctx.strokeStyle = "#211D1B";
    ctx.lineWidth = 1;
    ctx.strokeRect(r.x + 0.5, r.y + 0.5, r.w - 1, r.h - 1);
    if (k && !r.bare && (k.dir ? r.head : r.w > 50 && r.h > 18)) {
      ctx.save();
      ctx.beginPath();
      ctx.rect(r.x, r.y, r.w, r.h);
      ctx.clip();
      ctx.fillStyle = k.dir ? "#ECEAE9" : "#211D1B";
      ctx.fillText(chainName(k), r.x + 4, r.y + 4);
      ctx.restore();
    }
  }
  // Picked boxes last: the files in a folder would paint over its frame.
  ctx.strokeStyle = "#B8862E";
  ctx.lineWidth = 3;
  for (const r of state.rects) {
    if (r.node && state.sel.has(r.node.path)) ctx.strokeRect(r.x + 1.5, r.y + 1.5, r.w - 3, r.h - 3);
  }
}

// setHover frames a box with an element over the canvas, so moving the mouse
// never repaints thousands of boxes. Without a box the tooltip goes too.
function setHover(r) {
  state.hover = r;
  if (!r) $("tip").hidden = true;
  const f = $("hover");
  f.hidden = !r;
  if (r) Object.assign(f.style, { left: `${r.x}px`, top: `${r.y}px`, width: `${r.w}px`, height: `${r.h}px` });
}

function hit(ev) {
  const b = $("map").getBoundingClientRect();
  const px = ev.clientX - b.left, py = ev.clientY - b.top;
  for (let i = state.rects.length - 1; i >= 0; i--) {
    const r = state.rects[i];
    if (px >= r.x && px < r.x + r.w && py >= r.y && py < r.y + r.h) return { r, px, py };
  }
  return null;
}

function setupMap() {
  const canvas = $("map");
  const tip = $("tip");
  canvas.addEventListener("mousemove", (ev) => {
    const h = hit(ev);
    const r = h?.r ?? null;
    if (r !== state.hover) setHover(r);
    if (!r) return;
    const k = r.node && target(r.node);
    tip.textContent = k ? `${k.path}  ·  ${fmtBytes(k.size)}`
      : `${r.parent.path}  ·  +${fmtNum(r.parent.more)} · ${fmtBytes(r.parent.moreSize)}`;
    tip.hidden = false;
    const wrap = $("mapwrap").getBoundingClientRect();
    tip.style.left = `${Math.min(h.px + 14, wrap.width - tip.offsetWidth - 4)}px`;
    tip.style.top = `${Math.min(h.py + 14, wrap.height - tip.offsetHeight - 4)}px`;
  });
  canvas.addEventListener("mouseleave", () => setHover(null));
  canvas.addEventListener("click", (ev) => {
    const r = hit(ev)?.r;
    if (!r) return;
    if (!r.node) { if (r.parent !== state.map) go(r.parent.path); return; } // small items: show them in the list
    const k = target(r.node);
    if (ev.ctrlKey || ev.metaKey || !k.dir || k.mount) toggleSel(k);
    else go(k.path);
  });
  new ResizeObserver(drawMap).observe($("mapwrap"));
}

// ---- main -----------------------------------------------------------------

let roots = [];

let renders = 0;

async function render() {
  const nr = ++renders;
  const at = encodeURIComponent(state.path);
  const { width, height } = $("map").getBoundingClientRect();
  const parts = Math.max(1000, Math.round((width * height) / 64)); // leave out boxes under 8 x 8 px
  const mapped = api(`/api/tree?parts=${parts}&path=${at}`).catch(() => null);
  const list = await api(`/api/tree?depth=1&limit=1000&path=${at}`).catch(() => null);
  if (nr !== renders) return; // a newer render is on its way
  const home = roots.length === 1 ? roots[0] : "";
  if (!list) { if (state.path !== home) go(home); return; }
  const refocus = keepFocus();
  crumbs(state.path, roots);
  $("up").disabled = state.path === "" || (roots.length === 1 && state.path === roots[0]);
  $("copydir").disabled = $("opendir").disabled = state.path === "";
  renderList(list);
  refocus();
  const map = await mapped; // the list does not wait for it
  if (nr !== renders) return;
  state.map = map;
  drawMap();
  document.body.dataset.path = state.path;
}

// refresh follows a delete: the list, the map and the totals under it.
const refresh = () => Promise.all([render(), showProgress().catch(() => {})]);

async function main() {
  setupMap();
  setupDelete(refresh, syncSel);
  setupCopy(hit);
  setupOpen();
  $("up").onclick = () => go(parentOf(state.path, roots));
  roots = await pollProgress();
  if (!state.path) state.path = roots.length === 1 ? roots[0] : "";
  await render();
}

if (TOKEN) main();
