# Debugger

Flockdeck debugs a program from one of the project's run configurations. It
talks to a debug adapter with the Debug Adapter Protocol (DAP). Go comes
first, with Delve's `dlv dap`, and Node second, with js-debug. This page is
the design: what runs where, what the host lets through, and what the window
shows.

## 1. Trust

Debugging a program runs it, so the rules are those of a run configuration
(`runs.start`):

- What runs comes only from a run configuration the host keeps in
  `runs.json`, never from a file in the repository. Opening a project starts
  nothing.
- Every `debug.*` method needs an Owner. A Watch connection gets none of them,
  not even the breakpoints: a stopped program's variables can hold secrets,
  as a configuration's command can. Events go to every connection (4.9 of
  channel.md), so `debug.state` carries only the session, project, run and
  state. Where the program stopped, why, and how it ended come from
  `debug.status`, an Owner method.
- A start names the command the window showed. If it has changed since, the
  host refuses with `conflict`, as `runs.start` does.
- Each start, stop and change of breakpoints goes in the audit log.
- The adapter runs as the person who runs the host, in the checkout's folder,
  as the configuration's own command would.

## 2. Adapters

The host finds the adapter on the PATH, as it finds language servers, or
for js-debug where Settings says. If it isn't there, the Debug button says
what to install. Nothing is downloaded.

The package `internal/debug` reaches each adapter through the `Adapter`
interface: `Open` makes the way to the adapter (a `Link`) and gives the line
typed into the terminal to start it, `Launch` is the launch request's
arguments, `ID` the `adapterID`, `WatchContext` the evaluate context for
watches, and `Children` whether the program is debugged in child sessions.
A `Link` gives the session's connection, then one for each child session.
Delve and js-debug are the two implementations.

### Go: dlv dap

A configuration can be debugged when its command is `go run` or `go test`
followed by build flags, one package and the program's arguments, for
example `go run -tags dev ./cmd/server -port 8080`. The host reads that
command into a DAP `launch` request: mode `debug` or `test`, `program` the
package, `args`, `buildFlags` and `cwd` the configuration's folder. Any
other command cannot be debugged, and the Debug button says why. Shell
syntax (pipes, `&&`, variables, redirects) is refused rather than guessed at.

Delve has no stdio mode, and `--client-addr` (Delve 1.7.3 or later) makes it
connect to the host instead of listening. On Linux and macOS the host
listens on a Unix socket in a folder only this user can open, and starts `dlv dap --client-addr=unix:<path>`. The folder is new
for each session, made 0700 under the system's temporary folder (a socket's
path is limited to about 100 bytes), and removed once Delve connects. On
Windows it listens on a random loopback port and starts
`dlv dap --client-addr=127.0.0.1:<port>`. Either way the listener takes one
connection within 10 seconds, then closes. Delve listens on nothing.

On Windows any local program could connect first. The host looks up the
connection's owning process in the system's TCP table
(`GetExtendedTcpTable`) and ends the session unless that process is the
terminal's shell or runs under it.

Delve runs in a new terminal of the dock, titled with the configuration's
name. By default Delve leaves the program's output on its own stdout, so the
output and input are in that terminal, where a run's are. Closing the
terminal ends the session, and Delve exits when the host disconnects.

When a session ends, however it ends, the host ends what is still running
in its terminal under the shell: js-debug's server, which would take the
next session rather than exit, an adapter that hangs, and anything the
program started that the adapter left. The shell stays, with the output.
On Windows these are the console programs of the terminal's job, and on
Linux the other processes of the shell's session.

### Node: js-debug

js-debug's standalone DAP server, `dapDebugServer.js` from the
`js-debug-dap-v<version>.tar.gz` of its releases, debugs Node.js with
`type: "pwa-node"`. The host finds it as the `debug.jsDebug` path of the
settings, a `.js` file run as `node <path>` or else a program started as it
is, or as `js-debug-adapter` on the PATH, the name its packaged installs
give it. `debug.adapters` says which, or why neither was found.

