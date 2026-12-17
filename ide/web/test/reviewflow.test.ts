// Reviewing and merging a helper's branch on the desk: generated files folded
// away, a long diff painted only where it is seen, the keyboard from change to
// change, whitespace hidden, the merge card's conflicts, discarding a
// session's work, and merging a worktree set at once.
import { button, mount, settled, until, window, isOff } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { MergeState } from "../../proto/ts/proto.ts";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { BranchDiff, MergeTab, ignoreSpaceKey, selfMergeText } from "../src/review/Review.tsx";
import { pairFiles, branchFiles, noLinesText, askTarget, resolvePrompt } from "../src/review/model.ts";
import { diffMove, stepFrom } from "../src/review/keys.ts";
import { MergeCard, blockedInFolder } from "../src/review/merge/MergeCard.tsx";
import { Dialogs } from "../src/app/Overlays.tsx";
import { ruleOf } from "./webfiles.ts";
import { setOthers, setText, discardText, setMembers } from "../src/trees/model.ts";
import { setBlocked, setMergedText, toMergeInSet } from "../src/review/merge/MergeSet.tsx";
import { BranchSummaryView } from "../src/review/BranchSummary.tsx";
import { worksIn } from "../src/trees/running.ts";
import { treeActions } from "../src/trees/actions.ts";
import { ownerOnly } from "../src/devices/model.ts";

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
  // Each move says where it landed, and at either end that there is no more.
  const { Announcer } = await import("../src/app/announce.tsx");
  const announcer = await mount(h(Announcer, {}));
  t.after(() => announcer.unmount());
  const said = (text: string) => until(() => announcer.root.textContent === text);
  numbers[0]!.focus();
  await press("F7", { ctrlKey: true });
  assert.ok(focused() === numbers[3], "next change, in the same file");
  await said("Change 2 of 3, in a.go.");
  await press("F7", { ctrlKey: true });
  assert.ok(focused() === numbers[5], "next change, in the next file shown");
  await said("Change 3 of 3, in b.go.");
  await press("F7", { ctrlKey: true });
  await said("This is the last change.");
  await press("F7", { ctrlKey: true, shiftKey: true });
  assert.ok(focused() === numbers[3]);
  await press("ArrowDown");
  assert.ok(focused() === numbers[4], "down a line");
  await press("ArrowUp");
  await press("ArrowUp");
  assert.ok(focused() === numbers[2]);
  await press("ArrowDown", { altKey: true });
  assert.match(focused().textContent!, /^package-lock\.json/, "next file, a generated one too");
  await press("ArrowDown", { altKey: true });
  assert.match(focused().textContent!, /^b\.go/);
  await said("File 3 of 3: b.go.");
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
  // Before it starts, it says where conflicts are resolved and how it goes on.
  assert.match(v.root.querySelector('[role="dialog"]')!.textContent!, /the rebase stops in the worktree: resolve them in its Changes, then continue the rebase there\./);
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

async function project(t: { after(f: () => unknown): void }, role?: "watch") {
  const host = new FakeHost();
  if (role) host.role = role;
  const p = host.addProject("orchard", "/o", { "a.txt": "a\n" });
  host.branches = ["main", "done", "open", "dirty"];
  host.worktrees = [
    { path: "/o", branch: "main", main: true },
    { path: "/w/done", branch: "done", merged: true },
    { path: "/w/open", branch: "open", ahead: 2, kept: "not merged", made: true },
    { path: "/w/dirty", branch: "dirty", merged: true, dirty: 3, kept: "uncommitted work", made: true },
    { path: "/w/release", branch: "release/1.x", ahead: 4, kept: "not merged" },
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
    "Deletes the folder /w/open and its branch open, with 2 commits not merged into main and 1 file not committed. The work is deleted, not merged. The audit log names a commit that holds it for 30 days. fix login is ended first.",
  );
  assert.equal(discardText({ path: "/w/x", branch: "", dirty: 2 }, "main", [], "Its 4 ignored files go too."), "Deletes the folder /w/x, with 2 files not committed. The work is deleted, not merged. The audit log names a commit that holds it for 30 days. Its 4 ignored files go too.");
});

test("a worktree with work to keep it offers Discard work, and one done with offers Remove", { timeout: 20000 }, async (t) => {
  const { host, app, p } = await project(t);
  const act = treeActions(app, { projectId: p.id, list: app.forecast.store.get().list!, branches: host.branches, sessions: [], fail: () => {} });
  const label = (path: string) => act.removal(act.list.worktrees.find((w) => w.path === path)!).label;
  assert.equal(label("/w/done"), "Remove...");
  assert.equal(label("/w/open"), "Discard work...");
  assert.equal(label("/w/dirty"), "Discard work...");
  assert.equal(label("/w/release"), "Remove...", "a worktree made by hand keeps its branch");
});

