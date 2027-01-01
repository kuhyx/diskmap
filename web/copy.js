// Copy a full path: a right-click menu on rows, treemap boxes and breadcrumbs,
// and a button for the shown folder.

import { $, state } from "./base.js";
import { target } from "./treemap.js";

let toastTimer;
let opener; // what had the focus before the menu took it

const hitPath = (k) => k && target(k).path;

async function copyPath(path) {
  showToast(await navigator.clipboard.writeText(path).then(() => true, () => false), path);
}

export function showToast(ok, text) {
  const toast = $("copied");
  toast.className = `toast ${ok ? "is-success" : "is-danger"}`;
  toast.textContent = `${ok ? "✓" : "⚠"} ${text}`;
  toast.hidden = false;
  clearTimeout(toastTimer);
  // A failure has no time limit: it stays until Escape or a press elsewhere.
  if (ok) toastTimer = setTimeout(() => { toast.hidden = true; }, 2500);
}

function openMenu(path, x, y) {
  const menu = $("menu");
  menu.dataset.target = path;
  menu.hidden = false;
  menu.style.left = `${Math.max(0, Math.min(x, innerWidth - menu.offsetWidth - 4))}px`;
  menu.style.top = `${Math.max(0, Math.min(y, innerHeight - menu.offsetHeight - 4))}px`;
  opener = document.activeElement;
  $("copypath").focus();
}

// hitMap(ev) gives the treemap rect under the mouse.
export function setupCopy(hitMap) {
  const menu = $("menu");
  const close = () => {
    const had = menu.contains(document.activeElement);
    menu.hidden = true;
    if (had && opener?.isConnected) opener.focus();
  };
  const dismiss = (ev) => {
    const toast = $("copied");
    if (toast.classList.contains("is-danger") && !toast.contains(ev.target)) toast.hidden = true;
  };
  document.addEventListener("contextmenu", (ev) => {
    const path = ev.target.id === "map"
      ? hitPath(hitMap(ev)?.r.node)
      : ev.target.closest("#rows [data-path], #crumbs [data-path]")?.dataset.path;
    close();
    if (!path) return; // nothing to copy here: leave the browser's own menu
    ev.preventDefault();
    openMenu(path, ev.clientX, ev.clientY);
  });
  // Not popover="auto": on Linux the menu opens on the press, and the release
  // of that same right click would close it again.
  document.addEventListener("pointerdown", (ev) => { if (!menu.contains(ev.target)) close(); dismiss(ev); });
  document.addEventListener("keydown", (ev) => { if (ev.key === "Escape") { close(); dismiss(ev); } });
  document.addEventListener("scroll", close, true);
  window.addEventListener("resize", close);
  window.addEventListener("blur", close);
  $("copypath").onclick = () => { close(); copyPath(menu.dataset.target); };
  $("copydir").onclick = () => copyPath(state.path);
}
