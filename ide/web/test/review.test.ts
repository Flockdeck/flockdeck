import { changedLines } from "../src/changes/diff.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import type { CheckRun, Session } from "../../proto/ts/proto.ts";
import { branchFiles, branchLine, checkCounts, fileStatText, mergeChecksText, status, stoppedWorking, vcsTouches } from "../src/review/model.ts";
import { deskController } from "./deskapp.ts";

const run = (patch: Partial<CheckRun> = {}): CheckRun => ({ projectId: "p", commit: "c", name: "a", command: "x", exit: 0, startedAt: "", logFile: "a", ...patch });

test("what became of a check", () => {
  assert.equal(status(undefined), "not run");
  assert.equal(status(run({ running: true })), "running");
  assert.equal(status(run()), "passed");
  assert.equal(status(run({ exit: -1 })), "failed");
});

test("a branch diff reads file by file with new line numbers", () => {
  const files = branchFiles("diff --git a/x.ts b/x.ts\n--- a/x.ts\n+++ b/x.ts\n@@ -2,2 +2,2 @@\n a\n-b\n+c\n@@ -9 +9 @@\n+d\ndiff --git a/y b/y\n@@ -1 +1 @@\n-z\n");
  assert.deepEqual(files.map((f) => f.path), ["x.ts", "y"]);
  assert.deepEqual(files[0]!.lines.map((l) => l && `${l.line}${l.sign}${l.text}`), ["2 a", "3-b", "3+c", null, "9+d"]);
  assert.deepEqual(files[1]!.lines.map((l) => l && `${l.line}${l.sign}${l.text}`), ["1-z"]);
});

test("checks are counted by what became of them", () => {
  const s = { present: true, allowed: true, commit: "c", dirty: false, checks: [{ name: "a", command: "x" }, { name: "b", command: "y" }], runs: [run(), run({ name: "b", running: true })] };
  assert.equal(checkCounts(s), "1 passed, 1 running");
});

test("a merge says how its checks went, naming those that failed, and when they ran on another commit than the head", () => {
  const s = { present: true, allowed: true, commit: "abc1234ffff", dirty: false, checks: [{ name: "a", command: "x" }, { name: "b", command: "y" }, { name: "c", command: "z" }], runs: [run({ commit: "abc1234ffff" }), run({ name: "b", exit: 1, commit: "abc1234ffff" })] };
  assert.equal(mergeChecksText(s, "abc1234ffff"), "1 passed, 1 failed (b), 1 not run");
  assert.equal(mergeChecksText(s, "def5678ffff"), "1 passed, 1 failed (b), 1 not run; checks ran on abc1234f, not the head");
  const two = { ...s, runs: [...s.runs, run({ name: "c", exit: 2, commit: "abc1234ffff" })] };
  assert.equal(mergeChecksText(two, "abc1234ffff"), "1 passed, 2 failed (b and c)");
  assert.equal(mergeChecksText({ ...s, checks: [] }, "def5678ffff"), "No checks for this project");
});

test("the lines a diff added are the ones marked", () => {
  assert.deepEqual(changedLines("@@ -1,3 +1,4 @@\n a\n-b\n+B\n+c\n d\n"), [2, 3]);
});

test("a branch diff names files git quoted", () => {
  // git quotes a path with non-ASCII bytes (core.quotePath) as octal escapes.
  const diff = 'diff --git "a/caf\\303\\251.txt" "b/caf\\303\\251.txt"\n@@ -1 +1 @@\n-a\n+b\ndiff --git "a/t\\tab" "b/t\\tab"\n@@ -1 +1 @@\n+c\n';
  assert.deepEqual(branchFiles(diff).map((f) => f.path), ["café.txt", "t\tab"]);
});

