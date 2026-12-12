// The answers a window keeps, to be told "same" for, are bounded: a phone
// does not hold every large answer it was ever sent.
import { test } from "node:test";
import assert from "node:assert/strict";
import { Answers } from "../src/net/answers.ts";

test("kept answers stay under their bound, and the one used longest ago goes first", () => {
  const a = new Answers(10);
  a.put("x", { digest: "1", text: "xxxx" });
  a.put("y", { digest: "2", text: "yyyy" });
  a.get("x");
  a.put("z", { digest: "3", text: "zzzz" });
  assert.equal(a.get("y"), undefined, "y was used longest ago");
  assert.equal(a.get("x")?.digest, "1");
  assert.equal(a.get("z")?.digest, "3");
  assert.equal(a.size, 8);
  a.put("big", { digest: "4", text: "b".repeat(11) });
  assert.equal(a.get("big"), undefined, "an answer over the bound is not kept");
  a.put("x", { digest: "5", text: "xx" });
  assert.equal(a.size, 6, "an answer kept again replaces the old one");
});
