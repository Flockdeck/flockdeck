import { test } from "node:test";
import assert from "node:assert/strict";
import type { CheckRun, ChecksState } from "../../proto/ts/proto.ts";
import { blocked } from "../src/review/model.ts";

const run = (name: string, patch: Partial<CheckRun> = {}): CheckRun => ({ projectId: "p", commit: "c", name, command: "x", exit: 0, startedAt: "", logFile: name, ...patch });
const state = (runs: CheckRun[], patch: Partial<ChecksState> = {}): ChecksState => ({
  present: true, allowed: true, commit: "c", dirty: false, checks: [{ name: "a", command: "x" }, { name: "b", command: "y" }], runs, ...patch,
});

test("the branch is blocked until every check passed on its commit", () => {
  assert.equal(blocked(state([run("a")])), "b has not run on this commit.");
  assert.equal(blocked(state([run("a", { running: true }), run("b", { exit: 1 })])), "a still running.");
  assert.equal(blocked(state([run("a"), run("b", { exit: 1 })])), "b failed.");
  assert.equal(blocked(state([run("a"), run("b")])), undefined);
  assert.equal(blocked(state([run("a"), run("b")], { dirty: true })), "There are uncommitted changes.");
});
