# Releasing the IDE, and what remote access needs deployed

A tag `ide-v*` runs `.github/workflows/ide-release.yml`. It publishes the
packages for each platform, `checksums.txt` and its signature, and the remote
browser client (`flockdeck_<tag>_web.tar.gz`) with its hashes
(`flockdeck_<tag>_web_hashes.txt`).

## Release marks

Every IDE release is published as a GitHub pre-release and never as latest.
Installed copies of the old app skip pre-releases when they list versions to
move to, and they cannot be changed after the fact, so this is what keeps them
from being offered the IDE. Do not take the mark off by hand. The IDE's own
updater reads these releases anyway. It treats a tag with a `-` suffix
(`ide-v1.0.0-rc.1`) as a candidate, and to withdraw a release you delete it or
make it a draft.

## Before remote access and push work

The workflow deploys nothing. Steps 1 to 4 are done: relay v0.2.66 is live at
`https://remote.flockdeck.ai` with `-ide-client-origin=https://app.flockdeck.ai`,
and `/api/ide/v1/pair` accepts the WebSocket only for that origin. The client
is live at `https://app.flockdeck.ai` from the image
`ghcr.io/flockdeck/flockdeck-ide-client:0.1.3`. All 41 files it serves match
the hashes of release `ide-v0.1.2`. What is left is step 5: pairing a real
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
