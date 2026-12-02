---
type: HTTP Endpoint
title: POST /remote/trust
description: Verifies devices, sets roles and Control agents for `flockdeck remote verify`, `unverify`, `role` and `control`.
resource: internal/server/remote_trust.go
tags: [http, remote, cli, security]
timestamp: 2026-12-02T00:00:00Z
code_paths: [internal/server/remote_trust.go, cli_remote_trust.go]
---
Handler: `Server.handleRemoteTrust`.

- `POST` with the URL token. A request through the relay, or with an `Origin` header, is refused with `403`.
- The JSON body names an `op`: `list`, `verify`, `unverify`, `role` or `control`. A refusal comes back in `error`.
- Changes that give rights need the relay to still list the device. Changes that take them away work without the relay.
- Each change is written to `remote-approvals.log` and announced to windows on the machine.
- The command line refuses to call it from inside a pane. The handler cannot check that; see "From the machine's shell" in `docs/remote.md`.

See [device access roles](/security/device-access-roles.md).