test("a session counts as running in a folder as the host counts it: under it, or in a set that holds it", () => {
  assert.ok(worksIn({ checkout: "/w/open" }, "/w/open"));
  assert.ok(worksIn({ checkout: "C:\\w\\Open\\sub" }, "c:/w/open/"), "a subfolder, spelled another way");
  assert.ok(worksIn({ checkout: "/s/login", worktrees: ["/s/login/api", "/s/login/web"] }, "/s/login/api"), "a set's session in each member");
  assert.ok(!worksIn({ checkout: "/s/login" }, "/s/login/api"), "a folder above, not a set");
  assert.ok(!worksIn({ checkout: "/w/open-2" }, "/w/open"));
  assert.ok(!worksIn({ checkout: "" }, "/w/open"));
  assert.ok(worksIn({ checkout: "" }, ""));
});

test("discarding a worktree set's member ends the set's session, and asking finds it", { timeout: 20000 }, async (t) => {
  const { host, app, p } = await project(t);
  host.worktrees.push({ path: "/s/login/api", branch: "login", ahead: 1, kept: "not merged", made: true });
  const s = host.addSession(p.id, "login", { checkout: "/s/login", worktrees: ["/s/login/api", "/s/login/web"], state: "waiting" });
  await app.loadSessions();
  assert.equal(askTarget(app.state.sessions!, p.id, "/s/login/api")?.id, s.id);
  const act = treeActions(app, { projectId: p.id, list: { worktrees: host.worktrees, overlaps: [], order: [] }, branches: host.branches, sessions: app.state.sessions!, fail: (m) => assert.fail(m) });
  await act.discard(host.worktrees.find((w) => w.path === "/s/login/api")!);
  const dialog = app.state.dialog;
  assert.ok(dialog?.kind === "confirm");
  assert.match(dialog.text, /login is ended first\./);
  await dialog.run();
  assert.ok(host.calls.some((c) => c.method === "sessions.end" && (c.params as { id: string }).id === s.id));
  assert.deepEqual(removed(host), [{ projectId: p.id, path: "/s/login/api", discard: true }]);
});

test("a discard the host would now refuse ends no session", { timeout: 20000 }, async (t) => {
  const { host, app, p } = await project(t);
  host.addSession(p.id, "fix login", { checkout: "/w/open", state: "working" });
  await app.loadSessions();
  const act = treeActions(app, { projectId: p.id, list: app.forecast.store.get().list!, branches: host.branches, sessions: app.state.sessions!, fail: () => {} });
  await act.discard(act.list.worktrees.find((w) => w.path === "/w/open")!);
  const dialog = app.state.dialog;
  assert.ok(dialog?.kind === "confirm");
  // Locked while the dialog was open.
  host.worktrees = host.worktrees.map((w) => (w.path === "/w/open" ? { ...w, kept: "locked" } : w));
  await assert.rejects(dialog.run(), /open is kept: locked\./);
  assert.equal(host.calls.some((c) => c.method === "sessions.end"), false);
  assert.equal(removed(host).length, 0);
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
  assert.match(dialog, /its branch open, with 2 commits not merged into main\. The work is deleted, not merged\. The audit log names a commit that holds it for 30 days\. fix login is ended first\./);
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
  await until(() => /Merge \S+ into main/.test(view.root.textContent!));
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
  const many = Array.from({ length: 12 }, (_, i) => `f${i}.ts`);
  assert.match(resolvePrompt("main", many), /f9\.ts and 2 more\. Rebase/);
  assert.doesNotMatch(resolvePrompt("main", ["a\nb.ts"]), /\n/, "a line break would send it early");

  // With no conflict predicted, it is not offered.
  host.merge = { ...host.merge, conflicts: [] };
  const clean = await mount(h(App.Provider, { value: app }, h(MergeCard, { checkout: "/w/done" })));
  t.after(() => clean.unmount());
  await until(() => /Merge \S+ into main/.test(clean.root.textContent!));
  assert.equal(has(clean.root, "Ask fix login to resolve them"), false);
});

