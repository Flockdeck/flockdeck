# What each IDE release contains

Releases are tagged `v*` from `v1.0.0`. The five before it were tagged
`ide-v0.1.0-rc.1`, `ide-v0.1.0`, `ide-v0.1.1`, `ide-v0.1.2` and `ide-v0.1.3`,
and are GitHub pre-releases. The lists follow the merged pull requests
in each release's notes, in plain words. Numbers are pull requests in
Flockdeck/flockdeck.

## Unreleased

## v1.0.42 (17 December 2026)

Sessions:

- A turn Claude Code ends on an error says why and what to do.

Team:

- Each helper's line says where its branch stands for merging, and
  which branches can land first.
- An ended helper that finished has Review branch again.
- A helper that needs you is in the waiting colour.
- The phone's team starts with the summary line.
- A helper that stopped without an answer offers Review branch and
  Discard work..., as the team keeps each helper's worktree and
  branch (protocol minor 25).

Git:

- A commit a hook stopped says so.
- Git failures have a plain sentence above git's words, on the desk
  and the phone.

Phone:

- A long provider name in a session's header is cut at 40%.
- On its side with the keyboard up, the header and status line hide.
- A dropped connection while typing shows its title and Try again.

Pairing:

- Verify says what a Watch device cannot do.
- The Home Screen hint shows in Safari on iPhone and iPad, and says how.
- A link for a desktop already paired says so, with Open.

Desktop app:

- The tray says "Connecting to Flockdeck" until it first reaches it.
- The tray offers a release ready to install, with one notification.
- Closing the window with unsaved edits asks first.
- Started at sign-in, the app waits in the tray for a slow start.
- "&" and "_" in tray menu names show as written.

Performance:

- A window keeps 100 answered requests in all, not 20 per session.
- A worktree's status is counted as git writes it, not held whole.

Fixes:

- A port held by a leftover server of the provider's kind is named as
  one, with "Stop it, or choose another port".
- A worktree's folder name is cut to fit for a very long branch.
- A second move to where a session already runs leaves it be.
- Remote says not connected while the relay refuses the machine's
  address.
- A session out of usage is freed when its reset time comes, after a
  sleep too.
- Pairing links and grant challenges expire by the clock across a
  sleep.
- A line history asked for past any possible line is refused at once.
- A terminal open in two windows answers a program's queries once and
  no longer resizes it on each.
- Saving a read-only file is refused, on every system.
- Saving a file whose folder is gone names the folder.
- Only the 200 problems shown for a file are kept from a language
  server.
- A language server that crashed three times ends its status with
  what it said last, redacted, on Owner devices.
- Two debugger steps at once no longer show a stop the program left.
- A helper ended just as it finished still hands its answer to the
  session waiting on it.
- A session that ends while starting a helper no longer starts it.
- A JPEG named .jfif or .HEIC is attached under a .jpg name, not
  refused.
- A bad terminal or history value in config.json resets only itself.
- A merge refused since its review says whether the target moved or
  the branch was already merged.
- Whole-word search and replace know the letters of any script.
- A notification tap for a desktop whose pairing is gone says so and
  opens no other.
- Every git message leaves out a login in a remote's address.
- Push, pull and fetch give up on a remote that all but stops sending.
- A staged update's record is kept with its program, so a crash can
  no longer install a release that was not offered.

## v1.0.41 (17 December 2026)

Sessions:

- Move back moves a working session once its turn ends (protocol
  minor 24); Move now asks first.
- A move during a turn says the turn stopped part way.
- A queued prompt dropped for a new conversation is said in the
  session's notice.
- Attach photos and Attach images take several pictures at once.
- A long session name takes two lines in the phone's list.
- Read from a conversation search opens on the message with the words.
- Find in a session's terminal with no match offers "Search the whole
  conversation".

Review:

- A failed check's output links the files and lines it names.
- The checks' count names the failed ones.
- Review of main says where work to review comes from, with New
  session; Worktrees says what a worktree is before the first.

Local models:

- The mlx-asm kind is "Local (mlx-asm)".
- Cancel download is Pause download, and says what came down is kept.

Settings:

- Start at sign-in and the daily update check say "On by default."
- Search finds logout, prettier, gofmt and LSP.
- A Watch device's General and Terminal say which settings it can
  change.

Notifications:

- Tapping a push opens what it is about in the desktop layout too.

Help and logs:

- The log's row says tokens and keys are hidden in it.
- Check this machine has Copy report.
- The phone's More has a Help and logs row.

Projects:

- Two projects of one name read "web (in shop)" and "web (in blog)".
- The phone's Files says when a project's folder is gone.

Devices:

- Revoke and Make Watch on the device in use say the way back.
- Turning remote access off says devices stay paired.

Terminal:

- A dock terminal whose process ended offers Rerun or New shell.
- "Sized by another window" says what it means for the lines.

Search:

- Settings are found by their other words, as in Settings.
- New shell, and more first words: hotkeys, new chat, file tree.
- Actions and settings are ranked by words, not scattered letters.
- The empty editor names F1 for the keyboard shortcuts.

Accessibility:

- The focus ring shows on a ticked box, a pressed filter and held Ctrl.
- Five views' errors are read out.
- Commit, fetch, pull and push say they are done.

Performance:

- First loads, compressed: the phone 2,538 bytes smaller, the desktop
  window 1,734 and the entry 1,093.
- The working-tree check is remembered per folder, and a diff, the
  last commit, the branches, the refs and the worktree list each run
  git once or twice less.
- Flockdeck answers its first window in about 45 ms, not 85, and
  sweeps git's temporary folders after.
- A working session's tools redraw only its head; Team redraws only
  the lines that change.

Fixes:

- A state file held for a moment on Windows no longer stops the start.
- A helper's answer that cannot be read is moved aside and named; one
  the disk refused is saved again until it lands.
- A view loading for 10 s adds "Still waiting for the machine."
- A limit that ends during the limits read no longer stays shown.

## v1.0.40 (17 December 2026)

Sessions:

- Wait says to add credit when a session runs out of it.
- "I've added credit", or "Claude's usage is back", ends a limit with
  no reset time (protocol minor 23), then offers the move back.
- A limit's notice names the provider a session can continue on, and
  its Add a provider opens the Add field, in Settings and in the
  phone's More.
- A cleared limit stays cleared after a restart.

First run:

- The Claude Code banner says to install it on the machine.
- Remote, while off, says to turn it on to use the phone.
- Nothing committed yet: commit in Changes, or Review on the phone.
- A first folder that will not open names the path and what to do.

Team:

- The summary line counts every helper once, idle and may be stuck
  included.
- The helper question names the permission mode as New session does.
- The phone's Branch and merge per repository names the helper.

Review:

- Merge cards name the branch, "Merge fix into main"; a detached
  target is "the checked-out commit".
- Markers edited away by hand say what finishes the file.
- The rebase confirmation says where its conflicts are resolved.

Local models:

- Test says why a provider cannot start, and the fix.
- A removed provider's server stops once its sessions end, and its
  download ends.

Settings:

- Reset layout has Undo.
- Search finds more words, such as "log out", "token" and "security".
- A Watch device's settings banner says how to make it an Owner.

Updates:

- "Update failed" says this version keeps running and where the log
  is; "Will restart when idle" says what it waits for.
- The download banner names the version, not the tag.
- The phone's Update and restart row says why an update failed.

Accessibility:

- A limit's notice keeps the focus and tells a screen reader what
  changed.
- The phone reads out a question with no card, Text size, a failed
  send, and More's rows without a state; Escape closes Find.
- Attach image is read out, the queue form takes the focus and
  closes with Escape, and Settings reads out a provider's Test.
- The desk says when a lost connection is back, and a failed first
  connection stays said through retries; the phone's band is read once.

Performance:

- Large answers are kept once for Flockdeck, not once per connection:
  17.6 MiB in place of 37.8 MiB with four connections.
- Removing a worktree runs git 8 times instead of 13, and making one
  13 instead of 16.
- Merge previews, merges and branch summaries run git fewer times
  (from v1.0.39).
- The desktop window's first load is 133,089 to 129,183 bytes
  compressed.
- The stuck-session check sleeps with no session working, the change
  sweep waits for a checkout, and the desktop app checks on Flockdeck
  every 30 s while linked and for an update's restart only when due.
- The screen watcher no longer copies each terminal's replay.

Fixes:

- A window holds each checkout once, however long it stays open.
- Finished helpers of ended sessions go after a week, while running.
- System errors name the file or program and what to do, in place of
  "something went wrong".
- A provider that cannot start says why and what to do, on Test and
  on a start.
- The lost-connection dialog says sessions start again after a
  restart.
- The file API refuses a device opened in place of a file (Windows).
- The desktop app holds an update's restart while edits are unsaved,
  and its tray's Restart to update and Quit ask first; the Quit
  question counts files with unsaved edits.
- "Not formatted" says to try again in a moment.
- Shelving past 200 in a repository is refused until one is dropped.
- Old uploads and discarded refs are swept daily; a lead keeps its 20
  newest read helper answers.

Security:

- `flockdeck remote desktops` leaves out ids not in the relay's form.

Site:

- The home, privacy and trust pages name mlx-asm beside Ollama, and
  the home page says mlx-asm runs on a Mac.

## v1.0.39 (16 December 2026)

Settings:

- Search goes to every setting it lists.
- Remote and account shows one "Add another desktop" row, once remote
  access is on.
- The Relay field names the default relay, with "Use the default
  relay" (protocol minor 21).
- Push to this device says what it does and that it is off by default.

Phone:

- Screen reader mode under More, Settings.

Local models:

- "mlx-asm (local)" provider on a Mac, serving Qwen4-35B-A3B from a
  .gguf file (protocol minor 22). Flockdeck downloads neither mlx-asm
  nor a model, and checks the files and the model before it starts.

## v1.0.38 (16 December 2026)

Desktop app:

- A Flockdeck that stopped and cannot be started again is said in a
  notification, and the app waits up to 5 minutes between tries.
- The tray says when Flockdeck is not running.
- After 2 minutes without an answer, the tray offers Restart Flockdeck…,
  asked first.
- A copy run from the temporary folder leaves start at sign-in alone.
- The app's log has tokens removed.

Notifications:

- A browser window says when a session may be stuck.
- With no other provider, the out-of-usage notice says to add one.
- Notices name the project when several are open.
- A browser's stuck notification is taken back when the session works.
- "Show session names in notifications", off by default.

Sessions:

- New session offers Create a git repository in a plain folder.
- Claude Code installed with npm or Homebrew is found with no restart.
- New session says what a team is.

Phone:

- Pairing keeps the safety code shown, says to save the passkey, and
  gives the Home Screen advice before the keys are made.
- Make Owner straight after Verify does not ask for the code again.

Accessibility:

- The focus stays in place after Allow or Deny, and after the last
  conflict is taken.
- A screen reader hears each conflict take once.
- The focus goes to a new session's terminal after Start.
- A picked diff line keeps its sign.
- Error banners read only their title and words; a request's outcome is
  read once.

Fixes:

- A full or read-only disk is said once in a banner, "Flockdeck cannot
  save", and saving resumes once there is room.
- The log no longer runs lines together on a full disk.
- A clock set forward or back no longer deletes uploads, stalls git
  status and menus, or misattributes a history version.

Security:

- A terminal link's hover shows the address it opens.
- Hidden and direction-changing characters in names show as codes.
- Enable with another relay, origin or join code is refused inside
  Claude Code and Flockdeck's terminals; a rename checks the role again.
- Device list changes the disk refused are saved again; a revoke of a
  device paired by email offers Turn off email pairing.

## v1.0.37 (15 December 2026)

Conflicts:

- Conflicts name each side by its branch or commit, not yours and
  theirs; a rebase says which side is the new base.
- An unshelve with conflicts says where they are, offers Resolve and
  keeps the shelf.
- On the phone, a conflicted file says so and where to resolve it.
- A shelf or stash conflict names "your files" and "the shelf" or
  "the stash".
- A stopped merge's card drops resolved files and offers Commit merge;
  Ask *helper* to resolve them shows after Abort merge.
- The phone's Sessions shows a merge or rebase stopped on conflicts.

Sessions:

- A session whose Claude has exited can be removed from the list, alone
  or with End finished...
- Pick several sessions in the list, then End, Remove from list or Move
  them in one step; picks hidden by a filter, search or fold are dropped.
- "May be stuck" is its own group after Waiting, and project headings
  count it; the Show filter has it while any session may be stuck.
- A session's tab says "may be stuck" or "exited".
- Team shows the helper-limit line only on sessions that start helpers.
- The Team tool window can show every open project's team.

Local models:

- A port held by another program is reported as in use.
- Ollama stopping mid-download says so; a download that ends
  without finishing is not counted as done.
- A session's own model is checked and loaded; a busy server refuses a
  second model, and a missing one points to ollama pull.
- Move back moves only sessions between turns.
- A model download says how long it has left, and KV cache type has
  a hint.
- Download model is off until Ollama is installed, and Flockdeck looks
  for Ollama again with no restart.

Fixes:

- A helper approved after its manager ended is not started.
- A helper's final answer survives the machine stopping as it ends.
- A helper whose folder was deleted is reported with why.
- Worktrees are made one at a time, so two managers asking for one
  branch leave no unrecognised worktree.
- A session cut off mid-turn by a restart says so; a helper cut off or
  interrupted is reported to its manager.
- A model download goes on after a restart.
- A window that connects to a newer version offers Reload.
- Two devices at once: a queued prompt is not replaced unseen (protocol
  minor 20), a second merge says the branch is already merged, and a
  second discard says the worktree is already gone.
- Secrets are removed from the journal, the audit log and the doctor's
  report too, and the Windows data folder is kept private.

Performance:

- The conflict forecast keeps each worktree's snapshot and rebuilds
  only those that changed: 24 git commands instead of 82 for a refresh
  with nothing changed, with 5 worktrees of 100,000 files.
- First loads stay the size of v1.0.36's, compressed: phone 47,685
  bytes (48,196), desktop 131,946 (131,944), entry 32,648 (32,696).

## v1.0.36 (15 December 2026)

Views:

- A view whose first read fails says why, and offers Try again where
  reading again can help.
- A read with no answer after 10 s says "Still waiting for the
  machine." and offers Try again, without cutting the read off.
- Team says when it cannot read what was returned to a helper.
- On the phone, the devices list and Review's file changes show a
  failed read with Try again.
- The phone's Queue, pairing's safety code and a manager are
  explained where they first appear; Options says "your settings".
- Git views in a folder without git offer Create a git repository.
- Branches without a filter say "No remote branches." and "No tags.";
  empty filters offer Clear filter or Show all sessions.
- "Retry" is now "Try again" everywhere.

Team:

- A finished helper's tab says its answer went back to the manager,
  and offers Review its branch.
- The Team tool's summary has Show in Team.
- Review's empty Checks explains a check and offers Create checks.json,
  which makes the file in the project folder.
- The spawn question says when a helper works on its manager's files.

Undo:

- Deleting a file offers Undo from local history; the question no
  longer says only committed files can be restored.
- Deleting a branch offers Undo, and a merged branch no longer asks.
- A reset offers Undo, which moves the branch back.
- Dropping a stash and deleting a local tag offer Undo (protocol minor
  19); deleting a tag on the remote is its own item and still asks.
- Deleting a shelf and revoking a device say plainly that they cannot
  be undone.

Accessibility:

- Closing a tab with Delete leaves the focus on the next tab.
- Dismissing a notice or toast, or deleting a bookmark, breakpoint or
  watch row, moves the focus to the nearest control left.
- Keyboard shortcuts names Shift+F10 or the Menu key, the tab strip's
  arrows, and Delete for tabs and bookmarks.
- A screen reader reads a session's state once.

Fixes:

- Taking a hunk, saving an attachment, a status poll with a large git
  config file, and reading a stored history version no longer load a
  whole file of any size into memory.
- On Windows, an update stopped between its two renames is finished,
  or the old program put back, on the next start.
- A commit stopped partway no longer leaves a file staged back to its
  old content.
- A worktree Flockdeck stopped while creating is still Flockdeck's, and
  discards as usual.
- The main folder's git log and stashes refresh after a commit, stash
  or drop.
- A clock set forward and back deletes no discarded work or local
  history; something past its age goes only after two checks 12 hours
  apart.
- Waking from sleep marks no session stuck, and a usage limit that
  reset during sleep ends on waking.
- On macOS, a file with a decomposed accented name is listed as git
  names it.
- On Windows, a device name such as CON or NUL is refused as one.
- A device announcing a large message no longer reserves 1 MB for it;
  memory grows with what arrives.

Performance:

- The desktop window's first load is 141.5 to 134.1 KB compressed.
- In a repository of 100,000 files and 5,000 branches: the tree's
  first level 4.7 s to 18 ms, branches 2.1 s to 0.3 s, find in files
  32.6 s to 2.2 s, and the worktree forecast finishes.

## v1.0.35 (15 December 2026)

Search:

- Find in files and Replace in files say what they search, and that
  ignored, binary and linked files are not searched; in a worktree
  they say so.
- A pattern that is not valid is described as typed, in plain words.
- Find in files results are grouped by file with match counts, and the
  arrow keys move across files.
- The phone's text search in Files has the scope line, the grouping
  and the cap message.

Git:

- Checking out with uncommitted changes asks first: Bring them, Stash
  and check out, or Cancel.
- A branch checked out in an agent's worktree gets a plain message
  for switching and deleting.
- Merges in the log read "Merge of 2 branches".
- "Compare these two" on two commits picked in the git log, on the
  desk and the phone, Watch devices included (protocol minor 16).
- Discarding a worktree first keeps its uncommitted files as a commit,
  named in the audit log and kept for 30 days; if that fails, nothing
  is discarded.
- Shelving reverts only files that did not change while it shelved,
  and names any it left (protocol minor 17). It hashes files in
  pieces, so a very large file no longer costs its size in memory.
- Restore from local history has Undo, refused if the file was
  written since.

Terminal:

- A large paste goes in pieces, one at a time, waiting for a slow
  reader, and over 100,000 characters asks first.
- Find past 1,000 matches says to narrow the search, and no match says
  how many lines were searched.

Review:

- Scrolling down a long branch diff draws the files below.
- Uncommitted changes are drawn as you scroll.
- Files over 1,000 lines are folded, with Show its lines.

Accessibility:

- At 200% zoom or in a narrow window, the toolbar shortens names so
  New session stays on screen.
- In a contrast theme, lines picked for a comment, a chosen control's
  focus ring, and the compare's changed lines and words stay visible.

Fixes:

- A second click or key before a button showed busy no longer runs
  its action twice.
- A busy button counts seconds after 5 s ("Merging... 7 s").
- Team says "Loading the team..." while it reads, not "No helpers yet".
- On Windows, renames, deletes, discards, dropping a shelf, removing
  a worktree folder and git staging wait up to a second for a file
  another program holds, then name the likely cause.
- A panic in background work no longer ends the host: the watchers,
  stuck detection, update checks, the relay and language servers
  restart, and the doctor's Background work check names any that
  stopped for good.
- A session whose screen can no longer be followed says so.
- Ending a session says a queued prompt is not sent.
- A branch name check git did not answer no longer reads as "not a
  branch name".
- An ended session no longer stays listed when several end close
  together.
- An older answer arriving last no longer wins for a reloaded open
  file, the git status (which could close diff tabs), usage, or the
  phone Start's branch suggestion.
- A JavaScript debug session whose program ends quickly ends with its
  exit code.

Performance:

- The phone redraws far less while sessions stream (a session's
  screen 9,000 to 900 renders in the test).
- A key typed in a terminal no longer lays the page out again before
  it is sent (50 keys: 52 measures before, 3 after).
- With no window open, Flockdeck wakes 6 times a minute instead of
  119: file, ref and relay watching wait for a window, and the
  language-server sweep runs only while a server does.

Protocol:

- A refusal carries a reason (watch_only, at_machine, not_repo) at
  minor 18, so the window no longer reads the machine's words.

## v1.0.34 (15 December 2026)

Local models:

- Cancel download on the desk, the phone and in Settings (protocol
  minor 15).
- A download is checked against the disk's free space and the GPU's
  memory before the rest comes down.
- A disk that fills during a download says so.
- Ollama stopping mid-turn is started again for its sessions, once a
  minute at most.
- The desk's Team shows a helper's provider badge.

Flockdeck Remote:

- Machine-only refusals say "Only a window on <machine> itself can do
  this".
- A save made as the connection drops is saved once it is back.
- Remote tabs are titled "<machine> · Flockdeck".
- The Remote chip says on hover that clicking it leaves.

Settings:

- "Restore this page's defaults" on General, Editor and Terminal,
  with Undo.
