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

# nouveau tells the load of the GPU only to root, so a small system service
# passes it on. It runs a copy that only root can change.
# Undo: sudo systemctl disable --now diskmap-gpu; sudo rm -r /usr/local/lib/diskmap /etc/systemd/system/diskmap-gpu.service
compgen -G "/sys/bus/pci/drivers/nouveau/0000:*" >/dev/null || exit 0
sudo install -D -o root -g root -m 755 "$bin" /usr/local/lib/diskmap/diskmap
sudo tee /etc/systemd/system/diskmap-gpu.service >/dev/null <<'UNIT'
[Unit]
Description=diskmap GPU feed (load and memory per program, which nouveau tells only to root)

[Service]
ExecStart=/usr/local/lib/diskmap/diskmap --gpu-feed
Restart=on-failure
RestartSec=30
Nice=5
MemoryMax=100M
RuntimeDirectory=diskmap
CapabilityBoundingSet=
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateNetwork=yes
RestrictAddressFamilies=none
MemoryDenyWriteExecute=yes
SystemCallArchitectures=native

[Install]
WantedBy=multi-user.target
UNIT
sudo systemctl daemon-reload
sudo systemctl enable --quiet diskmap-gpu.service
sudo systemctl restart diskmap-gpu.service
sleep 2
systemctl is-active --quiet diskmap-gpu.service && [[ -s /run/diskmap/gpu.json ]] && echo "GPU feed runs"
