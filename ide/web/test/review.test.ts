import { changedLines } from "../src/changes/diff.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import type { CheckRun, Session } from "../../proto/ts/proto.ts";
import { branchFiles, branchLine, checkCounts, fileStatText, mergeChecksText, status, stoppedWorking, vcsTouches } from "../src/review/model.ts";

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

test("a merge says how its checks went, and when they ran on another commit than the head", () => {
  const s = { present: true, allowed: true, commit: "abc1234ffff", dirty: false, checks: [{ name: "a", command: "x" }, { name: "b", command: "y" }, { name: "c", command: "z" }], runs: [run({ commit: "abc1234ffff" }), run({ name: "b", exit: 1, commit: "abc1234ffff" })] };
  assert.equal(mergeChecksText(s, "abc1234ffff"), "1 passed, 1 failed, 1 not run");
  assert.equal(mergeChecksText(s, "def5678ffff"), "1 passed, 1 failed, 1 not run; checks ran on abc1234, not the head");
  assert.equal(mergeChecksText({ ...s, checks: [] }, "def5678ffff"), "No checks for this project");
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

  const session = (id: string, checkout: string, state: Session["state"]) => ({ id, projectId: "p", checkout, state }) as Session;
  const wt = "C:\\work\\orchard-wt\\moves";
  const stopped = stoppedWorking([session("a", wt, "working"), session("b", wt, "idle")], tree, () => root);
  // A turn that ends in the checkout reads again, once.
  assert.equal(stopped(session("a", wt, "idle")), true);
  assert.equal(stopped(session("a", wt, "idle")), false);
  // Changes while idle or waiting do not.
  assert.equal(stopped(session("b", wt, "waiting")), false);
  assert.equal(stopped(session("b", wt, "waiting")), false);
  assert.equal(stopped(session("b", wt, "working")), false);
  assert.equal(stopped(session("b", wt, "waiting")), true);
  // Starting counts as working; a new session first seen idle does not.
  assert.equal(stopped(session("c", wt, "starting")), false);
  assert.equal(stopped(session("c", wt, "exited")), true);
  assert.equal(stopped(session("d", wt, "idle")), false);
  // Another checkout's session does not.
  assert.equal(stopped(session("e", root, "working")), false);
  assert.equal(stopped(session("e", root, "idle")), false);
  const inRoot = stoppedWorking([session("f", root, "working")], { projectId: "p", checkout: "" }, () => root);
  assert.equal(inRoot(session("f", root, "idle")), true);
});

test("a branch summary says what the branch holds that the project folder does not", () => {
  const s = { branch: "side‮", commit: "c", into: "main", intoCommit: "m", total: 3, commits: [], files: [] };
  assert.equal(branchLine(s), "3 commits on side\\u{202e} that main does not have");
  assert.equal(branchLine({ ...s, branch: "", total: 1 }), "1 commit on a detached HEAD that main does not have");
  assert.equal(branchLine({ ...s, total: 0 }), "side\\u{202e} has no commits that main does not have");
  assert.equal(branchLine({ ...s, branch: "main", total: 0 }), "This session works in the project folder, on main, so it has no branch of its own");
  assert.equal(fileStatText({ path: "a", added: 3, removed: 1 }), "+3 −1");
  assert.equal(fileStatText({ path: "a", added: 0, removed: 0, binary: true }), "binary");
});