test("a review reads again for its own checkout and the branch it merges into", () => {
  const root = "C:\\work\\orchard";
  const tree = { projectId: "p", checkout: "C:\\work\\orchard-wt\\moves" };
  const own = { projectId: "p", checkout: "" };
  assert.equal(vcsTouches({ projectId: "p", checkout: "C:/work/orchard-wt/moves/" }, tree, root), true);
  assert.equal(vcsTouches({ projectId: "p", checkout: "C:\\work\\orchard-wt\\other" }, tree, root), false);
  // A merge into the project's branch changes what every worktree would merge.
  assert.equal(vcsTouches({ projectId: "p" }, tree, root), true);
  assert.equal(vcsTouches({ projectId: "q" }, tree, root), false);
  assert.equal(vcsTouches({ projectId: "p", checkout: root }, own, root), true);

  const session = (id: string, checkout: string, state: Session["state"]) => ({ id, projectId: "p", checkout, state }) as Session;
  const wt = "C:\\work\\orchard-wt\\moves";
  const stopped = stoppedWorking([session("a", wt, "working"), session("b", wt, "idle")], tree, () => root);
  // A turn that ends in the checkout reads again, once.
  assert.equal(stopped(session("a", wt, "idle")), true);
  assert.equal(stopped(session("a", wt, "idle")), false);
  // Changes while idle or waiting do not.
  assert.equal(stopped(session("b", wt, "waiting")), false);
  assert.equal(stopped(session("b", wt, "waiting")), false);
  assert.equal(stopped(session("b", wt, "working")), false);
  assert.equal(stopped(session("b", wt, "waiting")), true);
  // Starting counts as working; a new session first seen idle does not.
  assert.equal(stopped(session("c", wt, "starting")), false);
  assert.equal(stopped(session("c", wt, "exited")), true);
  assert.equal(stopped(session("d", wt, "idle")), false);
  // Another checkout's session does not.
  assert.equal(stopped(session("e", root, "working")), false);
  assert.equal(stopped(session("e", root, "idle")), false);
  const inRoot = stoppedWorking([session("f", root, "working")], { projectId: "p", checkout: "" }, () => root);
  assert.equal(inRoot(session("f", root, "idle")), true);
});

test("a file marked viewed stays viewed until its diff changes, on this device", async () => {
  const { memoryStorage } = await import("../src/app/storage.ts");
  const { changedSinceViewed, isViewed, readViewed, setViewed, viewedText } = await import("../src/review/viewed.ts");
  const storage = memoryStorage();
  const file = (path: string, blobs: string, text: string) => `diff --git a/${path} b/${path}\nindex ${blobs} 100644\n@@ -1 +1 @@\n-a\n+${text}\n`;
  const [x, y] = branchFiles(file("x", "aaaa..bbbb", "b") + file("y", "cccc..dddd", "d"));
  assert.equal(x!.blobs, "aaaa..bbbb");
  let marks = setViewed(storage, "k", readViewed(storage, "k"), x!, true).marks;
  assert.ok(isViewed(readViewed(storage, "k"), x!), "the mark was not kept");
  assert.ok(!isViewed(marks, y!));
  // Marked by its blobs, not its text: the same lines with other blobs are a change.
  const [again] = branchFiles(file("x", "aaaa..eeee", "b"));
  assert.ok(!isViewed(marks, again!), "a file changed since it was viewed still counts as viewed");
  assert.ok(changedSinceViewed(marks, again!) && !changedSinceViewed(marks, x!) && !changedSinceViewed(marks, y!));
  assert.equal(viewedText(marks, [again!, y!]), "0 of 2 files viewed, 1 changed since it was");
  assert.equal(viewedText(marks, [x!, y!]), "1 of 2 files viewed");
  marks = setViewed(storage, "k", marks, x!, false).marks;
  // A full storage keeps the mark for the page, and says it was not saved.
  const full = { ...storage, setItem: () => { throw new DOMException("full", "QuotaExceededError"); } };
  const held = setViewed(full, "k", marks, x!, true);
  assert.equal(held.saved, false);
  assert.ok(isViewed(held.marks, x!));
  assert.ok(!isViewed(marks, x!));
  storage.setItem("k", "{damaged");
  assert.equal(readViewed(storage, "k").size, 0);
});

