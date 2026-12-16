// guard.mjs, which test.mjs loads into every test process: a test that runs
// away is ended, by name, and assert refuses to print a DOM node.
import { spawnSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { test } from "node:test";
import assert from "node:assert/strict";

const guard = pathToFileURL(join(process.cwd(), "scripts", "guard.mjs")).href;

/** Runs one test file of code through the test runner with the guard, as test.mjs does. */
function runGuarded(t: { after(f: () => unknown): void }, code: string, limitMB: number) {
  const dir = mkdtempSync(join(tmpdir(), "guard-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const file = join(dir, "runaway.test.mjs");
  writeFileSync(file, code);
  // This process is a test runner's child: the run started here is a runner of its own.
  const env: Record<string, string | undefined> = { ...process.env, TEST_RSS_LIMIT_MB: String(limitMB) };
  delete env.NODE_TEST_CONTEXT;
  const started = Date.now();
  const r = spawnSync(process.execPath, ["--import", guard, "--test", file], { env, encoding: "utf8", timeout: 60000 });
  return { out: `${r.stdout}${r.stderr}`, status: r.status, took: Date.now() - started };
}

test("a test whose process grows past the limit, outside the heap and with the main thread busy, is ended and named", { timeout: 90000 }, (t) => {
  // Fifty MB at a time, to 400 MB at most, in one synchronous run: a timer on the main thread would never fire.
  const { out, status } = runGuarded(
    t,
    `import { test } from "node:test";
test("stays small", () => {});
test("grows", () => {
  const keep = [];
  for (let i = 0; i < 8; i++) { const b = new ArrayBuffer(50 * 2 ** 20); new Uint8Array(b).fill(1); keep.push(b); }
  const until = Date.now() + 3000;
  while (Date.now() < until) {}
});
`,
    150,
  );
  assert.notEqual(status, 0);
  assert.match(out, /Test memory watchdog: .*runaway\.test\.mjs, test "grows", used \d+ MB, over the limit of 150 MB/);
});

test("under the limit, a test file runs as it would without the guard", { timeout: 90000 }, (t) => {
  const { out, status } = runGuarded(t, `import { test } from "node:test";\ntest("small", () => {});\n`, 150);
  assert.equal(status, 0, out);
  assert.doesNotMatch(out, /watchdog/);
});

test("assert's comparisons refuse a DOM node, or a list of them, and say how to compare one", { timeout: 90000 }, (t) => {
  const { out, status } = runGuarded(
    t,
    `import { test } from "node:test";
import assert from "node:assert/strict";
import loose from "node:assert";
const node = { nodeType: 1, nodeName: "DIV" };
for (const [name, call] of [
  ["equal", () => assert.equal(node, null)],
  ["deepEqual list", () => loose.deepEqual([node], [])],
  ["notEqual", () => assert.notEqual(null, node)],
]) {
  test(name, () => assert.throws(call, /was given a DOM node.*assert\\.ok\\(a === b\\)/));
}
test("other values still compare", () => { assert.equal(1, 1); assert.deepEqual({ nodeType: 1 }, { nodeType: 1 }); });
`,
    3072,
  );
  assert.equal(status, 0, out);
});
