#!/usr/bin/env bash
# Checks a release on this machine as the linux job of .github/workflows/ide.yml
# does, for while Actions cannot run it. It stops at the first failure and
# prints each step with its result and time.
#
# The order is cheapest first, except that the web client is built before
# the Go tests, as in CI: they list the built client in internal/webui/dist.
#
#   format, tidy and vet     gofmt; go mod tidy -diff in both modules; go vet
#                            for windows, linux and darwin (the desktop app's
#                            module for windows only: wails needs cgo for the
#                            others)
#   web                      typecheck, the suite (scripts/test.mjs caps each
#                            process's heap), and the build, which fails past
#                            a first-load budget (src/bundle/budget.ts)
#   guards                   internal/repoguard and internal/testiso/...
#   light packages           every other package, two at a time
#   vcs, gitx, flockdeck     the heavy packages, each alone at -p 1
#   build, shell scripts     the host built into a temporary folder; every
#                            tracked .sh parses
#
# It refuses to start while a vcs.test, gitx.test or flockdeck.test of
# another run is going, and waits for one to end before each heavy package:
# two at once have run this machine out of memory. Packages named acp or
# permprobe are never run.
#
# Not here, as CI does them on Linux alone: the symlink and no-display tests,
# the GTK desktop window and release archives, and the js-debug smoke test.
# npm ci is not run: node_modules is used as it is.
#
# TEST_CONCURRENCY sets how many web test files run at once (4 by default).
# LOCALCHECK_FROM names the step to start at, by the name in the first column
# of the calls at the end, such as vcs after a run that stopped there.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

heavy=(./ide/internal/vcs ./internal/gitx ./ide/cmd/flockdeck)
guards=(./internal/repoguard ./internal/testiso/...)
tmp=$(mktemp -d)
results=()
current=""
began=$SECONDS

table() {
	echo
	printf '%-28s %-6s %6s\n' step result secs
	for r in "${results[@]}"; do
		IFS='|' read -r name result secs <<<"$r"
		printf '%-28s %-6s %6s\n' "$name" "$result" "$secs"
	done
	printf '%-28s %-6s %6s\n' total "" "$((SECONDS - began))"
}

finish() {
	status=$?
	if [ "$status" -ne 0 ] && [ -n "$current" ]; then
		results+=("$current|FAIL|$((SECONDS - started))")
	fi
	table
	rm -rf "$tmp"
	exit "$status"
}
trap finish EXIT

# step runs a function as one step of the table, named key for
# LOCALCHECK_FROM. A failing command in it ends the script, and finish marks
# the step failed.
from=${LOCALCHECK_FROM:-}
step() {
	if [ -n "$from" ] && [ "$1" != "$from" ]; then
		results+=("$2|skip|0")
		return
	fi
	from=""
	current=$2
	started=$SECONDS
	echo
	echo "== $current"
	"$3"
	results+=("$current|pass|$((SECONDS - started))")
	current=""
}

# heavyRunning lists the heavy test processes running now.
heavyRunning() {
	if command -v powershell >/dev/null 2>&1; then
		powershell -NoProfile -Command 'Get-Process -Name vcs.test,gitx.test,flockdeck.test -ErrorAction SilentlyContinue | ForEach-Object { "$($_.Name) $($_.Id)" }; exit 0' | tr -d '\r'
	else
		pgrep -l -f '(vcs|gitx|flockdeck)\.test' || true
	fi
}

refuseIfBusy() {
	running=$(heavyRunning)
	if [ -n "$running" ]; then
		echo "localcheck: another heavy test run is going; wait for it to end:" >&2
		echo "$running" >&2
		return 1
	fi
}

format() {
	unformatted=$(gofmt -l cmd ide internal)
	if [ -n "$unformatted" ]; then
		echo "not gofmt'd:" >&2
		echo "$unformatted" >&2
		return 1
	fi
}

tidy() {
	go mod tidy -diff
	(cd ide/cmd/flockdeck-app && go mod tidy -diff)
}

vet() {
	for os in windows linux darwin; do
		echo "go vet, GOOS=$os"
		GOOS=$os go vet ./...
	done
	echo "go vet, the desktop app, GOOS=windows"
	(cd ide/cmd/flockdeck-app && GOOS=windows go vet ./...)
}

webTypecheck() { (cd ide/web && npm run typecheck); }
webSuite() { (cd ide/web && TEST_CONCURRENCY="${TEST_CONCURRENCY:-4}" npm test); }
webBuild() { (cd ide/web && npm run build); }

guardTests() { go test -p 1 -timeout 20m "${guards[@]}"; }

lightTests() {
	exclude=$(printf '%s\n' "${heavy[@]}" | sed 's#^\./#github.com/jmwri/flockdeck/#')
	all=$(go list ./...)
	mapfile -t light < <(echo "$all" |
		grep -v -E '/acp(/|$)|permprobe' |
		grep -v -F -x "$exclude" |
		grep -v -E '/internal/repoguard$|/internal/testiso(/|$)')
	go test -p 2 -timeout 20m "${light[@]}"
}

# waitIfBusy waits for another run's heavy test to end.
waitIfBusy() {
	running=$(heavyRunning)
	if [ -n "$running" ]; then
		echo "localcheck: waiting for another heavy test run to end:"
		echo "$running"
	fi
	while [ -n "$running" ]; do
		sleep 20
		running=$(heavyRunning)
	done
}

heavyTest() {
	waitIfBusy
	go test -p 1 -timeout 20m "$1"
}
vcsTests() { heavyTest ./ide/internal/vcs; }
gitxTests() { heavyTest ./internal/gitx; }
flockdeckTests() { heavyTest ./ide/cmd/flockdeck; }

hostBuild() { go build -o "$tmp/flockdeck$(go env GOEXE)" ./ide/cmd/flockdeck; }
shellParse() { git ls-files '*.sh' | xargs -n1 bash -n; }

refuseIfBusy
step gofmt "gofmt" format
step tidy "tidy, both modules" tidy
step vet "vet, three systems" vet
step typecheck "web typecheck" webTypecheck
step websuite "web suite" webSuite
step webbuild "web build and budgets" webBuild
step guards "guards" guardTests
step light "light packages, -p 2" lightTests
step vcs "vcs, -p 1" vcsTests
step gitx "gitx, -p 1" gitxTests
step flockdeck "ide/cmd/flockdeck, -p 1" flockdeckTests
step build "host build" hostBuild
step shell "shell scripts parse" shellParse
if [ -n "$from" ]; then
	echo "localcheck: no step is named $from" >&2
	exit 2
fi
echo
echo "localcheck: every step passed"
