// Git's status after changes: read soon after a quiet spell, at most once
// every two seconds while agents keep writing, and at once when the user
// looks. Each read runs git on the host.
import { test, mock } from "node:test";
import assert from "node:assert/strict";
import { Git, type GitWindow } from "../src/changes/git.ts";
import { createStore } from "../src/app/store.ts";
import { memoryStorage } from "../src/app/storage.ts";

function counted() {
  let reads = 0;
  const w = {
    store: createStore({ projectId: "p", checkout: "", status: undefined, commitMessage: "" }),
    transport: { call: async () => (reads++, { checkout: { path: "/o", projectId: "p" }, changes: [] }) },
    storage: memoryStorage(),
    gitCheckout: () => "",
  } as unknown as GitWindow;
  return { git: new Git(w), reads: () => reads };
}

test("changes that keep coming are read once every two seconds, the last one included, and at once when the user looks", (t) => {
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: 1_000_000 });
  t.after(() => mock.timers.reset());
  const { git, reads } = counted();
  t.after(() => git.dispose());
  git.refreshStatusSoon();
  mock.timers.tick(250);
  assert.equal(reads(), 1, "after a quiet spell, soon");
  // Three agents, a write every 0.6 s between them, for 5.4 seconds.
  for (let ms = 0; ms < 5400; ms += 600) {
    git.refreshStatusSoon();
    mock.timers.tick(600);
  }
  assert.equal(reads(), 3, "once every two seconds");
  mock.timers.tick(2000);
  assert.equal(reads(), 4, "the last change");
  git.refreshStatusSoon();
  git.statusNow();
  assert.equal(reads(), 5, "a read that waits is made when the user looks");
  git.refreshStatusSoon();
  mock.timers.tick(250);
  assert.equal(reads(), 5, "and the next change waits out the gap after it");
  mock.timers.tick(1750);
  assert.equal(reads(), 6);
});
