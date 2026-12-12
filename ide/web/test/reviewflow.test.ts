// Reviewing a helper's branch on the desk: generated files folded away, a
// long diff painted only where it is seen, the keyboard from change to change
// and file to file, and the merge reached from the session's menu.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { MergeState } from "../../proto/ts/proto.ts";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { BranchDiff, MergeTab } from "../src/review/Review.tsx";
import { pairFiles, branchFiles, noLinesText } from "../src/review/model.ts";
import { diffMove, stepFrom } from "../src/review/keys.ts";
import { button, mount, settled, until, window } from "./dom.ts";
import { MergeCard } from "../src/review/merge/MergeCard.tsx";
import { Dialogs } from "../src/app/Overlays.tsx";
import { ruleOf } from "./webfiles.ts";
import { setOthers, setText } from "../src/trees/model.ts";

const checkout = "/work/orchard-wt/side";

async function shown(t: { after: (f: () => unknown) => void }, merge: Partial<MergeState>, view: "diff" | "merge" = "diff") {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.merge = { ...host.merge, ...merge };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id });
  const v = await mount(h(App.Provider, { value: app }, h(view === "diff" ? BranchDiff : MergeTab, { checkout })));
  t.after(() => v.unmount());
  return { app, host, root: v.root };
}

const twoFiles: Partial<MergeState> = {
  diff: [
    "diff --git a/a.go b/a.go\n@@ -1,2 +1,2 @@\n-one\n+uno\n same\n@@ -10 +10 @@\n-ten\n+diez\n",
    "diff --git a/b.go b/b.go\n@@ -1 +1 @@\n-x\n+equis\n",
  ].join(""),
  diffFiles: [
    { path: "a.go", rel: "a.go", added: 2, removed: 2 },
    { path: "package-lock.json", rel: "package-lock.json", added: 900, removed: 850, generated: true },
    { path: "b.go", rel: "b.go", added: 1, removed: 1 },
  ],
};

test("a generated file is listed folded, with its counts, and the files after it keep their own hunks", { timeout: 20000 }, async (t) => {
  const paired = pairFiles(twoFiles.diffFiles!, branchFiles(twoFiles.diff!));
  assert.deepEqual(paired.map((f) => f?.path), ["a.go", undefined, "b.go"]);
  const { root } = await shown(t, twoFiles);
  await until(() => root.querySelectorAll("section").length === 3);
  const lock = root.querySelectorAll("section")[1]!.textContent!;
  assert.match(lock, /package-lock\.json.*\+900 −850.*Generated file, not shown\..*Open it in Compare/);
  assert.match(root.querySelectorAll("section")[2]!.textContent!, /equis/);
});

test("a long diff lays out and paints only the files in sight", () => {
  assert.match(ruleOf("src/review/review.css", ".diff-rows > section"), /content-visibility: auto/);
});

test("in a branch's diff each change is one Tab stop, and the keys go from change to change, file to file and line to line", { timeout: 20000 }, async (t) => {
  const { root } = await shown(t, twoFiles);
  await until(() => root.querySelectorAll("button.is-commentable").length === 7);
  const numbers = [...root.querySelectorAll<HTMLButtonElement>("button.is-commentable")];
  assert.deepEqual(
    numbers.map((b) => b.tabIndex),
    [0, -1, -1, 0, -1, 0, -1],
    "only the first line of each change is in the Tab order",
  );
  const rows = root.querySelector(".diff-rows")!;
  const press = (key: string, mods: { ctrlKey?: boolean; shiftKey?: boolean; altKey?: boolean } = {}) =>
    settled(() => (window.document.activeElement as unknown as HTMLElement).dispatchEvent(new window.KeyboardEvent("keydown", { key, bubbles: true, ...mods }) as unknown as Event));
  const focused = () => window.document.activeElement as unknown as HTMLElement;
  numbers[0]!.focus();
  await press("F7", { ctrlKey: true });
  assert.equal(focused(), numbers[3], "next change, in the same file");
  await press("F7", { ctrlKey: true });
  assert.equal(focused(), numbers[5], "next change, in the next file shown");
  await press("F7", { ctrlKey: true, shiftKey: true });
  assert.equal(focused(), numbers[3]);
  await press("ArrowDown");
  assert.equal(focused(), numbers[4], "down a line");
  await press("ArrowUp");
  await press("ArrowUp");
  assert.equal(focused(), numbers[2]);
  await press("ArrowDown", { altKey: true });
  assert.match(focused().textContent!, /^package-lock\.json/, "next file, a generated one too");
  await press("ArrowDown", { altKey: true });
  assert.match(focused().textContent!, /^b\.go/);
  await press("ArrowUp", { altKey: true });
  await press("ArrowUp", { altKey: true });
  assert.match(focused().textContent!, /^a\.go/);
  assert.ok(rows.contains(focused()));
});

