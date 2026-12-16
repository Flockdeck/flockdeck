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

// The clock set back an hour, by a sync or by hand, just after a read: the
// next change is read after the gap, not an hour later.
test("a clock set back does not hold the next status read", (t) => {
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: 50_000_000 });
  t.after(() => mock.timers.reset());
  const { git, reads } = counted();
  t.after(() => git.dispose());
  git.refreshStatusSoon();
  mock.timers.tick(250);
  assert.equal(reads(), 1);
  mock.timers.setTime(50_000_000 - 3_600_000);
  git.refreshStatusSoon();
  mock.timers.tick(2000);
  assert.equal(reads(), 2, "read within the gap");
});

// A read asked for while another is on its way, as a save does: the older
// answer can come last, and must not replace the newer status.
test("a status read asked while another is on its way is not undone by the older answer", async () => {
  const answers: ((branch: string) => void)[] = [];
  const store = createStore({ projectId: "p", checkout: "", status: undefined as unknown, commitMessage: "" });
  const w = {
    store,
    transport: { call: () => new Promise((r) => answers.push((branch) => r({ checkout: { path: "/o", projectId: "p", branch }, changes: [] }))) },
    storage: memoryStorage(),
    gitCheckout: () => "",
  } as unknown as GitWindow;
  const git = new Git(w);
  const older = git.refreshStatus();
  const newer = git.refreshStatus();
  answers[1]!("idea");
  await newer;
  answers[0]!("main");
  await older;
  assert.equal((store.get().status as { checkout: { branch: string } }).checkout.branch, "idea");
  git.dispose();
});
