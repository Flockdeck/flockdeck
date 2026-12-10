// Staging, unstaging and reverting one hunk of a diff.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { DiffTab } from "../src/changes/Changes.tsx";
import { hunkActions, sidesOf } from "../src/changes/diff.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import type { Change } from "../../proto/ts/proto.ts";
import { button, mount, settled, window } from "./dom.ts";

after(() => window.happyDOM.close());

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
  const app = new Controller(createClient(host.connect), memoryStorage());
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