test("the diff keys: Ctrl+F7 or Cmd+F7 on a Mac for changes, Alt with an arrow for files, and arrows alone only on a line", () => {
  const k = (key: string, m: { ctrl?: boolean; meta?: boolean; shift?: boolean; alt?: boolean } = {}) => ({ key, ctrlKey: !!m.ctrl, metaKey: !!m.meta, shiftKey: !!m.shift, altKey: !!m.alt });
  assert.deepEqual(diffMove(k("F7", { ctrl: true }), false, false), { to: "change", step: 1 });
  assert.deepEqual(diffMove(k("F7", { meta: true, shift: true }), true, false), { to: "change", step: -1 });
  assert.equal(diffMove(k("F7"), false, true), undefined, "F7 alone is the debugger's");
  assert.equal(diffMove(k("F7", { ctrl: true }), true, false), undefined);
  assert.deepEqual(diffMove(k("ArrowUp", { alt: true }), false, false), { to: "file", step: -1 });
  assert.deepEqual(diffMove(k("ArrowDown"), false, true), { to: "line", step: 1 });
  assert.equal(diffMove(k("ArrowDown"), false, false), undefined, "the page scrolls as usual elsewhere");
  // From inside a change, back goes to its start; from its start, to the one before.
  const at = (focus: number) => (t: number) => (t < focus ? "before" : t === focus ? "same" : "after") as "before" | "same" | "after";
  assert.equal(stepFrom([0, 10, 20], at(15), -1), 10);
  assert.equal(stepFrom([0, 10, 20], at(10), -1), 0);
  assert.equal(stepFrom([0, 10, 20], at(10), 1), 20);
  assert.equal(stepFrom([0, 10, 20], at(20), 1), undefined);
  assert.equal(stepFrom([0, 10, 20], at(-5), 1), 0);
});

test("Confirm merge, where a session's Merge... leads, has the Merge button, and Ctrl+Enter there opens the confirmation", { timeout: 20000 }, async (t) => {
  const { app, root } = await shown(t, {}, "merge");
  await until(() => [...root.querySelectorAll("button")].some((b) => b.textContent === "Merge..."));
  assert.match(root.textContent!, /Merge side into main/);
  assert.match(root.textContent!, /Ctrl\+Enter opens the confirmation/);
  const page = root.querySelector(".page")!;
  await settled(() => page.dispatchEvent(new window.KeyboardEvent("keydown", { key: "Enter", bubbles: true }) as unknown as Event));
  assert.equal(app.store.get().dialog, undefined, "Enter alone does nothing");
  await settled(() => page.dispatchEvent(new window.KeyboardEvent("keydown", { key: "Enter", ctrlKey: true, bubbles: true }) as unknown as Event));
  const d = app.store.get().dialog;
  assert.ok(d?.kind === "confirm" && d.title === "Merge side into main?");
});

test("Confirm merge lists the commits it takes in", { timeout: 20000 }, async (t) => {
  const { root } = await shown(t, {}, "merge");
  await until(() => !!root.querySelector(".merge-commits"));
  const items = [...root.querySelectorAll(".merge-commits li")].map((li) => li.textContent);
  assert.equal(items.length, 2);
  assert.match(items[0]!, /3f9c1a2 Return the failing field/);
  // Only a branch read of the commit the merge shows is listed as what it takes in.
  const other = await shown(t, { commit: "aaaaaaa" }, "merge");
  await until(() => [...other.root.querySelectorAll("button")].some((b) => b.textContent === "Merge..."));
  await settled();
  assert.ok(other.root.querySelector(".merge-commits") === null);
});