- Settings search finds settings by what they do ("blink", "parameter
  names", "lost phone", "release notes").
- A provider's edit form says only new sessions get the change, and
  that Flockdeck's Ollama server keeps its settings until its
  sessions end.

Fixes:

- When git does not answer, the forecast, merge order and merge
  preview say they couldn't read it, not "no conflicts".
- A helper whose base commit cannot be read is not started.
- An uncounted push is no longer read as nothing to push.
- A shelve stops before taking anything when it cannot read the
  repository's first commits.

Performance:

- Sessions redraws only the rows that change (4,524 to 1,124 renders).
- Team no longer redraws on unrelated events (820 to 20).

## v1.0.33 (15 December 2026)

Helpers:

- At the helper limit, Team names the finished helpers to end, with
  "End N finished helpers".
- End per helper in Team on the desk, and each helper's cost.
- The host sends the helper limits (protocol minor 14); the computer's
  8 is shown when it is the one reached.
- A lead's tab and phone screen name a helper waiting on you.
- A held finished-turn push goes only if that session is still at rest.

Review:

- Comments are numbered, and the session is asked which it changed.
- The comments bar says what the session does with them, and resolves
  the open comments on changed lines in one.
- Next changed steps through files changed since viewed.

Fixes:

- After one slow poll, file changes are reported within 10 s, not 48 s.

Security:

- Scratch folders a stopped host left behind are removed at start.

## v1.0.32 (15 December 2026)

Search:

- Git's actions, found by their synonyms too (save, sync, history,
  switch).
- Actions that cannot run now are dimmed, with why.
- The last 20 actions chosen come first.
- Keyboard shortcuts lists every key, Find in terminal among them.

Git repositories:

- Create a git repository in Changes and the phone's Review (protocol
  minor 12).
- Worktrees in a folder without git says what it needs, not git's
  error.
- With nothing committed, a new session works in the project folder
  and says why.
- A repository a stopped git left locked offers Unlock, for an Owner,
  when no git is running (protocol minor 13).
- A full disk gives a plain message.
- git's "Permission denied" names the path and says to check its
  permissions.
- Configuration edits are seen at once, not after a 2 s cache.

Sessions:

- New session's first message and Ask for changes survive a restart.
- A session on screen that waits or finishes is told to screen
  readers, with no notice.
- A helper's turn end is told and pushed only if it is still finished
  20 s later, and taken back if it works again: 15 notices and pushes
  instead of 40 for five helpers over an hour.
- A finished helper is no longer reported as changing no files on a
  busy machine: each git run reading its changes has its own limit,
  not one shared 3 s.

Performance:

- Later pages of a long conversation in 30 ms instead of about 300.
- Transcript search parses only lines that may match.
- Windows share one worktree list read.
- Repeat forecasts run 5 merge-trees instead of 50.

## v1.0.31 (15 December 2026)

Commits:

- A partly staged checked file commits only its staged parts:
  "Commit staged parts", with "Commit whole files" beside it (protocol
  minor 11). Against an older host a note says the file goes whole.
- The commit message being written is kept per checkout until
  committed or cleared.
- A first line over 72 characters is pointed out.
- The commit box names a session working in that checkout.
- It also names a session that wrote a checked file in the last
  5 minutes, even once idle (protocol minor 10).

Merges:

- A merge blocked by the project folder offers "Show changes in
  <branch>".
- A rebase stopped on conflicts opens the worktree's Changes at its
  first conflict.

Phone:

- "Stage hunks" in Review.
- Undo last commit... in Review.
- Over the relay, terminals not on screen take no output; on show the
  latest comes after "[Skipped ahead to the latest output]" (3 MB to
  768 KB in the test).
- A network change or wake sends one connection check, not three.

Performance:

- The phone reads git status only in Review.
- The desk reads git status at most every 2 s while changes keep
  coming: 99 git runs a minute instead of 270 with three agents.
- Entry 35.1 to 33.2 KB, phone first load 50.7 to 49.5 KB.

## v1.0.30 (15 December 2026)

Phone:

- A relay the phone cannot reach says "Cannot reach Flockdeck Remote"
  and to check this device is online, not that the desktop is away.
- After two minutes of refusals, it says what to do if the desktop was
  signed out, had remote access turned off, or removed this device.
- "Last seen" gives the day when it was not today.
- A cut-short pairing link says to copy all of it or make a new one
  with Pair a device.

Settings:

- Switches say "On by default." or "Off by default."; the default
  accent is marked "(default)".
- The TODO words and js-debug path say what saving did; Use the PATH
  resets the js-debug path.

Terminal:

- Ctrl+Shift+F (Cmd+F) opens Find on the terminal in focus.
- With Screen reader mode off, the terminal says where to turn it on.

Performance:

- Entry 42.2 to 35.1 KB, the phone's first load 53.8 to 50.7 KB.
- Finished file, diff, history and search streams are closed: 300 held
  after 60 project opens, now none.

## v1.0.29 (15 December 2026)

Reviews:

- A review over 1,500 lines draws files as they come near: 1,000 files
  open in 0.7 s instead of 3.4 s. Ctrl+F draws it all.
- Comments follow moved lines and are outdated only when their lines
  change; a draft on a file that left the change is listed as outdated.
- Previous comment and Next comment, with "Comment N of M", and
  Alt+Shift+Down and Alt+Shift+Up, on the computer and the phone.

Starting up:

- Folders of repositories resolve without git: a 20-project first
  screen in about 800 ms instead of about 950 ms, 22 git runs from 30.
- The local window retries its host at 0.25, 0.5 and 1 s after a
  restart, not 1, 2 and 4 s.

Errors:

- Host faults say "Something went wrong on <machine>. Try again." and
  where the log has the error, across files, search, sessions, git,
  review, settings, pairing and the debugger; a Watch device's refusal
  says it needs an Owner device.

Fixes:

- GIT_DIR, GIT_WORK_TREE and GIT_COMMON_DIR from the host's own
  environment no longer send its git to another repository.

Security:

- A connection with no hello within 30 s is closed, and a stream opened
  as its connection ends no longer holds it (protocol minor 9).
- Windows file names with < > " | ? * or control characters are refused.

## v1.0.28 (15 December 2026)

Permission mode:

- Starts on "Your setting (recommended)", with More modes for the rest;
  modes named in words, with what Claude Code does.

Notifications:

- No phone push while an Owner window has the focus: held 30 s and
  dropped if handled (protocol minor 8).
- Browser notifications, and the desktop app's on macOS and Linux,
  close once the session is answered.

Performance:

- Marking a file viewed in a 1,000-file review: 23,000 renders and
  185 ms to 11 and 7 ms.
- Typing in a 50,000-line file no longer rereads or re-encodes it at
  each key.
- 3,000 sessions ordered in 0.5 ms, from 45 ms.
- Merge preview 23 to 17 git runs, branch summary 9 to 7; a merge
  reads its summary once.

Merging safely:

- A merge refuses if the project checkout moved since the summary.
- The disk merge refuses texts that already hold conflict markers.

Keyboard and screen readers:

- The editor tells a screen reader how to leave it: Escape, then Tab,
  or F6.
- Focus rings show on picked diff lines and the accent swatch.

Fixes:

- Helpers indent two steps at most in Sessions.
- A Node debug run's end carries the exit code.
- A damaged window size file is ignored.

## v1.0.27 (15 December 2026)

Files changed on disk:

- "Changed on disk" has Merge: a three-way merge with the text as
  opened, the merge view for clashing lines, and saving refused until
  Done.
- Use disk version has Undo.

Files an agent moves:

- An open file with nothing unsaved follows a rename to its new path.
- One with unsaved edits says "Moved on disk" and where, with Follow it
  there.
- A delete and a new file with the same text within 3 s are paired as a
  rename.

New session:

- Role says what a role is; one that can start helpers starts a team in
  the project folder, on the computer too.
- Effort says what it changes, on the computer and the phone.

Long-running hosts:

- Forgotten projects' checks, test runs and debugger state are
  forgotten too, so state files and memory stop growing.

Performance:

- First load: phone 55.6 to 52.6 KB, entry 44.4 to 41.6 KB.

## v1.0.26 (15 December 2026)

Team:

- A running session's detail in Team has a message box; what is sent is
  typed in once it waits at its prompt.
- An ended manager says its helpers are still at work and their answers
  kept for when it is resumed, not "waiting on" them.
- A closed manager stays in the tree as "A closed session", with its
  helpers and their answers.

Phone:

- Team is in the session list before any helper exists, and its Start
  a team opens Start with the manager role chosen.
- A helper's row in the team has the message box and End.
- Choosing a role that can start helpers on Start says it starts a team
  and turns New worktree off.

Phone accessibility:

- Notices that a session needs you are read reliably by VoiceOver and
  TalkBack.
- Under forced colours, chosen filters, tabs and rows use the system
  highlight, and the state dots stay distinct.
- Line heights grow with the text size; the landscape title has room.
- Team helpers are read with who started them.

Desktop app:

- The window opens where and as it was, also after a restart, on a
  screen that is still there; before, always 1440 by 900.
- The first close notifies "Flockdeck is still running" in the tray, or
  the menu bar on a Mac, once.
- A host that did not start shows "Flockdeck's host did not start" with
  the error, and that the app keeps trying.

Windows:

- OneDrive and other cloud files are read as files; search, folder
  compare and history snapshots pass over online-only ones.
- A folder past 258 characters, where Windows starts no program, says
  so with the length and to move the project.

## v1.0.25 (15 December 2026)

Out of Claude usage:

- The notice offers Download model, with progress, for a local provider
  whose model is missing, and Continue waits for it.
- Wait says when the usage resets and to send a message then, with
  Continue elsewhere instead.
- Moving a session asks first when memory is low, with Start anyway.
- Refusals say to move or start the session again, by what was done;
  ollama.com is a link.

Git:

- Every git command runs with English messages, so failures are
  explained in any locale.
- S, U and R stage, unstage and revert the hunk Ctrl+F7 reached.

Team and roles:

- A session with helpers still at work says "waiting on" them.
- The role dialog explains "Can start helpers" and the briefing.

Settings:

- Each settings list marks its default.

Desktop app:

- Links to other sites and terminal links open in the system browser.

Phone:

- Files search finds names on the host (protocol minor 7).

Windows:

- Saves and the merge's marker rewrite wait while a scanner holds the
  file.
- No handle left open per terminal or session: 4,331 after 2,000
  rounds before, about 340 throughout now.

## v1.0.24 (15 December 2026)

Damaged settings files:

- A file the host moves aside shows an Owner window a notice of what
  was reset and where the old file is, with Open folder on the computer
  and Dismiss. It outlives a restart until dismissed.
- `flockdeck doctor` warns about each file moved aside.
- commits.json and the desktop app's notification settings are kept
  aside when damaged, not written over.

Search:

- Find in files reads only the tracked files git grep names. On 100,000
  files, a text in none takes 20 s instead of 46-72 s, and a rare
  text's first hit 0.2 s instead of 5.9 s.
- Search filters files on the host as you type and reaches every file
  (protocol minor 7). On 105,000 files it stopped at 28,872 names after
  5 s; now 0.2 s to the first names and 60-140 ms a query after the
  first.

Debug, Problems and Tests:

- Copy frame and Copy stack in a frame's menu.
- Go to the problem and Copy problem in a problem's menu; a long
  message shows whole on hover.
- Run again, Go to the test and Copy name in a test's menu.

Run configurations and TODO:

- Save as new, when editing a run configuration.
- A filter in the TODO view, by words of the items or their files.

Git:

- A failed push or pull names the cause and the next step; Pull, then
  push only for a push refused for being behind.
- A checkout git refuses over changes offers Stash and check out.
- Ctrl+Enter in the changed files moves to the commit message.

Phone:

- A card's own answer, deny reason and words for several questions are
  kept through a reload.
- A computer that does not answer says to check it is on, awake and
  online, and that the page is still trying.

## v1.0.23 (15 December 2026)

Getting started:

- Search finds Claude's sign-in by "sign in", "log in" and "login", the
  project's model and provider by "default model" and "default
  provider", starting at sign-in by "start at login", and system
  notifications by "sound" and "do not disturb".
- A Claude Code too old to run has Update Claude Code on its banner,
  which runs the update in a shell in the dock. The phone still names
  the command.
- Verifying a phone moves on to Make it an Owner; Cancel leaves it
  Watch.

Phone:

- Several questions, and multi-select questions, are answered on the
  phone as one form; Send answers waits for every question. Protocol
  minor 6; an older host says to update it.
- A session's cards sit at the bottom of the screen, in reach of the
  thumb.
- A merge from the branch screen that stops on conflicts opens the first
  file over the branch, with Back to the branch.
- The phone's first load goes from 60.0 to 53.6 KB compressed, as its
  dialogs and notices load when first needed.

After an update:

- A window shown again after an update offers Reload, once a page. It
  never reloads by itself.

Worktrees and helpers:

- Removing the worktree after a merge ends the helpers in it that have
  finished their turn, and names them first.
- The status bar counts the worktrees Flockdeck made that no session
  runs in, and opens Worktrees.
- A predicted clash with the project folder's branch says to rebase
  the worktree onto it, not to merge one first.
- A merge stopped on conflicts offers Ask to resolve and Abort merge on
  its card, on the computer and the phone.

Performance:

- Find in files opens each folder once. On 100,000 files, reading every
  file goes from 2 min 7 s to 1 min 19 s, and a search allocates about
  205 MB along the way instead of 820 MB.

Fixes:

- Changes past 10,000 changed files says there are too many to list and
  to commit or ignore some, not that the answer is too large to send.
- "permission denied" from the host says Flockdeck is not allowed, and
  to check the permissions; resuming an open conversation says to
  switch to it in Sessions.

## v1.0.22 (15 December 2026)

Security:

- Built with Go 1.27.5, which fixes known problems in the HTTP,
  TLS, certificate, JSON and HTML template code Flockdeck uses.

Phone:

- More has the project's provider and model for new sessions and a row
  per role that opens the role's, for an Owner device. A Watch device
  sees them and why it can't change them.

Empty lists:

- The git log, Problems, TODO items, the file structure, the audit log
  and the conversation search, left empty by a filter or search, offer
  Clear filters, Show every kind, Show the whole project, Clear filter
  or Clear search.
- Empty Stashes, checks and project history say what fills them.
- The phone's Review without git says sessions and files still work.

Notifications:

- A waiting notice says what the session needs in words, not the tool.
- No push about a session on screen in an Owner window or on the
  machine, of any kind.
- The desktop app's notice, badge and tray count a session out of
  Claude usage.
- Tapping an out-of-usage push opens the session.
- Helpers finishing within 8 s sound the desktop app's notice once.

Performance:

- A window hidden for 10 s names only the events it shows, draws no
  views, writes no terminal output and stops its clocks; shown again, it
  reads everything in one round trip. With 10 busy sessions, hidden
  requests go from 54 a minute to none and renders from about 13,000 to
  none.
- The channel module no longer changes with the API, so after most
  updates a phone downloads about 80 KB instead of 1.9 MB.
- The phone's first load is 59.7 KB.

macOS:

- A session's processes are listed from the kernel, so End reaches jobs
  a closed pane's shell left behind.

Accessibility:

- Secondary text on a selected row has enough contrast to read.
- A screen reader hears a session's state once, not every tool it
  runs.

Fixes:

- A session list read keeps a session that started while it waited.

## v1.0.21 (15 December 2026)

First screen:

- The reads any role may make go with hello, a round trip sooner
  (protocol minor 5). On a 100 ms round trip the first screen draws in
  251 ms instead of 377 ms. From an older host they are asked again, and
  a Watch connection sends nothing Owner-only early.

Terminals:

- A terminal's output is sent at most once every 16 ms; the first after
  a quiet spell goes at once.
- A remote viewer more than 128 KiB behind skips to the latest output:
  "[Skipped ahead to the latest output]", then the last 16 KiB.
- A remote first attach replays the last 64 KiB from a line start, after
  "[Earlier output not loaded]" when there was more.
- A remote viewer's terminal stream keeps at most 128 KiB in flight.
- On 1 Mbit at 100 ms, a 5,000-line-a-second build stays 1.7 s behind
  instead of drifting past 20 s, and a busy terminal is live in 0.6 s
  instead of 4.9 s.

Finding things:

- Every action with a key is in the command box with its key, by the
  name its key has.
- Synonyms find actions, such as "kill" for End session and
  "preferences" for Settings.
- Each view's menu for the row in hand is in the command box.
- Help lists F1 and the desktop app's Go to line key.
- Buttons with a key show it on hover.

Phone:

- More has All settings, which opens the desktop layout's Settings.
- A Watch phone's More says what only an Owner device can do.

## v1.0.20 (15 December 2026)

Security:

- On macOS the process table is read from ps. The check that keeps
  pairing links and join codes out of Flockdeck's own terminals walks it,
  and before found nothing there, so a session could print a link and
  read it.

Stuck sessions:

- A working session with no terminal output, no hook events and an idle
  process tree for 7 minutes is marked "may be stuck", with Restart and
  End on its tab and the phone.
- After 10 minutes it is under Needs you in the tray, counted in the
  badge, and pushed as a session that waits.
- Any sign of life takes the mark away. It never acts on its own.

Plain errors:

- Go's url, exec, path, deadline, EOF and JSON errors are rewritten with
  a next step, and a URL is named by its host only.
- An internal fault says to try again and names its entry in the host
  log.

Local models:

- Each Ollama refusal says its fix.
- The Ollama form says where a model name comes from and that a longer
  context needs more GPU memory.
- Download model stays primary after a failed download.
- A download is announced once to screen readers.
- Move back tries every session and names each refusal.
- The out-of-usage button names the provider picked.

Diff navigation:

- Ctrl+F7 and Alt+Down say which change or file they reached, of how
  many, and Review says when there is no more that way.
- The phone has Previous and Next change and file under an open diff in
  Review, grouped Review included.

Performance:

- The phone's first load is 58.8 KB, down from 60.3 KB, and the entry
  chunk 41.6 KB, down from 45.4 KB. Panes, tab layouts and dock shells
  load only with the desktop window.
- Editors and the status bar redraw only for their own diagnostics: 32
  renders instead of 900 for 100 events. A burst of diagnostics applies
  as one change: 3,000 files in 79 ms instead of 4.1 s.
- Review counts a diff's hunks once.

macOS:

- Session CPU and memory and the stuck detector read process trees from
  one ps run.
- Ending a debug session ends the adapter and the program.

Fixes:

- A merge whose worktree removal failed says it merged.
- A refused hunk action is forgotten.
- Rename project closes on success.
- A usage-limited session counts as waiting everywhere.
- Test runs and debug sessions started together no longer leak one.
- A crashed debug adapter ends the session saying so.
- Controlled folder access is named when it blocks a save.
- An env file with a byte order mark is read.

## v1.0.19 (15 December 2026)

Pairing by email:

- A device added by email is told at once to every Owner device with push
  on, whatever its push switches say. The push carries no content; a tap
  opens the phone's device list.
- The desktop app shows a system notification, "A device was added by
  email", and the window's notice names the device and offers Remove.
- Settings > Devices marks it "added by email" until someone at the
  computer compares its safety code and confirms it with Confirm.... It
  stays Watch, and a device can't confirm another.
- A browser paired by email lists the desktop as unconfirmed until the
  person says the safety codes match.
- `flockdeck remote notices` says "was added by email".

Remote:

- A client names the events it reads, and the host sends it only those.
  The phone no longer gets diagnostics, debugger state, runs, tests,
  templates and the like until a view that reads them opens.
- A phone that reconnects gets a changed list as a patch against the copy
  it kept. A git status of 10,000 changes takes 106 bytes instead of
  770 KB.
- A session's changes leave out its touched files until the list grows,
  and usage updates go out at most once a second.
- An event sent before a client named it is held for 10 s and sent when
  it does.
- Frames queued together go over a tunnel in one write.
- The phone's first load is 60 KB, down from 65 KB.

Performance:

- Session views draw again only when their own session changes.
- The command box, the first-project page and the usage popover load the
  first time they show.
- Claude Code 2.1.345 and later post hook events to the host instead of
  starting a process for each.
- Earlier conversations keep their titles and read a transcript again only
  when it changes.
- sessions.json is written at most every 300 ms, outside the session
  manager's lock.
- Callers asking for a checkout's git status at once share one run. After
  a slow status in a checkout whose sessions are all idle, the host
  refreshes its index once.

First run:

- A Claude Code older than 2.1.269 shows a banner on the first screen,
  New session and the phone's Start, saying to run claude update.
- No git on PATH says to install git.
- Check again says to restart Flockdeck if Claude Code is still not
  found after an install.
- Pair a device opens Remote and account while remote access is off, and
  the first screen links to it.
