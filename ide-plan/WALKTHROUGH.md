# Clean-machine walkthrough of the Windows zip (T374)

Run on 9 December 2026, Windows 11, Git Bash and PowerShell, against the released `ide-v0.1.2` Windows amd64 zip. The live page <https://docs.flockdeck.ai/ide/first-run.html> was compared with `ide/docs/first-run.md` on origin/main and has the same text.

## Setup

- The zip, `checksums.txt` and `checksums.txt.sig` came from `gh release download`, into a new temp folder. A browser download was not used, so the "Windows protected your PC" step was not seen (the doc already says this).
- The host ran with `APPDATA`, `LOCALAPPDATA`, `USERPROFILE` and `HOME` set to a folder in the temp dir, from a Git Bash window. State landed in the temp `AppData\Roaming\flockdeck-ide`. `%APPDATA%\flockdeck-ide` did not exist before or after, and the newest file under each real flockdeck folder in `%APPDATA%` and `%LOCALAPPDATA%` was the same before and after.
- `claude` was a `claude.cmd` stand-in first on PATH (`cmd //c where claude` listed it first). It answers `--version` with 2.1.400, prints its arguments, writes `hello.txt` and waits for Enter. It sends no hook events.
- The page was driven with one headless Edge (throwaway profile, `--guest --inprivate --disable-sync --no-first-run --disable-features=msImplicitSignin`) over the DevTools protocol. Keys were sent as DOM events, so the real keyboard shortcuts were only tried that way. Edge and the host were stopped afterwards.
- Demo project: `git init` in a temp dir with one commit.

## What matched the doc

- Checksum command printed `True`. `Expand-Archive` made a folder with `flockdeck.exe`, `flockdeck-app.exe`, `LICENSE` and `THIRD-PARTY-NOTICES.md`; `flockdeck.exe version` printed `ide-v0.1.2`.
- `flockdeck.exe serve` printed one line, `Flockdeck is at http://127.0.0.1:<port>/#token=...`. The address opened the page.
- Open a project, "No sessions in demo" with New session and Resume, the file tree, "changed" beside a changed file, the session form and its "Runs" line, the Changes list with Revert, the side-by-side diff ("Uncommitted change. Left: HEAD. Right: on disk."), Commit, Worktrees with the `<project>-<branch>` folder, Review, "Merge into main" with Approve merge, the Merge confirm tab (commits, files, checks), the merge dialog (commit and the commit it goes into), the Usage switch, the Settings sections, the Stop dialog ("1 session is running..."), "Lost connection" after Quit, the second-host message, the port-in-use message, the `--addr` refusal, and "Claude did not start: Claude Code was not found on PATH" with its two links.
- A commit made in the worktree folder outside the IDE showed "clean" in Worktrees within six seconds.
- Quit stopped the host and the stand-in claude; no process from the temp dir was left.

## Where the doc and the product disagree

Fixed in this PR (doc wording, `ide/docs/first-run.md`):

1. **Open a project: "Folder path".** The doc says to type into "Folder path". The label exists but is hidden from sighted users (`.first-open .open-folder .field-label`), so the box has no visible label, placeholder or name. A new reader looks for text that is not on screen. Doc now points at the box under "Choose a folder." (`walkthrough-01-first-screen.png`).
2. **New session: the branch name.** The doc says to pick "New worktree" or "shared". New worktree is selected first and needs a branch name; Start session is grey and the only hint is "Name the branch" beside it. The doc never mentions the Branch field, and the shared button is named "demo (shared)", not "shared" (`walkthrough-03-new-session-form.png`).
3. **Changes: buttons.** The doc lists Revert, a message box and Commit. The panel also has tick boxes, Review, Fetch, Pull and Push. Commit is grey until there is a message and reads "Commit 2" for two ticked files (`walkthrough-06-changes.png`, `walkthrough-07-diff.png`).
4. **After a merge.** The left card says "Blocked: There is nothing to merge." and "Merged as 3b9de8e." together. Accurate, but it reads as a failure. The doc now says what to expect (`walkthrough-15-merged.png`). The product wording is not changed here; see open items.
5. **Usage.** The doc describes only the switch. The popover also lists each session's context, cost, CPU and memory (`walkthrough-16-usage.png`).
6. **After Quit.** The doc says the browser tab says "Lost connection". It is a box, "Lost connection to jim-pc" (the machine's name), over the page, with the footer "Disconnected" (`walkthrough-20-after-quit.png`).
7. **Intro paragraph.** It said the `ide-v0.1.2` steps were not run again. It now says what was run on 9 December and what a stand-in `claude` cannot show.

## Not covered

- Permission cards, and the "working", "waiting" and "finished" states: they need hook events from a real `claude`. The session tab said "starting" the whole time with the stand-in.
- The desktop window (`flockdeck-app.exe`), the installer, the Windows Arm zip, the SmartScreen prompt, remote access, and `checksums.txt.sig` (the guide has no steps for it).
- The narrow (phone) layout.
- Real keyboard shortcuts. Alt+3 worked as a DOM event; Shift twice, F1, Ctrl P, Alt+J and Alt+K were not tried.
- After a restart the old browser tab kept retrying the old address, as the doc says. A new host restored the project but not the session tab.

## Open items for the product (not changed here)

- The merge card could drop the "Blocked:" line once `Merged as` is showing.
- The first screen could show the "Folder path" label or a placeholder.

## Screenshots

`ide-plan/shots/walkthrough-*.png`, in step order: 01 first screen, 02 project open, 03 new session form, 04 session running, 05 file open, 06 changes, 07 diff, 08 commit with no message, 09 and 10 and 11 worktrees, 12 review, 13 merge dialog, 14 merge confirm pane, 15 merged, 16 usage, 17 settings, 18 updates, 19 stop dialog, 20 after quit, 22 Claude not found.
