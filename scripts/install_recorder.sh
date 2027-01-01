#!/bin/bash
# Keep the PC's history growing: a user service that runs `diskmap --record`.
# Run it again after a new build; it restarts the service with that build.
set -euo pipefail
bin="$HOME/.local/bin/diskmap"
unit="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user/diskmap-recorder.service"
[[ -x "$bin" ]] || { echo "build diskmap to $bin first" >&2; exit 1; }
mkdir -p "$(dirname "$unit")"
cat >"$unit" <<'UNIT'
[Unit]
Description=diskmap recorder (CPU, RAM, GPU, network, disk and heat history)

[Service]
ExecStart=%h/.local/bin/diskmap --record
Restart=on-failure
RestartSec=10
Nice=5
MemoryMax=300M

[Install]
WantedBy=default.target
UNIT
systemctl --user daemon-reload
systemctl --user enable --quiet diskmap-recorder.service
systemctl --user restart diskmap-recorder.service
sleep 1
systemctl --user is-active --quiet diskmap-recorder.service && echo "recorder runs"
