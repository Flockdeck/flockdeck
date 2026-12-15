// Git in the window: staging, unstaging and reverting a change, the commit
// being written, pushing and pulling, and the diff tabs that follow them.
import { test } from "node:test";
import assert from "node:assert/strict";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { deskController } from "./deskapp.ts";
import { find, tabId } from "../src/app/layout.ts";
import { canUnstage, revertManyText, revertText } from "../src/changes/diff.ts";
import { fileKey } from "../src/files/buffers.ts";
import { confirmDialog, fakeDesk, settle } from "./fakedesk.ts";
import { memoryStorage } from "../src/app/storage.ts";

test("Unstage is offered for a staged change that Revert would discard", () => {
  const change = (index: string, worktree: string, conflict = false) => ({ path: "a", index, worktree, conflict });
  assert.equal(canUnstage(change("M", ".")), true);
  assert.equal(canUnstage(change("M", "M")), true);
  assert.equal(canUnstage(change("D", ".")), true);
  assert.equal(canUnstage(change(".", "M")), false, "nothing staged");
  assert.equal(canUnstage(change("?", "?")), false, "untracked");
  assert.equal(canUnstage(change("A", ".")), false, "Revert already unstages it");
  assert.equal(canUnstage(change("U", "U", true)), false, "a conflict is resolved, not unstaged");
});

test("unstaging asks the host for the change's paths and reads the status again", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "one\n" });
  const t = createClient(host.connect, { backoff: [0.01] });
  const app = deskController(t);
  await settle();
  host.changes.set(p.id, [{ path: "a.txt", index: "M", worktree: "M", conflict: false }]);
  await app.refreshStatus();
  const [c] = typeof app.state.status === "object" ? app.state.status.changes : [];
  await app.unstage(c!);
  const call = host.calls.find((x) => x.method === "vcs.unstage");
  assert.deepEqual((call?.params as { paths: string[] }).paths, ["a.txt"]);
  const after = typeof app.state.status === "object" ? app.state.status.changes : [];
  assert.equal(after[0]?.index, ".");
  assert.equal(app.state.gitError, undefined);
  app.dispose();
  t.close();
});

test("a push the host will not send unasked asks, then confirms", async () => {
  const x = await fakeDesk();
  x.host.ahead = 1;
  x.host.pushRisk = "push.default would send more than the current branch";
  assert.equal(await x.app.git("push"), false);
  assert.equal(x.host.ahead, 1);
  const d = confirmDialog(x.app);
  assert.match(d.text, /push\.default/);
  await d.run();
  assert.equal(x.host.ahead, 0);
  x.done();
});

test("pull, then push stops when the pull fails and says why", async () => {
  const x = await fakeDesk();
  x.host.pullError = "fatal: Not possible to fast-forward";
  await x.app.pullThenPush();
  assert.equal(x.called("vcs.push"), 0);
  assert.match(x.app.state.gitError ?? "", /fast-forward/);
  x.done();
});

test("the commit being written does not follow to another checkout or project", async () => {
  const x = await fakeDesk();
  const other = x.host.addProject("ferry", "/f", {});
  await x.app.reload();
  const write = () => x.app.store.set({ commitMessage: "m", unchecked: new Set(["a.txt"]) });
  const clean = () => assert.deepEqual([x.app.state.commitMessage, x.app.state.unchecked.size], ["", 0]);
  write();
  x.app.setCheckout("/o-tree");
  clean();
  write();
  x.app.switchProject(other.id);
  clean();
  x.done();
});

test("the commit message being written waits in its own checkout, and in a page loaded again, until it is committed", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "one\n" });
  const storage = memoryStorage();
  const open = async () => {
    const c = createClient(host.connect, { backoff: [0.01] });
    const app = deskController(c, storage);
    t.after(() => (app.dispose(), c.close()));
    await settle();
    await app.switchProject(p.id);
    return app;
  };
  const app = await open();
  app.store.set({ commitMessage: "Fix the orchard" });
  app.setCheckout("/o-tree");
  assert.equal(app.state.commitMessage, "", "another checkout has its own");
  app.store.set({ commitMessage: "Tree work" });
  app.setCheckout("/o");
  assert.equal(app.state.commitMessage, "Fix the orchard");
  // A phone reloads a page it put in the background.
  const again = await open();
  assert.equal(again.state.commitMessage, "Fix the orchard");
  // An amend's message is the last commit's, and amending is not kept.
  again.store.set({ amending: { message: "Old", subject: "Old", pushed: [] } as never, commitMessage: "Old" });
  assert.equal((await open()).state.commitMessage, "Fix the orchard");
  again.store.set({ amending: undefined, commitMessage: "" });
  assert.equal((await open()).state.commitMessage, "", "committed or cleared, it is gone");
});

test("diff tabs close once their change is committed, compare tabs once chosen", async () => {
  const x = await fakeDesk();
  x.host.changes.set(x.p.id, [{ path: "a.txt", index: ".", worktree: "M", conflict: false }]);
  await x.app.refreshStatus();
  const diff = { kind: "diff", path: "a.txt", checkout: "" } as const;
  const compare = { kind: "compare", path: "a.txt", checkout: "" } as const;
  x.app.open(diff);
  x.host.changes.set(x.p.id, []);
  await x.app.refreshStatus();
  assert.equal(find(x.app.state.layout, tabId(diff)), undefined);

  const ref = x.app.fileRef(compare);
  await x.app.buffers.open(ref);
  x.app.buffers.edit(fileKey(ref), "mine\n");
  x.host.touch(x.p.id, "a.txt", "theirs\n");
  await x.app.buffers.changedOnDisk(fileKey(ref));
  x.app.open(compare);
  assert.ok(find(x.app.state.layout, tabId(compare)));
  await x.app.buffers.keepMine(fileKey(ref));
  assert.equal(find(x.app.state.layout, tabId(compare)), undefined);
  x.done();
});

test("reverting says what is lost, and keeps what is not committed", () => {
  const added = revertText({ path: "n", index: "A", worktree: ".", conflict: false });
  assert.equal(added.action, "Unstage");
  assert.match(added.text, /stays on disk/);
  assert.match(revertText({ path: "n", index: "R", worktree: ".", from: "o", conflict: false }).text, /o is restored/);
  assert.equal(revertText({ path: "n", index: "?", worktree: "?", conflict: false }).action, "Delete");
});

test("reverting several files says what happens to each kind, and where they are kept", () => {
  const changed = { path: "a.txt", index: ".", worktree: "M", conflict: false };
  const added = { path: "n.txt", index: "A", worktree: ".", conflict: false };
  const loose = { path: "x.txt", index: "?", worktree: "?", conflict: false };
  const renamed = { path: "new.txt", from: "old.txt", index: "R", worktree: ".", conflict: false };
  assert.deepEqual(revertManyText([changed]), revertText(changed));
  const all = revertManyText([changed, added, loose, renamed]);
  assert.equal(all.title, "Revert 4 files?");
  assert.equal(
    all.text,
    "1 file goes back to the last commit. 2 files not in the last commit leave the index and stay on disk. 1 file not in git is deleted. Local history keeps each text file under 1 MB as it was.",
  );
  assert.equal(revertManyText([added, renamed]).danger, false, "nothing is thrown away");
  assert.match(revertManyText([changed, { ...changed, path: "b.txt" }]).text, /^2 files go back to the last commit\./);
});