test("the branch diff folds a viewed file, counts the files viewed, and marks one changed since", async (t) => {
  const { button, mount, settled, until } = await import("./dom.ts");
  const { h } = await import("preact");
  const { App } = await import("../src/app/ctx.ts");
  const { createClient } = await import("../src/net/client.ts");
  const { FakeHost } = await import("../src/net/fake.ts");
  const { memoryStorage } = await import("../src/app/storage.ts");
  const { BranchDiff } = await import("../src/review/Review.tsx");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  const diff = (xBlobs: string) => `diff --git a/x b/x\nindex ${xBlobs} 100644\n@@ -1 +1 @@\n-a\n+b\ndiff --git a/y b/y\nindex cccc..dddd 100644\n@@ -1 +1 @@\n-c\n+d\n`;
  host.merge = { ...host.merge, diff: diff("aaaa..bbbb") };
  const storage = memoryStorage();
  const app = deskController(createClient(host.connect), storage);
  await settled();
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(BranchDiff, { checkout: "/work/orchard-wt/side" })));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await until(() => view.root.textContent!.includes("0 of 2 files viewed"));
  // The count is read out when a file is marked, not as the diff changes.
  assert.equal(view.root.querySelector(".review-viewed")!.getAttribute("role"), null);
  const said = view.root.querySelector('.diff > [role="status"]')!;
  assert.equal(said.textContent, "");
  const box = view.root.querySelector<HTMLInputElement>(".diff-file-head input")!;
  await settled(() => box.click());
  assert.match(view.root.textContent!, /1 of 2 files viewed/);
  assert.equal(said.textContent, "1 of 2 files viewed");
  const sections = [...view.root.querySelectorAll("section")];
  assert.equal(sections[0]!.querySelectorAll(".branch-line").length, 0, "a viewed file's lines are shown");
  assert.equal(sections[1]!.querySelectorAll(".branch-line").length, 2);
  assert.ok(storage.getItem(`flockdeck.viewed.${p.id}:/work/orchard-wt/side`), "the mark is not kept on the device");
  assert.ok(view.root.querySelector(".review-changed") === null);
  // The agent changes x again: its mark no longer counts, and it says why.
  host.merge = { ...host.merge, diff: diff("aaaa..eeee"), commit: "4a0d2b3" };
  host.emit("vcs.changed", { projectId: p.id, checkout: "/work/orchard-wt/side" });
  await until(() => view.root.textContent!.includes("0 of 2 files viewed, 1 changed since it was"));
  assert.equal(view.root.querySelectorAll(".review-changed").length, 1);
  assert.equal(view.root.querySelector("section .review-changed")?.textContent, "Changed since viewed");
  // Next changed takes the person to it, at its Viewed box, to mark it again once read.
  await settled(() => button(view.root, "Next changed").click());
  await until(() => document.activeElement === view.root.querySelector('section[data-file="0"] .diff-file-head input'));
  await settled(() => (document.activeElement as HTMLInputElement).click());
  await until(() => view.root.textContent!.includes("1 of 2 files viewed") && !view.root.textContent!.includes("Next changed"));
});

test("a branch diff's hunks are read with their bodies as git writes them", async () => {
  const { hunksOf, hunkBody } = await import("../src/review/undo.ts");
  const [f] = branchFiles("diff --git a/x b/x\n@@ -1,3 +1,3 @@\n 1\n-2\n+two\n 3\n@@ -14,3 +14,3 @@\n 14\n-15\n+fifteen\n 16\n");
  const hunks = hunksOf(f!);
  assert.deepEqual(hunks.map((h) => h.index), [0, 1]);
  assert.equal(hunkBody(hunks[1]!), " 14\n-15\n+fifteen\n 16");
});

