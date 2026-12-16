// Staging, unstaging and reverting one hunk of a diff, or lines picked in it.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { DiffTab } from "../src/changes/DiffTab.tsx";
import { changedKeys, hunkActions, pickRange, pickedByHunk, sideBySide, sidesOf } from "../src/changes/diff.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import type { Change } from "../../proto/ts/proto.ts";
import { button, mount, settled, until } from "./dom.ts";

const change = (index: string, worktree: string, more: Partial<Change> = {}): Change => ({ path: "a.txt", index, worktree, conflict: false, ...more });

test("a change's diff has a side for what is not staged and one for what is", () => {
  assert.deepEqual(sidesOf(change(".", "M")), ["unstaged"]);
  assert.deepEqual(sidesOf(change("M", ".")), ["staged"]);
  assert.deepEqual(sidesOf(change("M", "M")), ["unstaged", "staged"]);
  assert.deepEqual(sidesOf(change("?", "?")), ["unstaged"]);
});

test("hunks are staged and reverted from what is not staged, and unstaged from what is", () => {
  assert.deepEqual(hunkActions(change(".", "M"), "unstaged"), ["stage", "revert"]);
  assert.deepEqual(hunkActions(change("M", "."), "staged"), ["unstage"]);
  assert.deepEqual(hunkActions(change("?", "?"), "unstaged"), [], "a new file is staged whole");
  assert.deepEqual(hunkActions(change("U", "U", { conflict: true }), "unstaged"), [], "a conflict is resolved, not staged");
  assert.deepEqual(hunkActions(change("R", ".", { from: "old.txt" }), "staged"), [], "a staged rename is unstaged whole");
});

async function diffTab(t: { after(f: () => unknown): void }, c: Change) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "x\n" });
  host.changes.set(p.id, [c]);
  host.diffs.set("a.txt", "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-a\n+b\n@@ -9 +9 @@\n-y\n+z\n");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  await app.refreshStatus();
  const view = await mount(h(App.Provider, { value: app }, h(DiffTab, { tab: { kind: "diff", path: "a.txt", checkout: "" } })));
  t.after(() => view.unmount());
  await settled();
  return { host, app, view };
}

test("Stage on the second hunk sends that hunk with the version of the diff shown", { timeout: 20000 }, async (t) => {
  const { host, view } = await diffTab(t, change("M", "M"));
  const asked = host.calls.filter((c) => c.method === "vcs.diff").at(-1)!.params;
  assert.equal(asked.unstaged, true, "what is not staged is shown first");
  const stage = [...view.root.querySelectorAll(".diff-hunk button")].filter((b) => b.textContent === "Stage");
  assert.equal(stage.length, 2);
  // Every hunk has a Stage button, so each names which hunk it is.
  assert.deepEqual(
    stage.map((b) => b.getAttribute("aria-label")),
    ["Stage hunk 1 of 2", "Stage hunk 2 of 2"],
  );
  await settled(() => (stage[1] as HTMLButtonElement).click());
  const sent = host.calls.find((c) => c.method === "vcs.hunk")!.params;
  assert.deepEqual([sent.action, sent.hunk, sent.version, sent.path], ["stage", 1, "v1", "a.txt"]);

  await settled(() => button(view.root, "Staged").click());
  assert.equal(host.calls.filter((c) => c.method === "vcs.diff").at(-1)!.params.staged, true);
  assert.deepEqual(
    [...view.root.querySelectorAll(".diff-hunk button")].map((b) => b.textContent),
    ["Unstage", "Unstage"],
  );
});

test("Revert on a hunk asks first", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await diffTab(t, change(".", "M"));
  assert.equal(view.root.textContent?.includes("Not staged"), false, "a side is offered when there is only one");
  await settled(() => button(view.root, "Revert...").click());
  assert.equal(host.calls.some((c) => c.method === "vcs.hunk"), false, "reverted without asking");
  const dialog = app.state.dialog;
  assert.ok(dialog && dialog.kind === "confirm" && dialog.danger);
  await settled(() => (dialog as { run: () => Promise<void> }).run());
  assert.equal(host.calls.find((c) => c.method === "vcs.hunk")?.params.action, "revert");
});

test("once a hunk is staged and its button is gone, the focus goes to the hunk now in its place, not the page", { timeout: 20000 }, async (t) => {
  const { host, view } = await diffTab(t, change(".", "M"));
  const last = [...view.root.querySelectorAll<HTMLButtonElement>(".diff-hunk button")].filter((b) => b.textContent === "Stage")[1]!;
  // Staged, the second hunk leaves the diff of what is not staged.
  host.diffs.set("a.txt", "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-a\n+b\n");
  last.focus();
  await settled(() => last.click());
  await settled();
  assert.ok(!last.isConnected, "the button acted on is still there");
  const now = document.activeElement as HTMLElement;
  assert.ok(now.getAttribute("aria-label") === "Stage hunk 1 of 1", now.outerHTML);
});

