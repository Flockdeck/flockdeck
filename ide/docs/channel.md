# Remote channel specification

Version 1, 5 December 2026. This covers remote access to a Flockdeck host: the encrypted channel, pairing, revocation and the relay API the channel runs over. None of it is built. Gate G1 (a separate security review) reads this before `internal/secure`, `internal/trust`, `internal/tunnel` or the relay work starts.

"Must" marks a requirement that a test has to cover. Sizes are in bytes.

## 1. Parts

| Part | What it is | Trusted with |
|---|---|---|
| Host | The `flockdeck` process on the machine being driven | Everything: it runs the shells and holds the device list |
| Device | A browser or native client that has been paired | What its role allows |
| Relay | A server both ends dial out to. It forwards bytes between them | Reaching the host and device, and (for browsers) delivering the client code |
| Shell user | Someone with a shell on the host as the host's user | Pairing, verifying, roles, revoking |

The device is the TLS client and the host is the TLS server. TLS runs end to end between them. The relay holds no channel keys.

The host listens on no network port for this. Remote is off until `flockdeck remote enable`.

## 2. Threat model

### What is protected

- Terminal, file and git traffic between device and host, including against an attacker who records it now and has a quantum computer later.
- The ability to act on the host: type into a shell, write files, commit, push.
- Identity private keys and the pairing secret.

### Attackers and what stops them

| Attacker | Can try | What stops it | What is left |
|---|---|---|---|
| Network observer | Read or alter traffic | TLS to the relay, and TLS 1.3 end to end inside it | Sees that a device or host talks to a relay, when, and how much |
| Recorder with a future quantum computer | Decrypt stored traffic | ML-KEM-1024 together with ECDH P-384 | See "AES-128" below |
| Relay that forwards honestly but is curious | Read traffic | It only has ciphertext | Source addresses, times, byte counts, message sizes and timing (keystroke timing included), which host a device connects to |
| Relay that attacks the channel | Impersonate either end, add a device, replay, drop to weaker algorithms | Both ends pin keys; only the host's list admits devices; fixed version and group; fresh exchange per connection | It can delay, drop and disconnect. It can see the host's public certificate by connecting |
| Relay that serves changed client code | Steal browser keys, read and send anything the browser can | Nothing in this protocol | See "Delivered code" |
| Someone who sees the pairing link | Pair their own device first | The new device stays unverified until a shell user compares safety codes and answers yes | The real user's pairing fails and they must make a new link. A shell user who answers yes without comparing admits the attacker |
| Someone who sends the user a pairing link of their own | Get the user to type into the attacker's machine | Nothing: the device pins whatever host the link names | The client shows the machine name and safety code. The user has to know they made the link |
| Revoked or never-paired device | Connect | Host refuses the key | It can use up connection attempts, which are limited |
| Stolen unlocked device | Act with that device's role | Revoke | Anything done before the revoke. An Owner device can open a shell |
| Script injected into the client origin | Use or copy browser keys | Strict content security policy, no third-party script | If it runs, it can copy the key seeds and act as the device from anywhere until revoked |
| Any process of the host's user, Claude included | Read host keys, edit the device list, run `remote pair` and `remote verify` | Nothing. Accepted for the first version | Such a process can give itself lasting remote access. The audit log records the commands, but the same process can edit the log |
| Anyone on the internet, no pairing | Flood the relay or the host | Limits in sections 4.6 and 8.6 | A determined flood can deny remote access. The local IDE is unaffected |

### Delivered code

Whoever serves the web client can change it, and a changed client can do anything the real one can. In version 1 the relay serves it, so the browser client protects against the network and against a relay that only forwards, and not against a relay operator (or intruder) who changes the code. Required: no third-party script, the content security policy in 8.5, and published reproducible build hashes. Any text that says traffic is sealed must carry both sentences:

> Terminal, file and git traffic is sealed end to end. The relay serves the browser client's code, so a hostile relay could change it.

A native client that carries its own code closes this for the machine it runs on.

