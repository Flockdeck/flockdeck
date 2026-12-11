import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { hasMarkers, hunks, keep } from "../src/conflict/model.ts";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { ConflictTab } from "../src/conflict/ConflictTab.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { button, mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const text = "a\r\n<<<<<<< HEAD\r\nmine\r\n||||||| base\r\nold\r\n=======\r\nyours\r\n>>>>>>> other\r\nb\r\n<<<<<<< HEAD\r\n=======\r\ny2\r\n>>>>>>> other\r\n";

test("conflict blocks are read and replaced one at a time", () => {
  const found = hunks(text);
  assert.equal(found.length, 2);
  assert.deepEqual([found[0]!.ours, found[0]!.theirs, found[0]!.oursName, found[0]!.theirsName, found[0]!.line], ["mine\r\n", "yours\r\n", "HEAD", "other", 2]);
  const once = keep(text, found[0]!, "both");
  assert.ok(once.startsWith("a\r\nmine\r\nyours\r\nb\r\n"));
  assert.ok(hasMarkers(once));
  const done = keep(once, hunks(once)[0]!, "theirs");
  assert.equal(done, "a\r\nmine\r\nyours\r\nb\r\ny2\r\n");
  assert.equal(hasMarkers(done), false);
  assert.equal(hasMarkers("Title\n=======\n"), false);
  assert.equal(hunks("<<<<<<< x\nunfinished\n").length, 0);
});

test("a heading underline inside a side is not taken as the separator", () => {
  const md = "<<<<<<< HEAD\nTitle\n=======\nmine\n=======\ntheirs\n>>>>>>> other\n";
  const h = hunks(md)[0]!;
  assert.equal(h.ambiguous, true);
  assert.equal(keep(md, h, "ours"), md);
  const diff3 = "<<<<<<< HEAD\nTitle\n=======\nmine\n||||||| base\nold\n=======\ntheirs\n>>>>>>> other\n";
  const d = hunks(diff3)[0]!;
  assert.deepEqual([d.ambiguous, d.ours, d.theirs], [false, "Title\n=======\nmine\n", "theirs\n"]);
});

test("a block's original, between ||||||| and =======, can be kept", () => {
  const b = hunks(text)[0]!;
  assert.equal(b.base, "old\r\n");
  assert.ok(keep(text, b, "base").startsWith("a\r\nold\r\nb\r\n"));
  const two = hunks(text)[1]!;
  assert.equal(two.base, undefined);
  assert.equal(keep(text, two, "base"), text, "with no original, nothing is kept");
});

async function conflictTab(t: { after(f: () => unknown): void }, file: string) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": file });
  host.changes.set(p.id, [{ path: "a.txt", index: "U", worktree: "U", conflict: true }]);
  const app = new Controller(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: p.id, checkout: "" });
  await app.refreshStatus();
  const view = await mount(h(App.Provider, { value: app }, [h(ConflictTab, { tab: { kind: "conflict", checkout: "", path: "a.txt" } }), h(Dialogs, {})]));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await until(() => !!view.root.querySelector(".conflict-sides"));
  return { host, app, view };
}

test("a block shows yours, the original and theirs, and each can be kept", { timeout: 20000 }, async (t) => {
  const { app, view } = await conflictTab(t, "x\n<<<<<<< HEAD\nmine\n||||||| base\nold\n=======\nyours\n>>>>>>> other\n");
  const titles = [...view.root.querySelectorAll(".conflict-side .conflict-bar span")].map((s) => s.textContent);
  assert.deepEqual(titles, ["HEAD (yours)", "Before both changes", "other (theirs)"]);
  assert.deepEqual([...view.root.querySelectorAll(".conflict-lines")].map((p) => p.textContent), ["mine", "old", "yours"]);
  await settled(() => view.root.querySelector<HTMLButtonElement>('[aria-label="Keep the original for block 1"]')!.click());
  const key = Object.keys(app.buffers.store.get().all)[0]!;
  assert.equal(app.buffers.get(key)!.text, "x\nold\n");
});

test("taking one side whole asks first, then resolves with it", { timeout: 20000 }, async (t) => {
  const { host, view } = await conflictTab(t, "<<<<<<< HEAD\nmine\n=======\nyours\n>>>>>>> other\n");
  assert.equal(view.root.querySelectorAll(".conflict-side").length, 2, "no original column without one");
  await settled(() => button(view.root, "Take theirs whole...").click());
  assert.equal(host.calls.some((c) => c.method === "vcs.resolve"), false);
  await settled(() => button(view.root.querySelector("[role=dialog]")!, "Take theirs").click());
  await until(() => host.calls.some((c) => c.method === "vcs.resolve"));
  assert.equal(host.calls.find((c) => c.method === "vcs.resolve")!.params.take, "theirs");
});
