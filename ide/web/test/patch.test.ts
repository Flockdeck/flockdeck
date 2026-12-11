// A large answer that changed a little comes as a patch to the one the window
// holds (ide/proto/control.go). Applied, it must give exactly the new answer.
import { test } from "node:test";
import assert from "node:assert/strict";
import { applyPatch, makePatch } from "../src/net/patch.ts";

test("a patch makes the new answer from the held one, whatever changed", () => {
  let seed = 7;
  const rand = (n: number) => ((seed = (seed * 1103515245 + 12345) % 2 ** 31), seed % n);
  const list = (n: number) => Array.from({ length: n }, () => ({ path: `f${rand(30)}` }));
  const pad = Array.from({ length: 200 }, () => 0);
  let patched = 0;
  for (let k = 0; k < 2000; k++) {
    const a = list(rand(50));
    const b = rand(2) ? list(rand(50)) : a.flatMap((e) => (rand(20) === 0 ? [] : rand(20) === 0 ? [e, { path: "new" }] : [e]));
    const was = { changes: a, head: "one", gone: true, pad };
    const now = { changes: b, head: "two", pad };
    const patch = makePatch(was, now);
    if (!patch) continue;
    patched++;
    assert.deepEqual(applyPatch(was, patch), now);
    assert.deepEqual(was.changes, a, "the held answer is left as it was");
  }
  assert.ok(patched > 500);
});

test("a patch that does not fit the held answer is refused", () => {
  assert.equal(applyPatch({ changes: [1] }, { splice: { changes: [{ at: 0, del: 2 }] } }), undefined);
  assert.equal(applyPatch({ changes: 1 }, { splice: { changes: [{ at: 0 }] } }), undefined);
  assert.equal(applyPatch([1], {}), undefined);
});
