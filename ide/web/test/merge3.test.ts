import { test } from "node:test";
import assert from "node:assert/strict";
import { merge3, type Merged } from "../src/files/merge3.ts";
import { hunks } from "../src/conflict/model.ts";

const names = { ours: "Your unsaved text", base: "As you opened it", theirs: "On disk" };
const base = "a\nb\nc\nd\ne\n";

/** The merge of the three, which these texts always make. */
const merged = (b: string, ours: string, theirs: string): Merged => {
  const r = merge3(b, ours, theirs, names);
  assert.ok(r && r !== "marked");
  return r;
};

test("changes to different lines on each side are both kept", () => {
  const r = merged(base, "A\nb\nc\nd\ne\n", "a\nb\nc\nD\ne\nf\n");
  assert.deepEqual(r, { text: "A\nb\nc\nD\ne\nf\n", conflicts: 0 });
});

test("the same change on both sides is kept once, and one side's alone is kept", () => {
  assert.deepEqual(merge3(base, "a\nB\nc\nd\ne\n", "a\nB\nc\nd\ne\n", names), { text: "a\nB\nc\nd\ne\n", conflicts: 0 });
  assert.deepEqual(merge3(base, base, "a\nc\nd\ne\n", names), { text: "a\nc\nd\ne\n", conflicts: 0 });
  assert.deepEqual(merge3(base, "a\nb\nc\nd\ne\nmine\n", base, names), { text: "a\nb\nc\nd\ne\nmine\n", conflicts: 0 });
});

test("different changes to the same lines are marked as git marks them, with the base, for the merge view", () => {
  const r = merged(base, "a\nmine\nc\nd\ne\n", "a\ntheirs\nc\nd\nE\n");
  assert.equal(r.conflicts, 1);
  assert.equal(r.text, "a\n<<<<<<< Your unsaved text\nmine\n||||||| As you opened it\nb\n=======\ntheirs\n>>>>>>> On disk\nc\nd\nE\n");
  const [h] = hunks(r.text);
  assert.deepEqual([h!.ours, h!.base, h!.theirs, h!.oursName, h!.theirsName], ["mine\n", "b\n", "theirs\n", "Your unsaved text", "On disk"]);
});

test("two insertions at the same place conflict, and a last line with no newline still gets its marker on a line of its own", () => {
  const r = merged("x\n", "x\nmine", "x\ntheirs");
  assert.equal(r.conflicts, 1);
  assert.equal(r.text, "x\n<<<<<<< Your unsaved text\nmine\n||||||| As you opened it\n=======\ntheirs\n>>>>>>> On disk\n");
});

test("a text that already has conflict markers is not merged, so none can pass for the merge's own", () => {
  // Written on disk to look like the merge's conflict, with the side named
  // as the user's own text holding what the writer chose.
  const forged = "a\n<<<<<<< Your unsaved text\nplanted\n||||||| As you opened it\nb\n=======\nb\n>>>>>>> On disk\nc\nd\nE\n";
  assert.equal(merge3(base, "a\nmine\nc\nd\ne\n", forged, names), "marked");
  assert.equal(merge3(base, forged, base, names), "marked");
  assert.equal(merge3(forged, base, base, names), "marked");
});