### AES-128

Go does not let a program choose TLS 1.3 cipher suites. Two native Go ends with AES hardware negotiate `TLS_AES_128_GCM_SHA256` (spike P2). The decision of 5 December: that suite is allowed when both ends are native programs. Browser connections must use a 256-bit suite. The cost: against a quantum attacker the margin of a native-to-native session rests on AES-128 under Grover's algorithm, which is lower than the rest of the design.

### Not covered

- A compromised host, device operating system or browser.
- Hiding who talks to whom, or traffic shape. There is no padding.
- Availability against the relay.
- Constant-time behaviour in WebAssembly. Go does not promise it there. The G1 reviewer is asked to judge the exposure to timing from other pages or processes on the device.
- Push notifications, which cannot be post-quantum and carry no project, command or session text.
- Independent assurance. The reviews are internal.

## 3. Identities

Each side has two signing key pairs: ML-DSA-87 and Ed25519. Private keys are kept as their 32-byte seeds.

A device makes a new identity for every machine it pairs with.

The certificate is self-signed ML-DSA-87. There is no certificate authority. Names and validity dates in it are not checked; what is pinned is the ML-DSA-87 public key. The Ed25519 public key is not in the certificate.

Encoding used below: `lp(x)` is the length of `x` as 4 bytes big endian, followed by `x`.

```
fingerprint = SHA-384( lp("flockdeck-ide/1 identity") || lp(mldsaPublic) || lp(ed25519Public) )
```

Host keys live in `identity/` under the state directory, readable only by the host's user (mode 0600 in a 0700 directory; an ACL for that user alone on Windows). They are created by `remote enable`. If they exist but cannot be read or parsed, the host must refuse to start remote access and must not replace them.

Browser keys: the two seeds are stored in IndexedDB, encrypted with a non-extractable AES-256-GCM WebCrypto key. This stops the seeds being read from a copy of the storage taken without the browser's key. It does not stop script on the origin, which can ask for decryption. Safari deletes script storage after 7 days unused unless the page is on the home screen, so the client asks iPhone users to install it and re-pairing has to be easy.

## 4. Channel

### 4.1 TLS settings

| Setting | Value |
|---|---|
| Version | Minimum and maximum TLS 1.3 |
| Key agreement | `SecP384r1MLKEM1024` only |
| Host authentication | Certificate with an ML-DSA-87 key |
| Device authentication | Required, certificate with an ML-DSA-87 key |
| ALPN | `flockdeck/1` for a paired device, `flockdeck-pair/1` for pairing |
| Session tickets and resumption | Off on both ends |
| Early data | None |
| Compression | None, at any layer, including WebSocket per-message deflate |
| Server name | The fixed string `flockdeck`. It travels in clear, so it never names the machine |

Go's chain verification is turned off (`InsecureSkipVerify` on the device, `RequireAnyClientCert` on the host) and replaced by checks in `VerifyConnection`. Turning it off without these checks accepts anyone, so the checks and their refusal tests are one change.

### 4.2 Checks after the handshake

Both ends must close the connection unless all of these hold:

1. Version is TLS 1.3.
2. The negotiated group is `SecP384r1MLKEM1024`.
3. The suite is `TLS_CHACHA20_POLY1305_SHA256` or `TLS_AES_256_GCM_SHA384`, or it is `TLS_AES_128_GCM_SHA256` and both ends are native.
4. ALPN is the one this side asked for or serves.
5. The peer sent exactly one certificate and its key is ML-DSA-87. `crypto/tls` does not report the signature scheme; in TLS 1.3 the key type fixes it, so this is the signature check.
6. The peer's key is the pinned one (except where pairing says otherwise in section 5).

Rule 3 on each side: the WebAssembly build never accepts AES-128, whatever the host thinks. The host accepts AES-128 only from a device recorded as native at pairing. A browser therefore does not depend on the host's record.

The device checks the host certificate before it sends its own, so a wrong host learns nothing about the device. In TLS 1.3 the device's handshake finishes before the host has checked the device. The device must not treat the connection as accepted until it has the host's binding and status messages.

