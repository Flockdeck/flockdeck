# Test runner

Flockdeck runs Go tests the way a JetBrains IDE does: `go test -json`, read
into a tree of packages, tests and subtests, with each one's output. This
page is the design: what runs, what the host lets through, and what the
window shows.

## 1. Trust

Running tests runs code from the repository, so the rules are those of a
run configuration (`runs.start`), as for the debugger (debug.md):

- `tests.start` runs only a run configuration the host keeps, whose command
  is `go test`, read by the same parser as `debug.start` (internal/gocmd).
  The window names the command it showed; if it has changed, the host
  refuses with `conflict`.
- A rerun picks tests of the run: each a package import path, which can
  never start with `-`, and a test name, which goes into a `-run` pattern
  with its regular expression characters quoted. The configuration's own
  `-run` and `-skip` give way to it; every other flag stays.
- `tests.startOne` and `debug.startTest` are the one place a command is
  built from the window's words, for the run mark beside a test function:
  `go test -json . -run '^Name$'` (or `dlv test` with `-test.run`) in a
  folder of the checkout, which `files.Folder` keeps inside it. The name
  must be a test function's: `Test`, `Fuzz` or `Example` and letters,
  digits or `_`, with subtests after `/` for a rerun. This runs no more
  than an Owner could from a configuration of their own.
- Every method needs an Owner. `tests.changed` goes to Watch connections
  too, so it carries only the run's state and counts; the tree and output
  come from `tests.status` and `tests.output`.
- Each start goes in the audit log.

## 2. The host

internal/testrun starts the `go` binary on the host's PATH, never a shell,
in a contained process tree that Stop ends, after the run and when a new
run of the project starts. It reads stdout and stderr together, line by
line; a line that is not a test2json event, such as a build error, is
output outside any package.

Limits:

| What | Limit |
| --- | --- |
| A test's or package's output | its last 64 KiB |
| A run's output in all | 8 MiB, after which output is dropped |
| A line | 1 MiB, past which it is left out |
| Nodes a run lists | 5000 |
| Tests a rerun picks | 200 |
| `tests.changed` | once in 250 ms while running |

A package's folder comes from the `go.mod` at or above the folder go test
ran in, so a file named in a failure can be opened.

## 3. The window

- A go test configuration has Test beside Run and Debug. The Tests view of
  the dock lists the run's tree, with a mark for passed, failed, skipped,
  running or stopped and the time each took; Show passed hides the tests
  that passed.
- Choosing a node shows its output. `name.go:12` opens that file, in the
  test's package folder; a path with a folder is read from where go test
  ran. An absolute path, or one that leaves the checkout, is not linked.
- Rerun runs the whole run again, or the node chosen. Rerun failed picks
  each failed test none of whose subtests failed, so a table test reruns
  only its failed rows, and each failed package with no failed test, such
  as one that did not build. Stop ends a run.
- In a `_test.go` file each top-level `func TestX`, `FuzzX` and `ExampleX`,
  but `TestMain`, has a run mark in the gutter with Run and Debug.
  Ctrl+Shift+F10 and Ctrl+Shift+F9 (Ctrl+Shift+R and Ctrl+Shift+D on a
  Mac, where Cmd+Shift+R reloads the page) run and debug the test the
  caret is in.
- A Watch window has no Tests view and no run marks.
