// Cleaning up after helpers: a merged worktree is removed from its merge
// card, and every merged one at once from the worktree form, which the desk
// and the phone share.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { MergeCard, removeAfterMergeKey } from "../src/review/merge/MergeCard.tsx";
import { isMergeKey } from "../src/review/merge/keys.ts";
import { NewWorktree } from "../src/trees/NewWorktree.tsx";
import { treeActions } from "../src/trees/actions.ts";
import { button, mount, settled, until } from "./dom.ts";

async function project(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "a\n" });
  host.branches = ["main", "done", "busy", "open"];
  host.worktrees = [
    { path: "/o", branch: "main", main: true },
    { path: "/w/done", branch: "done", merged: true },
    { path: "/w/busy", branch: "busy", merged: true, kept: "a session runs in it" },
    { path: "/w/open", branch: "open", ahead: 2 },
  ];
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  await app.forecast.load(p.id);
  return { host, app, p };
}

const removed = (host: FakeHost) => host.calls.filter((c) => c.method === "vcs.worktrees.remove").map((c) => c.params as { path: string; deleteBranch?: boolean });

test("Remove merged takes every merged worktree nothing keeps, with its branch", { timeout: 20000 }, async (t) => {
  const { host, app, p } = await project(t);
  const act = treeActions(app, { projectId: p.id, list: app.forecast.store.get().list!, branches: host.branches, sessions: [], fail: () => {} });
  const view = await mount(h(App.Provider, { value: app }, [h(NewWorktree, { act }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Remove 1 merged...").click());
  await until(() => view.root.textContent!.includes("Remove 1 merged worktree?"));
  assert.match(view.root.textContent!, /done \(done\)/);
  await settled(() => button(view.root, "Remove all").click());
  await until(() => removed(host).length === 1);
  assert.deepEqual(removed(host), [{ projectId: p.id, path: "/w/done", deleteBranch: true }]);
  assert.deepEqual(host.worktrees.map((w) => w.path), ["/o", "/w/busy", "/w/open"]);
  assert.equal(host.branches.includes("done"), false);
});

test("in a folder of repositories each merged worktree is removed from its own repository", { timeout: 20000 }, async (t) => {
  const { host, app, p } = await project(t);
  const list = { worktrees: [{ path: "/o/api", branch: "main", main: true, repo: "api" }, { path: "/w/api-fix", branch: "fix", merged: true, repo: "api" }], overlaps: [], order: [] };
  host.worktrees = list.worktrees;
  const act = treeActions(app, { projectId: p.id, list, branches: [], sessions: [], fail: () => {} });
  await act.removeMerged();
  const dialog = app.state.dialog;
  assert.ok(dialog?.kind === "confirm");
  await dialog.run();
  assert.deepEqual(removed(host), [{ projectId: p.id, repo: "api", path: "/w/api-fix", deleteBranch: true }]);
});

test("a merge card offers to remove the worktree whenever its branch is merged, merged here or before", { timeout: 20000 }, async (t) => {
  const { host, app, p } = await project(t);
  const has = (root: HTMLElement, label: string) => [...root.querySelectorAll("button")].some((b) => b.textContent === label);
  host.merge = { ...host.merge, branch: "open" };
  const open = await mount(h(App.Provider, { value: app }, h(MergeCard, { checkout: "/w/open" })));
  await until(() => /Merge \S+ into main/.test(open.root.textContent!));
  assert.equal(has(open.root, "Remove worktree..."), false, "a branch with work to merge is kept");
  open.unmount();

  host.merge = { ...host.merge, branch: "done" };
  const view = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout: "/w/done" }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => has(view.root, "Remove worktree..."));
  await settled(() => button(view.root, "Remove worktree...").click());
  await settled(() => button(view.root, "Remove with branch").click());
  await until(() => removed(host).length === 1);
  assert.deepEqual(removed(host), [{ projectId: p.id, path: "/w/done", deleteBranch: true }]);
});

test("the merge confirmation can remove the worktree and its branch after merging, and the project remembers the choice", { timeout: 20000 }, async (t) => {
  const { host, app, p } = await project(t);
  host.merge = { ...host.merge, branch: "open" };
  const view = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout: "/w/open" }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => /Merge \S+ into main/.test(view.root.textContent!));
  await settled(() => button(view.root, "Merge...").click());
  const box = () => view.root.querySelector<HTMLInputElement>(".dialog input[type=checkbox]");
  await until(() => !!box());
  assert.equal(box()!.checked, false, "off at first");
  assert.match(view.root.querySelector(".dialog")!.textContent!, /Remove the worktree and its branch after merging/);
  await settled(() => box()!.click());
  await settled(() => button(view.root, "Merge").click());
  await until(() => removed(host).length === 1);
  assert.deepEqual(removed(host), [{ projectId: p.id, path: "/w/open", deleteBranch: true }], "no second confirmation");
  assert.equal(app.storage.getItem(removeAfterMergeKey(p.id)), "1");
  // The next merge in the project starts with the box ticked.
  host.merge = { ...host.merge, branch: "busy" };
  const next = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout: "/w/busy" }), h(Dialogs, {})]));
  t.after(() => next.unmount());
  view.unmount();
  await until(() => /Merge \S+ into main/.test(next.root.textContent!));
  await settled(() => button(next.root, "Merge...").click());
  await until(() => !!next.root.querySelector<HTMLInputElement>(".dialog input[type=checkbox]"));
  assert.equal(next.root.querySelector<HTMLInputElement>(".dialog input[type=checkbox]")!.checked, true);
  // A worktree something keeps is merged but stays, and the window says why.
  await settled(() => button(next.root, "Merge").click());
  await until(() => next.root.textContent!.includes("busy was not removed. Kept: a session runs in it"));
  assert.equal(removed(host).length, 1);
});