test("picked lines are told apart by hunk, as vcs.hunk names them", () => {
  const rows = sideBySide("@@ -1,2 +1,2 @@\n-a\n-b\n+A\n+B\n@@ -9 +9,2 @@\n c\n+d\n");
  assert.deepEqual(pickedByHunk(rows, new Set(["old:2", "new:1", "new:10", "new:9"])), [
    [
      { side: "new", line: 1 },
      { side: "old", line: 2 },
    ],
    [{ side: "new", line: 10 }],
  ]);
});

test("lines picked in a hunk are staged without the rest, and Revert asks with how many", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await diffTab(t, change(".", "M"));
  const pick = (label: string) => [...view.root.querySelectorAll<HTMLButtonElement>(".diff-pick")].find((b) => b.getAttribute("aria-label") === label)!;
  await settled(() => pick("Added line 9").click());
  assert.equal(pick("Added line 9").getAttribute("aria-pressed"), "true");
  // Picked, it keeps its sign: colour is not all that says it was added.
  assert.equal(pick("Added line 9").textContent, "+");
  const hunk2 = [...view.root.querySelectorAll(".diff-hunk")][1]!;
  assert.deepEqual(
    [...hunk2.querySelectorAll("button")].map((b) => [b.textContent, b.getAttribute("aria-label")]),
    [
      ["Stage 1 line", "Stage 1 picked line of hunk 2 of 2"],
      ["Revert 1 line...", "Revert 1 picked line of hunk 2 of 2"],
    ],
  );
  // The first hunk, with nothing picked, still acts on all of it.
  assert.equal(view.root.querySelector(".diff-hunk button")!.textContent, "Stage");
  await settled(() => (hunk2.querySelectorAll("button")[1] as HTMLButtonElement).click());
  const dialog = app.state.dialog;
  assert.ok(dialog?.kind === "confirm" && dialog.title === "Revert 1 picked line?");
  await settled(() => pick("Added line 9").click());
  await settled(() => pick("Removed line 9").click());
  await settled(() => (hunk2.querySelector("button") as HTMLButtonElement).click());
  const sent = host.calls.find((c) => c.method === "vcs.hunk")!.params;
  assert.deepEqual([sent.action, sent.hunk, sent.lines], ["stage", 1, [{ side: "old", line: 9 }]]);
});

test("a staged diff picks lines to unstage, and a Watch device is offered none", { timeout: 20000 }, async (t) => {
  const { view } = await diffTab(t, change("M", "."));
  assert.ok(view.root.querySelectorAll(".diff-pick").length > 0, "a staged diff picks lines to unstage");
  const watch = new FakeHost();
  watch.role = "watch";
  const p = watch.addProject("orchard", "/work/orchard", { "a.txt": "x\n" });
  watch.changes.set(p.id, [change(".", "M")]);
  watch.diffs.set("a.txt", "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-a\n+b\n");
  const app = deskController(createClient(watch.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  await app.refreshStatus();
  const shown = await mount(h(App.Provider, { value: app }, h(DiffTab, { tab: { kind: "diff", path: "a.txt", checkout: "" } })));
  t.after(() => shown.unmount());
  await settled();
  assert.ok(shown.root.querySelector(".diff-row"), "the diff is shown");
  assert.equal(shown.root.querySelectorAll(".diff-pick").length, 0);
});

test("in one file's diff, Ctrl+F7 goes from change to change and Alt+Down to the next changed file in the same tab", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await diffTab(t, change(".", "M"));
  host.changes.set(app.state.projectId!, [change(".", "M"), change(".", "M", { path: "b.txt" })]);
  await app.refreshStatus();
  app.open({ kind: "diff", path: "a.txt", checkout: "" });
  const press = (init: KeyboardEventInit) =>
    settled(() => (document.activeElement && view.root.contains(document.activeElement) ? document.activeElement : view.root.querySelector(".diff")!).dispatchEvent(new KeyboardEvent("keydown", { bubbles: true, cancelable: true, ...init })));
  const hunks = [...view.root.querySelectorAll(".diff-hunk")];
  const { Announcer } = await import("../src/app/announce.tsx");
  const announcer = await mount(h(Announcer, {}));
  t.after(() => announcer.unmount());
  const said = (text: string) => until(() => announcer.root.textContent === text);
  await press({ key: "F7", ctrlKey: true });
  assert.ok(document.activeElement === hunks[0]);
  await said("Change 1 of 2, in a.txt.");
  await press({ key: "F7", ctrlKey: true });
  assert.ok(document.activeElement === hunks[1]);
  await said("Change 2 of 2, in a.txt.");
  await press({ key: "F7", ctrlKey: true });
  assert.equal(app.state.toast?.text, "This is the last change.");
  await press({ key: "F7", ctrlKey: true, shiftKey: true });
  assert.ok(document.activeElement === hunks[0]);

  await press({ key: "ArrowDown", altKey: true });
  await said("File 2 of 2: b.txt.");
  const diffs = app.state.layout.groups.flatMap((g) => g.tabs).filter((x) => x.kind === "diff").map((x) => x.kind === "diff" && x.path);
  assert.deepEqual(diffs, ["b.txt"], "the next file's diff takes this tab's place");
});

test("a range of lines is picked from the last line picked to this one, either way round", () => {
  const order = changedKeys(sideBySide("@@ -1,2 +1,2 @@\n-a\n-b\n+c\n+d\n"));
  assert.deepEqual(order, ["old:1", "new:1", "old:2", "new:2"]);
  assert.deepEqual([...pickRange(order, new Set(), "new:2", "new:1")].sort(), ["new:1", "new:2", "old:2"]);
  assert.deepEqual([...pickRange(order, new Set(["old:1"]), undefined, "new:2")].sort(), ["new:2", "old:1"], "with no line before, only this one");
});

test("lines are picked with Shift and a click or Shift+Space, and Down and Up go between them", { timeout: 20000 }, async (t) => {
  const { view } = await diffTab(t, change(".", "M"));
  const picks = () => [...view.root.querySelectorAll<HTMLButtonElement>(".diff-pick")];
  assert.equal(picks().length, 4);
  await settled(() => picks()[0]!.click());
  await settled(() => picks()[3]!.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, shiftKey: true })));
  assert.deepEqual(picks().map((b) => b.getAttribute("aria-pressed")), ["true", "true", "true", "true"]);
  assert.deepEqual([...view.root.querySelectorAll(".diff-hunk button")].map((b) => b.textContent).filter((x) => x!.startsWith("Stage")), ["Stage 2 lines", "Stage 2 lines"]);

  const key = (el: Element, init: KeyboardEventInit) => settled(() => el.dispatchEvent(new KeyboardEvent("keydown", { bubbles: true, cancelable: true, ...init })));
  for (const b of picks()) if (b.getAttribute("aria-pressed") === "true") await settled(() => b.click());
  picks()[0]!.focus();
  await key(picks()[0]!, { key: "ArrowDown" });
  assert.ok(document.activeElement === picks()[1]);
  await key(picks()[1]!, { key: "ArrowUp" });
  assert.ok(document.activeElement === picks()[0]);
  await settled(() => picks()[0]!.click());
  await key(picks()[2]!, { key: " ", shiftKey: true });
  assert.deepEqual(picks().map((b) => b.getAttribute("aria-pressed")), ["true", "true", "true", "false"]);
});

