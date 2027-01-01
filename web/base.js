// Shared by the UI modules: page state, API calls and number formats.

export const TOKEN = window.DISKMAP_TOKEN;
export const $ = (id) => document.getElementById(id);

export const state = (window.diskmapState = {
  path: decodeURIComponent(location.hash.slice(1)),
  sel: new Map(), // path -> size
  failed: new Set(),
  canOpen: false, // the server can open a path in its default app
  map: null, // last treemap payload
  rects: [], // drawn rects, deepest last
  hover: null,
  jobs: new Map(), // running deletes: a key each -> last progress
});

export async function api(url, opts = {}) {
  const res = await fetch(url, { ...opts, headers: { "X-Token": TOKEN, "Content-Type": "application/json" } });
  if (!res.ok) throw new Error(`${res.status}`);
  return res.json();
}

export function fmtBytes(n) {
  const u = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
  let i = 0;
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
  return `${n.toFixed(i === 0 ? 0 : n < 10 ? 2 : 1)} ${u[i]}`;
}
// What the abbreviations on the pages mean (WCAG 3.1.4).
export const LONG = {
  CPU: "Processor", RAM: "Memory", GPU: "Graphics processor",
  PID: "Process number", SSD: "Solid-state drive",
};

// spell makes a control or head named by an abbreviation tell its long form:
// in the bubble, and after the name to a screen reader.
export function spell(control, name) {
  const long = LONG[name.textContent];
  if (!long) return;
  control.dataset.tip = long;
  const said = document.createElement("span");
  said.className = "unseen";
  said.textContent = `, the ${long.toLowerCase()}`;
  name.append(said);
}

// longName writes the long form out, for a name that has no control to ask.
export const longName = (name) => (name === "SSD" ? `SSD (${LONG.SSD.toLowerCase()})` : name);

export const fmtNum = (n) => n.toLocaleString();
