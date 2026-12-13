# Security

How Flockdeck keeps your code and your computer under your control. The
[trust page](trust.html) covers what Flockdeck collects, and the
[privacy policy](privacy.html) is the full, legal version.

## Sessions run on your computer

Flockdeck runs each Claude Code session as a process on your own computer,
in a terminal Flockdeck starts there. Flockdeck listens on a loopback
address such as 127.0.0.1 and refuses one that another machine could reach.
Flockdeck Remote dials out instead.

**New session** chooses **New worktree** first, so each session gets a git
worktree of its own, on a branch of its own. Sessions working at the same
time never edit the same files.

## Pairing a phone or browser

To use Flockdeck from a phone or another computer, you pair that device
from your computer with a QR code or a link. The link works once, for 10
minutes. The device then shows a 40-digit safety code, and it gets in only
after you check that the code matches the one on your computer. The code is
worked out from both sides' keys, so a device that reached the wrong
computer shows a different one.

A device can also ask for a pairing link by email, sent to your account's
address. It joins as Watch, and becomes an Owner only once you compare its
safety code at the computer. Each computer can turn pairing by email off.

Your computer keeps the list of paired devices, and that list alone decides
who connects and what they can do. You can revoke a device at any time.

## Keys that stay in the browser

A browser makes two signing keys when it pairs. The browser's built-in
cryptography makes one of them so that it can't be exported, and keeps it in
the browser's own storage. The page signs with it without ever seeing it, so
no script can copy it out. Without that key, a copy of the device's other
keys can't connect.

## Owner and Watch

Each paired device has a role:

- **Watch** can see projects, files, git and terminals, and change only its
  own notifications. It can't type into a terminal, edit a file, commit or
  push.
- **Owner** can also start sessions, answer them, type into terminals, edit
  files, commit, merge and push.

A paired device starts as Watch. It becomes an Owner at the computer, or,
when it paired by link, from an Owner device that confirms with its passkey.

## What the relay carries

Flockdeck Remote joins your devices to your computer through a relay that
both sides dial out to. Between a device and your computer, traffic is TLS
1.3, encrypted end to end with a post-quantum key exchange (ML-KEM-1024
with ECDH P-384). The relay holds none of the keys. It copies the encrypted
bytes from one side to the other and does not parse them. The [trust
page](trust.html#what-the-relay-sees) says what the relay does see.

## Signed updates

Each release's list of checksums is signed with Flockdeck's release key.
Before Flockdeck installs an update, it checks that signature, then checks
the download against the list. An update that fails either check is not
installed.

## Source available

Flockdeck's source is available for you to read and check, under the
PolyForm Noncommercial licence:
[github.com/Flockdeck/flockdeck](https://github.com/Flockdeck/flockdeck).

To report a security issue, write to **privacy@flockdeck.ai**.