test("after a merge that conflicts, the card lists each conflicting file with Open", { timeout: 20000 }, async (t) => {
  const { host, app } = await project(t);
  host.merge = { ...host.merge, branch: "done" };
  host.stopOn = ["a.txt", "src/b.ts"];
  const view = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout: "/w/done" }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => /Merge \S+ into main/.test(view.root.textContent!));
  await settled(() => button(view.root, "Merge...").click());
  await settled(() => button(view.root, "Merge").click());
  await until(() => !!view.root.querySelector(".merge-conflicts"));
  const rows = [...view.root.querySelectorAll(".merge-conflicts li")].map((li) => li.textContent);
  assert.deepEqual(rows, ["a.txtOpen", "src/b.tsOpen"]);
  app.store.set({ layout: { ...app.state.layout } });
  await settled(() => view.root.querySelector<HTMLButtonElement>('.merge-conflicts button[aria-label="Open src/b.ts"]')!.click());
  assert.ok(JSON.stringify(app.state.layout).includes('"path":"src/b.ts"'), "the conflict opens");

  // Each file resolved leaves the list; with none left, the card commits the merge.
  const resolve = async (path: string) => {
    await app.transport.call("vcs.resolve", { projectId: app.state.projectId!, checkout: "", path });
    await settled(() => app.refreshStatus());
  };
  await resolve("a.txt");
  await until(() => [...view.root.querySelectorAll(".merge-conflicts li")].length === 1);
  assert.deepEqual([...view.root.querySelectorAll(".merge-conflicts li")].map((li) => li.textContent), ["src/b.tsOpen"]);
  assert.equal(has(view.root, "Commit merge"), false, "not while a file is in conflict");
  await resolve("src/b.ts");
  await until(() => view.root.textContent!.includes("No conflicts are left: commit the merge to finish it."));
  assert.ok(view.root.querySelector(".merge-conflicts") === null);
  await settled(() => button(view.root, "Commit merge").click());
  await until(() => view.root.textContent!.includes("The merge is committed."));
  assert.equal(host.merging, undefined);
  assert.equal(has(view.root, "Abort merge..."), false);
});

test("a merge left in conflict offers its way out, and once aborted the session that can redo it, on the card itself", { timeout: 20000 }, async (t) => {
  const { host, app, p } = await project(t);
  host.merge = { ...host.merge, branch: "done" };
  host.stopOn = ["a.txt", "src/b.ts"];
  host.addSession(p.id, "fix login", { checkout: "/w/done", state: "idle" });
  await app.loadSessions();
  const view = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout: "/w/done" }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => /Merge \S+ into main/.test(view.root.textContent!));
  await settled(() => button(view.root, "Merge...").click());
  await settled(() => button(view.root, "Merge").click());
  await until(() => !!view.root.querySelector(".merge-conflicts"));
  // Its worktree is no place to resolve a merge stopped in the project folder.
  assert.equal(has(view.root, "Ask fix login to resolve them"), false);
  assert.ok(isOff(button(view.root, "Merge...")), "a second merge is refused, as the host refuses it");
  await settled(() => button(view.root, "Abort merge...").click());
  await settled(() => button(view.root, "Abort merge").click());
  await until(() => host.calls.some((c) => c.method === "vcs.abort"));
  assert.deepEqual(host.calls.find((c) => c.method === "vcs.abort")!.params, { projectId: p.id, checkout: "" });
  await until(() => view.root.textContent!.includes("The merge was aborted."));
  assert.ok(view.root.querySelector(".merge-conflicts") === null, "nothing is left in conflict");
  await settled(() => button(view.root, "Ask fix login to resolve them").click());
  await until(() => host.calls.some((c) => c.method === "sessions.queue"));
  assert.match((host.calls.find((c) => c.method === "sessions.queue")!.params as { text: string }).text, /conflict in a\.txt, src\/b\.ts\./);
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
  assert.equal(setMergedText([], { name: "api", why: "1 check failed" }, ["web", "docs"]), "Stopped at api: 1 check failed. web and docs were not merged.");
  assert.equal(setMergedText([], { name: "api", why: "1 check failed" }), "Stopped at api: 1 check failed. Nothing was merged.");
  assert.match(setBlocked([{ ...web, merge: state({ blocked: "1 check failed." }) }])!, /^web cannot be merged: 1 check failed\. Merge/, "one full stop");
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
  await until(() => has(view.root, "Merge all..."));
  await settled(() => button(view.root, "Merge all...").click());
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
  await until(() => has(again.root, "Merge all..."));
  await settled(() => button(again.root, "Merge all...").click());
  await until(() => again.root.textContent!.includes("web: Will conflict with main in web/app.ts. Merge it on its own card"));
  assert.equal(host.calls.filter((c) => c.method === "vcs.merge").length, 2);
  again.unmount();

  // One that conflicts all the same stops it: its files are listed with Open, the first opens, and those after are named.
  host.merges[set.web] = { ...host.merges[set.web]!, conflicts: [] };
  host.stopOn = ["api/app.ts"];
  const third = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout: set.api }), h(Dialogs, {})]));
  t.after(() => third.unmount());
  await until(() => has(third.root, "Merge all..."));
  await settled(() => button(third.root, "Merge all...").click());
  await until(() => !!third.root.querySelector(".dialog"));
  await settled(() => button(third.root, "Merge all").click());
  await until(() => third.root.textContent!.includes("Stopped at api: the merge has 1 conflicting file, left in its project folder to resolve. web was not merged."));
  assert.deepEqual([...third.root.querySelectorAll(".merge-conflicts li")].map((li) => li.textContent), ["api/app.tsOpen"]);
  assert.ok(JSON.stringify(app.state.layout).includes('"path":"api/app.ts"'), "the conflict opens");
  assert.equal(app.state.checkout, "");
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

