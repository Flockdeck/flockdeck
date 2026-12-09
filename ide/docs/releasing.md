# Releasing Flockdeck, and what remote access needs deployed

A tag `v1.0.0` or later runs `.github/workflows/release.yml`. It publishes the
packages for each platform, `checksums.txt` and its signature, the signed
`manifest.json`, and the remote browser client (`flockdeck_<tag>_web.tar.gz`)
with its hashes (`flockdeck_<tag>_web_hashes.txt`), to GitHub and to
dl.flockdeck.ai. Installed copies of the old app (v0.9.x) update to it.

Before pushing a plain tag, commit `docs/releases/<tag>.md`. It becomes the
GitHub release's text and the notes in the update prompt, and the workflow
refuses the tag without it.

## Candidates and withdrawing

A tag with a suffix (`v1.0.0-rc.1`) is a candidate: a GitHub pre-release,
uploaded to `dl.flockdeck.ai/<tag>/`, that moves neither `latest.json` nor
`/latest/` nor GitHub's latest release. A plain tag becomes the latest only if
no higher plain version is published.

To withdraw a release, delete it or make it a draft on GitHub, and put
`latest.json` and `/latest/` on the download site back by hand: the publish
script never moves them to an older version. A copy that has staged the
release and not applied it discards it. A copy that has applied it needs a
newer release.

Tags `ide-v*` still run `.github/workflows/ide-release.yml`, which publishes a
GitHub pre-release only. Releases before v1.0.0 were made that way.

## Signing keys

The primary key is made by Terraform (`svc/flockdeck-site/release.tf` in the
infrastructure repository), which writes the private half into the release
workflow's `FLOCKDECK_SIGNING_KEY` secret. `go run ./cmd/release -keygen <file>`
makes one by hand, to try the pipeline with or to keep away from Terraform.
Signing is a step after the build and comes before the release is published,
because the updater also checks `checksums.txt.sig` on GitHub's copy.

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
   `releaseKey`. A copy that never updates past that release goes on trusting
   the old key.

## Before remote access and push work

The workflow deploys nothing. Steps 1 to 4 are done: relay v0.2.66 is live at
`https://remote.flockdeck.ai` with `-ide-client-origin=https://app.flockdeck.ai`,
and `/api/ide/v1/pair` accepts the WebSocket only for that origin. The client
is live at `https://app.flockdeck.ai` from the image
`ghcr.io/flockdeck/flockdeck-ide-client:0.1.4`. All 41 files it serves match
the hashes of release `ide-v0.1.3`. What is left is step 5: pairing a real
device through the live client, which has not been tried. The same flow passed
against a relay run on one computer (16 of 16 checks).

1. In `flockdeck-relay`, push and merge the `ide-relay` branch. It adds
   `/api/ide/v1/*`, which the host and client call.
2. Release and deploy the relay by its usual tag, image and Flux pin steps,
   with `ideClientOrigin: https://app.flockdeck.ai` in the chart values (flag
   `-ide-client-origin`). Push also needs the relay's VAPID keys.
3. Download the web client and hashes from the IDE release. Unpack the client
   into `client/` beside the relay repository's `Dockerfile.ide-client`. Check
   it before building the image: rebuild with
   `make web-remote RELAY=wss://remote.flockdeck.ai` at the same tag and run
   `npm run hash:remote -- <the hashes file>` in `ide/web`.
4. Build and push that image and serve it at `app.flockdeck.ai`, with
   credentials separate from the relay's. The live install did not use a Helm chart. It uses
   plain Flux manifests in a private infrastructure repository (a Deployment,
   Service, Ingress, NetworkPolicy, and an image repository and policy), with
   the image pinned by Flux. The client chart in the relay repository, if there
   is one, was not used. The host chart in this repository,
   `ide/deploy/helm/flockdeck-ide-host`, has not been run.
5. Check `/api/ide/v1/pair` on the relay answers, then pair a real device.

The client now ships `manifest.webmanifest` and an icon, which an iPhone needs
for web push. The relay repository's client server (`internal/ideclient`, on
`ide-relay`) sends `default-src 'none'` with no `manifest-src`, so add
`manifest-src 'self'` there and check it serves the `.webmanifest` type before
step 4. iOS push has not been tried.

Steps 1, 2 and 4 are done, so remote access can be turned on. The live relay
creates an account only for a verified email: `flockdeck remote enable` prints
a page to open, where you type the address, and a confirmation code to enter
from the emailed link, so the first run needs an address you can read.

For another relay, build the client with its address and see
[headless.md](headless.md#your-own-relay).