A configuration can be debugged under js-debug when its command is
`node`, `npm`, `npx`, `pnpm`, `yarn`, `tsx` or `ts-node` with plain
arguments. The launch is `runtimeExecutable` the first word and
`runtimeArgs` the rest, `cwd` the configuration's folder, `console:
"internalConsole"` with `outputCapture: "std"`, so the program's output comes
as `output` events and is written to the terminal like a logpoint's, and
`autoAttachChildProcesses`. `outFiles` and `resolveSourceMapLocations` name
the checkout, not `node_modules`, so a breakpoint in a TypeScript file is
placed through the source maps. `__workspaceFolder` names the checkout too:
js-debug matches source maps against `resolveSourceMapLocations` as globs
and escapes only that folder, so a checkout in a folder such as `app (2)`
or `[work]` is read as it is named. A breakpoint in a script not yet loaded
is answered as not verified; js-debug's `breakpoint` event says when it is
placed, and the window shows it placed from then. The launch has a minute
to be answered, where Delve, which builds the program first, has ten. One test of a node --test or vitest
configuration is debugged with the configuration's own options and
reporter, a name pattern for the test alone, and its file; vitest runs from
the project's `node_modules`.

js-debug listens rather than connecting out, and anything that reaches it
first can start programs as this user, so it never listens on a TCP port.
Its first argument is a path for Node's `listen`: on Linux and macOS a Unix
socket in a new 0700 folder under the system's temporary folder, as for
Delve, and on Windows a named pipe with a random name,
`\\.\pipe\flockdeck-dap-<random>`, whose default security lets only this
user and administrators write to it. The host connects, trying for 10
seconds while js-debug starts, opening the pipe with
`SECURITY_IDENTIFICATION` so the server cannot act as the host. On Windows
the host asks for the pipe's server process (`GetNamedPipeServerProcessId`)
on each connection and ends the session unless it runs under the
terminal's shell.

js-debug's own session only launches. For each Node.js process it sends a
`startDebugging` reverse request; the host answers it, connects again, and
sends the child the `launch` or `attach` request with the configuration
given, then the breakpoints and `configurationDone`, as for a session of its
own. Breakpoints go to every child and not to the parent. At most 32
children are taken in a session. Thread, frame and variable ids from a child
are given to the window with the child's number above bit 32, so ids from
two processes never meet, and each request goes to the child its id names.
The session ends with the parent's.

## 3. The host's part

A package `internal/debug` owns each session. The window never speaks DAP:
it calls a few `debug.*` methods, and the host turns each into DAP requests.
Of the adapter's reverse requests, `startDebugging` is taken from js-debug,
and `runInTerminal` is always refused.

One session can run at a time for each project. A second start ends the
first, as a rerun replaces a run's terminal.

### Methods

| Method | What it does |
| --- | --- |
| `debug.start` | Starts a configuration under the adapter, with the project's breakpoints |
| `debug.startTest` | Debugs one test function of a package folder, as `dlv test` with `-test.run '^Name$'`, or one test of a JavaScript or TypeScript file under js-debug |
| `debug.adapters` | What the host found to debug Node.js with |
| `debug.stop` | Ends the session and the program |
| `debug.continue`, `debug.next`, `debug.stepIn`, `debug.stepOut`, `debug.pause` | The step bar, for one thread |
| `debug.runTo` | Runs a stopped thread to a line of a file in the checkout |
| `debug.threads` | The stopped program's threads, at most 1000 |
| `debug.stack` | A thread's frames, at most 200 |
| `debug.scopes` | A frame's scopes (locals, arguments, globals) |
| `debug.variables` | One variable's children, a page at a time |
| `debug.evaluate` | A watch expression in a frame, at most 1000 bytes |
| `debug.status` | The project's latest session in full |
| `debug.breakpoints` | The project's breakpoints |
| `debug.setBreakpoints` | The breakpoints of one file, by line, each with an optional condition, hit count or log message |

Events: `debug.state` (starting, running, stopped, ended) and
`debug.breakpointsChanged`, each naming only the session or project. The
window then asks `debug.status` or `debug.breakpoints`.

### Breakpoints

The host keeps them in `breakpoints.json`, by project, then by path
relative to the checkout, as lines: at most 500 in a project. A condition
and each `{expression}` of a log message follow the rule for watches below,
and a hit count is a number, or one after `==`, `!=`, `>`, `>=`, `<`, `<=`
or `%`. A path
outside the checkout or into `.git` is refused.
They outlast sessions and restarts, as bookmarks do. They are sent to the
adapter on start and on each change while a session runs. A line the
adapter moves, say to the next statement, is moved in the store too.

### Limits

- A DAP message from the adapter is read up to 4 MiB, with headers of at
  most 8 KiB and at most 100,000 objects and arrays, checked before it is
  decoded. A larger one ends the session with "the debugger sent more than
  Flockdeck reads".
- What goes to the window is cut: a value to 4 KiB, a name or type to 512
  bytes, and a frame's scopes to 16.
- A logpoint's output, from the adapter's `stdout` and `stderr` output
  events, is cut to 4 KiB, loses every control character but newline and
  tab, and is written to the session's terminal as output, never as input.
- A message to the window is at most 1 MiB, within the channel's own limit
  (4.9 of channel.md).
- `debug.variables` returns at most 100 children a call. An array or slice
  with more is paged with DAP's `start` and `count`, and the window shows
  "Show 100 more".
- Delve is launched with `maxStringLen` 1000 and `maxArrayValues` 100 (its
  defaults are 512 and 64), and cuts a value it shows at 256 characters
  itself. Delve pages only arrays and slices; a map or struct shows what
  Delve loaded.
- Nothing is expanded until the window asks. A stop fetches the top frame's
  scopes and the first page of locals, and nothing else.
- Watches are evaluated only while stopped, at most 20, in the selected
  frame, never in the `repl` context, where Delve also takes its own `dlv`
  commands. Delve gets DAP's `watch` context, and js-debug gets `hover`, in
  which it has V8 refuse an expression with side effects. The host refuses
  an expression that starts with `call` (which runs a function in the
  program) or `dlv`. `setVariable` takes a value held to the same rule, and
  there is no `setExpression`.

## 4. The window

Quiet: no new colours apart from the breakpoint dot and the line the program
stopped on. The JetBrains keys.

### Breakpoints in the gutter

```
  12 │   if err != nil {
● 13 │       return err          a click left of the number sets one
  14 │   }