### 4.3 Records inside TLS

TLS carries a byte stream, so everything inside it is length prefixed: 4 bytes big endian, then that many bytes. A length of 0 is a keepalive and is otherwise ignored. A length over the limit for the current phase closes the connection before the bytes are read into memory.

| Phase | Limit | Content |
|---|---|---|
| Binding, status and pairing | 4 096 | One JSON object |
| API | 1 048 581 | One protocol frame as defined in `ide/proto` (5-byte header and payload) |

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

Order: the device sends first. The host verifies it, then sends its own. The device verifies that.

On `flockdeck/1` each side verifies with the pinned Ed25519 key and must refuse a message that carries a key. A missing, malformed or wrong signature closes the connection. The ML-DSA check (4.2) and the Ed25519 check must both pass; neither replaces the other.

### 4.5 Status and API

After the binding, on `flockdeck/1`, the host sends one of:

| Message | Meaning |
|---|---|
| `{"status":"ready","role":"owner"\|"watch"}` | API frames may follow in both directions |
| `{"status":"pending"}` | Paired, not yet verified. The host closes |

The host must neither send an API frame nor act on one before it has verified the device binding and sent `ready`. From there the protocol is `ide/proto`, starting with `hello`. The role is attached to the connection by the host from its device list and checked on every method.

### 4.6 Limits before a device is accepted

- 10 seconds from tunnel open to a verified binding, then close.
- At most 8 connections at once that have not reached `ready` or `pending`.
- Pairing connections: at most 2 at once.

### 4.7 Fresh keys

A connection lasts at most one hour or 1 GiB (both directions added). The host enforces this by closing. The device replaces the connection early, at 55 minutes or 900 MiB: it opens a new one, waits for `ready`, stops sending new requests on the old one, waits up to 30 seconds for its outstanding replies, and closes it. Terminals are attached again on the new connection and replayed. A file transfer cut by the change starts again.

### 4.8 Versions and failures

The number in the ALPN is the channel version. A host that gets no ALPN it serves refuses the handshake, and the client shows "Update this page to continue". There is no fallback to an older version, another group or an unencrypted route.

| What the device sees | What it shows |
|---|---|
| Host key or Ed25519 signature does not match the pin | "This is not the machine you paired with". Nothing more is sent and it does not retry on its own |
| ALPN refused | "Update this page to continue" |
| Host closes during or just after the handshake | The machine refused this device |
| Relay says the host is not connected | Machine unreachable, retry with backoff |

A device must never delete its keys because of an error. A relay can cause any of these. Keys go only when the user chooses "Forget this machine".

## 5. Pairing

### 5.1 The link

`flockdeck remote pair` creates:

- `secret`: 16 random bytes. Known to the host and whoever has the link.
- `rendezvous`: 16 random bytes, independent of `secret`. The relay uses it to join the two ends.
- The host's fingerprint (section 3).

```
https://<client origin>/pair#1.<rendezvous>.<secret>.<fingerprint>
```

All three are base64url without padding. They are in the fragment, which a browser does not send to the server. The client removes the fragment from the address bar and history as soon as it has read it. The same text is shown as a QR code. The host registers the rendezvous with the relay (8.3) before printing the link.

The link works once and for 10 minutes. The host enforces both itself and does not rely on the relay. A new `remote pair` cancels the previous link.

### 5.2 Steps

