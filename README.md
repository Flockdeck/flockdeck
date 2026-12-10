# Flockdeck

Flockdeck is an IDE for working with Claude Code. One host program runs per
machine and user, and you use it from a browser on the same computer, from the
desktop window, or from another device through a relay. The host needs no
screen.

The earlier desktop app is no longer developed. Its last source is tagged
`old-app-final`. The IDE reads nothing from the old app's state directory and
does not delete it. Both programs are named `flockdeck`, so keep them in
different folders if you keep both.

## What you need

- Go, the version in `go.mod`
- Node 24
- git
- Claude Code 2.1.269 or later on your PATH, signed in (2.1.336 or later for
  Allow and Deny on permission requests, 2.1.341 or later for an effort level
  and for forking a conversation)

## Build

```sh
make build
```

That builds the client into `ide/internal/webui/dist`, then the host program
`flockdeck` (`flockdeck.exe` on Windows) at the repository root. Without
`make`:

```sh
cd ide/web
npm ci
npm run build
cd ../..
CGO_ENABLED=0 go build -o flockdeck ./ide/cmd/flockdeck
```

If you skip the client build, the host still runs, and its page says the client
is missing. On Windows, `make build` also runs `go run ./ide/build/winres`
first, which gives the .exe its icon and version; a plain `go build` has
neither.

`make app` builds the desktop window, `flockdeck-app`. It is a separate Go
module under `ide/cmd/flockdeck-app` and needs cgo and a webview toolkit on
Linux and macOS.

## First run

```sh
./flockdeck serve
```

It prints one address, such as `http://127.0.0.1:63942/#token=...`. Open the
whole address in a browser. The part after `#` is an access token: anyone on
this computer with it can use your sessions and terminals, so do not paste it
anywhere. The port and token change each time the host starts. `--addr
127.0.0.1:8080` picks a fixed port; the host only listens on loopback.

The first screen asks for a project. Type the full path of a git folder and
press Enter. [ide/docs/first-run.md](ide/docs/first-run.md) walks through
trying each part once.

To run the host on a machine with no screen and reach it through a relay, see
[ide/docs/headless.md](ide/docs/headless.md).

## Tests

```sh
go vet ./...
go test -p 1 ./...
cd ide/web && npm run typecheck && npm test
```

[docs/testing.md](docs/testing.md) says how the tests keep off your real config
directory and network.

## Layout

| Path | What is there |
|---|---|
| `ide/cmd/flockdeck` | the host program |
| `ide/cmd/flockdeck-app` | the desktop window |
| `ide/proto` | the API between host and clients: Go types and the generated TypeScript |
| `ide/internal` | the host's packages |
| `ide/web` | the client (TypeScript, Preact, Vite) |
| `ide/wasm` | the browser build of the secure channel |
| `ide/build` | packaging: archives, installers, icons |
| `internal` | shared packages: git, process trees, state, self-update, test isolation |
| `cmd/release` | release checksums and signing |
| `cmd/docgen`, `cmd/sitegen` | the generators the docs and website repositories build from |
| `ui/help` | help pages that `cmd/docgen` renders |

After changing a type in `ide/proto`, run `go generate ./ide/proto`. Releasing
is described in [ide/docs/releasing.md](ide/docs/releasing.md).

## Sponsoring

Flockdeck is free, with its source available. You can sponsor it through
[GitHub Sponsors](https://github.com/sponsors/jmwri). It buys no features,
support or priority.

## Licence

[PolyForm Noncommercial 1.0.0](LICENSE). Third-party software and fonts are
listed in [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md).
