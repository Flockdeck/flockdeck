#!/bin/sh
# Runs the desktop app for real: builds it, then ide/build/appsmoke starts
# the host the Host step built and the app against it, with a state directory
# of their own, and checks that the app connects, starts its tray and quits
# with the host. On Linux it runs under a virtual display. Run from anywhere
# in the checkout, after the Host step.
set -eu
cd "$(git rev-parse --show-toplevel)"
ext=""
cgo=1
if [ "${RUNNER_OS:-}" = Windows ]; then
  ext=.exe
  cgo=0
fi
out="${RUNNER_TEMP:-${TMPDIR:-/tmp}}/appsmoke"
mkdir -p "$out"
(cd ide/cmd/flockdeck-app && CGO_ENABLED=$cgo go build -o "$out/flockdeck-app$ext" .)
go build -o "$out/appsmoke$ext" ./ide/build/appsmoke
run=""
if [ "${RUNNER_OS:-}" = Linux ]; then
  command -v xvfb-run >/dev/null || sudo apt-get install -y xvfb
  run="xvfb-run -a"
  if command -v dbus-run-session >/dev/null; then
    run="$run dbus-run-session --"
  fi
fi
# shellcheck disable=SC2086 # run is a command prefix, split on purpose
$run "$out/appsmoke$ext" -host "./flockdeck$ext" -app "$out/flockdeck-app$ext" -timeout 90s
