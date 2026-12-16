// The shelf: files shelved from Changes, a hunk from its diff, and the Shelf
// list that brings them back, shows them and deletes them.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { ChangesTool } from "../src/changes/Changes.tsx";
import { DiffTab } from "../src/changes/DiffTab.tsx";
import { shelfName, shelvedText } from "../src/changes/Shelf.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import type { Change } from "../../proto/ts/proto.ts";
import { button, mount, settled, until } from "./dom.ts";

const modified = (path: string, index = ".", worktree = "M"): Change => ({ path, index, worktree, conflict: false });

test("a new shelf is named for what it holds", () => {
  assert.equal(shelfName(["src/a.ts"]), "Changes to src/a.ts");
  assert.equal(shelfName(["a.ts", "b.ts"]), "Changes to 2 files");
});

async function changes(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "a\n", "b.ts": "b\n" });
  host.changes.set(p.id, [modified("a.ts"), modified("b.ts", "M", "."), { path: "new.ts", index: "?", worktree: "?", conflict: false }]);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id, checkout: "" });
  await app.refreshStatus();
  const view = await mount(h(App.Provider, { value: app }, [h(ChangesTool, {}), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await settled();
  return { host, app, view, body: document.body as unknown as HTMLElement };
}

test("Shelve... puts the checked files on a named shelf, and Unshelve brings them back", { timeout: 20000 }, async (t) => {
  const { host, view, body } = await changes(t);
  await settled(() => button(view.root, "Shelve...").click());
  const field = body.querySelector<HTMLInputElement>("[role=dialog] input")!;
  assert.equal(field.value, "Changes to 3 files");
  await settled(() => button(body, "Shelve").click());
  const sent = host.calls.find((c) => c.method === "vcs.shelve")!.params;
  assert.deepEqual([sent.name, sent.paths], ["Changes to 3 files", ["a.ts", "b.ts", "new.ts"]], "untracked files are shelved too");
  await until(() => !!view.root.querySelector(".shelf"));
  assert.equal(view.root.querySelectorAll(".change-path").length, 1, "only the shelf is listed: the changes went with it");
  assert.match(view.root.querySelector(".shelf")!.textContent!, /Changes to 3 files.*3 files/);

  await settled(() => button(view.root, "Diff").click());
  await until(() => !!view.root.querySelector(".shelf-diff"));
  assert.match(view.root.querySelector(".shelf-diff")!.textContent!, /\+shelved/);

  await settled(() => button(view.root, "Unshelve").click());
  await until(() => !view.root.querySelector(".shelf"));
  assert.equal(host.shelfList.length, 0);
  await until(() => view.root.querySelectorAll(".change-path").length === 3);
});

test("a shelve says which files changed while it ran: they were left as they are", () => {
  assert.equal(shelvedText("2 files", []), "Shelved the changes to 2 files.");
  assert.equal(shelvedText("2 files", ["a.ts"]), "Shelved the changes to 2 files. a.ts changed while shelving, so it was left as it is.");
  assert.equal(shelvedText("3 files", ["a.ts", "b.ts"]), "Shelved the changes to 3 files. a.ts and b.ts changed while shelving, so they were left as they are.");
});

test("a shelf that does not apply cleanly is kept, and the files are named", { timeout: 20000 }, async (t) => {
  const { host, view, body } = await changes(t);
  await settled(() => button(view.root, "Shelve...").click());
  await settled(() => button(body, "Shelve").click());
  await until(() => !!view.root.querySelector(".shelf"));
  host.unshelveFails = ["a.ts"];
  await settled(() => button(view.root, "Unshelve").click());
  const alert = () => [...view.root.querySelectorAll("[role=alert]")].find((a) => a.textContent?.includes("did not apply"));
  await until(() => !!alert());
  assert.match(alert()!.textContent!, /a\.ts did not apply: git could not merge it with the files as they are, so nothing was changed\. The shelf .* is kept\./);
  assert.equal(host.shelfList.length, 1);

  // Delete asks first, and says nothing can bring the shelf back.
  await settled(() => button(view.root, "Delete...").click());
  assert.match(body.querySelector<HTMLElement>("[role=dialog]")!.textContent!, /are lost, and this cannot be undone\./);
  await settled(() => button(body.querySelector<HTMLElement>("[role=dialog]")!, "Delete").click());
  await until(() => !view.root.querySelector(".shelf"));
  assert.equal(host.shelfList.length, 0);
});

test("a hunk of what is not staged can be shelved from its diff", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "x\n" });
  host.changes.set(p.id, [{ path: "a.txt", index: "M", worktree: "M", conflict: false }]);
  host.diffs.set("a.txt", "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-a\n+b\n@@ -9 +9 @@\n-y\n+z\n");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  await app.refreshStatus();
  const view = await mount(h(App.Provider, { value: app }, [h(DiffTab, { tab: { kind: "diff", path: "a.txt", checkout: "" } }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await settled();
  const shelveButtons = [...view.root.querySelectorAll<HTMLButtonElement>(".diff-hunk button")].filter((b) => b.textContent === "Shelve...");
  assert.deepEqual(shelveButtons.map((b) => b.getAttribute("aria-label")), ["Shelve hunk 1 of 2", "Shelve hunk 2 of 2"]);
  await settled(() => shelveButtons[1]!.click());
  await settled(() => button(document.body as unknown as HTMLElement, "Shelve").click());
  const sent = host.calls.find((c) => c.method === "vcs.shelve")!.params;
  assert.deepEqual(sent.hunks, [{ hunk: 1, version: "v1", path: "a.txt" }]);
  // What is staged has no Shelve: a hunk is shelved from what is not staged.
  await settled(() => button(view.root, "Staged").click());
  assert.ok(![...view.root.querySelectorAll(".diff-hunk button")].some((b) => b.textContent === "Shelve..."));
});

test("a device that may only watch is offered no shelf", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.role = "watch";
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "a\n" });
  host.changes.set(p.id, [modified("a.ts")]);
  host.shelfList = [{ id: "sh1", name: "Kept", date: "2026-12-11T10:00:00Z", files: ["a.ts"], took: [] }];
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id, checkout: "" });
  await app.refreshStatus();
  const view = await mount(h(App.Provider, { value: app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  await settled();
  assert.ok(view.root.querySelector(".shelf") === null);
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "Shelve..."));
  assert.ok(!host.calls.some((c) => c.method === "vcs.shelves"));
});

test("a shelf that applies with conflicts says where to resolve them, and Resolve opens the first", { timeout: 20000 }, async (t) => {
  const { host, app, view, body } = await changes(t);
  await settled(() => button(view.root, "Shelve...").click());
  await settled(() => button(body, "Shelve").click());
  await until(() => !!view.root.querySelector(".shelf"));
  const p = app.state.projectId!;
  host.unshelveFails = ["a.ts"];
  host.changes.set(p, [{ path: "a.ts", index: "U", worktree: "U", conflict: true }]);
  await settled(() => button(view.root, "Unshelve").click());
  await until(() => !!app.state.toast);
  assert.equal(app.state.toast!.text, "Unshelved Changes to 3 files with conflicts in a.ts: resolve it in Changes. The shelf is kept, so delete it once you are done.");
  assert.equal(app.state.gitError, undefined, "conflicts to resolve are not an error");
  await settled(() => app.state.toast!.action!.run());
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "conflict" && x.path === "a.ts")));
});
