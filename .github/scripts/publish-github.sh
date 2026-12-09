#!/bin/sh
# Publish a signed release on GitHub.
#
#   publish-github.sh <tag> <dist> <notes-file>
#
# Reads GITHUB_REPOSITORY, and GH_TOKEN for gh.
#
# A tag with a suffix, v1.2.3-rc.1, is published as a pre-release and never as
# latest. A plain tag is made latest only when no published release has a
# higher plain version: installed copies take GitHub's latest when the download
# site fails, and an older fix cut after a newer release must not become it.
# Running it again for a tag already released replaces that release's files.
set -eu

tag=$1 dist=$2 notes=$3
repo=${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is not set}
err=$(mktemp)
trap 'rm -f "$err"' EXIT

die() { echo "::error::$*" >&2; exit 1; }

# found <gh arguments>: prints gh's answer; nothing if there is no such
# release. Any other failure stops the run, so that it is never taken for none.
found() {
	if out=$(gh release view "$@" 2>"$err"); then
		printf '%s\n' "$out"
	elif ! grep -Eq 'release not found|HTTP 404' "$err"; then
		cat "$err" >&2
		die "could not ask GitHub about its releases"
	fi
}

pre=
case $tag in *-*) pre=1 ;; esac

latest=false
if [ -z "$pre" ]; then
	published=$(gh api --paginate "repos/$repo/releases?per_page=100" \
		--jq '.[] | select((.draft or .prerelease) | not) | .tag_name')
	highest=$(printf '%s\n' "$published" "$tag" | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | tail -n 1)
	if [ "$highest" = "$tag" ]; then
		latest=true
	else
		echo "$highest is higher than $tag, so $tag is not made the latest"
	fi
fi

before=$(found --json tagName --jq .tagName)
existing=$(found "$tag" --json tagName --jq .tagName)

# latest.json names the download site's latest and is not a release file.
set -- "$dist"/*
for f; do
	shift
	[ "${f##*/}" = latest.json ] || set -- "$@" "$f"
done

if [ -n "$existing" ]; then
	gh release upload "$tag" "$@" --clobber
else
	gh release create "$tag" "$@" --title "$tag" --notes-file "$notes" \
		--latest=$latest ${pre:+--prerelease}
fi

# gh release create has lost --latest=false on the way before, so it is said
# again by the release's id, and then checked.
id=$(gh release view "$tag" --json databaseId --jq .databaseId)
case $id in "" | *[!0-9]*) die "could not find $tag's release id" ;; esac
gh api -X PATCH "repos/$repo/releases/$id" -f make_latest=$latest >/dev/null

now=$(found --json tagName --jq .tagName)
if [ "$latest" = true ]; then
	[ "$now" = "$tag" ] || die "$tag is published, but GitHub's latest release is ${now:-none}; mark $tag latest by hand"
elif [ "$now" = "$tag" ]; then
	die "$tag is marked latest and should not be; mark ${before:-the previous release} latest again now"
fi