const undoDiff = "diff --git a/n.txt b/n.txt\n@@ -1,3 +1,3 @@\n 1\n-2\n+two\n 3\n@@ -14,3 +14,3 @@\n 14\n-15\n+fifteen\n 16\n";

test("undoing a hunk of the branch asks first, then names the hunk as it was shown", async (t) => {
  const { mount, settled, until } = await import("./dom.ts");
  const { h } = await import("preact");
  const { App } = await import("../src/app/ctx.ts");
  const { createClient } = await import("../src/net/client.ts");
  const { FakeHost } = await import("../src/net/fake.ts");
  const { memoryStorage } = await import("../src/app/storage.ts");
  const { BranchDiff } = await import("../src/review/Review.tsx");
  const { Dialogs } = await import("../src/app/Overlays.tsx");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.merge = { ...host.merge, diff: undoDiff };
  const app = deskController(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, [h(BranchDiff, { checkout: "/work/orchard-wt/side" }), h(Dialogs, {})]));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await until(() => view.root.querySelectorAll(".branch-hunk-bar button").length === 2);
  await settled(() => view.root.querySelectorAll<HTMLButtonElement>(".branch-hunk-bar button")[1]!.click());
  const dialog = () => view.root.querySelector("[role=dialog]")!;
  assert.match(dialog().textContent!, /Puts lines 14 to 16 of n\.txt back as main has them/);
  assert.equal(host.calls.some((c) => c.method === "vcs.undoHunk"), false, "undone before it was confirmed");
  await settled(() => [...dialog().querySelectorAll("button")].find((b) => b.textContent === "Undo change")!.click());
  await until(() => host.calls.some((c) => c.method === "vcs.undoHunk"));
  const call = host.calls.find((c) => c.method === "vcs.undoHunk")!.params;
  assert.deepEqual(
    [call.checkout, call.path, call.hunk, call.lines, call.into, call.commit],
    ["/work/orchard-wt/side", "n.txt", 1, " 14\n-15\n+fifteen\n 16", host.merge.intoCommit, host.merge.commit],
  );
});

test("undoing a hunk while a session runs in the worktree asks a second time", async (t) => {
  const { mount, settled, until } = await import("./dom.ts");
  const { h } = await import("preact");
  const { App } = await import("../src/app/ctx.ts");
  const { createClient } = await import("../src/net/client.ts");
  const { FakeHost } = await import("../src/net/fake.ts");
  const { memoryStorage } = await import("../src/app/storage.ts");
  const { BranchDiff } = await import("../src/review/Review.tsx");
  const { Dialogs } = await import("../src/app/Overlays.tsx");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.merge = { ...host.merge, diff: undoDiff };
  const app = deskController(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, [h(BranchDiff, { checkout: "/work/orchard-wt/side" }), h(Dialogs, {})]));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await until(() => view.root.querySelectorAll(".branch-hunk-bar button").length === 2);
  await settled(() => view.root.querySelector<HTMLButtonElement>(".branch-hunk-bar button")!.click());
  const dialog = () => view.root.querySelector("[role=dialog]")!;
  const press = (label: string) => [...dialog().querySelectorAll("button")].find((b) => b.textContent === label)!.click();
  // Started while the first dialog is up: it still counts.
  const agent = host.addSession(p.id, "Agent", { state: "working", checkout: "/work/orchard-wt/side" });
  app.store.set((st) => ({ sessions: [...(st.sessions ?? []), agent] }));
  await settled(() => press("Undo change"));
  await until(() => /while Agent is running/.test(dialog()?.textContent ?? ""));
  assert.equal(host.calls.some((c) => c.method === "vcs.undoHunk"), false, "undone without the second confirmation");
  await settled(() => press("Undo anyway"));
  await until(() => host.calls.some((c) => c.method === "vcs.undoHunk"));
});

