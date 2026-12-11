// What one git change costs the host when a window shows many views of it.
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { memoryStorage } from "../src/app/storage.ts";
import { CompareRefTab } from "../src/compare/CompareRefTab.tsx";
import { CompareTreeTab } from "../src/compare/CompareTreeTab.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { MergeCard } from "../src/review/merge/MergeCard.tsx";
import { BranchDiff, MergeTab, ReviewTool } from "../src/review/Review.tsx";
import { Trees } from "../src/trees/Trees.tsx";
import { BranchSummaryView } from "../src/review/BranchSummary.tsx";
import { mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

async function busyWindow(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "now\n" });
  const trees = Array.from({ length: 8 }, (_, i) => `/work/orchard-wt/s${i}`);
  host.worktrees.push(...trees.map((path, i) => ({ path, branch: `s${i}`, ahead: 1 })));
  host.branches = ["main", "s0"];
  host.atRef.set("s0", new Map([["a.ts", { text: "then\n" }]]));
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.projects);
  app.store.set({ projectId: p.id, reviewCheckout: trees[0]! });
  const [a, b] = trees;
  // The Worktrees page, the review tool with its merge card, the merge tab and
  // branch diff beside it, a second worktree's merge card, and two comparisons.
  const view = await mount(
    h(App.Provider, { value: app }, [
      h(Trees, {}),
      h(ReviewTool, {}),
      h(MergeTab, { checkout: a! }),
      h(BranchDiff, { checkout: a! }),
      h(MergeCard, { checkout: b! }),
      h(BranchSummaryView, { projectId: p.id, checkout: a!, links: [], level: 3 }),
      h(CompareRefTab, { tab: { kind: "compareRef", checkout: "", path: "a.ts", ref: "s0" } }),
      h(CompareTreeTab, { tab: { kind: "compareTree", checkout: "", ref: "s0" } }),
      h(Dialogs, {}),
    ]),
  );
  t.after(() => view.unmount());
  await until(() => host.calls.some((c) => c.method === "vcs.worktreeDiff") && host.calls.some((c) => c.method === "vcs.mergePreview"));
  await wait(300);
  await settled();
  return { host, p, trees };
}

/** The reads the host was asked for since mark, by method. */
function since(host: FakeHost, mark: number): Record<string, number> {
  const out: Record<string, number> = {};
  for (const c of host.calls.slice(mark)) out[c.method] = (out[c.method] ?? 0) + 1;
  return out;
}

test("one commit in a worktree reads each thing once", { timeout: 30000 }, async (t) => {
  const { host, p, trees } = await busyWindow(t);
  const mark = host.calls.length;
  host.emit("vcs.changed", { projectId: p.id, checkout: trees[0]! });
  await wait(600);
  await settled();
  // It was 11, without the summary: the merge preview and the checks were read by each of three views.
  assert.deepEqual(since(host, mark), {
    "vcs.worktrees.list": 1,
    "vcs.branches": 1,
    "checks.get": 1,
    // The card's summary, and the diff's full preview.
    "vcs.mergePreview": 2,
    "vcs.branchSummary": 1,
    "vcs.fileAt": 1,
    "vcs.worktreeDiff": 1,
    "vcs.status": 1,
  });
});

test("eight sessions committing at once read each thing once", { timeout: 30000 }, async (t) => {
  const { host, p, trees } = await busyWindow(t);
  const mark = host.calls.length;
  for (const checkout of trees) {
    host.emit("vcs.changed", { projectId: p.id, checkout });
    host.emit("files.changed", { projectId: p.id, checkout, paths: ["a.ts"] });
  }
  // And one in the project folder, whose a.ts and tree the comparisons show.
  host.emit("files.changed", { projectId: p.id, checkout: "", paths: ["a.ts"] });
  await wait(600);
  await settled();
  // It was 37, without the summary: each event read the branches, the compared file and the
  // tree's diff again. Now a view reads once for the burst; two worktrees' reviews show.
  assert.deepEqual(since(host, mark), {
    "vcs.worktrees.list": 1,
    "vcs.branches": 1,
    "checks.get": 2,
    // Two cards' summaries, and the open diff's full preview.
    "vcs.mergePreview": 3,
    "vcs.branchSummary": 1,
    "vcs.fileAt": 1,
    "files.read": 1,
    "vcs.worktreeDiff": 1,
    "vcs.status": 1,
  });
});

test("a merge card scrolled away reads what it missed once it is shown, and not before", { timeout: 30000 }, async (t) => {
  // The page's own observer, which the test drives.
  const seen: ((entries: { isIntersecting: boolean }[]) => void)[] = [];
  const real = globalThis.IntersectionObserver;
  (globalThis as any).IntersectionObserver = class {
    constructor(f: (entries: { isIntersecting: boolean }[]) => void) {
      seen.push(f);
    }
    observe() {}
    disconnect() {}
  };
  t.after(() => ((globalThis as any).IntersectionObserver = real));
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "now\n" });
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => !!app.state.projects);
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(MergeCard, { checkout: "/work/orchard-wt/s0" })));
  t.after(() => view.unmount());
  await until(() => seen.length > 0);
  const previews = () => host.calls.filter((c) => c.method === "vcs.mergePreview").length;
  const before = previews();
  await settled(() => seen.forEach((f) => f([{ isIntersecting: false }])));
  host.emit("vcs.changed", { projectId: p.id, checkout: "/work/orchard-wt/s0" });
  host.emit("vcs.changed", { projectId: p.id, checkout: "/work/orchard-wt/s0" });
  await wait(400);
  assert.equal(previews(), before);
  await settled(() => seen.forEach((f) => f([{ isIntersecting: true }])));
  await until(() => previews() === before + 1);
  await wait(300);
  assert.equal(previews(), before + 1);
});
