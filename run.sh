#!/bin/bash
# Install what diskmap needs, build it and open the web UI.
#
#   ./run.sh                      # scan / and /home, open a browser tab
#   ./run.sh --root ~/Downloads   # any diskmap flags are passed through
#
# Dependencies:
#   - Go at the version in go.mod. If `go` is missing or older, the official
#     tarball is downloaded to ~/.local/go (no root needed).
#   - xdg-open (xdg-utils) to open the browser. If missing, it is installed
#     with the system package manager via sudo; if that fails, open the
#     printed URL by hand.
set -euo pipefail
cd "$(dirname "$0")"

log() { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33mwarning:\033[0m %s\n' "$*" >&2; }
die() { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

# True when version $1 >= $2 (dotted versions, e.g. 1.27.4).
version_ge() { [[ "$(printf '%s\n%s\n' "$2" "$1" | sort -V | head -n1)" == "$2" ]]; }

download() { # url dest
	if command -v curl >/dev/null; then
		curl -fsSL --retry 3 -o "$2" "$1"
	elif command -v wget >/dev/null; then
		wget -q -O "$2" "$1"
	else
		die "need curl or wget to download $1"
	fi
}

install_pkg() { # package name per manager: apt dnf pacman zypper
	local sudo=()
	(( EUID == 0 )) || sudo=(sudo)
	if command -v apt-get >/dev/null; then
		"${sudo[@]}" apt-get install -y "$1"
	elif command -v dnf >/dev/null; then
		"${sudo[@]}" dnf install -y "$2"
	elif command -v pacman >/dev/null; then
		"${sudo[@]}" pacman -S --needed --noconfirm "$3"
	elif command -v zypper >/dev/null; then
		"${sudo[@]}" zypper install -y "$4"
	else
		return 1
	fi
}

# --- Go ----------------------------------------------------------------------
go_want="$(awk '$1 == "go" { print $2; exit }' go.mod)"
[[ -n "$go_want" ]] || die "cannot read the Go version from go.mod"

local_go="$HOME/.local/go"
[[ -x "$local_go/bin/go" ]] && export PATH="$local_go/bin:$PATH"

go_have=""
if command -v go >/dev/null; then
	go_have="$(go env GOVERSION 2>/dev/null | sed 's/^go//')" || go_have=""
fi

if [[ -z "$go_have" ]] || ! version_ge "$go_have" "$go_want"; then
	log "installing Go $go_want to $local_go (found: ${go_have:-none})"
	case "$(uname -m)" in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	armv6l | armv7l) arch=armv6l ;;
	i386 | i686) arch=386 ;;
	*) die "unsupported CPU $(uname -m); install Go $go_want from https://go.dev/dl/" ;;
	esac
	os="$(uname -s | tr '[:upper:]' '[:lower:]')"
	tmp="$(mktemp -d)"
	trap 'rm -rf "$tmp"' EXIT
	download "https://go.dev/dl/go${go_want}.${os}-${arch}.tar.gz" "$tmp/go.tgz"
	rm -rf "$local_go"
	mkdir -p "$(dirname "$local_go")"
	tar -C "$tmp" -xzf "$tmp/go.tgz"
	mv "$tmp/go" "$local_go"
	export PATH="$local_go/bin:$PATH"
	log "Go $(go env GOVERSION) ready; add $local_go/bin to PATH to use it elsewhere"
else
	log "Go $go_have found"
fi

# --- browser opener ----------------------------------------------------------
if ! command -v xdg-open >/dev/null; then
	log "installing xdg-utils (provides xdg-open)"
	install_pkg xdg-utils xdg-utils xdg-utils xdg-utils ||
		warn "could not install xdg-utils; open the URL printed below by hand"
fi

# --- build and run -----------------------------------------------------------
log "building diskmap"
go build -trimpath -o ./diskmap .

log "starting diskmap (Ctrl-C to stop)"
exec ./diskmap "$@"
