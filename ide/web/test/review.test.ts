import { test } from "node:test";
import assert from "node:assert/strict";
import type { CheckRun } from "../../proto/ts/proto.ts";
import { status } from "../src/review/model.ts";

const run = (patch: Partial<CheckRun> = {}): CheckRun => ({ projectId: "p", commit: "c", name: "a", command: "x", exit: 0, startedAt: "", logFile: "a", ...patch });

test("what became of a check", () => {
  assert.equal(status(undefined), "not run");
  assert.equal(status(run({ running: true })), "running");
  assert.equal(status(run()), "passed");
  assert.equal(status(run({ exit: -1 })), "failed");
});