test("each hunk of a review diff offers its own Undo, named by its lines", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.merge = { ...host.merge, diff: "diff --git a/x b/x\nindex aaaa..bbbb 100644\n@@ -1 +1 @@\n-a\n+b\n@@ -10 +10 @@\n-c\n+d\n@@ -20,0 +21 @@\n+e\n" };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(BranchDiff, { checkout: "/work/orchard-wt/side" })));
  t.after(() => view.unmount());
  const undos = () => [...view.root.querySelectorAll("button")].filter((b) => b.textContent === "Undo this change...").map((b) => b.getAttribute("aria-label"));
  await until(() => undos().length === 3);
  assert.deepEqual(undos(), ["Undo this change to x, line 1...", "Undo this change to x, line 10...", "Undo this change to x, line 21..."]);
});

test("a merge the project folder blocks leads to its changes, and one blocked by its own branch does not", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.merge = { ...host.merge, blocked: "main has uncommitted changes." };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id });
  app.setCheckout(checkout);
  const v = await mount(h(App.Provider, { value: app }, h(MergeCard, { checkout })));
  t.after(() => v.unmount());
  await until(() => /Blocked: main has uncommitted changes/.test(v.root.textContent!));
  await settled(() => button(v.root, "Show changes in main").click());
  assert.equal(app.state.checkout, "", "the project folder's changes");
  assert.ok(app.paneShown("changes"));
  for (const own of [{ commits: 0, blocked: "There is nothing to merge." }, { branch: "main", blocked: "This is the project's own checkout." }, { branch: "", blocked: "A detached HEAD cannot be merged." }])
    assert.equal(blockedInFolder({ ...host.merge, ...own }), false, own.blocked);
  assert.ok(blockedInFolder({ ...host.merge, blocked: "A merge is already under way in main; commit it or abort it first." }));
});

test("a rebase of a worktree that stops on conflicts opens the worktree's Changes at the first one", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.worktrees.push({ path: checkout, branch: "side", behind: 2, ahead: 1 });
  host.merge = { ...host.merge, conflicts: ["a.txt"] };
  host.stopOn = ["a.txt"];
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id });
  const v = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout }), h(Dialogs, {})]));
  t.after(() => v.unmount());
  const rebase = () => [...v.root.querySelectorAll("button")].find((b) => b.textContent === "Rebase onto main...");
  await until(() => !!rebase());
  await settled(() => rebase()!.click());
  await settled(() => button(v.root.querySelector<HTMLElement>('[role="dialog"]')!, "Rebase").click());
  await until(() => app.state.checkout === checkout);
  assert.ok(app.paneShown("changes"));
  const conflicts = app.state.layout.groups.flatMap((g) => g.tabs).filter((x) => x.kind === "conflict");
  assert.deepEqual(conflicts.map((x) => [x.kind === "conflict" && x.path, x.kind === "conflict" && x.checkout]), [["a.txt", checkout]]);
});

test("Review and Merge of the branch work is merged into say where work to review comes from, with New session", { timeout: 20000 }, async (t) => {
  for (const view of ["diff", "merge"] as const) {
    const { app, root } = await shown(t, { branch: "main", into: "main" }, view);
    await until(() => root.textContent!.includes(selfMergeText("main")));
    await settled(() => button(root, "New session").click());
    assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "newSession")), `${view}: New session opens`);
  }
});