test("after a hunk is staged, what was staged and what is left is said", { timeout: 20000 }, async (t) => {
  const { app, view } = await diffTab(t, change(".", "M"));
  const stage = [...view.root.querySelectorAll<HTMLButtonElement>(".diff-hunk button")].filter((b) => b.textContent === "Stage");
  await settled(() => stage[0]!.click());
  await settled();
  assert.equal(app.state.toast?.text, "Staged a hunk of a.txt. 2 hunks left to stage.");
});

test("a stage that fails is not said to be done when the diff later changes for another reason", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await diffTab(t, change(".", "M"));
  host.failing.add("vcs.hunk");
  const stage = [...view.root.querySelectorAll<HTMLButtonElement>(".diff-hunk button")].filter((b) => b.textContent === "Stage");
  await settled(() => stage[0]!.click());
  await settled();
  assert.match(app.state.toast?.text ?? "", /busy/, "the failure is said");
  // The file is written to elsewhere, and the diff is read again.
  host.diffs.set("a.txt", "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-a\n+c\n");
  await app.refreshStatus();
  await until(() => [...view.root.querySelectorAll(".diff-hunk button")].filter((b) => b.textContent === "Stage").length === 1);
  await settled();
  assert.doesNotMatch(app.state.toast?.text ?? "", /^Staged/);
});

test("on a hunk reached by key, S stages it and R asks to revert it; a staged hunk's U unstages it", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await diffTab(t, change("M", "M"));
  const press = (key: string) => {
    const hunk = [...view.root.querySelectorAll<HTMLElement>(".diff-hunk")][1]!;
    hunk.focus();
    return settled(() => hunk.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true })));
  };
  assert.equal(view.root.querySelectorAll<HTMLElement>(".diff-hunk")[1]!.getAttribute("aria-keyshortcuts"), "S R");
  await press("s");
  assert.deepEqual(host.calls.filter((c) => c.method === "vcs.hunk").map((c) => [c.params.action, c.params.hunk]), [["stage", 1]]);
  await press("r");
  assert.equal(host.calls.filter((c) => c.method === "vcs.hunk").length, 1, "reverted without asking");
  assert.ok(app.state.dialog?.kind === "confirm");
  app.store.set({ dialog: undefined });
  await press("u");
  assert.equal(host.calls.filter((c) => c.method === "vcs.hunk").length, 1, "there is nothing staged on this side to unstage");

  await settled(() => button(view.root, "Staged").click());
  await press("u");
  assert.deepEqual(host.calls.filter((c) => c.method === "vcs.hunk").at(-1)!.params.action, "unstage");
});
