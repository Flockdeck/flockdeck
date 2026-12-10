# Release workflow for v* tags

Task T384, written 9 Dec 2026 on branch `t384-release-workflow`. Nothing was
pushed, tagged or published, and the workflow has never run on GitHub.

## What a tag does

| Tag | GitHub | dl.flockdeck.ai | Notes file |
| --- | --- | --- | --- |
| `v1.0.0` | release, latest unless a higher plain version is published | `/v1.0.0/`, then `/latest/` and `latest.json` unless `latest.json` names a newer one | required |
| `v1.0.0-rc.1` | pre-release, never latest | `/v1.0.0-rc.1/` only | generated if absent |
| `v0.x`, `v1`, `v1.0` | refused before the build | nothing | |
| `ide-v*` | `ide-release.yml`, unchanged: pre-release, never latest | nothing | |

`releases.json` is not written. The earlier Flockdeck reads it for its version picker, but no
release ever published one (the address answers 403 today), so the picker uses
GitHub's list. `latest.json` and the per-version `manifest.json` are what the
update itself needs.

## Assets of v1.0.0

`flockdeck_v1.0.0_` followed by `windows_amd64.zip`, `windows_arm64.zip`,
`windows-installer.exe`, `darwin_amd64.tar.gz`, `darwin_amd64.zip`,
`darwin_arm64.tar.gz`, `darwin_arm64.zip`, `linux_amd64.tar.gz`,
`linux_arm64.tar.gz`, `linux_amd64.deb`, `linux_arm64.deb`,
`linux_amd64.rpm`, `linux_arm64.rpm`, `web.tar.gz` and `web_hashes.txt`;
and `checksums.txt`, `checksums.txt.sig`, `manifest.json`,
`manifest.json.sig`.

One name differs from `ide-release.yml`: the installer is
`windows-installer.exe`, as every v release has called it, because the site's
button links `/latest/flockdeck_windows-installer.exe`.

The earlier Flockdeck takes the file ending `_<os>_<arch>.zip` (Windows) or `.tar.gz`, needs
the `flockdeck_v1.0.0_` prefix, and reads `flockdeck(.exe)` from the archive's
root. `pack` puts it there. The zip has no `flockdeck-chat.exe`, so an
updated Windows copy keeps the old one beside the new program.

## Hosted client image

`Dockerfile.ide-client` in flockdeck-relay (read at origin/main `70151cd`)
downloads `flockdeck_${CLIENT_TAG}_web.tar.gz` and
`flockdeck_${CLIENT_TAG}_web_hashes.txt`. For v1.0.0 those are
`flockdeck_v1.0.0_web.tar.gz` and `flockdeck_v1.0.0_web_hashes.txt`, so the
pattern needs no change. Set `CLIENT_TAG=v1.0.0` and `CLIENT_SHA256` to the
published tarball's hash, tag the relay repository `ide-client-v<version>`,
and update the image pin.

## Checked locally

- `actionlint` on `release.yml` and `ide-release.yml`.
- Tests of `cmd/release` (including a new one for the latest rule against a
  fake `gh`) and `ide/build/winres`.
- `pack` for `v1.0.0-rc.1`: `flockdeck.exe version` prints `v1.0.0-rc.1`; both
  Windows programs have file and product version 1.0.0.0.
- nfpm 2.43.0: deb and rpm versions are `1.0.0~rc.1` and `1.0.0`.
- `cmd/release -sums` and `-sign -test-key` on a v1.0.0 directory (real Windows
  amd64 zip, stand-ins for the rest), then the earlier Flockdeck's `selfupdate` code with
  the throwaway key: `Latest`, `Stage` and `Apply` passed from the site and,
  with the site failing, from a fake GitHub. The applied program prints
  `v1.0.0`. The key and the test were deleted.

Not checked: the workflow on GitHub's runners, the NSIS installer, the macOS
and Linux builds with the window, and `publish-github.sh` against the real
GitHub.

## Repository settings

The `release` environment allows the tags `v*` and `ide-v*` and holds the
secrets `FLOCKDECK_SIGNING_KEY`, `DOWNLOADS_KEY`, `DOWNLOADS_SECRET` and
`DOWNLOADS_BUCKET`, and the variable `DOWNLOADS_ENDPOINT` (the bucket's
S3-compatible endpoint URL). Actions is enabled.

## By hand

Before the tag:

1. Merge to main, so that the tagged commit holds `release.yml`.
2. Optionally push `v1.0.0-rc.1` first. It runs the whole pipeline and reaches
   no installed copy.

After v1.0.0:

1. Mark `ide-v0.1.3` (and any other `ide-v*` release not marked) as a
   pre-release, so the earlier Flockdeck's version picker does not offer it.
2. Regenerate flockdeck-site and flockdeck-docs. The old workflow's
   `followups` job was not brought back: its scripts went with the old app,
   and sitegen still has a separate `-ide-release` section.
3. Build the hosted client image, as above.
4. Tell anyone on an `ide-v0.1.x` build to install v1.0.0 by hand: those
   builds read only `ide-v*` tags.
