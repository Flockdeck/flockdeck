import { test } from "node:test";
import assert from "node:assert/strict";
import { mergeFacts } from "../src/review/model.ts";

test("the merge confirmation lists exactly what is merged and from where", () => {
  const m = { commit: "3f9c1a2ffff", subject: "Return the failing field", passed: 2, into: "main", intoCommit: "9b01e44ffff" };
  assert.deepEqual(mergeFacts(m, "this computer"), [
    ["Commit", "3f9c1a2 Return the failing field"],
    ["Checks", "2 passed on this commit"],
    ["Into", "main at 9b01e44"],
    ["Confirming from", "this computer"],
  ]);
  assert.equal(mergeFacts({ ...m, passed: 0 }, "x")[1]![1], "none for this project");
});
