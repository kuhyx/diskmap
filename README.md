# `diskmap` maps what fills your disks

`diskmap` runs fast and does the same job as [QDirStat](https://github.com/shundhammer/qdirstat).
It needs no Qt.
The build makes one `static` Go file.
That file scans your disks with lots of threads at once.
Then it serves a web UI on `127.0.0.1`.
The UI lists the folders and files that take the most space.
It also draws a treemap.
One more page tracks the CPU, RAM, GPU, network, and heat of your PC.
It shows the past too.
It deletes the paths you pick.
By default it moves them to the Trash.

This [page](https://kuhy.duckdns.org/apps/diskmap/) runs the UI in your browser.
You pick a folder there, and your files stay as they are.

## These steps build and run the tool

The `./run.sh` script gives you a quick start.
It installs the parts that you lack.
It puts Go in the `~/.local/go` folder.
It gets `xdg-utils` through your package tool.
Then it builds `./diskmap` and starts the UI.
It hands each flag on to the tool, as in `./run.sh --root ~/Downloads`.

The build needs `Go 1.27+`.
It needs no more code than the `stdlib`.
The file holds the UI too.

```sh
go build -o ~/.local/bin/diskmap .
diskmap                       # this scans the / and /home trees and starts a browser tab
diskmap --root ~/Downloads    # this scans one folder
```

`diskmap` prints the URL, `http://127.0.0.1:<port>/`, and hands it to `xdg-open`.
You stop it with `Ctrl-C`.

## These flags change what the tool does

- `--root DIR` sets the folder to scan.
- By default the tool scans `/` and `/home`.
- You can pass `--root` more than once to scan more folders.
- Two roots may meet: the walk of one root may reach the next root.
- The tool scans that root just once.
- So the tool scans `/home` one time when it shares the filesystem of `/`.
- `--cross` lets the tool walk into more filesystems that you mount.
- The tool leaves `--cross` off by default.
- The tool always skips fake filesystems, like `proc`, `sysfs`, `devtmpfs`, `tmpfs`, `cgroup`, and `overlay`.
- `--port N` sets the port on `127.0.0.1`.
- The port `0` by default lets the tool pick any free port.
- `--no-browser` keeps the browser tab shut.
- The tool leaves `--no-browser` off by default.
- `--scan-only` makes the tool scan, print stats as JSON, and exit.
- That flag serves speed tests, and the tool leaves it off by default.
- `--top N` adds the top `N` paths by size of each root to that JSON.
- `--selftest` scans a test tree through the HTTP API.
- That flag also moves a `temp` file to the Trash.
- On a fail, `--selftest` gives an exit code that is not `0`.
- The tool leaves `--selftest` off by default.
- `--pc` starts the page that tracks your PC.
- `--record` keeps the past of your PC and shows no page.
- `--import` reads the past from `netdata` and `atop`, and then exits.

## The UI shows these parts

- The top bar shows an up button and the path of the shown folder.
- You can click each part of that path.
- The top bar also shows the scan state: files, bytes, and time.
- A check mark takes the place of a spin wheel when the scan ends.
- Each delete cuts the files and bytes in that bar.
- The list on the left shows the files and folders in the shown folder.
- It puts the ones with the most bytes first.
- It shows the size, a size bar, and the path count for each one.
- You click a folder to see what it holds.
- You click a file to open it in its default app.
- The row you click gets a tint at once.
- You tick the check box of a row to pick it, or you `Ctrl-click` the row.
- One subfolder may hold more than 95% of its folder.
- Then the list shows both as one row, like `Media / 2026`.
- One click on that row opens the last folder in it.
- The check box of that row picks just that last folder too.
- The treemap on the right draws a box for each path.
- Each box gets a size that fits the disk use of its path.
- The treemap goes all the way down to the files.
- It puts all paths too small to see in one gray box.
- You click a gray box to open the folder it is in.
- The tool paints each box by its file `extension`.
- When you point at a box, the UI shows its path and size.
- You click a folder in the treemap to see what it holds.
- A `Ctrl-click` on a box picks it.
- You right-click a row or a box to copy its full path.
- You can right-click each part of the path in the top bar too.
- The top bar has a button that copies the path of the shown folder.
- The button next to it opens that folder in your file manager.
- When you pick paths, the top bar shows their count and their full size.
- It also shows a delete button.
- That button brings up a check step that lists each path and the sum.
  - The `amber` trash button moves the paths to the Trash.
  - The red flame button deletes them for good.
  - You have to press that button twice.
  - The first press turns the box red and hides the trash button.
  - The close button stops the step, and it leaves all files as they were.
  - Your press drops the paths from the list and the treemap at once.
  - A big folder takes more time to wipe on disk.
  - Then the top bar shows a red bar and counts the paths it wiped.
  - You can still use the UI while the wipe runs.
  - When the wipe ends, the UI hides that bar and loads each new size.
  - `Ctrl-C` stops the wipe too, so the rest stays on disk.
  - If a delete fails, the list shows that path again.
  - A box then marks each path with `✓`, or with `⚠` and the error.
  - One fail never stops the rest.
  - Root owns some paths, so the delete fails with `permission denied`.
  - Then the box turns red and shows a shield.
  - The shield shows the path and a red trash can with a cross.
  - That button deletes for good, and you can't get the files back.
  - The `pacman` tool may own the path or a child right in it.
  - Then the shield also shows a `⚠` sign that tells you to use `pacman -R`.
  - The shield button runs this command as root:

    ```sh
    /usr/bin/rm -rf --one-file-system -- <path>
    ```
  - The first time, `polkit` asks you for your password.
  - All later root deletes use that same grant, until you stop `diskmap`.
  - `pkexec` starts a small `bash` loop for that.
  - That loop deletes each path you pick.
  - `diskmap` never sees your password and never keeps it.
  - You may close that prompt or the box.
  - The tool then leaves all files as is.
  - The tool runs no other code as root.
  - It never calls `sudo` when a step fails.

## The PC page shows what your PC does

`diskmap --pc` starts a page that tracks your PC.
The disk map has a link to the same page.

- The list on the left shows the CPU, RAM, GPU, network, disk, and heat.
- Each row shows the use now and a small chart.
- The big chart shows which programs used that part, and when.
- The buttons set the time of the chart, from `10 min` to `1 year`.
- The chart shows more when you point at it.
- A drag on the chart shows a part of that time.
- The table shows how much each program used in that time.
- You click the top of the table to sort it.
- The CPU page shows the load and heat of the CPU.
- The heat page shows how hot each part gets.
- The last row lists each process, and the `Find` box finds one.

The tool checks your PC each 5 seconds and keeps the past.
It needs no root for that, except for the GPU on `nouveau`.
It keeps the last 2 days in steps of 10 seconds.
It keeps each hour for good.
It saves the past in `~/.local/state/diskmap/history`.

```sh
scripts/install_recorder.sh
diskmap --import
```

The script keeps the past each time you use the PC.
The `--import` flag reads the past that `netdata` and `atop` kept.
`netdata` puts programs in groups, so old days may show a group, like `desktop`.

The tool does not know some things:

- `nouveau` tells just root the load of the GPU and what each program takes.
- So `scripts/install_recorder.sh` adds a small root service, `diskmap-gpu`.
- It reads when the kernel starts and ends each GPU job.
- It changes no driver, and it writes just `/run/diskmap/gpu.json`.
- Without it, the `Open` list shows which programs hold the GPU.
- The GPU memory of a program may count some RAM that the GPU uses.
- The tool finds the program just for the `TCP` data of your user.
- It lists the rest as `Unknown`.

## The tool moves files to the Trash or wipes them

- The Trash mode, the default, keeps the rules of the `freedesktop.org` Trash `spec`.
- So your file app can put the files back.
- A path may share the filesystem of your home.
- Then the tool picks `~/.local/share/Trash`, which means `$XDG_DATA_HOME/Trash`.
- On a new filesystem, the tool picks the `<mountpoint>/.Trash/<uid>` folder if root made it.
- Else the tool picks the `<mountpoint>/.Trash-<uid>` folder.
- `diskmap` never makes a copy on a new filesystem.
- The tool may find no way to make a trash there.
- Then the tool marks that path as a fail.
- The wipe for good does what `rm -rf` does to the path you picked.
- The wipe deletes `symlinks` as links and never walks through them.
- The tool may fail to wipe part of a folder.
- Then it still wipes the rest and marks the path as a fail.

## The tool counts disk blocks

The tool counts the disk blocks that each file holds (`st_blocks * 512`).
It counts them the same way `du` does.
The tool counts a file with hard links just once.
Folders you cannot read get a lock mark.
They count just their own block.
With the default flags, the tool gets the same sum as `du -x -s -B1`.

## These checks keep the tool safe

- The server takes calls on `127.0.0.1` and no place else.
- Each request must name a `loopback` host in its `Host` line.
- That check stops a DNS `rebinding` trick.
- Each API call needs the `random` key of this run.
- The tool opens a path only when the scan found it.
- The tool drops a delete request from a `foreign` `Origin`.
- The tool will not delete a scan root.
- It will not delete a path out of the roots.
- It will not delete a path that the scan did not find.
- It also keeps these folders in place, but you can delete what they hold:

```text
/  /usr  /etc  /boot  /bin  /sbin  /lib  /lib64  /var  /home
/root  /opt  /srv  /dev  /proc  /sys  /run  /tmp  ~ (your home)
```

- Before a root delete, `diskmap` finds the real paths of the folders above it.
- It does not do that for the last part of the path.
- So the tool deletes a `symlink` as a link.
- Then it checks the real path with the same list.
- `DISKMAP_PKEXEC` points the tool at a new `pkexec` file.
- The `e2e` test sets it, so no real prompt shows up.

## The `bench.sh` script checks the speed of the scan

```sh
./bench.sh            # this checks the time of the / and /home scans and fails at `>= 60 s`
./bench.sh --du       # this also checks the top folder by size with `du -x -s`
```

You should run it with no CPU `quota` on it.

The PC of kuhy has 16 threads and an `NVMe` `ext4` disk.
It held `2.2 TB` and `18.4 M` paths on `/`.
His PC kept `/home` and `/` on the same filesystem.
On 2026-11-20, kuhy did these 4 runs:

- The first run had a part cold cache.
- The first run took `22.6 s` and found `18.45 M` paths.
- The next run had a dropped cache and a few minutes of more load.
- The next run took `19.4 s` and found `18.40 M` paths.
- The third run had a warm cache, took `21.0 s`, and found `17.75 M` paths.
- The fourth run used `drop_caches=3` to drop the cache right before it.
- The fourth run took `20.6 s` and found `17.75 M` paths.

The median run took a time of about `20.7 s`.
The 4 runs took a time from `19.4 s` to `22.6 s`.
Cold runs and warm runs take about the same time.
The kernel time in `getdents` and `fstatat` sets the cap, not disk reads.
The kernel took about 270 of the 300 `CPU-seconds`.
The peak RSS hit a size of about `1.7 GB`.
The scan gave the top folder by size, `/home`, `1,794,943,549,440` bytes.
`du -x -s -B1` gave it `1,795,196,551,168` bytes.
Files changed between the two runs, and that gave the gap of `0.014 %`.

## These steps check the code

```sh
scripts/check.sh                         # this runs the checks: `gofmt`, `vet`, `go test -race`, and `selftest`
go build -o /tmp/diskmap . && node e2e/e2e.mjs /tmp/diskmap shots/   # this tests the UI from end to end in `headless` `chromium`
node e2e/pc.mjs /tmp/diskmap shots/        # this tests the PC page in the same way
scripts/pkexec_check.sh                  # this tests a real `pkexec` root delete in a `docker` box
```
