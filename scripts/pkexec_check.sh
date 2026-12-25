#!/bin/bash
# Checks the root delete with the real pkexec and polkitd of this PC, in a
# throwaway container, so no password prompt opens. Needs docker. /usr and the
# package list are read-only in there; every delete hits the container's /etc.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
chmod 755 "$tmp"
go build -trimpath -o "$tmp/diskmap" .
timeout 60 docker run --rm -i --init --network none -v /usr:/usr:ro -v /etc/pam.d:/etc/pam.d:ro \
	-v /var/lib/pacman/local:/var/lib/pacman/local:ro -v "$tmp:/t:ro" archlinux:latest /usr/bin/bash -s <<"GUEST"
set -euo pipefail
fail() { echo "FAIL: $*" >&2; exit 1; }
wait_for() { for _ in $(seq 200); do "$@" >/dev/null 2>&1 && return; sleep 0.05; done; fail "timeout: $*"; }

ldconfig
systemd-sysusers 2>/dev/null || true
useradd -m tester
mkdir -p /run/dbus /etc/polkit-1/rules.d /etc/dm-test /etc/dm-test2
echo data | tee /etc/dm-test/x >/etc/dm-test2/x
dbus-uuidgen --ensure=/etc/machine-id
dbus-daemon --system --fork

polkit_up() { dbus-send --system --print-reply --dest=org.freedesktop.DBus / org.freedesktop.DBus.GetNameOwner string:org.freedesktop.PolicyKit1; }
as_tester() { setpriv --reuid tester --regid tester --init-groups env HOME=/home/tester "$@"; }
rule=/etc/polkit-1/rules.d/49-dm-test.rules
echo "polkit.addRule(function(a, s) { if (s.user == 'tester') return polkit.Result.YES; });" >"$rule"
chmod 755 /etc/polkit-1/rules.d
/usr/lib/polkit-1/polkitd --no-debug >/dev/null 2>&1 &
polkitd=$!
wait_for polkit_up

url=http://127.0.0.1:18765
as_tester /t/diskmap --root /etc --port 18765 --no-browser >/dev/null &
wait_for curl -sf "$url/"
token="$(curl -sf "$url/" | sed -n 's/.*DISKMAP_TOKEN = "\([0-9a-f]*\)".*/\1/p')"
[[ -n "$token" ]] || fail "no token"
scanned() { curl -sf -H "X-Token: $token" "$url/api/progress" | jq -e .progress.done; }
wait_for scanned

# Prints the results of one delete; a slow one is followed through /api/job.
del() {
	local job
	job="$(curl -sf -H "X-Token: $token" -H "Origin: $url" -H "Content-Type: application/json" -d "$1" "$url/api/delete")"
	while [[ "$(jq .done <<<"$job")" == false ]]; do
		job="$(curl -sf -H "X-Token: $token" "$url/api/job?id=$(jq .id <<<"$job")")"
	done
	jq -c .results <<<"$job"
}
root_del() { del "{\"paths\":[\"$1\"],\"permanent\":true,\"elevate\":true}"; }

r="$(del '{"paths":["/etc/dm-test"]}')"; echo "trash dm-test: $r"
[[ "$(jq ".[0].needs_root" <<<"$r")" == true && -e /etc/dm-test/x ]] || fail "no needs_root"
r="$(root_del /etc/dm-test)"; echo "root delete dm-test: $r"
[[ "$(jq ".[0].ok" <<<"$r")" == true && ! -e /etc/dm-test ]] || fail "root delete"
# With polkit gone pkexec can only say no, so just the kept root helper can do this one.
kill "$polkitd"; wait "$polkitd" || true
rm "$rule"
if as_tester pkexec --disable-internal-agent /usr/bin/true 2>/dev/null; then fail "pkexec still says yes"; fi
r="$(root_del /etc/dm-test2)"; echo "root delete dm-test2: $r"
[[ "$(jq ".[0].ok" <<<"$r")" == true && ! -e /etc/dm-test2 ]] || fail "second root delete asked again"
r="$(del '{"paths":["/etc/pacman.d"]}')"; echo "trash pacman.d: $r"
[[ "$(jq ".[0].needs_root and .[0].owned" <<<"$r")" == true && -d /etc/pacman.d ]] || fail "pacman.d not owned/needs_root"
echo "PKEXEC PASS"
GUEST
