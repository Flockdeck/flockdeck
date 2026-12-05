# Flockdeck

Flockdeck is an IDE for working with Claude Code, served by one host process per
machine and user and used from a browser. The host needs no screen.

It is being built. Today the host serves a placeholder page and nothing else
works yet.

The earlier desktop app is no longer developed. It is not on `main` and gets no
further releases or fixes; its last source is tagged `old-app-final`. The IDE
reads nothing from the old app's state directory and does not delete it. Both
programs are named `flockdeck`, so keep them in different folders if you keep
both.

## Build

Needs Go (the version in `go.mod`) and Node 24.

```sh
cd ide/web
npm ci
npm run build
cd ../..
go build ./ide/cmd/flockdeck
./flockdeck serve
```

`serve` listens on a loopback address and prints it.

To run it on a Linux machine with no screen (unproven), see
[ide/docs/headless.md](ide/docs/headless.md).

## Layout

| Path | What is there |
|---|---|
| `ide/cmd/flockdeck` | the host program |
| `ide/proto` | the API between host and clients: Go types and the generated TypeScript |
| `ide/internal` | the host's packages |
| `ide/web` | the client (TypeScript, Preact, Vite) |
| `ide/wasm` | the browser build of the secure channel |
| `internal` | packages kept from the old app |
| `cmd/release` | release signing |

After changing a type in `ide/proto`, run `go generate ./ide/proto`.

## Licence

[PolyForm Noncommercial 1.0.0](LICENSE). Third-party software and fonts are
listed in [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md).