- Turning remote access on opens the relay's page.
- The Remote page has Pair a device once remote access is on, and Devices
  shows a banner with Remote and account while it is off.

Phone:

- A permission push opens the session on its card even when requests
  arrive after sessions.
- Find a session from five sessions up.
- Queue says Queueing..., and Send waits for it.
- A card whose answer was cut off by a reconnect can be answered again.
- A long diff flows in the page with lines wrapped and a sticky file row.
- Start always offers Role.

Fixes:

- New session waits for an attached image to upload before it starts.
  Attach image and the phone's Attach photo say Uploading... until the
  picture is in Claude's input.
- The phone's Interrupt is dimmed while Claude is not working.
- Rewording a commit whose whole message could not be read says so and
  keeps only what is shown, and reword reads it again when chosen again.
- The phone's Changes says why a diff could not be read.
- The phone's Sessions, narrowed to a project with none, says so and
  starts New session in that project.
- New session says that Ctrl+Enter (Cmd+Enter on a Mac) starts it.
- A session's header wraps in a narrow tab.
- The audit log filters by every action the host writes, grouped by kind,
  and each line is in words.
- New session and the phone's Start are dimmed with the host's refusal
  before Start is pressed.
- Forget on the remote page says why it failed.
- The API key dialog says when the key applies.
- Ctrl+Enter in Ask for changes sends the request.
- Status regions stay on the page so screen readers read them, a terminal
  says that F6 leaves it, and a switch that can't be changed stays
  focusable with its reason.
- Sessions that end together start again one at a time, each after a
  memory check.
- A failed restart or provider move closes the old process's requests.
- A session whose folder is gone says so.
- The install scripts refuse a mirror that isn't https.
- Product text writes Settings > Devices and the like.

## v1.0.18 (14 December 2026)

Providers:

- Settings has a Providers page. A provider is a server Claude Code runs
  against in place of Anthropic: an Anthropic-compatible service, or a
  local Ollama. Its token is kept on the host and not shown again, and
  Test says whether the server answers.
- A new session, a role and a project can each name a provider. The
  session's choice comes first, then the role's, then the project's. On
  another provider the model is typed by name, with the models its server
  lists offered as you type. A session on a server that does not answer is
  refused with the reason.
- Sessions on another provider show its name in the Sessions list and the
  session's header. A session that starts a helper can name the provider
  it runs on.
- Flockdeck runs Ollama for a local provider on a port of its own, loads
  the model only when it fits in GPU memory, and stops the server once its
  sessions have ended and it has been idle a while. The Providers page and
  New session show what the server is doing, and Download model fetches
  the model when you click it.
- A provider that a project or role names can't be removed until they
  name another one. Sessions on another provider don't need Claude Code
  signed in to Anthropic.
- A session whose turn stops because Claude's usage limit or credit has
  run out shows that, with the reset time when Flockdeck knows it. It
  offers Continue locally, which starts the session again on another
  provider and resumes its conversation, and Wait. Nothing moves on its
  own. Once the limit resets, Sessions offers to move those sessions back
  to Anthropic.
- New session warns before starting on Anthropic while its limit is
  reached. A status line window at 100% counts as well.
- Push has a new kind, Out of Claude usage, on by default.
- A helper that runs out reports to the session that started it, with
  what ran out and when it resets. Desktop notices say so too.
- On an API key a rate limit is a short 429, not a used-up limit, so the
  session is not marked as out of usage.
- The phone shows a session that ran out, offers Continue locally and
  Wait, warns on Start, and offers the way back once the limit resets.
- A session that ran out is still marked so after Flockdeck restarts,
  until the limit resets.
- Every window shows the same provider list, and a change made in one
  reaches the others.

Remote:

- The browser client asks the browser to keep its paired desktops, so the
  browser does not clear them to free space.

## v1.0.17 (14 December 2026)

Review and merge:

- A worktree Flockdeck made that is kept for its work, commits not merged
  or changes not committed, can be discarded from its merge card, its row in Worktrees and
  the phone's Review. The confirmation names the branch, counts the commits
  and files that go, says the work is deleted, and names the sessions that
  end first. Discarding is the owner's. A worktree made by hand is never
  discarded, as its branch may live on.
- A merge card that predicts conflicts offers to ask the session that made
  the branch to resolve them: it queues a prompt to rebase onto the branch
  merged into and resolve the conflicts in its own worktree.
- Removing a worktree after its merge reads it again first, so a merge just
  made no longer leaves it kept as not merged.
- After a merge that conflicts, the merge card lists each conflicting file
  with Open.
- The review diff can hide whitespace changes. Files changed only in
  whitespace are then not listed, and undo and line comments wait until
  whitespace is shown again. The choice is kept on the device.
- A worktree set's merge card has Merge all, which merges each repository's
  branch into its own project folder after one confirmation, and stops at
  the first that fails. A set with a branch that is blocked or would
  conflict is merged card by card.
- The files in a branch's summary, on the desk and the phone, open the
  review diff at that file.

## v1.0.16 (13 December 2026)

Sessions:

- A session whose Claude Code ends unexpectedly, as a crash or a killed
  process does, starts again by itself, resuming its conversation, and its
  notice says why. One that keeps ending is left stopped after three starts
  in ten minutes, and says so. Ending Claude Code with /exit leaves the
  session stopped, as before.
- While Flockdeck starts sessions again after a restart, each session about
  to start again says "starting again", in place of the terminal on the desk and the phone,
  and is listed with the working sessions on the desk and the phone, in
  place of offering Resume.
- A session in a folder reached through a symbolic link resumes its
  conversation, and Earlier, Read and search find that folder's
  conversations.
- The Sessions list can group sessions by state as well as by project:
  Waiting first, the one that has waited longest at the top, pinned or not,
  then Working, Idle and Finished, each with pinned sessions first. Each row then names its project, and the choice is
  kept in the window.
- Filtering the Sessions list matches a project's name, so typing it shows
  that project's sessions.
- Needs you names the project and folder of each waiting session, so two
  sessions with the same name in different projects are told apart.
- Restarting a session that is waiting for an answer says the question goes
  unanswered, where it said Claude was working.
- In a browser, the tab's title starts with how many sessions are waiting,
  such as (2) Flockdeck.
- Read opens an earlier conversation in a tab without resuming it: what you
  and Claude said, under a heading for each turn, with the tools Claude
  used. A long conversation loads a page at a time as you scroll. Resume,
  Fork and Export are at the top, and Open session once a session holds it.
  Read is in Earlier, in its search results and in Session info.
- Session info's earlier conversations have Fork and Export as well as
  Resume.
- A waiting session's row says how long it has waited, such as "waiting:
  question, 4 min ago", as Needs you does. The rows and Needs you move on
  together.
- Next session (Alt+Shift+J) goes through the sessions in the list's order
  when it is grouped by state.
- The Sessions button, Next waiting, the tab's title and the app's badge
  show the same number of waiting sessions. A session of a closed project
  counts, and Next waiting reaches it once no other session waits.
- Fold all and Unfold all fold every group of the Sessions list at once.
- On the desktop, Interrupt is dimmed while Claude is not working, and says
  so.

Worktrees:

- In a folder of repositories, New session and the phone's Start can tick
  other repositories under Also work in. The session starts with one branch
  in each, in a worktree set, and each repository's branch is reviewed and
  merged on its own.
- A worktree in a worktree set is named by the set's folder and its
  repository in Worktrees, in Review on the phone and in what removing it
  asks and says, so it does not read as the repository itself.
- A session's worktrees in a set are listed in the order of their
  repositories' paths, as a helper's are.

Phone:

- Read in Start's Earlier opens a conversation over the list, a page at a
  time, with Resume, Fork and Export, as on the desk. A Watch device is not
  offered it.
- With several projects listed together, each session's line starts with
  its project's name, such as "orchard: asked a question".
- The phone's Sessions tab counts waiting sessions as the desk does,
  including one in a closed project, and its waited times move with the
  desk's.

## v1.0.15 (13 December 2026)

Sessions:

- After installing Claude Code with its installer, Check again finds it
  without restarting Flockdeck: the installer's folder, ~/.local/bin, is
  looked in when Claude Code is not on the PATH Flockdeck started with.
- A project with no sessions says what would stop the first one, such as
  Claude Code not signed in, with Sign in and Check again, before New
  session is pressed.
- A project with no sessions offers Resume only when it has an earlier
  conversation to resume.
- The notice that a session is waiting for you stays until it is dismissed
  or the session no longer waits, so there is time to reach it with F6 or
  a screen reader.
- Filtering the session list says how many sessions are shown, and a search
  of earlier conversations says how many it found, to a screen reader.
- A session's terminal input is named by its session, and a dock shell's by
  its tab, so a screen reader tells them apart.
- A notice with Open or Review stays until it is dismissed, as the waiting
  notice does.
- The merge card reads out when a merge becomes blocked or would conflict.
- A review reads out the viewed count when you mark a file, and no longer
  each time the diff changes.
- The focus ring is white on every selected fill: tree rows, changes,
  Search results, debug frames, Settings' current page and picked line
  numbers.
- On the first screen, Connect to another machine says it opens
  app.flockdeck.ai in your browser.
- When starting a session would leave less than 1.5 GB of memory free,
  Flockdeck says how much is free and about how much a Claude Code
  session uses, measured from the sessions running, and starts it only
  if you choose Start anyway. Opening or forking an earlier conversation
  asks the same, on the desk, the phone and a remote device. Turn it off
  in Settings, General: Ask before starting a session when memory is low.
- A window keeps the terminals of the eight sessions or shells shown last
  that are not on screen now, with their scrollback. One shown before
  them opens again with its recent output, so a window that has shown
  many sessions over a day holds a fixed amount of memory.

Team and helpers:

- Team lists each helper waiting for an answer with Start helper and
  Refuse beside it, on the desktop and on the phone, so several can be
  answered in any order.
- A helper that ended without an answer reads "stopped without an answer"
  in Team, and the summary counts it as stopped, not finished.
- Each answer a helper returned has Open session and Review branch beside
  it, under the session that started it.
- In the Team window, a helper that has ended opens in the team tab,
  picked, with what it returned.
- A node in Team has its session's menu on right-click: Rename, Session
  info, Review its branch, Merge its branch and the rest.
- In the dialog that asks to start a helper, Esc and the new Later button
  leave it waiting in Team. A helper is only refused with Refuse.
- With two or more helpers waiting, the dialog and Team have Start all and
  Refuse all, which list the helpers and ask once before answering them.
- Send to the manager now, beside answers waiting to be read, gives the
  session its helpers' answers as soon as it waits at its prompt, rather
  than at its next turn.
- Team has Next finished, which opens the review of each finished
  helper's branch in turn and says which of them is under review.

Editor and changes:

- On a computer short of memory, a git command that could not start is
  started once more a moment later, so a listing or a status is not left
  incomplete.

Review and merge:

- Confirm merge lists the commits the merge takes in, newest first.
- Review comments go to the session's queue, after any prompt queued
  there, so they can be sent while Claude works or asks a question. The
  host types them once Claude waits at its prompt.
- With no conflicting file left, a merge under way has Commit merge, which
  commits it with git's message, and resolving the last conflicting file
  offers it too.
- A merge that would conflict offers Rebase onto the branch first, so the
  conflicts are resolved in the worktree, not the project folder.
- In a review diff, a binary file and a rename with nothing else changed
  say so in place of lines.
- The merge card of a worktree in a worktree set names the set's other
  repositories, each merged on its own card.
- A session in the project folder has Review its changes in its menu, as
  one in its own worktree has Review its branch, when the folder is a
  repository. Opening a review puts the focus on its first change.
- A file too large to show that is outside the checkout, in a project
  folder inside a larger repository, opens in Compare at the two commits.
- A file marked viewed that has changed since reads "Changed since viewed",
  and the count of files viewed says how many have.
- The desktop window's first load is 133 KB, down from 150 KB: tool
  windows and tabs that are not open at first load their code when opened.

Running and testing:

- The Debug view lists the project's breakpoints, before and during a
  debug session. A breakpoint opens its line, and Delete or its x removes
  it.
- While a program runs, the Debug view says how many breakpoints it can
  stop at, and with none, how to set one.
- Watches can be added before the program stops, and are read at the next
  stop.
- A watch whose value changed since the last stop is marked, and a screen
  reader is told.
- With nothing debugged or tested yet, the Debug and Tests views have a
  Run configurations button.
- The run configuration dialog says, as the command is typed, whether it
  can also run in the test runner and be debugged.
- The run configuration dialog's folder field is now "Folder to run in,
  inside the checkout".
- The Tests view's Rerun on save says why it is off on a Watch device.

Settings:

- Search in Settings opens the page on the setting it found, marks it a
  moment, and puts the focus on it.
- Search in Settings also finds a setting by other words for it: theme
  finds Accent, keybindings finds Keyboard shortcuts, and format on save
  finds the project's reformat setting.
- General and Live templates say they are kept for every project, and This
  project says it is kept for that project alone.
- Settings has Editor, Terminal and Keys pages of their own, taken out of
  General, which keeps Appearance, Layout, Startup, Sessions and Local
  history.
- Search in Settings finds a keyboard shortcut by its action, such as Go
  to symbol, and opens Keys on its row. Each setting found is its own link
  under its page, up to four, with how many more.
- This project, with no project open, has Open a project.
- A search in Settings says how many pages and settings it found, and
  that Enter opens the first, to a screen reader.
- Updates says why when the version cannot be read, with Try again, in
  place of loading until the page is closed.
- Model for new sessions says what Claude's own default is, and that
  sessions already running keep the model they started with.
- Help and logs folds the last lines of the host log under a heading, and
  reads them only once opened.
- General and Terminal say, above them, that the settings kept on this
  device say so, and Layout and Screen reader mode each do.

Editor and terminal:

- A terminal scrolled up from its newest output shows Latest, which goes
  back to it, on the desktop as on the phone.
- Paths in a terminal open at their line in the forms tools print them:
  src/app.ts(12,5) from tsc and MSBuild, File "tool.py", line 40 from
  Python, and Windows paths with backslashes or a drive letter.
- Shells of the same name are told apart in the terminal's tabs, as
  "bash (2)", and a shell tab's menu has Close other shells.
- With text selected, the status bar shows how many characters and lines,
  as "Ln 4, Col 7 (12 chars, 2 lines)", and with more than one caret, how
  many carets.
- Find in files marks the text that matched in each line it lists.
- A terminal's menu has Find in terminal, which searches that terminal.
- A tab's menu has Reopen closed tab, which names the tab it brings back,
  and Search lists the last five closed tabs as Reopen, also with no tab
  open.
- Go to definition, Find usages and the call hierarchy open a file outside
  the project, such as a standard library's source, read only at its line.
- A shell tab's menu has Rename shell. The name shows in every window
  until the shell is closed.
- Match case, Whole word and Regex look the same in Find in files as in
  Replace in files.

Remote:

- A pairing link that cannot reach Flockdeck Remote, or meets a limit,
  says so and to open the link again, instead of saying the link no
  longer works. A desktop that refuses the device, and a pairing that
  expires before it is verified, each say so by the desktop's name.
- Pairing by email says to wait a few minutes when it meets a limit, on
  opening a link as on asking for one, and names Flockdeck Remote rather
  than the relay when it cannot reach it.
- A page open from before an update says to reload when a view it has
  not opened yet cannot load, instead of offering Try again.
- The remote page's own start says so when it cannot load, with Reload
  after an update or Try again otherwise, instead of staying blank.
- With browser storage closed to the remote page, Email me a link no
  longer adds a connection error under the storage message.
- A phone or browser updated before its desktop leaves out what the
  desktop's version does not have. Rename shell and the low-memory
  setting are hidden. A typed answer and a file outside the project say
  to update Flockdeck on the desktop.

Phone:

- The sessions list offers to notify the phone when a session needs an
  answer, until you choose Turn on notifications or Not now. In Safari on
  an iPhone it says to add Flockdeck to the Home Screen first.
- Needs you says how long each session has waited, as "asked a question,
  5 min ago".
- Queue is offered while Claude asks as well as while it works, and reads
  Replace queued when a prompt is already queued.
- A terminal sized by another window has Fit to this window beside the
  note, so a long answer can be read without typing into the session. The
  desktop has it too.
- A drop of a few seconds, as when the phone wakes or changes network,
  shows only in the status line. The band with Retry shows if the drop
  lasts.
- A question card takes an answer of your own beside its choices, as
  Other does in the terminal, and sends it as typed. A question with no
  choices takes one too.
- Start session stays at the bottom of the screen while the form scrolls,
  so it is in reach with the keyboard up.
- Review says at the top how many branches wait to be merged, as "2
  branches to merge", and the line goes to their merge cards.
- In Team, a helper more than two levels down is indented no further and
  says which session started it.

## v1.0.14 (12 December 2026)

Sessions:

- With five or more open sessions, Sessions has All, Waiting, Working and
  Finished, each with its count, and a field that filters by name, folder
  or state. Finished lists sessions whose turn ended and those that exited.
- End finished... ends every finished session the list shows, after one
  confirmation that names them, and names any it could not end.
- A project's heading in Sessions folds its sessions, and says how many it
  has and how many wait. The window keeps which projects are folded.
- A helper is listed under the session that started it, a step in, and
  Next session and Previous session go in that order.
- Sessions that wait or finish within a few seconds of each other share one
  notice, which names them and opens the first, and one entry in
  Notifications. The system notification shows once for them.
- Team says how many helpers wait, work and have finished. Under each
  session, three or more ended helpers fold into one row, which shows them
  and folds them again.
- Pin a session from its menu (Pin session to top), or on the phone from
  its screen, to list it first in Sessions and on the phone's list. Pins
  are shown on every device and kept across restarts.
- Next session and Previous session go through every open session in the
  Sessions list's order, pinned ones first, from a terminal too: Alt+Shift+J
  and Alt+Shift+K, or Cmd+Option+9 and Cmd+Option+8 on a Mac. Both are in
  Search's actions and can be changed in Settings.
- What it did on its branch lists the files the session edited, newest
  first, each with Show diff, which opens the file's diff in the session's
  folder. A session tab links to the list once it has edited more than one
  file, and the phone's Branch page shows the same list, where Show diff
  opens Review on that file.
- Queue prompt, in a session tab's header, the session menu and Search,
  writes the next instruction while Claude works. The host types it into the session once Claude waits at its
  prompt, so it is sent with no window open, and keeps it across restarts.
  A question or permission prompt is never answered with it, and it is
  dropped if the session starts another conversation, by /clear say. The queued
  prompt shows under the header with Clear, and on the phone, Queue next
  to Send does the same while Claude works.
- Search conversations, in Sessions' Earlier list and the phone's Resume,
  finds what you or Claude said in the project's conversations, case aside.
  Each match shows a few lines around the words, marked with who said them.
  A conversation a session holds opens that session; the others offer
  Resume and Fork.
- Export transcript, in a session's menu, and Export on each conversation in
  Earlier and the phone's Resume, save the conversation as a Markdown file
  named after it: what you and Claude said, turn by turn, and the tools
  Claude used.
- A session Flockdeck could not start again after a restart says why on its
  row, in its tab and on the phone: its folder is gone, its project is
  closed, Claude Code was not found, or Claude could not be started.
- A session whose conversation was no longer stored says it started fresh.
- Sessions starting again after a restart no longer wait on one that shows
  Claude's question about trusting a folder; the next one starts at once.
- A session working in its own worktree has Review its branch and Merge
  its branch... in its menu, in Sessions and on its tab.
- Next waiting session says "No session is waiting." when none is, and
  Next session says "No session is open." when none is, instead of doing
  nothing.
- An empty Sessions list says what a session is and how to start one.
- A session from a closed project that cannot be reopened from Sessions
  says to open its folder from Projects.
- Next waiting in Sessions shows how many sessions wait, and is dimmed,
  with the reason, when none does.
- Needs you answers a session's permission prompt in place, with Allow,
  Deny and a reason, as the phone does. A Watch device still has Open.
- Start session's reason for being unavailable is read out with the button
  by a screen reader.
- Start a team instead takes the first message typed for the new session
  into the team's task.

Editor and changes:

- Resolving a conflicting file opens the next one in its place, and says
  when no conflicts are left.
- A merge, rebase or cherry-pick that stopped says how many files still
  conflict, and Resolve next conflict opens the first. Continue waits until
  none is left, and says why.
- In one file's diff, Ctrl+F7 and Ctrl+Shift+F7 (Cmd on a Mac) go from
  change to change, and Alt+Down and Alt+Up open the next or previous
  changed file in the same tab, as in a branch's diff.
- The commit message box names the key that commits, and Amend last commit
  says why it is off.
