import { changedLines } from "../src/editor/changed.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import type { CheckRun, Session } from "../../proto/ts/proto.ts";
import { branchFiles, checkCounts, sessionTouches, status, vcsTouches } from "../src/review/model.ts";

const run = (patch: Partial<CheckRun> = {}): CheckRun => ({ projectId: "p", commit: "c", name: "a", command: "x", exit: 0, startedAt: "", logFile: "a", ...patch });

test("what became of a check", () => {
  assert.equal(status(undefined), "not run");
  assert.equal(status(run({ running: true })), "running");
  assert.equal(status(run()), "passed");
  assert.equal(status(run({ exit: -1 })), "failed");
});

test("a branch diff reads file by file with new line numbers", () => {
  const files = branchFiles("diff --git a/x.ts b/x.ts\n--- a/x.ts\n+++ b/x.ts\n@@ -2,2 +2,2 @@\n a\n-b\n+c\n@@ -9 +9 @@\n+d\ndiff --git a/y b/y\n@@ -1 +1 @@\n-z\n");
  assert.deepEqual(files.map((f) => f.path), ["x.ts", "y"]);
  assert.deepEqual(files[0]!.lines.map((l) => l && `${l.line}${l.sign}${l.text}`), ["2 a", "3-b", "3+c", null, "9+d"]);
  assert.deepEqual(files[1]!.lines.map((l) => l && `${l.line}${l.sign}${l.text}`), ["1-z"]);
});

test("checks are counted by what became of them", () => {
  const s = { present: true, allowed: true, commit: "c", dirty: false, checks: [{ name: "a", command: "x" }, { name: "b", command: "y" }], runs: [run(), run({ name: "b", running: true })] };
  assert.equal(checkCounts(s), "1 passed, 1 running");
});

test("the lines a diff added are the ones marked", () => {
  assert.deepEqual(changedLines("@@ -1,3 +1,4 @@\n a\n-b\n+B\n+c\n d\n"), [2, 3]);
});

test("a branch diff names files git quoted", () => {
  // git quotes a path with non-ASCII bytes (core.quotePath) as octal escapes.
  const diff = 'diff --git "a/caf\\303\\251.txt" "b/caf\\303\\251.txt"\n@@ -1 +1 @@\n-a\n+b\ndiff --git "a/t\\tab" "b/t\\tab"\n@@ -1 +1 @@\n+c\n';
  assert.deepEqual(branchFiles(diff).map((f) => f.path), ["café.txt", "t\tab"]);
});

test("a review reads again for its own checkout and the branch it merges into", () => {
  const root = "C:\\work\\orchard";
  const tree = { projectId: "p", checkout: "C:\\work\\orchard-wt\\moves" };
  const own = { projectId: "p", checkout: "" };
  assert.equal(vcsTouches({ projectId: "p", checkout: "C:/work/orchard-wt/moves/" }, tree, root), true);
  assert.equal(vcsTouches({ projectId: "p", checkout: "C:\\work\\orchard-wt\\other" }, tree, root), false);
  // A merge into the project's branch changes what every worktree would merge.
  assert.equal(vcsTouches({ projectId: "p" }, tree, root), true);
  assert.equal(vcsTouches({ projectId: "q" }, tree, root), false);
  assert.equal(vcsTouches({ projectId: "p", checkout: root }, own, root), true);

  const session = (checkout: string, state: Session["state"]) => ({ projectId: "p", checkout, state }) as Session;
  assert.equal(sessionTouches(session("C:\\work\\orchard-wt\\moves", "idle"), tree, root), true);
  assert.equal(sessionTouches(session("C:\\work\\orchard-wt\\moves", "working"), tree, root), false);
  assert.equal(sessionTouches(session(root, "waiting"), own, root), true);
  assert.equal(sessionTouches(session(root, "idle"), tree, root), false);
});
