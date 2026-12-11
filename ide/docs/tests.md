# Test runner

Flockdeck runs tests the way a JetBrains IDE does: `go test -json`,
`node --test` with its JUnit reporter, or `vitest run` with its JSON
reporter, read into a tree of packages (for JavaScript, test files), tests
and subtests, with each one's output, and with coverage if asked. This
page is the design: what runs, what the host lets through, and what the
window shows.

## 1. Trust

Running tests runs code from the repository, so the rules are those of a
run configuration (`runs.start`), as for the debugger (debug.md):

- `tests.start` runs only a run configuration the host keeps, whose command
  is `go test`, read by the same parser as `debug.start` (internal/gocmd),
  or `node --test` or `vitest`, read into plain words by internal/jscmd.
  vitest is the project's own, `node_modules/vitest/vitest.mjs` at or above
  the run's folder within the checkout, run by node.
  The window names the command it showed; if it has changed, the host
  refuses with `conflict`.
- A rerun picks tests of the run: each a package the project's latest run
  listed and a test it listed by name. For Go the package is an import path
  and the names go into a `-run` pattern; for JavaScript the package is a
  test file inside the checkout that does not start with `-`, and the names
  go into `--test-name-pattern` or `--testNamePattern`. Either way the
  regular expression characters are quoted. The configuration's own name
  patterns give way to it; every other flag stays.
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

internal/testrun starts `go` or `node` from the host's PATH, never a shell,
in a contained process tree that Stop ends, after the run and when a new
run of the project starts. It reads stdout and stderr together, line by
line; for Go, a line that is not a test2json event, such as a build error,
is output outside any package.

Limits:

| What | Limit |
| --- | --- |
| A test's or package's output | its last 64 KiB |
| A run's output in all | 8 MiB, after which output is dropped |
| A line | 1 MiB, past which it is left out |
| Nodes a run lists | 5000 |
| Tests a rerun picks | 200 |
| `tests.changed` | once in 250 ms while running |
| Objects and arrays in a vitest report | 100,000 |

A package's folder comes from the `go.mod` at or above the folder go test
ran in, so a file named in a failure can be opened.

node and vitest write their reports whole when they end, so a JavaScript
run's tree fills then. The host looks for the report from the end of the
output, trying at most three lines that could start one, and the lines
before it are the run's own output.

## 3. Coverage

`tests.start` with `coverage` measures which lines the tests ran:

- go test gets `-coverprofile` into a folder of the host's own, made for
  the run in the system's temporary folder and removed once the profile is
  read. A command with its own `-coverprofile`, `-test.coverprofile` or
  `-test.gocoverdir` is refused coverage.
- vitest gets `--coverage.enabled`, the json reporter and the same kind of
  folder, with the provider installed in the project's node_modules:
  `@vitest/coverage-v8`, else `@vitest/coverage-istanbul`. Without one,
  coverage is refused; Flockdeck installs nothing. A command with its own
  `--coverage` options is refused coverage. node --test has none.
- When the run ends the host reads the report into each file's covered
  and total statements and its lines with code as covered, partly covered
  or missed. A Go line is partly covered when blocks on it differ; a
  JavaScript line by the statements that start on it. Files outside the
  checkout are left out.
- The report is read only if it is a regular file, as the tests could
  leave a link or a FIFO in its place. A folder left by a host that
  stopped mid-run is removed when a host starts, once it is a day old.
- `tests.coverage` gives it to an Owner. Watch connections get nothing
  of it: `tests.changed` does not say a run measures coverage.

| What | Limit |
| --- | --- |
| A report read | 32 MiB |
| Files | 5000 |
| Spans of lines, in all | 200,000 |
| A line a report names | 1,000,000 |
| Lines blocks mark, in all | 5,000,000 |
| Objects and arrays in a vitest report | 1,500,000 |

## 4. The window

- A `go test`, `node --test` or vitest configuration has Test beside Run,
  and a `go test` one Debug too. The Tests view of
  the dock lists the run's tree, with a mark for passed, failed, skipped,
  running or stopped and the time each took; Show passed hides the tests
  that passed.
- Choosing a node shows its output. `name.go:12` opens that file, in the
  test's package folder; a path with a folder is read from where go test
  ran. An absolute path, or one that leaves the checkout, is not linked.
- Rerun runs the whole run again, or the node chosen. Rerun failed picks
  each failed test none of whose subtests failed, and each failed package
  with no failed test, such as one that did not build. One failed subtest
  reruns alone; with several, each top-level test that has one reruns
  whole. Stop ends a run.
- In a `_test.go` file each top-level `func TestX`, `FuzzX` and `ExampleX`,
  but `TestMain`, has a run mark in the gutter with Run and Debug.
  Ctrl+Shift+F10 and Ctrl+Shift+F9 (Ctrl+Shift+R and Ctrl+Shift+D on a
  Mac, where Cmd+Shift+R reloads the page) run and debug the test the
  caret is in.
- Coverage is beside Test for go test and vitest configurations. The
  Tests view then has a Coverage item listing each package's and file's
  share of statements covered, and the editor marks each line with code of
  those files as covered, partly covered or missed, in a bar between the
  line numbers and the text. A run without coverage keeps the last
  coverage, and Rerun keeps coverage on. Unticking "Show coverage in the
  editor" takes the marks away until the next coverage run.
- A Watch window has no Tests view, no run marks and no coverage.
