// Scratch fixture for the e2e run: a small file tree plus stand-ins for
// pkexec and pacman, so no real prompt opens and no real package is asked about.
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

export function makeFixture(stamp) {
  const root = path.join(os.homedir(), ".cache", "diskmap-e2e", `fx-${stamp}`);
  const mk = (rel, kb) => {
    const p = path.join(root, rel);
    fs.mkdirSync(path.dirname(p), { recursive: true });
    fs.writeFileSync(p, Buffer.alloc(kb * 1024, 7));
  };
  mk("videos/a.mkv", 4000); mk("videos/b.mkv", 2500); mk("videos/clips/c.mp4", 1200);
  // One subfolder holds over 95%: shown as "media / 2026 / 12".
  mk("media/2026/12/film.mkv", 300); mk("media/2026/12/clip.mkv", 100); mk("media/old.txt", 4);
  const photos = `photos-${stamp}`;
  mk(`${photos}/x.jpg`, 3000); mk(`${photos}/y.jpg`, 700); mk(`${photos}/z.png`, 300);
  mk(`trash-me-${stamp}.bin`, 600); mk(`perm-me-${stamp}.bin`, 500);
  mk("locked/stuck.bin", 400); mk("locked/pkgfile.bin", 50); mk(`ok-${stamp}.bin`, 200); mk(`vanish-${stamp}.bin`, 100);
  // Enough entries that no disk can shred them within one request, but their
  // folders stay smaller than the photos, which the size checks count on.
  for (let d = 0; d < 160; d++) {
    const dir = path.join(root, "many", String(d));
    fs.mkdirSync(dir, { recursive: true });
    for (let f = 0; f < 1000; f++) fs.writeFileSync(path.join(dir, String(f)), "");
  }
  fs.chmodSync(path.join(root, "locked"), 0o555);

  // Stand-in for pkexec so no real polkit prompt ever opens: it reads the mode
  // file, adds a line to the prompts file and then acts per the mode (cancel =
  // 126, noagent = 127, ok = run). Its rm logs each path and, like root, gets
  // past a read-only folder, which is locked again after.
  const fakeDir = path.join(os.tmpdir(), `dm-e2e-pk-${stamp}`);
  fs.mkdirSync(fakeDir, { recursive: true });
  const pkMode = path.join(fakeDir, "mode"), pkLog = path.join(fakeDir, "prompts"), rmLog = path.join(fakeDir, "removed");
  const fakePk = path.join(fakeDir, "pkexec");
  fs.writeFileSync(fakePk, `#!/bin/sh
mode="$(cat '${pkMode}')"
echo prompt >> '${pkLog}'
case "$mode" in
  cancel) exit 126 ;;
  noagent) echo 'Error executing command as another user: No authentication agent found.' >&2; exit 127 ;;
esac
exec "$1" "$2" "$(printf %s "$3" | sed 's#/usr/bin/rm#${fakeDir}/rm#')"
`, { mode: 0o755 });
  fs.writeFileSync(path.join(fakeDir, "rm"), `#!/bin/sh
echo "$*" >> '${rmLog}'
for a; do last=$a; done
chmod u+w "$(dirname "$last")"
/usr/bin/rm "$@"
code=$?
chmod u-w "$(dirname "$last")"
exit $code
`, { mode: 0o755 });
  // Stand-in pacman: owns only paths named pkgfile.bin (prints a package name
  // per owned argument, like pacman -Qqo).
  fs.writeFileSync(path.join(fakeDir, "pacman"), `#!/bin/sh
for a; do case "$a" in */pkgfile.bin) echo fakepkg ;; esac; done
`, { mode: 0o755 });
  // Stand-in xdg-open: logs what it was asked to open.
  const openLog = path.join(fakeDir, "opened");
  fs.writeFileSync(path.join(fakeDir, "xdg-open"), `#!/bin/sh\necho "$1" >> '${openLog}'\n`, { mode: 0o755 });
  return { openLog, root, photos, fakeDir, pkMode, pkLog, rmLog, fakePk };
}
