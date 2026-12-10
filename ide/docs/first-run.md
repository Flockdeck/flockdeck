# First run

How to install a release of the IDE, start it and try each part once.
Building it yourself is in [build from source](#build-from-source) at the end.

What has not been tried is listed under
[not tested yet](#not-tested-yet).

## What you need

- git. Version 2.43 works.
- Claude Code 2.1.269 or later on your PATH, signed in. Permission cards need
  2.1.336 or later.
- A browser.

## Download

Releases are on GitHub, tagged `v*`:
<https://github.com/Flockdeck/flockdeck/releases/latest>. In the names below,
`<version>` is the release's tag, such as `v1.0.0`. The download section of the site, <https://flockdeck.ai/#ide>, links the same
files and lists each one's SHA-256.

Download `checksums.txt` and one file for your system:

| System | File |
| --- | --- |
| Windows, Intel or AMD | `flockdeck_<version>_windows_amd64.zip` |
| Windows on Arm | `flockdeck_<version>_windows_arm64.zip` |
| Windows, installer for either | `flockdeck_<version>_windows-installer.exe` |
| macOS, Apple silicon | `flockdeck_<version>_darwin_arm64.tar.gz` (or `.zip`) |
| macOS, Intel | `flockdeck_<version>_darwin_amd64.tar.gz` (or `.zip`) |
| Debian, Ubuntu | `flockdeck_<version>_linux_amd64.deb` (`arm64` for Arm) |
| Fedora, RHEL | `flockdeck_<version>_linux_amd64.rpm` (`arm64` for Arm) |
| Other Linux | `flockdeck_<version>_linux_amd64.tar.gz` (`arm64` for Arm) |

Each holds the two programs `flockdeck`, the host, and `flockdeck-app`, a
desktop window onto it, with the licence files. The Linux archive also holds the
headless install script and unit, and the macOS archive a launch agent file. You can use the host alone with any browser. The `_web` files
are the browser client for remote access and are not needed here.

## Check the download

Run these in the folder you downloaded to. Each compares the file's SHA-256
with its line in `checksums.txt`.

Windows, in PowerShell:

```powershell
$v = 'v1.0.0'   # the version you downloaded
$f = "flockdeck_${v}_windows_amd64.zip"
$want = ((Select-String -SimpleMatch $f checksums.txt).Line -split '\s+')[0]
(Get-FileHash $f -Algorithm SHA256).Hash -eq $want
```

It prints `True`. Put the name of the file you downloaded in `$f`.

macOS:

```sh
shasum -a 256 --ignore-missing -c checksums.txt
```

Linux:

```sh
sha256sum --ignore-missing -c checksums.txt
```

Both print the file's name and `OK`.

`checksums.txt.sig` is an Ed25519 signature of `checksums.txt`. Flockdeck's
updater checks it against a key built into the program before it installs an
update. This guide has no steps for checking it by hand.

## Install

The programs are not code signed, so Windows and macOS warn the first time
you open them.

### Windows

The zip has no folder inside it, so unpack it into one:

```powershell
Expand-Archive "flockdeck_${v}_windows_amd64.zip" -DestinationPath flockdeck
cd flockdeck
.\flockdeck.exe version
```

It prints the version.

The installer puts both programs in `%LOCALAPPDATA%\Programs\Flockdeck IDE`,
for you only, and adds Flockdeck to the Start menu, which opens the desktop
window. It does not add that folder to your PATH, so a command such as
`flockdeck serve` or `flockdeck remote` has to be given with its full path:

```powershell
& "$env:LOCALAPPDATA\Programs\Flockdeck IDE\flockdeck.exe" version
```

`install.ps1` (`irm https://flockdeck.ai/install.ps1 | iex`) adds its folder to
your PATH instead.

To run the installer again, over an installed copy, close the desktop window
first and quit the host (Settings, Updates, "Stop every session and quit").
The installer cannot replace a program that is running, and quitting the host
leaves the window open.

If Windows shows "Windows protected your PC" when you open the installer or
one of the programs, click More info, then Run anyway.

### macOS

```sh
v=v1.0.0   # the version you downloaded
mkdir flockdeck
tar -xzf flockdeck_${v}_darwin_arm64.tar.gz -C flockdeck
cd flockdeck
./flockdeck version
```

If macOS will not open `flockdeck` because it cannot check the developer,
Control-click it in Finder, choose Open, then Open again. If that offers no
Open button, open System Settings, then Privacy & Security, and click Open
Anyway beside the message about `flockdeck`, then run it again. Do the same
for `flockdeck-app` if you use the window.

### Linux

The packages install `/usr/bin/flockdeck`,
`/usr/bin/flockdeck-app` and a systemd user unit, and start nothing. They
conflict with the old app's package, `flockdeck`, so remove that first.

```sh
v=v1.0.0   # the version you downloaded
sudo apt install ./flockdeck_${v}_linux_amd64.deb
```

```sh
v=v1.0.0   # the version you downloaded
sudo dnf install ./flockdeck_${v}_linux_amd64.rpm
```

From the tar.gz:

```sh
v=v1.0.0   # the version you downloaded
mkdir flockdeck
tar -xzf flockdeck_${v}_linux_amd64.tar.gz -C flockdeck
cd flockdeck
./install.sh --no-service ./flockdeck
```

`install.sh` copies the host to `~/.local/bin/flockdeck`, and
`flockdeck-app` beside it when the archive holds one; `--no-app` skips the
window. Without
`--no-service` it also installs and starts the systemd user unit, which keeps
the address line out of the journal; for that, see
[a machine with no screen](headless.md). The desktop window needs GTK 4 and
WebKitGTK 6.0; the host does not.

## Start

Start the host from a terminal. On Windows, in the folder you unpacked:

```powershell
.\flockdeck.exe serve
```

On macOS, `./flockdeck serve` in its folder; on Linux, `flockdeck serve`.

It prints one line in that terminal:

```
Flockdeck is at http://127.0.0.1:63942/#token=7a898b06...
```

Open that whole address in your browser. The port is picked at random and
changes each time the host starts, and so does the token.

The desktop window, `flockdeck-app` (Flockdeck in the Start menu after the
installer), starts the host if none is running and shows the page itself, so
no address is printed. It, and `flockdeck` with no command, open the page only
once the host at the address in `host.json` proves it holds the token (see
channel.md, "Local host check"). Closing the window leaves the host running. While the
window is open, it starts the host again when the host has not answered for
10 seconds, after a crash for example, unless the host was quit (see Stop).

The part after `#` is the access token. Treat it like a password: anyone on
this computer who has it can use your sessions and terminals. The browser does
not send it in requests, but it is in the address bar, your history and the
window you started the host in. Do not paste it into chats or issues, and do
not redirect the host's output to a file other people can read.

The host listens on 127.0.0.1 only. `--addr 127.0.0.1:8080` picks a fixed port.
It refuses an address other machines could reach.

The host writes `lsp: gopls is not installed` to the window if gopls is
missing. It still runs; Go files get no language server.

## Try it

1. Open a project. The first screen says "Open a project" and "Enter a
   folder path." Click the box under that line (screen readers call it "Folder path"),
   type the full path of a git folder and press Enter. The file tree shows
   on the left, and files with uncommitted changes say "changed". The middle
   says "No sessions in demo" (your folder's name) with New session and Resume.

2. Open a file. Click a file in the tree. It opens in a tab with line
   numbers and syntax colours. Changed lines have a mark in the margin.

3. Start a session. Click "+ New session" at the top right. "New worktree"
   (a new branch in its own folder) is selected first and needs a branch name;
   Start session stays grey and says "Name the branch" until you type one. To
   work in the project folder itself, pick the button named after the project
   and "(shared)", then Start session. Model, Permission mode and Effort are
   passed to Claude as they are; leave them on Claude's own default and "Your
   setting" to use your Claude settings. Effort needs Claude Code 2.1.341 or
   later. The form shows the exact `claude` command it
   will run. The session opens in a tab with Claude's terminal, and its state
   ("working", "waiting", "finished") shows on the tab.

4. Answer a permission card. When Claude asks to run a tool, the tab shows
   "waiting: Bash" (or the tool's name) and the status bar says "1 session
   waiting". On the desktop layout you answer in the session's terminal as
   usual; the desktop has no Allow and Deny card, by design. In a narrow window
   (a phone, or the browser at about 400 px wide) the page switches to the
   phone layout: "Needs you" lists the request, and opening it shows a card
   with the command and Allow and Deny. Allow sends the answer to Claude
   straight away. Answer within 10 minutes: after that the host stops holding
   the request and sends Claude no answer, so Claude keeps asking in the
   terminal. The card then says "Timed out" and to answer in the terminal.

5. Look at changes. Alt+3 opens Changes: each changed file with a tick box
   and a Revert link, a commit message box, and Review, Fetch, Pull and Push
   buttons. Click a file's name for a side-by-side diff against HEAD. The
   Commit button counts the ticked files ("Commit 2") and stays grey until
   there is a message.

6. Make a worktree and merge it. Alt+4 opens Worktrees. Type a branch name
   and click Create worktree. The new folder is made next to your project,
   named `<project>-<branch>`. Work in it (a session started there, or your own
   commits), then click Review on its row. The left column shows "Merge into
   main" with a Merge... button, and a "Confirm merge" pane shows the commit count,
   files and checks. Merge... opens a dialog with the exact commit and the
   commit it goes into; Merge does it. If main has uncommitted changes the card
   says "Blocked: main has uncommitted changes" until you commit or revert them.
   After a merge the card says "Merged as <commit>" and, under "Blocked:", that
   there is nothing to merge, because the branch has no commits main lacks.
   A commit made outside the IDE, in any of the project's folders, shows in
   Worktrees within a few seconds: a merged branch with a new commit says
   "clean" again, not "merged".

7. Usage. Click Usage at the top right. It lists each session's context,
   cost, CPU and memory, and has one switch, "Read limits from the status line". Limits show for Pro and Max sign-ins, cost only with
   an API key, and only for sessions started after you turn it on. With it on,
   the session header also shows the model each session runs on now.

8. Settings. Settings is the upper of the two icons at the bottom left; the
   lower one is the terminal. Sections: Appearance, keys,
   terminal; Claude and API keys; Notifications; Remote and account; Devices;
   Audit log; Updates; Help and logs. Shortcuts can be changed here.

9. Shortcuts. F1 opens the Keyboard shortcuts list. Shift twice searches files, sessions
   and actions; Ctrl P opens the search; Alt+1 to Alt+5 open Files, Sessions,
   Changes, Worktrees and Team; Alt+0 shows the terminal; Alt+J and Alt+K jump
   to the next and previous session that needs you.

## Not tested yet

- Remote access and the phone on another device. The relay at
  `remote.flockdeck.ai` and the browser client at `app.flockdeck.ai` are both
  live, but nobody has paired a real device through them. The phone layout
  also works in a narrow window on this computer.
- Registering a first machine on the live relay. `flockdeck remote enable` (or
  Settings, Remote and account) shows the relay's page, where you type your
  email address, and a confirmation code. You open the link the relay emails
  you and enter the code on the page that opens. The host then finishes by
  itself. The steps are in
  [headless.md](headless.md#4-turn-on-remote-access).
- Linux and macOS. Nothing on this page has been run there.
- The Windows installer, the desktop window and updates.

Claude Code may print a warning about a plugin prompt when a session starts.
It comes from Claude, not Flockdeck.

## Subscribe

Remote access has to be on, or have been on, so that this computer has an
account at the relay. Then open Settings, Remote and account, and press Billing
on the Plan row. The subscribe page opens in your browser, or your billing page
if you already subscribe. On a paired phone or browser it opens in a new tab
there. Press Billing again for another visit: each link works once, for ten
minutes.

With `FLOCKDECK_NO_OPEN` set for the host, Billing on this computer opens
nothing and says so.

## Updates

Once a day Flockdeck asks dl.flockdeck.ai whether there is a newer release, and
GitHub if that fails. It tells you and installs nothing: use Settings, Updates,
or `flockdeck update`. A download is checked against the release signature
wherever it comes from.

To stop the daily check, turn it off in Settings, Updates, or set
`FLOCKDECK_UPDATE=off` for the host. The variable also stops the host fetching
a missing desktop window. Check now, Install and `flockdeck update` still work.

On Windows, a folder that held the old app (v0.9) may still have
`flockdeck-chat.exe` beside `flockdeck.exe`. This version does not use it or
remove it. You can delete it once no copy of the old app is running.

## Stop

Settings, Updates, "Stop every session and quit", then Quit. The dialog says
how many sessions are running; their current turns are lost and the
conversations can be resumed. The host exits and the page shows a "Lost connection to
<computer>" box: Flockdeck was quit and its sessions were stopped, and to use it
again, run `flockdeck serve` and open the address it prints. A new host has a
new token, so the tab then asks for that address. In the desktop window the box
says instead to close the window and open Flockdeck again, which starts the
host.

Ctrl+C in the window where `flockdeck serve` runs also quits the host, and so
does stopping its service. An open desktop window does not start a host that
was quit. Starting Flockdeck again from the window's shortcut or with
`flockdeck` does.

## Reset

Everything the IDE keeps is in one folder: `%APPDATA%\flockdeck-ide` on
Windows. It holds open projects, sessions, settings, the audit log, logs,
device keys and the images attached to sessions, one folder per project.
Images are deleted 30 days after they were attached, when the host starts. To start again from the first screen, stop the host, then:

```powershell
Remove-Item -Recurse -Force "$env:APPDATA\flockdeck-ide"
```

Worktree folders are not in it; remove them in Worktrees or with
`git worktree remove`. Claude's own settings and sign-in are not touched. The
IDE reads the old desktop app's folder once, to import your remote account and
recent projects, and never writes to it.

## Troubleshooting

### The port is taken

With `--addr`, a port in use fails with
`bind: Only one usage of each socket address ... is normally permitted`. Pick
another port, or leave `--addr` out to get a free one.

### A host is already running

A second `serve` stops with
`a Flockdeck host is already running for this user` and names the address it
listens on, without the token. Use the address the first one printed, or stop
it first. To run a second, separate host for testing, give it its own state
folder by setting `APPDATA` to an empty folder in that window.

### Claude was not found

If `claude` is not on the PATH the host started
with, New session shows "Claude did not start: Claude Code was not found on
PATH", with links to install and sign in. Install Claude Code, check
`claude --version` in a new window, and start the host from a window where
that works. The host reads PATH once, when it starts.

### Signing in

"Sign in to Claude" on the first screen, or in the F1 list,
opens a terminal that runs `claude auth login`. Follow Claude's prompts there.
Flockdeck never asks for your Claude password. An `ANTHROPIC_API_KEY` in the
host's environment overrides a subscription sign-in.

## Build from source

You need Go 1.27 (the version in `go.mod`) and Node 24,
as well as what is listed in [what you need](#what-you-need). The commands
below are for PowerShell. They are what `make build` runs, so `make` is not
needed.

From the repository root:

```powershell
cd ide\web
npm ci
npm run build
cd ..\..
$env:CGO_ENABLED = '0'
go build -o flockdeck.exe ./ide/cmd/flockdeck
```

`npm run build` warns that some chunks are larger than 500 kB. That is
expected. Skipping it leaves the program with no client inside, and its page
says so.

Check the build:

```powershell
.\flockdeck.exe version
```

A local build prints `dev`. Start it as in [start](#start).