- Compare branches has Swap, which turns the two branches round.
- In one file's diff, Shift and a click on a line's sign picks every line
  from the last one picked. Down and Up go between the lines that can be
  picked, Space picks one, and Shift+Space picks the range.
- After staging, unstaging or reverting a hunk, Flockdeck says what was done
  and how many hunks are left.
- In Compare branches, the second branch's picker takes the focus once the
  first is picked.
- When Continue applies the last commit of a rebase or cherry-pick, the
  notice offers Edit its message, which opens that commit's message with
  Amend.
- Recent messages has a filter. Enter in it takes the first message left.
- Changes and Worktrees show a project's state sooner after Flockdeck
  starts or a project opens: on Windows, a repository's status is ready in
  about half the time.
- Opening a folder of many repositories keeps the computer responsive:
  Flockdeck runs only as many git commands at a time as the processor
  has cores, and what is on screen goes before background work.
- Shelve and Unshelve put checked files, untracked ones included, or
  single hunks of a diff on a named shelf that Flockdeck keeps for the
  repository, outside it. The Shelf list in Changes brings a shelf back
  with a three-way merge, edits not yet staged included, shows its diff,
  and deletes it. A shelf that merges cleanly goes from the list; one that
  meets conflicts is kept, and its files show as conflicts to resolve.
- Scratch files are notes and snippets that belong to a project but live
  outside its folder and git. Make one in any language from Search or the
  Scratches list at the foot of Files. They open with full editor
  features, with language servers where the language supports loose
  files, and are kept across restarts.
- Completion fetches an item's documentation when you choose it, from
  language servers that send it on request.
- Flockdeck's own keys and sign-in files stay private when a file in a
  project is a hard link to one of them: the editor, search, copy, diffs
  and annotations refuse it.
- Revert, a hard reset, switching branches and taking one side of a
  conflict leave alone a file reached through a junction or a link to a
  folder, and say which file it was.
- Flockdeck runs no git command in a folder whose .git file points to a
  network location, and says why.

Helpers and worktrees:

- When a session asks to start a helper, the question says how many more
  helpers wait for an answer, and where to turn off being asked (Settings,
  This project).
- The merge dialog offers Fast-forward next to Merge when the project's
  branch has not moved since the branch started, which takes the branch's
  commits in as they are, with no merge commit. Its History line says which
  of the two the merge can be.
- Once a branch is merged, its merge card offers Remove worktree..., which
  removes the worktree and its merged branch after the usual confirmation. Remove
  merged, next to Create worktree on the desk and the phone, removes every
  merged worktree with no uncommitted work and no session running in it,
  with its branch, in one step, and names any it could not remove.
- Ask for changes, on a branch's merge card on the desk and the phone,
  sends what to change to the session working in that worktree, a helper
  first. It is queued like Queue prompt: Claude gets it at once if it waits
  at its prompt, or when its turn ends, and a prompt already queued is kept
  ahead of it.
- A helper that finishes is told in the window, and by the browser's
  notification or the desktop app's system notification where that is on,
  also with the desktop app's window closed, even with finished turns left
  untold. A helper with a worktree of its own gets Review on the notice,
  which opens its branch's diff and merge card. "When a helper finishes" in
  Notifications turns this off.
- Two worktrees newly predicted to conflict are told as soon as the
  forecast finds it, while the sessions in them can still change course:
  which branches, in which files, with Worktrees to see the merge order.
  Each pair is told once.
- Each session in the Team page's graph says what it is doing, with the
  tool it is using, and how many files it has edited. A helper with a
  worktree of its own has Review branch next to Open session, which opens
  its branch's diff and merge card.
- The phone's Sessions list has Team above the sessions while there are
  helpers. It lists each project's helpers under the session that started
  them, with what each is doing, the files it has edited, and what finished
  helpers returned. Branch and merge opens a helper's branch with its merge
  card, which a session row's Branch now shows too.
- Push to devices has a Helper done column, on unless turned off, also for
  devices that had push on before: a helper finishing is pushed even with
  Finished off. Tapping the
  notification with nothing waiting opens the helper that has just finished
  on its branch, or the team when several have.
- In a project folder that holds several repositories, a session can give
  a helper one branch in several of them by naming each in the spawn
  tool's repos. The helper works in a worktree set: a folder beside the
  project folder with each repository's worktree at its own path, so paths
  read as they do in the project folder. Its result names each commit and
  file by its repository. The Team page has Review for each repository's
  branch, and the phone has Branch and merge for each. On the phone a
  session row's Branch opens the first repository's branch, with a link to
  each of the others, and Review there opens the one shown. Each branch is
  reviewed and merged on its own, and removing the last of the set's
  worktrees removes its folder. A set stays whole if one of its
  repositories is renamed or deleted later, and a branch name that clashes
  with a branch in any of its repositories is refused before any worktree
  is made.

Projects with several repositories:

- A project folder of 30 repositories opens in 0.2 s. Flockdeck lists the
  repositories' files a few at once, asks git for a status and its
  operation marks in one call, and reads again only the conflict forecast
  of a repository a change is in.
- Each repository's local history keeps its own pace, so a quiet
  repository is not looked through as often as a busy one: ten minutes in
  a folder of 30 repositories take a quarter of the work.
- Language servers hear of changed files from Flockdeck's file watcher
  rather than by reading every folder. Looking through a large checkout
  for changes takes 85 ms instead of 2.5 s.
- Repositories are named as they are on disk, whatever case a request
  uses, and each repository's workspace folder by its path in the folder.
- Branch labels follow a branch switch in any repository, and a folder
  with no repository is looked through less often.
- A file's tab shows a conflict from its own repository's status, and a
  file event goes to its own checkout.
- A forgotten project stays forgotten, and the watcher keeps within its
  limit.
- The phone's Review says why a group could not be read, and reads an
  open diff again.

Running and testing:

- Debugging a Node.js program shows the variables of the frame it stopped
  in, and a watch reads them there.
- A run configuration can name an env file in the checkout and set its own
  environment variables, one NAME=value a line in its dialog. The env file
  is read each time the configuration runs, tests or debugs, and its own
  variables are set over it. The list says what each one sets. Watch
  devices see neither the values nor the commands.
- Run configurations offers Makefile targets and Go programs to add, as it
  does package.json scripts: each target of the checkout's Makefile as make
  with the target, shown with its recipe, and each folder with a Go
  program's func main as go run in that folder. In a folder of
  repositories, each repository's Makefile is offered.
- History, in the Tests view, lists the latest 20 test runs, newest first:
  when each started, how long it took and how it
  went, the tests that failed newly and those fixed since the run before it
  of the same configuration, and its slowest tests.
- Rerun on save, in the Tests view, runs the latest test run again each time
  a file of the project is saved, once for saves made close together, and
  not while the tests are still running.
- Set value, on a variable in the Debug view's Variables, sets it in the
  stopped program: press F2 on it or its pencil, and type the new value.
  The value follows the rule for watches, so it cannot call a function.
- Node.js and TypeScript programs are debugged with js-debug, which you
  install: give the path to its dapDebugServer.js under Debugging in
  Settings, or put js-debug-adapter on the PATH. A run configuration whose
  command is node, npm, npx, pnpm, yarn, tsx or ts-node has Debug, with
  breakpoints, conditions, hit counts, logpoints, stepping, threads,
  variables, Set value and watches, and the program's output in its
  terminal. Each Node.js process the program starts is debugged too.
  Breakpoints in TypeScript files follow the source maps.
- The run mark beside a node:test or vitest test has Debug, which debugs that
  test alone as its run configuration runs it.

Desktop app:

- The desktop app has a tray icon (the menu bar on a Mac). It shows the
  waiting mark and, on a Mac, the number of sessions that need you. Its
  menu has Open Flockdeck, each waiting session, Pair a device, Start at
  sign-in and Quit Flockdeck. Quit asks first and says what it stops.
- Closing the desktop app's window leaves the app in the tray, and frees
  the window's memory. After sign-in the app starts in the tray with no
  window. Opening the app again shows the window of the one running.
- The desktop app shows the system's notifications when a session waits,
  or finishes its turn if asked for, while its window is not in front,
  and with the window closed. Clicking one opens the session. They follow
  "System notification" and "Also when a session finishes its turn" in
  Notifications, and are on until turned off. Send test sends one.
- The taskbar button on Windows and the dock icon on a Mac show how many
  sessions need you.
- A desktop app left open through an update restarts into the new
  version by itself: at once when its window is closed to the tray, or
  once the window has been out of focus for two minutes. Until then its
  tray menu has Restart to update. On Windows the previous version's
  program is removed the next time the app starts.
- Signing in on macOS and Linux starts the desktop app in the tray too,
  where it is installed, as on Windows. With only the host installed,
  the host starts by itself. The systemd user unit still starts the host
  alone, as a service.
- On a Mac the desktop app comes as `Flockdeck.app`, with its icon, so
  notifications, the dock badge and the menu-bar icon work as macOS
  expects. The host is inside it, beside the window. The install script
  puts it in `~/Applications` and links `~/.local/bin/flockdeck` to the
  host, and replaces a window an earlier install left in `~/.local/bin`.
  The archive names are unchanged.
- Updating `Flockdeck.app` replaces the bundle's whole `Contents`
  folder, so its version, icon and signature stay those of the programs
  inside it. If the update cannot go in, the app is left as it was and
  the update stays ready for the next restart. A Mac install with the
  programs in a folder of their own updates as before.
- On Linux and macOS an update renames each new program straight over
  the old one, and `Flockdeck.app` swaps its `Contents` folder in one
  step, so a crash or power cut while an update goes in leaves the old
  version or the new one to start.
- On Windows, a copy reached through a junction, as in a profile moved to
  another drive, updates. It used to stop with "The system cannot find
  the path specified".
- An update checks that it can write where it will put the new version,
  in Flockdeck.app's own folder for the bundle, before it downloads it.
- On a Mac the desktop app has a menu bar: Settings and Pair a device in
  the Flockdeck menu, the tool windows in View, and the rest of the
  shortcuts in Go, each with the keys Settings gives it, beside Edit and
  Window. Cmd+W closes the window.
- Pair a device, in the tray menu and the Mac's Flockdeck menu, opens
  Settings at Devices.

Checking the computer:

- `flockdeck doctor` checks the computer Flockdeck runs on and prints a
  line for each check, marked ok, warn or fail, with what to do under
  each warn and fail: the Claude Code version and sign-in, git, the host
  and its port, the data folder's permissions and free space, start at
  sign-in, the relay's answer time and the clock against it when remote
  access is on, the update waiting, and for each project its folder,
  its repositories and the language servers its languages need. It
  exits 1 when a check fails. `--json` prints the same report for
  support. The relay is the only computer it asks over the network, and
  the report holds no token, credential or account email. It shows your
  home folder as `~`.
- Settings, Help and logs has Check this computer, which shows the same
  report for the host's computer. Only an Owner device sees it.
- After an update, the first window to connect on each device shows a
  notice that Flockdeck is updated, with Read and Dismiss. Read opens
  the release's notes in a tab, and on the phone in More. A first
  install shows no notice. Settings, Help and logs and the phone's More
  have What's new, which opens the notes of the version the host runs.

One product:

- Search lists every tool window that has a key (Worktrees, Team and
  Structure too), Go to symbol, and Interrupt from the session menu.
  Settings in Search use the words their pages show, and the missing rows
  are listed.
- A Watch device no longer sees the session menu's Owner items, the Tests
  view's Rerun, Stop and History, Queue, Send, a helper notice's Review or
  run configuration offers.
- Conversation search, earlier test runs, the branch pick, scratch files
  and shelves say when they could not be read, instead of waiting or
  showing nothing.
- F7, F8, F9 and Shift+F8 leave a focused terminal alone. The keyboard
  shortcuts list shows them and F6.
- Review's tab is "Review: <folder>", and a session's branch page links to
  Review. A worktree row's Show git history is Git log.
- Roles read Owner and Watch throughout: Make Owner, Make Watch.
- The editor's occurrence keys are Alt+G, Alt+Shift+G and
  Ctrl+Alt+Shift+G, so Alt+J and Alt+Shift+J reach the next waiting
  session and the next session from a file too.
- Settings has a This project page: the model for new sessions, Ask before
  a session starts a helper, Format on save and Rerun on save. The host
  keeps Rerun on save for each project.
- A Watch device reads no scratch files, on the host as in the window.
- A control ends in ... only when a confirmation or more input follows.
  The project menu's Open folder... and Search's All projects are
  Projects.
- Host messages show as sentences.
- Labels and messages say folder where they said checkout. The Working
  tree vs tab is Uncommitted changes vs.
- Delete is for what Flockdeck stores (templates, bookmarks, roles, run
  configurations); Remove is for worktrees, desktops and API keys.
- The phone says the desktop, and its More has Open the desktop layout.
  Its Start offers New and Earlier.
- A file's tab, the editor, the file tree and a row of Changes offer the
  same file items.

Starting at sign-in:

- On Windows, Settings shows "Start Flockdeck when you sign in" as off when
  it is turned off in Task Manager's Startup apps, and turning it on in
  Settings turns it on there too.
- On a Mac, a LaunchAgent you installed for Flockdeck yourself is left as it
  is, and Settings says how to turn it off.
- On Windows, uninstalling and installing again keeps Flockdeck starting at
  sign-in if it did before.

Pairing:

- A phone or browser a desktop removed pairs with it again from an emailed
  link.
- A desktop with the most devices it can pair says so to a device pairing by
  email, and says to remove one in Settings, Devices.
- A phone or browser reconnects within a second or two when the relay
  restarts, instead of waiting out its usual backoff.
- A pairing link or QR code shown before the relay restarts still works
  after it.
- A desktop the relay stops accepting, as after the relay is restored from a
  backup, registers again by itself, and its paired devices reconnect
  without pairing again. Where the relay needs a confirmed email, the
  desktop says Sign in again, with a button that opens the email step.
- A phone or browser that a desktop turns away says the desktop isn't
  available right now and keeps trying. After two minutes it tries every
  30 seconds, and offers Forget <desktop> too. A desktop that signs in
  again later gets its phones back by itself.

First run:

- The first screen, New session and the phone's Start say when Claude Code
  is not installed or not signed in on the machine, with the fix: Install
  Claude Code, or Sign in, and Check again. A phone, which cannot run the
  sign-in, is told to sign in from the computer or run claude auth login.
  The first screen no longer offers a sign-in when Claude Code is missing.
- An API key counts as signed in: one set in the machine's environment,
  an apiKeyHelper in Claude's settings, or a key saved in Settings for a
  project, which counts for that project. The first screen, New session,
  the phone's Start, Settings and `flockdeck doctor` say "an API key is
  set" instead of asking you to sign in. The key is never tried or shown.
  Signed out with keys saved only for some projects, `flockdeck doctor`
  warns and names the projects where sessions start.
- Done after signing in checks the sign-in, and keeps the steps open until
  Claude Code says it is signed in. The steps name the command they run.
  The remote setup line reads "Last setup step: sign in to Claude".
- The first screen says what a project is and has one primary action:
  Choose folder... until a path is typed, then Open. The folder browser
  says how to choose a folder.
- With no project open, the tool window buttons that need one say "Open a
  project first", and Settings and the terminal still work.
- The empty editor of a new project says what a new session gets there: its
  own branch and worktree, a branch of one of the repositories in a folder
  of several, or the shared folder when it is not a git repository. New
  session says the same for a folder that is not a repository.
- New session folds Name, Role, Model, Permission mode and Effort under
  Options, which says what is set. Each permission mode says what it lets
  Claude do, and First message says it is optional. Start a team instead is
  a link beside Start session.
- On the phone, Sessions with no project says so, and its button opens
  Start, which shows only the folder to open. Review and Files have Open a
  project.
- Team says what a helper is before the first one, Start a team says the
  manager works in the project folder, and the helper approval says where
  its answer goes.
- Devices with none paired says what pairing is for. The pairing dialog
  says what a paired device can do, an expired link offers New link, and
  the phone waiting to be verified names Settings, Devices on the computer.
- The doctor's fixes for Claude Code name the install page and claude auth
  login, and a session that cannot find Claude Code names the install page.
- The remote page shows one way to pair: scan the code from Pair a device
  with the camera. A pasted link and pairing by email are under Other ways
  to pair, which opens by itself after an incomplete link.

Command line:

- flockdeck -h groups the commands (open and run, check and update, remote
  access, used by Claude Code) and lists the exit codes: 0 done, 1 failed, 2
  not understood, with doctor's 1 for a failed check and serve's 3 for a host
  already running.
- Every command answers -h, help or --help on standard output with exit 0,
  with its flags described the same way. flockdeck remote -h groups its
  commands into remote access, devices and account; serve -h and remote
  enable -h now have help of their own.
- A usage mistake says what was wrong and where the help is, on one line,
  and exits 2, instead of printing the whole list. An unknown command or
  remote command says so the same way.
- Errors are one style: what went wrong, then what to do, ending in a full
  stop. The running host not answering or refusing points to flockdeck
  doctor, and no longer prints its address. A name that matches no device
  or desktop says so, and verify with several devices waiting says how to
  name one.
- The remote commands use the app's words: "is verified, as Watch", "is now
  an Owner", desktop rather than machine or computer, and Flockdeck's
  terminals rather than IDE terminals. remote status says the remote page's
  QR code only opens the page, and list with no devices says how to pair
  one.

Settings:

- Screen reader mode for terminals is each device's own, kept by the window,
  so a Watch device can turn it on. The host drops the old shared setting
  (settings.terminal.screenReader) from config.json at its next start, and
  writes nothing when there is nothing to drop. A setting a newer version
  wrote is still kept.
- On a Watch device, the pages of the host's settings start with "You can
  see these settings for <computer>. Only an Owner device can change them."
  Notifications says it is kept on this device. The read-only lines that
  only General and This project had are gone.
- General runs from common to rare: appearance, editor, terminal, keyboard
  shortcuts, layout, startup, local history, TODO, debugging. The Theme,
  Keymap and terminal Font rows, which had one value each, are gone.
- Sticky lines, inlay hints, scrollback, screen reader mode, space for
  versions, the three project switches and Check once a day say what they do,
  through a hint the switch or field is described by.
- Pair a device is in Devices only. Remote and account links to it from the
  remote page's QR code, and the relay moves to the end of the page with what
  it is for. The account's Linked row, which the desktops list repeats, is
  gone. Pairing with remote access off says where to turn it on.
- Check once a day sits under Check now in Updates.
- Search finds the names and headings each page shows, and nothing a page
  does not show.

Accessibility:

- Each tab strip is one Tab stop, its selected tab, and the arrow keys move
  along it. The strips are named (Open tabs, Terminals, Results), each
  editor group is a region, and the view under a strip is its selected
  tab's panel. The tool window bar is one Tab stop too, with Up, Down, Home
  and End between its buttons.
- A floating pane's menu has Move and Resize: the arrow keys move or size
  the pane, 50 px at a time with Shift, Enter keeps it and Esc puts it back.
  Its place or size is read at each step.
- A tab and a file tree row read "unsaved" for edits not saved, where they
  show a dot, and a tab reads "conflict" for a file with merge conflicts.
- Views with no heading of their own, such as a diff, a file's history or
  a comparison, are headed by their tab's title for a screen reader.
- A notice is read as its title and text. A notice with an action, such as
  Undo, stays until it is dismissed, and F6 reaches it.
- The status bar reads the number of sessions waiting as it changes. Tests
  read as they start and when they end, not at each result, and a shell or
  run that ends is read, with the terminal's screen reader mode on or off. "Sent.",
  "Copied." and other confirmations are read as they appear.
- The project and branch pickers, the session menu and other menu buttons
  say whether their menu is open. Enter on a splitter puts it back, as a
  double click does. Tab out of Usage closes it.
- Resume, Fork and Open in Sessions name their conversation or session,
  and Up, Down and To branch... start their names with the words shown.
- The editor's caret stops blinking when the system asks for less motion,
  as the terminal's does.
- The comment colour, control edges and error red reach WCAG AA contrast on
  every surface they are drawn on.
- The screen shown over the window when a machine's identity changed is a
  modal alert: the window under it is out of reach and the focus starts on
  its buttons.
- On the phone, a screen that opens moves the focus to its title, and Back
  returns it to the row it was opened from. A card that arrives on the open
  session, and each card's outcome, are read out. Every row, tab, key and
  button is at least 44 px, and Branch on a session row starts its name
  with Branch.

Phone:

- When the connection drops, the phone keeps the screen it was on, with a
  band above it that says the machine cannot be reached and offers Retry.
  It says when the connection is back.
- "Claude is asking. Show the card" is above the keys, where the thumb is,
  instead of at the top of the terminal.
