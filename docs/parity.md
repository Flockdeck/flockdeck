# Parity of the new interface with the old

This file is written by `go run ./cmd/parity -w`. Do not edit it: change `cmd/parity/classify.go` or the interface and write it again. A test in `cmd/parity` fails when this file is out of date, and when the old interface does something that is neither done, replaced, cut nor owned by a task.

It compares two lists the sources hold: the actions of the key table (`ui/help/keys.go`) against what the new shell runs, and the control-socket commands the old interface sent (the frozen list in `cmd/parity/oldcommands.txt`; the old interface was deleted) against the ones the new interface sends. It does not look at the pane sockets or the pages the old interface fetches, and it cannot see an old feature that has no action or command of its own. See [what this does not cover](#what-this-does-not-cover).

## Summary

| | Actions | Commands |
| --- | --- | --- |
| done | 45 | 112 |
| replaced | 0 | 6 |
| cut | 14 | 23 |
| planned | 0 | 14 |
| unclassified | 0 | 0 |
| total | 59 | 155 |

Done means the new interface runs the action or sends the command under that name. Replaced means it sends another command for it. Cut is on purpose. Planned names the task on the board that owns it.

## Cut on purpose

The old interface let a person tile, split, move and broadcast to panes. The new one shows a team as a graph and does not do these. Nothing else is cut.

| Kind | Name | Why |
| --- | --- | --- |
| action | `splitRight` | Tiling and splitting panes is cut; the team is a graph. |
| action | `splitDown` | Tiling and splitting panes is cut; the team is a graph. |
| action | `splitRightChoose` | Tiling and splitting panes is cut; the team is a graph. Starting an agent with a chosen agent is the start flow. |
| action | `splitRightShell` | Tiling and splitting panes is cut; the team is a graph. Starting a shell is the start flow. |
| action | `movePaneLeft` | Moving and merging panes and tabs is cut; the team is a graph. |
| action | `movePaneRight` | Moving and merging panes and tabs is cut; the team is a graph. |
| action | `movePaneUp` | Moving and merging panes and tabs is cut; the team is a graph. |
| action | `movePaneDown` | Moving and merging panes and tabs is cut; the team is a graph. |
| action | `movePaneToNewTab` | Moving and merging panes and tabs is cut; the team is a graph. |
| action | `tilePanes` | Tiling and splitting panes is cut; the team is a graph. |
| action | `mergeAllTabs` | Moving and merging panes and tabs is cut; the team is a graph. |
| action | `toggleBroadcast` | Broadcasting to panes is cut; a manager sends to its team. |
| action | `toggleBroadcastMember` | Broadcasting to panes is cut; a manager sends to its team. |
| action | `promptAll` | Broadcasting to panes is cut; a manager sends to its team. It opens the prompt bar aimed at the focused pane, which the new prompt (paneSend) covers; with broadcast on it reached every member. |
| command | `clearRoutingLog` | Clearing the routing history is cut; Flockdeck no longer reads routing.jsonl and leaves the file for the user to delete. |
| command | `dismissTip` | The hint bar of tips is cut; help is under F1. |
| command | `mergeAllTabs` | Moving and merging panes and tabs is cut; the team is a graph. |
| command | `mergeTab` | Moving and merging panes and tabs is cut; the team is a graph. |
| command | `movePane` | Moving and merging panes and tabs is cut; the team is a graph. |
| command | `movePaneDir` | Moving and merging panes and tabs is cut; the team is a graph. |
| command | `movePaneToNewTab` | Moving and merging panes and tabs is cut; the team is a graph. |
| command | `movePaneToTab` | Moving and merging panes and tabs is cut; the team is a graph. |
| command | `setWeights` | Tiling and splitting panes is cut; the team is a graph. |
| command | `splitPane` | Tiling and splitting panes is cut; the team is a graph. |
| command | `swapPanes` | Moving and merging panes and tabs is cut; the team is a graph. |
| command | `taskAdd` | The task board is cut; the interface no longer draws it and the manager keeps its own list. |
| command | `taskAssign` | The task board is cut; the interface no longer draws it and the manager keeps its own list. |
| command | `taskBranch` | The task board is cut; the interface no longer draws it and the manager keeps its own list. |
| command | `taskGet` | The task board is cut; the interface no longer draws it and the manager keeps its own list. |
| command | `taskList` | The task board is cut; the interface no longer draws it and the manager keeps its own list. |
| command | `taskNote` | The task board is cut; the interface no longer draws it and the manager keeps its own list. |
| command | `taskPrune` | The task board is cut; the interface no longer draws it and the manager keeps its own list. |
| command | `taskStatus` | The task board is cut; the interface no longer draws it and the manager keeps its own list. |
| command | `tilePanes` | Tiling and splitting panes is cut; the team is a graph. |
| command | `toggleBroadcast` | Broadcasting to panes is cut; a manager sends to its team. |
| command | `toggleBroadcastMember` | Broadcasting to panes is cut; a manager sends to its team. |
| command | `toggleZoom` | Tiling and splitting panes is cut; the team is a graph. The drawer has its own maximise. |

## Planned, by task

| Task | Actions | Commands |
| --- | --- | --- |
| T134 (C8, GitHub) |  | `ghChecks`, `ghInstall`, `ghIssue`, `ghIssueComment`, `ghIssueCreate`, `ghIssues`, `ghLogin`, `ghLoginCancel`, `ghLogout`, `ghPR`, `ghPRComment`, `ghPRCreate`, `ghPRs`, `ghStatus` |

## Known gaps

The old interface was deleted with these missing from the new one. They are chosen, not forgotten.

- GitHub view: Pull requests, issues, check runs and the gh sign-in. The gh* commands still work on the server; nothing in the new interface sends them (T134).
- Recording a structured pane: A structured pane has no terminal transcript to record, and the recorder for its protocol has no start, stop or privacy wording yet (T145).
- Phone team view: The phone app still shows the roster. It does not read the relay form of the team (docs/team-graph.md, section 9a) yet.
- Tips bar: The hint bar of tips is cut; help is under F1.
- Tiling: Splitting, moving, tiling and broadcasting to panes is cut; the team is a graph.
- Not run on Linux, macOS or with -race: The new interface was tested on Windows only, and no real phone was paired through the relay.

## Safety and security controls

These are safety and security controls the new interface has to send. The list is empty: autoReview, autoReviewDefault and jevKey are built. A command added to blocksRetirement in classify.go appears here with its owner and the task that waits for it (T162 was the flip).

| Command | Owner | Gate | What it is |
| --- | --- | --- | --- |

## Actions of the key table

| Action | What it is | Status | |
| --- | --- | --- | --- |
| `splitRight` | Split right (agent) (Ctrl+Shift+D) | cut | Tiling and splitting panes is cut; the team is a graph. |
| `splitDown` | Split down (agent) (Ctrl+Shift+E) | cut | Tiling and splitting panes is cut; the team is a graph. |
| `splitRightChoose` | Split right (choose agent)… | cut | Tiling and splitting panes is cut; the team is a graph. Starting an agent with a chosen agent is the start flow. |
| `splitRightShell` | Split right (shell) | cut | Tiling and splitting panes is cut; the team is a graph. Starting a shell is the start flow. |
| `movePaneLeft` | Move pane left (Ctrl+Shift+←) | cut | Moving and merging panes and tabs is cut; the team is a graph. |
| `movePaneRight` | Move pane right (Ctrl+Shift+→) | cut | Moving and merging panes and tabs is cut; the team is a graph. |
| `movePaneUp` | Move pane up (Ctrl+Shift+↑) | cut | Moving and merging panes and tabs is cut; the team is a graph. |
| `movePaneDown` | Move pane down (Ctrl+Shift+↓) | cut | Moving and merging panes and tabs is cut; the team is a graph. |
| `movePaneToNewTab` | Move pane to a tab of its own | cut | Moving and merging panes and tabs is cut; the team is a graph. |
| `tilePanes` | Tile these panes evenly | cut | Tiling and splitting panes is cut; the team is a graph. |
| `zoomPane` | Zoom pane (Ctrl+Shift+Z) | done |  |
| `restartPane` | Restart pane | done |  |
| `lockPane` | Lock pane | done |  |
| `recordPane` | Start recording | done |  |
| `exportTranscript` | Export transcript | done |  |
| `revealTranscript` | Reveal transcript | done |  |
| `paneInfo` | Pane info (Ctrl+Shift+Y) | done |  |
| `closePane` | Close pane (Ctrl+Shift+W) | done |  |
| `newAgentTab` | New agent tab (Ctrl+Shift+T) | done |  |
| `newAgentTabChoose` | New agent tab (choose agent)… | done |  |
| `newShellTab` | New shell tab (Ctrl+Shift+N) | done |  |
| `nextTab` | Next tab (Ctrl+Tab) | done |  |
| `prevTab` | Previous tab (Ctrl+Shift+Tab) | done |  |
| `selectTab` | Select tab by number (Alt+1 … Alt+9) | done |  |
| `mergeAllTabs` | Merge every tab into this one | cut | Moving and merging panes and tabs is cut; the team is a graph. |
| `moveTabLeft` | Move tab left | done |  |
| `moveTabRight` | Move tab right | done |  |
| `toggleBroadcast` | Toggle broadcast (Ctrl+Shift+B) | cut | Broadcasting to panes is cut; a manager sends to its team. |
| `toggleBroadcastMember` | Add this pane to broadcast, or take it out | cut | Broadcasting to panes is cut; a manager sends to its team. |
| `promptAll` | Prompt all panes (Ctrl+Shift+P) | cut | Broadcasting to panes is cut; a manager sends to its team. It opens the prompt bar aimed at the focused pane, which the new prompt (paneSend) covers; with broadcast on it reached every member. |
| `makeBaton` | Make baton: hand this pane's work to another agent | done |  |
| `agents` | All agents across projects (Ctrl+Shift+A) | done |  |
| `closeFinishedPanes` | Close finished panes — idle agents and cleanly exited panes, in every open project | done |  |
| `startTeam` | Start a team — a manager agent that starts the rest | done |  |
| `team` | Team — this project's agents and messages (Ctrl+Shift+M) | done |  |
| `apiKeys` | API keys… | done |  |
| `worktrees` | Worktrees (Ctrl+Shift+G) | done |  |
| `changes` | Review changes, commit and push (Ctrl+Shift+S) | done |  |
| `palette` | Command palette (Ctrl+Shift+K) | done |  |
| `nextRegion` | Move to the next part of the window (F6) | done |  |
| `prevRegion` | Move to the previous part of the window (Shift+F6) | done |  |
| `findInTerminal` | Find in terminal (Ctrl+Shift+F) | done |  |
| `findPane` | Find pane (Ctrl+Shift+L) | done |  |
| `history` | Resume — reopen a past conversation (Ctrl+Shift+R) | done |  |
| `projects` | Projects (Ctrl+Shift+O) | done |  |
| `nextNeedsYou` | Next agent that needs you (Ctrl+Shift+U) | done |  |
| `prevNeedsYou` | Previous agent that needs you (Ctrl+Shift+J) | done |  |
| `managerBar` | Message the manager (Ctrl+Shift+H) | done |  |
| `help` | Help (F1) | done |  |
| `settings` | Settings (Ctrl+,) | done |  |
| `toggleRail` | Expand or collapse the rail (Ctrl+B) | done |  |
| `fontUp` | Increase font size (Ctrl+=) | done |  |
| `fontDown` | Decrease font size (Ctrl+-) | done |  |
| `fontReset` | Reset font size (Ctrl+0) | done |  |
| `remote` | Flockdeck Remote… | done |  |
| `helpers` | Helper apps… | done |  |
| `openRecordings` | Open recordings folder | done |  |
| `detach` | Detach — close the window, leave agents running | done |  |
| `quit` | Quit — stop every agent in every project | done |  |

## Commands the old interface sends

| Command | Status | |
| --- | --- | --- |
| `accentColor` | done |  |
| `addRepoToGroup` | done |  |
| `agents` | done |  |
| `approveBaton` | done |  |
| `archiveProject` | done |  |
| `autoReview` | done |  |
| `autoReviewDefault` | done |  |
| `browse` | done |  |
| `changes` | done |  |
| `checkForUpdate` | done |  |
| `clearRoutingLog` | cut | Clearing the routing history is cut; Flockdeck no longer reads routing.jsonl and leaves the file for the user to delete. |
| `closeFinishedPanes` | done |  |
| `closePane` | done |  |
| `closeProject` | done |  |
| `closeTab` | replaced | sent as `uiPrefs`. Goal tabs are archived, not closed |
| `commit` | done |  |
| `conflictRadar` | done |  |
| `conversations` | done |  |
| `cursorBlink` | done |  |
| `cursorStyle` | done |  |
| `detach` | done |  |
| `diff` | done |  |
| `dismissTip` | cut | The hint bar of tips is cut; help is under F1. |
| `exportTranscript` | done |  |
| `findPane` | done |  |
| `focusPane` | done |  |
| `fontFamily` | done |  |
| `fontSize` | done |  |
| `ghChecks` | planned | T134 (C8, GitHub) |
| `ghInstall` | planned | T134 (C8, GitHub) |
| `ghIssue` | planned | T134 (C8, GitHub) |
| `ghIssueComment` | planned | T134 (C8, GitHub) |
| `ghIssueCreate` | planned | T134 (C8, GitHub) |
| `ghIssues` | planned | T134 (C8, GitHub) |
| `ghLogin` | planned | T134 (C8, GitHub) |
| `ghLoginCancel` | planned | T134 (C8, GitHub) |
| `ghLogout` | planned | T134 (C8, GitHub) |
| `ghPR` | planned | T134 (C8, GitHub) |
| `ghPRComment` | planned | T134 (C8, GitHub) |
| `ghPRCreate` | planned | T134 (C8, GitHub) |
| `ghPRs` | planned | T134 (C8, GitHub) |
| `ghStatus` | planned | T134 (C8, GitHub) |
| `gitFetch` | done |  |
| `gitPull` | done |  |
| `gitPush` | done |  |
| `groupProjects` | done |  |
| `helpSeen` | done |  |
| `helperInstall` | done |  |
| `helperOpen` | done |  |
| `helperPlan` | done |  |
| `helperStart` | done |  |
| `helperStop` | done |  |
| `helperUninstall` | done |  |
| `helpers` | done |  |
| `installVersion` | done |  |
| `jevKey` | done |  |
| `jevStatus` | done |  |
| `keyClear` | done |  |
| `keySet` | done |  |
| `keys` | done |  |
| `listVersions` | done |  |
| `lockPane` | done |  |
| `makeBaton` | done |  |
| `mergeAllTabs` | cut | Moving and merging panes and tabs is cut; the team is a graph. |
| `mergeTab` | cut | Moving and merging panes and tabs is cut; the team is a graph. |
| `movePane` | cut | Moving and merging panes and tabs is cut; the team is a graph. |
| `movePaneDir` | cut | Moving and merging panes and tabs is cut; the team is a graph. |
| `movePaneToNewTab` | cut | Moving and merging panes and tabs is cut; the team is a graph. |
| `movePaneToTab` | cut | Moving and merging panes and tabs is cut; the team is a graph. |
| `moveTab` | done |  |
| `msgList` | done |  |
| `msgSeen` | done |  |
| `msgSend` | done |  |
| `newTab` | done |  |
| `nextTab` | replaced | sent as `uiPrefs`. Goal tabs, stepped |
| `notifications` | done |  |
| `openProject` | done |  |
| `openRecordings` | done |  |
| `paneInfo` | done |  |
| `presence` | done |  |
| `prevTab` | replaced | sent as `uiPrefs`. Goal tabs, stepped |
| `pushAnonymous` | done |  |
| `pushDelay` | done |  |
| `pushNotify` | done |  |
| `quit` | done |  |
| `railExpanded` | done |  |
| `railWidth` | done |  |
| `recents` | done |  |
| `recordPane` | done |  |
| `refreshAgents` | done |  |
| `remoteDevices` | done |  |
| `remoteDisable` | done |  |
| `remoteEnable` | done |  |
| `remoteMove` | done |  |
| `remotePair` | done |  |
| `remoteReconnect` | done |  |
| `remoteRemove` | done |  |
| `remoteRename` | done |  |
| `remoteRevoke` | done |  |
| `remoteUnverify` | done |  |
| `remoteVerify` | done |  |
| `removeProject` | done |  |
| `removeRepoFromGroup` | done |  |
| `renameGroup` | done |  |
| `renameProject` | done |  |
| `renameTab` | replaced | sent as `uiPrefs`. A goal tab's name |
| `reorderProjects` | done |  |
| `resetKeybinding` | done |  |
| `resetKeybindings` | done |  |
| `resetTips` | done |  |
| `restart` | done |  |
| `restartPane` | done |  |
| `restartWithBaton` | done |  |
| `resumeConversation` | done |  |
| `revealPane` | done |  |
| `revealTranscript` | done |  |
| `save` | done |  |
| `saveBaton` | done |  |
| `screenReader` | done |  |
| `scrollback` | done |  |
| `selectProject` | done |  |
| `selectRepo` | done |  |
| `selectTab` | replaced | sent as `uiPrefs`. Goal tabs, shown by number or step; the active one is kept |
| `sendPrompt` | replaced | sent as `paneSend`. Prompting one pane; prompting all is cut |
| `setAgentDefault` | done |  |
| `setDeviceRole` | done |  |
| `setKeybinding` | done |  |
| `setRouting` | done |  |
| `setWeights` | cut | Tiling and splitting panes is cut; the team is a graph. |
| `splitPane` | cut | Tiling and splitting panes is cut; the team is a graph. |
| `startAgent` | done |  |
| `startFromBaton` | done |  |
| `statusLine` | done |  |
| `swapPanes` | cut | Moving and merging panes and tabs is cut; the team is a graph. |
| `taskAdd` | cut | The task board is cut; the interface no longer draws it and the manager keeps its own list. |
| `taskAssign` | cut | The task board is cut; the interface no longer draws it and the manager keeps its own list. |
| `taskBranch` | cut | The task board is cut; the interface no longer draws it and the manager keeps its own list. |
| `taskGet` | cut | The task board is cut; the interface no longer draws it and the manager keeps its own list. |
| `taskList` | cut | The task board is cut; the interface no longer draws it and the manager keeps its own list. |
| `taskNote` | cut | The task board is cut; the interface no longer draws it and the manager keeps its own list. |
| `taskPrune` | cut | The task board is cut; the interface no longer draws it and the manager keeps its own list. |
| `taskStatus` | cut | The task board is cut; the interface no longer draws it and the manager keeps its own list. |
| `teamClose` | done |  |
| `teamUnwatch` | done |  |
| `teamWatch` | done |  |
| `theme` | done |  |
| `tilePanes` | cut | Tiling and splitting panes is cut; the team is a graph. |
| `toggleBroadcast` | cut | Broadcasting to panes is cut; a manager sends to its team. |
| `toggleBroadcastMember` | cut | Broadcasting to panes is cut; a manager sends to its team. |
| `toggleZoom` | cut | Tiling and splitting panes is cut; the team is a graph. The drawer has its own maximise. |
| `updates` | done |  |
| `worktreeAdd` | done |  |
| `worktreePrune` | done |  |
| `worktreeRemove` | done |  |
| `worktrees` | done |  |

## Commands only the new interface sends

`approveChallenge`, `approveMerge`, `attachImage`, `changesUnwatch`, `changesWatch`, `commentAdd`, `confirmChecks`, `conversationClose`, `conversationDetail`, `conversationOlder`, `conversationOpen`, `conversationSearch`, `deskConfirmAnswer`, `diffContext`, `diffHunks`, `graphUnwatch`, `graphWatch`, `mergeBranch`, `paneName`, `paneSend`, `panes`, `permissionAnswer`, `requestReview`, `runChecks`, `setApprovalsOff`, `setDeviceApprove`, `setDeviceControl`, `structuredCancel`, `structuredExport`, `structuredFiles`, `structuredFork`, `structuredInfo`, `structuredNewConversation`, `structuredQueueClear`, `structuredQueueEdit`, `structuredQueueRemove`, `structuredQueueSendNow`, `structuredResume`, `structuredRewindFiles`, `structuredRewind`, `structuredRuleRevoke`, `structuredRules`, `structuredSessions`, `structuredSet`, `structuredShellRemove`, `structuredShellRun`, `structuredShellSend`, `structuredShellStop`, `structuredSignInCancel`, `structuredSignIn`, `structuredUnwatch`, `structuredWatch`, `uiPrefs`, `unapproveMerge`, `wakeSwitch`

## What this does not cover

- The pane sockets (`/ws/pty`, `/ws/artifacts`) and the pages the old interface fetches (`help.json` and the like). Only the control socket's `cmd` names are compared.
- A feature with no action or command of its own, such as a dialog that opens from a click on a title, or how a screen reader hears a row. This list says a command exists, not that its screen is as good.
- A command the old interface builds from a name it was sent. The places that do are listed in `classify.go` (`dynamicSites`) and the test fails when a new one appears.
- Whether a command classified as replaced does everything the old one did.