test("removing the worktree after merging ends the helper that finished in it first, which would otherwise keep it", { timeout: 20000 }, async (t) => {
  const { host, app, p } = await project(t);
  host.merge = { ...host.merge, branch: "open" };
  const helper = host.addSession(p.id, "Fixer", { state: "finished", checkout: "/w/open" });
  await app.loadSessions();
  await until(() => !!app.state.sessions?.some((s) => s.id === helper.id));
  app.storage.setItem(removeAfterMergeKey(p.id), "1");
  const view = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout: "/w/open" }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => /Merge \S+ into main/.test(view.root.textContent!));
  await settled(() => button(view.root, "Merge...").click());
  await until(() => !!view.root.querySelector(".dialog input[type=checkbox]"));
  assert.match(view.root.querySelector(".dialog")!.textContent!, /End Fixer, then remove the worktree and its branch after merging/);
  await settled(() => button(view.root, "Merge").click());
  await until(() => removed(host).length === 1);
  const at = (method: string) => host.calls.findIndex((c) => c.method === method);
  assert.ok(at("sessions.end") >= 0 && at("sessions.end") < at("vcs.worktrees.remove"), "ended, then removed");
});

test("a helper still working in the worktree is not ended by a merge: the worktree stays, as before", { timeout: 20000 }, async (t) => {
  const { host, app, p } = await project(t);
  host.merge = { ...host.merge, branch: "open" };
  const helper = host.addSession(p.id, "Fixer", { state: "working", checkout: "/w/open" });
  await app.loadSessions();
  await until(() => !!app.state.sessions?.some((s) => s.id === helper.id));
  const view = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout: "/w/open" }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => /Merge \S+ into main/.test(view.root.textContent!));
  await settled(() => button(view.root, "Merge...").click());
  await until(() => !!view.root.querySelector(".dialog input[type=checkbox]"));
  assert.match(view.root.querySelector(".dialog")!.textContent!, /^(?!.*End Fixer).*Remove the worktree and its branch after merging/s);
  await settled(() => view.root.querySelector<HTMLInputElement>(".dialog input[type=checkbox]")!.click());
  await settled(() => button(view.root, "Merge").click());
  await until(() => removed(host).length === 1);
  assert.equal(host.calls.some((c) => c.method === "sessions.end"), false);
});

test("Ctrl+Enter, or Cmd+Enter on a Mac, is the merge key", () => {
  const k = (m: { ctrl?: boolean; meta?: boolean; shift?: boolean }) => ({ key: "Enter", ctrlKey: !!m.ctrl, metaKey: !!m.meta, altKey: false, shiftKey: !!m.shift });
  assert.ok(isMergeKey(k({ ctrl: true }), false));
  assert.ok(isMergeKey(k({ meta: true }), true));
  assert.ok(!isMergeKey(k({ meta: true }), false));
  assert.ok(!isMergeKey(k({ ctrl: true, shift: true }), false));
  assert.ok(!isMergeKey(k({}), false));
});

test("when the worktree cannot be removed after a merge, the card says both, and the dialog does not offer the merge again", { timeout: 20000 }, async (t) => {
  const { host, app } = await project(t);
  host.merge = { ...host.merge, branch: "open" };
  const view = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout: "/w/open" }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => /Merge \S+ into main/.test(view.root.textContent!));
  await settled(() => button(view.root, "Merge...").click());
  await until(() => !!view.root.querySelector(".dialog input[type=checkbox]"));
  await settled(() => view.root.querySelector<HTMLInputElement>(".dialog input[type=checkbox]")!.click());
  host.failing.add("vcs.worktrees.remove");
  await settled(() => button(view.root, "Merge").click());
  await until(() => /Merged as \w+\. The worktree was not removed\. The machine is busy\./.test(view.root.textContent!));
  assert.ok(view.root.querySelector(".dialog") === null, "the merge is done, so its dialog goes");
});