- Send and Queue say why they are off: nothing typed, or no connection.
- The check boxes in Review are a finger's size even when Start and More
  have not been opened yet.
- Team and What's new have their Back button at the bottom, within reach
  of the thumb.
- A tap on a session row just after the list regrouped is ignored, so it
  cannot open the session that moved under the finger.
- A first connection that takes more than 10 seconds says what to check
  and offers Retry.
- Review reads a file's diff again only when its status changed or the
  file was written to, so it answers sooner over a remote connection.
- The status line says "this network" when the page reaches the machine
  over the local network, and "this computer" only on the machine itself.
- With a session's cards answered, Next and Back to sessions come before
  Show the terminal.
- With a session's cards answered, Next opens the session that has waited
  longest for an answer, with its cards.
- What is typed to Claude, and a new session's first message, are kept on
  the phone until they are sent, so they are still there when the browser
  reloads a page it put in the background.
- A page brought back after a quiet spell checks that its connection still
  answers. One that died without closing, as after the phone slept, is
  replaced at once, and the page reads everything again.
- The back gesture or button closes the screen that is open, such as a
  session or a branch, instead of leaving the page.
- Added to the home screen, the icon shows the number of sessions waiting.
  The icon fills its square on iPhone and takes the launcher's shape on
  Android, and the dark page runs under the status bar.
- A phone on its side keeps more of the screen: the status line moves into
  the header's row and the tab bar is lower.
- At 320 px an earlier conversation's long title wraps, with Resume, Fork
  and Export below it.
- On the remote page, the back gesture returns from a desktop or a pairing
  to the list of desktops.

Review and merge:

- Once a branch is merged from its card, Merge is no longer the main
  action. The card offers End session... for the sessions still running
  in that worktree, and Remove worktree... at once.
- Lockfiles, minified files, source maps and generated protocol buffer code
  are listed in a branch's diff with their counts, folded, with Open it in
  Compare. Their lines no longer use up the diff, so the files after a large
  lockfile show their changes.
- A long branch diff draws only the files in sight.
- In a branch's diff, Ctrl+F7 and Ctrl+Shift+F7 (Cmd on a Mac) go to the
  next and previous change, as in the conflict editor, and Alt+Down and
  Alt+Up to the next and previous file. Each change is one Tab stop; Down
  and Up move between its line numbers, where Enter starts a comment. The
  keys are in the keyboard shortcuts list.
- Confirm merge, which a session's Merge... opens, has the merge card:
  Merge..., Ask for changes and, once merged, Remove worktree.
- In Confirm merge, Ctrl+Enter (Cmd+Enter on a Mac) opens the merge
  confirmation.
- The merge confirmation has "Remove the worktree and its branch after
  merging". It is off at first, and each project keeps the choice. A
  worktree with a session running in it, or with unsaved edits, stays, and
  a message says why.

Editor and terminal:

- Go to file ranks a file whose name holds the letters typed, or whose
  words start with them, first: "ctrl" finds controller.ts. Among equal
  matches, the files opened last in this checkout come first, and with
  nothing typed Search lists them before the open tabs.
- Find in files shows how many matches it found, in how many files, while
  it searches and after. Match case, Whole word and Regex stay as they were
  left, in Find in files and in Replace in files.
- In the Replace in files preview, a match's line number opens the file at
  that line.
- A tab strip too long for its group scrolls with the mouse wheel, and a
  button at its end lists every tab, to pick one.
- A tab's menu has Move to the group on the left and on the right, when
  the editor is split.
- Ctrl+\ (Cmd+\ on a Mac) splits the tab on screen to the right. It is in
  the keyboard shortcuts settings, a tab's menu shows it beside Split right,
  and on a Mac it is in the View menu. When the group has one tab, or the
  window has no room for another group, Flockdeck says so.
- In a terminal, Ctrl and the mouse wheel (Cmd on a Mac) zoom the text in
  this window, and the terminal menu has Reset text size. Ctrl+Shift+C and
  Ctrl+Shift+V copy and paste, leaving Ctrl+C and Ctrl+V to the program.
- A terminal's red, green, yellow and blue are the editor's colours for
  errors, success, warnings and links, and follow the accent colour.

Look and feel:

- Every view that is still loading shows the same "Loading..." line, after
  a moment, and is read out as a status: Devices, Settings pages, the merge
  card and What's new among them.
- Skip commit, during a rebase, cherry-pick or revert, asks with a red
  button, as other confirmations that drop changes do.
- On a touch screen, the links under a code hint are 44 px tall, as other
  links are.

Loading:

- The window shows sooner. The debugger, Tests, Review, Structure, Team,
  Devices and the keyboard shortcuts list load the first time they open,
  and find in a terminal loads the first time it is used.
- The phone opens sooner: it loads 15% less code before it shows, and
  none of the language server, debugger, tests or run configuration code
  that only the desktop layout uses.

## v1.0.13 (12 December 2026)

Sessions:

- Sessions come back once Claude Code can run again. If Claude Code is
  missing, being updated or slow to start when Flockdeck starts, the
  sessions wait for the next start instead of being forgotten.
- A session that stops while Flockdeck is starting it, by a quit, a
  sign-out or an update, comes back the next time.
- A helper that had not taken its first prompt, such as one still at
  Claude's question about trusting a folder, gets that prompt when it
  starts again.

Starting at sign-in:

- Each start points what runs at sign-in at the program that started, so
  a moved or renamed folder keeps starting at sign-in. On Windows, a copy
  whose desktop window was installed later starts without a console
  window.
- On Linux, an entry turned off in the desktop's startup settings
  (`Hidden=true` or `X-GNOME-Autostart-enabled=false`) reads as off, and
  Flockdeck leaves it off.
- Only released builds add themselves at their first start; a build made
  from the source code leaves that choice to the release installed later.

Pairing:

- Asking for another email link keeps every earlier link working on the
  phone or browser that asked.
- An email address the relay can't use is reported as the address, not as
  a connection problem.
- `flockdeck remote role <device> owner`, for a device paired by email
  whose safety code has not been compared, needs an interactive terminal,
  as `flockdeck remote verify` does.

## v1.0.12 (12 December 2026)

Projects with several repositories:

- A project folder can hold several git repositories, such as a folder of
  related clones. Flockdeck finds each one up to three folders down, and
  git features work on the repository of the file open, or the one picked
  in Changes: status, commit, push and pull, branches, stashes, the git
  log, blame, Compare, Review and the merge card. A project that is one
  repository works as before.
- Changes shows every repository in a group of its own, the repository of
  the file open first, each as soon as it is read; a change reads only
  its own repository again, and a closed group is read when opened.
  Commit makes one commit in each repository with checked files, with the
  same message ("Commit to 2 repositories"), and Pull and Push act on each
  repository with something to pull or push. A branch with no upstream
  shows as a new branch, and Push publishes it with its upstream set, as
  Push does for one repository. The Repository list picks one repository
  instead, and the Review pane follows it.
- New worktree and New session ask which repository a worktree is of.
  The Worktrees page and the conflict forecast cover every repository,
  search and local history follow each repository's ignore rules,
  language servers get each repository as a workspace folder, and Run
  configurations offer each repository's package.json scripts.
- A session in such a folder can start helpers in worktrees. The spawn
  tool's repo names the repository; without it, the helper's worktree is
  of the repository holding the file the session changed last. The
  question before a helper starts names the repository.
- The phone's Changes, Review and Start do the same, and its Review
  groups the repositories as Changes does.

Sessions and starting:

- The sessions running when the host stops start again the next time it
  starts, whatever stopped it: Quit Flockdeck in Settings, Ctrl+C,
  SIGTERM or SIGHUP, signing out, shutting down the computer, an update or
  a crash. Only a session you ended, or whose Claude exited by itself,
  stays stopped. On Windows the host hears of a sign-out or shutdown
  before Claude is closed.
- Flockdeck starts in the background when you sign in, with no window, so
  the sessions come back after a restart of the computer. The first start
  turns this on for your user, with no administrator rights: the Run key
  on Windows, a LaunchAgent on macOS and an XDG autostart entry on Linux.
  On Linux with the systemd user unit enabled, the unit alone starts it;
  `flockdeck serve` exits 3 when a host is already running, and the unit
  counts that as a clean stop rather than starting again. "Start
  Flockdeck when you sign in" in Settings, General turns it off, and so
  does `flockdeck autostart off`; `flockdeck autostart on|status` turn it
  on and say which it is. Only the computer itself can turn it on. The
  Windows uninstaller removes it.
- `flockdeck start` starts the host in the background when none is
  running, and `flockdeck-app --background` does the same with no window.
- "Stop every session and quit" in Settings, Updates is now "Quit
  Flockdeck", and its dialog says the sessions running now start again
  the next time Flockdeck starts. Restart says the same. The settings
  page "Appearance, keys, terminal" is now General.
- A new session in a new worktree starts with its branch named
  `session-1`, or the next number no branch has, so Start session works
  at once. The name can be changed. The phone's Start does the same, in
  place of a name made from the first message.

Panes:

- Panes move. Files, Sessions, Changes, Review, Structure, Team, the
  terminal, Problems, Tests, Debug, Search, Replace in files, Settings,
  Worktrees and Run configurations can each sit at the left, right or
  bottom, in the editor as a tab, or float. Drag a pane by its head, with
  the place it would land highlighted, or use Move to in its Options
  menu, or the "Move ... to ..." commands in Search. Two panes share a
  side or the bottom, split with a line that resizes them. A moved pane
  keeps its state, such as a terminal's output, since it is not drawn
  again. Each device keeps its layout, and Reset layout, in Options,
  Search and Settings, puts the panes back.
- A pane's stripe button follows the pane: panes at the right have their
  buttons in a stripe at the right edge of the window, and the bottom's
  panes have theirs at the foot of the stripe on their side.
- Search as a pane stays open after a result is picked and keeps its
  query; Ctrl+P and Shift twice still open it as a popup. Replace in
  files opens in its pane wherever that is. Settings, Worktrees, Run
  configurations and Replace in files have a pane head, with Options,
  when they are outside the editor.
- A dialog or Search opened while a pane floats shows above it, and a
  floating pane showing a dialog rises above the other floating panes.
- A window with a mouse keeps the desk layout however narrow it is, such
  as a 1280 by 720 screen at 200% zoom. Touch screens under 700 px wide
  still get the phone layout.

First run and pairing:

- Choose folder..., beside the folder path where a project is opened,
  picks the folder instead of typing it. The desktop app opens the
  system's folder dialog; a browser, a remote window and the phone list
  the computer's folders from the home folder. Only an owner device can
  list them, and Flockdeck's own state folder is never listed.
- The first screen takes `~` for the home folder in a typed path, and
  lists the projects closed most recently with Reopen. Sign in to Claude
  shows there until the computer's Claude Code says it is signed in.
- Settings shows a new pairing link with its QR code, for the other
  device's camera, as `flockdeck remote pair` does in a terminal. The
  code comes first, large, with Copy link after it and a countdown of its
  10 minutes; once it expires, New code makes another. When a device
  opens the link, the dialog moves on to checking its safety code.
- While remote access is on, Settings > Remote and account shows the
  remote page's address as a QR code, "Scan to open on your phone", and
  `flockdeck remote enable` and `flockdeck remote status` print it with
  its code in a terminal.
- Pair a phone or browser by email: the device asks the relay for a link
  sent to the account's verified address, and pairs as Watch with each
  connected desktop that allows it, listed as added by email with a
  notice. "Allow pairing by email", in Settings, Devices, or
  `flockdeck remote email-pairing on|off`, is on by default; a paired
  device can turn it off, and only the computer turns it on. Such a
  device becomes an Owner only at the computer, after its safety code is
  compared there.
- `flockdeck remote join-code` makes a one-time code that puts another
  desktop on this relay account, as Settings does. It prints the code,
  when it expires, the command to run on the other desktop, and the code
  as a QR code, which Settings shows too. Like a pairing link, it is not
  shown in an IDE terminal.
- The remote page opened without a link says under its title what it is
  for, and calls what it pairs with a desktop throughout: Open and Forget
  name each desktop, and with one paired it says how to add another from
  the same Settings page. With no machine paired, it says to scan the
  code shown under Settings > Remote and account > Pair a device. The
  Home Screen advice shows on a phone only. Settings and `flockdeck
  remote` call each machine on the account a desktop too.
- With Claude Code missing, a session says to install it and restart
  Flockdeck. `flockdeck serve` with a host already running says to run
  flockdeck with no command to open it, and a port in use says to pick
  another with --addr or leave it out. The usage text says `flockdeck
  remote` lists the remote commands.
- A page with no valid access token, or a refused one, says to open the
  address Flockdeck printed or run flockdeck with no command. A phone
  page whose token no longer works after the host started again asks for
  the new address, as the desk's window does.

Terminal, navigation and Settings:

- Ctrl+click (Cmd+click on a Mac) in a terminal opens a web address in a
  new browser tab, and so does a link a program writes as a link. A file
  path, such as src/app.ts:12:5, opens in the editor at that line and
  column when it is a file of the project; a session's terminal looks in
  the session's checkout first, which in a folder of several
  repositories is its repository. An address or path the terminal
  wrapped over rows opens whole.
- Go to line: Ctrl+G (Cmd+L on a Mac) in the installed app, the line and
  column in the status bar, and "Go to line" in Search open Search with a
  colon typed, ready for the line number. The status bar shows the
  caret's line and column in a 1280 px window too.
- Settings has a search, which narrows its sections to those with a
  matching setting and names the settings that match.
- F6 and Shift+F6 move the focus between the toolbar, the stripes, the
  panes, the editor, floating panes and the status bar, back to where it
  was in each. They work from a terminal too. In the editor, Shift+F6
  stays Rename.
- Esc in a pane outside the editor puts the focus back in the editor, as
  in JetBrains IDEs. A field or an open menu keeps its own Esc.
- The Notifications dialog, from the status bar, lists the last 30
  notices this window showed, with their times. One about a session opens
  that session.
- The session header's "Press Esc" is now "Interrupt". Its tooltip says
  it sends Esc to Claude, which stops its turn.
- Two open files with the same name show their folders in their tabs, and
  a file tab shows its path on hover.
- An action in Search that opens Search again, such as Find in files,
  shows its own filter and query in place of what was typed.

Editor:

- Tabs can be pinned, from their menu or Search. A pinned tab comes first
  in its group, has no close button, and stays when the others close. A
  tab's menu, and Search, also have Close all, Close tabs to the right and
  Close unmodified tabs. Closing several tabs asks once about those with
  unsaved changes.
- Unsplit, in a tab's menu and in Search, puts the tabs of its group into
  the group beside it, and Unsplit all makes one group of them all.
- Select in Files (Alt+F1, Cmd+Option+F1 on a Mac), in the editor's and a
  file tab's menus and in Search, shows the file in Files with its
  folders opened and its row selected.
- Copy reference, in the editor's menu and in Search, copies the file's
  path and the caret's line (src/app.ts:12), or the lines selected
  (src/app.ts:3-5). Copy path is in the editor's and a file tab's menus
  and in Search.
- Completion shows the chosen item's documentation beside the list, when
  the language server sends it with the items.
- The TODO view lists the items of the whole project, the current file
  or the changed files.
- Refactor This: Ctrl+Alt+Shift+T (Ctrl+T on a Mac) lists the language
  server's refactorings of the selection, or at the caret, such as
  extract or inline, without its quick fixes.
- Surround with: Alt+Shift+T (Cmd+Option+T on a Mac) lists templates
  that take the selection, or the caret's line: if, for and a block in
  Go; if, for, try and a block in TypeScript and JavaScript; if, for,
  try and with in Python; and brackets and quotes in any file. Their
  fields fill in with Tab, as a live template's do.
- Comment keys, as in JetBrains IDEs: Ctrl+/ (Cmd+/) comments or
  uncomments the lines, and Ctrl+Shift+/ (Cmd+Option+/ on a Mac) puts a
  block comment round the selection or takes it away.
- Join lines: Ctrl+Shift+J takes the next line onto the caret's, or makes
  a selection's lines one. A comment's slashes on the joined line go, and
  no space is left after an opening bracket or before a closing one.
- Toggle case: Ctrl+Shift+U (Cmd+Shift+U on a Mac) puts the word at the
  caret, or the selection, in upper case, or back in lower case.
- The editor's menu has Comment or uncomment, Join lines and Toggle case,
  with their keys. In a browser tab, where the browser keeps Ctrl+Shift+J
  for its console, the menu is the way to Join lines.
- Paste from history: Ctrl+Shift+V (Cmd+Shift+V on a Mac) lists the last
  20 texts copied or cut in the editor, newest first, and pastes the one
  chosen. They are kept in the window's memory only, and are gone when it
  closes.
- Find in files has a key, Ctrl+Shift+F (Cmd+Shift+F on a Mac), as in
  JetBrains IDEs. It opens Search on Text in files, already searching for
  the selected text when that is on one line.
- Find in folder..., on a folder in the file tree, opens Find in files
  reading only that folder's files: the file mask starts as the folder,
  and the project's kept mask is left as it was until the field is
  changed.
- Replace in files has Undo replace. It puts each file back as local
  history kept it just before the replace, and leaves alone a file written
  since, saying so, whatever wrote it: a session, a terminal, a formatter
  or git.
- The file mask of Find and Replace in files reads `[0-9]` and `[!0-9]`
  as one character of a class, or not of it, instead of as the text
  itself. A backwards range such as `[9-0]` is refused, naming the glob.
- Settings has a key: Cmd+, on a Mac and Ctrl+, on Windows and Linux,
  where JetBrains' Ctrl+Alt+S would be AltGr+S. A shortcut can now be
  Ctrl or Cmd with a comma.

Git:

- Pick several commits in the git log with Ctrl+click (Cmd+click on a Mac)
  and Shift+click, or Add to selection in a commit's menu, then
  Cherry-pick or Revert them together. A cherry-pick applies them oldest
  first and a revert undoes the newest first; one whose changes are already
  on the branch is passed over, and a conflict stops at that commit for
  Continue.
- A rebase, cherry-pick or revert that stops says where, on Changes and the
  phone's Review: the commit and its subject, and its step of how many for a
  rebase, or how many commits are left. Continue now goes on with a
  cherry-pick or revert too, and Skip commit, after a question, leaves out
  the commit it stopped at and goes on with the rest.
- Reset branch to here, in the git log, offers Mixed, Soft and Hard, and
  says what each takes away before anything moves: how many commits leave
  the branch and how many of those are on no other branch or tag, and for
  Hard, the files whose uncommitted changes are dropped. Local history keeps
  a copy of each file a hard reset changes.
- Compare branches lists the commits each of two branches has that the other
  does not, newest first, and a click opens the commit. Open it from
  Compare branches... on Changes or the phone's Review, where the current
  branch comes picked, or from Compare with in the Branches popup. Watch
  devices can compare branches too.

Running and testing:

- The test runner runs pytest: a pytest or python -m pytest
  configuration has Test beside Run, and its tests list by file, class
  and test, with each failure's output. Rerun and Rerun failed run tests
  by their node ids, and a test_ function or Test class in a test_*.py
  or *_test.py file has a run mark that runs it alone.
- More run marks in the editor's gutter. func main in a Go program runs
  or debugs the folder's go run configuration, which the first click
  makes if there is none, however an existing one writes its folder. Each
  test in a node --test or vitest file runs that test alone, named with
  its suites as the runner names it, with the project's node --test or
  vitest configuration, before any run has listed it; Ctrl+Shift+F10
  (Ctrl+Shift+R on a Mac) runs the one the caret is in.

Projects:

- The Projects tab lists the ten projects closed most recently, with
  Reopen, and the notice after Close has Undo. Reopening a folder brings
  back its sessions.
- A project whose folder was moved or deleted says so in the file tree,
  and to put it back or close the project.

Phone and Watch devices:

- A Watch device no longer sees actions it cannot take, such as Fetch,
  Commit, Revert, Rename and New session, in buttons or menus. Checkboxes
  and switches, which also show a setting, stay and are disabled. Wherever
  it is told what it cannot do, it reads "Only an owner device can do
  this".
- The phone uses the desk's words for the same things: Start session, New
  session when there are none, "No changes in" the branch, and Commit
  with the number of files. Commit with no file listed, as for a merge
  resolved to your side, says Commit, not Commit 0.
- On the phone, the Sessions tab says how many sessions are waiting for
  an answer, from whichever tab is open.
- The phone's Open the full IDE has a way back: Phone layout, in the
  status bar.
- On a touch screen, a tap opens a web address or a file path in a
  terminal, as Ctrl+click does with a mouse. On the phone a file opens on
  the Files tab, in the checkout the terminal found it in.
- The phone's More lists the recent notices, as the desk's Notifications
  dialog does, and one about a session opens it.
