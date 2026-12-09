# Running on a machine with no screen

Linux is unproven. The install script and the systemd unit have not been run on
a real Linux machine or under systemd. The script has been checked with
shellcheck and run with `--no-service` and without systemd in a Debian
container. Signing in to Claude with no browser has not been tried either.

Use the [latest release](https://github.com/Flockdeck/flockdeck/releases/latest).
Expect rough edges. The machine needs git and Claude Code
2.1.269 or later (2.1.336 for Allow and Deny), and you need a shell on it: SSH
or the console.

Remote access also needs a relay that serves the IDE's tunnel and the browser
client. The addresses built in are `https://remote.flockdeck.ai` and
`https://app.flockdeck.ai`. The relay at `remote.flockdeck.ai` serves the IDE
tunnel and accepts the WebSocket only from the origin
`https://app.flockdeck.ai`, where the browser client is served. Both are live.
A first `flockdeck remote enable` against the live relay creates an account
only for a verified email, so the first run has you confirm an address you can
read (see step 4). A relay that wants a join code or an invite is given one when you
turn remote access on (see step 4).

Pairing a real device through the live client has not been tried end to end.
The same flow passed against a relay run on one computer
(16 of 16 checks). If a step fails on the live pair, say so in an
issue.

## 1. Download and check

Releases are on <https://github.com/Flockdeck/flockdeck/releases>, tagged
`v*`. In the names below, `<version>` is the release's tag, such as `v1.0.0`.
The download section of <https://flockdeck.ai/#ide> links the same
files and lists each one's SHA-256. On the machine, download `checksums.txt`
and the archive for its processor:

| Machine | File |
| --- | --- |
| Linux, Intel or AMD | `flockdeck_<version>_linux_amd64.tar.gz` |
| Linux, Arm | `flockdeck_<version>_linux_arm64.tar.gz` |

```sh
v=v1.0.0   # the version to install
base=https://github.com/Flockdeck/flockdeck/releases/download/$v
curl -fLO "$base/flockdeck_${v}_linux_amd64.tar.gz"
curl -fLO "$base/checksums.txt"
sha256sum --ignore-missing -c checksums.txt
```

`sha256sum` prints the archive's name and `OK`. `checksums.txt.sig` is an
Ed25519 signature of `checksums.txt`, made with the same release key as the
old app's releases. Flockdeck's updater checks it before it installs an
update; there are no steps here for checking it by hand.

The `.deb` and `.rpm` packages install `/usr/bin/flockdeck` and a systemd user
unit that runs it, and start nothing; see [first run](first-run.md#linux). The
steps below use the archive.

To build the program yourself instead, on a computer with Go and Node, in the
repository:

```sh
make web
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o flockdeck-linux ./ide/cmd/flockdeck
scp flockdeck-linux ide/deploy/install.sh ide/build/linux/flockdeck.service you@build-01:
```

Use `GOARCH=arm64` for an ARM machine. Without `make web` the program has no
client in it, and its local page only says so. Then run
`sh install.sh flockdeck-linux` in step 2.

## 2. Install

On the machine, as the user who will own the sessions:

```sh
mkdir flockdeck
tar -xzf flockdeck_${v}_linux_amd64.tar.gz -C flockdeck
cd flockdeck
sh install.sh --no-app flockdeck
```

The archive holds `flockdeck`, `flockdeck-app` (the desktop window, not needed
here), `install.sh`, `flockdeck.service`, `LICENSE` and `THIRD-PARTY-NOTICES.md`.
`install.sh` copies the program to `~/.local/bin/flockdeck` (and, without
`--no-app`, `flockdeck-app` from beside it, which a machine with no screen does
not need), installs
`flockdeck.service` in `~/.config/systemd/user` (`$XDG_CONFIG_HOME/systemd/user`
if that is set), starts it and tries to turn on lingering so that it runs with nobody logged in. It downloads nothing. A
different program or unit already there is kept with `.old` added.
`--no-service` installs the program only.

Install Claude Code by its own instructions. If `command -v claude` or
`command -v git` names a directory other than `~/.local/bin`,
`/usr/local/bin`, `/usr/bin` or `/bin`, add it to the service's PATH:

```sh
systemctl --user edit flockdeck
```

```ini
[Service]
Environment=PATH=/path/to/it:%h/.local/bin:/usr/local/bin:/usr/bin:/bin
```

then `systemctl --user restart flockdeck`. The service does not read your shell
profile, so variables such as `ANTHROPIC_API_KEY` or `CLAUDE_CONFIG_DIR` need
an `Environment=` line there too. A restart ends every terminal and session.

## 3. Serve

The service runs `flockdeck serve`, which listens on 127.0.0.1 only. No port is
open to the network. Check it:

```sh
systemctl --user status flockdeck
journalctl --user -u flockdeck
```

The page address that `serve` prints holds an access token, so the unit
discards standard output to keep it out of the journal.

With no systemd, run `flockdeck serve` yourself inside something that outlives
your SSH session, such as tmux. If you redirect its output to a file, the token
goes into the file.

## 4. Turn on remote access

With the host running:

```sh
flockdeck remote enable
flockdeck remote status
```

`status` should say `connected`. It can take a moment after `enable`. Both
commands print the account line, with the relay's masked email address.

The first time, the live relay makes an account only for a verified email, and
`enable` prints three steps and then waits:

1. Open the address it prints, on any computer with a browser, and type your
   email address there. The address goes to the relay and never to the host.
2. Open the link the relay emails you.
3. Enter the confirmation code `enable` printed, on the page that opens.

`enable` finishes by itself once the relay has verified the address. It prints
the time it waits until, which the relay sets. Ctrl+C cancels it and registers
nothing. A
second machine joins the same account with a join code instead and needs no
email (see below). In the IDE's settings, the Remote section shows the same
three steps while it waits.

This registration flow was tested against a relay run on one computer with a
fake mailer. It has not been run against `remote.flockdeck.ai`, so the first
real run may meet a problem the test did not. If it does, say so in an issue.

A relay that wants a join code or an invite reads it from the command's
environment: `FLOCKDECK_REMOTE_JOIN` (a code from a machine already on your
account) or `FLOCKDECK_REMOTE_INVITE`. It is used to register and not kept.
Set it for the one command, so that it stays out of the service's environment:

```sh
FLOCKDECK_REMOTE_JOIN=... flockdeck remote enable
```

The `flockdeck remote` commands find the host through
`~/.config/flockdeck-ide`, or `$XDG_CONFIG_HOME/flockdeck-ide`. If your shell
sets `XDG_CONFIG_HOME` and the service does not, they will not find each other.

## 5. Pair a device

In an SSH or console shell, not a terminal inside the IDE:

```sh
flockdeck remote pair
```

Open the link, or scan the code, on your laptop or phone. It works once, for 10
minutes. Name the device. It shows a 40 digit safety code.

## 6. Verify it

```sh
flockdeck remote verify
```

Compare the two codes. `verify` needs a terminal for its input. Answer `y` only
if every digit matches; anything else refuses the device and removes it. A verified device can watch. To let it type,
write and commit:

```sh
flockdeck remote role "Work laptop" owner
```

Pairing, verifying and roles are shell commands because nothing is trusted until
someone with access to the machine says so. `pair`, `verify`, `role`, `notices --seen` and
`enable --client-origin` refuse to run inside Claude Code. `flockdeck remote list` shows the devices and
`flockdeck remote revoke <device>` removes one.

## 7. Sign in to Claude

In the browser on the paired Owner device, use "Open a folder" and give the
path of a project on the machine. A terminal needs an open project. Then open a
terminal in the bottom dock and run `claude`:

1. Open the address it prints in the browser on your own device.
2. Sign in with your own plan.
3. Paste the code back into the terminal.

`claude setup-token` or an API key also work. An `ANTHROPIC_API_KEY` set for
the service overrides a subscription sign-in. Claude also asks you to trust each
new folder, in the same terminal. Flockdeck never asks for your Claude
password.

## In a container

`ide/deploy/Dockerfile` builds a host image and `ide/deploy/helm/flockdeck-ide-host`
installs it. Neither has been built or run yet. The image opens no port, so turn
remote access on and pair from a shell in the container:

```sh
docker build -f ide/deploy/Dockerfile -t flockdeck-ide-host .
docker run -d --name flockdeck -v flockdeck-home:/home/flockdeck flockdeck-ide-host
docker exec -it flockdeck bash -c 'curl -fsSL https://claude.ai/install.sh | bash'
docker exec -it flockdeck claude auth login
docker exec -it flockdeck flockdeck remote enable
docker exec -it flockdeck flockdeck remote pair
docker exec -it flockdeck flockdeck remote verify
```

With the chart, use `kubectl exec -it deploy/<release>-ide-host --` in place of
`docker exec -it flockdeck`. The home volume holds the state, the keys, Claude
and your projects. A restart ends the running sessions.

## Published hashes of the browser client

Whoever hosts the client can change it, so publish what it should be:

```sh
cd ide/web
FLOCKDECK_RELAY=wss://relay.example npm run build:remote
npm run -s hash:remote > hashes.txt
npm run -s hash:remote -- hashes.txt   # after a second build: does it match?
```

Two builds on one Windows machine matched. A match between two machines or
operating systems is untested.

## Your own relay

```sh
flockdeck remote enable --relay https://relay.example
```

The relay address must be https, except on loopback. Pairing links point at
`https://app.flockdeck.ai` unless you say where your client is:

```sh
flockdeck remote enable --client-origin https://app.relay.example
```

Passkeys belong to that origin, so devices paired under another one have to pair
again. `make web-remote RELAY=wss://relay.example` builds the client to host
there.

## What the relay can see

Who connects and when. Terminal, file and git traffic is sealed end to end. The
relay serves the browser client's code, so a hostile relay could change it. This
is a documented limit.

## Update and remove

To update, download and check the new archive, unpack it and run
`sh install.sh flockdeck` again, then `systemctl --user restart flockdeck` when
no session is busy.

To remove it:

```sh
flockdeck remote disable
systemctl --user disable --now flockdeck
rm ~/.config/systemd/user/flockdeck.service ~/.local/bin/flockdeck
```

Device records and keys stay in `~/.config/flockdeck-ide` until you delete it.
