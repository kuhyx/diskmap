// The PC page: which part and which time are shown, and when to ask again.

import { $, TOKEN, api, longName, spell } from "./base.js";
import { drawCores, drawLines, drawSpark, drawStack, PAD, timeAt } from "./pc-chart.js";
import { PARTS } from "./pc-parts.js";
import { processes, programs, sensors } from "./pc-table.js";

const RANGES = [["10m", "10 min", 600], ["1h", "1 hour", 3600], ["6h", "6 hours", 21600], ["1d", "1 day", 86400], ["1w", "1 week", 604800], ["1mo", "1 month", 2592000], ["1y", "1 year", 31536000]];

const [wantPart, wantRange] = location.hash.slice(1).split("/");
const view = {
  part: PARTS[wantPart] ? wantPart : "cpu",
  range: RANGES.some(([k]) => k === wantRange) ? wantRange : "1h",
  zoom: null, // [from, to] after a drag
  h: null, live: null, facts: null, count: null, bands: [],
};
window.pcView = view;

// ---- what is asked ---------------------------------------------------------

let asks = 0, asked = 0;

async function loadPast() {
  const nr = ++asks, now = Math.floor(Date.now() / 1000);
  asked = Date.now();
  const seconds = RANGES.find(([k]) => k === view.range)[2];
  const [from, to] = view.zoom ?? [now - seconds, now];
  const points = Math.max(60, Math.round(($("chart").clientWidth || 900) / 3));
  const h = await api(`/api/pc/history?from=${from}&to=${to}&points=${points}`).catch(() => null);
  if (!h || nr !== asks) return;
  view.h = h;
  draw();
}

async function loadLive() {
  const res = await api(`/api/pc/live${view.part === "procs" ? "?procs=1" : ""}`).catch(() => null);
  if (!res) return;
  view.live = Object.fromEntries(Object.entries(res.now.s).map(([k, v]) => [k, v[0]]));
  view.facts = res.facts;
  view.procs = res.now.procs ?? view.procs;
  view.count = Object.values(res.now.a).reduce((s, a) => s + a[12], 0);
  drawNow();
}

// ---- what is drawn ---------------------------------------------------------

function legend(el, list) {
  el.replaceChildren(...list.map((b) => {
    const s = document.createElement("span"), dot = document.createElement("span");
    dot.className = "dot";
    dot.style.setProperty("--tone", `var(${b.color})`);
    s.append(dot, longName(b.name));
    return s;
  }));
}

