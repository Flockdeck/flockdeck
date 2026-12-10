# Old app to v1.0.0: end-to-end run on Windows

Task T385, run on 9 Dec 2026 on branch `t385-e2e`, from `v1/ide-successor` at
`6e14540f`. Windows 11, amd64, Go 1.27.0, Node 24.20.0. Nothing was pushed,
tagged or published.

A build of the earlier Flockdeck updated itself to a v1.0.0 build from a local feed, and the
result started, imported the account and projects, fetched its window and could
be rolled back. All eight checks passed. The pre-push run found one test
failure on the integration branch, fixed in `46cd91c5`.

## How the test builds differ from real ones

Both programs were built with `go build -overlay`, so no file in either tree
changed. The overlay replaces:

- the release public key with a throwaway one made by
  `cmd/release -keygen` (the private key stayed in the temp directory);
- `siteURL`, `githubAPIURL` and `githubURL` in `internal/selfupdate/site.go`,
  and `githubAPI` in `ide/internal/update/releases.go`, with
  `http://127.0.0.1:18777`;
- for the window fetch only (check 6, fetch), `openBrowser` in
  `launch_windows.go` with a function that writes a marker file.

The zip is `pack`'s, with `flockdeck-app.exe` swapped for a stub that records
that it ran. The five other platform archives were stand-in text files, because
the signer refuses a release without all six.

Every run had a clean environment (`env -i`), temporary `APPDATA`,
`LOCALAPPDATA`, `USERPROFILE`, `HOME` and `TEMP`, no `claude` on `PATH`, and
`HTTP_PROXY`/`HTTPS_PROXY` pointing at a local proxy that refuses everything
and logs it. The only outside hosts any program tried were
`remote.flockdeck.ai` (the IDE host) and `relay.flockdeck.ai` (the earlier Flockdeck), both
refused.

## Commands

The scripts are in `ide-plan/old-app-e2e/`. `$S` is a temp directory holding
them, `$NEW` a worktree of this branch, `$OLD_TAG` the earlier Flockdeck's
last release tag and `$OLD` a worktree at `$OLD_TAG`.
First copy `stub-app.go.txt` to `$S/stub/main.go` and `repack.go.txt` to
`$S/stub/repack.go`.

```sh
# keys and overlays
(cd $NEW && go run ./cmd/release -keygen $S/keys/test.key > $S/keys/test.pub)
node $S/mkoverlay.js $S $NEW $OLD http://127.0.0.1:18777

# the earlier Flockdeck, as its release builds Windows
cd $OLD; export CGO_ENABLED=0 GOFLAGS="-p=1 -overlay=$S/overlay/old.json"
go build -trimpath -ldflags "-s -w -X main.version=$OLD_TAG -H=windowsgui" -o $S/oldbuild/flockdeck.exe .
go build -trimpath -ldflags "-s -w -X main.version=$OLD_TAG" -o $S/oldbuild/flockdeck-chat.exe .

# v1.0.0, as release.yml packs it (client built first: npm run build in ide/web)
cd $NEW; export GOFLAGS="-p=1 -overlay=$S/overlay/new.json"
go run ./ide/build/pack -version v1.0.0 -os windows -arch amd64 -out $S/dist
mv $S/dist/bin $S/bin-new; cp $S/dist/*windows_amd64.zip $S/pack-original.zip
(cd $S/stub && GO111MODULE=off go build -ldflags -H=windowsgui -o flockdeck-app.exe main.go &&
  GO111MODULE=off go run repack.go $S/pack-original.zip $S/dist/flockdeck_v1.0.0_windows_amd64.zip flockdeck-app.exe)
# stand-ins for windows_arm64.zip and the four darwin and linux .tar.gz, then:
go run ./cmd/release -sums -out $S/dist
FLOCKDECK_SIGNING_KEY="$(cat $S/keys/test.key)" go run ./cmd/release -sign -version v1.0.0 \
  -out $S/dist -base http://127.0.0.1:18777 -notes docs/releases/v1.0.0.md

# runs
node $S/feed.js $S &                       # feed on :18777, proxy on :18778
bash $S/setup.sh                           # fresh install of the earlier Flockdeck and old profile
echo tamper > $S/feed-mode                 # or badsig, or ok
$S/run.sh $S/install/flockdeck.exe update
$S/run.sh $S/install/flockdeck.exe         # sets FLOCKDECK_NO_OPEN=1
node $S/probe.js $S/run/appdata/flockdeck-ide projects.list remote.get host.checkUpdate
$S/run.sh $S/install/flockdeck.exe msg send abc hello
$S/run.sh $S/install/flockdeck.exe version
$S/run.sh $S/install/flockdeck.exe update -check
node $S/probe.js $S/run/appdata/flockdeck-ide host.quit
$S/run.sh $S/install/flockdeck.exe update
```

`setup.sh` writes the old profile: `remote.json` with relay
`https://relay.flockdeck.ai`, a fake host id, account id and token and
`enabled: true`, and `projects.json` naming two new git repositories.

## Results

| Check | Result |
| --- | --- |
| 1. The earlier Flockdeck built against the local feed | PASS: `flockdeck $OLD_TAG (windows/amd64)` |
| 2. v1.0.0 packed and signed | PASS |
| 3. Feed serves `latest.json`, manifest, checksums and archive | PASS |
| 4. Old-style profile | PASS |
| 5. `flockdeck update` on the earlier Flockdeck | PASS |
| 6. The updated program | PASS |
| 7. Rollback to the earlier Flockdeck | PASS |
| 8. Tampered archive and wrong signature | PASS |

### 5. Update

```
A newer release is available: v1.0.0 (you have $OLD_TAG)
Downloading 6.7 MB…
Updated to v1.0.0. It will be in use from the next start.
```

