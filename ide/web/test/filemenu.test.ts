// Every menu of a file offers the same file items: its tab, the editor, the
// file tree and a row of Changes each add their own around them.
import { test } from "node:test";
import assert from "node:assert/strict";
import { Controller } from "../src/app/controller.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { tabMenu } from "../src/app/TabStrip.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { fileItems } from "../src/files/fileMenu.ts";
import { ScratchCheckout } from "../src/scratch/model.ts";
import { until } from "./dom.ts";

const shared = ["Select in Files", "Copy path", "Local history", "Show git history", "Compare with branch...", "Compare with clipboard"];

test("a file's tab menu has the shared file items, then its own Rename file...", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "a\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  app.store.set({ projectId: p.id });
  const tab = { kind: "file" as const, path: "a.txt", checkout: "" };
  const labels = tabMenu(app, tab, [tab]).map((m) => m.label);
  const at = labels.indexOf("Select in Files");
  assert.deepEqual(labels.slice(at, at + shared.length + 1), [...shared, "Rename file..."]);
});

test("the editor adds the lines' items, the tree leaves out Select in Files, and an untracked or scratch file has no history", () => {
  const app = { state: { settings: { shortcuts: {}, macShortcuts: {} } } } as unknown as Controller;
  const labels = (checkout: string, o: Parameters<typeof fileItems>[3]) => fileItems(app, checkout, "a.txt", o).map((m) => m.label);
  assert.deepEqual(labels("", {}), shared);
  assert.deepEqual(labels("", { lines: { start: 2, end: 4, unsaved: false } }), ["Select in Files", "Copy path", "Copy reference", "Local history", "Show git history", "Compare with branch...", "Show history for lines 2-4", "Compare with clipboard"]);
  assert.deepEqual(labels("", { inFiles: true }), shared.slice(1));
  assert.deepEqual(labels("", { untracked: true }), shared.filter((l) => l !== "Show git history"));
  assert.deepEqual(labels(ScratchCheckout, {}), ["Select in Files", "Copy path", "Compare with clipboard"]);
});
