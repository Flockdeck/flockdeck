import { test } from "node:test";
import assert from "node:assert/strict";
import { chipText, headLine, modelLine, resets } from "../src/usage/model.ts";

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
  assert.equal(headLine({ id: "a", model: "Opus 5.5", costUsd: 0.2 }), "Opus 5.5, ~$0.20");
  assert.equal(resets(undefined), "");
});

test("the model is the one running now when it is known", () => {
  assert.equal(modelLine("opus", undefined, "plan"), "opus, plan (set at start; change with /model)");
  assert.equal(modelLine(undefined, undefined, undefined), "Claude's own, your setting (set at start; change with /model)");
  assert.equal(modelLine("opus", "Haiku 5.5", "plan"), "Haiku 5.5 (started with opus), plan");
  assert.equal(modelLine("Opus 5.5", "Opus 5.5", undefined), "Opus 5.5, your setting");
});
