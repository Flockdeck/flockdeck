import { test } from "node:test";
import assert from "node:assert/strict";
import { cellAt, dragRows, span } from "../src/term/touch.ts";

test("a drag up scrolls down by whole rows and keeps the remainder", () => {
  assert.deepEqual(dragRows(400, 350, 17), { rows: 2, last: 366 });
  // The next move counts from the remainder, so slow drags still add up.
  assert.deepEqual(dragRows(366, 360, 17), { rows: 0, last: 366 });
  assert.deepEqual(dragRows(366, 348, 17), { rows: 1, last: 349 });
});

test("a drag down scrolls up", () => {
  assert.deepEqual(dragRows(150, 500, 17), { rows: -20, last: 490 });
});

test("a finger selecting text is on the cell under it, in the rows on screen", () => {
  const screen = { left: 10, top: 100, width: 800 };
  const size = { cols: 80, rows: 24, viewportY: 500 };
  assert.deepEqual(cellAt(10, 100, screen, 17, size), { col: 0, row: 500 });
  assert.deepEqual(cellAt(105, 136, screen, 17, size), { col: 9, row: 502 });
  // A finger past the screen's edge stays on its last cell.
  assert.deepEqual(cellAt(2000, 9000, screen, 17, size), { col: 79, row: 523 });
  assert.deepEqual(cellAt(0, 0, screen, 17, size), { col: 0, row: 500 });
});

test("a selection runs from the first cell to the last, across lines, whichever way the finger went", () => {
  assert.deepEqual(span({ col: 5, row: 2 }, { col: 9, row: 2 }, 80), { column: 5, row: 2, length: 5 });
  assert.deepEqual(span({ col: 3, row: 4 }, { col: 78, row: 2 }, 80), { column: 78, row: 2, length: 86 });
});