1. The device reads the link and generates its identity ("Creating keys...").
2. It connects to the relay with the rendezvous and starts TLS with `flockdeck-pair/1`.
3. The host accepts any ML-DSA-87 device certificate on this ALPN, and only while a link is open. Rules 1 to 5 of 4.2 apply. The device cannot check the host key yet.
4. Binding (4.4), both messages carrying the Ed25519 public key.
5. The device computes the fingerprint from the host's certificate key and Ed25519 key and compares it with the one in the link. If they differ it stops: "This is not the machine you paired with". The secret has not been sent.
6. The device sends `{"pair":{"secret":"…","name":"…","native":false}}`.
7. The host compares the secret in constant time. If the link is open and the secret is right, it marks the link used, stores the device as unverified with its two public keys, registers a relay route for it (8.4), and replies `{"pending":{"routeId":"…","routeToken":"…","machine":"build-01","expiresAt":"…"}}`. A wrong secret closes the connection, and five wrong secrets cancel the link. The host cannot know the device's kind before this message, so for rule 3 it accepts AES-128 up to here and then closes if the suite is AES-128 and `native` is false.
8. The device computes the safety code (5.3) from its own keys and the host keys it has just checked, never from a value the host sends, and shows it with "It matches" and "It does not match". Neither button is the default and Enter does not choose one.
9. The shell user runs `flockdeck remote verify`, compares the code and answers (5.4).
10. The host sends `{"verified":{"role":"watch"}}` or `{"refused":{}}` on the pairing connection and closes it. If that connection has dropped, the device learns the same by connecting on `flockdeck/1`.
11. The device uses the connection for work only when the user has chosen "It matches" and the host has verified it. It then connects on `flockdeck/1`.

"It does not match" sends `{"abort":"mismatch"}` if it can, and the device deletes the new keys. The host removes the pending device and logs a refusal.

`flockdeck-pair/1` never carries API frames.

An unverified device is removed when the link's 10 minutes end. At most one is pending per link.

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
$ flockdeck remote verify "Work laptop"
Safety code
  48213 90775 11620 53348
  07791 26504 61937 42085
Does the device show the same code? [y/N]
```

The default is no. Anything but `y` refuses the device, removes it and writes an audit line. `verify` must refuse to run when its input is not a terminal, and takes no flag that answers for the user. This stops accidents in scripts; it does not stop a process of the same user (section 2).

A verified device starts as Watch. `flockdeck remote role "Work laptop" owner` raises it. In milestone 1b every pair, verify and role change is a shell command.

The device name is chosen by the other side, so it is hostile input. The host trims it to 64 characters, removes control, format and bidirectional characters before it is stored, printed or logged, and gives a duplicate a numbered suffix.

### 5.5 Copy

| Screen | Text |
|---|---|
| b-link title | "Pair with build-01" and "Name this device" |
| b-link code | "Safety code. Check it matches the one on build-01." |
| b-link buttons | "It matches", "It does not match" |
| b-link waiting | "Waiting to be verified on build-01. Run flockdeck remote verify there." |
| b-link failed | "Pairing failed. The link expired or the machine refused this device. Run flockdeck remote pair on build-01 for a new link." |
| Changed host key | "This is not the machine you paired with. The identity key of build-01 changed. Nothing was sent." |
| h-pair | "Open on your phone or laptop. Works once, 10 minutes." |
| h-verify | "Does the device show the same code? [y/N]", then "Work laptop verified" |

The link in the mockup (`/pair#8K2M-QH7D`) is a sample and is too short to carry a secret and a SHA-384 fingerprint. The real link is the one in 5.1.

## 6. Device list, roles and revocation

The host's device list is the only authority. The relay cannot add a device: a route (8.4) lets bytes reach the host and nothing more.

Each entry holds the fields of `devices.json`: id, name, role, both public keys, `verifiedAt`, `addedBy` (`shell` or a device id), `lastSeen`, plus whether it is native and its relay route id. If the list cannot be read or parsed, the host refuses every remote device.

Connecting: the host looks the device up by its ML-DSA key during `VerifyConnection`, verifies the Ed25519 binding against the same entry, and then, holding the same lock that revoke takes, checks the entry again and adds the connection to the live set. A revoke that lands between the checks must not leave a connection open.

`flockdeck remote revoke <device>`:

1. Works out the set: the device and every device it added, directly or through others. The command lists them and asks.
2. Removes them from the list and writes it to disk atomically.
3. Closes their live and pending connections. Requests not yet started are dropped.
4. Removes their relay routes (8.4).
5. Writes one audit line per device.

