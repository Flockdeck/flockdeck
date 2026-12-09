import { test } from "node:test";
import assert from "node:assert/strict";
import { dragRows } from "../src/term/touch.ts";

test("a drag up scrolls down by whole rows and keeps the remainder", () => {
  assert.deepEqual(dragRows(400, 350, 17), { rows: 2, last: 366 });
  // The next move counts from the remainder, so slow drags still add up.
  assert.deepEqual(dragRows(366, 360, 17), { rows: 0, last: 366 });
  assert.deepEqual(dragRows(366, 348, 17), { rows: 1, last: 349 });
});

test("a drag down scrolls up", () => {
  assert.deepEqual(dragRows(150, 500, 17), { rows: -20, last: 490 });
});