test("a branch summary says what the branch holds that the project folder does not", () => {
  const s = { branch: "side‮", commit: "c", into: "main", intoCommit: "m", total: 3, commits: [], files: [] };
  assert.equal(branchLine(s), "3 commits on side\\u{202e} that main does not have");
  assert.equal(branchLine({ ...s, branch: "", total: 1 }), "1 commit on a detached HEAD that main does not have");
  assert.equal(branchLine({ ...s, total: 0 }), "side\\u{202e} has no commits that main does not have");
  assert.equal(branchLine({ ...s, branch: "main", total: 0 }), "This session works in the project folder, on main, so it has no branch of its own");
  assert.equal(fileStatText({ path: "a", added: 3, removed: 1 }), "+3 −1");
  assert.equal(fileStatText({ path: "a", added: 0, removed: 0, binary: true }), "binary");
});

test("a cut file shows its counts and opens in Compare, and the agent's uncommitted work is shown without undo or comments", async (t) => {
  const { mount, settled, until } = await import("./dom.ts");
  const { h } = await import("preact");
  const { App } = await import("../src/app/ctx.ts");
  const { createClient } = await import("../src/net/client.ts");
  const { FakeHost } = await import("../src/net/fake.ts");
  const { memoryStorage } = await import("../src/app/storage.ts");
  const { BranchDiff } = await import("../src/review/Review.tsx");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.merge = {
    ...host.merge,
    diff: "diff --git a/n.txt b/n.txt\n@@ -1 +1 @@\n-1\n+one\n",
    diffFiles: [
      { path: "n.txt", rel: "n.txt", added: 1, removed: 1 },
      { path: "big.txt", rel: "big.txt", added: 20000, removed: 0, cut: true },
    ],
    uncommitted: "diff --git a/w.txt b/w.txt\n@@ -1 +1 @@\n-old\n+in progress\n",
  };
  const app = deskController(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(BranchDiff, { checkout: "/work/orchard-wt/side" })));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await until(() => view.root.textContent!.includes("Not committed yet"));
  const sections = [...view.root.querySelectorAll("section")];
  assert.equal(sections.length, 3);
  assert.match(sections[1]!.textContent!, /big\.txt\+20000 −0Too large to show here\./);
  assert.equal(sections[0]!.querySelectorAll(".branch-hunk-bar").length, 1, "a committed hunk can be undone");
  const work = sections[2]!;
  assert.match(work.textContent!, /in progress/);
  assert.equal(work.querySelectorAll(".branch-hunk-bar, .is-commentable, input[type=checkbox]").length, 0, "uncommitted work offers undo, comments or a viewed mark");

  await settled(() => [...sections[1]!.querySelectorAll("button")].find((b) => b.textContent === "Open it in Compare")!.click());
  const tabs = app.state.layout.groups.flatMap((g) => g.tabs);
  assert.ok(tabs.some((x) => x.kind === "compareRef" && x.path === "big.txt" && x.ref === host.merge.intoCommit && x.checkout === "/work/orchard-wt/side"));
});

test("when the agent's uncommitted work cannot be read safely, the branch diff says so where it would be", async (t) => {
  const { mount, until, settled } = await import("./dom.ts");
  const { h } = await import("preact");
  const { App } = await import("../src/app/ctx.ts");
  const { createClient } = await import("../src/net/client.ts");
  const { FakeHost } = await import("../src/net/fake.ts");
  const { memoryStorage } = await import("../src/app/storage.ts");
  const { BranchDiff } = await import("../src/review/Review.tsx");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.merge = { ...host.merge, diff: "diff --git a/n.txt b/n.txt\n@@ -1 +1 @@\n-1\n+one\n", uncommittedHidden: "Work not committed yet is not shown: its config runs programs: filter.x.clean." };
  const app = deskController(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(BranchDiff, { checkout: "/work/orchard-wt/side" })));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await until(() => view.root.textContent!.includes("Not committed yet"));
  assert.match(view.root.textContent!, /Work not committed yet is not shown: its config runs programs: filter\.x\.clean\./);
  assert.match(view.root.textContent!, /\+one/);
});
