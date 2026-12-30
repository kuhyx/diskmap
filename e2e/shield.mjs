// Permission denied -> shield state -> elevated delete via (fake) pkexec.
import fs from "node:fs";
import path from "node:path";

export async function shieldChecks({ root, pkMode, pkLog, rmLog }, { evalJS, sleep, waitFor, shot, clickSel, rowPaths }, { sel, check, exists }) {
  const stuck = path.join(root, "locked", "stuck.bin");
  const openLocked = async () => {
    await evalJS(`document.querySelector('#rows tr[data-path="${path.join(root, "locked")}"]').click(), true`);
    await waitFor(`document.body.dataset.path === ${JSON.stringify(path.join(root, "locked"))}`);
  };
  const shieldOpen = `document.getElementById('confirm').open && document.getElementById('confirm').classList.contains('shield')`;
  await openLocked();
  await sel(stuck);
  await clickSel("#del");
  await clickSel("#dotrash");
  const shield1 = await waitFor(shieldOpen, 5000);
  const dlgText = await evalJS(`document.getElementById('confirm').innerText.trim()`);
  const vis = (id) => `(() => { const e = document.getElementById('${id}'); return !!e && e.getBoundingClientRect().width > 0; })()`;
  const icons = await evalJS(`[${vis("elevate")}, ${vis("rmx")}, ${vis("dotrash")}, ${vis("perm")}, document.querySelectorAll('#clist .owned').length]`);
  await shot("s1-shield");
  check("S1 permission denied flips the dialog to the shield state, item kept",
    shield1 && exists(stuck) && (await rowPaths()).includes(stuck), JSON.stringify(dlgText));
  check("S2 shield: path is the only text; shield + red rm glyph; trash/fire hidden",
    dlgText === stuck && icons[0] && icons[1] && !icons[2] && !icons[3], JSON.stringify(icons));
  check("S6 unowned path: no owned icon", icons[4] === 0);
  check("S3 nothing deleted before the second press", !fs.existsSync(pkLog));

  fs.writeFileSync(pkMode, "cancel");
  await clickSel("#elevate");
  await waitFor(`!document.getElementById('confirm').open`);
  // On a busy PC the prompt starts late and would read the next step's mode.
  for (let i = 0; i < 100 && !fs.existsSync(pkLog); i++) await sleep(100);
  await sleep(300);
  check("S4 polkit cancel: dialog closes, nothing else, item still listed",
    !(await evalJS(`document.getElementById('results').open || document.getElementById('confirm').open`)) && exists(stuck) && (await rowPaths()).includes(stuck));

  const pkgfile = path.join(root, "locked", "pkgfile.bin");
  await clickSel("#clear");
  await sel(pkgfile);
  await clickSel("#del");
  await clickSel("#dotrash");
  await waitFor(shieldOpen, 5000);
  const owned = await evalJS(`[...document.querySelectorAll('#clist .owned')].map(e => e.getBoundingClientRect().width)`);
  const ownedText = await evalJS(`document.getElementById('confirm').innerText.trim()`);
  await shot("s5-owned");
  await clickSel("#cancel");
  await sleep(300);
  check("S5 pacman-owned path: warning icon only, cancel button closes silently",
    owned.length === 1 && owned[0] > 0 && ownedText === pkgfile && exists(pkgfile)
    && !(await evalJS(`document.getElementById('results').open || document.getElementById('confirm').open`)), JSON.stringify([owned, ownedText]));
  await clickSel("#clear");
  await sel(stuck);

  fs.writeFileSync(pkMode, "noagent");
  await clickSel("#del");
  await clickSel("#dotrash");
  await waitFor(shieldOpen, 5000);
  await clickSel("#elevate");
  await waitFor(`document.getElementById('results').open`);
  const na = await evalJS(`[...document.querySelectorAll('#rlist li')].map(l => [l.dataset.ok, l.title])`);
  await shot("s9-no-agent");
  check("S9 no agent: error icon with raw error in tooltip", na.length === 1 && na[0][0] === "0" && na[0][1].includes("No authentication agent"), JSON.stringify(na));
  await clickSel("#rclose");

  fs.writeFileSync(pkMode, "ok");
  const lockedBefore = await evalJS(`fetch('/api/tree?depth=0&path=${encodeURIComponent(path.join(root, "locked"))}', {headers: {'X-Token': window.DISKMAP_TOKEN}}).then(r => r.json()).then(n => n.size)`);
  await clickSel("#del");
  await clickSel("#perm");
  await clickSel("#perm");
  await waitFor(shieldOpen, 5000);
  await clickSel("#elevate");
  await waitFor(`!document.querySelector('#rows tr[data-path="${stuck}"]')`);
  await shot("s3-elevated-done");
  const lockedAfter = await evalJS(`fetch('/api/tree?depth=0&path=${encodeURIComponent(path.join(root, "locked"))}', {headers: {'X-Token': window.DISKMAP_TOKEN}}).then(r => r.json()).then(n => n.size)`);
  const removed = () => fs.readFileSync(rmLog, "utf8");
  check("S3 shield ✓ runs rm as root, item gone, parent size reduced",
    !exists(stuck) && removed() === `-rf --one-file-system -- ${stuck}\n` && lockedAfter < lockedBefore, JSON.stringify([removed(), lockedBefore, lockedAfter]));

  // Any new prompt would now be dismissed, so this delete only works without one.
  const prompts = () => fs.readFileSync(pkLog, "utf8").split("\n").length - 1;
  const asked = prompts();
  fs.writeFileSync(pkMode, "cancel");
  await sel(pkgfile);
  await clickSel("#del");
  await clickSel("#dotrash");
  await waitFor(shieldOpen, 5000);
  await clickSel("#elevate");
  await waitFor(`!document.querySelector('#rows tr[data-path="${pkgfile}"]')`);
  check("S11 later root delete reuses the first password", !exists(pkgfile) && prompts() === asked && removed().endsWith(` ${pkgfile}\n`), `${asked} -> ${prompts()} prompts`);
  await evalJS(`document.querySelector('#crumbs button[data-path="${root}"]').click(), true`);
  await waitFor(`document.body.dataset.path === ${JSON.stringify(root)}`);
}
