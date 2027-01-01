#!/bin/bash
# The pages the program itself serves (the disk map and the PC page) hold WCAG
# 2.2 AAA. It builds the program, starts it on an empty folder with a history of
# its own, and hands the address to the shared gate.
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
"${UTILS_ROOT:-$HOME/src/utils}/scripts/check_wcag.sh" --url "http://127.0.0.1:$PORT" --pages /,/pc.html
