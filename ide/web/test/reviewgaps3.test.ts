// Review and merge, the third pass: discarding a session's work, asking the
// session to resolve predicted conflicts, removing after a merge with the
// tree read again, the conflicting files after a merge, hiding whitespace,
// merging a worktree set at once and the summary's files linked to the diff.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { MergeState } from "../../proto/ts/proto.ts";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { MergeCard } from "../src/review/merge/MergeCard.tsx";
import { setBlocked, setMergedText, toMergeInSet } from "../src/review/merge/MergeSet.tsx";
import { BranchDiff, ignoreSpaceKey } from "../src/review/Review.tsx";
import { BranchSummaryView } from "../src/review/BranchSummary.tsx";
import { resolvePrompt } from "../src/review/model.ts";
import { treeActions } from "../src/trees/actions.ts";
import { discardText, setMembers } from "../src/trees/model.ts";
import { ownerOnly } from "../src/devices/model.ts";
import { button, mount, settled, until } from "./dom.ts";

async function project(t: { after(f: () => unknown): void }, role?: "watch") {
  const host = new FakeHost();
  if (role) host.role = role;
  const p = host.addProject("orchard", "/o", { "a.txt": "a\n" });
  host.branches = ["main", "done", "open", "dirty"];
  host.worktrees = [
    { path: "/o", branch: "main", main: true },
    { path: "/w/done", branch: "done", merged: true },
    { path: "/w/open", branch: "open", ahead: 2, kept: "not merged" },
    { path: "/w/dirty", branch: "dirty", merged: true, dirty: 3, kept: "uncommitted work" },
  ];
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => (role ? app.state.conn.status === "connected" : typeof app.state.status === "object"));
  await app.forecast.load(p.id);
  return { host, app, p };
}

const removed = (host: FakeHost) =>
  host.calls.filter((c) => c.method === "vcs.worktrees.remove").map((c) => c.params as { path: string; deleteBranch?: boolean; discard?: boolean });
const has = (root: HTMLElement, label: string) => [...root.querySelectorAll("button")].some((b) => b.textContent === label);

test("discarding says the branch, the commits and files that go, and the sessions that end", () => {
  assert.equal(
    discardText({ path: "/w/open", branch: "open", ahead: 2, dirty: 1 }, "main", ["fix login"], ""),
    "Deletes the folder /w/open and its branch open, with 2 commits not merged into main and 1 file not committed. The work is deleted, not merged. fix login is ended first.",
  );
  assert.equal(discardText({ path: "/w/x", branch: "", dirty: 2 }, "main", [], "Its 4 ignored files go too."), "Deletes the folder /w/x, with 2 files not committed. The work is deleted, not merged. Its 4 ignored files go too.");
});

test("a worktree with work to keep it offers Discard work, and one done with offers Remove", { timeout: 20000 }, async (t) => {
  const { host, app, p } = await project(t);
  const act = treeActions(app, { projectId: p.id, list: app.forecast.store.get().list!, branches: host.branches, sessions: [], fail: () => {} });
  const label = (path: string) => act.removal(act.list.worktrees.find((w) => w.path === path)!).label;
  assert.equal(label("/w/done"), "Remove...");
  assert.equal(label("/w/open"), "Discard work...");
  assert.equal(label("/w/dirty"), "Discard work...");
});