- The phone terminal's tools have Interrupt, as the desk's session header
  does.
- A phone turned on its side keeps the phone layout and the open screen.
  A touch screen whose short side is under 600 px is a phone either way
  up; a desktop browser of any size still gets the desktop window.
- On an iPhone, the screen keyboard no longer hides the field being typed
  in. While the keyboard is up, the tab bar and the terminal's tools make
  room for what is typed.
- On the phone, a notice is as wide as the screen and sits just above the
  tab bar, within the thumb's reach. At 320 px it was cut off.
- The phone's Review reads each file's diff once as it opens, not twice,
  and two changed files with the same name show their folders, dimmed.
- The phone terminal's Rename and End session share the row of its other
  tools, which leaves the terminal a line more.
- The phone's status line says "this computer" for a page opened on the
  host's own computer. It said "local network".
- A phone or browser paired with a desktop whose Flockdeck Remote trial
  or subscription has ended says so, and to subscribe in Flockdeck on the
  desktop under Settings > Remote and account. It said the machine could
  not be reached. It keeps trying by itself and connects once the account
  has a trial or subscription again.
- Clearer words: the phone's Resume and Fork say "Not connected", or to
  wait for the other resume, instead of "Not available now"; a detached
  HEAD with no changes says "No changes"; Stash gives Commit's reason
  while an operation is in progress; and the relay-refused banner says
  "On that desktop".

Faster over the relay:

- The phone and the remote client show their first screen sooner. The
  window read its projects, sessions, settings and the open project one
  after another, 13 round trips; it now sends them together, so on a
  link with 150 ms round trips the project's changes show 0.5 s after
  opening instead of 2.2 s. A reconnect reads everything again the same
  way.
- The host no longer sends a large answer the window already has, and
  sends only what changed since the status it sent that device on the
  same connection. With 10,000 changed files, a reconnect took 680 KB and
  now takes 1.6 KB, one more change takes 238 bytes instead of 680 KB,
  and a status read that finds nothing new takes 125 bytes.
- A reconnect no longer downloads every open file again. A file that
  has not changed comes back as unchanged, so with 20 files of 50 KB
  open a reconnect takes 8 KB instead of 1 MB.
- Review opens sooner over the relay. On the phone it read each changed
  file's diff after the one before, so 20 changed files took 3.1 s on a
  link with 150 ms round trips; it now reads eight at a time and takes
  0.3 s. On the desk, the merge card is read with the checks instead of
  after them.
- The phone's merge cards read the counts they show, 367 bytes instead of
  560 KB in the test, rather than the branch's whole diff on every
  change.
- The remote client starts downloading the channel's 1.8 MB module as
  the page opens, which saves two round trips, 0.3 s on a link with
  150 ms round trips, and asks for its channel code while its script
  loads. The phone's Start, Search, Review, More and file views load
  when first shown, so a phone fetches 62 KB compressed before its first
  screen instead of 86 KB.
- After a relay restart, the phone, the remote client and the host come
  back sooner and not all at once. A device's first retry comes after
  half a second to a second, and the wait grows by half each time, so
  after a 3 second outage a device is back 0.8 s after the relay on
  average instead of 2.3 s. The host tries again every 0.5 to 1.5 s for
  about a minute; a relay that keeps dropping it soon after it connects
  gets the longer waits again.

Faster on the computer:

- The file tree and Changes draw only the rows in sight, so a folder of
  10,000 files opens in about a tenth of a second instead of nearly two,
  and the same for 10,000 changed files. Screen readers still hear each
  row's place in its folder or list, and the arrow keys, Home and End
  reach every row. Typing the start of a file's name in either list
  moves to that file, even when it is out of sight.
- The command box lists the files of a large checkout faster, and so do
  search, status and the other lists that leave out Flockdeck's own
  folder: 20,000 files took 2.6 s on Windows and now take 0.33 s.
- Opening a folder or a file no longer waits for the host's check of the
  folders open on a client, which took 112 ms a second with 400 open and
  now takes 87 ms, beside it.
- The host answers sooner after a start with a long local history: it
  reads and prunes the history after it can answer, where 50,000 saved
  versions held the window back 0.2 s. It also deletes old image uploads
  afterwards, so a start with 30 such checkouts takes 25 ms, not 5 s.
- The window opens about 80 ms sooner when it starts the host. It looked
  for the new host every 100 ms and now looks every 10 ms.
- With Structure open, typing no longer redraws it for each key: it is
  drawn again when typing pauses, or when the caret reaches another
  symbol.
- The host does less for a session's output and for its check of
  branches every 2 seconds. A chunk of output cost a quarter of the time,
  and on Windows a check of 500 branches took 0.76 ms instead of 27 ms.

Accessibility:

- A screen reader hears a session's state as it changes, such as when it
  starts waiting, and the project and branch pickers in the toolbar say
  what they are and that they open a menu.
- The editor's menus (Surround with, Paste from history, Refactor This,
  quick fixes) are named for what they list, and every menu takes Home
  and End.
- A disabled button stays in the Tab order with its reason read as its
  description.
- The file tree's note on a folder listed only in part, or that could not
  be read, is a tree item; it says Search finds the other entries. A
  conflict's buttons say "for conflict N", as the page counts them.
- Close and Reopen in Projects leave the focus on the nearest control,
  not at the top of the page, and each row's Rename and Close name the
  project.

Fixes:

- Replace in files wrote to the checkout the preview was made in only
  while the window stayed there. Moving to another project or worktree
  with the preview open sent its replace, and its undo, to the new one.
- A run mark in a file opened from another worktree ran its test,
  program or debug session in the window's worktree; it now runs in the
  file's. A renamed file's run marks follow its new name without waiting
  for an edit.
- A session that ended with no terminal offers Resume once, not twice.
- Start a team no longer shows "No role can start helpers" for a moment
  while the roles are read.
- The desktop app in a release no longer has the webview's developer
  tools or the webview's own right-click menu, and ignores the address of
  a development server.
- A JavaScript test file picked to run again is refused when its path,
  once tidied, starts with "-", so it cannot reach node or vitest as an
  option.

## v1.0.11 (11 December 2026)

Features:

- The phone resolves a conflicted merge: Resolve conflict on a conflicted
  file in Review, or the merge that stopped, lists each conflict's sides
  one under another to keep yours, theirs or both, and keeps the desk's
  choices for a deleted, binary or submodule file.

- The phone compares a file with a branch, from Compare with branch... on
  the file and from a branch diff's file too large to show: the working
  copy in one column, with the branch's lines struck through where they
  differ.

- "What it did on its branch", in a session's menu, and Branch beside a
  session on the phone, show the session's branch: its newest commits,
  each file it changed with the lines added and removed, and how the
  checks went on its head, with the branch diff and the merge a step
  away. A Watch device can see it too.
- On the phone, Review lists every worktree with how far its branch is
  behind the project's, marked stale at 20 commits, and whether it merges
  cleanly now, with the branches that can land first. It can rebase a worktree onto the project's branch, remove
  it, a merged one with its branch, make a new one and prune stale
  entries, with the desk's confirmations and its note on ignored files.
- Search, Replace in files and the phone's Files search take a file mask:
  globs separated by commas, such as `*.go, !vendor/`, where ! leaves
  files out. A glob without a / matches file names, one with it the path
  from the checkout's root, and ** crosses folders. Each project keeps its
  mask in the window.
- A session whose working tree git predicts will conflict with another
  session's, or with the project folder's branch, says so on its row in
  the session list and on the phone, naming each and how many files. A
  click on it, or Show the conflict forecast in the row's menu, opens
  Worktrees, and the status bar counts the predicted conflicts. The
  window reads the forecast once for all of them, again after a git
  change and at most every 10 seconds while files change.
- The Worktrees page says how many commits each worktree's branch is
  behind the project's, and marks one 20 or more behind as stale. A row
  can rebase its branch onto the project's. With a session running in
  the worktree, that takes a second confirmation.
- Removing a merged worktree deletes its branch in the same step, and the
  dialog still names the ignored files that go with it. "Remove, keep
  branch" leaves the branch.
- The Worktrees page gives each branch's place in the merge order:
  whether it merges into the project's branch cleanly now, and which
  other branches would need a rebase once it lands, with the files. It
  names the branches that can land first without breaking another.
- Before a merge, the merge card lists where it would conflict: each
  region's file and line, with what each branch has there, not only the
  file names.
- Each file of a branch's diff can be marked viewed, which folds it away
  and counts it in "N of M files viewed". The mark stays on this device
  and goes once the agent changes the file again.
- A hunk of an agent's committed work can be undone from its branch's
  diff, on the desk or the phone: it is taken back out of the file in the
  agent's worktree, as an uncommitted change the agent sees, after a
  confirmation. The phone's merge cards show the branch's diff.
- Review comments sent to a session are kept on their lines, saying which
  session they went to and when, and can be marked resolved or reopened.
  Only drafts are sent; a sent comment is no longer edited.
- The branch diff in review shows the agent's work not committed yet, in
  its own group. A large diff is cut file by file: every file is listed
  with its counts, and those too large to show open in Compare.

Fixes:

- The phone starts with less to download: the desktop window's code is
  no longer part of the first file, so a phone fetches 86 KB compressed
  before its first screen instead of 119 KB.

- The window keeps up while a session writes many files. The file tree
  reads its open folders once for a burst of changes instead of once for
  each, and draws again only the rows that changed; a file's history
  reads again only when that file changes; and the phone's search reads
  the project's file names only when a search needs them.

- With many sessions running, a session's event redraws its own row in
  Sessions and the counts that changed, not every row, the tool buttons,
  the toolbar and the Changes list.

- Typing redraws less with many tabs open: a keystroke no longer draws
  every tab of every editor group again, only when a file becomes saved
  or unsaved.

- A minimised window stops asking the host for its sessions' memory and
  processor use every two seconds, and asks again when it is shown.

- Typing a commit message keeps up with thousands of changed files. Each
  key drew every file's row again; now no row is drawn for a key, or for
  a status read that leaves the row as it was.

- Sessions and helpers running when the host restarts, for an update say,
  are started again when it is back, each resuming its conversation, so a
  manager can still message its helpers. Before, they came back with no
  process until each was resumed by hand. They start one at a time, each
  in the permission mode it was last in. A session whose process had
  ended on its own stays stopped, and so does one whose project is closed
  or whose folder is gone.
- Helpers and sessions no longer wait at Claude Code's "is this a folder
  you trust?" question when they start. Attached images are kept in the
  session's own checkout, under `.flockdeck/attachments`, which a
  `.gitignore` inside it keeps out of git, and no other folder is added.
  A session or helper started on a new branch gets copies of the images
  its prompt or task names, in its worktree.
- A session whose pane shows a question from Claude before it starts,
  whether to trust the folder say, is shown as waiting on a startup
  prompt instead of starting. A parent's wait and result tools say its
  helper is "waiting on a startup prompt in its pane".
- Staging, unstaging or reverting tens of thousands of changed files at
  once no longer keeps the host busy for seconds to match them up.
- Blame works in a repository of SHA-256 objects. It read only 40
  character commit ids, and showed no commits there.
- In a repository of SHA-256 objects, the first commit opens with its
  files, and a file's diff or patch before the first commit shows. git
  refused the SHA-1 empty tree they were compared with.
- On Windows, a file whose path is longer than 260 characters shows in
  Changes and can be committed. git skipped it without saying so.
- A rename that changes only the case of a name (a.txt to A.txt) can be
  committed on Windows and macOS. git refused it as an alias of the old
  name. It is committed with everything staged, and anything else staged
  has to be chosen too.
- A commit made during a bisect takes only the files chosen. It was
  treated as finishing a merge, and refused while another file was staged.
- A submodule that both sides of a merge moved to different commits can
  be resolved in the window, by keeping your commit or theirs. Its
  conflict tab said only that the file could not be opened.
- An action on a file whose name is not UTF-8 is refused with a message,
  instead of reaching a different file. Such a name reaches the window
  with U+FFFD in place of its bad bytes, which names another file, and an
  action on it reached that file when one existed. A review comment on
  such a file is refused too, since its path is quoted to the session.
- A key typed in a file's tab just after an edit to the file in another
  view, such as a comparison beside it, is kept. The tab could put back
  the text from before the key, and then switch between the two texts
  without end.
- A file moved or renamed while open keeps its caret and undo history in
  the tab that follows it.
- A rebase is refused while the checkout has uncommitted changes, even
  where rebase.autoStash is set. git stashed them and put them back after,
  under an agent that might be editing them.
- Replace in files with a pattern that also matches nothing at some
  places, such as \bx* at each word's edge, replaces the matches the
  preview listed. It refused the file, saying a picked match was not in it.
- Settings saved by a newer version are kept when an older one opens
  them. A shortcut for an action the older one does not have reset every
  changed shortcut to its default, and the next change in Settings
  dropped what the older version did not know.
- TODO keeps up while a session writes files without pause. Each change
  put the next search off again, so a log written every few hundred
  milliseconds kept the list as it was until the writing stopped.
- With several sessions waiting, answering the one the notice names brings
  back a notice for one still waiting. The window shows one notice at a
  time, so the earlier ones were lost.
- Settings refuses an app shortcut that an editor key already has, such as
  Ctrl+B, saying "Go to definition, in the editor, uses that one." Inside
  a file the editor's key comes first, so the shortcut did nothing there.
- A rebase started from Flockdeck moves only the branch rebased. A
  repository that set rebase.updateRefs had git move every other branch
  pointing into the rebased commits too, a copy kept as a backup among
  them.
- A conflict region whose side is one long line, as in a minified file, is
  cut at 2000 bytes like any other. The cut was checked before a line was
  added, so the whole line was kept.
- The text of each side of a conflict region shows its control and
  bidirectional characters spelled out, as file names do, so a branch's
  file cannot hide or reorder what a merge preview shows.
- The merge card, on the computer and the phone, counts the checks that
  passed, failed, are running and have not run, and says when they ran on
  another commit than the head. It showed only the first reason a merge
  was blocked. The confirmation's Checks line counts them the same way.
- Worktrees shows a file's name with control and direction characters
  made visible in the Overlap and Merge columns and in a shared folder's
  warning, as elsewhere. They were shown as they are, so a name could
  read as another.
- With the project folder on no branch, Worktrees says a worktree is
  behind, or conflicts with, "the project folder's commit". It read
  "3 commits behind " and "conflicts with : rebase it first".
- The bisect card's buttons wait for a mark to finish. On a slow
  connection a second press of Good or Bad marked the next commit too.
- The git log keeps to its filter when Load more was pressed just before
  the filter changed, or a git change read the log again. The older page
  came back after and replaced the list with the unfiltered commits.
- Stash this file... names the file in its dialog and in what it says
  after. It said "1 checked file", though the file need not be checked.
- A comparison of a file or the working tree with a branch is read again
  when a commit moves that branch, in any of the project's checkouts. It
  kept showing the branch as it was when the tab opened.
- File and folder names, branch, remote and worktree names, commit
  subjects and authors show control and direction characters spelled
  out everywhere in the window: tab titles, dialogs, the file lists of
  changes, commits, search, replace, bookmarks and TODO, the merge and
  conflict views, blame and the command box. In some of these places a
  name could read as another.
- With many sessions committing at once, the window asks the host far
  less: views that show the same merge or checks read them once, a burst
  of git changes is read once more rather than once each, and a merge card
  scrolled out of view waits until it is shown.
- The dialog for pruning stale worktrees spells out control and direction
  characters in the folder names it lists, as the rest of the window does.
- A commit's short id has the same length everywhere: the merge card,
  its confirmation and the checks name a commit as the git log does.
- The phone's review counts the project's checks as the desk does, by
  check rather than by run, so the two always agree.
- The branch pick in the git log and the comparisons lists a branch made
  while it is open, without opening it again.
- A branch, tag or commit name that git could read as two things, such as
  a branch named like a commit's short id, or a tag and a branch with one
  name, is refused with both readings named. Show, compare, the log,
  branching, tagging and bisect acted on whichever git took first, which
  anything that can make a ref could choose.
- Merging or rebasing onto a branch takes the branch even where a tag has
  its name. The tag was merged or rebased onto instead.
- A remote branch can be checked out when a tag has the same name as it.
  git refused the name as ambiguous.
- Copy refuses a folder that holds Flockdeck's state folder when a link
  leads to it, as Rename does.
- Continuing a rebase whose todo list is larger than 16 MB is refused, with
  a message to finish it in a terminal. The list was read in part, so a
  command after the cut was not checked.
- When a confirmation's action removes the button that opened it, as
  removing a worktree or pruning stale entries does, the focus goes to the
  nearest control still there instead of the top of the page.
- Removing a worktree, making one and pruning stale entries say so when
  done, which a screen reader reads out.
- The phone's Files search shows file names with control and direction
  characters spelled out, as its text results do.
- Control and direction characters are spelled out in five more places:
  the overlap note in Changes, the branches an amend replaces, the branch
  line of the phone's Review, the files Replace in files left alone, and
  the worktree a helper asks to start in.
- The phone's Review shows a merge, cherry-pick, revert or rebase under
  way, with Abort and, for a rebase, Continue, as Changes does on the
  computer. A merge whose conflicts were all resolved to your side can be
  committed from the phone; it had no message box with nothing listed.
- The phone's Start opens a folder when no project is open on the machine.
  It said so and offered nothing to do about it.
- A Watch device's first screen says no project is open and how to become
  an owner, in place of a folder field it could not use. "+ New session"
  says why it is disabled there, and Open says to enter a path while the
  field is empty. The field empties once the folder is open.
- A long project or branch name in the toolbar is cut short, with the whole
  name in its tooltip, so the search field keeps its place.
- With no project open, the phone's Review and Files say to open one in
  Start.
- After Replace in files, the focus goes to what was replaced. The Replace
  button goes with the preview, and the focus was left on the page.
- Enter in the new branch name makes the worktree, on Worktrees and on the
  phone's Review, as Create worktree does.
- When no role can start helpers, Start a team says to tick "Can start
  helpers" on a role under Roles.

## v1.0.10 (11 December 2026)

Security fixes:

- A pull that only fast-forwards no longer runs a checkout filter that
  the repository's own git configuration names. It is refused, as a merge
  or rebase pull is.

- Compare two files side by side: Select for compare in the file tree's
  menu, then Compare with it on another file. The left file can be
  changed and saved there, as in its own tab; the right one is read only.
  Compare with clipboard, in the file tree and the editor, puts a file
  beside the text on the clipboard. Two folders compare the same way, as a
  list of the files added, removed and changed, by folder, where a changed
  file opens beside its namesake.
- Show history for the selected lines, in the editor's menu, lists each
  commit that changed them, newest first, with what it did to those lines.
  Uncommitted changes above them are allowed for, and lines not committed
  yet are said to have no history.
- Tags: the git log shows them beside their commits and makes a
  lightweight or annotated tag from a commit's menu. Branches lists them,
  to push or delete, and deleting one on the remote asks twice.
- Pull asks whether to merge or rebase when the branch has both moved on
  and fallen behind, with Fetch only beside. The answer is kept for the
  project on the host, so every device pulls the same way, and Changes
  says which it is, with Ask again. A pull that stops for conflicts shows
  the operation card.
- Undo last commit, in Changes and on the newest commit in the git log,
  takes the commit off the branch with its changes left staged and its
  message back in the box. A merge or the first commit is refused.
- The git log can be narrowed by author, message text and path, as plain
  text in any case, and a folder's menu in the file tree has Show git
  history for the commits that changed anything under it.
- Compare with branch, in Changes, and Compare with the working tree, on a
  commit of the git log, list the tracked files that differ between it and
  the working tree. Each opens beside the working copy.
- Bisect from here as good, on a commit of the git log, starts a bisect
  with the newest commit as bad. Changes shows the commit to test and how
  many are left, marks it good, bad or skip, names the first bad commit,
  and ends the bisect. Commits are only marked by hand.
- Copy as patch, on a file in Changes, copies the changes to it or the
  checked files. Apply patch from clipboard, in Changes, and Apply patch on
  a .patch or .diff file in the tree, say which files a patch changes and
  apply it once confirmed. A patch with links or submodules, or paths
  outside the checkout or through a link, is refused.
- Stash this file, or the checked files, from a file's menu in Changes. A
  stash can be applied to a new branch made at the commit it was made on,
  from Stashes, where it applies without conflicts.
- Add to .gitignore, in the file tree's menu and on an untracked file in
  Changes, adds a line that matches only that file or folder to the
  checkout's .gitignore, making it if needed. It is saved as a save is, so
  local history keeps the file before and after.
