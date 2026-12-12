// A large answer that changed a little comes as a patch to the one the window
// holds (ide/proto/control.go). Applied, it must give exactly the new answer.
import { test } from "node:test";
import assert from "node:assert/strict";
import { applyPatch, canonicalDigest, makePatch } from "../src/net/patch.ts";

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

// The host checks a patch with the same vector (ide/proto,
// TestCanonicalDigestIsWhatABrowserWrites): keys past U+FFFF sort by code
// point, U+2028 is escaped and -0 kept.
test("the window writes an answer as the host does to check a patch", async () => {
  const value = JSON.parse('{"b":[1,"<&>\u2028\u00e9\ud83d\ude00\\"\\\\\\n\\u0001",2.50,-0,1e21,1.5e-7],"a":{"z":true,"y":null,"\ud83d\ude00":1,"\ufb01":2,"e":3},"n":12345678}');
  assert.equal(await canonicalDigest(value), "ujehDLR0KTNlmnTYXDRkwg");
});

// Numbers as ide/proto TestCanonicalNumbersAreWhatABrowserWrites has them:
// the host writes each as the window does, so both take the same digest.
test("the window writes numbers as the host does", async () => {
  const cases: [string, string][] = [
    ["1e-7", "1e-7"],
    ["1e21", "1e+21"],
    ["123e-20", "1.23e-18"],
    ["-0", "-0"],
    ["0.1", "0.1"],
    ["5e-324", "5e-324"],
    ["1.7976931348623157e308", "1.7976931348623157e+308"],
    ["1e-6", "0.000001"],
    ["9.999999999999999e20", "999999999999999900000"],
  ];
  for (const [input, out] of cases) assert.equal(await canonicalDigest([JSON.parse(input)]), await digestOf(`[${out}]`), input);
});

async function digestOf(json: string): Promise<string> {
  const sum = new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(json)));
  return btoa(String.fromCharCode(...sum.subarray(0, 16))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}
