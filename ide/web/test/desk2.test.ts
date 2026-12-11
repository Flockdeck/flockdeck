// The second desk review: Go to line's key in the installed app, Esc back to
// the editor, F6 through the regions, recent notices, file paths in a
// terminal and Interrupt.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { actionFor, type Key } from "../src/app/shortcuts.ts";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Shell } from "../src/app/Shell.tsx";
import { mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const key = (code: string, k: Partial<Key> = {}): Key => ({ code, key: code, altKey: false, ctrlKey: false, metaKey: false, shiftKey: false, ...k });

test("Ctrl+G, Cmd+L on a Mac, is Go to line in the installed app's window, and the browser's in a tab", () => {
  assert.deepEqual(actionFor(key("KeyG", { ctrlKey: true }), "editor", false, {}, true), { type: "goToLine" });
  assert.deepEqual(actionFor(key("KeyL", { metaKey: true }), "other", true, {}, true), { type: "goToLine" });
  assert.equal(actionFor(key("KeyG", { ctrlKey: true }), "editor", false, {}, false), undefined, "find next, in a browser tab");
  assert.equal(actionFor(key("KeyG", { ctrlKey: true }), "terminal", false, {}, true), undefined, "a terminal keeps Ctrl+G");
});

async function desk(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "one\ntwo\n", "src/b.ts": "b\n" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  await settled(() => app.switchProject(p.id));
  return { host, p, app };
}

const press = (at: Element, k: { key: string; shiftKey?: boolean }) =>
  settled(() => at.dispatchEvent(new window.KeyboardEvent("keydown", { bubbles: true, cancelable: true, ...k }) as unknown as Event));

test("Esc in a pane puts the focus back in the editor, but not from a field or with a menu open", { timeout: 30000 }, async (t) => {
  const { app } = await desk(t);
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  await settled(() => app.openFile("a.ts"));
  await until(() => !!view.root.querySelector("main.groups [contenteditable=true]"));
  await until(() => !!view.root.querySelector('[data-pane="files"] .tree-row'));
  const row = view.root.querySelector<HTMLElement>('[data-pane="files"] .tree-row')!;
  row.focus();
  await press(row, { key: "Escape" });
  assert.ok(document.activeElement?.closest("main.groups .group-body"), "the focus is in the file's text");

  const field = document.createElement("input");
  view.root.querySelector('[data-pane="files"]')!.append(field);
  field.focus();
  await press(field, { key: "Escape" });
  assert.ok(document.activeElement === field, "a field keeps its Esc");
});
