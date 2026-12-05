import { test } from "node:test";
import assert from "node:assert/strict";
import { chipText, headLine, resets } from "../src/usage/model.ts";

const usage = {
  statusLine: true,
  sessions: [],
  windows: [
    { name: "five_hour", percent: 38 },
    { name: "seven_day", percent: 61 },
  ],
};

test("the usage chip shortens, and says Usage with nothing read", () => {
  assert.equal(chipText(usage, false), "5h 38% · week 61%");
  assert.equal(chipText(usage, true), "5h 38%");
  assert.equal(chipText(undefined, false), "Usage");
  assert.equal(chipText({ ...usage, windows: [] }, false), "Usage");
});

test("a session header shows only what was reported", () => {
  assert.equal(headLine({ id: "a", contextPercent: 31, costUsd: 0.84 }), "context 31%, ~$0.84");
  assert.equal(headLine({ id: "a", costUsd: 0.2 }), "~$0.20");
  assert.equal(headLine(undefined), "");
  assert.equal(resets(undefined), "");
});