test("a merge that would conflict offers to rebase the worktree first, so the conflicts are resolved there", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.worktrees.push({ path: checkout, branch: "side", behind: 2, ahead: 1 });
  host.merge = { ...host.merge, conflicts: ["a.txt"] };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id });
  const v = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout }), h(Dialogs, {})]));
  t.after(() => v.unmount());
  const rebase = () => [...v.root.querySelectorAll("button")].find((b) => b.textContent === "Rebase onto main...");
  await until(() => !!rebase());
  await settled(() => rebase()!.click());
  await until(() => /Rebase side onto main\?/.test(v.root.querySelector('[role="dialog"]')?.textContent ?? ""));
  await settled(() => button(v.root.querySelector<HTMLElement>('[role="dialog"]')!, "Rebase").click());
  await until(() => host.calls.some((c) => c.method === "vcs.integrate" && (c.params as { checkout: string }).checkout === checkout));
  // A merge with no conflict to come has no such offer.
  const clean = await shown(t, {}, "merge");
  clean.host.worktrees.push({ path: checkout, branch: "side", behind: 2, ahead: 1 });
  await until(() => [...clean.root.querySelectorAll("button")].some((b) => b.textContent === "Merge..."));
  await settled();
  assert.ok(![...clean.root.querySelectorAll("button")].some((b) => b.textContent?.startsWith("Rebase onto")));
});

test("a merge card in a worktree set names the set's other repositories, each merged on its own card", { timeout: 20000 }, async (t) => {
  const set = "C:\\work\\orchard-login";
  const sessions = [{ checkout: set, worktrees: [`${set}\\api`, `${set}\\Web`, `${set}\\tools\\cli`] }];
  assert.deepEqual(setOthers(sessions, "c:/work/orchard-login/api/"), ["Web", "tools/cli"]);
  assert.deepEqual(setOthers(sessions, "C:\\work\\orchard"), [], "a worktree in no set");
  assert.equal(setText(["web"]), "One of a worktree set: web is merged on its own card.");
  assert.equal(setText([]), undefined);

  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.addSession(p.id, "login", { checkout: "/work/orchard-wt", worktrees: [checkout, "/work/orchard-wt/web"] });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id });
  const v = await mount(h(App.Provider, { value: app }, h(MergeCard, { checkout })));
  t.after(() => v.unmount());
  await until(() => /One of a worktree set: web is merged on its own card\./.test(v.root.textContent ?? ""));
});

test("a file too large to show, outside the checkout, opens in Compare by its path from the top at the two commits", { timeout: 20000 }, async (t) => {
  const { app, root } = await shown(t, {
    diff: "",
    diffFiles: [
      { path: "tools/big.json", rel: "", added: 9000, removed: 0, cut: true },
      { path: "sub/big.json", rel: "big.json", added: 9000, removed: 0, cut: true },
    ],
  });
  await until(() => root.querySelectorAll(".review-cut button").length === 2);
  const [outside] = [...root.querySelectorAll<HTMLElement>(".review-cut button")];
  await settled(() => outside!.click());
  // The fake's merge is of 3f9c1a2 into 9b01e44.
  const tab = app.state.layout.groups.flatMap((g) => g.tabs).find((x) => x.kind === "compareRef");
  assert.deepEqual(tab, { kind: "compareRef", path: "tools/big.json", checkout, ref: "9b01e44", topAt: "3f9c1a2" });
});

test("a diff opened to review takes the focus at its first change, once", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.merge = { ...host.merge, ...twoFiles };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id, focusReview: checkout });
  const v = await mount(h(App.Provider, { value: app }, h(BranchDiff, { checkout })));
  t.after(() => v.unmount());
  await until(() => app.state.focusReview === undefined);
  assert.ok(window.document.activeElement?.closest(".diff-rows"), "the focus is in the diff");
});

test("a binary file, and a rename with nothing else changed, say so in place of lines", { timeout: 20000 }, async (t) => {
  assert.equal(noLinesText({ added: 3, removed: 1 }), undefined);
  assert.equal(noLinesText({ binary: true, added: 0, removed: 0, cut: true }), undefined, "a cut file says so itself");
  assert.equal(noLinesText({ from: "old.ts", added: 2, removed: 0 }), undefined, "a rename with edits shows them");
  const { root } = await shown(t, {
    diff: "",
    diffFiles: [
      { path: "logo.png", rel: "logo.png", added: 0, removed: 0, binary: true },
      { path: "src/new.ts", from: "src/old.ts", rel: "src/new.ts", added: 0, removed: 0 },
    ],
  });
  await until(() => root.querySelectorAll(".review-cut").length === 2);
  assert.deepEqual([...root.querySelectorAll(".review-cut")].map((e) => e.textContent), ["A binary file, whose contents are not shown.", "Renamed, with no other changes."]);
  assert.match(root.textContent!, /src\/old\.ts → src\/new\.ts/);
});
