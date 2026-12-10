// A file's editor in the window: its settings and what it asks the language server.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller, memoryStorage } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { FileTab } from "../src/files/FileTabs.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { mount, settled, window } from "./dom.ts";

after(() => window.happyDOM.close());

async function open(t: { after(f: () => unknown): void }, files: Record<string, string>, path: string) {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", files);
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path, checkout: "" } })));
  t.after(() => view.unmount());
  await settled();
  return { app, host, view };
}

test("the fold markers beside the line numbers follow the setting", { timeout: 20000 }, async (t) => {
  const { app, view } = await open(t, { "a.ts": "function a() {\n  one;\n}\n" }, "a.ts");
  assert.ok(view.root.querySelector(".cm-foldGutter"), "no fold markers by default");
  await settled(() => app.saveSettings({ editor: { foldGutter: false } }));
  assert.equal(view.root.querySelector(".cm-foldGutter"), null, "the fold markers stayed after they were turned off");
});
