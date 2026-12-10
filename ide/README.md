# Flockdeck IDE

The IDE is a program for working with Claude Code. One host runs per machine
and user. You open it in a browser on that computer, in the desktop window, or
from another device through a relay. The host needs no screen.

## Status

Releases are tagged `v*`; the current one is `v1.0.0`
([latest](https://github.com/Flockdeck/flockdeck/releases/latest)). Releases
before it were tagged `ide-v*` and are GitHub pre-releases.

What has been run: the Windows 11 zip, start to finish in PowerShell, and the
test suites on Linux, Windows and macOS in CI.

What has not:

- Pairing a real device through the live relay and browser client. It passed
  against a relay run on one computer.
- Registering a first machine on the live relay with a real email address.
- Anything on macOS or Linux beyond the automated tests: no install, no
  desktop window, no systemd unit, no headless sign-in.
- The Windows installer, and any update from one installed version to the next.
- Code signing. The programs have no Authenticode signature or Apple
  notarization, so Windows and macOS warn the first time you open one.

[docs/releasing.md](docs/releasing.md#not-tested-yet) has the full list.

## Install

- With a screen: [First run](https://docs.flockdeck.ai/ide/first-run.html) covers download,
  checking the files, install, start and a first try of each part.
- Without one (a server, a container, a machine you reach over SSH):
  [A machine with no screen](https://docs.flockdeck.ai/ide/headless.html).

You need git and Claude Code 2.1.269 or later on your PATH, signed in. Allow
and Deny cards need 2.1.336 or later.

## Build and test

You need Go (the version in `go.mod`) and Node 24. From the repository root,
build the client first, because the host embeds it:

```sh
cd ide/web && npm ci && npm run build && cd ../..
CGO_ENABLED=0 go build -o flockdeck ./ide/cmd/flockdeck
```

`make build` does the same and sets the version. `make app` builds the desktop
window, which is a separate module in `ide/cmd/flockdeck-app` and needs cgo on
Linux and macOS.

Tests:

```sh
go test ./ide/...                          # the host
cd ide/web && npm run typecheck && npm test   # the client
```

`make test` runs both, but it also runs every package in the repository's Go
module, which takes a long time (the `internal/gitx` tests alone take several
minutes on Windows). After changing `ide/proto`, run `make generate` to
rebuild the TypeScript types.

## Layout

| Path | What is in it |
| --- | --- |
| `cmd/flockdeck` | The host program and its commands, including `remote` |
| `cmd/flockdeck-app` | The desktop window around the browser client |
| `internal/` | The host's packages: `api`, `term`, `files`, `vcs`, `lsp`, `claude`, `spawn`, `state` and others; `secure`, `trust` and `tunnel` for remote access |
| `proto/` | The wire protocol, with generated TypeScript in `proto/ts` |
| `web/` | The browser client (Preact, Vite, CodeMirror) and its tests |
| `wasm/` | `internal/secure` built for the browser, for pairing and signing |
| `build/` | Packaging: `pack` makes the release archives, plus icons and Windows resources |
| `deploy/` | The Dockerfile, systemd unit, install script and Helm chart |
| `docs/` | Guides and specifications |

## Other documents

- [docs/channel.md](docs/channel.md): the remote channel specification:
  encryption, pairing, revocation and the relay API.
- [docs/releasing.md](docs/releasing.md): how a release is made and what remote
  access needs deployed.
- [Language servers](https://docs.flockdeck.ai/ide/language-servers.html), on the docs site: how the
  host finds language servers.
- [docs/changes.md](docs/changes.md): what each release contains.
