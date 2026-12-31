// The delete flow: confirm dialog, running deletes, root prompt and results.

import { $, api, fmtBytes, fmtNum, state } from "./base.js";

let refresh, syncSel; // app.js hands these over in setupDelete

function topLevelSelection() {
  const paths = [...state.sel.keys()];
  return paths.filter((p) => !paths.some((q) => q !== p && p.startsWith(q === "/" ? "/" : `${q}/`)));
}

function openConfirm() {
  const dlg = $("confirm");
  dlg.classList.remove("armed", "shield");
  const ul = $("clist");
  ul.replaceChildren();
  let total = 0;
  for (const p of topLevelSelection()) {
    const li = document.createElement("li");
    const sz = document.createElement("span");
    sz.className = "sz";
    sz.textContent = fmtBytes(state.sel.get(p));
    total += state.sel.get(p);
    li.append(p, sz);
    ul.append(li);
  }
  $("ctotal").textContent = fmtBytes(total);
  dlg.showModal();
}

const ICON_OWNED = '<svg class="owned" viewBox="0 0 24 24" role="img" aria-label="Owned by a package"><path d="M1 21h22L12 2zm12-3h-2v-2h2zm0-4h-2v-4h2z"/></svg>';

// syncJobs shows all running deletes as one bar under the list. A single big
// file or a root prompt has no steps to count, so the bar then just moves.
function syncJobs() {
  let removed = 0, total = 0;
  for (const j of state.jobs.values()) { removed += j.removed; total += j.total; }
  removed = Math.min(removed, total);
  $("wipe").hidden = state.jobs.size === 0;
  if (removed > 0) { $("wbar").max = total; $("wbar").value = removed; } else $("wbar").removeAttribute("value");
  $("wcount").textContent = total > 1 ? `${fmtNum(removed)} / ${fmtNum(total)}` : "";
}

const covers = (paths, p) => paths.some((q) => p === q || p.startsWith(`${q}/`));

const without = (node, paths) => node.kids
  ? { ...node, kids: node.kids.filter((k) => !covers(paths, k.path)).map((k) => without(k, paths)) } : node;

// takeOut hides the rows and map boxes of paths and drops them from the
// selection at once; it returns what puts the failed ones back.
function takeOut(paths) {
  const sel = [...state.sel].filter(([p]) => covers(paths, p));
  const rows = [...$("rows").children].filter((tr) => tr.dataset.path && covers(paths, tr.dataset.path));
  for (const [p] of sel) state.sel.delete(p);
  for (const tr of rows) tr.hidden = true;
  const full = state.map;
  const cut = (state.map = full && without(full, paths));
  state.hover = null;
  syncSel();
  return (failed) => {
    for (const tr of rows) if (covers(failed, tr.dataset.path)) tr.hidden = false;
    for (const [p, size] of sel) if (failed.includes(p)) state.sel.set(p, size);
    if (cut && state.map === cut) state.map = without(full, paths.filter((p) => !failed.includes(p)));
    syncSel();
  };
}

// runDelete deletes paths and follows the job to its end. prior holds results
// of the same request from before the root prompt.
async function runDelete(paths, permanent, elevate = false, prior = []) {
  const key = {};
  const track = (job) => { state.jobs.set(key, job); syncJobs(); };
  // A root delete can still be dismissed at the prompt, so its rows stay.
  const putBack = elevate ? null : takeOut(paths);
  let results;
  try {
    let job = await api("/api/delete", { method: "POST", body: JSON.stringify({ paths, permanent, elevate }) });
    if (!job.done) { track(job); refresh(); }
    while (!job.done) { job = await api(`/api/job?id=${job.id}`); track(job); }
    results = job.results;
  } catch (e) {
    results = paths.map((path) => ({ path, ok: false, error: e.message }));
  }
  state.jobs.delete(key);
  syncJobs();
  const res = prior.concat(results.filter((r) => !r.cancelled));
  const denied = elevate ? [] : res.filter((r) => r.needs_root);
  const rest = res.filter((r) => !denied.includes(r));
  const failed = rest.filter((r) => !r.ok).map((r) => r.path);
  if (putBack) putBack(failed.concat(denied.map((r) => r.path)));
  else for (const r of results) if (r.ok) state.sel.delete(r.path);
  state.failed = new Set(failed);
  await refresh();
  syncSel();
  if (denied.length) { await dialogsClosed(); openShield(denied, rest); }
  else if (failed.length) { await dialogsClosed(); showResults(rest); }
}

// A background delete can end while another dialog is open; its own dialog
// waits, so buttons never change under the pointer.
async function dialogsClosed() {
  for (let d; (d = document.querySelector("dialog[open]"));) {
    await new Promise((r) => d.addEventListener("close", r, { once: true }));
  }
}

function doDelete(permanent) {
  const paths = topLevelSelection();
  $("confirm").close();
  return runDelete(paths, permanent);
}

// Shield state: the unprivileged attempt hit permission denied. Only a
// second ✓ here runs the root delete (permanent, via polkit).
function openShield(denied, rest) {
  const dlg = $("confirm");
  dlg.classList.remove("armed");
  dlg.classList.add("shield");
  state.shield = { paths: denied.map((r) => r.path), rest };
  const ul = $("clist");
  ul.replaceChildren();
  for (const r of denied) {
    const li = document.createElement("li");
    li.append(r.path);
    if (r.owned) li.insertAdjacentHTML("beforeend", ICON_OWNED);
    ul.append(li);
  }
  dlg.showModal();
}

async function closeShield(elevate) {
  const sh = state.shield;
  state.shield = null;
  $("confirm").close();
  if (elevate) await runDelete(sh.paths, true, true, sh.rest);
  else if (sh.rest.some((r) => !r.ok)) showResults(sh.rest);
}

// showResults lists every path of a request in which at least one failed.
function showResults(res) {
  const ul = $("rlist");
  ul.replaceChildren();
  for (const r of res) {
    const li = document.createElement("li");
    li.className = r.ok ? "good" : "bad";
    li.dataset.ok = r.ok ? "1" : "0";
    li.append(r.ok ? "✓ " : "⚠ ", r.path);
    if (!r.ok) {
      li.title = r.error;
      const e = document.createElement("span");
      e.className = "sz";
      e.textContent = r.error;
      li.append(e);
    }
    ul.append(li);
  }
  const dlg = $("results");
  dlg.showModal();
  dlg.classList.add("shake");
  setTimeout(() => dlg.classList.remove("shake"), 400);
}

export function setupDelete(refreshPage, syncSelection) {
  refresh = refreshPage;
  syncSel = syncSelection;
  $("del").onclick = openConfirm;
  $("clear").onclick = () => { state.sel.clear(); syncSel(); };
  $("cancel").onclick = () => (state.shield ? closeShield(false) : $("confirm").close());
  // Escape closes the dialog too; in the shield state route it like cancel.
  $("confirm").addEventListener("cancel", (ev) => { if (state.shield) { ev.preventDefault(); closeShield(false); } });
  $("elevate").onclick = () => closeShield(true);
  $("dotrash").onclick = () => doDelete(false);
  $("perm").onclick = () => {
    const dlg = $("confirm");
    if (!dlg.classList.contains("armed")) { dlg.classList.add("armed"); return; } // second confirm
    doDelete(true);
  };
  $("rclose").onclick = () => $("results").close();
}
