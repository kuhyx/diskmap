// Copy-path checks: right-click menu on a row, a treemap box and a breadcrumb,
// and the header button. Reads the headless browser's own clipboard.
import path from "node:path";

export async function copyChecks({ root, photos }, page, { url, check }) {
  const { evalJS, sleep, waitFor, shot, mouse, click, cdp } = page;
  await cdp("Page.bringToFront");
  await cdp("Browser.grantPermissions", { origin: new URL(url).origin, permissions: ["clipboardReadWrite", "clipboardSanitizedWrite"] });
  const clip = () => evalJS(`navigator.clipboard.readText()`);
  const menuOpen = () => evalJS(`!document.getElementById("menu").hidden`);
  const at = (sel) => evalJS(`(() => { const r = document.querySelector(${JSON.stringify(sel)}).getBoundingClientRect();
    return { x: r.left + r.width / 2, y: r.top + r.height / 2 }; })()`);
  const rightClick = async ({ x, y }) => {
    await mouse("mousePressed", x, y, { button: "right" });
    await mouse("mouseReleased", x, y, { button: "right" });
    await sleep(100);
  };
  // Right-click at a point, press the menu item, return what was copied.
  const copyAt = async (point, name) => {
    await evalJS(`navigator.clipboard.writeText("before")`);
    await rightClick(point);
    if (!(await menuOpen())) return "no menu";
    if (name) await shot(name);
    const item = await at("#copypath");
    await click(item.x, item.y);
    await waitFor(`!document.getElementById("copied").hidden`);
    return clip();
  };
  const here = () => evalJS(`document.body.dataset.path`);

  const videos = path.join(root, "videos"), pics = path.join(root, photos);
  let got = await copyAt(await at(`#rows tr[data-path="${videos}"] td.name`), "c14-copy-menu");
  await shot("c14-copied");
  check("C14 right-click a row copies its full path", got === videos && !(await menuOpen()) && (await here()) === root, got);

  const box = await evalJS(`(() => { const c = document.getElementById("map").getBoundingClientRect();
    const r = window.diskmapState.rects.find((r) => r.node && r.node.path === ${JSON.stringify(pics)});
    return { x: c.left + r.x + r.w / 2, y: c.top + r.y + 8 }; })()`);
  got = await copyAt(box, "c14-copy-menu-map");
  check("C14 right-click a treemap box copies its full path", got === pics && (await here()) === root, got);

  got = await copyAt(await at(`#crumbs button[data-path="${root}"]`));
  check("C14 right-click a breadcrumb copies its full path", got === root, got);

  await evalJS(`navigator.clipboard.writeText("before")`);
  const btn = await at("#copydir");
  await click(btn.x, btn.y);
  await sleep(100);
  got = await clip();
  check("C14 header button copies the shown folder", got === root, got);

  await rightClick(await at(`#rows tr[data-path="${videos}"] td.name`));
  const opened = await menuOpen();
  await cdp("Input.dispatchKeyEvent", { type: "keyDown", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27 });
  check("C14 Escape closes the menu", opened && !(await menuOpen()));
}
