#!/bin/sh
# Says whether a pull request changes what the desktop app is built from, so
# that its build and tests, which need cgo and GTK, run only then. Writes
# run=true to GITHUB_OUTPUT when it does. In through the environment:
#
#   BASE  the commit the pull request is merged into.
#
# The checkout is the merge commit alone; the base is fetched the same way,
# and the two trees are all a diff needs.
set -eu
git fetch --no-tags --depth=1 origin "$BASE"
if git diff --name-only "$BASE" HEAD | grep -Eq '^(ide/cmd/flockdeck-app/|ide/internal/desk/|internal/selfupdate/|ide/build/pack/|ide/build/appsmoke/|go\.(mod|sum)$|\.github/workflows/ide\.yml$|\.github/scripts/app-(changed|smoke)\.sh$)'; then
	echo run=true >>"$GITHUB_OUTPUT"
fi