The installed `flockdeck.exe` had the same SHA-256 as the one `pack` built.
`flockdeck.exe.old` was left beside it and was gone after the first v1.0.0
start. `flockdeck-chat.exe` is still the earlier one.

### 6. The updated program

- No arguments, with `FLOCKDECK_NO_OPEN=1`: exit 0, one `flockdeck.exe serve`
  left running. `GET /` answered 200 and the WebSocket `hello` reported
  `v1.0.0`.
- Account: the IDE's `remote.json` is
  `{"enabled":true,"relay":"https://remote.flockdeck.ai","credential":"<old token>","imported":true}`,
  a host identity was made, and `remote.get` says `imported: true`. The host
  dialled `remote.flockdeck.ai` (refused by the proxy).
- Projects: `projects.list` had both, `imported: 2` on the first call only,
  `cutover: true` on both calls. `cutover-notice` holds `due`.
- Old files: `remote.json` and `projects.json` byte-identical.
- `flockdeck msg send abc hello`: exit 2, `"msg" is not in this version of
  Flockdeck yet.` with the release and docs links.
- `flockdeck version`: `v1.0.0`.
- `flockdeck update` with the host running: exit 1, `Flockdeck is running.
  Update it in Settings, or quit it and run this again`. `update -check`, and
  `update` after quitting: `Flockdeck v1.0.0 is up to date.`
- `flockdeck -C <project>`, the form the earlier Flockdeck relaunches with: exit 0, host up.
  A second launch kept the same host process.

Fetch (browser opener stubbed, no `FLOCKDECK_NO_OPEN`): the first launch
requested the release list, `checksums.txt`, its signature and the zip, and
`flockdeck-app.exe` appeared beside the host with the stub's SHA-256. The
second launch made no request, left `app-window/last-try` unchanged and started
the window. With the feed tampered, `flockdeck fetch-app` exited 1, placed
nothing and recorded `download does not match its published checksum`; with a
wrong signature it recorded `checksums.txt from GitHub is not signed by the
release key`.

### 7. Rollback

The earlier Flockdeck's programs were copied back over the install and run with
`FLOCKDECK_UPDATE=off`. `remote status` showed relay
`https://relay.flockdeck.ai` and machine `e2e-pc (h_fake_e2e)`. Started with
`-no-window -shell -C <alpha>`, its `recents` command listed Alpha and beta.
Both old files were still byte-identical.

### 8. Refusals, on the earlier Flockdeck

Tampered archive (both the site copy and the GitHub copy):

```
flockdeck update: download does not match its published checksum (got a6bf555f1db2, want 851b70d66c6c)
```

Wrong signature:

```
flockdeck update: checksums.txt from GitHub is not signed by the release key: the signature does not match any trusted release key
```

Both exited 1, with the two programs and both old files unchanged and nothing
staged.

## Your real profile

Hashes of `%APPDATA%\flockdeck`, `%LOCALAPPDATA%\flockdeck` and the install
directory were taken before and after. `flockdeck-ide` did not exist in either
place and still does not. The files that changed (`messages.json`,
`team-events.jsonl`, `worktree-procs.json`, one layout and one session settings
file) belong to the Flockdeck instance that was running the agents. No file
there contains the fake token or the test directory's path.

## Things to know

None of these was changed.

- `FLOCKDECK_NO_OPEN=1` also skips the window fetch, so a run with it never
  fetches. It is a test switch.
- The IDE's `update`, its daily check and the window fetch read GitHub's API
  only, not `dl.flockdeck.ai`. `UPGRADE-PATH.md` suggested the site first.
  Unauthenticated GitHub calls are limited to 60 an hour per address, and a
  failed window fetch waits a day.
- The launcher accepts `-C <dir>` and does nothing with the directory.
- `flockdeck-chat.exe` stays at the earlier version after the update, as
  `RELEASE-WORKFLOW.md` says.

## Not covered

The old app's own background update (staged, applied on exit, relaunched), the
NSIS installer, a Program Files install, macOS, Linux, the real desktop window,
a live relay and a paired phone.

## Pre-push checks

On `6e14540f` plus `46cd91c5`, Windows, one package at a time in a throwaway
profile.

| Check | Result |
| --- | --- |
| `go build ./ide/...` and `./ide/cmd/flockdeck` | PASS |
| `go vet ./ide/...`, `go vet ./...`, `GOOS=linux go vet ./...`, darwin vet of `ide/internal` and `internal` | PASS |
| `go vet` of the `flockdeck-app` module (Windows) | PASS |
| `gofmt -l cmd ide internal` | PASS, no files |
| `go test` of all 28 `ide/` packages | PASS |
| `go test` of `cmd/docgen`, `cmd/release`, `cmd/sitegen`, `shots/mockagent`, `docs/media`, `ui/help`, `internal/radar`, `spend`, `store`, `testiso/depth` | PASS |
| `go test ./internal/sysproc` | FAIL on `6e14540f`, PASS after `46cd91c5` |
| `go generate ./ide/proto` leaves no diff | PASS |
| `npm run typecheck`, `npm test` (162 tests), `npm run build`, `build:remote`, `hash:remote` | PASS |
| `actionlint` on `ide.yml`, `release.yml`, `ide-release.yml` | PASS |

The failure was `TestEveryProcessHidesItsWindow`: the `ldd` call in
`ide/internal/update/window.go` did not use `sysproc.NoWindow`.

Not run: `internal/gitx`, `proctree`, `selfupdate` and `testiso/iso`, whose
tests start copies of their own test binary (the branch does not change those
packages against `origin/main`); `npm ci` (`node_modules` was a junction to a
worktree with the same lock file); and the Linux release pack, which needs GTK.
CI will be the first run of those.
