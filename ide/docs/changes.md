# What each IDE release contains

Releases are tagged `v*` from `v1.0.0`. The five before it were tagged
`ide-v0.1.0-rc.1`, `ide-v0.1.0`, `ide-v0.1.1`, `ide-v0.1.2` and `ide-v0.1.3`,
and are GitHub pre-releases. The lists follow the merged pull requests
in each release's notes, in plain words. Numbers are pull requests in
Flockdeck/flockdeck.

## v1.0.3 (10 December 2026)

Subscribing from Flockdeck 1.0. See the
[release notes](../../docs/releases/v1.0.3.md).

- The Billing button in Settings, Remote and account opens the subscribe or
  billing page in your browser, with no pairing.

## v1.0.2 (10 December 2026)

Fixes to v1.0.1. See the [release notes](../../docs/releases/v1.0.2.md).

- A failed git command shows git's message once.
- A commit that git finds nothing for says so in one sentence.
- A file's breadcrumb names the worktree it is from.
- The "Turn off" and "Change relay" dialogs start on Cancel.
- `flockdeck --version` and `-version` print the version.
- The usage text says that `-C <dir>` ignores the directory.
- No error is logged for push notifications with remote access off.
- Settings lists release versions without a leading `v`.
- The Linux install script adds the app-menu entry without an icon, and its
  unsupported-system message points at the releases page.

## v1.0.1 (10 December 2026)

Fixes to v1.0.0. See the [release notes](../../docs/releases/v1.0.1.md).

- `FLOCKDECK_UPDATE=off` stops the daily check for a release, not only the
  window download.
- Updates are looked up on dl.flockdeck.ai first, then GitHub.
- Focus stays on the page when a button disables itself; the Restart dialog
  starts on Cancel.
- A merge no longer shows a stale "nothing to merge" block.
- The new-session button names the checkout the session will use.
- A relay that cannot be reached is described plainly in Settings.
- A worktree cannot be named `@`.
- First-run notes say that the old app's `flockdeck-chat.exe` can be deleted.

## v1.0.0 (9 December 2026)

The IDE becomes the next version of Flockdeck, after v0.9.4. Changes since
`ide-v0.1.3`:

- Releases are tagged `v*`, and the updater offers them to copies of the old
  app and of the earlier IDE releases (#848).
- Launcher: `flockdeck` with no command, or with `-C <dir>`, starts the host if
  needed and opens the window or the browser (#848).
- An update from the old app brings across the remote access account and up to
  10 recent projects. The old app's folder is only read (#848).
- The old app's agent commands say that they are gone, and the window shows a
  notice once after updating (#848).
- A copy with no desktop window downloads the one for its release, checks its
  signature and checksum, and uses it from the next start (#848).
- More tests of what the host refuses (#848).
- Fixes: a failed write could truncate a conflicted file; a failed account
  import was silent; the window now shows failures of git status, settings,
  permission requests and file watching.

Before you update:

- Phones and other paired devices have to pair again.
- `msg`, `inbox`, `task` and `baton` are not in this version. If your agents
  coordinate with them, stay on v0.9.4 and set `FLOCKDECK_UPDATE=off` before it
  updates. See the [release notes](../../docs/releases/v1.0.0.md).

## ide-v0.1.3 (9 December 2026)

- Files: asking for a file's size no longer tells a device which names exist
  in the IDE's state directory, because `files.Size` now refuses that
  directory like the other file calls do (#838). A folder spelled `.GIT` is
  now treated as git's folder on Windows and macOS, in the file tree, the
  watcher and the file list, and `files.reveal` refuses the state directory and
  `.git` (#840).
- Settings rows wrap in narrow panes (#835).
- Docs: `first-run.md` and `headless.md` were checked against the code and
  corrected (#839), and seven wording gaps found by running the Windows zip on
  a clean machine were fixed (#840). `ide/README.md` is new (#836), and the docs
  now point at `ide-v0.1.2` (#834).
- Build: the Windows and macOS Host step has its own timeouts (#837).

## ide-v0.1.2 (9 December 2026)

- Remote access: `flockdeck remote enable` (and Settings) can now register on
  a relay that makes an account only for a verified email. It prints the
  relay's page and a confirmation code, waits while you confirm the address,
  and registers once the relay has verified it (#833). This was tested against
  a relay run on one computer with a fake mailer, not against
  `remote.flockdeck.ai`.
- A 401 from the relay's account calls is reported as a refused credential,
  as it already was on the tunnel (#833).
- Account: the relay's URL is checked before the credential is sent to it
  (#831).
- Push: the host checks a device's push endpoint against the known push
  services before it sends anything there (#830).
- Docs: this list (#832), and the docs now point at `ide-v0.1.1` (#829).

## ide-v0.1.1 (9 December 2026)

- Phone: finger-drag scrolling, and a warning gate when a device has the same
  name as another (#826).
- Keyboard and screen reader use: tab strips, splitters and terminal focus
  can be reached and read (#828).
- Audit log: refusals of unknown keys no longer name the key; they count as one
  cause (#825).
- Docs now point at `ide-v0.1.0` (#824).

## ide-v0.1.0 (9 December 2026)

- Remote access: a phone that was revoked is told it was refused, not that
  the machine is off (#815). A waiting-to-be-verified notice goes away once
  the device stops waiting (#819).
- Passkeys: RS256 as well as ES256 (#820). When a passkey does not confirm a
  grant, the message says so (#817).
- Push: a test notification that was not sent says why (#818).
- Install: an install of "the newest" that is not newer than what is running
  is refused (#813).
- Build and release: what the IDE's build and release run is pinned (#814);
  the required Windows and macOS checks report on every pull request (#816);
  a race in the waiting-connection limit test is fixed (#821).
- Docs and site: IDE downloads on the landing page (#811), a first-run guide
  that starts with installing a release (#812), the headless guide updated
  (#822), and a note that the hosted client is live (#823).

## ide-v0.1.0-rc.1 (7 December 2026)

The first IDE release. It replaces the old desktop app (#809); the notes list
#777 to #810, of which the main parts are:

- Structured panes: subagent text and background-task state (#782), files put
  back when a pane goes back to a prompt (#783), a retry notice (#785, #787),
  a conversation picker and "New conversation" (#786), a spawn tool (#795),
  answering questions by selection (#788) and multi-question prompts (#797).
- Remote access: stage 0 security fixes and needs-you badges (#777), the
  sealed phone socket and the remote parity stages 1 to 9, control API 1.42
  (#796), and an encrypted control connection for the browser window over the
  relay (#802).
- Control API 2: the interface speaks it (#803). The task board is removed
  from briefings and the interface (#798) and from the API (#799).
- Old state and names removed: the perch directory, old layout names and
  `PERCH_` environment names (#789, #790), the `KindClaude` alias and teal
  accent shim (#792), `routing.jsonl` (#793), and a rewrite of the old relay
  address (#791).
- Fixes: a data race in `claudeacp` (#794), the container image scan and a
  wrong push-settings claim (#800).
- Docs: the IDE pages are built from `content/ide` (#810).

## Not tested yet

- Pairing a real device through the live hosted client has not been done end
  to end. The pieces are tested, and the whole path on a phone is not.
- The macOS and Linux builds, and the Windows installer, are built by the
  release workflow but have not been run as a user would run them.
- Windows binaries and the installer carry no Authenticode signature, so
  Windows SmartScreen will warn. `checksums.txt` is signed; check it.
- Registering on a relay that requires a verified email (`flockdeck remote
  enable` printing a page and a confirmation code) was tested against a relay
  run on one computer with a fake mailer, not against the live relay.
