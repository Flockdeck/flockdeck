// The clock for how long something waited: it goes on when the clock is put
// back, and moves with the time that passes after.
import { test, mock } from "node:test";
import assert from "node:assert/strict";
import { steady } from "../src/app/steady.ts";

test("a clock put back an hour neither stops nor reverses the steady clock", (t) => {
  mock.timers.enable({ apis: ["Date"], now: 90_000_000 });
  t.after(() => mock.timers.reset());
  const before = steady();
  mock.timers.setTime(90_000_000 - 3_600_000);
  const after = steady();
  assert.ok(after >= before, "it went back");
  mock.timers.tick(1500);
  assert.equal(steady() - after, 1500, "it moves with the time that passes");
});