test("Discard work on the merge card ends the session there and deletes the folder and the branch, after a confirm that says so", { timeout: 20000 }, async (t) => {
  const { host, app, p } = await project(t);
  host.merge = { ...host.merge, branch: "open" };
  const s = host.addSession(p.id, "fix login", { checkout: "/w/open", state: "working" });
  await app.loadSessions();
  const view = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout: "/w/open" }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => has(view.root, "Discard work..."));
  await settled(() => button(view.root, "Discard work...").click());
  await until(() => !!view.root.querySelector(".dialog"));
  const dialog = view.root.querySelector(".dialog")!.textContent!;
  assert.match(dialog, /Discard the work in open\?/);
  assert.match(dialog, /its branch open, with 2 commits not merged into main\. The work is deleted, not merged\. fix login is ended first\./);
  await settled(() => button(view.root, "Discard work").click());
  await until(() => removed(host).length === 1);
  assert.deepEqual(removed(host), [{ projectId: p.id, path: "/w/open", discard: true }]);
  assert.ok(host.calls.some((c) => c.method === "sessions.end" && (c.params as { id: string }).id === s.id));
  assert.equal(host.branches.includes("open"), false);
  assert.equal(host.worktrees.some((w) => w.path === "/w/open"), false);
});

test("discarding is the owner's: a watching device has it disabled, with why", { timeout: 20000 }, async (t) => {
  const { host, app, p } = await project(t, "watch");
  const w = host.worktrees.find((x) => x.path === "/w/open")!;
  const act = treeActions(app, { projectId: p.id, list: { worktrees: host.worktrees, overlaps: [], order: [] }, branches: host.branches, sessions: [], fail: () => {} });
  assert.equal(act.removal(w).label, "Discard work...");
  assert.equal(act.removal(w).blocked, ownerOnly);
});

test("removing after a merge reads the worktree again, so the list read before the merge does not keep it", { timeout: 20000 }, async (t) => {
  const { host, app, p } = await project(t);
  host.merge = { ...host.merge, branch: "open" };
  const view = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout: "/w/open" }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Merge into main"));
  await settled(() => button(view.root, "Merge...").click());
  const box = () => view.root.querySelector<HTMLInputElement>(".dialog input[type=checkbox]");
  await until(() => !!box());
  await settled(() => box()!.click());
  // The merge makes the branch merged on the host; the card's list still says not merged.
  host.worktrees = host.worktrees.map((w) => (w.path === "/w/open" ? { path: w.path, branch: w.branch, merged: true } : w));
  assert.equal(app.forecast.store.get().list!.worktrees.find((w) => w.path === "/w/open")!.kept, "not merged");
  await settled(() => button(view.root, "Merge").click());
  await until(() => removed(host).length === 1);
  assert.deepEqual(removed(host), [{ projectId: p.id, path: "/w/open", deleteBranch: true }]);
  assert.doesNotMatch(view.root.textContent!, /was not removed/);
});

test("a merge card that predicts conflicts asks the session to rebase and resolve them in its worktree", { timeout: 20000 }, async (t) => {
  const { host, app, p } = await project(t);
  host.merge = { ...host.merge, branch: "open", conflicts: ["a.txt", "b.txt"] };
  const s = host.addSession(p.id, "fix login", { checkout: "/w/open", state: "waiting" });
  await app.loadSessions();
  const view = await mount(h(App.Provider, { value: app }, h(MergeCard, { checkout: "/w/open" })));
  t.after(() => view.unmount());
  await until(() => has(view.root, "Ask fix login to resolve them"));
  await settled(() => button(view.root, "Ask fix login to resolve them").click());
  await until(() => host.calls.some((c) => c.method === "sessions.queue"));
  const queued = host.calls.find((c) => c.method === "sessions.queue")!.params as { id: string; text: string };
  assert.equal(queued.id, s.id);
  assert.equal(queued.text, resolvePrompt("main", ["a.txt", "b.txt"]));
  assert.match(queued.text, /Rebase this branch onto main here in this worktree, resolve each conflict/);

  // With no conflict predicted, it is not offered.
  host.merge = { ...host.merge, conflicts: [] };
  const clean = await mount(h(App.Provider, { value: app }, h(MergeCard, { checkout: "/w/done" })));
  t.after(() => clean.unmount());
  await until(() => clean.root.textContent!.includes("Merge into main"));
  assert.equal(has(clean.root, "Ask fix login to resolve them"), false);
});

