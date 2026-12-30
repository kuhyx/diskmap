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
export const fmtNum = (n) => n.toLocaleString();
