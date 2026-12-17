# Remote channel specification

This specifies remote access to a Flockdeck host: the encrypted channel, pairing, revocation and the relay API.

"Must" marks a requirement that a test has to cover. Sizes are in bytes.

## 1. Parts

| Part | What it is | Trusted with |
|---|---|---|
| Host | The `flockdeck` process on the machine being driven | Everything: it runs the shells and holds the device list |
| Device | A browser or native client that has been paired | What its role allows |
| Relay | A server both ends dial out to. It forwards bytes between them | Reaching the host and device |
| Web host | Static hosting for the browser client, separate from the relay and with separate credentials | Delivering the code the browser runs |
| Shell user | Someone with a shell on the host as the host's user | Pairing, verifying, roles, revoking |

A verified device with the Owner role is the owner. It may pair, verify and raise roles remotely, after a fresh re-confirmation (6.4).

The device is the TLS client and the host is the TLS server. TLS runs end to end between them. The relay holds no channel keys.

The client origin and the WebAuthn relying party id are built into the host and client, or set in the host's configuration by someone who runs their own client hosting (`remote enable --client-origin`, which refuses to run inside Claude Code). They are never taken from the relay: not from registration, a control message, a response or anything on the tunnel. A custom relay (`remote enable --relay`) used with the hosted client is not supported in version 1, because that client's content security policy names one relay (8.7) and the pairing link names none.

The host listens on no network port for this. Remote is off until `flockdeck remote enable`.

## 2. Threat model

### What is protected

- Terminal, file and git traffic between device and host, including against an attacker who records it now and has a quantum computer later.
- The ability to act on the host: type into a shell, write files, commit, push.
- Identity private keys, the pairing secret and route tokens.

### Attackers and what stops them

| Attacker | Can try | What stops it | What is left |
|---|---|---|---|
| Network observer | Read or alter traffic | TLS to the relay, and TLS 1.3 end to end inside it | Sees that a device or host talks to a relay, when, and how much |
| Recorder with a future quantum computer | Decrypt stored traffic | ML-KEM-1024 together with ECDH P-384 | See "AES-128" below |
| Relay that forwards honestly but is curious | Read traffic | It only has ciphertext | Source addresses, times, byte counts, message sizes and timing (keystroke timing included), which host a device connects to |
| Relay that attacks the channel | Impersonate either end, add a device, replay, drop to weaker algorithms | Both ends pin keys; only the host's list admits devices; fixed version and group; fresh exchange per connection | It can delay, drop and disconnect. It can see the host's public certificate by connecting. On a host with pairing by email on, see 5.7 |
| Web host that serves changed client code | Read and send anything the browser can, and pair its own keys | Nothing in this protocol | See "Delivered code" |
| Someone who sees the pairing link | Pair their own device first | The new device stays unverified until the owner compares safety codes and says yes | The real user's pairing fails and they must make a new link. An owner who says yes without comparing admits the attacker |
| Someone who sends the user a pairing link of their own | Get the user to type into the attacker's machine | A link never replaces a stored pin, and a known name with a new fingerprint is warned about (5.5) | A first pairing pins whatever host the link names. The user has to know they made the link |
| Revoked or never-paired device | Connect | Host refuses the key. A paired but unverified key gets `pending` and no API frames (4.5) | It can use up connection attempts, which are limited |
| Stolen unlocked device | Act with that device's role | Revoke. Grants need the passkey's user check again (6.4) | Anything done before the revoke. An Owner device can open a shell, and from a shell it can grant without re-confirmation |
| Web host that serves a changed service worker | Keep code running in the browser after the page is closed | Nothing in this protocol | See 8.7. It can show notifications with any text and, if it adds a fetch handler, answer the origin's requests |
| Script injected into the client origin | Use or copy browser keys | Strict content security policy, no third-party script. The Ed25519 key cannot be exported | If it runs, it can use the keys while the page is open and can copy the ML-DSA seed. A copy without the Ed25519 key cannot connect from elsewhere |
| Any process of the host's user, Claude included | Read host keys and `host.json`, call the local API, run `remote pair` and `remote verify`, edit state files while the host is stopped | Speed bumps only (6.5). Accepted for the first version | Such a process can give itself lasting remote access. Commands and notices record it, but the same process can edit those records |
| A program that took the port of a host that died | Read the token when the window or launcher opens the page with it | The page is opened only after the host proves it holds the token ("Local host check") | Nothing |
| Watch device | Get more than it was given by reading files or terminal output | The files and git methods refuse the state directory (6.6); `remote pair` will not print into an IDE terminal (5.1) | Anything else a project or terminal shows |
| Anyone on the internet, no pairing | Flood the relay or the host | Limits in sections 4.6 and 8.6 | A determined flood can deny remote access. The local IDE is unaffected |

### Delivered code

Whoever serves the web client can change it, and a changed client can do anything the real one can. The client is served from static hosting separate from the relay, with separate credentials (8.7), so control of the relay does not change the code. Control of the web host does, including by its operator.

The safety code does not cover changed client code. Such code can read the secret from the link's fragment, pair keys the attacker holds, and show the safety code of those keys, which matches what the host shows.

Required: no third-party script, the content security policy in 8.7, no service worker other than the notify-only one of 8.7, no long caching, and published reproducible build hashes.

A native client carries its own code, so this does not apply on the machine it runs on.

### Local host check

The desktop window and the launcher read the host's address and token from `host.json`. A host that died leaves the file behind, and another program can later listen on that port; opening the page there with the token in the fragment would let that program's page read it. Before opening the page they send `GET /flockdeck/host-proof` to that address, with a random challenge of 32 bytes in hex in the `X-Flockdeck-Challenge` header. The host answers 204 with `X-Flockdeck-Proof`: the hex HMAC-SHA256, keyed with the token, of `flockdeck host proof`, a zero byte and the challenge. The token is never sent. Only a loopback address is asked, redirects are not followed, and the answer is compared in constant time.

A host that does not prove it holds the token is not opened. That includes a 1.0.3 host, which has no proof path. The launcher then starts a new host, which takes over `host.json` when the program at that address does not hold the lock. When the older host holds the lock, the launcher says to quit it and start Flockdeck again.

### AES-128

Go does not let a program choose TLS 1.3 cipher suites. Two native Go ends with AES hardware negotiate `TLS_AES_128_GCM_SHA256`. That suite is allowed when both ends are native programs. Against a quantum attacker, a native-to-native session then rests on AES-128 under Grover's algorithm, a lower margin than the rest of the design.

Browsers accept `TLS_CHACHA20_POLY1305_SHA256` only. Go's AES in WebAssembly is the table-based `aes_generic.go`, whose timing depends on the key.

### Not covered

- A compromised host, device operating system or browser.
- Hiding who talks to whom, or when. Records are padded to 1 024 bytes (4.3), which hides small sizes but not timing or volume.
- Availability against the relay.
- Constant-time behaviour in WebAssembly. Go does not promise it there. How exposed this is to timing from other pages or processes on the device has not been settled.
- Push notifications, which cannot be post-quantum. They have no content at all (8.8). The push service and the relay learn when a device was notified.
- Independent assurance. The reviews are internal.

## 3. Identities

Each side has two signing key pairs: ML-DSA-87 and Ed25519. Private keys are kept as their 32-byte seeds, except a browser's Ed25519 key (below).

A device makes a new identity for every machine it pairs with.

The certificate is self-signed ML-DSA-87. There is no certificate authority. Names and validity dates in it are not checked; what is pinned is the ML-DSA-87 public key. The Ed25519 public key is not in the certificate.

Encoding used below: `lp(x)` is the length of `x` as 4 bytes big endian, followed by `x`.

```
fingerprint = SHA-384( lp("flockdeck-ide/1 identity") || lp(mldsaPublic) || lp(ed25519Public) )
```

Host keys live in `identity/` under the state directory, readable only by the host's user (mode 0600 in a 0700 directory; an ACL for that user alone on Windows). They are created by `remote enable`. If they exist but cannot be read or parsed, the host must refuse to start remote access and must not replace them.

Browser keys:

- The Ed25519 key is made by WebCrypto with `extractable` false and the `CryptoKey` object is stored in IndexedDB. WebCrypto makes the binding signature (4.4), so script and WebAssembly never see the private key. WebCrypto Ed25519 ships in Chrome 137, Safari 17 and Firefox 129 or 130 (sources differ). A browser without it cannot pair and is told to update; there is no fallback to a readable key. Keeping such a key in IndexedDB has not been tested here (section 10).
- The ML-DSA-87 seed has to be readable by the WebAssembly. It is stored in IndexedDB encrypted with a non-extractable AES-256-GCM WebCrypto key. This protects a copy of the storage taken without the browser's key. It does not stop script on the origin, which can ask for decryption.
- The route token (8.4) is stored in IndexedDB encrypted with the same AES key, one per machine. It is never put in a URL, `localStorage`, `sessionStorage` or a cookie.

Safari deletes script storage after 7 days unused unless the page is on the home screen, so the client asks iPhone users to install it and re-pairing has to be easy.

## 4. Channel

### 4.1 TLS settings

| Setting | Value |
|---|---|
| Version | Minimum and maximum TLS 1.3 |
| Key agreement | `SecP384r1MLKEM1024` only |
| Host authentication | Certificate with an ML-DSA-87 key |
| Device authentication | Required, certificate with an ML-DSA-87 key |
| ALPN | `flockdeck/1` for a paired device, `flockdeck-pair/1` for pairing. An empty result is refused by both ends |
| Session tickets and resumption | Off on both ends |
| Early data | None |
| Compression | None, at any layer, including WebSocket per-message deflate |
| Server name | The fixed string `flockdeck`. It travels in clear, so it never names the machine |

Go's chain verification is turned off (`InsecureSkipVerify` on the device, `RequireAnyClientCert` on the host) and replaced by checks in `VerifyConnection` and after the handshake. Turning it off without these checks accepts anyone, so the checks and their refusal tests are one change.

### 4.2 Checks on the connection

Both ends must close the connection unless all of these hold:

1. Version is TLS 1.3.
2. The negotiated group is `SecP384r1MLKEM1024`.
3. The suite is allowed for this build: `TLS_CHACHA20_POLY1305_SHA256` only in the WebAssembly client; that, `TLS_AES_256_GCM_SHA384` or `TLS_AES_128_GCM_SHA256` in a native program.
4. The negotiated ALPN is not empty and is the one this side asked for or serves. Go's server and client both accept an empty result, so this is an explicit check.
5. The peer sent exactly one certificate and its key is ML-DSA-87. `crypto/tls` does not report the signature scheme; in TLS 1.3 the key type fixes it.
6. The peer's key is the pinned one, or for the host, a key in its device list (except where pairing says otherwise in section 5).

Go calls `VerifyConnection` before it has checked the peer's `CertificateVerify`, on the server (`handshake_server_tls13.go`) and on the client (`handshake_client_tls13.go`). At that point the peer has shown a certificate and has not proved it holds the key, and certificates are not secret. So `VerifyConnection` may only return an error. It must not record a device as seen, add it to any list, pin anything, reset a limit or log a success. State is touched only after the handshake has completed and the Ed25519 binding (4.4) has verified. A refusal logged earlier names the key as claimed.

The WebAssembly build enforces rule 3 itself and does not depend on the host. There is no native client yet, so the host does not record a device's kind and accepts any of the three suites. Whether to record it, and to refuse AES from a browser, is decided with the first native client.

The device checks the host certificate before it sends its own, so a wrong host learns nothing about the device. In TLS 1.3 the device's handshake finishes before the host has checked the device. The device must not treat the connection as accepted until it has the host's binding and status messages.

### 4.3 Records inside TLS

TLS carries a byte stream, so everything inside it is sent as padded records:

```
record = n (4 bytes big endian) || content (n bytes) || zero bytes
         up to the next multiple of 1 024, counted from the start of n
```

A record with `n` = 0 is a keepalive and is otherwise ignored. An `n` over the limit for the current phase closes the connection before the content is read into memory. Padding that is not zero closes it. A record is passed to TLS in one write, and `DynamicRecordSizingDisabled` is set. The TLS handshake itself is not padded.

| Phase | Limit on `n` | Content |
|---|---|---|
| Binding, status and pairing | 4 096 | One JSON object |
| API | 1 048 581 | One protocol frame as defined in `ide/proto` (5-byte header and payload) |

A keystroke and a keepalive each cost 1 024 bytes plus TLS overhead.

Each end sends a keepalive after 30 seconds without sending anything, and closes after 90 seconds without receiving anything.