test("after a merge that conflicts, the card lists each conflicting file with Open", { timeout: 20000 }, async (t) => {
  const { host, app } = await project(t);
  host.merge = { ...host.merge, branch: "done" };
  host.stopOn = ["a.txt", "src/b.ts"];
  const view = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout: "/w/done" }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Merge into main"));
  await settled(() => button(view.root, "Merge...").click());
  await settled(() => button(view.root, "Merge").click());
  await until(() => !!view.root.querySelector(".merge-conflicts"));
  const rows = [...view.root.querySelectorAll(".merge-conflicts li")].map((li) => li.textContent);
  assert.deepEqual(rows, ["a.txtOpen", "src/b.tsOpen"]);
  app.store.set({ layout: { ...app.state.layout } });
  await settled(() => view.root.querySelector<HTMLButtonElement>('.merge-conflicts button[aria-label="Open src/b.ts"]')!.click());
  assert.ok(JSON.stringify(app.state.layout).includes('"path":"src/b.ts"'), "the conflict opens");
});

test("the review diff can hide whitespace changes: the host leaves them out, undo goes, and the choice is kept", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.merge = { ...host.merge, diff: "diff --git a/x b/x\nindex aaaa..bbbb 100644\n@@ -1 +1 @@\n-a\n+b\n" };
  const storage = memoryStorage();
  const app = deskController(createClient(host.connect), storage);
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(BranchDiff, { checkout: "/work/orchard-wt/side" })));
  t.after(() => view.unmount());
  const undos = () => [...view.root.querySelectorAll("button")].filter((b) => b.textContent === "Undo this change...").length;
  await until(() => undos() === 1);
  const box = () => [...view.root.querySelectorAll<HTMLLabelElement>(".review-space label")].find((l) => l.textContent === "Hide whitespace changes")!.querySelector("input")!;
  await settled(() => box().click());
  await until(() => host.calls.some((c) => c.method === "vcs.mergePreview" && (c.params as { ignoreSpace?: boolean }).ignoreSpace));
  await until(() => undos() === 0);
  assert.match(view.root.textContent!, /Files changed only in whitespace are not listed\./);
  assert.equal(storage.getItem(ignoreSpaceKey), "1");
  await settled(() => box().click());
  await until(() => undos() === 1);
  assert.equal(storage.getItem(ignoreSpaceKey), null);
});

const state = (m: Partial<MergeState>): MergeState => ({
  branch: "b",
  commit: "c1",
  subject: "",
  into: "main",
  intoCommit: "i1",
  commits: 1,
  files: 1,
  added: 1,
  removed: 0,
  passed: 0,
  diff: "",
  diffFiles: [],
  uncommitted: "",
  uncommittedFiles: [],
  ...m,
});

test("a worktree set merges at once only when none of it is blocked or would conflict", () => {
  const api = { path: "/s/api", name: "api", merge: state({ branch: "x" }) };
  const web = { path: "/s/web", name: "web", merge: state({ branch: "y" }) };
  const none = { path: "/s/docs", name: "docs", merge: state({ commits: 0 }) };
  assert.deepEqual(toMergeInSet([api, web, none]).map((m) => m.name), ["api", "web"]);
  assert.equal(setBlocked([api, web, none]), undefined);
  assert.equal(setBlocked([none]), "Nothing in the set is left to merge.");
  assert.match(setBlocked([api, { ...web, merge: state({ blocked: "1 check failed" }) }])!, /^web cannot be merged: 1 check failed\./);
  assert.match(setBlocked([{ ...api, merge: state({ conflicts: ["a.ts"] }) }, web])!, /^api: Will conflict with main in a\.ts\. Merge it on its own card/);
  assert.equal(setMergedText(["api", "web"]), "Merged api, web.");
  assert.equal(setMergedText(["api"], { name: "web", why: "1 check failed." }), "Merged api. Stopped at web: 1 check failed.");
  assert.equal(setMergedText([], { name: "api", why: "1 check failed." }), "Stopped at api: 1 check failed. Nothing was merged.");
});

