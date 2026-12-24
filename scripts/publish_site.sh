#!/bin/bash
# Put the browser version on https://kuhy.duckdns.org/apps/diskmap/.
#
#   publish-diskmap            # ~/.local/bin link to this file
#   publish-diskmap --check    # build and test only; flags go to site_app/publish.py
#
# Same command on both PCs. The desktop serves the site, so there it publishes
# directly. The laptop runs the same steps on the desktop, through the `desktop`
# entry in its ~/.ssh/config. What goes live is main on GitHub: push first.
set -euo pipefail

# Runs on the desktop. The laptop sends the text of this function over SSH, so
# it must not use anything else from this file.
publish() (
	set -euo pipefail
	if [[ ! -f ~/services/personal-website-serve/apps/catalog.json ]]; then
		echo "error: $(uname -n) does not serve the site, and its ~/.ssh/config has no 'desktop' entry" >&2
		exit 1
	fi
	git -C ~/src/utils pull -q --ff-only ||
		echo "warning: could not update ~/src/utils, using it as it is" >&2
	# A clone of its own, so work in ~/src/diskmap never gets in the way. It stays
	# in one place: publish.py skips a check that this folder's build passed before.
	src=~/.cache/site-apps/publish/diskmap
	mkdir -p "${src%/*}"
	exec 9>"$src.lock"
	flock 9
	[[ -d "$src/.git" ]] || git clone -q https://github.com/kuhyx/diskmap "$src"
	git -C "$src" fetch -q origin main
	git -C "$src" reset -q --hard FETCH_HEAD
	echo "publishing $(git -C "$src" log -1 --format='%h %s') on $(uname -n)"
	python3 ~/src/utils/site_app/publish.py --repo "$src" "$@" </dev/null
)

# True when `desktop` is this PC, or when SSH knows no such PC.
on_desktop() {
	local host
	host="$(ssh -G desktop 2>/dev/null | awk '$1 == "hostname" { print $2 }')"
	[[ "$host" == desktop || "$(ip -o addr)" == *" $host/"* ]]
}

main() {
	if on_desktop; then
		publish "$@"
		return
	fi
	local code=0
	{
		declare -f publish
		printf 'publish'
		(($# == 0)) || printf ' %q' "$@"
		echo
	} | ssh -o BatchMode=yes desktop bash || code=$?
	((code != 255)) || echo "error: cannot log in to the desktop; is it on, and is the VPN (kuchynet) up?" >&2
	return "$code"
}

main "$@"
