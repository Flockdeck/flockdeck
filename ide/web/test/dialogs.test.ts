import { test } from "node:test";
import assert from "node:assert/strict";
import { mergeFacts } from "../src/review/model.ts";

test("the merge confirmation lists exactly what is merged and from where", () => {
  const m = { commit: "3f9c1a2ffff", subject: "Return the failing field", passed: 2, into: "main", intoCommit: "9b01e44ffff" };
  const run = (name: string) => ({ projectId: "p", commit: m.commit, name, command: "x", exit: 0, startedAt: "", logFile: "" });
  const checks = { present: true, allowed: true, commit: m.commit, dirty: false, checks: [{ name: "a", command: "x" }, { name: "b", command: "y" }], runs: [run("a"), run("b")] };
  assert.deepEqual(mergeFacts(m, "this computer", checks), [
    ["Commit", "3f9c1a2f Return the failing field"],
    ["Checks", "2 passed"],
    ["Into", "main at 9b01e44f"],
    ["History", "main has moved on since the branch started: a merge commit joins them"],
    ["Confirming from", "this computer"],
  ]);
  // A base that has not moved can take the branch as it is.
  assert.deepEqual(mergeFacts({ ...m, fastForward: true }, "this computer", checks)[3], [
    "History",
    "main has not moved since the branch started: it can fast-forward to the branch, or take a merge commit",
  ]);
  assert.equal(mergeFacts(m, "x", { ...checks, checks: [] })[1]![1], "No checks for this project");
});
