// The second desk review: Go to line's key in the installed app, Esc back to
// the editor, F6 through the regions, recent notices, file paths in a
// terminal and Interrupt.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { actionFor, type Key } from "../src/app/shortcuts.ts";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Shell } from "../src/app/Shell.tsx";
import { addNotice } from "../src/notify/recent.ts";
import { pathsIn } from "../src/term/links.ts";
import { fileOpener, findFile } from "../src/term/files.ts";
import { NotificationsDialog } from "../src/notify/Notifications.tsx";
import { reopenItem } from "../src/app/TabStrip.tsx";
import { CommandBox } from "../src/search/CommandBox.tsx";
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
  const app = deskController(createClient(host.connect), memoryStorage());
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

test("a terminal finds file paths with their line and column, and not inside a web address", () => {
  const line = "src/a.ts:12:5 error, see ./lib/b.go:3 and /o/api/main.go then https://x.y/c.ts or v1.2";
  assert.deepEqual(
    pathsIn(line).map((f) => [f.path, f.line, f.col]),
    [
      ["src/a.ts", 12, 5],
      ["./lib/b.go", 3, undefined],
      ["/o/api/main.go", undefined, undefined],
      ["v1.2", undefined, undefined],
    ],
  );
  const [first] = pathsIn(line);
  assert.equal(line.slice(first!.start, first!.end), "src/a.ts:12:5");
});

test("a terminal reads the line and column as other tools print them, and Windows paths", () => {
  const found = (line: string) => pathsIn(line).map((f) => [f.path, f.line, f.col, line.slice(f.start, f.end)]);
  assert.deepEqual(found("src/app.ts(12,5): error TS2322"), [["src/app.ts", 12, 5, "src/app.ts(12,5)"]], "tsc and MSBuild");
  assert.deepEqual(found('  File "/o/tool.py", line 40, in main'), [["/o/tool.py", 40, undefined, "/o/tool.py"]], "a Python traceback links the path alone");
  assert.deepEqual(found(".\\cmd\\main.go:5:2: undefined: x"), [["./cmd/main.go", 5, 2, ".\\cmd\\main.go:5:2"]], "go on Windows");
  assert.deepEqual(found("at C:\\o\\api\\main.go:9"), [["C:/o/api/main.go", 9, undefined, "C:\\o\\api\\main.go:9"]]);
});

test("a path is a file of the first checkout that lists it: the session's, then the one on screen, then the project", async () => {
  const lists: Record<string, string[]> = { "/o/api": ["main.go"], "": ["api/main.go", "README.md"] };
  const names = async (c: string) => new Set(lists[c] ?? []);
  assert.deepEqual(await findFile("main.go", ["/o/api", ""], "/o", names), { checkout: "/o/api", path: "main.go" });
  assert.deepEqual(await findFile("api/main.go", ["/o/api", ""], "/o", names), { checkout: "", path: "api/main.go" });
  assert.deepEqual(await findFile("/o/api/main.go", ["/o/api", ""], "/o", names), { checkout: "/o/api", path: "main.go" });
  assert.deepEqual(await findFile("./README.md", [""], "/o", names), { checkout: "", path: "README.md" });
  assert.equal(await findFile("v1.2", ["/o/api", ""], "/o", names), undefined, "text that only looks like a path is not linked");
  assert.equal(await findFile("/etc/hosts.txt", [""], "/o", names), undefined);
  // A Windows host gives its folders with backslashes, and a tool may print the drive in either case.
  assert.deepEqual(await findFile("c:/o/api/main.go", ["", "C:\\o\\api"], "C:\\o", names), { checkout: "", path: "api/main.go" });
  assert.equal(await findFile("D:/o/api/main.go", [""], "C:\\o", names), undefined);
});

test("Ctrl+click on a project file's path in a terminal opens it at its line", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  const open = fileOpener(app, "t1");
  assert.equal(await open({ start: 0, end: 0, url: "", path: "nope.ts" }), undefined);
  const go = await open({ start: 0, end: 9, url: "src/b.ts:1", path: "src/b.ts", line: 1, col: 2 });
  assert.ok(go);
  await settled(() => go());
  const tab = app.activeTab();
  assert.ok(tab?.kind === "file" && tab.path === "src/b.ts" && tab.line === 1 && tab.col === 2);
});

test("Reopen closed tab brings back the tab closed last, and Search lists the closed tabs even with none open", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  assert.equal(reopenItem(app).disabled, true, "nothing closed yet");
  await settled(() => app.openFile("a.ts"));
  await settled(() => app.openFile("src/b.ts"));
  await settled(() => app.close(app.activeTabId()!));
  await settled(() => app.close(app.activeTabId()!));
  assert.equal(app.activeTab(), undefined);
  assert.equal(reopenItem(app).hint, "a.ts", "the menu names the tab it brings back");

  app.store.set({ command: { chip: "Actions", query: "Reopen" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".command-row").length > 0);
  const labels = [...view.root.querySelectorAll(".command-row")].map((r) => r.children[1]!.textContent);
  assert.deepEqual(labels, ["Reopen a.ts", "Reopen b.ts"]);

  await settled(() => reopenItem(app).run());
  const tab = app.activeTab();
  assert.ok(tab?.kind === "file" && tab.path === "a.ts");
  assert.equal(reopenItem(app).hint, "b.ts", "a tab reopened leaves the list");
});