### 4.4 Second signature (binding)

Before any other message, each side signs the connection with Ed25519.

```
exporter = TLS exporter, label "EXPORTER-flockdeck-ide-binding-v1", no context, 32 bytes
signed   = lp("flockdeck-ide/1 binding")
        || lp(role)                 "device" or "host", the signer
        || lp(alpn)
        || lp(exporter)
        || lp(SHA-384(host certificate DER))
        || lp(SHA-384(device certificate DER))
```

The message is `{"sig": "<base64url>"}`. On `flockdeck-pair/1` it also carries `"ed25519": "<base64url public key>"`, because the other side does not have it yet.

A browser makes its signature with its WebCrypto key (section 3).

Order: the device sends first. The host verifies it, then sends its own. The device verifies that.

On `flockdeck/1` each side verifies with the pinned Ed25519 key and must refuse a message that carries a key. A missing, malformed or wrong signature closes the connection. The ML-DSA check (4.2) and the Ed25519 check must both pass; neither replaces the other.

### 4.5 Status and API

After the binding, on `flockdeck/1`, the host sends one of:

| Message | Meaning |
|---|---|
| `{"status":"ready","role":"owner"\|"watch"}` | API frames may follow in both directions |
| `{"status":"pending"}` | Paired, not yet verified. The host closes |

The host must neither send an API frame nor act on one before it has verified the device binding and sent `ready`. Verified state and role are read from the device list at admission, under the lock that revoke takes (6.2), never from anything noted during the handshake. From there the protocol is `ide/proto`, starting with `hello`. The role is attached to the connection by the host from its device list and checked on every method. Grant methods are served on a tunnel connection and need the re-confirmation in 6.4.

### 4.6 Limits before a device is accepted

- 10 seconds from tunnel open to a verified binding, then close.
- At most 8 connections at once that have not reached `ready` or `pending`.
- Pairing connections: at most 2 at once, each closed no later than its link's expiry. One that has not sent its `pair` message 10 seconds after the binding is closed.

After admission:

- At most 4 connections of one device, and at most 24 of all Watch devices together, so that Watch devices cannot take every tunnel. One more is refused, and the device retries.
- Unsent stream data of a connection is bounded at 4 MiB. What requests and streams hold in memory (files, terminal backlogs, searches, diffs) is bounded at 96 MiB a connection and 384 MiB a host, of which Watch connections together get half. A request past a bound fails with `unavailable`.
- Requests not yet started when a connection is closed are never run.
- The host lists at most 64 devices, as the relay takes at most 64 routes (8.4). `remote pair` fails with an error that says to revoke one.

### 4.7 Fresh keys

A connection lasts at most one hour or 1 GiB (both directions added). The host enforces this by closing. The device replaces the connection early, at 55 minutes or 900 MiB: it opens a new one, waits for `ready`, stops sending new requests on the old one, waits up to 30 seconds for its outstanding replies, and closes it. Terminals are attached again on the new connection and replayed. A file transfer cut by the change starts again.

After a connection drops or fails, the device retries with backoff: the step starts at 1 second and grows by half after each try, up to 60 seconds, and each delay is between half the step and all of it, so the first retry comes after 0.5 to 1 second. The step returns to 1 second only after a connection has stayed `ready` for 60 seconds. The host retries its relay connection the same way.

### 4.8 Versions and failures

The number in the ALPN is the channel version. A host that gets no ALPN it serves refuses the handshake, and the client shows "Update this page to continue". There is no fallback to an older version, another group or an unencrypted route. An empty ALPN is refused by both ends.

The TLS alert that reports a refused ALPN is not authenticated, so a relay can forge it. The message it leads to is advice only: the client must not delete keys, change settings, follow a link supplied by the connection or try anything weaker because of it.

| What the device sees | What it shows |
|---|---|
| Host key or Ed25519 signature does not match the pin | "This is not the machine you paired with". Nothing more is sent and it does not retry on its own |
| ALPN refused | "Update this page to continue", then retry with backoff |
| Relay does not accept the route (close 4001), or the host closes during or just after the handshake | "<machine> isn't available right now", retry with backoff. A relay that has just restarted refuses routes until their hosts send them again, and those of a host that is signed out until it signs in. After two minutes of refusals in a row the device retries every 30 seconds for as long as the page is open, says that a machine signed out or with remote access off is turned on there and that a device removed there is forgotten and paired again, and offers "Forget <machine>". Any other answer returns it to the backoff |
| Relay says the host is not connected, or the host does not answer after the relay does | Machine unreachable, with when it was last seen, retry with backoff |
| The relay's socket does not open | "Could not reach Flockdeck Remote", check that this device is online, retry with backoff and at once when the device comes back online |
| Relay says a limit is reached (close 4008, 8.6) | Too many connections right now, retry with backoff |

A device must never delete its keys because of an error. A relay can cause any of these. Keys go only when the user chooses "Forget this machine".

### 4.9 Methods and roles

Every method of `ide/proto` and the role it needs. An Owner connection may call all of them; a Watch connection only those marked Watch, and the host refuses the rest with `forbidden` before any handler runs. A local connection (loopback with the host token) is an Owner. The parameters and results are the Go types in `ide/proto/messages.go`, and `ide/proto/ts/proto.ts` is generated from them. `TestChannelDocListsEveryMethod` fails when this table and `proto.Methods` differ.

From minor 18 an error may carry `reason`, what a refusal is, for a client to act on without reading the message, whose words may change: `watch_only` for a Watch device refused an Owner's method or read, `at_machine` for what only a window on the machine itself may do, and `not_repo` for a folder in no git repository. An older host sends none, and a client knows those refusals by their words.

Watch methods only read, apart from the `push` methods, with which a device changes its own notifications. A request is one control frame of at most 1 MiB and a stream data frame is at most 64 KiB; the memory bounds of 4.6 apply after that. Every connection that has said `hello`, Watch ones too, gets every event, apart from events about scratch files (4.9), until it names the events it reads with `events.want`; from then it gets only those. The host holds the events it did not send for 10 seconds, up to 256 KiB, and sends those that a later `events.want` names ahead of its answer, so an event sent as the client added its first listener of it is not lost, and comes before the answers to the requests after that `events.want`.

A result of 1 KiB or more that opens no stream carries `digest`, the first 16 bytes of the SHA-256 of its JSON in unpadded base64url. A request may carry `have`, the digest of the answer the device holds from the same method with the same params. When the new answer has that digest, the response is `{id, digest, same: true}` and leaves the result out. A reconnect reads everything again, as events are not replayed, and a git status or folder read again after a change elsewhere is often the same; neither is then sent whole. The digest only names bytes the device already has from this host over the channel, so it adds nothing an attacker on the relay could use. When the new answer differs and the host sent the one named by `have` to a connection of the same role, this one or an earlier one, a JSON object that changed a little comes as `{id, digest, patch}` instead: `patch.splice` names arrays and, for each, splices `{at, del, ins}` applied in order (`at` is the index in the new array), then `patch.set` replaces or adds whole fields and `patch.unset` removes them. The host keeps the last such answer for each method and params, up to 8 MiB a connection, and the ones sent on any connection by role, method, params and digest, up to 16 MiB in all, so that a device that reconnects after a change is sent a patch to what it holds. It sends a patch only when it is under half the answer. `patch.check` is the digest of the new answer written in a form a browser can write again: object keys in code point order, no space, U+2028 and U+2029 escaped, `-0` kept. The device writes the patched answer that way and uses it only when the two agree; otherwise, or when it cannot apply the patch, it asks again without `have`. A git status of 10,000 changes that gains one change takes a few hundred bytes instead of 770 KB.

A project folder may be one repository or hold several. Requests that name a checkout (`CheckoutParams`) also take `repo`: the path, relative to the project folder and with forward slashes, of the repository they act on, as `vcs.repos` lists it. Empty means the project folder's own repository. `checkout`, when given, must be a working tree of that repository; a working tree of a repository inside the project folder may also be named by its path alone, without `repo`. The host refuses with `not_found` a `repo` that is not a folder inside the project, reached through no link or junction, holding a `.git` folder of its own. Where the file system ignores case, a `repo` in another case names the same repository, and the host's answers and events name it as it is on disk. The `vcs.changed` event names the repository with `repo`, and `vcs.repos` is sent with the project id when the set of repositories changes or one of them has another branch checked out.

`checkout` set to `scratch`, with no `repo`, names the project's scratch files: a folder the host keeps in its state directory, `scratch/<project id>`, made when first asked for and removed with a project that is no longer kept. The files methods and the language servers take it, with paths checked as in a checkout, and the rest of the state directory stays refused. Every other method refuses it with `invalid`. A Watch device reads no scratch files: the files methods and `lsp.status` refuse it the scratch checkout with `forbidden`, the files methods also refuse it the scratch folder reached through a project rooted above the state directory, and events about scratch files go to Owner connections only.

A `vcs` method that writes the working tree, or makes a commit or a tag, first reads the repository's own git configuration. It is refused with `git`, naming the setting, when that configuration names a clean, smudge or process filter, an `include`, an LFS setting, a merge driver or a signing program. The notes below call this the write check.

