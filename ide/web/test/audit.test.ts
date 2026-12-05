import { test } from "node:test";
import assert from "node:assert/strict";
import { matches, whatText, whenText } from "../src/settings/audit.ts";

const line = { time: "2026-12-03T09:58:00Z", deviceId: "d1", action: "verify", target: "Phone", outcome: "ok" };

test("an audit line is said in words", () => {
  assert.equal(whatText(line), "Verified Phone");
  assert.equal(whatText({ ...line, action: "role", outcome: "owner" }), "Set Phone to owner");
  assert.equal(whatText({ ...line, action: "refused", target: "term.write", outcome: "role_watch", count: 3 }), "Refused: term.write (role watch), 3 times");
});

test("the filter matches who and what", () => {
  assert.ok(matches(line, "Work laptop", "laptop"));
  assert.ok(matches(line, "Work laptop", "verified"));
  assert.ok(!matches(line, "Work laptop", "revoke"));
});

test("an older line shows its day", () => {
  assert.match(whenText(line.time, new Date("2026-12-05T10:00:00Z")), /3/);
});
