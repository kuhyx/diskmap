# diskmap

Go (stdlib only) disk usage scanner + embedded loopback web UI (`web/`, plain
ES module JS, no build step). Packages: `scan` (parallel walker, compact
tree), `pc` (measures the PC, keeps its history in `~/.local/state/diskmap/history`), `trash` (freedesktop Trash / permanent delete), `server` (HTTP API,
loopback + token guards). `main.go`/`serve.go` wire the CLI.

- Gate: `scripts/check.sh` (gofmt, go vet, go test -race, selftest).
- Benchmark: `./bench.sh [--du] [ROOT...]` outside CPU caps (systemd-run).
- Tests never touch real data: trash tests set `XDG_DATA_HOME` to a temp dir.
- Browser version: push, then `scripts/publish_site.sh` (`publish-diskmap` in `~/.local/bin`) on the desktop or the laptop.

## Commands
- deploy: `git -C ~/src/diskmap pull --ff-only && cd ~/src/diskmap && go build -trimpath -o ~/.local/bin/diskmap . && ~/.local/bin/diskmap --selftest && scripts/install_recorder.sh`
- run: `./run.sh`
- test: `scripts/check.sh`
- test-changed: `scripts/test_changed.sh`
- lint: n/a: dropped (kuhy, 2026-11-27)
- coverage: n/a: dropped (kuhy, 2026-11-27)
- coverage-gaps: n/a: dropped (kuhy, 2026-11-27)
