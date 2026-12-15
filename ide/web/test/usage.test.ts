import { test } from "node:test";
import assert from "node:assert/strict";
import { chipText, headLine, modelLine, resets } from "../src/usage/model.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { holdNext } from "./hold.ts";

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

// The host says usage changed while the window's read of it is on its way:
// the read's answer is older, and must not replace what the event said.
test("usage the host says while a read is on its way is not undone by the read's answer", async () => {
  const host = new FakeHost();
  host.addProject("orchard", "/o");
  host.usage = { statusLine: true, sessions: [], windows: [{ name: "five_hour", percent: 38 }] };
  const app = deskController(createClient(host.connect), memoryStorage());
  const settle = () => new Promise((r) => setTimeout(r, 30));
  await settle();
  const release = holdNext(app.transport, "usage.get");
  const reading = app.reload();
  await settle();
  host.usage = { statusLine: true, sessions: [], windows: [{ name: "five_hour", percent: 52 }] };
  host.emit("usage.changed", host.usage);
  await settle();
  release();
  await reading;
  assert.equal(app.state.usage?.windows[0]?.percent, 52);
  app.dispose();
});