- Moving or renaming a file or folder asks the running language servers
  for the edits the move needs, such as imports, and shows them first, as
  a rename does. The edits are saved, so local history keeps each file
  before them, then the move is made. If an edit would change files
  outside the checkout, it asks before moving without the edits. Moves
  come from the file tree, by dragging a row onto a folder or with Move
  to..., which takes the folder as a path, and from Rename file... on an
  editor tab's menu, where the tab follows the file.
- The file tree has Copy, Paste and Duplicate (Ctrl+C, Ctrl+V and Ctrl+D,
  Cmd on a Mac). A copy takes a free name such as "a copy.txt", leaves
  git's own folders out, and is refused for a link. Local history keeps
  every file of a folder that is moved, copied or deleted, so each can be
  put back.
- New file from a template, in the file tree's menu: a Go file with its
  package named for the folder, a Go test file, a TypeScript module, or
  one of your live templates.
- Run configurations lists the checkout's package.json scripts, each
  added as a configuration with one click. A plain node --test or vitest
  script is added as its own command, so it runs in the test runner; any
  other runs through the package manager its lock file names.
- The test runner runs node --test and vitest configurations too, in the
  same tree as go test: each test file, its suites and tests, with their
  results, times and failures. Rerun this and Rerun failed run only the
  files and tests picked.
- Coverage, beside Test for go test and vitest configurations, runs the
  tests with coverage. The editor then marks each line the tests ran,
  partly ran or missed, and the Tests view lists each package's and file's
  share of statements covered. vitest uses the coverage provider installed
  in the project. "Show coverage in the editor" in the Tests view hides
  the marks.
- Optimize imports, Ctrl+Alt+O (Ctrl+Shift+O on a Mac) or in the editor's
  menu, sorts the file's imports and drops unused ones, as its language
  server does. The file is left unsaved, as after a quick fix.
- Format on save, a setting kept for each project on the host, reformats
  a changed file with its language server before it is saved. A file the
  server cannot format is saved as it is, and the reason is shown.
- Extend selection steps through the pieces of code the file's language
  server names, or through the syntax tree where it names none.
- Bookmarks take a mnemonic, a digit or letter, with Bookmark the line
  with a mnemonic (Alt+Shift+F2, Cmd+Option+F2 on a Mac). The gutter shows
  it in place of the dot, it moves with its line, and typing it in
  Bookmarks puts that bookmark first, for Enter to go to. A Bookmarks view
  in the dock, beside TODO, lists them by file and line, with each line's
  text. A row goes to its line, and Remove takes the bookmark off.
- On the phone, Review has Push..., the same Push dialog as on the
  computer, with force push with lease after an amend or rebase, and
  Branches..., for switching branches and for pushing or deleting tags.
  It also shows how Pull goes in the project, with Ask again.
- On a touch screen, such as a tablet, everything you tap in the full IDE
  is 44 px, as on the phone, and the bars that hold them grow to fit. A
  finger held still for a moment opens the app's menus on an iPhone or
  iPad too.

Fixes:

- Pasting more than about 1 MB into a terminal no longer drops the
  connection to the host. The terminal says the paste is too large to send
  at once.
- A terminal no longer shows some of its output twice when the connection
  is replaced while output is arriving.
- When two windows resize one terminal at the same moment, every window
  ends with the terminal's real size. One could keep the other size, with
  its text fitted to the wrong number of columns.
- The notice that a session is waiting goes when the session ends, from
  this window or another. It stayed, and opened a session that was gone.
- On the phone, what you type while a prompt is being sent stays in the
  field. Only the prompt that was sent is taken out.
- Typing in the merge editor's result no longer changes every line ending
  of a CRLF or CR file to LF when it is saved, and the merge editor lines
  up yours, the result and theirs in a file with mixed line endings.
- A file whose read ends short of the size the host gave is not opened
  for editing, so it cannot be saved over the whole file. Local history
  versions and downloads are checked the same way.
- Replace in files keeps each file it changes in local history, before
  and after, as a save does, so a replace can be undone file by file.
- Merging a session's branch is held back when the project folder has an
  untracked file the branch adds. git refuses most such files, but it
  replaces an ignored one, such as a .env, without a word.
- Local history, when it is over its size, drops the old versions of a
  file saved again and again before the two newest versions of any other
  file. A generated file no longer pushes out the version before a recent
  change, or a deleted file's last version.
- Removing a worktree says how many ignored files it deletes with the
  folder, such as a .env or a local database, how much they hold, and the
  first few of their names. git does not keep them.
- Deleting a branch says the commit it was at, and how to make it again
  there: "Deleted idea at abc1234. git branch idea abc1234 restores it."
  The audit log keeps it too.
- A line the tests did not run has a dashed coverage bar, so it is told
  from a covered line by more than its colour, and the Tests view's status
  says the run's coverage once it ends, for a screen reader.
- The Bookmarks view is one Tab stop: Up and Down move through the
  bookmarks, Enter goes to one and Delete removes it. A screen reader hears
  "line" before each line number.
- The list of files in a folder comparison is one Tab stop named "Files
  that differ", and Up and Down move through it. Each file is read with
  its state, such as "a.txt Changed".
- A screen reader hears each step of a bisect, and the first bad commit
  when it is found. The focus then moves to Show commit rather than being
  lost with the Good, Bad and Skip buttons.
- After Move to... or a drag moves a file or folder, the focus goes to its
  row in the file tree, not the page.
- Filtering the git log tells a screen reader how many commits match, or
  that none does.
- A folder of more than 20,000 entries open in the file tree, such as
  node_modules, is no longer read in full once a second. The host watches
  its time instead and reports the folder when a file is added, removed or
  renamed in it.
- After the disk ran out of room during a local history write, the next
  version recorded could be lost along with the cut-short one. Each now
  starts on a line of its own, and a write that fails is taken back.
- The audit log does the same: an entry written after a write the disk
  cut short is no longer lost with it.
- A save or any other write the disk has no room for now says "the disk
  is full; free some space, then try again", not "something went wrong".
  The text stays in the editor, and the file on disk is the old one.
- When a file open in the editor changes on disk, only the lines that
  changed are replaced. The caret, folds, coverage marks and the lines that
  stay keep their place, where the whole text was replaced and the caret
  went to the top. A bookmark or breakpoint moves with its line when lines
  are added or removed above it.
- A file open in the editor that is too large for its language server no
  longer slows down typing in other files. Its size was measured again on
  every keystroke anywhere.
- A Go file or a Makefile with no indented line yet indents with a tab, as
  gofmt and make want, not four spaces. Reformat code uses the same indent.

## v1.0.9 (11 December 2026)

- A file of 64 KiB to 256 KiB could open with only its first 64 KiB when
  the machine's answer arrived all at once, and saving it then would have
  cut the file short. Reading a file, a diff side, a download or a local
  history version now waits for all of it.

## v1.0.8 (11 December 2026)

Security fixes:

- Continuing a rebase, cherry-pick or revert no longer runs a command or
  merge strategy that something in the repository wrote into git's own
  files. It is refused, naming what was found, and Abort still works.
  Continue on a rebase came in v1.0.7.
- Reverting a hunk, picked lines or a whole file, and taking yours or
  theirs in a conflict, no longer run a checkout filter that the
  repository's own git configuration names.
- Every language server answer, completion and hover included, is
  size-checked before it is read, not only those with their own limit.

- The git log's commit menu has Revert commit, which adds a commit that
  undoes it, and in the checkout's own log "Reset branch to here...", which
  moves the branch back to that commit after a question and leaves the
  files as they are, with the undone changes unstaged or staged. A revert
  that stops for conflicts is resolved and committed like a cherry-pick.
- In a file's diff from Changes, the + or - beside a changed line picks it.
  A hunk with lines picked stages, unstages or reverts only those lines.
- A file's git log has "Show the file at this commit", which opens the file
  read only as that commit had it.
- The conflict tab is a merge editor: yours, the result and theirs side by
  side, kept beside each other by block as they scroll. The gutter beside
  each block takes yours, both or theirs into the result, which can also be
  edited. Ctrl+F7 and Ctrl+Shift+F7 (Cmd on a Mac) go to the next and
  previous block. When git wrote what both sides started from, the block
  also shows yours, the original and theirs in columns, each with Keep.
  "Take yours whole..." and "Take theirs whole..." resolve the file with one
  side after a question, and Apply resolves it once no marker is left.
- A debugger for Go. A run configuration whose command is `go run` or
  `go test` has Debug beside Run, which runs it under Delve (`dlv`) in a
  terminal of the dock. A click left of a line number, or Ctrl+F8, sets a
  breakpoint, kept for the project. The Debug view has Continue (F9), Step
  over (F8), Step into (F7), Step out (Shift+F8) and Stop, the call stack,
  the frame's variables, read as you open them, and watches. Pause stops
  a running program. A breakpoint Delve cannot place, such as on a line
  with no code, shows hollow. Owner devices only.
- In the debugger: a right-click on a breakpoint's dot gives it a
  condition, a hit count, or a log message, which makes it a logpoint that
  writes to the debug terminal instead of stopping. A condition Delve
  cannot read shows hollow, with the reason as the dot's tooltip. Run to
  cursor (Alt+F9, Cmd+F9 on a Mac) runs to the caret's line. Evaluate
  (Alt+F8, Cmd+Option+F8 on a Mac) reads an expression in the frame shown.
  A stopped program's goroutines can be chosen from a list, to see their
  frames and step them.
- Interactive rebase from the git log: "Rebase the commits after this..."
  opens a dialog that reorders the commits after that one and picks,
  rewords, squashes, fixes up or drops each. Commits already on the
  upstream are rewritten only after a second question. A stop for
  conflicts shows the rebase card.
- Push in Changes is "Push...", a dialog that shows the commits a push
  sends and where, and for a new branch whether to track it as the
  upstream. After an amend or a rebase of pushed commits it warns that
  the push replaces commits on the remote and offers only a force push
  with lease, which is refused if the remote branch moved since the last
  fetch.
- A test runner for Go. A run configuration whose command is `go test` has
  Test, which runs it with `-json` into the Tests view of the dock: each
  package, test and subtest with whether it passed, failed or was skipped,
  and how long it took. Choosing one shows its output, where a file and
  line such as `a_test.go:12` opens the editor there. Rerun runs the run,
  or the test chosen, again, and Rerun failed runs again each test with a
  failure, or a single failed subtest on its own. Each `func TestX` of a
  `_test.go` file has a run mark in the gutter to run or debug that test,
  and Ctrl+Shift+F10 and Ctrl+Shift+F9 (Ctrl+Shift+R and Ctrl+Shift+D on a
  Mac) run and debug the test the caret is in. Owner devices only.
- More ways round the code with a language server: Go to implementations
  (Ctrl+Alt+B, Ctrl+Shift+I on a Mac), Go to type definition
  (Ctrl+Alt+Shift+B, Ctrl+Shift+B on a Mac), Call hierarchy (Ctrl+Alt+H,
  Ctrl+Shift+H on a Mac), whose callers or callees open a level at a time
  in the dock, Type hierarchy (Ctrl+Alt+Shift+H, Ctrl+Shift+T on a Mac),
  with supertypes and subtypes, and Quick documentation (Ctrl+Alt+Q, Ctrl+J
  on a Mac), the hover card at the caret. They are in the editor's context
  menu too.
- The Problems tool window (Alt+6, Cmd+Option+6 on a Mac) lists every
  problem the language servers have reported for the checkout, by file,
  with Errors, Warnings and Information to pick which are shown. A click
  goes to the line. In the editor, F2 and Shift+F2 go to the next and
  previous error or warning in the file.
- Live templates. Type an abbreviation and press Tab to write a template,
  then Tab and Shift+Tab move between its fields. Go has iferr, forr, test
  and main, and TypeScript fn and test. Add your own in Settings, Live
  templates, for one language or every language; they are kept on the host,
  never read from a repository, and yours come before the editor's own.
- Search (Shift twice) also finds settings, each opening its page, and
  symbols once a language server of the checkout is running. A click
  between the two Shift presses no longer counts as Shift twice.
- The Debug view's frames, variables and watches, the Tests list, Problems
  and the call and type hierarchies are each one Tab stop, moved round with
  the arrow keys: Right opens an item and Left closes it or goes to the one
  above. Delete on a watch stops watching it. Ctrl+Shift+F8 (Cmd+Shift+F8
  on a Mac) opens the breakpoint dialog for the caret's line, and the debug
  status says the file and line it stopped at. A screen reader hears each
  test's result and each problem's severity.
- The merge editor's banner takes yours, theirs or both for the current
  conflict, the keyboard's way to the gutter's buttons, and a screen reader
  hears each side taken and how many conflicts are left. Moving a commit in
  the rebase dialog is said, and the focus stays on the commit when it
  reaches the top or the bottom. The Live templates page puts the focus in
  the form when it opens, and back on the list when it closes or a template
  is removed.

## v1.0.7 (11 December 2026)

Security fixes:

- Merging, and the new branch, stash, cherry-pick and rebase actions, no
  longer run a checkout filter, merge driver or signing program that the
  repository's own git configuration names. They are refused with the
  setting named, and the same programs in your own global configuration
  are still used.
- Commit and Amend no longer run a signing program that the repository's
  own configuration names.
- A watching device can no longer stop the notifications other devices get
  for a session that waits, by saying it has the session on screen.
- A language server's answer to rename, a quick fix, signature help or
  inlay hints is size-checked before it is read, as other answers were.

- In the editor: sticky lines keep the first lines of the blocks you scroll
  into at the top (a setting under Editor), each name in the breadcrumb goes
  to it, Ctrl+D duplicates, Alt+Shift+Up and Down move the line, and
  Alt+Shift+Right and Left extend and shrink the selection.
- A window that cannot reach its machine names the machine, on the desk and
  on the pairing screen.
- Branches: the branch name at the foot of Changes opens a Branches popup.
  Pick a local or remote branch to check it out, start a new branch from it,
  merge it into the branch checked out, rebase onto it, rename it or delete
  it. A branch that is not merged is deleted only after a second question.
  The git log's commit menu can start a branch at a commit or cherry-pick it.
  A merge, rebase or cherry-pick that stops for conflicts opens them in the
  conflict tabs; the card in Changes continues a rebase or aborts any of them.
- Stash: Stash... in Changes puts the checkout's changes aside with a
  message, and the Stashes tab pops, applies or drops them. Local history
  keeps the files each of these may write over before git runs. A watching
  device sees none of it.
- The window that typed into a terminal last sets its size. Another
  window no longer resizes it by opening it: it shows the same columns in
  smaller text, down to 10 px, then scrolls sideways, and says the terminal
  is sized by another window until you type there.
- Each paired machine has its own push subscription on a phone. A tap
  opens the machine that sent it, a machine's notifications are cleared
  once nothing there waits, forgetting a machine stops its notifications,
  and a subscription the browser renewed is handed to the machine again.
- A second wait within a minute of a notification is told when the minute
  is up instead of not at all, finished and waiting notifications no
  longer hold each other back, and no notification is sent for a session
  you have on screen.
- On the phone: select and copy terminal text, find in the terminal, Ctrl,
  Backspace and New line keys, rename and end a session, and a Latest
  button that also follows each send.
- The pairing poll rests while the page is hidden and backs off while the
  relay cannot be reached, an expired pairing leaves the list, a relay
  limit is told apart from a machine that is off, and the phone names the
  machine before its first connection.
- A remote window that cannot reach its machine, or that the machine
  refused, can choose another machine, and forget one that refused it,
  on the phone and on the desktop. Before, the phone offered only Retry.
- A phone that wakes, comes back to the page or changes network connects
  again at once, instead of waiting up to a minute.
- When the page and the machine run different versions, the window says
  to reload the page or update Flockdeck on the machine, and offers Reload.
- A tap on a notification that opens the remote page goes straight to
  the machine when only one is paired. With more, the list says one of
  them needs you.
- The phone's field for Claude keeps the lines of pasted text, and leaves
  case and spelling as typed. A prompt is no longer typed twice by a
  second tap, or by sending again after its Enter was lost.
- On an iPhone or iPad, the push settings say to open Flockdeck from the
  Home Screen, where Safari allows push.
- A watching device is told how to become an owner, and sees the checks
  on the phone's review tab.
- Rename (Shift+F6) shows every file and line it changes before it changes
  anything, then saves the files, so local history keeps the version before
  each. A file with unsaved edits keeps the rename unsaved with them.
- Alt+Enter (Ctrl+Enter or Option+Enter on a Mac) offers the server's
  refactorings and Organize imports as well as its quick fixes. Only those
  that edit files in the checkout are offered.
