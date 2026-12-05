# Language servers

Errors, hover, go to definition, find usages, quick fixes and symbol search
come from language servers on the machine that runs the host. Flockdeck does
not ship or download them.

## Install

Go, with gopls:

```sh
go install golang.org/x/tools/gopls@latest
```

The host looks on `PATH`, then in `GOBIN`, `GOPATH/bin` and `~/go/bin`.

TypeScript and JavaScript, with Node:

```sh
npm install -g typescript-language-server typescript@5
```

Keep `typescript@5`: TypeScript 7 has no `tsserver.js`, which the server needs.
`typescript-language-server` 6.1 needs Node 22.22.2 or later.

The host looks for `typescript-language-server` on `PATH`. A host run by
systemd has its own `PATH`; see [headless.md](headless.md) for adding to it.

Restart the host after changing its `PATH`. A server installed into a folder
already on it is found the next time a file is opened.

## What runs

A server starts when a file of its language is first opened, one for each
checkout. It stops after 10 minutes with no use, and starts again when needed.
At most four run at once. A server that uses more than 2 GB is stopped. A
server that crashes is restarted twice, then left stopped with a "Restart" item
in the status bar. A missing server is written to the host's log.

A device that can only watch starts nothing and sends nothing to a server.

The host never runs a server program found inside a project. It tells the
TypeScript server to use the TypeScript installed beside it; when there is none
there, the server takes the project's own `node_modules`, which runs code from
the repository. Like any editor with code intelligence, gopls and tsserver read
the project's configuration, and gopls runs the `go` command in it.

## Limits

Files over 384 KB get no code intelligence. Quick fixes are only those that
edit existing files in the project, and they leave the files unsaved. A
definition outside the project, such as one in the standard library, is named
but not opened. TypeScript finds symbols only while one of its files is open,
and may answer a hover with `any` in the first second after starting.

## Tested

gopls and typescript-language-server 6.1.0 with TypeScript 5.9.3 were tried on
small sample projects on Windows with Node 24. Linux, macOS, large projects and
use through a relay have not been tried.
