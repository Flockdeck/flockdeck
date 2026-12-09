# Security test coverage of the IDE host

Method: `go test -cover -coverprofile` on one package at a time, `go tool cover -func`, then the uncovered branches read by hand for refusals and auth error paths. Line numbers are against origin/main at b2a6d036. This file grows one section per package group.

## ide/internal/api and ide/internal/trust

Per-method role enforcement is one place, `Conn.route` (`ide/internal/api/conn.go:310`). `proto.Methods` is the table of roles, and `TestMethodTable` in `ide/proto/proto_test.go` pins each method to Owner or Watch with Owner as the default, so a new method is Owner-only unless someone lists it as Watch.

What was missing: only `projects.open` was checked against a watch connection. Added in `ide/internal/api/roles_test.go`:

- `TestWatchRefusedEveryOwnerMethod` builds a server from all of `proto.Methods`, connects as Watch and as Owner, and checks that every Owner method is refused with `forbidden`, that its handler does not run, and that `OnForbidden` is told. A method that moves to Watch by mistake fails here.
- `TestLoopbackHost` and `TestRequireLoopbackRefusesOtherHosts` cover the Host check that stops DNS rebinding (`server.go:157`, `server.go:171`, 0% before). `ServeHTTP` was already covered.

Added in `ide/internal/trust/methods_test.go`:

- `TestDevicesMethodsNeedACaller`: every `devices.*` method, including the Watch ones, is refused on a connection with no device (`methods.go:50`, `Register` was 11%).
- `TestShellGetsNoGrantChallenge`: the local shell cannot mint a grant nonce (`grant.go:282`).
- `TestSetRoleRefusals`: unknown role, non-owner caller, unknown and pending target (`revoke.go:34`, `revoke.go:44`).
- `TestAdmitRefusals`: unknown key and a stored role that is neither Owner nor Watch (`store.go:349`, `store.go:357`).
- `TestIsOwnerOnlyForVerifiedOwners` (`push.go:62`, was 0%), `TestForbiddenIsAudited` (`store.go:436`, was 0%), `TestRenameUnknownDevice`.

Coverage: api 84.6% to 85%+, trust 72.7% to 76%+ (statement coverage is a poor measure here; the branches above are the point).

Already covered, so left alone: every forged-grant case (origin, type, relying party, UP/UV flags, three signatures, other connection, other target, other method, expiry, revoked caller) in `TestGrantRefusals`; replay and the audit count in `TestGrantRaisesARoleOnceWithProof` and `TestGrantRefusalsAreCounted`.

Still uncovered, judged low risk:

- `grant.go:169`, `grant.go:186`, `grant.go:199`, `grant.go:206`, `grant.go:217`: malformed base64 and parse errors in a grant proof. Each returns a refusal and nothing is granted.
- `grant.go:157`: grant refused while the host has no identity (remote access never enabled).
- `revoke.go:170` `Disconnect`: closing connections, no auth decision.
- `pairing.go:455` to `pairing.go:506`: error paths of `Verify` after the caller check, which is covered.

No bug found in this group.
