# Releasing Flockdeck, and what remote access needs deployed

A tag `v1.0.0` or later runs `.github/workflows/release.yml`. It publishes the
packages for each platform, `checksums.txt` and its signature, the signed
`manifest.json`, and the remote browser client (`flockdeck_<tag>_web.tar.gz`)
with its hashes (`flockdeck_<tag>_web_hashes.txt`), to GitHub and to
dl.flockdeck.ai.

Before pushing a plain tag, commit `docs/releases/<tag>.md`. It becomes the
GitHub release's text and the notes in the update prompt. The workflow refuses
the tag without it.

## The site's install scripts

`install.sh` and `install.ps1` on flockdeck.ai install the release they were
generated with, checked against that release's checksums written into them,
and then move to the latest with `flockdeck update`. The workflow does not
regenerate the site. After a plain release, generate it with
`go run ./cmd/sitegen -out <site repository> -release <tag> -checksums checksums.txt`,
using the release's `checksums.txt` with its `checksums.txt.sig` beside it,
and deploy the site's image. The same release fills in the install scripts
and the download section. Until then a fresh install gets the earlier release and
updates itself, and the download section lists the earlier files.

## Candidates and withdrawing

A tag with a suffix (`v1.0.0-rc.1`) is a candidate. It is a GitHub
pre-release, uploaded to `dl.flockdeck.ai/<tag>/`, and it moves neither
`latest.json`, `/latest/` nor GitHub's latest release. A plain tag becomes the
latest only if no higher plain version is published.

To withdraw a release, delete it or make it a draft on GitHub, and put
`latest.json` and `/latest/` on the download site back by hand. The publish
script never moves them to an older version. A copy that has staged the
release and not applied it discards it. A copy that has applied it needs a
newer release.

## Signing keys

Terraform makes the primary key (`svc/flockdeck-site/release.tf` in the
infrastructure repository) and writes its private half into the release
workflow's `FLOCKDECK_SIGNING_KEY` secret. `go run ./cmd/release -keygen <file>`
makes one by hand, to try the pipeline or to keep the key out of Terraform.
Signing runs after the build and before the release is published, because the
updater also checks `checksums.txt.sig` on GitHub's copy.

Every installed copy also trusts a standby key (`releaseKeyStandby` in
`internal/selfupdate`). `go run ./cmd/release -keygen -standby <file>` makes
it. Its private half stays offline: never in the repository secret, Terraform
or any other system.

If the primary key is lost or compromised:

1. Sign the fixing release with the standby, by putting its private half in
   `FLOCKDECK_SIGNING_KEY` for that run alone (not as the repository secret).
   Installed copies already trust it.
2. Make a new standby with `-keygen -standby` and keep its file offline. The
   one just used is spent.
3. Cut a release that carries the new pair, the replacement primary in
   `releaseKey` and the new standby's public half in `releaseKeyStandby`,
   signed with the old standby.
4. Once that release has shipped, remove the old primary's public half from
   `releaseKey`. A copy that never updates past that release keeps trusting
   the old key.

## Deploying remote access and push

The workflow deploys nothing. These steps put a relay and the browser client
live.

1. The relay needs `/api/ide/v1/*`, which the host and client call.
2. Release and deploy the relay by its usual tag, image and Flux pin steps,
   with `ideClientOrigin: https://app.flockdeck.ai` in the chart values (flag
   `-ide-client-origin`). Push also needs the relay's VAPID keys.
3. Download the web client and hashes from the IDE release. Unpack the client
   into `client/` beside the relay repository's `Dockerfile.ide-client`. Check
   it before building the image: rebuild with
   `make web-remote RELAY=wss://remote.flockdeck.ai` at the same tag and run
   `npm run hash:remote -- <the hashes file>` in `ide/web`.
4. Build and push that image and serve it at `app.flockdeck.ai`, with
   credentials separate from the relay's. The client server must allow
   `manifest-src 'self'` and serve the `.webmanifest` type, which an iPhone
   needs for web push.
5. Check that `/api/ide/v1/pair` on the relay answers, then pair a real device.

The live relay creates an account only for a verified email address, so the
first `flockdeck remote enable` needs an address you can read.

For another relay, build the client with its address and see
[your own relay](https://docs.flockdeck.ai/ide/headless.html#your-own-relay).

## Test status

Run by hand: the Windows 11 zip, start to finish in PowerShell. CI runs the
test suites on Linux and Windows for each pull request, and on macOS for each
release tag, before anything is built.

Not yet run as a user would run them. Check these before saying they work:

- Pairing a real device, including a phone, through the live relay and
  `app.flockdeck.ai`. The parts are tested separately, and pairing passed
  against a relay run on one computer.
- The secure channel in real Safari or Firefox, a non-extractable Ed25519 key
  kept in IndexedDB, WebAuthn with a real authenticator, a client sent to the
  background and resumed, and long transfers. The channel passed in Chrome,
  Edge and Playwright's Firefox and WebKit (channel.md section 10).
- Registering a first machine against `remote.flockdeck.ai` with a real email
  address. The flow has run against a relay on one computer with a fake
  mailer.
- Anything on macOS or Linux beyond the automated tests: install, the desktop
  window, the systemd unit and headless sign-in.
- The Windows installer, and updates from one installed version to the next.
- `install.sh` and the systemd unit on a real Linux machine. The script passes
  shellcheck and has run with `--no-service` and without systemd in a Debian
  container.
- Signing in to Claude on a machine with no browser.
- Building and running the container image and the Helm chart.
- Whether two machines or operating systems build the same browser client. Two
  builds on one Windows machine matched.
- Language servers on Linux and macOS, on large projects and through a relay.
  gopls, and typescript-language-server 6.1.0 with TypeScript 5.9.3, were tried
  on small projects on Windows with Node 24.

The programs have no Authenticode signature or Apple notarization, so Windows
(SmartScreen) and macOS warn the first time one is opened.