test("Merge all on a worktree set's card merges each repository's branch after one confirmation", { timeout: 20000 }, async (t) => {
  const { host, app, p } = await project(t);
  const set = { api: "/s/login/api", web: "/s/login/web" };
  host.addSession(p.id, "login", { checkout: "/s/login", worktrees: [set.api, set.web], state: "waiting" });
  host.merge = { ...host.merge, branch: "login" };
  host.merges = { [set.web]: { ...host.merge, branch: "login-web", commit: "7d1e0f2", intoCommit: "5c3b2a1" } };
  await app.loadSessions();
  assert.deepEqual(setMembers(app.state.sessions!, set.api).map((m) => m.name), ["api", "web"]);
  const view = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout: set.api }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => has(view.root, "Merge all 2..."));
  await settled(() => button(view.root, "Merge all 2...").click());
  await until(() => !!view.root.querySelector(".dialog"));
  const dialog = view.root.querySelector(".dialog")!.textContent!;
  assert.match(dialog, /Merge 2 worktrees of the set\?/);
  assert.match(dialog, /login into main, 3 commits/);
  assert.match(dialog, /login-web into main, 3 commits/);
  await settled(() => button(view.root, "Merge all").click());
  await until(() => view.root.textContent!.includes("Merged api, web."));
  const merges = host.calls.filter((c) => c.method === "vcs.merge").map((c) => c.params as { checkout: string; commit: string });
  assert.deepEqual(
    merges.map((m) => [m.checkout, m.commit]),
    [
      [set.api, host.merge.commit],
      [set.web, "7d1e0f2"],
    ],
  );

  // One that would conflict is merged on its own card.
  host.merges[set.web] = { ...host.merges[set.web]!, conflicts: ["web/app.ts"] };
  const again = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout: set.api }), h(Dialogs, {})]));
  t.after(() => again.unmount());
  await until(() => has(again.root, "Merge all 2..."));
  await settled(() => button(again.root, "Merge all 2...").click());
  await until(() => again.root.textContent!.includes("web: Will conflict with main in web/app.ts. Merge it on its own card"));
  assert.equal(host.calls.filter((c) => c.method === "vcs.merge").length, 2);
});

test("the branch summary's files open the review diff at that file", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.summary = { ...host.summary, files: [{ path: "x", added: 1, removed: 1 }, { path: "y", added: 1, removed: 1 }] };
  host.merge = { ...host.merge, diff: "diff --git a/x b/x\nindex aaaa..bbbb 100644\n@@ -1 +1 @@\n-a\n+b\ndiff --git a/y b/y\nindex cccc..dddd 100644\n@@ -1 +1 @@\n-c\n+d\n" };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id });
  const shown: string[] = [];
  const summary = await mount(h(App.Provider, { value: app }, h(BranchSummaryView, { projectId: p.id, checkout: "/w/side", links: [], level: 3, showFile: (f) => shown.push(f) })));
  t.after(() => summary.unmount());
  await until(() => !!summary.root.querySelector('button[aria-label="Show the diff of y"]'));
  await settled(() => summary.root.querySelector<HTMLButtonElement>('button[aria-label="Show the diff of y"]')!.click());
  assert.deepEqual(shown, ["y"]);

  // The diff, opened at y, puts the focus on y's name.
  app.store.set({ focusReview: "/w/side", focusReviewFile: "y" });
  const diff = await mount(h(App.Provider, { value: app }, h(BranchDiff, { checkout: "/w/side" })));
  t.after(() => diff.unmount());
  await until(() => (diff.root.ownerDocument.activeElement as HTMLElement | null)?.dataset?.reviewFile === "y");
  assert.equal(app.state.focusReviewFile, undefined, "once");
});
