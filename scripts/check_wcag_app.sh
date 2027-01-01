#!/bin/bash
# The pages the program itself serves (the disk map and the PC page) hold WCAG
# 2.2 AAA. It builds the program, starts it on an empty folder with a history of
# its own, and hands the address to the shared gate. The browser version of the
# map page is built and measured too.
set -euo pipefail
cd "$(dirname "$0")/.."

readonly PORT="${DISKMAP_WCAG_PORT:-18766}"
tmp="$(mktemp -d)"
server=""
trap '[[ -z "$server" ]] || kill "$server" 2>/dev/null; rm -rf "$tmp"' EXIT

go build -o "$tmp/bin/diskmap" .
mkdir "$tmp/root"
printf 'made up\n' >"$tmp/root/file.txt"
XDG_STATE_HOME="$tmp" XDG_DATA_HOME="$tmp" \
    "$tmp/bin/diskmap" -pc -no-browser -port "$PORT" -root "$tmp/root" >/dev/null &
server=$!

for _ in $(seq 50); do
    curl -sf "http://127.0.0.1:$PORT/" >/dev/null && break
    kill -0 "$server"
    sleep 0.2
done
gate="${UTILS_ROOT:-$HOME/src/utils}/scripts/check_wcag.sh"
"$gate" --url "http://127.0.0.1:$PORT" --pages /,/pc.html
# What no shared tool measures: each abbreviation tells its long form (3.1.4).
uv run -q --with playwright python scripts/check_abbr.py "http://127.0.0.1:$PORT"
# The browser version, built as [site_app] of repo-contract.toml says.
"$gate" --repo .
