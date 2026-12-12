#!/bin/sh
# Debugs Node.js programs with the real js-debug: fetches a pinned release of
# its DAP server, checks it against the release's sha256, and runs
# TestWithJSDebug in ide/internal/debug against it. Needs node on the PATH.
set -eu
cd "$(git rev-parse --show-toplevel)"
version=v1.151.0
sum=e106f4b93e28240a6d02587709c9b243b866f0fa4a2db3fc44d6e7f69bef27d4
dir="${RUNNER_TEMP:-${TMPDIR:-/tmp}}/js-debug-$version"
mkdir -p "$dir"
archive="$dir/js-debug-dap.tar.gz"
curl -fsSL --retry 3 -o "$archive" "https://github.com/microsoft/vscode-js-debug/releases/download/$version/js-debug-dap-$version.tar.gz"
echo "$sum  $archive" | sha256sum -c -
tar -xzf "$archive" -C "$dir"
FLOCKDECK_JSDEBUG="$dir/js-debug/src/dapDebugServer.js" \
  go test -count=1 -timeout 2m -run '^TestWithJSDebug$' -v ./ide/internal/debug
