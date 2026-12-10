import { test } from "node:test";
import assert from "node:assert/strict";
import { reattachOnReset } from "../src/term/replay.ts";

const settle = () => new Promise<void>((r) => setTimeout(r, 0));

test("a terminal stream the host resets is attached again", async () => {
  let again = 0;
  reattachOnReset({ done: Promise.reject(new Error("this connection fell behind the terminal's output")) }, () => false, () => again++);
  await settle();
  assert.equal(again, 1);
});

test("a terminal stream that ended, or of a terminal that is gone, is left alone", async () => {
  let again = 0;
  reattachOnReset({ done: Promise.resolve() }, () => false, () => again++);
  reattachOnReset({ done: Promise.reject(new Error("cancelled")) }, () => true, () => again++);
  await settle();
  assert.equal(again, 0);
});