- Typing ( or , in a call shows its signature, with the argument being
  typed in bold. Ctrl+Shift+Space (Cmd+Shift+Space on a Mac) shows it, and
  Escape hides it.
- Inlay hints, such as types and parameter names, can be turned on in
  Settings, under Editor. They are off by default.
- The editor's language server keys are in the shortcuts list.
- Moving the caret or typing no longer draws the file tree, Structure, the
  TODO list or an open git log again. With a 20,000-line file, its 2,000
  symbols in Structure and 500 TODO items, a caret move takes about a sixth
  of the time it did; with 5,000 rows open in the file tree or 2,100 commits
  in the git log it is about a thousand times quicker.
- The file tree, Structure, the session list and the team's lists are each
  one Tab stop. The arrow keys move in them, Tab leaves, and coming back lands
  on the item used last. Typing letters goes to the next name that starts
  with them. Screen readers hear the two trees as trees, with each row's
  level.
- A tool window's shortcut (Files, Sessions, Changes, Team, Structure) moves
  the focus into the window it shows. Pressed again while the focus is
  there, it hides the window and puts the focus back where it was.
  Worktrees' shortcut moves the focus into its tab, and pressed again there
  puts the focus back and leaves the tab open.

## v1.0.6 (11 December 2026)

- On a Mac, Option with a key types a character, so no shortcut uses Option
  alone there any more. Files, Sessions, Changes, Worktrees and Team are
  Cmd+Option+1 to 5, the terminal is Cmd+Option+0, and the next and previous
  session that needs you are Cmd+Option+] and Cmd+Option+[. These work from a
  terminal too. Run the last configuration again is Cmd+F10, Go to symbol is
  Cmd+Option+O, and in the editor the occurrence keys are Ctrl+G,
  Ctrl+Shift+G and Ctrl+Cmd+G, and Reformat code is Ctrl+Shift+L. Windows
  and Linux keep their keys.
- Shortcuts changed on a Mac apply to Macs, and those changed on Windows or
  Linux apply there, so each keeps a key that works on it. Shortcuts changed
  before this keep applying to Windows and Linux.
- Screen readers hear more of the new views: how many symbols the Structure
  filter leaves, the TODO count when a search ends, the search box's result
  count, a bookmark put on or taken off, what Compare with branch shows, and
  what an amend replaces. Run configurations name their Run and Edit buttons.
  TODO from the search box moves the focus to the TODO view, and picking a
  recent commit message moves it to the message box.
- On a Mac, Back and Forward are Cmd+[ and Cmd+], and Structure is
  Cmd+Shift+7, so Option keeps typing characters such as the en dash. A
  shortcut that works from a terminal can use Cmd on a Mac.
- A bookmarked line has a mark beside its number, and the bookmark moves with
  the line as you edit the file.
- Navigation: Back (Alt+-) and Forward (Alt+=) return to where the caret was
  before going to a definition, a search result, a symbol, a TODO item or any
  other place in a file. Ctrl+E lists the files opened last, Ctrl+Shift+E the
  places jumped from and to, and Ctrl+F2 bookmarks the caret's line, with
  Ctrl+Shift+F2 to list the bookmarks. Each list takes a filter. The lists
  and bookmarks are kept by project in the browser. Every one of these keys
  can be changed in the settings, which now also take - and = with Alt.
- "Amend last commit" in Changes replaces the last commit with the files you
  check and the message in the box, which it fills with the last message. It
  says when that commit is already on a remote branch, where Push will then
  refuse the new one.
- "Recent messages" beside the commit box offers the project's last 20
  commit messages again.
- A checked file's menu in Changes has "Revert N checked files...", which
  reverts them together after one question. Revert questions now say that
  Local history keeps the files as they were.
- A TODO view in the dock lists the comments in the checkout that hold TODO,
  FIXME, HACK or XXX, by file. Click one to open it at its line. The list
  follows changes on disk while it is shown. The words are in Settings >
  Appearance, keys, terminal, and a watching device can see the list too.
- Go to symbol, Structure and Run the last configuration again can have their
  shortcuts changed in the settings.
- Run configurations: a project keeps named commands, each run in a new
  terminal in a folder of the checkout open, from the Run configurations tab
  or the command box. Alt+F10 runs the last one again and replaces its
  terminal. A command that changed since it last ran is shown first, not run.
  The host keeps them in its state directory and never reads them from a
  repository. A watching device sees their names only.
- Settings > Remote and account > Delete account, and `flockdeck remote
  delete-account`, delete the relay account with every computer on it once
  "delete" is typed. Remote access turns off on each, and paired devices are
  kept. While a subscription runs, both say to cancel it from Billing first,
  because deleting the account does not cancel it. The host answers
  `remote.deleteAccount` for Owners at this computer only, so a device
  connected through the relay cannot delete the account.
- Text pasted into a terminal, by keys or from the menu, keeps no control
  characters but tab and line breaks, so copied text cannot end the paste
  early and press keys.
- Local history finds a change made outside Flockdeck, as in a shell,
  within about 15 seconds anywhere in the project, and the first one to a
  file keeps the committed version before it. A change made while a
  session's Bash command runs is credited to that session, or to no one when
  two sessions' commands were running there.
- The git log and a commit's view show which session made a commit, as
  "by" and its name after the author, when the host saw one session's Bash
  command make it or a helper with its own worktree finish with it. These
  are kept as long as local history keeps versions.
- Reformat code formats Python with ruff, which basedpyright cannot do.
  Install it with `pip install ruff`. It follows the project's
  `pyproject.toml`, `ruff.toml` or `.ruff.toml`, and is taken from your PATH,
  never from inside the project. Its lint problems are not shown.
- A Structure tool window (Alt+7) lists the open file's symbols as a tree
  from its language server. It marks the symbol at the caret, folds with the
  arrow keys, filters by name, and Enter or a click goes to the symbol.
- Go to symbol (Alt+Shift+N) opens the search on the checkout's symbols.
  Both keys can be changed in Settings.
- "Compare with branch..." in every file menu, and in the search box for the
  open file, shows the file as a branch has it beside the working copy, with
  any unsaved text. A commit's files, and a file's git log, have "Compare with
  the working copy" to do the same at that commit. A file the branch lacks, a
  file renamed since, and binary files are each said.

- On a phone, a file opened from Files has Local history and Git history
  buttons. What they open stacks on top, and Back returns to the file.
- The git log has a branch picker: this checkout's log, or a local
  branch's, which opens as its own tab. A watching device can use it.
- On a touch screen, a long press opens the app's menu in fields, on links
  and on selections. iPhone and iPad show their own edit menu instead.
- Screen readers hear more: what Replace in files found and changed, each
  commit and copy in the git log, and each hunk's and comment's buttons by
  name. The focus stays in place after acting on a hunk, a comment or a
  desktop.
- The app starts faster. Views, the terminal, the editor and each editor
  language load when first shown, and the host sends the app compressed to
  a browser that accepts it. The first script is about a sixth of its
  former size.
- When one of the host's own files, such as its project list or sessions, is
  damaged, the host moves it aside with the time in its name and starts
  without it, instead of not starting. The log names each one, and the Run
  configurations tab says where its file went.
- When a pairing link can't be copied or doesn't work, the message says
  why and what to do.

Security fixes:

- A status line set by a project's own `.claude` settings is no longer run
  by Flockdeck; only the user's own is. With usage reading on, a cloned
  repository's status line command could run before the folder was trusted.
- Listing what a helper changed no longer runs a clean filter that the
  repository's own git configuration names. It compares commits only while
  one is set, and a pipe left in the checkout can no longer hold up a
  helper.
- A language server's answer of more than 4 MB, or with far more items than
  any real server sends, is refused before it is read.
- install.sh follows a redirect only to https, so a download host cannot
  send it to a plain http address.

An idle host does less:

- Watched folders are polled only while a window or device has them open,
  and are no longer checked against the host's own folder at every poll.
- Local history looks for changes made outside Flockdeck less often in a
  project where nothing changes, down to every 2 minutes, and at once when a
  change is seen or a session's Bash command runs.
- Language servers are told of changes on disk less often while nothing
  changes, down to every 5 minutes. A request still checks the disk first.


## v1.0.5 (10 December 2026)

v1.0.4 was tagged without the security fixes below and never released. This is that release with them.

Security fixes for features new in this release:

- Text sent to a session keeps no control characters except tab and newline,
  so a quoted line in a review comment cannot close the paste and press keys.
  Comment text with control characters is refused, and drafts are capped.
- Blame no longer runs a repository's text conversion or clean filter, reads
  no ignore-revs file, and refuses files of 5 MB or more.
- Recording file reads in local history goes through one bounded queue rather
  than a new background job per read.
- Join codes and removing another desktop work only at a computer on the
  account, not from a device through the relay. A device may still remove the
  desktop it is connected to.
- Replace in files refuses a preview or change past 5 MB of output, and stops
  between files when cancelled.
- When git cannot say which files a repository ignores, local history keeps
  nothing from it. Its log now counts towards its size limit.
- A language server on a PATH folder that links into the project is not
  started.

Removed, now that Flockdeck no longer keeps older versions working:

- The first run no longer brings over projects from the old app, and the
  notice about its missing commands is gone, with `projects.dismissCutover`.
- The host no longer carries over the old app's relay account, so the
  account notice in Settings and the `imported` field of `remote.get` are
  gone. Turn remote access on to register.
- The old app's commands, such as `flockdeck msg` and `flockdeck task`, now get
  "unknown command" like any other, not a note that 1.0 removed them.
- The desktop window and `flockdeck` no longer open a 1.0.3 host by its page
  header. A host has to prove it holds the token.
- `hello` no longer answers with a `features` list, which nothing set or read.
- Tags `ide-v*`, the line before v1.0.0, are no longer built, signed or
  offered as updates, and `.github/workflows/ide-release.yml` is gone. A copy
  still on an `ide-v*` build installs v1.0.0 or later by hand.
- `install.sh` and `install.ps1` install only v1.0.0 and later. They refuse a
  `v0.*` version, no longer install a macOS `Flockdeck.app` in
  `~/Applications` or say to delete one, no longer copy an icon for the Linux
  menu entry, and no longer run `update` through `flockdeck-chat.exe`.
- The `.deb` and `.rpm` no longer declare a conflict with the old app's
  `flockdeck` package.
- The privacy policy no longer describes bringing over the old app's relay
  account and projects.
- The updater no longer carries the old app's paths: its own GitHub lookups
  of the latest release, a named release and the release list, the signed
  release and recall lists the site never published, and the Windows console
  twin `flockdeck-chat.exe`.
- `flockdeck -C <dir>`, kept for the old app's shortcuts, is now an unknown
  command. `flockdeck` with no command still opens Flockdeck.
- The site's Enterprise card no longer carries the `#private-relays` anchor
  that v0.2.9 linked to.
- `cmd/sitegen` takes one release, `-release` with `-checksums`, for both the
  install scripts and the download section. `-ide-release` and
  `-ide-checksums` are gone.

Local history:

- The host keeps earlier versions of the text files in your open projects,
  in its own folder on this computer. A version is kept when a file is
  opened, saved, renamed or deleted, when a Claude session edits it, when
  git changes it (a revert, pull, merge or resolved conflict), and when it
  changes on disk. Git's own files, files git ignores, and files that are
  binary or over 1 MB are not kept.
- "Local history" in a file's tab menu or the file tree's menu lists the
  file's versions with when each was written and by whom: you, a session
  by name, or git. Choosing one shows it beside the file as it is now.
- "Restore this version" puts a version back. The file as it was is kept
  first, so a restore can be undone the same way. A device that can only
  watch sees the history but cannot restore.
- "Show history for this folder" in the file tree's menu lists the files
  under a folder with versions kept, deleted files included, so a deleted
  file can be brought back.
- Settings > Appearance, keys, terminal > Local history sets how long versions are kept (30
  days by default) and how much space they take (256 MB by default).

Desktops on the account:

- `flockdeck remote desktops` lists the computers on the relay account, and
  `flockdeck remote remove [desktop]` takes one off it after asking. Only that
  desktop goes; the desktops and devices it added stay. With no name it
  removes this computer, which deletes its relay credential and turns remote
  access off. Paired devices are kept. It cannot be run inside Claude Code.
- The host answers `remote.desktops`, `remote.removeDesktop` and
  `remote.joinCode` for Owners.
- Settings > Remote and account lists the desktops on the account, each with a
  Remove button that asks first. Create code makes a join code here and shows
  the command to run on the other computer.
- Settings no longer sends you to the relay's own pages, which only browsers
  paired with the relay could use. Manage account, Sign in, Send invite, Pair
  by email and Single sign-on are gone, Linked counts only the desktops, and a
  relay with no billing says so. The host drops `remote.emailPairing`.
- Settings reads the account again when its window gets the focus back.

New:

- Comments on a diff. In the branch's diff, a file's uncommitted diff and the
  phone's diff, click a line's number to comment on it, or Shift-click a
  second number to comment on the lines between. "Send to" types every draft
  comment of the worktree into the session working there as one prompt, which
  names each file and line. Drafts are kept on the host until they are sent,
  so the desk and the phone show the same ones. A comment whose lines have
  changed since is listed as outdated.
- Replace in files. Open it with Ctrl+Shift+H (Cmd+Shift+H on a Mac, and
  rebindable in Settings), or from Search: "Replace in files" in the actions,
  or "Replace..." beside a "Text in files" search, which carries the search
  over. Preview lists every match and what it becomes; untick the ones to
  keep, then Replace. With Regex on, $1 is the first group. A file that
  changed since the preview is left as it was and listed, and so is a file
  open in the editor with unsaved edits.

Window, host and remote access:

- The desktop window starts the host again when it stops answering, after a
  crash for example. A host quit from Settings, or with Ctrl+C or a stop
  signal, is not started again.
- A window started from a terminal inside Flockdeck on Windows no longer
  closes when that terminal or the host ends.
- At start the host removes files that a crash left half-written in its
  folder.
- A push notification the relay could not take is tried again for up to 3
  minutes, and counts as sent only once the relay took it.
- Turning remote access off, and changing routes, no longer waits on a relay
  the host is not connected to. Account details give up after 5 seconds.
- Verifying an email for a new relay keeps the old relay and its credential
  until the new one is ready.
- The daily update check is tried again after a failure, and the day is counted
  by the clock, not by time awake.
- On Linux and the BSDs with no display, `flockdeck` starts nothing and says to
  run `flockdeck serve` or use remote access. With `FLOCKDECK_NO_OPEN` set it
  starts the host there and opens nothing.
- The desktop window and `flockdeck` check that the host at the address in
  `host.json` holds the token before they open its page, so a program that took
  the port of a host that died is not given the token. A 1.0.3 host that is
  still running is not opened; quit it and start Flockdeck again.
- With no desktop window installed, `flockdeck` returns once it has opened the
  browser, rather than waiting for the browser to close.
- After Quit, the desktop window says to close it and open Flockdeck again,
  rather than to run `flockdeck serve`.
- A pairing link stays open when the pairing fails at the end, for example
  when the device list cannot be saved, and the notice about that device is
  dropped.
- A push is no longer tried again once the device has turned that kind of
  notification off. Turning "Push to this device" off in a browser that cannot
  push now tells the host.
- When another program holds `host.log` so that it cannot be moved aside, the
  host keeps the older logs, writes on in the same file and tries again a
  minute later.
- A paired browser no longer keeps every ended remote connection in memory.

Terminals:

- A terminal whose stream the host dropped is attached again, and one whose
  process ended says so.
- Terminals stay on screen when the remote connection is replaced.
- A terminal's backlog counts against the connection's memory as it grows, and
  a replay starts at the beginning of a line.

Sessions and images:

- Each project has its own folder for attached images, and every session is
  given it, so "Attach image..." works after a restart. Images are deleted 30
  days after they were attached.
- An image cannot be attached to a session with no process.
- The conversation before a `/clear` can be resumed, and another project's
  earlier conversations are not listed.
- Settings, Notifications has "Also when a session finishes its turn", off by
  default.
- Tabs of sessions that ended while disconnected are closed, and the team is
  told when a session ends.
- The "is waiting" notice goes once the session moves on, and the last turn's
  interrupt notice no longer ends the next turn.
- Session, role and project names cannot hold hidden characters. An imported
  project name with one falls back to the folder's name.
- The session preview shows the role's model.
- New session has an Effort choice, from low to max, kept when the session is
  restarted. It needs Claude Code 2.1.341 or later.
- New session also offers the `auto` and `dontAsk` permission modes.
- Earlier conversations have Fork next to Resume. It starts a new session on a
  copy of the conversation and leaves the original as it was, even while it is
  open in another session. It needs Claude Code 2.1.341 or later.
- With "Read limits from the status line" on, the session header shows the
  model the session runs on now, so a change made with `/model` shows. Session
  info gives the model it started with when the two differ.
- The session header has a "Press Esc" button, which sends Escape to Claude.
- Sessions of a closed project are listed under "Other folders" in Sessions,
  by project, each with Reopen folder. Opening one of those sessions, from the
  list or its notice, offers to reopen the folder.
- "End them and close" also ends the project's sessions that have stopped.
- Usage drops a session once it has ended, also one that ended before its
  first report.
- An ended session reports its exit code rather than -1.
- Resume and Fork start the session on the project's model. A fork of a
  conversation that is open takes that session's model and effort.
- A fork restarted before anything was said in it forks the conversation again
  rather than starting an empty one.
- A helper starts at its parent's effort.
- The session preview says when Start would refuse the command, such as an
  effort or a fork on a Claude Code older than 2.1.341, or no Claude Code.
- On the desk, Next waiting and the waiting list go from the session that has
  waited longest, as the phone does, and Next waiting passes over sessions of
  closed projects.
- Earlier is read again after Resume or Fork, so a conversation just resumed is
  no longer offered.
- A session started on the desk opens even when the session list cannot be read
  straight after.
- A session that goes on working after "Interrupted" is no longer marked idle
  when the host fell behind reading its screen.
- A helper resumed by hand keeps its result in the team.
- On a watch-only device, New session and a conflict tab say "This device can
  only watch." instead of showing an empty form or an error.

Files and editor:

- The file tree can be used with the keyboard, and lists a Windows junction as
  a link.
- A renamed file keeps its tab and its place; a deleted file says so plainly
  and its conflict tab closes.
- An editor keeps its undo and cursor when its tab is switched away.
- A file replaced from disk takes the new line endings; a binary, too large or
  missing file is read again when it changes.
- Moving a folder into itself is refused with a plain message, also when the
  names differ only in letter case on Windows and macOS.
- A text search stops at the number of hits shown.
- Search covers every file of a large checkout, not only the first 50,000, and
  a hit opens at the match rather than at the start of its line.
- A file tab goes to the place it was opened at once; going back to the tab or
  reloading no longer moves the cursor there again.
- A link to a folder inside the project can be opened in the tree. A link that
  leads into the host's state folder is refused, and so is a change made through
  a link into `.git`.
- In a project opened through a link or junction, the junctions inside it can
  be listed and read, and language server renames and quick fixes are no
  longer refused as outside the checkout.
- Moving a folder into itself through a link to it is refused with a plain
  message.
- On Windows and macOS, a file opened under two letter cases is one document
  for the language server.
- A search pattern that matches no text at places in a line, such as `\b`, no
  longer hits every line. A hit is the first match of some text.
- A file that grew past what the connection can take while it was read gets a
  plain refusal rather than "something went wrong".
- On a watch-only device, listing and searching the files of a large project is
  much faster on Windows.
- On Windows a name ending in a dot or a space is refused.
- In a file with mixed line endings, errors, hover, definitions and jumps from
  search land on the right line.
- A definition or hover asked for while the editor is still sending its text
  is answered about the new text.
- Language servers look for changes on disk every 30 seconds rather than every
  5, which is less disk work in a large checkout.
- When the window narrows, editor groups past the room it has are drawn as one,
  and that group's tabs end with "2 groups merged". Its tabs have the usual tab
  menu.
- Shift+F6, or Rename on the hover card, renames a symbol through the language
  server. The edits are made in the open files and left unsaved.
- The editor offers completions from the language server as you type, and on
  Ctrl+Space.
- When a server names more than one definition, they are listed in the results
  dock.
- A server's list of problems made for an older text is dropped, so problems
  are no longer drawn on the wrong line while you type.
- Search in files has "Whole word" and "Regex" (RE2) next to "Match case". A
  pattern that does not compile says why.
- Left, Right, Home and End move along the tabs of the editor groups and the
  docks.
- Closing a dialog or a menu gives the focus back to what opened it, also in
  Safari. A menu with every item disabled still closes on Esc.
- The usage popover gives the focus back to its button when it closes.
- A worktree folder removed and made again at the same path is still watched.
- The editor takes more than one caret. Alt+click adds one, Alt+Shift+drag or
  a middle-button drag selects a column, Alt+J selects the word and then adds
  each next occurrence, Shift+Alt+J takes the newest one out again, and
  Ctrl+Alt+Shift+J selects every occurrence. Alt+J is the editor's while it has
  the focus; elsewhere it still goes to the next session that needs you.
- The editor folds code. Click a marker beside the line numbers, or press
  Ctrl+- to fold the block the caret is in and Ctrl+= to unfold it; with Shift
  they fold and unfold every block. Where the language server names the
  foldable lines, its folds are used, and the syntax folds the rest. Settings
  has a switch for the fold markers.
- Ctrl+Alt+L, or Reformat code in the editor's menu, formats the selection or
  the whole file through the language server. The edits are one change, which
  one undo takes back, and are left unsaved.
- Python files get errors, hover, completion, definitions, usages and rename
  from basedpyright. Install it with `pip install basedpyright`. It checks in
  standard mode unless the project's `pyrightconfig.json` or `pyproject.toml`
  sets another. It uses the Python on your PATH, never one inside the project.
  To use the packages of a project's virtual environment, name it with
  `venvPath` and `venv` in `pyrightconfig.json` or `[tool.basedpyright]`.

Git, worktrees and checks:

- A merge commit's selection is checked before anything is staged, and a file
  with an unresolved conflict cannot be staged.
- A new worktree's branch name is checked against every branch, and what was
  open on a removed worktree is closed.
- The branch diff reads quoted paths, and a diff opens the file in its own
  checkout.
- Previewing a merge says when another merge is under way.
- The review checks count a skipped file whose name is not plain ASCII.
- The Projects buttons say why they are disabled.
- Changes has Unstage, which takes a file out of the commit and leaves the file
  on disk as it is.
- Reverting the new files of a new folder also removes the folders left empty.
  Folders git tracks files in are kept.
- A commit made outside the IDE in a repository with reftable refs shows in
  Worktrees.
- The review reads checks and the merge preview again only when a session in
  its checkout stops working.
- After switching project, Review shows the open project's checks rather than
  those of a worktree of the last one.
- On Windows, checks run the system's `cmd.exe`, not the first one on PATH.
- The git log shows the commits of a checkout, a branch or one file, with
  author and date, a page at a time. Open it with Git log in Changes, Show git
  history in a worktree's menu, or Show git history on a file in the editor,
  its tab, the file tree or Changes. A file's log follows it through renames.
- Opening a commit lists the files it changed, and each opens as a diff of
  that commit.
- Annotate with git blame, in the editor's menu, shows beside each line the
  date and author of the commit that last changed it. Click one, or use Show
  commit in the menu, to open that commit. Lines you have edited and not
  committed show as not committed, also before you save.
- A diff of an uncommitted change has Stage and Revert on each hunk, and
  Unstage on each hunk of what is staged. When a file has both, Not staged and
  Staged switch between them. Revert asks first. A hunk whose file changed
  after the diff was shown is refused; look at the diff again.

Other:

- A `config.json` value of the wrong type falls back to its default; the
  other settings still read.
- A shortcut swap that takes Alt away from a terminal shortcut is refused.
- The phone companion keeps clear of the notch and status bar, and reads its
  worktree merge cards again after git changes.
- The phone's Start has Options, closed at first, with model, role, permission
  mode and effort.
- Tapping a push notification opens the session that is waiting when there is
  exactly one, and the session list otherwise. The tap goes to a window showing
  the phone client when there is one.
- After the host restarts, the sign-in tab no longer keeps a terminal the host
  has closed.
- The phone lists the session that has waited longest first under "Needs you".
- On the phone, a session with no process offers Resume, and a session the
  phone is showing no longer raises a notification of its own.
- A card answered at the desk while the phone was offline still says so when
  the phone reconnects.
- Starting or resuming on the phone no longer stays on "Starting..." when the
  session list cannot be read straight after.
- The spawn MCP server stays up after a request line over 1 MB.
- Exit codes are no longer hidden in the logs.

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

The IDE becomes the next version of Flockdeck. Changes since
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
  coordinate with them, stay on the earlier Flockdeck and set
  `FLOCKDECK_UPDATE=off` before it updates. See the [release notes](../../docs/releases/v1.0.0.md).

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
  and registers once the relay has verified it (#833).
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
