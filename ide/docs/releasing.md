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

The workflow deploys nothing. Until these are done, a released host cannot be
reached through `https://remote.flockdeck.ai` and sends no push. Steps 1 and 2
are done: relay v0.2.66 is live with
`-ide-client-origin=https://app.flockdeck.ai`, and `/api/ide/v1/pair` upgrades
for that origin. The image from step 4,
`ghcr.io/flockdeck/flockdeck-ide-client:0.1.0`, is published. What is left is
the DNS for `app.flockdeck.ai` and installing the client there, then step 5.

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
4. Build and push that image and install `deploy/helm/flockdeck-ide-client` at
   `app.flockdeck.ai` with `relayHost: remote.flockdeck.ai`, with credentials
   separate from the relay's. Neither the image nor the chart has been run yet.
5. Check `/api/ide/v1/pair` on the relay answers, then pair a real device.

The client now ships `manifest.webmanifest` and an icon, which an iPhone needs
for web push. The relay repository's client server (`internal/ideclient`, on
`ide-relay`) sends `default-src 'none'` with no `manifest-src`, so add
`manifest-src 'self'` there and check it serves the `.webmanifest` type before
step 4. iOS push has not been tried.

Do steps 1, 2 and 4 before telling anyone to turn remote access on.

For another relay, build the client with its address and see
[headless.md](headless.md#your-own-relay).
