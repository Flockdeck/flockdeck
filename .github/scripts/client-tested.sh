#!/bin/sh
# Says whether ide.yml ran the client's tests on commit $1 and they passed:
# a push run of that commit that succeeded with its linux job's Client step
# run, not skipped as for a change of prose alone. Writes tested=true to
# GITHUB_OUTPUT then, and nothing otherwise, so that an error looking, or
# no such run, leaves the tests to run again.
#
# Needs gh, with GH_TOKEN allowed to read the repository's actions.
set -u
out=${GITHUB_OUTPUT:-/dev/stdout}
sha=$1
for id in $(gh run list --workflow ide.yml --commit "$sha" --event push --status success --json databaseId --jq '.[].databaseId' 2>/dev/null); do
	ran=$(gh run view "$id" --json jobs --jq '.jobs[] | select(.name == "linux") | .steps[] | select(.name == "Client") | .conclusion' 2>/dev/null)
	if [ "$ran" = success ]; then
		echo "Client tested by run $id of ide.yml"
		echo tested=true >>"$out"
		exit 0
	fi
done
echo "No passing ide.yml push run of $sha ran the client's tests; running them here"
