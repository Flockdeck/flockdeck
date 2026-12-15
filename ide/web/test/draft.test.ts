import { test } from "node:test";
import assert from "node:assert/strict";
import { draftKey, forgetDrafts, type ListedStorage } from "../src/app/draft.ts";

/** A listed store over a map, as the browser's localStorage is. */
function listed(entries: Record<string, string>): ListedStorage & { keys(): string[] } {
  const m = new Map(Object.entries(entries));
  return {
    get length() {
      return m.size;
    },
    key: (i) => [...m.keys()][i] ?? null,
    removeItem: (k) => void m.delete(k),
    keys: () => [...m.keys()].sort(),
  };
}

test("forgetting a machine removes only its drafts", () => {
  const s = listed({
    [draftKey("desk", "start.p")]: "half a prompt",
    [draftKey("desk", "ask./work")]: "please change",
    [draftKey("desk-2", "start.p")]: "another machine's",
    "flockdeck.viewed.p": "[]",
  });
  forgetDrafts(s, "desk");
  assert.deepEqual(s.keys(), [draftKey("desk-2", "start.p"), "flockdeck.viewed.p"].sort());
});
