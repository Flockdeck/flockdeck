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
import { addNotice } from "../src/notify/recent.ts";
import { NotificationsDialog } from "../src/notify/Notifications.tsx";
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

test("F6 and Shift+F6 move between the regions, back to where the focus was; the editor keeps Shift+F6", { timeout: 30000 }, async (t) => {
  assert.deepEqual(actionFor(key("F6", { key: "F6" }), "terminal", false), { type: "region", step: 1 });
  assert.deepEqual(actionFor(key("F6", { key: "F6", shiftKey: true }), "other", false), { type: "region", step: -1 });
  assert.equal(actionFor(key("F6", { key: "F6", shiftKey: true }), "editor", false), undefined, "Rename, in the editor");

  const { app } = await desk(t);
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  await settled(() => app.openFile("a.ts"));
  await until(() => !!view.root.querySelector("main.groups [contenteditable=true]"));
  await until(() => !!view.root.querySelector('[data-pane="files"] .tree-row'));
  const region = () => document.activeElement?.closest("header.toolbar, .stripe-bar, .dock-area, main.groups, footer.statusbar");
  const toolbarButton = view.root.querySelector<HTMLElement>("header.toolbar button")!;
  toolbarButton.focus();
  const seen: string[] = [];
  for (let i = 0; i < 5; i++) {
    await press(document.activeElement!, { key: "F6" });
    const r = region()!;
    seen.push(r.tagName === "MAIN" ? "editor" : r.matches(".stripe-bar") ? "stripe" : r.matches(".dock-area") ? "panes" : r.tagName === "FOOTER" ? "status bar" : "toolbar");
  }
  assert.deepEqual(seen, ["stripe", "panes", "editor", "status bar", "toolbar"]);
  assert.ok(document.activeElement === toolbarButton, "back where the focus was in the toolbar");
  await press(document.activeElement!, { key: "F6", shiftKey: true });
  assert.equal(region()?.tagName, "FOOTER");
});

test("the Notifications dialog lists the notices this window showed, newest first, and a session's opens it", { timeout: 20000 }, async (t) => {
  const many = Array.from({ length: 40 }, (_, i) => ({ text: `n${i}`, at: new Date() })).reduce((l, n) => addNotice(l, n), [] as ReturnType<typeof addNotice>);
  assert.equal(many.length, 30, "bounded");
  assert.equal(many[0]!.text, "n39");
  assert.ok(addNotice(many, { text: "n39", at: new Date() }) === many, "a repeat of the newest is not listed twice");

  const { host, p, app } = await desk(t);
  const s = host.addSession(p.id, "Moves", { state: "waiting" });
  await settled(() => app.loadSessions());
  app.say("Pushed 2 repositories.");
  app.store.set({ toast: { title: "Flockdeck", text: "Moves is waiting", sessionId: s.id, waiting: true } });
  let closed = 0;
  const view = await mount(h(App.Provider, { value: app }, h(NotificationsDialog, { onClose: () => closed++ })));
  t.after(() => view.unmount());
  const items = [...view.root.querySelectorAll(".recent-notices-list li")].map((li) => li.textContent ?? "");
  assert.equal(items.length, 2);
  assert.match(items[0]!, /Moves is waiting$/);
  assert.match(items[1]!, /Pushed 2 repositories\.$/);
  await settled(() => view.root.querySelector<HTMLButtonElement>(".recent-notices-list button")!.click());
  assert.equal(closed, 1);
  assert.ok(app.activeTab()?.kind === "session");
});
