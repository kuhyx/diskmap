// Chain rows, the map down to the files, the clicked row's highlight, and
// opening a file or the shown folder (through the fixture's fake xdg-open).
import fs from "node:fs";
import path from "node:path";

export async function openChecks({ root, openLog }, page, { check }) {
  const { evalJS, sleep, waitFor, shot, mouse, click, clickSel } = page;
  const end = path.join(root, "media/2026/12"), film = path.join(end, "film.mkv");
  const row = (p) => `document.querySelector('#rows tr[data-path="${p}"]')`;
  const at = (p) => waitFor(`document.body.dataset.path === ${JSON.stringify(p)}`);
  const opened = () => (fs.existsSync(openLog) ? fs.readFileSync(openLog, "utf8").split("\n").filter(Boolean) : []);

  const label = await evalJS(`${row(end)}?.querySelector(".name").textContent`);
  check("C15 a chain is one row", label === "media / 2026 / 12", label);
  const box = await evalJS(`(() => { const c = document.getElementById("map").getBoundingClientRect();
    const r = window.diskmapState.rects.find((r) => r.node?.path === ${JSON.stringify(film)});
    return r && { x: c.left + r.x + r.w / 2, y: c.top + r.y + r.h / 2 }; })()`);
  if (box) await mouse("mouseMoved", box.x, box.y);
  const tip = await evalJS(`document.getElementById("tip").textContent`);
  check("C15 the map shows a file four levels down", !!box && tip.includes(film), tip);
  await shot("c15-chain-and-deep-map");

  const lit = await evalJS(`(() => { const r = ${row(end)}; r.click(); return r.classList.contains("hit"); })()`);
  check("C15 the clicked row is highlighted at once", lit);
  check("C15 one click opens the end of the chain", await at(end));

  const name = await evalJS(`(() => { const b = ${row(film)}.querySelector(".name").getBoundingClientRect(); return { x: b.left + 60, y: b.top + b.height / 2 }; })()`);
  await click(name.x, name.y);
  await mouse("mousePressed", name.x, name.y, { clickCount: 2 });
  await mouse("mouseReleased", name.x, name.y, { clickCount: 2 });
  await sleep(500);
  await shot("c16-file-opened");
  check("C16 a double click opens the file once and does not pick it", opened().join() === film
    && await evalJS(`window.diskmapState.sel.size === 0`), opened().join());
  const marked = await evalJS(`getSelection().toString()`);
  check("C16 a double click does not mark the name as text", marked === "", marked);
  await clickSel("#opendir");
  await sleep(500);
  check("C16 the button opens the shown folder", opened()[1] === end, opened().join());

  await evalJS(`document.querySelector('#crumbs button[data-path="${root}"]').click(), true`);
  await at(root);
}
