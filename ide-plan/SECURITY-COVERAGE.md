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

Coverage: api 84.6% to 86.2%, trust 72.7% to 76.6% (statement coverage is a poor measure here; the branches above are the point).

Already covered, so left alone: every forged-grant case (origin, type, relying party, UP/UV flags, three signatures, other connection, other target, other method, expiry, revoked caller) in `TestGrantRefusals`; replay and the audit count in `TestGrantRaisesARoleOnceWithProof` and `TestGrantRefusalsAreCounted`.

Still uncovered, judged low risk:

- `grant.go:169`, `grant.go:186`, `grant.go:199`, `grant.go:206`, `grant.go:217`: malformed base64 and parse errors in a grant proof. Each returns a refusal and nothing is granted.
- `grant.go:157`: grant refused while the host has no identity (remote access never enabled).
- `revoke.go:170` `Disconnect`: closing connections, no auth decision.
- `pairing.go:455` to `pairing.go:506`: error paths of `Verify` after the caller check, which is covered.

No bug found in this group.

## ide/internal/tunnel and ide/internal/push

tunnel was 82.2%, now 86.6%. push was 66.9%, now 82.4%.

Already covered before this work, so left alone: the control-channel limits (`TestWaitingConnectionsAreLimited`, `TestTooManyOrBadTunnels`), a relay that says something false (`TestWhatTheRelaySaysDecidesNothing`), frames outside TLS (`TestFrameOutsideTLSIsNotActedOn`), a refused credential (`TestRefusedCredentialStops`), idle connections, and revoke dropping a live connection. Pairing nonce and replay checks live in trust, covered above.

Added in `ide/internal/tunnel/refusals_test.go`:

- `TestAPIBaseRefusals`: relay URL table (plain http to a non-loopback host, `127.0.0.1.evil.example`, userinfo, path, query, fragment, no scheme, newline). `apiBase` (`tunnel.go:106`) is what stops the credential going to the wrong place. `TestRelayURL` covered a few of these.
- `TestValidTunnelID` (`tunnel.go:356`): the id goes into a request path, so `../`, `/`, `?`, `#`, `%2f`, NUL, newline, non-ASCII and 129 characters are refused.
- `TestAccountCallKeepsTheCredential` (`account.go:26` `Details`, was 31.8%, `account.go:71` `relay`, was 46.7%): a redirect is not followed on GET or PUT (the second server is never called), a plain-http relay is refused before any request, 401 is `ErrCredential`, the credential is not in any error, relay error text and account fields lose control characters and are capped.

Added in `ide/internal/push/refusals_test.go`:

- `TestPushMethodsNeedADevice` (`push.go:223` `device`, was 0%): every `push.*` method is refused with no device; the machine itself cannot subscribe or unsubscribe; no push is sent.

Not covered, and why:

- `push.go:240` (`target`): a Watch device acting on another device's push settings is refused. This is the one real hole left in push. A test needs a connection context for a paired device, which only `trust.Store.Context` makes, and that needs the full pairing fixture from the trust package. Making the test cheap would mean exporting a way to forge a caller context, which I did not want to add. Suggested: a test in `trust` or an integration test over the tunnel.
- `relay.go:85` to `relay.go:146`: relay call retry and backoff, no auth decision.
- `remote.go:280`, `remote.go:301`, `remote.go:310`: thin wrappers that pass through to the running host.

No bug found in this group.

## ide/internal/files and ide/internal/vcs

files was 73% before and is 73.2% now (the new tests are table tests over two small functions); vcs is 74.9%. The review in `ide-plan/PATH-REVIEW.md` ran its inputs as throwaway tests. Most were already kept (`.GIT` spellings, junctions, state directory, NUL byte, `..` forms). What was not kept:

- `ide/internal/files/pathreview_test.go`: `clean` and `cleanChange` against the review's table. Everywhere: `..` forms, absolute, UNC, `\\?\`, backslash, NUL. On Windows only: drive paths (`C:`, `c:foo`), alternate data streams (`a.txt:stream`, `a.txt::$DATA`, `.git::$INDEX_ALLOCATION`), device names (`NUL`, `CONIN$`, `COM1`, `LPT1`, `COM¹`, `sub/nul`). `cleanChange`: every spelling of `.git` and `git~1` (case, trailing dots and spaces, `./..` forms), and that the project folder itself cannot be changed. Also checks that ordinary names such as `.gitignore` and `.github` are not refused.
- `ide/internal/vcs/checkpath_test.go`: `checkPath` against the same kind of table, plus a leading dash (`-rf`, `--help`) staying a literal name; `NewWorktree` against branch names git would read as options or cannot hold (`-b`, `--detach`, `--orphan=x`, spaces, `..`, `~`, `^`, `:`, `?`, `*`, `[`, `.lock`, newline, NUL). It also checks that no worktree was made.

Findings:

- `NewWorktree` accepts the branch name `@`. It checks `refs/heads/@` with `check-ref-format`, which allows it, where `git branch @` and `check-ref-format --branch @` refuse. The branch is made. `@` is git's shorthand for HEAD, so a branch with that name is confusing, but no path or argument is affected. Low. Fix would be to use `check-ref-format --branch`. Not changed here; the test leaves `@` out.
- `vcs.checkPath` accepts a trailing slash (`a/`) on purpose, for folders.

Not covered: `git~1` in `checkPath` (the review argues it has no effect, since paths must appear in `git status`), junction tests on a machine that cannot make them (they skip), and HFS+ ignorable code points.
