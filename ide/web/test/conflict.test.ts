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

test("a heading underline inside a side is not taken as the separator", () => {
  const md = "<<<<<<< HEAD\nTitle\n=======\nmine\n=======\ntheirs\n>>>>>>> other\n";
  const h = hunks(md)[0]!;
  assert.equal(h.ambiguous, true);
  assert.equal(keep(md, h, "ours"), md);
  const diff3 = "<<<<<<< HEAD\nTitle\n=======\nmine\n||||||| base\nold\n=======\ntheirs\n>>>>>>> other\n";
  const d = hunks(diff3)[0]!;
  assert.deepEqual([d.ambiguous, d.ours, d.theirs], [false, "Title\n=======\nmine\n", "theirs\n"]);
});
