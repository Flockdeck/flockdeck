# Web tests

Run every test, a file's or a mutation check's included, through `npm test`. Never run node on a compiled test file yourself.

```sh
npm test                                         # every file
npm test -- pick.test.ts                         # one file, with domasserts
npm test -- pick sessionlist --name "drops picks" # files, and only the tests whose name matches
```

A file can be named as `pick`, `pick.test.ts` or `test/pick.test.js`. `--name` takes a regular expression, as the test runner's `--test-name-pattern` does. Give other test runner flags in their `--flag=value` form, since a word on its own is read as a file.

## What every run has

`scripts/test.mjs` compiles the tests with tsc and runs them with Node's test runner, one process for each file. It loads two things into each process:

- `scripts/css-stub.mjs`, which loads the stylesheets that components import as empty modules.
- `scripts/guard.mjs`, which keeps a test that runs away from taking the machine's memory:
  - A watchdog thread reads the process's whole memory, not only its heap. Past 3 GB it ends the process and those it started, and names the file and test. `TEST_RSS_LIMIT_MB` sets another limit.
  - assert's `equal`, `deepEqual`, `strictEqual` and `notEqual` families refuse a DOM node or a list of them.

When a run names files, `domasserts.test.ts` runs as well. It reads every test file for asserts that compare what a DOM lookup returns.

Each process's heap is capped at 2 GB too. The cap alone was not enough: a failed `assert.equal` on a DOM node once grew a process past 20 GB, outside the heap and in one synchronous call.

## Comparing DOM nodes

Compare nodes with `assert.ok(a === b, message)`, and check for none with `assert.ok(el === null)`. Compare their text or attributes with `assert.equal`.
