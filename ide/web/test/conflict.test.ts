import { test } from "node:test";
import assert from "node:assert/strict";
import { hasMarkers, hunks, keep } from "../src/conflict/model.ts";

const text = "a\r\n<<<<<<< HEAD\r\nmine\r\n||||||| base\r\nold\r\n=======\r\nyours\r\n>>>>>>> other\r\nb\r\n<<<<<<< HEAD\r\n=======\r\ny2\r\n>>>>>>> other\r\n";

test("conflict blocks are read and replaced one at a time", () => {
  const found = hunks(text);
  assert.equal(found.length, 2);
  assert.deepEqual([found[0]!.ours, found[0]!.theirs, found[0]!.oursName, found[0]!.theirsName, found[0]!.line], ["mine\r\n", "yours\r\n", "HEAD", "other", 2]);
  const once = keep(text, found[0]!, "both");
  assert.ok(once.startsWith("a\r\nmine\r\nyours\r\nb\r\n"));
  assert.ok(hasMarkers(once));
  const done = keep(once, hunks(once)[0]!, "theirs");
  assert.equal(done, "a\r\nmine\r\nyours\r\nb\r\ny2\r\n");
  assert.equal(hasMarkers(done), false);
  assert.equal(hasMarkers("Title\n=======\n"), false);
  assert.equal(hunks("<<<<<<< x\nunfinished\n").length, 0);
});