Steps 2 and 3 do not depend on the relay. With the relay unreachable the revoke still takes effect, and the routes are removed on the next connect.

Revoking does not end sessions or processes the device started, and does not undo what it did.

A role change writes the list and closes that device's connections, so the next connection carries the new role.

`remote disable` closes every remote connection and removes all routes. The device list is kept. `flockdeck remote revoke` is the way to remove devices.

The host's identity does not rotate in version 1. Replacing it means deleting `identity/`, after which every device must pair again.

Grants from an Owner device (milestone 2) will be sent inside the channel, signed with both of that device's identity keys over a message that names the host, the target device, the role and a fresh host nonce. That message format is specified with task H5 and reviewed at gate G3.

## 7. Audit

Pair, verify, role change, revoke and every refusal write one line (`audit.jsonl`). No secrets, route tokens, keys or terminal text. Repeated refusals from one cause are counted into one line per minute, so that someone hammering the host cannot rotate older entries out of the file.

## 8. Relay API

This is the interface the host and client rely on. How the relay is built is outside this document. Paths are new and share nothing with the older remote feature.

### 8.1 General

- HTTPS and WSS with ordinary web certificates. This outer TLS is not part of the end-to-end protection.
- Base path `/api/ide/v1/`. Request and response bodies are JSON. Secrets go in headers or the first WebSocket message, never in a path or query string, so they do not reach access logs.
- Errors are `{"error":{"code":"…","message":"…"}}` with status 400, 401, 403, 404, 409 or 429. A 429 has `Retry-After`.
- WebSocket upgrades from a browser must have an `Origin` equal to the client origin.
- The relay stores hashes of credentials and tokens, never the values.

### 8.2 Host connection

The host authenticates with the host credential it got when it registered with the relay (`Authorization: Bearer`). Registration and accounts are outside this document.

`GET /host/control` (WebSocket). Text messages, JSON.

| From | Message | Meaning |
|---|---|---|
| relay | `{"type":"open","tunnel":"<id>","routeId":"…"}` | A device wants a connection |
| relay | `{"type":"open","tunnel":"<id>","pair":true}` | Someone used the open rendezvous |
| relay | `{"type":"closed","tunnel":"<id>"}` | Gone before the host answered |
| host | `{"type":"reject","tunnel":"<id>"}` | The host will not take it |

For each `open`, the host dials `GET /host/tunnels/<tunnel>` (WebSocket) within 10 seconds. The relay joins it to the waiting device socket. A tunnel id is single use and valid only for that host.

A second control connection for a host replaces the first, which is closed with 4002. Close code 4001 means the credential is no longer accepted: stop retrying. For other closes the host reconnects with exponential backoff from 1 second to 60 seconds, with jitter. After a reconnect it sends its full route set (8.4).

What the relay says is advice. `routeId` and `pair` do not decide anything on the host: the TLS ALPN, certificate and secret do.

### 8.3 Pairing rendezvous

| Call | By | Does |
|---|---|---|
| `PUT /host/rendezvous` `{"hash":"<SHA-384 of rendezvous>","ttlSeconds":600}` | host | Opens the one rendezvous of this host, replacing any other. `ttlSeconds` is at most 600 |
| `DELETE /host/rendezvous` | host | Closes it |
| `GET /pair` (WebSocket) | device | First message, text: `{"rendezvous":"…"}` |

The relay consumes a rendezvous on its first use. If the host is connected it sends `open` with `pair`, and the device socket gets `{"type":"ready"}` once the host has dialled. Unknown, used and expired are the same answer (close 4004).

### 8.4 Routes and device connection

A route is the relay's permission for one device to reach one host. The host creates `routeId` and a 32-byte random `routeToken`, and gives both to the device inside the end-to-end channel.

| Call | By | Does |
|---|---|---|
| `PUT /host/routes` `{"routes":[{"routeId":"…","hash":"<SHA-384 of token>"}]}` | host | Replaces the host's whole route set. Streams on a route no longer listed are closed at once |
| `GET /connect` (WebSocket) | device | First message, text: `{"routeId":"…","token":"…"}` |