| Method | Role | Notes |
|---|---|---|
| `hello` | Watch | First request on every connection; the answer names the connection's role. Since minor 5 a client may send requests after it without waiting for the answer; they are served after it, by the role it names. Since minor 9 a connection with no successful `hello` 30 seconds after it opened is closed |
| `events.want` | Watch | Names the events the connection reads; the others are not sent to it |
| `projects.list` | Watch | |
| `projects.open` | Owner | |
| `files.browse` | Owner | The folders in `path`, or in the home folder with none, by name, with the `parent` folder, for choosing a project folder on a device with no folder dialog. Files are left out; at most 2000 folders, with `truncated` set past that. The state directory is left out, and refused as `projects.open` refuses it (6.6) |
| `projects.rename` | Owner | |
| `projects.close` | Owner | |
| `projects.closed` | Owner | Projects taken off the list, newest last. Their sessions can still be running; `projects.open` on a root brings the project back with its id |
| `projects.setPullMode` | Owner | Keeps `merge` or `rebase` as how the project pulls a branch that has moved on as well as fallen behind, or with none forgets it. Kept in the host's project list, never in the repository; `vcs.pull` with no `mode` uses it |
| `projects.setFormatOnSave` | Owner | Keeps whether the window reformats a changed file through its language server before saving it. Kept in the host's project list |
| `projects.setRerunOnSave` | Owner | Keeps whether the window runs the project's latest tests again when one of its files is saved. Kept in the host's project list |
| `files.tree` | Watch | |
| `files.read` | Watch | With `have`, the version the device holds, a file still at that version comes back as `same` and opens no stream |
| `files.search` | Watch | Lines matching a query, as a stream of hits. `mask` is comma-separated globs, `!` to leave files out, at most 32 in 1000 bytes; past that it is refused with `invalid` |
| `files.names` | Watch | |
| `files.find` | Watch | The checkout's files whose path has the letters of `query` in order, whatever their case, as a stream of one JSON string per line: the files git tracks first, then those it neither tracks nor ignores. From minor 7; the command box uses `files.names` with an older host |
| `files.todos` | Watch | The checkout's TODO items as a stream of `files.search` hits, found with the words of the `todo` setting after a comment's start, each hit's column at the word. The limits and the files left out are a search's |
| `files.write` | Owner | |
| `files.watch` | Owner | |
| `files.create` | Owner | A file may start with `content`, at most 64 KB; local history keeps it |
| `files.rename` | Owner | Local history keeps each file moved, up to 2000 of a folder, before and after |
| `files.copy` | Owner | Copies a file or folder to `to`, where nothing is. Git's own folders inside are left out, and a link or special file refuses the copy. At most 10000 files and folders and 200 MB; local history keeps each file copied |
| `files.compareFolders` | Owner | The files that differ between the folders at `path` and `to`: added, removed, changed, or unchecked when the 256 MB read for files of one size is spent. Git's own folders are left out, links and special files are counted, and each folder holds at most 10000 files. A link on the way to either folder is refused if it leads into git's own folder or the state directory. At most 5000 files are listed, fewer for long paths, with `truncated` set |
| `files.delete` | Owner | Local history keeps each file first, up to 2000 of a folder |
| `files.download` | Owner | |
| `files.reveal` | Owner | |
| `files.upload` | Owner | |
| `history.list` | Watch | A file's kept versions, newest first. Refused inside `.git` as `files.read` is |
| `history.folder` | Watch | The files under a folder with versions kept, deleted ones included |
| `history.read` | Watch | One version, as a stream like `files.read`'s |
| `history.restore` | Owner | Keeps the file as it is, then writes the version back |
| `files.replacePreview` | Owner | Every match of a search, up to 1000, with what each becomes, and the version of each file. It takes the same `mask` as `files.search` |
| `files.replace` | Owner | Replaces the matches picked from a preview. A file that changed since the preview is left as it was and listed with the reason. Local history keeps each file picked before, and each file changed after |
| `term.open` | Owner | |
| `term.list` | Watch | |
| `term.attach` | Watch | A Watch device cannot attach a shell opened with no project |
| `term.input` | Owner | |
| `term.resize` | Owner | `by` names the window. The window that typed last sizes the terminal; the host keeps its name as `sizedBy` and sends `term.resized` to every window, and the others fit that size without sending one |
| `term.rename` | Owner | Names a terminal of a project: one line of at most 60 characters, trimmed. The host keeps the name while the terminal runs and sends `term.renamed`, the terminal, to every window |
| `term.close` | Owner | |
| `runs.list` | Watch | The project's run configurations. The host keeps them in `runs.json` and never reads them from the repository. A Watch connection gets them without their commands or `env` values, which can hold a secret. When `runs.json` could not be read at start, an Owner also gets `unreadable`, where the damaged file was moved; the list starts empty |
| `runs.save` | Owner | A name and one line of command without control characters, and a folder of the checkout. Optional `envFile`, a path in the checkout, and `env`, at most 100 variables, each a name a shell can set and one line of value of at most 4000 bytes. Every change sends `runs.changed` with the project |
| `runs.delete` | Owner | An id already gone is ignored |
| `runs.start` | Owner | Starts the user's shell as a shell of the project in the configuration's folder of the checkout and types the command with Enter. The shell gets the configuration's environment: the variables of its `envFile`, read now (at most 64 KiB of NAME=value lines, as a .env file has them), then its `env`; a file that cannot be read or parsed refuses the run with `invalid`. `tests.start` and `debug.start` give the program the same environment. `command` is the command as the person was shown it; one that has changed since is refused with `conflict`. `replace` names a shell of the project to close first; any other terminal is left |
| `runs.told` | Owner | The person has been told that the run configurations could not be read: `runs.list` stops giving `unreadable` |
| `debug.start` | Owner | Debugs a run configuration, as the window showed it, in a new terminal: `go run` or `go test` under Delve, and a `node`, `npm`, `npx`, `pnpm`, `yarn`, `tsx` or `ts-node` command under js-debug, refused with `unavailable` and how to install it when the host has no js-debug; one session a project, a new one ending the last (debug.md) |
| `debug.startTest` | Owner | Debugs one test function of the package in `dir`, as `dlv test` with `-test.run '^Name$'`; or, with `id`, a node --test or vitest configuration, the test `name` (its suites' names first, at most 20 parts and 2000 bytes) of `file` under js-debug, as that configuration runs it with a name pattern for it alone |
| `debug.adapters` | Owner | What the host found to debug with beyond Go: `jsDebug`, the command that starts js-debug, or `noJSDebug`, why it was not found. js-debug is the `debug.jsDebug` path of the settings, run under node for a `.js` file, or else `js-debug-adapter` on the PATH; nothing is downloaded |
| `debug.stop` | Owner | Ends the session and its program |
| `debug.continue` | Owner | Continues a stopped thread |
| `debug.next` | Owner | Steps over |
| `debug.stepIn` | Owner | Steps into |
| `debug.stepOut` | Owner | Steps out |
| `debug.pause` | Owner | Stops the running program where it is; in Go every goroutine stops, and the thread named, if any, is the one shown |
| `debug.runTo` | Owner | Runs a stopped thread to a line, through a breakpoint set until the next stop |
| `debug.threads` | Owner | The stopped program's threads, or goroutines, at most 1000; under js-debug, those of each of the program's processes |
| `debug.evaluate` | Owner | A watch expression in a stopped frame, at most 1000 bytes, in the context where the adapter runs nothing of its own: `watch` for Delve, and `hover` for js-debug, where V8 refuses an expression with side effects; one that starts with `call` or `dlv` is refused with `invalid` |
| `debug.stack` | Owner | A thread's frames, at most 200; paths relative to the checkout, or empty outside it |
| `debug.scopes` | Owner | A frame's scopes |
| `debug.setVariable` | Owner | Sets a child, by `name`, of the scope or variable `ref` of the stopped program to `value`, which follows the rule for `debug.evaluate`; gives the variable as the adapter now has it |
| `debug.variables` | Owner | Children of a scope or variable, at most 100; an array or slice's elements a page at a time |
| `debug.status` | Owner | The project's latest session in full: where it stopped and why, or how it ended. The `debug.state` event, which Watch connections get too, carries only the session, project, run and state |
| `debug.breakpoints` | Owner | The project's breakpoints, by file, with those a running session could not place |
| `debug.setBreakpoints` | Owner | Sets one file's breakpoints, at most 500 a project, each with an optional condition, hit count or log message, and hands them to a running session; a condition or `{expression}` of a log message follows the rule for `debug.evaluate` |
| `tests.start` | Owner | Runs a run configuration whose command is `go test`, `node --test` or `vitest`, as the window showed it, with a machine-readable reporter (tests.md), all of it or only the tests picked (at most 200, each of a package the project's latest run listed), and with coverage if asked (`go test` and `vitest` only); one run a project, a new one ending the last. The `tests.changed` event, which Watch connections get too, carries only the counts and state |
| `tests.startOne` | Owner | Runs one test, or subtest, of the package in a folder of the checkout, as `go test -json` with a `-run` for it alone |
| `tests.stop` | Owner | Ends a run and what it started |
| `tests.status` | Owner | The project's latest run: at most 5000 packages, tests and subtests, and each package's folder in the checkout |
| `tests.output` | Owner | The end of one node's output, at most 64 KiB; a run keeps at most 8 MiB of output in all |
| `tests.history` | Owner | The project's runs that ended since the host started, newest first, at most 20: each run's summary, configuration, start time, how long it took in milliseconds, the tests that failed (at most 100, with `moreFailed`) and its 5 slowest tests |
| `tests.coverage` | Owner | The coverage of the project's latest run, once it has ended: for at most 5000 files their statement counts and lines as covered, partly covered or missed, at most 200,000 spans of lines in all, from a report of at most 32 MiB |
| `sessions.list` | Watch | Each session, as `session.changed` events carry it too. From minor 10 a session has `writes`: the files it changed most recently, newest first, at most 20, each with its path, relative to the session's checkout when inside it, and `at`, when it last wrote it in RFC 3339. The commit box names a session that wrote a checked file in the last few minutes; with an older host it names one that is working in the checkout |
| `sessions.start` | Owner | |
| `sessions.preview` | Owner | |
| `sessions.resume` | Owner | |
| `sessions.listEarlier` | Owner | |
| `sessions.transcript` | Owner | A conversation as Markdown on a stream, with a file name: what you and Claude said, and the tools Claude used; at most 8 MB |
| `sessions.turns` | Owner | A page of a conversation's messages, in order, from `after`, the `next` of the page before; up to 200 messages, 1 MB of their text, or 64 MB of the file read; `next` is left out after the last page |
| `sessions.search` | Owner | Searches what was said in the project's 200 newest conversations, case aside; up to 50 matches, newest first, 3 lines each |
| `sessions.rename` | Owner | |
| `sessions.queue` | Owner | The host types the prompt, as a paste and Enter, once Claude waits at its prompt; empty text takes it away; kept across restarts, and dropped if the session starts another conversation. From minor 20, with `was`, the queued prompt the client saw, the change is refused with `conflict` when the queued prompt is no longer that: another device changed it, or it was sent or taken away. An older host ignores `was` |
| `sessions.pin` | Owner | Pinned sessions are listed first, on every device; kept across restarts |
| `sessions.restart` | Owner | |
| `sessions.moveTo` | Owner | Starts the session again on another provider, resuming its conversation with `--resume`, on the new provider's model. A session that leaves Anthropic while it, or the sign-in, has run out gets `movedFrom: "anthropic"`, which moving it back to Anthropic clears. Refused with the provider's reason when its server cannot be made ready; the session is then left as it was |
| `limits.get` | Watch | Whether the host's Anthropic sign-in has run out: `limited`, `reason` (`rate_limit` or `billing` from a turn that ended on one, `usage` from a status line window at 100%) and `resetsAt` in Unix seconds when known. The `limits.changed` event carries the same whenever it changes, and when the reset time passes |
| `limits.clear` | Owner | From minor 23. Ends the limit, for when the person has added credit or knows the usage is back, and answers the state after, which `limits.changed` carries too. A turn that ends on a limit, or a status line window at 100%, sets it again |
| `sessions.end` | Owner | |
| `sessions.attachImage` | Owner | |
| `sessions.stats` | Watch | |
| `requests.list` | Watch | |
| `requests.answer` | Owner | A question takes one of its labels as `choice`, or with `typed` the person's own answer, as its Other does in the terminal |
| `vcs.repos` | Watch | The repositories of the project: the folder itself when it is in one, otherwise each folder up to three levels down that holds a `.git` folder, with its `path` and current `branch`. Hidden folders, package and build folders such as `node_modules` and `vendor`, linked worktrees, submodules and links are not looked in. At most 200, read again every 15 seconds; a folder with none is read again less often, up to every 4 minutes, until one is found |
| `vcs.status` | Watch | `ahead` and `behind` against the branch's upstream. A branch with no upstream that a push would publish has `newBranch`, and `ahead` counts its commits the remote does not have, as `vcs.pushPlan` does. From minor 13, `staleLock`, told only to an Owner, is that the repository's index.lock is older than a git command takes and no git runs on the computer: one that stopped part way left it |
| `vcs.diff` | Watch | With `commit`, what that commit changed in the path |
| `vcs.log` | Watch | Paged: `next` is the cursor for the page after. A commit's `session` names the session that made it, when the host saw it do so. `author` and `text` keep commits whose author or message holds them, as plain text in any case: one line of at most 200 bytes each. A `path` that is a folder is not followed through renames |
| `vcs.compareBranches` | Watch | The commits in `a` that `b` does not have (`onlyA`) and those in `b` that `a` does not have (`onlyB`), newest first, at most 500 of each, with `moreA` and `moreB` when a side has more. In a folder of a repository, only the commits that changed it. Each of `a` and `b` is a branch, tag or commit id |
| `vcs.show` | Watch | A commit's message and changed files, with `session` as in `vcs.log` |
| `vcs.worktreeDiff` | Watch | The tracked files under the checkout that differ between `ref` (a branch, tag or commit, at most 255 bytes, no control characters) and the working tree, with `commit` the id it named. Untracked files are not listed. At most 2000 files, with `truncated` past that. From minor 16, with `from` (a branch, tag or commit, as `ref`) it lists the files that differ between `from` and `ref` instead, with `from` the id it named, and reads no working tree; an older host ignores `from` |
| `vcs.branchSummary` | Watch | What the checkout's branch holds that the project's own checkout does not: `total` commits, the newest 20 of them in `commits` (with `session` as in `vcs.log`), and each file the branch changed since it left, with lines `added` and `removed`, or `binary`. At most 200 files, with `filesCut` past that. The project's own checkout has none |
| `vcs.patch` | Watch | The diff of `paths` (1 to 1000) since the last commit, as `git apply` takes it, in a `DiffResult`. Untracked files are not in it |
| `vcs.applyPatch` | Owner | Applies `patch` (at most 512 KB) to the working tree, all of it or none, and lists the files it changes; with `check` only checks. Refused with `invalid` before git writes when the patch makes or changes a link or submodule, names a path outside the checkout, in `.git` or in the state directory, or reaches a path through a link on disk; with `conflict` when it does not apply. Local history keeps each file first |
| `vcs.fileAt` | Watch | A file as a branch or commit has it, to compare with the working copy. `path` is its name now; a rename in the index is followed, and `path` in the result is the name at the commit. The bytes come on `stream`, at most `MaxFileSize`, as git stores them: no textconv driver or filter runs. `missing` says the commit has no such file. With `top`, `path` is from the top of the repository, as a review names a file outside the checkout, and no rename is followed |
| `vcs.blame` | Watch | The commit that last changed each line; refused after 10 seconds |
| `vcs.lineLog` | Watch | `git log -L` on lines `start` to `end` of the file on disk, placed in the last commit through the uncommitted diff (`start` and `end` in the answer; `uncommitted` counts the lines with no history, and with only those there are no commits; `renamedFrom` is the name in the last commit of a file whose rename is not committed, which -L follows): up to 100 commits, newest first, each with the diff of those lines. Refused, as blame is, when the repository's config names a program reading would run; no textconv or external diff runs; refused after 10 seconds or past 4 MB |
| `vcs.stage` | Owner | |
| `vcs.unstage` | Owner | |
| `vcs.hunk` | Owner | Refused with `conflict` when the diff's `version` has changed. With `lines`, only those added and removed lines of the hunk |
| `vcs.undoHunk` | Owner | Takes hunk `hunk` of `path`'s diff `into...commit`, both full commit ids, with `path` named from the top of the repository as that diff names it, back out of the file in the checkout, as an uncommitted change; the file's version before is kept in local history. Refused with `conflict` when HEAD is not `commit`, the hunk's body is not `lines`, the file has uncommitted changes, or the hunk does not come out cleanly (`git apply --reverse --check`) |
| `vcs.revert` | Owner | |
| `vcs.commit` | Owner | With `amend`, replaces the last commit, which must be `expectedHead`, with one that has the message and also the paths; with no paths only the message changes. A merge in progress is refused. Without `staged` each path goes as it is in the working tree. From minor 11, with `staged` a path with something staged goes as it is in the index, its unstaged changes left in the working tree, and a path with nothing staged goes whole; whatever else is staged stays staged and out of the commit. A stopped merge, cherry-pick or revert is committed whole either way |
| `vcs.lastCommit` | Owner | The last commit with its whole message, and `pushed`: the remote-tracking branches that already have it, which an amend would make need a force push |
| `vcs.init` | Owner | From minor 12. Makes the project folder, which is in no repository, a git repository, with git's own first branch. Its files become changes; nothing is committed. A folder already in a repository is refused with `conflict` |
| `vcs.unlock` | Owner | From minor 13. Removes the index.lock `staleLock` tells of. A lock that may be a running git's, being new or with a git running on the computer, is refused with `conflict` and left; one already gone is no error |
| `vcs.fetch` | Owner | |
| `vcs.pull` | Owner | Fast-forwards only, unless `mode`, or with none the project's kept pull mode, is `merge` or `rebase`. Every mode passes the write check; a branch that has moved on too is refused with `conflict` and detail `diverged`. A merge or rebase that stops returns `conflicts` and stays under way |
| `vcs.pushPlan` | Owner | What a push would send and where, from the last fetch: `commits`, and `replaced` with `lease` when the remote branch has commits the branch no longer has |
| `vcs.push` | Owner | `lease` from the plan replaces the remote branch with force-with-lease; there is no plain force. `noUpstream` skips setting a new branch's upstream |
| `vcs.branches` | Watch | The local branch names and the current one, names only, for choosing whose `vcs.log` to read |
| `vcs.worktrees.list` | Owner | Each working tree with its state, `made` for one Flockdeck made, and `behind` and `ahead`: the commits of the project folder's HEAD its HEAD lacks, and its own that the project folder lacks. Overlaps between trees and conflicts with the project folder. `order`: for each unmerged branch compared, whether it merges into the project folder's commit cleanly now, and which others that merge cleanly now would conflict once it has landed (`breaks`) |
| `vcs.worktrees.create` | Owner | Makes a working tree of the repository `repo` on a new branch, next to that repository |
| `vcs.worktrees.remove` | Owner | Deletes a working tree's folder, in one of two ways. With `discard`, a tree Flockdeck made (`made` in `vcs.worktrees.list`) that is kept only for its work, commits not merged or changes not committed, is deleted with that work and its branch, merged or not; a tree made by hand, or one a session is running in, is refused. Without it, the tree must be clean, merged and unused, and with `deleteBranch` its branch goes too, as merged; a tree not on a branch is refused before its folder is removed. The audit log records "discard branch" with the branch's last commit, or "discard detached tree" with the commit of a tree on no branch |
| `vcs.worktrees.ignored` | Owner | What removing a working tree deletes that git does not keep: its ignored files, counted and sized up to 20,000, with the first five of git's names for them. A wholly ignored folder is one name. Links are counted, not followed |
| `vcs.worktrees.prune` | Owner | |
| `vcs.mergePreview` | Owner | What merging the checkout's branch into the project folder's would take, and whether it is blocked. `conflicts` are the files git cannot merge, and `regions` where in them, from the markers git writes: the line in the project branch's file and what each branch has there, at most `MaxConflictRegions`. `diffFiles` lists every file of the branch's diff with its counts, at most `MaxReviewFiles`; `diff` holds the hunks of the first that fit in 256 KB and the rest are `cut`. `uncommitted` and `uncommittedFiles` are the same for the checkout's tracked files against HEAD, left out, with `uncommittedHidden` saying why, when the checkout's config would run a program on a read of its files; the rest of the preview, and the merge, go ahead. Flockdeck's state folder is left out of both. With `summary`, both diffs are left out and their lists are empty, for a view that shows only the counts. With `ignoreSpace`, changes of whitespace alone are left out of both diffs and files changed only in whitespace out of their lists; those hunks are not the branch's own, so `vcs.undoHunk` is not offered on them |
| `vcs.merge` | Owner | |
| `vcs.conflicts` | Owner | The paths with an unresolved merge, which sides have them, and `submodule` for a submodule both sides moved, which is resolved by taking a side |
| `vcs.resolve` | Owner | |
| `vcs.abort` | Owner | Abandons the merge, cherry-pick or rebase under way (`operation` in `vcs.status`, which only an Owner is told), or ends a bisect, going back to where it started. That start point is read from git's file and must be a branch that exists or a commit; otherwise the end is refused with `conflict` |
| `vcs.continue` | Owner | Goes on with the operation under way once nothing is left to resolve; a rebase may stop again, with `conflicts`. Refused with `conflict` when git's saved todo list has an `exec` line the host did not write, or the saved merge strategy is not one of git's own, and always for a bisect, which goes on by marking commits |
| `vcs.skip` | Owner | Leaves out the commit a rebase, cherry-pick or revert stopped at and goes on, which may stop again with `conflicts`; refused for a merge or a bisect, and as `vcs.continue` is for a todo list it did not write. `vcs.status` says where it stopped in `progress` |
| `vcs.bisect` | Owner | The bisect under way: the commit checked out (`current`), `bad`, `good` and `skipped`, how many commits are `remaining`, and once found `firstBad`. `terms` holds the words for bad and good when the bisect uses others; it is read from git's own files, shown and never replayed |
| `vcs.bisectStart` | Owner | Starts a bisect between `bad` (HEAD when empty) and `good`, each resolved to a commit first, `good` before `bad`, and checks out the first commit to test. Refused while another operation is under way |
| `vcs.bisectMark` | Owner | Marks the commit checked out `good`, `bad` or `skip`, and git checks out the next. Refused when no bisect is under way, when it has found the first bad commit, or when it uses its own terms. A command is never run to mark commits (no `bisect run`) |
| `vcs.refs` | Owner | Local branches, with `merged` (HEAD holds all its commits), `upstream` and the `worktree` of another checkout that has it, remote-tracking branches, and `tags`, newest first, with the commit each names |
| `vcs.switch` | Owner | Checks out a local branch, or with `remote` a remote-tracking one as a new local branch that tracks it. Changes in the working tree are carried across; git refuses when one would be written over |
| `vcs.branchCreate` | Owner | At `from` (a commit or branch) or HEAD; with `switch` it is checked out |
| `vcs.branchRename` | Owner | |
| `vcs.tagCreate` | Owner | A lightweight tag on `commit`, or an annotated one when `message` is set, after the write check. Names are checked as branch names are, and one already taken is refused with `invalid` |
| `vcs.tagPush` | Owner | Sends a local tag to the remote a push of the branch goes to, named in full so a branch of the same name is not touched |
| `vcs.tagDelete` | Owner | Deletes the local tag; with `remote`, deletes it on the remote first. From minor 19 its `object` is what the tag held: its commit, or an annotated tag's tag object |
| `vcs.tagRestore` | Owner | From minor 19: makes the local tag `name` again at `object`, as `vcs.tagDelete` returned it; refused when there is a tag of that name |
| `vcs.branchDelete` | Owner | A branch git does not find merged is refused with `conflict` unless `force`; one that is checked out is refused. Answers with the commit it was at, in full and short, which also goes in the audit log |
| `vcs.cherryPick` | Owner | `commits`, 1 to 100, none a merge, applied oldest first; of several, one already applied is passed over. Stops with `conflicts`, to go on with `vcs.continue` (or `vcs.commit` for one) once resolved |
| `vcs.revertCommit` | Owner | A new commit for each of `commits` that undoes it, the newest first, none a merge. Stops with `conflicts` as `vcs.cherryPick` does |
| `vcs.rebase` | Owner | Interactive: every commit after `onto`, reordered, reworded, squashed, fixed up or dropped. Stops with `conflicts` as `vcs.integrate` does. Refused with `conflict` and detail `rewrite` for commits on the upstream until `rewrite` is set |
| `vcs.reset` | Owner | Moves the branch back to a commit HEAD holds: `soft` or `mixed` leave the working tree, `hard` makes the files the commit's, after the host keeps each file it changes. Refused when HEAD is not `expectedHead` |
| `vcs.resetPreview` | Owner | What a reset to the commit takes away: the commits that leave the branch, how many of them no other branch, tag or remote branch holds, and the files with uncommitted changes (the first 20, and the count). Refused as `vcs.reset` is |
| `vcs.integrate` | Owner | Merges a local branch into the checkout's branch, or with `rebase` replays the checkout's commits onto it. A rebase is refused with `conflict` while the checkout has uncommitted changes, whatever `rebase.autoStash` says. Stops with `conflicts` |
| `vcs.stashes` | Owner | Newest first. A stash is named by its commit `id` |
| `vcs.stash` | Owner | The checkout's changes, with `untracked` its untracked files too, or with `paths` (at most 1000, each inside the checkout) only those files' changes. Refused with `conflict` when there is nothing to stash |
| `vcs.unstash` | Owner | Applies a stash; it is dropped unless `keep`, and only when it applied without `conflicts` |
| `vcs.stashBranch` | Owner | Makes branch `name` at the commit stash `id` was made on, checks it out and applies the stash there, dropping it if it applied. Local history keeps the files it may write over |
| `vcs.stashDrop` | Owner | From minor 19 it returns the stash's `commit` and its `message`, the line the list shows |
| `vcs.stashRestore` | Owner | From minor 19: puts a dropped stash back as the newest, from what `vcs.stashDrop` returned; refused when it is on the list or git no longer has it |
| `vcs.shelves` | Owner | The shelves of the checkout's repository, newest first, at most 200. The host keeps them in its state directory, `shelf/<project id>/<repository>/`, named by the repository's main working tree, so its worktrees share them and each repository of a folder of them has its own. A project no longer kept takes its shelves with it |
| `vcs.shelve` | Owner | Puts whole files `paths`, untracked text files too, as they differ from the last commit, and `hunks` of other files' unstaged diffs, each named as `vcs.hunk` names one and refused with `conflict` when its `version` is old, on a shelf called `name` (one line, at most 200 bytes), then reverts them. At most 1000 files and hunks and 16 MiB of patch. The shelf is saved before anything is reverted. Local history keeps each file first. From minor 17, a whole file written while the shelf was made, after its patch was read, is not reverted, since it holds what the shelf does not: the answer's `left` names those files. An older host reverts them |
| `vcs.unshelve` | Owner | Applies a shelf to the working tree; when it applies as it is, the shelf is dropped. Otherwise git merges it three ways, marking conflicts in the files, and `failed` names the files that did not apply cleanly; the shelf is kept. Local history keeps each file first |
| `vcs.shelfDiff` | Owner | A shelf's patch as a `DiffResult` |
| `vcs.shelfDrop` | Owner | |
| `review.comments` | Owner | The checkout's draft review comments. The host keeps them in `reviews.json`, so every device sees the same drafts |
| `review.addComment` | Owner | Every change to the drafts sends `review.changed` with the checkout's folder |
| `review.editComment` | Owner | |
| `review.deleteComments` | Owner | An id already gone is ignored: two devices can send the same drafts |
| `review.markSent` | Owner | Keeps the drafts `ids` (at most 200) as sent to session `to` (one line of plain text), with the host's time in `sentAt`. A comment already sent keeps its first `sentTo` and `sentAt`; a sent comment can no longer be edited |
| `review.resolveComments` | Owner | Sets `resolved` on sent comments `ids` (at most 200); drafts are left as they are. A checkout full of comments drops its oldest resolved one to make room for a new draft |
| `lsp.status` | Watch | |
| `lsp.sync` | Owner | |
| `lsp.close` | Owner | |
| `lsp.hover` | Owner | |
| `lsp.definition` | Owner | A server's answer over 4 MB, or with more objects than a real server sends, is refused with `too_large` before it is read |
| `lsp.external` | Owner | Reads a file outside the project, only one a language server named as a location; text up to 5 MB, else `too_large` or `invalid` |
| `lsp.references` | Owner | A server's answer over 4 MB, or with more objects than a real server sends, is refused with `too_large` before it is read |
| `lsp.implementation` | Owner | Where the interface, method or type at a place is implemented, at most 200 places; `unavailable` from a server that cannot say |
| `lsp.typeDefinition` | Owner | Where the type of what is at a place is defined |
| `lsp.hierarchy` | Owner | One level of the call hierarchy (`callers`, `callees`) or type hierarchy (`supertypes`, `subtypes`) of what is at a place, at most 200 items; a deeper level is asked at an item's own place |
| `lsp.codeActions` | Owner | |
| `lsp.prepareRename` | Owner | |
| `lsp.rename` | Owner | |
| `lsp.willMove` | Owner | The edits, such as imports, that the checkout's running servers make for moving `path` to `to`, to the files as they are before the move. No files when no running server offers them. Refused as `lsp.rename` is when an edit would change a file outside the checkout or make, move or delete one |
| `lsp.moved` | Owner | Tells the running servers that `path` moved to `to` |
| `lsp.signatureHelp` | Owner | |
| `lsp.inlayHints` | Owner | |
| `lsp.completion` | Owner | Items carry documentation up to 1000 bytes each, 64 KiB in all. From a server that resolves items, one without documentation has `resolve`, and the list a number, `list` |
| `lsp.completionDoc` | Owner | The documentation and detail of item `item` of completion list `list`, asked of the server, cut as `lsp.completion` cuts them; empty for an item of a list that is no longer the last |
| `lsp.format` | Owner | |
| `lsp.folds` | Owner | |
| `lsp.selectionRanges` | Owner | The pieces of code around a place, the smallest first, each holding the one before: what Extend selection steps through |
| `lsp.symbols` | Owner | A file's structure: its symbols as a tree (`textDocument/documentSymbol`). A server's answer over 4 MB, or with more objects than a real server sends, is refused with `too_large` before it is read |
| `lsp.workspaceSymbols` | Owner | The checkout's symbols matching a query (`workspace/symbol`), at most `limit`, within 10 seconds. A server's answer over 4 MB, or with more objects than a real server sends, is refused with `too_large` before it is read |
| `lsp.restart` | Owner | |
| `checks.get` | Watch | |
| `checks.allow` | Owner | |
| `checks.run` | Owner | |
| `checks.output` | Watch | |
| `team.tree` | Watch | From minor 14, `perSession` and `onComputer`: how many helpers of one session may run at once, and how many on the computer. An older host has neither, and the window takes 4 and 8. From minor 25, a helper with a worktree of its own, or a worktree set, has `checkout`, that worktree or the set's folder, and `branch`, kept after its session ends, so the work of one that stopped without an answer can still be reviewed or discarded. A helper in its parent's folder has neither |
| `team.results` | Owner | |
| `team.roles.list` | Owner | |
| `team.roles.save` | Owner | |
| `team.roles.delete` | Owner | |
| `team.approveSpawn` | Owner | |
| `team.setSpawnAsk` | Owner | |
| `usage.get` | Watch | |
| `usage.setStatusLine` | Owner | |
| `devices.list` | Watch | |
| `devices.rename` | Owner | |
| `devices.setRole` | Owner | Grant when raising to `owner` (6.4) |
| `devices.confirm` | Owner | At the computer only (5.7) |
| `devices.revoke` | Owner | 6.3 |
| `devices.startPairing` | Owner | Grant (6.4) |
| `devices.verify` | Owner | Grant when `yes` (6.4) |
| `devices.keys` | Owner | 6.4 |
| `devices.grantChallenge` | Owner | 6.4 |
| `devices.audit` | Owner | |
| `devices.auditDownload` | Owner | |
| `devices.setEmailPairing` | Owner | Turns pairing by email (5.7) off; turning it on is taken only from a local connection |
| `push.status` | Watch | Needs a device or the machine |
| `push.subscribe` | Watch | Needs a device; the machine itself cannot subscribe |
| `push.unsubscribe` | Watch | Needs a device; acts on the caller |
| `push.set` | Watch | On the caller, or on any device for an Owner (8.8) |
| `push.test` | Watch | On the caller, or on any device for an Owner; rate limited (8.8) |
| `push.showing` | Watch | The sessions the calling window has on screen while its page is in view, and from minor 8 `focused`, whether the window has the focus; kept until the connection closes (8.8) |
| `remote.get` | Owner | While remote access is on, `clientQR` is the client origin as a QR code (rows of squares, `1` for dark, no quiet zone), for a phone to open the remote page. From minor 21, `defaultRelay` is the relay used when none is chosen; `remote.set` with it as `relay` goes back to it. An older host sends none |
| `remote.set` | Owner | |
| `remote.retry` | Owner | |
| `remote.billingLink` | Owner | |
| `remote.desktops` | Owner | The computers on the relay account, this one marked `self` |
| `remote.removeDesktop` | Owner | Takes one desktop off the account and never the ones it added: the host sends the relay `{"cascade":[]}`. Removing this computer deletes its credential and turns remote access off, and a device that asked through the relay is answered first and then disconnected, as with `remote.set` off. Paired devices are kept. A device through the relay may remove only this computer |
| `remote.joinCode` | Owner | A one-time code another computer uses with `flockdeck remote enable` to join this account, with `qr`, the code as a QR code, for a phone to carry it. Only at this computer |
| `remote.deleteAccount` | Owner | Deletes the relay account with every desktop on it, this computer included, when `confirm` is `"delete"` (`invalid` otherwise). A running subscription is refused with `conflict` before anything is disconnected: deleting the account does not cancel it, so it is cancelled from Billing first and the account can be deleted once the period paid for has ended. Once the relay has deleted it, this computer's credential is deleted, remote access turns off and devices are disconnected; a refusal leaves everything as it was. Paired devices are kept. Only at this computer, so a lost or stolen device cannot delete the account. The CLI is `flockdeck remote delete-account` |
| `settings.get` | Owner | |
| `settings.set` | Owner | `debug.jsDebug` is empty, or a whole path of at most 1024 bytes without control characters |
| `settings.setModel` | Owner | |
| `settings.setProvider` | Owner | The provider a project's sessions start on when neither the session nor its role names one; empty is Anthropic |
| `state.notices` | Owner | The state files the host could not read and moved aside, each with where it is kept and what was lost, until dismissed |
| `state.dismiss` | Owner | Marks a file from `state.notices` seen |
| `state.reveal` | Owner | Shows a file from `state.notices` in the file manager; only from this computer |
| `templates.list` | Owner | The person's live templates, kept on the host in templates.json, never read from a repository. The `templates.changed` event carries nothing, so Watch connections learn nothing of them |
| `templates.set` | Owner | Replaces them: at most 200, each an abbreviation of at most 30 letters, digits or `_`, for Go, TypeScript, Python or every language, and a body of at most 4096 bytes of plain text |
| `keys.list` | Owner | |
| `keys.set` | Owner | |
| `keys.remove` | Owner | |
| `providers.list` | Owner | The built-in Anthropic provider first, then the user's, and the presets to add one from. A provider's token is never sent: `hasToken` says whether one is kept. From minor 22 a preset may have `unavailable`, why its kind cannot run on the machine, such as mlx-asm other than on a Mac; it is listed all the same |
| `providers.set` | Owner | Adds a provider, or changes the one with the id given. An empty token keeps the one kept, unless `clearToken`. Each change, here and in `providers.remove`, sends the new list as `providers.changed` to Owner connections, so every window shows the same one. From minor 22, kind `mlxasm` is an mlx-asm the user built, with `program` (the program in its checkout; empty finds `mlx-asm` on PATH), `modelPath`, and optionally `draftPath` and `draftCount` (1 to 7), `q4`, `contextLength`, `idleTimeout` and `port`. Paths are absolute, on the machine; the host never downloads the program or a model. Refused other than on a Mac, where mlx-asm serves |
| `providers.remove` | Owner | Sessions running on it keep running. Refused while a project or role names it, with their names |
| `providers.test` | Owner | Makes the provider's server ready as a session start would, and lets it go: an error says why a session on it would be refused |
| `providers.models` | Owner | The model ids the provider's server lists, read by the host |
| `providers.status` | Owner | Where the server Flockdeck runs for an Ollama provider, or from minor 22 an mlx-asm provider, is: stopped, starting, downloading (with bytes done of total), loading, ready (with the GPU memory the model uses) or refused (with the reason), and a warning when the Ollama app has a model loaded too. Another provider has no state |
| `providers.pull` | Owner | Starts downloading an Ollama provider's model and returns; `provider.status` events, which go to Owner connections only, follow the download. Only the Download button calls it |
| `providers.cancelPull` | Owner | From minor 15. Ends the download `providers.pull` started; its status then says it is paused, with `model_missing`, and Ollama keeps what came down, so a download again goes on from there. With no download under way, `conflict` |
| `claude.status` | Owner | |
| `host.status` | Owner | |
| `host.updateStatus` | Owner | |
| `host.checkUpdate` | Owner | |
| `host.install` | Owner | |
| `host.restart` | Owner | |
| `host.quit` | Owner | Only from the host's own computer. The sessions running then start again the next time the host starts |
| `host.autostart` | Owner | Whether the host starts in the background when the user signs in to its computer |
| `host.setAutostart` | Owner | Turning it on works only from the host's own computer; turning it off works from any owner |
| `host.logs` | Owner | |
| `host.logsDownload` | Owner | |
| `host.doctor` | Owner | Checks the host's computer, as `flockdeck doctor` does: Claude Code, git, the host, start at sign-in, the relay, language servers, disk space, updates and each project's folder. The report holds no secret, token or account email |
| `app.whatsNew` | Watch | The release the host runs, as `1.0.14`, and its notes as Markdown, built into the host from `docs/releases`. Both are empty for a development build |

## 5. Pairing

### 5.1 The link

A link is made by `flockdeck remote pair`, or by an Owner device with `devices.startPairing` (6.4). The host creates:

- `secret`: 16 random bytes. Known to the host and whoever has the link.
- `rendezvous`: 16 random bytes, independent of `secret`. The relay uses it to join the two ends.

The link also carries the host's fingerprint (section 3).

```
https://<client origin>/pair#1.<rendezvous>.<secret>.<fingerprint>
```

All three are base64url without padding. They are in the fragment, which a browser does not send to the server. The client removes the fragment from the address bar and history as soon as it has read it. The same text is shown as a QR code. The host registers the rendezvous with the relay (8.3) before giving out the link.

The link works once and for 10 minutes. The host enforces both itself and does not rely on the relay. Making a new link cancels the previous one and removes every older pending device, closing its connection.

A Watch device can read terminal output, including replayed scrollback, so neither the link nor its QR code may be written to a terminal the host runs. `remote pair` refuses inside one: the host marks the environment of every terminal it starts, and also refuses a local API caller that descends from one of those terminals. Use a shell outside the IDE (SSH or the console). `remote join-code` is refused there in the same way, since a join code puts a desktop on the account. `devices.startPairing` returns the link, with its QR code as rows of squares (`qr`, `1` for dark, no quiet zone), only in its reply to the Owner connection that asked: not in events, lists, logs or the audit file. None of this covers a link the user copies into a file or terminal, or an outside session (SSH, tmux) viewed from inside an IDE terminal.

### 5.2 Steps

1. The device reads the link and generates its identity ("Creating keys..."). Anything already stored for this fingerprint is kept until the new pairing is verified.
2. It connects to the relay with the rendezvous and starts TLS with `flockdeck-pair/1`.
3. The host accepts any ML-DSA-87 device certificate on this ALPN, and only while a link is open. Rules 1 to 5 of 4.2 apply. The device cannot check the host key yet.
4. Binding (4.4), both messages carrying the Ed25519 public key.
5. The device computes the fingerprint from the host's certificate key and Ed25519 key and compares it with the one in the link. If they differ it stops: "This is not the machine you paired with". The secret has not been sent.
6. The device sends `{"pair":{"secret":"…","name":"…","passkey":{"id":"…","publicKey":"…"}}}`. `passkey` is a WebAuthn credential for the client origin and relying party id (section 1), made with user verification required. A client enrols one at pairing whenever the browser can, because a passkey cannot be added later (6.4). The field may be absent; a device paired without one cannot grant.
7. The host compares the secret in constant time. Under one lock, from that check until the device is saved, it checks that the link is open and unexpired, stores the device and marks the link used, so two connections with the right secret cannot both succeed. A pairing that fails before the device is saved leaves the link open and its notices as they were. It stores the device as unverified with its public keys, passkey, `addedAt` and `expiresAt`, registers a relay route (8.4), and replies `{"pending":{"routeId":"…","routeToken":"…","machine":"build-01","expiresAt":"…"}}`. The device sanitises `machine` as in 5.4 before it shows, stores or compares it. A wrong secret closes the connection, and five wrong secrets cancel the link.
8. The device computes the safety code (5.3) from its own keys and the host keys it has just checked, never from a value the host sends, and shows it with "It matches" and "It does not match". Neither button is the default and Enter does not choose one.
9. The owner compares the code and answers, at the shell (5.4) or on an Owner device (6.4).
10. The host sends `{"verified":{"role":"watch"}}` or `{"refused":{}}` on the pairing connection and closes it. If that connection has dropped, the device learns the same by connecting on `flockdeck/1`.
11. The device uses the connection for work only when the user has chosen "It matches" and the host has verified it. It then connects on `flockdeck/1`.

"It does not match" sends `{"abort":"mismatch"}` if it can, and the device deletes the new keys. The host removes the pending device and logs a refusal.

The owner may already have answered yes when the user chooses "It does not match". The host has then verified a device, and the pairing connection may be closed, so the abort does not remove it. Whenever the device has received `verified`, or cannot tell whether the host did, it deletes its keys and shows the "Mismatch after yes" text (5.6), which tells the user to revoke the device on the host.

`flockdeck-pair/1` never carries API frames.

An unverified device is removed at `expiresAt`, the end of its link's 10 minutes, also after a host restart. Its pairing connection is closed then and its route removed. At most one device is pending.

### 5.3 Safety code

```
d = SHA-384( lp("flockdeck-ide/1 safety code")
          || lp(host mldsaPublic)   || lp(host ed25519Public)
          || lp(device mldsaPublic) || lp(device ed25519Public) )
group i (i = 0..7) = (bytes d[5i .. 5i+4] read as a big-endian integer) mod 100000, five digits with leading zeros
```

The 40 digits are shown as 8 groups of 5: two rows of four on desktop and in the shell, four rows of two on phones. The code stays visible later in the device list so it can be compared again. It is not a secret.

### 5.4 Verify

```
$ flockdeck remote verify
"Work laptop", paired 14:02:11 (3 minutes ago)
Safety code
  48213 90775 11620 53348
  07791 26504 61937 42085
Does the device show the same code? [y/N]
```

The default is no. Anything but `y` refuses the device, removes it and writes an audit line.

- The command shows when the device paired.
- It never guesses. With a name that matches no pending device, or with more than one candidate, it lists what there is and stops.
- Approval is for the keys shown. The command sends back the identity fingerprint of the device whose code it printed, and the host verifies only if the pending device still has that fingerprint. If the device was replaced while the question was on screen, verify fails.
- `verify` refuses to run when its input is not a terminal, and takes no flag that answers for the user.
- `pair`, `verify` and `role` refuse to run when `CLAUDECODE` or `CLAUDE_CODE_ENTRYPOINT` is set (6.5).

A verified device starts as Watch. `flockdeck remote role "Work laptop" owner` raises it, or an Owner device does (6.4).

The device name is chosen by the other side, so it is hostile input. The host removes control, format and bidirectional characters and trims it to 64 characters before it is stored, printed or logged, and gives a duplicate a numbered suffix. The machine name the host sends is hostile input to a client in the same way: the client removes the same characters and applies the same limit.

### 5.5 Stored pins

A client keeps one pin per host fingerprint. Opening a link never replaces or deletes a stored pin; only "Forget this machine" does. If the machine name received in step 7 equals the name of a stored machine with a different fingerprint, the client keeps both and shows, before "It matches" can be chosen, the "Same name, new identity" text below.

### 5.6 Copy

| Screen | Text |
|---|---|
| b-link title | "Pair with build-01", with the field "Name this device" |
| b-link code | "Check this matches build-01." |
| b-link buttons | "It matches", "It does not match" |
| b-link waiting | "Waiting to be verified on build-01", then "Run flockdeck remote verify there." |
| b-link failed | "Pairing failed", then "This link no longer works. Check that Flockdeck is running on your desktop, then make a new link there with Pair a device or flockdeck remote pair." A relay that cannot be reached, a limit and a lapsed account each say so instead, as does a desktop that refuses the device or a pairing that expires. |
| Mismatch after yes | "Revoke this device on build-01", then "build-01 accepted this device before you said the codes did not match. On build-01, run flockdeck remote revoke and choose Work laptop." |
| Same name, new identity | "You already have a machine called build-01 with a different identity. This is a different machine, or someone pretending to be yours." |
| Changed host key | "This is not the machine you paired with", then "Nothing was sent." While pairing, it adds "Make a new link on your desktop with Pair a device or flockdeck remote pair, and open that one." While connected: "The identity key of build-01 changed. Nothing was sent." |
| h-pair | "Open this on your phone or laptop. It works once and expires in 10 minutes.", the link, then "Then run: flockdeck remote verify" |
| h-verify | "Does the device show the same code? [y/N]", then "Work laptop verified" and "It can watch. To let it act: flockdeck remote role "Work laptop" owner" |

The link in the mockup (`/pair#8K2M-QH7D`) is a sample and is too short to carry a secret and a SHA-384 fingerprint. The real link is the one in 5.1.

### 5.7 Pairing by email

A device can also pair through the relay account's verified email address, with no link from the host. The setting "Allow pairing by email" is on by default. `flockdeck remote email-pairing on|off`, and the switch in Settings > Devices, change it. It is turned on only at the computer (the shell or a local connection), and off there or from an Owner device with `devices.setEmailPairing`. It is kept in `devices.json`, and the host tells the relay on each control connection and after each change (8.2).

1. The device makes a 32-byte binding secret, keeps it, and asks the relay for a link for the account's address (8.3). The relay mails `<client origin>/pair/email#<link code>` to an address that has an account, and answers the same for every address.
2. Opened on that device, the page sends the link code with the binding secret. The relay answers with the account's connected hosts that have the setting on.
3. For each host, the device makes a new identity (section 3) and asks the relay for a tunnel, stating its identity's fingerprint. The relay sends the host `open` with `emailPair` and that fingerprint (8.2).
4. The host takes only `flockdeck-pair/1` on that tunnel, and only from a certificate and Ed25519 key whose fingerprint is the stated one, refused otherwise with the reason `stated_key`. The device takes the host's keys from the handshake; there is no link fingerprint to check them against.
5. The device sends `{"pair":{"name":"…","passkey":{…}}}`, with no secret. With the setting on, the host stores the device verified, as Watch, with `addedBy` and `verifiedBy` `email`, records a notice of kind `email` and an audit line, registers its route, and replies `pending` with the route and then `verified` (5.2 steps 7 and 10). With the setting off it closes the connection and stores nothing. With a full device list it replies `{"refused":{"reason":"full"}}` and closes, and the device says "This desktop has the most devices it can pair. Remove one in Settings > Devices on the desktop, then ask for a new link."
6. The device pins the host's keys, marked unconfirmed, shows the safety code (5.3) and says "A device paired by email joins as Watch. To confirm it, compare the safety code shown here with the one in Settings > Devices on the machine. To give it full control, make it an Owner at the machine." The host lists the device as added by email, with the same code.
7. The host tells the owner at once: the notice shows in every client with Remove, which revokes the device (6.3); the desktop app shows a system notification, "A device was added by email"; and every Owner device with push notifications on gets a push, whatever its switches say. The system notification and the push name no device, as the name is the pairing side's choice and either can show on a locked screen. A tap on the push opens the device list on the phone.

A device that already has a pin for a host first sends `{"listed":"<fingerprint>"}`, the fingerprint of the key it pinned there. The host answers `{"listed":true}` and closes while a device with that key is listed, and the device keeps its pin. On `{"listed":false}` the pin is dead (the device was revoked), so the device goes on to step 5 and its new pin replaces the old one. A host that does not know the question closes the connection, and the device keeps its pin. The answer tells the device nothing it would not see once paired as Watch. The binding secret is kept, sealed, beside the device's keys (section 3), so the link opens in any tab of the browser that asked for it. Asking again keeps it, so every link still in flight opens on that device.

What this rests on. A link pairing carries the host's fingerprint from the host, so the device checks whom it reached, and the owner's comparison of codes is what admits the device. Pairing by email has neither: the relay states the device's key to the host, and the device takes the host's key from a connection the relay joins. So with the setting on, anyone who can open a link mailed to the account's address, or a relay that did not follow this protocol, can add a Watch device to each of the account's hosts without anything being done at the host, and such a relay could stand between a device and the host it pairs with. Pairing by email is meant to be the easy way in, so this is accepted, on two conditions: the owner is told at once, at the desktop and on their Owner devices, and can remove the device from the notice (step 7); and until the codes are compared, the host lists the device as added by email and the device lists the host as unconfirmed. Comparing the safety code on the device with the one the host lists for it gives the same assurance as a link pairing. At the host, `devices.confirm` from the desktop window records that, with the `fingerprint` listed with the code compared, and leaves the role as it is. It is refused from a device, as raising to Owner is, so that a device cannot vouch for another. On the device, "The codes match" marks the host confirmed in its own list. A host with the setting off takes no device this way, and the rest of this specification applies unchanged to a device paired by email once it is paired: it connects on `flockdeck/1` with its pinned keys, and is revoked, renamed or listed as any other.

Raising it to Owner is where its code is compared. The device list marks it `needsCode` until then. Only the computer raises it (the shell or a local connection), and `devices.setRole` (or the control request) must carry the `fingerprint` listed with the safety code compared, which must be the device's; otherwise it is refused, and an Owner device's grant challenge for it is refused before any passkey is asked for. `flockdeck remote role <device> owner` shows the code and asks "Does the device show the same code?", and, as `verify` does, needs an interactive terminal to ask it. Once raised, the host keeps `codeCheckedAt`, and the device is lowered and raised again as any other.

Turning the setting on is refused, and audited as `refused` with the outcome `ide_terminal`, for a command whose process is unknown or runs in one of the IDE's terminals, as `remote pair` is (6.5). So is `remote enable` with `--relay`, `--client-origin` or a join code, audited against `enable`: the relay named, or the account the code is for, could then add Watch devices by email. A plain `enable` is not refused there. Refused attempts from devices are audited too (`local_only`, `not_owner`). The audit line for a device paired by email names its key by the first 8 bytes of its fingerprint, in hex. A host with the setting off rejects a stated tunnel itself, whatever the relay last heard; and if the setting cannot be sent on the control connection, the host closes it and sends the setting again on the next one.

## 6. Device list, roles and revocation

### 6.1 The list

The host's device list is the only authority. The relay cannot add a device, except as a Watch device by email pairing on a host that has it on (5.7): a route (8.4) lets bytes reach the host and nothing more.

Each entry in `devices.json` holds: id, name, role, both public keys, the passkey if any, `addedAt`, `expiresAt` (while pending), `verifiedAt`, `firstSeen` (first time it reached `ready`), `lastSeen`, `roleRaisedAt`, `addedBy` and `verifiedBy` (`shell` or a device id), the relay route id and the SHA-384 of the route token, and the push subscription if the device has one (8.8). The token itself is not kept: `PUT /host/routes` (8.4) needs only the hash. The file also holds the notices (6.5).

The running host is the only writer. It reads the file once at start, keeps the list in memory and writes it atomically after each change. An edit made by anything else while it runs is ignored and overwritten, so removing a line by hand revokes nothing. The `remote` commands make their changes through the host's local API, with the token in `host.json`. With no host running, a command takes `host.lock` for the whole of its read and write. `remote pair` needs a running host. If the list cannot be read or parsed, the host refuses every remote device and does not overwrite it.

### 6.2 Admission

The host looks the device up by its ML-DSA key in `VerifyConnection`, only to refuse (4.2). After the handshake and the Ed25519 binding against the same entry, it takes the lock that revoke takes, reads the entry again (present, verified, role) and in the same hold adds the connection to the live set and updates `firstSeen` and `lastSeen`. A revoke that lands between the steps must not leave a connection open.

### 6.3 Revoke, role change, disable

`flockdeck remote revoke <device>`, or `devices.revoke` from an Owner. The target goes first, so that it cannot act, or add or raise another device, while the rest is worked out.

In one hold of the lock that admission (6.2), grants (6.4) and verify take:

1. Reads the caller's role again, for a call from a device.
2. Removes the target from the list and closes its live and pending connections. Requests not yet started are dropped. Its unused grant nonces are cancelled.
3. If the target was an Owner, cancels any open pairing link and removes any pending device, whoever made the link, closing its connection.
4. Works out the cascade from the removed entry: every device it added or verified, directly or through others. These are listed, removed and disconnected in the same way, and steps 2 and 3 apply to each.
5. Writes the list.

Then:

6. Lists every other device added, verified or raised in role since the revoked one's `firstSeen`, whoever did it, and offers to remove each. An Owner device has a shell, and what it does there is recorded as `shell`, so `addedBy` alone would miss it. Each one chosen is removed as above. When a device paired by email is revoked while pairing by email is on, the dialog says it can pair again that way as Watch, and offers to turn pairing by email off.
7. Removes the relay routes (8.4) and any stored push subscription of every removed device.
8. Writes one audit line per device.

The removal and disconnection do not depend on the relay. With the relay unreachable the revoke still takes effect, and the routes are removed on the next connect. If the list cannot be written, the devices stay refused and disconnected in the running host, and the command fails with an error that says the revoked devices would be admitted again after a restart until it is saved. The host tries again every 5 seconds, says through the disk notice when the disk is full or read-only, and makes a last try as it stops, so the revoke lasts once any of these saves works. The same holds for every change to the list.

Revoking does not end sessions or processes the device started, and does not undo what it did; the command says so. A revoked Owner may also have left other ways in, such as an SSH key, a scheduled job or a changed program, which the device list does not show.

A role change writes the list and closes that device's connections, so the next connection carries the new role. Demoting an Owner also cancels any open pairing link it made and removes any pending device from such a link, closing its connection.

`remote disable` closes every remote connection and removes all routes. The device list is kept.

The host's identity does not rotate in version 1. Replacing it means deleting `identity/`, after which every device must pair again.

### 6.4 Grants from an Owner device

An Owner device may call these over the tunnel:

| Method | Does |
|---|---|
| `devices.startPairing` | Makes a link (5.1) |
| `devices.verify` | Verifies or refuses the pending device, naming its fingerprint as in 5.4 |
| `devices.setRole` | Changes a role |
| `devices.confirm` | Confirms a device paired by email, at the computer, naming the fingerprint of the code compared (5.7) |

Making a link, verifying and raising a role need a fresh re-confirmation each time. Refusing, lowering a role and revoking do not. Lowering an Owner's role cancels its open link and pending device (6.3).

| Method | Params | Needs proof |
|---|---|---|
| `devices.keys` | `id` | No. Returns the device's `mldsa` and `ed25519` public keys, from which the client computes the 40 digits and the fingerprint |
| `devices.grantChallenge` | `method`, `id` (target, empty for a link), `role` (empty for a link, `watch` for verify) | No. Returns `nonce` and `passkeyId` |
| `devices.startPairing` | `grant` | Yes |
| `devices.verify` | `fingerprint`, `yes`, `grant` | When `yes` |
| `devices.setRole` | `id`, `role`, `grant` | When `role` is `owner` |

`grant` is `{nonce, authenticatorData, clientDataJSON, signature, mldsaSignature, ed25519Signature}`, all base64url without padding. The ML-DSA-87 signature is made with an empty context string and the Ed25519 signature is plain Ed25519, both over the grant message; its leading label keeps them apart from other signatures. One device holds at most 8 unused nonces.

Before it verifies a device, an Owner client shows the pending device's 40 digits (5.3), computed from the keys the host reports, with a box "The codes match" that starts unticked. The passkey prompt cannot be started until it is ticked. The prompt is drawn by the browser or operating system and does not show what is being granted: method, target and role are shown only by the client page, so hostile client code can ask for one grant while showing another (section 2, "Delivered code").

1. The device asks for a challenge, naming the method, target and role. The host returns a 32-byte nonce bound to that connection and request, valid once and for 2 minutes.
2. Both ends form:
   ```
   grant = lp("flockdeck-ide/1 grant")
        || lp(host fingerprint) || lp(granting device fingerprint)
        || lp(method) || lp(target fingerprint, empty for a link)
        || lp(role, empty for a link) || lp(nonce)
   ```
3. The device obtains a WebAuthn assertion from its enrolled passkey, with `userVerification` `required` and challenge `SHA-384(grant)`. This makes the person unlock again (biometric or PIN).
4. The device signs `grant` with both identity keys and sends the method with the nonce, the assertion and both signatures.
5. The host verifies the type (`webauthn.get`), challenge, origin, relying party hash, user present and user verified flags and the passkey signature (ES256), then both identity signatures. It then takes the revoke lock, reads the caller's role again and applies the grant in the same hold, so a revoke or role change lands wholly before or wholly after it. Any failure refuses the call, uses up the nonce and writes an audit line.

A passkey is enrolled only at pairing (5.2 step 6). A connected device cannot add or replace one. The passkey signature is classical; it shows that a person was there, and the identity signatures and the channel carry the post-quantum protection. A local connection (loopback with the host token) needs no re-confirmation.

### 6.5 Notices and speed bumps

The host records a notice for each new pending device, each verified device, each device paired by email and each role raise: what, which device, when, and who did it (`shell` or a device). Every client, Watch included, shows it until the user of that client dismisses it there; a dismissal on one device does not hide it from another or from the shell. At each start the host prints the notices not yet acknowledged at the shell (`flockdeck remote notices --seen` acknowledges them).

Two further measures concern Claude on the host:

- The `--settings` file Flockdeck generates for each Claude session carries `permissions.deny` rules for `flockdeck remote *` (Bash and PowerShell).
- `pair`, `verify`, `role`, `remove`, `delete-account`, `join-code`, `email-pairing on`, `notices --seen`, and `enable` with `--relay`, `--client-origin` or a join code refuse to run when the Claude environment markers are set.

These, the re-confirmation, the terminal-only check in 5.4 and the pairing refusal in 5.1 are speed bumps against accidents and casual misuse. They are not a boundary. A process of the host's user can unset a variable, call the program by another path, make a terminal, read `host.json` and call the local API, or edit state files while the host is stopped. An Owner device has a shell and can do the same, with no passkey prompt. What is left against a bad Owner is the notice, the audit log and revoke, and a process of the same user can tamper with the first two.

Permission cards rest on Claude's hook events, and the host cannot tell who posted one. Each Claude session carries the hook token in its environment, which Claude, the programs it runs and other processes of the host's user can read. Any of them can post fake events to the local receiver: put a made-up request on a card, or report that a tool ran when it did not, which shows as "Confirmed". A card is only as honest as the processes on the host. The host holds at most 8 open requests per session and 32 in all; a request over either limit gets no card and is answered in the terminal. This stops one session from taking every card, but not a process that posts to several.

### 6.6 State directory

The files API and every other method that returns file names or contents (search, watch, download, git status and diff) must refuse the state directory and everything in it, for every role and for local connections too. A project rooted at the home directory would otherwise contain `identity/`, `host.json` and `devices.json`. The check is on the resolved file, so symlinks, junctions, short names and letter case do not get round it, and search and git output skip the directory. Terminals are not covered: an Owner's shell can read it.

A Watch device reads nothing inside a `.git` folder or file through the files and vcs methods, however it is reached. Its terminals' output is not covered.

## 7. Audit

Pair, verify, role change, revoke, every successful connect, every grant call and every refusal write one line (`audit.jsonl`). A connect is written only after admission (6.2). A refusal's cause is a reason code from a fixed list in the host, never an error string or other text from the peer or the relay. No secrets, route tokens, keys or terminal text. Repeated refusals from one cause, and repeated connects by one device, are counted into one line per minute, so that someone hammering the host cannot rotate older entries out of the file.

## 8. Relay API

This is the interface the host and client rely on. How the relay is built is outside this document.

### 8.1 General

- HTTPS and WSS with ordinary web certificates. This outer TLS is not part of the end-to-end protection.
- Base path `/api/ide/v1/`. Request and response bodies are JSON. Secrets go in headers or the first WebSocket message, never in a path or query string, so they do not reach access logs.
- Errors are `{"error":{"code":"…","message":"…"}}` with status 400, 401, 403, 404, 409 or 429. A 429 has `Retry-After`.
- The client origin is not the relay's origin. WebSocket upgrades from a browser must have an `Origin` equal to the client origin, which the relay is configured with.
- The relay stores hashes of credentials and tokens, never the values.

### 8.2 Host connection

The host authenticates with the host credential it got when it registered with the relay (`Authorization: Bearer`). Registration and accounts are outside this document.

`GET /host/control` (WebSocket). Text messages, JSON.

| From | Message | Meaning |
|---|---|---|
| relay | `{"type":"open","tunnel":"<id>","routeId":"…"}` | A device wants a connection |
| relay | `{"type":"open","tunnel":"<id>","pair":true}` | Someone used the open rendezvous |
| relay | `{"type":"open","tunnel":"<id>","emailPair":{"fingerprint":"…"}}` | A device pairing by email, with its identity's fingerprint (5.7) |
| relay | `{"type":"closed","tunnel":"<id>"}` | Gone before the host answered |
| host | `{"type":"reject","tunnel":"<id>"}` | The host will not take it |
| host | `{"type":"emailPairing","on":true}` | Whether it takes devices paired by email; sent on each connection and after each change, by a host that can take them |

For each `open`, the host dials `GET /host/tunnels/<tunnel>` (WebSocket) within 10 seconds. The relay joins it to the waiting device socket. A tunnel id is single use and valid only for that host.

A second control connection for a host replaces the first, which is closed with 4002. Close code 4001 means the credential is no longer accepted: stop retrying. For other closes the host reconnects with exponential backoff from 1 second to 60 seconds, with jitter. A relay that is restarting closes the control connection with 1001 (going away) and answers new ones with 503 and the code `restarting` until it is back. After either, the host tries every half a second to one and a half seconds, spread at random, for about a minute, then backs off as before. It does this again only after a connection has stayed up for 60 seconds. After a reconnect it sends its full route set (8.4).

What the relay says is advice. `routeId` and `pair` do not decide anything on the host: the TLS ALPN, certificate and secret do. `emailPair` decides which key a tunnel may pair, on a host that takes pairing by email (5.7). The relay never supplies the client origin or the relying party id (section 1).

### 8.3 Pairing rendezvous

| Call | By | Does |
|---|---|---|
| `PUT /host/rendezvous` `{"hash":"<SHA-384 of rendezvous>","ttlSeconds":600}` | host | Opens the one rendezvous of this host, replacing any other. `ttlSeconds` is at most 600 |
| `DELETE /host/rendezvous` | host | Closes it |
| `GET /pair` (WebSocket) | device | First message, text: `{"rendezvous":"…"}` |

The relay consumes a rendezvous on its first use. If the host is connected it sends `open` with `pair`, and the device socket gets `{"type":"ready"}` once the host has dialled. Unknown, used and expired are the same answer (close 4004).

The relay keeps the rendezvous in memory only. While a link is open, the host opens its rendezvous again on each control connection, with `ttlSeconds` set to what is left of the link's time, so a link given out before a relay restart still works after it.

Pairing by email (5.7) uses two more device sockets. Each takes one text message.

| Call | First message | Answer |
|---|---|---|
| `GET /email-pair` | `{"request":{"email":"…","bind":"<32 bytes>"}}` | `{"type":"sent","expiresAt":"…"}` for every address, then a close. The link lasts 10 minutes |
| `GET /email-pair` | `{"open":{"link":"…","bind":"<32 bytes>"}}` | `{"type":"desktops","session":"…","desktops":[{"id":"…","name":"…"}],"expiresAt":"…"}`. A link that is unknown, used, expired or sent with another `bind` is closed with 4004; three opens with another `bind` end it |
| `GET /email-pair/connect` | `{"session":"…","host":"<id>","fingerprint":"<SHA-384>"}` | As `/connect`: `{"type":"ready"}` once the host has dialled, then tunnel bytes. Each host once per session |

A relay that sends no mail closes `/email-pair` with 4010. The mail goes only to an address that has an account, and only after the answer. Requests count against the relay's limits on verification emails, for the client and for the address.

### 8.4 Routes and device connection

A route is the relay's permission for one device to reach one host. The host creates `routeId` and a 32-byte random `routeToken`, and gives both to the device inside the end-to-end channel.

| Call | By | Does |
|---|---|---|
| `PUT /host/routes` `{"routes":[{"routeId":"…","hash":"<SHA-384 of token>"}]}` | host | Replaces the host's whole route set. Streams on a route no longer listed are closed at once |
| `GET /connect` (WebSocket) | device | First message, text: `{"routeId":"…","token":"…"}` |

Answers on the device socket: `{"type":"ready"}`, or close 4001 (route not accepted), 4003 (the account's trial or subscription has ended), 4004 (host not connected), 4008 (limit reached). A client that does not know 4003 treats it as 4004.

A route token only opens a tunnel. Someone holding it without the device's identity keys gets as far as a TLS handshake the host refuses.

### 8.5 Tunnel bytes

After `ready`, binary messages in each direction are one byte stream. Message boundaries carry no meaning. A message is at most 64 KiB. The relay copies bytes and does not parse them. When either socket closes it closes the other. It bounds what it buffers for a slow reader and closes that tunnel past the bound.

### 8.6 Limits the relay applies

The relay limits, per source address (and per IPv6 network) and per host: rendezvous and connect attempts, control connections, open tunnels, tunnels waiting for the host to dial, buffered bytes, idle time before the first message, and registration. Values are relay configuration. Clients and hosts treat 429 and 4008 as "wait and retry".

### 8.7 The browser client's hosting

The client is static files on its own hosting, with its own credentials and deployment, and is not served by the relay, so that the relay cannot change the code a browser runs. Its origin is used for nothing else, makes no third-party requests, serves `.wasm` as `application/wasm`, and sends at least:

```
Content-Security-Policy: default-src 'none'; script-src 'self' 'wasm-unsafe-eval';
  connect-src 'self' wss://<relay host>;
  worker-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data: blob:; manifest-src 'self';
  frame-ancestors 'none'; base-uri 'none'; form-action 'none'
Referrer-Policy: no-referrer
X-Content-Type-Options: nosniff
Strict-Transport-Security: max-age=31536000
Cache-Control: no-cache
```

The client keeps nothing in a cache without revalidation, so the next load fetches whatever the web host then serves. The one exception is a file the build names by its content (`/assets/name-<hash>.ext`), sent with `Cache-Control: public, max-age=31536000, immutable`: its name never stands for other bytes, and the page, which is revalidated, names the ones a load runs. That helps replace a bad build but does not undo it: a page already open keeps running, and code that has run may have used or copied keys.

Push notifications need a service worker, which is delivered code that outlives a page load. It stays registered after every page of the origin is closed, the browser runs it when a push arrives, and a new version served by the web host replaces it without the user opening the client. A hostile web host could therefore leave code in the browser that keeps running there after the user has stopped using the client, and a worker with a fetch handler could go on answering the origin's requests from its own cache after the host was repaired.

The worker delivered here (`sw.js`) is limited to this:

- Handlers for `install`, `push`, `notificationclick` and `pushsubscriptionchange`. No fetch handler, no cache, no storage and no imported script. A test reads the file for this.
- Each machine registers it at a scope of its own, `/push/<machine id>/`, with a subscription of its own. The machine id is the one the browser's vault keeps (the host key's fingerprint); the worker reads it from its scope, so a push needs to carry nothing to say which machine sent it.
- `push` shows the title "Flockdeck" and the body "Something needs you", and reads nothing the push carries.
- `notificationclick` posts the fixed message `flockdeck-push-tap:<machine id>` to an open window and focuses it, or opens `/?from=push&machine=<machine id>`. The page opens that machine, and shows its one session waiting, or its session list. A window shows a machine's notifications as read, and closes them, once nothing on that machine waits and the page is in view.
- `pushsubscriptionchange` subscribes again with the same key and tells an open page, which hands the host the new endpoint. A page also does that each time it connects, and subscribes again if the host dropped the device while the user still had push on.
- It is registered only when the user switches on "Push to this device", with `updateViaCache: 'none'`, and that machine's registration is unregistered when push is switched off for it or the machine is forgotten.

These rules describe the shipped `sw.js`, not what a changed web host could serve (section 2, "Delivered code"). Revoking a device deletes its push subscription (6.3) but cannot unregister the worker in that browser, which is then never pushed to.

Nothing may add `unsafe-inline` or `unsafe-eval` to `script-src`. `style-src` allows inline styles because the editor and terminal libraries set them at run time.

### 8.8 Push notifications

| Call | By | Does |
|---|---|---|
| `GET /host/push` | host | `{"vapidPublicKey":"..."}`, or 404 `no_push` from a relay without VAPID keys |
| `POST /host/push` `{"endpoint":"..."}` | host | Posts one push with an empty body to that endpoint, signed with the relay's VAPID key. Answers `{"gone":true}` when the subscription no longer exists |

The relay posts only to the known push services, counts the calls against the account's notification limit, and stores no subscription. A push has no body, so there is nothing to encrypt and nothing about a project, command or session can be in it.

A session on Anthropic whose turn ends on a limit is `limited`: Claude Code's `StopFailure` hook names the error, and `billing_error` makes it so, as does `rate_limit` for a launch on a subscription or while the status line shows a window at 100%. A launch on an API key, an `ANTHROPIC_AUTH_TOKEN`, a cloud provider or an `apiKeyHelper` has no usage limit to wait out, so its `rate_limit` is a 429 that passes and ends the turn as `finished`. The state comes with `limit.reason` and `limit.resetsAt` when the status line has said when the window resets. Other errors end the turn as `finished`, as before. A window then offers to continue it on another provider (`sessions.moveTo`) or to wait; nothing moves a session on its own. Sending a prompt again clears the state. The limit and `movedFrom` are kept in `sessions.json` with the rest of the session: after a restart a session is still `limited` until its reset time passes, also once the host has started it again.

A `working` session may be stuck: Claude Code's screen froze, or it waits on something that never answers. The host marks it with `stuckSince` when, for five minutes, it wrote nothing to its terminal and sent no hook event, and then, for two more, its process tree used under 2% of one core and started or ended no process. While Claude works its spinner redraws several times a second, through a long think as through a long build, so CPU is what decides. Output, a hook event, a change of state, a new launch or CPU use clears the mark at once. The host never acts on it: a window offers Restart and End. After ten minutes marked the session also has `stuckLong`, and devices that asked to hear of sessions that wait get a waiting notification. The mark is not kept in `sessions.json`.

The host keeps a device's endpoint and what it asked to hear of (waiting, finished, error, helpers, limited) in `devices.json`, so removing the device removes them. A device stores them with `push.subscribe` over the tunnel and removes them with `push.unsubscribe`. `push.set` and `push.test` act on the caller, or on any device for an Owner. They are the only writing methods a Watch device may call. The host sends a device at most one notification of each kind (waiting, finished, error) a minute, and none while remote access is off. One that comes within the minute is sent when the minute is up, a waiting one only if a session still waits then. No waiting notification is sent while a connected window shows that session with its page in view (`push.showing`). While an Owner window has the focus, a notification of anything but an error waits 30 seconds, and is not sent if the session has moved on or come on screen by then. A notification the relay could not take (unreachable, 429 or 5xx) is tried again after 5 seconds, then twice as long each time up to a minute, and dropped 3 minutes after the first try. Only the newest waits for each device, and it counts as sent only once the relay took it. A test is sent at most once in five seconds to a device, and the tests Watch devices ask for at most once a minute between them, so they cannot use up the account's limit.

The endpoint is a capability held by the device, the host and, for the length of a call, the relay. Whoever holds it and has the relay's key can make the browser show the fixed notification, and nothing else.

## 9. Tests this requires

Channel, each refusal with its own test:

- TLS 1.2; another group; each AES suite in the WebAssembly client.
- Empty ALPN, at each end; an unknown ALPN.
- No client certificate; a certificate with a non-ML-DSA-87 key; unknown and revoked keys; a changed host key. An unverified key gets `pending`, is closed and exchanges no API frame.
- A peer presenting a paired certificate without its private key, in both directions: refused, and `lastSeen`, `firstSeen`, the live set and any pin are unchanged.
- Ed25519 signature missing, wrong, made for the other role, or replayed from another connection; a key sent on `flockdeck/1`.
- An API frame before `ready`; a record over the limit; non-zero padding; a flipped byte; a replayed record; a truncated stream.
- Every record sent is a multiple of 1 024.
- Reconnect backoff grows, is capped and resets only as in 4.7; replacement at 55 minutes or 900 MiB; the host closes at one hour or 1 GiB.
- Native against native and native against WebAssembly succeed.
- Fuzzing of the record and frame parsers for a fixed short time.

Pairing and trust:

- Pairing by email (5.7): with the setting off the device is refused and nothing is stored; a fresh host takes one, as Watch; a statement for another key is refused (`stated_key`); a pairing message with a secret is refused; only a local caller turns the setting on, an Owner device may turn it off and a Watch device may do neither; the setting survives a restart and reaches the relay on connect and on change. On the relay: a reused link, an expired link and a link opened with another binding are refused, and an unknown address gets the same answer as a known one and no mail.

- Expired, reused and wrong secret; five wrong secrets; two connections with the right secret at once; fingerprint mismatch (secret not sent).
- A new link removes older pending devices; a pending device times out, also across a restart.
- Verify after the pending device changed fails; verify with several candidates picks none; verify with input that is not a terminal; `pair`, `verify`, `role` with the Claude markers set.
- Revoke racing a connect, a grant, a verify and a pairing by the target; a role change racing a connect and a grant. These run under the race detector. Revoking an Owner cancels the open link and the pending device; cascade over added and verified; the since-`firstSeen` list includes a device added from a shell.
- An outside edit to `devices.json` is ignored; a command with no host takes `host.lock`; unreadable list; `expiresAt` and the route token hash survive a restart.
- Hostile device names; notices on every client and at start; audit of successful connects and its counting.
- `remote pair` inside an IDE terminal prints no link, and a Watch replay never contains one.
- Files, search, watch, download and git methods refuse the state directory, through a symlink or junction and from a project rooted above it, for Owner, Watch and local.
- Generated settings contain the deny rules.
- A Watch device cannot type into or resize a terminal, write files, commit or run any other writing method, or call any `devices` method except `devices.list`.
- A hostile machine name is sanitised by the client; audit causes are reason codes only.

Tunnel:

- No API frame is sent or accepted outside the end-to-end TLS.
- After a host restart it reconnects and sends its full route set; backoff as in 8.2.
- Close 4001 stops retrying; close 4002 from a second control connection is handled as in 8.2.
- A `routeId` or `pair` from the relay decides nothing: a wrong or swapped one admits no one and changes no role.
- The limits in 4.6; an idle connection is closed after 90 seconds (4.3).
- Identity keys that exist but cannot be read are not replaced, and remote access does not start.
- A revoke drops the device's live connection.
- The client origin and relying party id are unchanged by anything the relay sends.

Grants: no re-confirmation; nonce reused, expired, from another connection or for another target; user verified flag unset; wrong origin; either identity signature wrong; a Watch or just-revoked caller; a device with no passkey; a revoke racing the grant; success over a tunnel. The client cannot start the passkey prompt with "The codes match" unticked.

Client: a link does not replace a stored pin; the same-name warning; the Ed25519 key is not extractable; the route token is stored only encrypted; an ALPN refusal deletes nothing; a passkey is enrolled at pairing; "It does not match" after `verified` shows the revoke instruction.

A test vector for the fingerprint, the safety code, the binding message and the grant message is checked by both the native and WebAssembly builds.

Push: the relay is given an endpoint and nothing else; the post it makes is empty; a revoke removes the subscription from `devices.json`; a gone subscription is dropped; the service worker has no fetch handler or cache and shows the fixed text.

Relay and hosting: the end-to-end test inspects the bytes the relay saw and finds no plaintext; each limit in 8.6; a replaced route set closes streams; a wrong `Origin` is refused; the client's response headers are those in 8.7.

## 10. Tested and not tested

Passed on one Windows PC over loopback with Go 1.27.0: TLS 1.3 with `SecP384r1MLKEM1024`, mutual ML-DSA-87 certificates and Ed25519 signatures over the exporter and certificate hashes, in Chrome 157, Edge 158, Playwright's Firefox 155 and Playwright's WebKit 26.6. The module is 9.6 MB raw and 1.9 MB with Brotli. A handshake is about 28 KB.

What has not been tested is listed in [releasing.md](releasing.md#test-status).

## 11. Open question

Constant-time behaviour of ML-DSA and ML-KEM in WebAssembly (section 2).
