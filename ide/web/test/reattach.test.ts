import { test } from "node:test";
import assert from "node:assert/strict";
import { watchStreamEnd } from "../src/term/replay.ts";

const settle = () => new Promise<void>((r) => setTimeout(r, 0));

function watch(done: Promise<void>, stopped = false) {
  const seen: string[] = [];
  watchStreamEnd({ done }, () => stopped, { ended: () => seen.push("ended"), reset: () => seen.push("reset") });
  return seen;
}

test("a terminal stream the host resets is attached again", async () => {
  const seen = watch(Promise.reject(new Error("this connection fell behind the terminal's output")));
  await settle();
  assert.deepEqual(seen, ["reset"]);
});

test("a terminal stream the host ends says the process has ended", async () => {
  const seen = watch(Promise.resolve());
  await settle();
  assert.deepEqual(seen, ["ended"]);
});

test("the stream of a terminal that is gone is left alone", async () => {
  const seen = [...watch(Promise.resolve(), true), ...watch(Promise.reject(new Error("cancelled")), true)];
  await settle();
  assert.deepEqual(seen, []);
});
