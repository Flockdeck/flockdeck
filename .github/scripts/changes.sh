#!/bin/sh
# Says what a change touches, so that ide.yml runs only the steps it needs.
# Writes to GITHUB_OUTPUT:
#
#   code=true  unless every changed file is prose that no build or test reads
#   app=true   when it changes what the desktop app is built from, whose build
#              and tests need cgo and GTK
#
# In through the environment:
#
#   BASE  the commit the change is compared with: a pull request's base, or
#         the commit main pointed at before a push. Empty or all zeros (a new
#         branch) compares nothing and says both.
#
# The checkout is the merge commit alone; the base is fetched the same way,
# and the two trees are all a diff needs. A base that cannot be fetched (a
# push that rewrote history) says both too.
set -eu
out=${GITHUB_OUTPUT:-/dev/stdout}

all() {
	echo code=true >>"$out"
	echo app=true >>"$out"
	exit 0
}

case "${BASE:-0}" in *[!0]*) ;; *) all ;; esac
git fetch --no-tags --depth=1 origin "$BASE" 2>/dev/null || all

# NUL-separated names, so that git quotes nothing, and no renames, so that a
# moved file counts at both of its paths.
changed() { git diff --no-renames -z --name-only "$BASE" HEAD; }

# Prose that only people read. ide/docs/channel.md is not here: proto_test.go
# and remote.test.ts quote it. docs/releases is not either: the notes are
# embedded and tested.
prose='^(README\.md|ide/README\.md|docs/testing\.md|\.github/[^/]+\.md|ide/docs/[^/]+\.md)$'
if changed | grep -zEvq "$prose" || changed | grep -zxq 'ide/docs/channel\.md'; then
	echo code=true >>"$out"
fi

app='^(ide/cmd/flockdeck-app/|ide/internal/desk/|internal/selfupdate/|ide/build/pack/|ide/build/appsmoke/|go\.(mod|sum)$|\.github/workflows/ide\.yml$|\.github/scripts/(changes|app-smoke)\.sh$)'
if changed | grep -zEq "$app"; then
	echo app=true >>"$out"
fi
