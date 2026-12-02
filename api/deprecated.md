# Deprecated and removed

A field marked deprecated in `catalog.json` (`deprecated`) and the schema stays in the push until the major version is raised. API 2.0 removed everything 1.x had deprecated, so the list is empty. This file says what was removed and what a client has to change, and how the next removal is done.

## Removed in 2.0

API 2.0 ships in desktop release 0.10. It removes the task board and the fields 1.x had deprecated, in one major version.

The task board:

- The commands `taskAdd`, `taskAssign`, `taskBranch`, `taskDepends`, `taskEstimate`, `taskGet`, `taskList`, `taskNote`, `taskPrune`, `taskStatus` and `taskTeam`, and the message `tasks`. A server answers each of them as `unsupported`, like any command it has no handler for.
- In the `team` message: `tasks`, `openHidden`, `finishedHidden`, `boardError`, `counts.tasks` and `counts.open`, and `open` and `task` on a roster entry. In the `teamResult` message: `task`, `told` and `pruned`.
- In the `graph` message: `nodes[].task`, `teams[].taskId`, `boardError`, the `waitingOn.kind` values `reviewer` and `task`, the needs kind `returned` and the needs item field `task`. A worker waiting for review is an idle pane.
- In the `changesTeam` message: `taskId` on a branch.
- In the commands: the `title`, `spec` and `depends` fields.

The fields 1.x deprecated (`nodes[].stuck`, `below`, `needYou`, `depth`, `spendPartial`, `spendIncludesPartial`, `teams[].spendUSD`, `spendPartial`, `spendIncludesPartial` and `teams[].caps[].used`) are no longer sent. Three entries only ended their warning and the data stays: `nodes[].lastOutput`, `teams[].needs` and `soloNeeds`. `docs/team-graph.md` has the table of what a client does instead.

The tasks themselves: Flockdeck no longer reads `.flockdeck/team/tasks.json`. The file is not deleted. The history stays on disk, and a person can delete it by hand.

### Clients

- The desktop interface (`ui/`) stopped reading the task fields and the ten deprecated fields before the server stopped sending them (T203 push 1).
- The phone app is the web app in flockdeck-remote (`web/app`). An earlier version of this file said nothing in it reads `graph`, `team` or `tasks`. That was checked at `b94f37b` and is wrong since T256 stage 7 (phone commit `26d4b06`, checked at `c49a8ff` on the `sealed-phone8` branch). `web/app/sealedteam.js`, the phone's Team view, reads `nodes[].task` (a task line on each pane and a whole Tasks tab), `nodes[].stuck` and `nodes[].needYou`. It also reads `teams[].needs`, `soloNeeds` and their hidden counts, which stay. It does not read `depth`, `below`, any spend field, `lastOutput` or `caps[].used`.
- The phone checks the API major itself. A phone whose `KNOWN_API_MAJOR` (`web/app/compat.js`) is 1 does not open a 2.0 desktop: `web/app/desktop.js` stops at the hello or state frame and the page says to update the app. The phone release that raises `KNOWN_API_MAJOR` to 2 (flockdeck-remote PR B) must therefore be deployed before the desktop that carries 2.0 is released. Anyone with the app still open has to reload it.
- The relay's compatibility window in `web/app/compat.js` is separate. It compares the desktop's release version (`NEWEST_DESKTOP`, with minors back), not the API major. A phone built for 2.0 against an older desktop is still opened. It loses the task lines, the Tasks tab, the quiet label and the need-you chip if it drops the reads, because the older desktop still sends them.
- `flockdeck-relay` carries frames it does not read. It was searched at `a06dfd4`, `900aa9b` and the T256 worktree: no `task*`, `graph`, `needYou`, `spendUSD`, `soloNeeds` or `boardError` outside its own enrollment "graph".
- `flockdeck-site` and `flockdeck-billing` were not searched when this was written. Search their `origin/main` before the release.

## Removal

A removal is a change that raises `api.major` in `catalog.json`, deletes the field from the schema and `docs/team-graph.md`, regenerates the golden file, and removes the entry from `deprecatedFields` in `internal/server/apiversion.go`. With an entry in the list, a test that sends the field fails until the entry is removed.

## Removed in 1.15

The command `setAgentAddress` and the message `agentAddress` were removed in 1.15 together with the API agents (Anthropic, OpenAI, Google and OpenAI-compatible) and the address fields of the agent list. The per-token model prices in the agent list went too. This was a minor bump, not a major one, because nothing but the settings picker in the desktop interface sent or read them. A server answers `setAgentAddress` as `unsupported`, like any command it has no handler for. A client that still sends it gets that answer and should stop.
