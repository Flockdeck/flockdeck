#!/bin/sh
# Installs a Flockdeck binary that was copied to this machine by hand, the
# desktop window (flockdeck-app) when it sits beside it, and a systemd user
# unit that runs "flockdeck serve". It downloads nothing.
# See ide/docs/headless.md.
set -eu

usage() {
	cat <<'USAGE'
usage: install.sh [--no-service] [--no-app] BINARY

  BINARY        the flockdeck program built for this machine
  --no-service  do not install or start the systemd user unit
  --no-app      do not install flockdeck-app, which is installed when it is
                in the same directory as BINARY

flockdeck.service must be in the same directory as this script.
USAGE
}

die() {
	echo "install.sh: $*" >&2
	exit 1
}

service=yes
app=yes
binary=
while [ $# -gt 0 ]; do
	case $1 in
	--no-service) service=no ;;
	--no-app) app=no ;;
	-h | --help)
		usage
		exit 0
		;;
	-*)
		usage >&2
		exit 2
		;;
	*)
		[ -z "$binary" ] || die "name one binary"
		binary=$1
		;;
	esac
	shift
done
if [ -z "$binary" ]; then
	usage >&2
	exit 2
fi

[ "$(uname -s)" = Linux ] || die "this script is for Linux"
if [ "$(id -u)" = 0 ] && [ -n "${SUDO_USER:-}" ]; then
	die "run it as the user who will use Flockdeck, without sudo"
fi
[ -n "${HOME:-}" ] || die "HOME is not set"
[ -f "$binary" ] || die "no such file: $binary"

here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
unit=$here/flockdeck.service
# In a clone, the unit is with the other Linux packaging files.
[ -f "$unit" ] || unit=$here/../build/linux/flockdeck.service
if [ "$service" = yes ] && [ ! -f "$unit" ]; then
	die "flockdeck.service is not next to this script"
fi

bindir=$HOME/.local/bin
dest=$bindir/flockdeck
mkdir -p "$bindir"
new=$(mktemp "$bindir/.flockdeck.XXXXXX")
trap 'rm -f "$new"' EXIT
cp -- "$binary" "$new"
chmod 755 "$new"
# Run before it replaces anything: this catches a build for another processor.
version=$("$new" version) || die "$binary does not run here (this machine is $(uname -m))"
if [ -f "$dest" ] && ! cmp -s "$new" "$dest"; then
	mv -f -- "$dest" "$dest.old"
	echo "kept the program that was there as $dest.old"
fi
mv -f -- "$new" "$dest"
echo "installed flockdeck $version to $dest"

# The window goes beside the host: "flockdeck" with no command starts it from
# there. A machine with no screen has no use for it (--no-app).
window=$(dirname -- "$binary")/flockdeck-app
if [ "$app" = yes ] && [ -f "$window" ]; then
	appdest=$bindir/flockdeck-app
	appnew=$(mktemp "$bindir/.flockdeck-app.XXXXXX")
	trap 'rm -f "$new" "$appnew"' EXIT
	cp -- "$window" "$appnew"
	chmod 755 "$appnew"
	if [ -f "$appdest" ] && ! cmp -s "$appnew" "$appdest"; then
		mv -f -- "$appdest" "$appdest.old"
		echo "kept the window that was there as $appdest.old"
	fi
	mv -f -- "$appnew" "$appdest"
	echo "installed flockdeck-app to $appdest"
fi

case ":$PATH:" in
*":$bindir:"*) ;;
*) echo "note: $bindir is not on your PATH; add it, or type $dest" ;;
esac
command -v git >/dev/null 2>&1 || echo "note: git was not found; Flockdeck needs it"
if ! command -v claude >/dev/null 2>&1 && [ ! -x "$bindir/claude" ]; then
	echo "note: Claude Code was not found; install 2.1.269 or later before starting a session"
fi

[ "$service" = yes ] || exit 0

units=${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user
mkdir -p "$units"
# The unit names the program the Linux packages install. This script installs
# it in the home directory instead.
mine=$(mktemp "$units/.flockdeck.XXXXXX")
trap 'rm -f "$new" "${appnew:-}" "$mine"' EXIT
sed 's|^ExecStart=/usr/bin/|ExecStart=%h/.local/bin/|' "$unit" >"$mine"
if [ -f "$units/flockdeck.service" ] && ! cmp -s "$mine" "$units/flockdeck.service"; then
	cp -- "$units/flockdeck.service" "$units/flockdeck.service.old"
	echo "kept the unit that was there as $units/flockdeck.service.old"
fi
mv -f -- "$mine" "$units/flockdeck.service"
chmod 644 "$units/flockdeck.service"
echo "installed $units/flockdeck.service"

if ! command -v systemctl >/dev/null 2>&1 || ! systemctl --user daemon-reload >/dev/null 2>&1; then
	echo "no systemd user manager answered, so nothing was started."
	echo "Run \"$dest serve\" yourself, or log in over SSH as this user and run this script again."
	exit 0
fi
# A restart ends every terminal and session, so a running host is left alone.
if systemctl --user is-active --quiet flockdeck; then
	systemctl --user enable flockdeck
	echo "the host is still running the earlier program. Restarting it ends its sessions:"
	echo "  systemctl --user restart flockdeck"
else
	systemctl --user enable --now flockdeck
	echo "started. Check it with: systemctl --user status flockdeck"
fi

# Without lingering, the host stops when you log out.
user=$(id -un)
if loginctl enable-linger "$user" >/dev/null 2>&1; then
	echo "lingering is on: the host keeps running after you log out"
else
	echo "to keep the host running after you log out:"
	echo "  sudo loginctl enable-linger $user"
fi
