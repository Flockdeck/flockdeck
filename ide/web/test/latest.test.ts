import { test } from "node:test";
import assert from "node:assert/strict";
import { latest } from "../src/app/latest.ts";

test("only the newest request's reply is wanted, and none after the view goes", () => {
  const r = latest();
  const first = r.ask();
  assert.ok(first());
  const second = r.ask();
  assert.ok(!first() && second());
  r.end();
  assert.ok(!second());
});