Answers on the device socket: `{"type":"ready"}`, or close 4001 (route not accepted), 4004 (host not connected), 4008 (limit reached).

A route token only opens a tunnel. Someone holding it without the device's identity keys gets as far as a TLS handshake the host refuses.

### 8.5 Tunnel bytes and the client

After `ready`, binary messages in each direction are one byte stream. Message boundaries carry no meaning. A message is at most 64 KiB. The relay copies bytes and does not parse them. When either socket closes it closes the other. It bounds what it buffers for a slow reader and closes that tunnel past the bound.

The relay serves the browser client as static files from an origin used for nothing else, with no third-party requests, with `.wasm` as `application/wasm`, and with at least:

```
Content-Security-Policy: default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self';
  worker-src 'self'; style-src 'self'; font-src 'self'; img-src 'self' data: blob:;
  frame-ancestors 'none'; base-uri 'none'; form-action 'none'
Referrer-Policy: no-referrer
X-Content-Type-Options: nosniff
Strict-Transport-Security: max-age=31536000
```

Nothing may add `unsafe-inline` or `unsafe-eval` to `script-src`. Whether the editor and terminal libraries work under this `style-src` is untested (task R6).

### 8.6 Limits the relay applies

The relay limits, per source address (and per IPv6 network) and per host: rendezvous and connect attempts, control connections, open tunnels, tunnels waiting for the host to dial, buffered bytes, idle time before the first message, and registration. Values are relay configuration. Clients and hosts treat 429 and 4008 as "wait and retry".

## 9. Tests this requires

Channel (task R2), each refusal with its own test:

- TLS 1.2; another group; AES-128 from or to a WebAssembly end, and from a device recorded as a browser.
- No client certificate; a certificate with a non-ML-DSA-87 key; unknown, unverified and revoked keys; a changed host key.
- Ed25519 signature missing, wrong, made for the other role, or replayed from another connection; a key sent on `flockdeck/1`.
- An API frame before `ready`; a record over the limit; a flipped byte; a replayed record; a truncated stream.
- Native against native and native against WebAssembly succeed.
- Fuzzing of the record and frame parsers for a fixed short time.

Pairing and trust (task R4): expired, reused and wrong secret; five wrong secrets; fingerprint mismatch (secret not sent); revoke racing a connect; cascade; unreadable device list; hostile device names; `verify` with input that is not a terminal.

A test vector for the fingerprint, the safety code and the binding message is checked by both the native and WebAssembly builds.

Relay (task R3): the end-to-end test inspects the bytes the relay saw and finds no plaintext; each limit in 8.6; a replaced route set closes streams.

## 10. Known from spike P2, and not

Passed on one Windows PC over loopback with Go 1.27.0: TLS 1.3 with `SecP384r1MLKEM1024`, mutual ML-DSA-87 certificates and Ed25519 signatures over the exporter and certificate hashes, in Chrome 157, Edge 158, Playwright's Firefox 155 and Playwright's WebKit 26.6. The module is 9.6 MB raw and 1.9 MB with Brotli. A handshake is about 28 KB.

Not tested: real Safari or Firefox, any phone, a real network or relay, background and resume, browser key storage, long transfers, Linux hosts.

## 11. For gate G1 to decide

1. The relay serves the client (as the product copy says). The build plan also proposes separate static hosting with separate credentials, which would narrow who can change the code. This document assumes the relay.
2. `remote verify` can be run by any process of the host's user, so a Claude session could grant itself remote access (section 2). Is the audit line enough for the first version?
3. AES-128 between native ends, as decided on 5 December.
4. Constant-time behaviour of ML-DSA, ML-KEM and Ed25519 in WebAssembly.
5. Fresh keys are met by replacing the connection and re-attaching terminals; interrupted file transfers restart instead of resuming.
6. A verified device starts as Watch until `remote role` raises it.
