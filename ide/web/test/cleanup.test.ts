// Cleaning up after helpers: a merged worktree is removed from its merge
// card, and every merged one at once from the worktree form, which the desk
// and the phone share.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { MergeCard } from "../src/review/merge/MergeCard.tsx";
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
  const app = new Controller(createClient(host.connect), memoryStorage(), 1400);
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
  await until(() => open.root.textContent!.includes("Merge into main"));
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