function draw() {
  const { h, live, facts } = view, part = PARTS[view.part];
  if (!h || !live) return;
  drawSparks();
  if (view.part === "procs") return;
  const c = part.chart(h, facts, live);
  view.bands = (c.bands ?? c.lines).filter((b) => b.v.some((v) => v));
  view.format = c.format;
  const style = { ...c, format: c.axis };
  if (c.bands) drawStack($("chart"), h, view.bands, style);
  else drawLines($("chart"), h, view.bands, style);
  legend($("legend"), c.peak ? [...view.bands, { name: "Peak", color: "--text" }] : view.bands);
  const d = part.detail(h);
  if (d.cores) drawCores($("detail"), h);
  else drawLines($("detail"), h, d.lines, { ...d, format: d.axis });
  legend($("legend2"), d.lines ?? []);
  if (part.sensors) sensors(h, live, view.bands, draw);
  else programs(view.part, part, h, view.bands, draw);
  const date = (t) => new Date(t * 1000).toLocaleString([], { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
  const from = Math.max(h.from, h.first || h.from);
  $("span").textContent = `${date(from)} – ${date(h.to)}`;
  document.body.dataset.drawn = `${view.part}/${view.zoom ? "zoom" : view.range}`;
}

function drawNow() {
  const { live, facts } = view, part = PARTS[view.part];
  for (const b of $("parts").children) {
    const [a, c] = PARTS[b.dataset.part].now(live, facts, view.count);
    b.querySelector(".now").textContent = [a, c].filter(Boolean).join(" · ");
  }
  if (view.part === "procs") { processes(view.procs ?? [], $("find").value, drawNow); document.body.dataset.drawn = "procs"; return; }
  $("facts").replaceChildren(...part.facts(live).filter(([, v]) => Number.isFinite(v)).map(([name, v, show]) => {
    const div = document.createElement("div"), dt = document.createElement("dt"), dd = document.createElement("dd");
    dt.textContent = name;
    dd.textContent = show(v);
    div.append(dt, dd);
    return div;
  }));
  $("note").textContent = part.note(facts, live) ?? "";
}

function drawSparks() {
  for (const b of $("parts").children) {
    const spark = PARTS[b.dataset.part].spark(view.h, view.live);
    if (spark) drawSpark(b.querySelector("canvas"), view.h, spark[0], spark[1], b.dataset.part === view.part);
  }
}

// ---- what a click does -----------------------------------------------------

function show(part) {
  view.part = part;
  document.body.dataset.part = part;
  for (const b of $("parts").children) b.setAttribute("aria-current", b.dataset.part === part);
  $("find").hidden = part !== "procs";
  $("scroll").scrollTop = 0;
  $("tip").hidden = true;
  save();
  if (view.live) { drawNow(); draw(); }
  if (part === "procs") loadLive();
}

function setRange(range, zoom = null) {
  Object.assign(view, { range, zoom });
  for (const b of $("ranges").children) b.setAttribute("aria-pressed", !zoom && b.dataset.range === range);
  $("back").hidden = !zoom;
  save();
  return loadPast();
}

const save = () => history.replaceState(null, "", `#${view.part}/${view.range}`);

function build() {
  for (const [key, part] of Object.entries(PARTS)) {
    const b = document.createElement("button");
    b.className = "list-row";
    b.dataset.part = key;
    b.innerHTML = '<span class="what"><span class="name"></span><small class="now"></small></span><canvas aria-hidden="true"></canvas>';
    b.querySelector(".name").textContent = part.name;
    spell(b, b.querySelector(".name"));
    b.onclick = () => show(key);
    $("parts").append(b);
  }
  for (const [key, label] of RANGES) {
    const b = document.createElement("button");
    b.dataset.range = key;
    b.textContent = label;
    b.onclick = () => setRange(key);
    $("ranges").append(b);
  }
  $("back").onclick = () => setRange(view.range);
  $("find").oninput = drawNow;
}

// The chart: point to read the numbers, drag to look closer.
function setupChart() {
  const canvas = $("chart"), pick = $("pick"), tip = $("tip");
  let start = null;
  const at = (ev) => Math.min(canvas.clientWidth - PAD.right, Math.max(PAD.left, ev.clientX - canvas.getBoundingClientRect().left));
  canvas.onpointerdown = (ev) => { if (ev.button === 0 && view.h) { start = at(ev); canvas.setPointerCapture(ev.pointerId); } };
  canvas.onpointermove = (ev) => {
    if (!view.h) return;
    const px = at(ev), i = Math.min(view.h.t.length - 1, Math.max(0, Math.floor((timeAt(view.h, canvas.clientWidth, px) - view.h.t[0]) / view.h.step)));
    const left = start === null ? px : Math.min(px, start);
    pick.hidden = false;
    pick.style.left = `${left}px`;
    pick.style.width = `${start === null ? 1 : Math.abs(px - start)}px`;
    showTip(tip, i, px);
  };
  canvas.onpointerup = (ev) => {
    if (start === null) return;
    const [a, b] = [start, at(ev)].sort((x, y) => x - y);
    start = null;
    if (b - a < 6) return;
    const from = Math.floor(timeAt(view.h, canvas.clientWidth, a)), to = Math.ceil(timeAt(view.h, canvas.clientWidth, b));
    if (to - from >= 60) setRange(view.range, [from, to]);
  };
  canvas.onpointerleave = canvas.onpointercancel = () => { start = null; pick.hidden = tip.hidden = true; };
  setupChartKeys(canvas, pick, tip);
}

// Looks closer without a drag: a quarter of the time shown, round one moment.
function zoomAround(t) {
  const half = Math.max(30, Math.round((view.h.to - view.h.from) / 8));
  setRange(view.range, [Math.floor(t - half), Math.ceil(t + half)]);
}

// The keys do what the mouse does: read a moment, mark a span, look closer.
function setupChartKeys(canvas, pick, tip) {
  let cur = null, mark = null;
  const clear = () => { cur = mark = null; pick.hidden = tip.hidden = true; };
  const px = (i) => {
    const { from, to, step, t } = view.h;
    const part = Math.min(1, Math.max(0, (t[i] + step / 2 - from) / (to - from)));
    return PAD.left + part * (canvas.clientWidth - PAD.left - PAD.right);
  };
  canvas.ondblclick = (ev) => {
    if (view.h) zoomAround(timeAt(view.h, canvas.clientWidth, ev.clientX - canvas.getBoundingClientRect().left));
  };
  canvas.onblur = clear;
  canvas.onkeydown = (ev) => {
    if (!view.h?.t.length) return;
    const { t, step } = view.h, last = t.length - 1, page = Math.max(1, Math.round(t.length / 10));
    const move = { ArrowLeft: -1, ArrowRight: 1, PageUp: -page, PageDown: page, Home: -t.length, End: t.length }[ev.key];
    if (move !== undefined) {
      cur = Math.min(last, cur ?? last);
      mark = ev.shiftKey ? mark ?? cur : null;
      cur = Math.min(last, Math.max(0, cur + move));
      const a = px(mark ?? cur), b = px(cur);
      pick.hidden = false;
      pick.style.left = `${Math.min(a, b)}px`;
      pick.style.width = `${Math.max(1, Math.abs(a - b))}px`;
      showTip(tip, cur, b);
    } else if (ev.key === "Enter" && cur !== null) {
      const [a, b] = [Math.min(last, mark ?? cur), Math.min(last, cur)].sort((x, y) => x - y);
      const from = Math.floor(t[a]), to = Math.ceil(t[b] + step);
      if (a !== b && to - from >= 60) setRange(view.range, [from, to]);
      else zoomAround(t[b]);
      clear();
    } else if (ev.key === "Escape") clear();
    else return;
    ev.preventDefault();
  };
}

function showTip(tip, i, px) {
  const rows = view.bands.filter((b) => b.v[i]).sort((a, b) => b.v[i] - a.v[i]).map((b) => {
    const div = document.createElement("div"), dot = document.createElement("span"), name = document.createElement("span"), v = document.createElement("span");
    dot.className = "dot";
    dot.style.setProperty("--tone", `var(${b.color})`);
    name.textContent = b.name;
    v.textContent = view.format(b.v[i]);
    div.append(dot, name, v);
    return div;
  });
  const head = document.createElement("div");
  head.textContent = new Date(view.h.t[i] * 1000).toLocaleString([], { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit", second: view.h.step < 60 ? "2-digit" : undefined });
  if (!rows.length) head.append(" · Empty");
  tip.replaceChildren(head, ...rows);
  tip.hidden = false;
  const room = $("plot").clientWidth;
  tip.style.left = `${px + 16 + tip.offsetWidth < room ? px + 16 : px - 16 - tip.offsetWidth}px`;
  tip.style.top = "8px";
}

async function main() {
  build();
  setupChart();
  show(view.part);
  await Promise.all([loadLive(), setRange(view.range)]);
  draw();
  new ResizeObserver(() => draw()).observe($("body"));
  matchMedia("(prefers-color-scheme: light)").addEventListener("change", draw);
  for (;;) {
    await new Promise((r) => setTimeout(r, 2000));
    if (document.hidden) continue; // nobody looks: let the server rest
    await loadLive();
    if (!view.zoom && Date.now() - asked > Math.max(10, view.h?.step ?? 0) * 1000) await loadPast();
  }
}

if (TOKEN) main();