○ 20 │   x := f()                hollow: not placed by the adapter yet
➜ 21 │   y := g(x)               the stopped line, with a band across it
```

A click in the space left of a line number sets or clears a breakpoint, and
Ctrl+F8 does it at the caret. Breakpoints show whether or not a session
runs. A Watch window shows no breakpoints and offers no Debug.

### Starting

The run configurations list gets Debug beside Run. A configuration that cannot be debugged has Debug
greyed out with the reason on hover.

### The Debug view

A view of the dock, beside Terminal and TODO, opens when a session starts:

```
┌ Debug: server ─────────────────────────────────────────────────────────┐
│ ▶ Continue  ⤼ Over  ↓ Into  ↑ Out  ‖ Pause  ■ Stop     Stopped: breakpoint │
├──────────────────────┬─────────────────────────────────────────────────┤
│ Frames               │ Variables                                       │
│ ➜ handle  server.go:21│ ▸ req   *http.Request                            │
│   serve   server.go:88│   n     3                                         │
│   main    main.go:14  │ ▾ opts  Options                                   │
│                      │     Port  8080                                   │
│ Thread  1 main  ▾    │ Watches                                          │
│                      │   len(items)  4                                  │
│                      │   + Add watch                                    │
└──────────────────────┴─────────────────────────────────────────────────┘
```

- The step bar: Continue (F9), Step over (F8), Step into (F7), Step out
  (Shift+F8), Run to cursor (Alt+F9), Pause and Stop. Buttons that do nothing in the current
  state are greyed out with the reason.
- Frames lists the stopped thread's call stack, and when the program has
  more than one thread a picker switches between them. Choosing a frame opens its file at its line and shows its
  variables.
- Variables is a tree of the frame's scopes. A row expands only when
  clicked.
- Watches are expressions typed in, kept per project, evaluated in the
  chosen frame at each stop.
- The program's output stays in its terminal.

On a phone, debugging is not offered in this version.

## 5. Order of work

1. Go: gutter breakpoints kept per project, start from a run configuration,
   stop at breakpoints, continue, step over, into and out, the call stack,
   and local variables expanded on demand. Tests use a fake adapter, as the
   language server tests use `fakels`.
2. Watches, pause, and moved or unplaced breakpoints.
3. Conditions, hit counts, logpoints, run to cursor, Evaluate, and
   choosing a thread. Run to cursor is a breakpoint added until the next
   stop, since Delve has no request of its own for it. Pause stops every
   goroutine, so the thread chosen is the one shown and stepped.
4. Node with js-debug: run configurations and single tests, child
   sessions for each process, and the settings path.
